package wire

import (
	"bufio"
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
)

type TraceFunc func(protocol, direction, detail string)

type IRCLine struct {
	Tags    map[string]string
	Prefix  string
	Command string
	Params  []string
}

func ParseIRC(raw string) (IRCLine, error) {
	m := IRCLine{Tags: map[string]string{}}
	if len(raw) > 8192 || strings.ContainsAny(raw, "\r\n\x00") {
		return m, errors.New("invalid IRC line")
	}
	if strings.HasPrefix(raw, "@") {
		tags, rest, ok := strings.Cut(raw, " ")
		if !ok {
			return m, errors.New("missing IRC command")
		}
		for _, tag := range strings.Split(tags[1:], ";") {
			k, v, _ := strings.Cut(tag, "=")
			m.Tags[k] = unescapeTag(v)
		}
		raw = strings.TrimLeft(rest, " ")
	}
	if strings.HasPrefix(raw, ":") {
		prefix, rest, ok := strings.Cut(raw, " ")
		if !ok {
			return m, errors.New("missing IRC command")
		}
		m.Prefix, raw = prefix[1:], strings.TrimLeft(rest, " ")
	}
	command, rest, _ := strings.Cut(raw, " ")
	m.Command = strings.ToUpper(command)
	if m.Command == "" {
		return m, errors.New("missing IRC command")
	}
	for rest != "" {
		rest = strings.TrimLeft(rest, " ")
		if strings.HasPrefix(rest, ":") {
			m.Params = append(m.Params, rest[1:])
			break
		}
		part, tail, _ := strings.Cut(rest, " ")
		if part != "" {
			m.Params = append(m.Params, part)
		}
		rest = tail
	}
	return m, nil
}

func escapeTag(s string) string {
	return strings.NewReplacer("\\", "\\\\", ";", "\\:", " ", "\\s", "\r", "\\r", "\n", "\\n").Replace(s)
}

func unescapeTag(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i == len(s) {
			break
		}
		switch s[i] {
		case ':':
			b.WriteByte(';')
		case 's':
			b.WriteByte(' ')
		case 'r':
			b.WriteByte('\r')
		case 'n':
			b.WriteByte('\n')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

var nickPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,24}$`)

func ValidNick(nick string) bool { return nickPattern.MatchString(nick) }

type IRCClient struct {
	conn         net.Conn
	nick         string
	networkID    string
	trace        TraceFunc
	onMessage    func(domain.Message)
	onDisconnect func(error)
	writeMu      sync.Mutex
	mu           sync.Mutex
	pending      map[string]chan domain.Message
	ready        chan error
	done         chan struct{}
	auth         Credentials
}

type IRCOptions struct {
	NetworkID string
	Auth      Credentials
	RootCAs   *x509.CertPool
}

func ConnectIRC(ctx context.Context, endpoint, nick string, trace TraceFunc, receive func(domain.Message), disconnected func(error)) (*IRCClient, error) {
	return ConnectIRCWithOptions(ctx, endpoint, nick, IRCOptions{}, trace, receive, disconnected)
}

func ConnectIRCWithOptions(ctx context.Context, endpoint, nick string, options IRCOptions, trace TraceFunc, receive func(domain.Message), disconnected func(error)) (*IRCClient, error) {
	if !ValidNick(nick) {
		return nil, errors.New("invalid IRC nickname")
	}
	if !strings.HasPrefix(endpoint, "irc://") && !strings.HasPrefix(endpoint, "ircs://") {
		return nil, errors.New("IRC requires an irc:// or ircs:// endpoint")
	}
	if err := options.Auth.validate(endpoint); err != nil {
		return nil, err
	}
	if options.NetworkID == "" {
		options.NetworkID = endpoint
	}
	if err := domain.ValidateText(options.NetworkID, 240, false); err != nil {
		return nil, errors.New("invalid IRC network identity")
	}
	conn, err := dial(ctx, endpoint, options.RootCAs)
	if err != nil {
		return nil, verifyError("IRC", err)
	}
	c := &IRCClient{conn: conn, nick: nick, networkID: options.NetworkID, auth: options.Auth, trace: trace, onMessage: receive, onDisconnect: disconnected, pending: map[string]chan domain.Message{}, ready: make(chan error, 1), done: make(chan struct{})}
	go c.read()
	for _, line := range []string{"CAP LS 302", "NICK " + nick, "USER " + nick + " 0 * :Spindle client"} {
		if err := c.write(line); err != nil {
			// The reader may already have rejected the server (for example,
			// missing capabilities) and closed the connection under us. Its
			// reason is the useful one; a closed-socket write error is not.
			c.Close() // waits for the reader to finish
			select {
			case reason := <-c.ready:
				if reason != nil {
					return nil, reason
				}
			default:
			}
			return nil, err
		}
	}
	select {
	case err := <-c.ready:
		if err != nil {
			c.Close()
			return nil, err
		}
		return c, nil
	case <-ctx.Done():
		c.Close()
		return nil, ctx.Err()
	case <-time.After(5 * time.Second):
		c.Close()
		return nil, errors.New("IRC registration timed out")
	}
}

func (c *IRCClient) write(line string) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if strings.ContainsAny(line, "\r\n\x00") {
		return errors.New("invalid IRC command")
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
	_, err := fmt.Fprintf(c.conn, "%s\r\n", line)
	return err
}

func (c *IRCClient) read() {
	defer close(c.done)
	defer c.conn.Close()
	offered := map[string]string{}
	requested, acknowledged := map[string]bool{}, map[string]bool{}
	saslStarted, saslSent, authenticated, capEnded := false, false, false, false
	fail := func(err error) {
		select {
		case c.ready <- err:
		default:
		}
	}
	scanner := bufio.NewScanner(c.conn)
	scanner.Buffer(make([]byte, 1024), 8192)
	for scanner.Scan() {
		m, err := ParseIRC(scanner.Text())
		if err != nil {
			continue
		}
		switch m.Command {
		case "PING":
			if len(m.Params) > 0 {
				_ = c.write("PONG :" + m.Params[len(m.Params)-1])
			}
		case "CAP":
			if len(m.Params) < 3 {
				continue
			}
			switch m.Params[1] {
			case "LS":
				for _, cap := range strings.Fields(m.Params[len(m.Params)-1]) {
					name, value, _ := strings.Cut(cap, "=")
					offered[name] = value
				}
				if len(m.Params) > 3 && m.Params[2] == "*" {
					continue
				}
				_, tags := offered["message-tags"]
				_, echo := offered["echo-message"]
				if !tags || !echo {
					fail(errors.New("IRC server must support message-tags and echo-message"))
					return
				}
				caps := []string{"message-tags", "echo-message"}
				if _, ok := offered["server-time"]; ok {
					caps = append(caps, "server-time")
				}
				if _, ok := offered["account-tag"]; ok {
					caps = append(caps, "account-tag")
				}
				if c.auth.enabled() {
					mechanisms, ok := offered["sasl"]
					if !ok || (mechanisms != "" && !strings.Contains(","+mechanisms+",", ",PLAIN,")) {
						fail(errors.New("IRC server must offer SASL PLAIN for configured authentication"))
						return
					}
					caps = append(caps, "sasl")
				}
				for _, cap := range caps {
					requested[cap] = true
				}
				if err := c.write("CAP REQ :" + strings.Join(caps, " ")); err != nil {
					fail(err)
					return
				}
			case "ACK":
				for _, cap := range strings.Fields(m.Params[len(m.Params)-1]) {
					name, _, _ := strings.Cut(cap, "=")
					acknowledged[name] = true
				}
				complete := len(requested) > 0
				for cap := range requested {
					complete = complete && acknowledged[cap]
				}
				if !complete || capEnded || saslStarted {
					continue
				}
				if c.auth.enabled() {
					saslStarted = true
					if err := c.write("AUTHENTICATE PLAIN"); err != nil {
						fail(err)
						return
					}
				} else {
					capEnded = true
					if err := c.write("CAP END"); err != nil {
						fail(err)
						return
					}
				}
			case "NAK":
				select {
				case c.ready <- errors.New("IRC capability negotiation rejected"):
				default:
				}
				return
			}
		case "AUTHENTICATE":
			if !saslStarted || saslSent || len(m.Params) != 1 || m.Params[0] != "+" {
				fail(errors.New("unexpected SASL challenge"))
				return
			}
			saslSent = true
			encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + c.auth.Username + "\x00" + c.auth.Password))
			for len(encoded) >= 400 {
				if err := c.write("AUTHENTICATE " + encoded[:400]); err != nil {
					fail(err)
					return
				}
				encoded = encoded[400:]
			}
			if encoded == "" {
				encoded = "+"
			}
			if err := c.write("AUTHENTICATE " + encoded); err != nil {
				fail(err)
				return
			}
		case "903":
			if !saslSent || capEnded {
				fail(errors.New("unexpected SASL success"))
				return
			}
			authenticated, capEnded = true, true
			c.auth = Credentials{}
			if err := c.write("CAP END"); err != nil {
				fail(err)
				return
			}
		case "904", "905", "906", "907", "908":
			fail(fmt.Errorf("IRC authentication rejected (%s): check the IRC username and password settings", m.Command))
			return
		case "001":
			if !capEnded || (saslStarted && !authenticated) {
				fail(errors.New("IRC registered before authentication completed"))
				return
			}
			if len(m.Params) > 0 {
				c.nick = m.Params[0]
			}
			_ = c.write("JOIN " + domain.Channel)
		case "366":
			select {
			case c.ready <- nil:
			default:
			}
		case "432", "433", "464", "465", "471", "473", "474", "475":
			select {
			case c.ready <- fmt.Errorf("IRC registration rejected (%s)", m.Command):
			default:
			}
		case "PRIVMSG":
			if len(m.Params) < 2 || m.Params[0] != domain.Channel || !domain.ValidSourceID(m.Tags["msgid"]) {
				continue
			}
			author, _, _ := strings.Cut(m.Prefix, "!")
			at, err := time.Parse(time.RFC3339Nano, m.Tags["time"])
			if err != nil {
				at = time.Now().UTC()
			}
			origin := m.Tags["+spindle.local/origin"]
			if origin == "" {
				origin = "irc"
			}
			msg := domain.Message{ID: m.Tags["msgid"], NetworkID: c.networkID, Author: domain.Clean(author), Channel: domain.Channel, Text: domain.Clean(m.Params[1]), Time: at, Origin: origin, ReplyTo: m.Tags["+reply"], RequestID: m.Tags["+spindle.local/request"]}
			msg = msg.WithIdentity(c.networkID)
			if account := m.Tags["account"]; acknowledged["account-tag"] && account != "*" && domain.ValidateText(account, 240, false) == nil {
				msg.ActorID = domain.IRCActorID(c.networkID, account)
			}
			if c.trace != nil {
				c.trace("IRC", "in", "PRIVMSG "+domain.Channel+" · msgid="+msg.ID)
			}
			if c.onMessage != nil {
				c.onMessage(msg)
			}
			if author == c.nick && msg.RequestID != "" {
				c.mu.Lock()
				ch := c.pending[msg.RequestID]
				c.mu.Unlock()
				if ch != nil {
					select {
					case ch <- msg:
					default:
					}
				}
			}
		}
	}
	err := scanner.Err()
	if err == nil {
		err = errors.New("IRC connection closed")
	}
	select {
	case c.ready <- err:
	default:
	}
	if c.onDisconnect != nil {
		c.onDisconnect(err)
	}
}

func (c *IRCClient) Send(ctx context.Context, text, origin, requestID string) (domain.Message, error) {
	if err := domain.ValidateText(text, 360, false); err != nil {
		return domain.Message{}, err
	}
	if !domain.ValidRequestID(requestID) {
		return domain.Message{}, errors.New("invalid request ID")
	}
	ch := make(chan domain.Message, 1)
	c.mu.Lock()
	c.pending[requestID] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, requestID); c.mu.Unlock() }()
	line := "@+spindle.local/request=" + escapeTag(requestID) + ";+spindle.local/origin=" + escapeTag(origin) + " PRIVMSG " + domain.Channel + " :" + text
	if c.trace != nil {
		c.trace("IRC", "out", "PRIVMSG "+domain.Channel+" · awaiting server receipt")
	}
	if err := c.write(line); err != nil {
		return domain.Message{}, err
	}
	select {
	case m := <-ch:
		return m, nil
	case <-ctx.Done():
		return domain.Message{}, ctx.Err()
	case <-c.done:
		return domain.Message{}, errors.New("IRC disconnected before acknowledgement")
	}
}

func (c *IRCClient) Close() { _ = c.conn.Close(); <-c.done }
