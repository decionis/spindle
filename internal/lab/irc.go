// Package lab implements deliberately small loopback-only protocol fixtures.
// These are demo infrastructure, not production IRC or Usenet servers.
package lab

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/wire"
)

type IRC struct {
	listener   net.Listener
	mu         sync.Mutex
	peers      map[*ircPeer]bool
	wg         sync.WaitGroup
	acceptDone chan struct{}
	clock      func() time.Time // nil means the real time; see SetClock
}

// requireLoopback refuses any listen address that is not a loopback IP.
func requireLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("lab: bad address %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("lab: %q is not a loopback address; fixtures listen on loopback only", addr)
	}
	return nil
}

type ircPeer struct {
	conn    net.Conn
	writeMu sync.Mutex
	nick    string
	joined  bool
	caps    bool
}

func (p *ircPeer) send(line string) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	_, _ = fmt.Fprintf(p.conn, "%s\r\n", line)
}

func StartIRC() (*IRC, error) { return StartIRCAt("127.0.0.1:0") }

// StartIRCAt starts the fixture on addr ("host:port"). It exists so a test can
// restart the fixture on the address a workspace already uses. The host must be
// a loopback IP address.
func StartIRCAt(addr string) (*IRC, error) {
	if err := requireLoopback(addr); err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &IRC{listener: l, peers: map[*ircPeer]bool{}, acceptDone: make(chan struct{})}
	go func() {
		defer close(s.acceptDone)
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			p := &ircPeer{conn: c}
			s.mu.Lock()
			s.peers[p] = true
			s.mu.Unlock()
			s.wg.Add(1)
			go s.serve(p)
		}
	}()
	return s, nil
}

// SetClock makes the fixture stamp messages with the given time instead of
// the real one, so seeded conversations can sit on earlier days. nil restores
// real time. Only the loopback fixture can do this; the gateway trusts the
// server time it receives, as for any IRC server.
func (s *IRC) SetClock(clock func() time.Time) {
	s.mu.Lock()
	s.clock = clock
	s.mu.Unlock()
}

func (s *IRC) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

func (s *IRC) Endpoint() string { return "irc://" + s.listener.Addr().String() }
func (s *IRC) Close() {
	_ = s.listener.Close()
	<-s.acceptDone
	s.mu.Lock()
	for p := range s.peers {
		_ = p.conn.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *IRC) serve(p *ircPeer) {
	defer s.wg.Done()
	defer p.conn.Close()
	defer func() { s.mu.Lock(); delete(s.peers, p); s.mu.Unlock() }()
	scanner := bufio.NewScanner(p.conn)
	scanner.Buffer(make([]byte, 1024), 8192)
	user, capEnd, registered := false, false, false
	for scanner.Scan() {
		m, e := wire.ParseIRC(scanner.Text())
		if e != nil {
			return
		}
		switch m.Command {
		case "CAP":
			if len(m.Params) == 0 {
				continue
			}
			switch m.Params[0] {
			case "LS":
				p.send(":spindle.local CAP * LS :message-tags server-time echo-message")
			case "REQ":
				if len(m.Params) > 1 {
					s.mu.Lock()
					p.caps = true
					s.mu.Unlock()
					p.send(":spindle.local CAP * ACK :" + m.Params[1])
				}
			case "END":
				capEnd = true
			}
		case "NICK":
			if len(m.Params) == 0 || !wire.ValidNick(m.Params[0]) {
				return
			}
			s.mu.Lock()
			taken := false
			for other := range s.peers {
				if other != p && strings.EqualFold(other.nick, m.Params[0]) {
					taken = true
				}
			}
			if !taken && !registered {
				p.nick = m.Params[0]
			}
			s.mu.Unlock()
			if taken {
				p.send(":spindle.local 433 * :Nickname in use")
				return
			}
		case "USER":
			user = true
		case "JOIN":
			if !registered || len(m.Params) == 0 || m.Params[0] != domain.Channel {
				continue
			}
			s.mu.Lock()
			p.joined = true
			s.mu.Unlock()
			p.send(":" + p.nick + "!lab@localhost JOIN " + domain.Channel)
			p.send(":spindle.local 353 " + p.nick + " = " + domain.Channel + " :" + p.nick)
			p.send(":spindle.local 366 " + p.nick + " " + domain.Channel + " :End of NAMES")
		case "PRIVMSG":
			if !registered || !p.joined || len(m.Params) != 2 || m.Params[0] != domain.Channel {
				continue
			}
			if domain.ValidateText(m.Params[1], 360, false) != nil {
				p.send(":spindle.local 417 " + p.nick + " :Invalid or oversized message")
				continue
			}
			id := domain.NewID()
			tags := "@msgid=" + id + ";time=" + s.now().UTC().Format(time.RFC3339Nano)
			for _, key := range []string{"+spindle.local/request", "+spindle.local/origin", "+reply"} {
				if v := m.Tags[key]; v != "" && !strings.ContainsAny(v, " ;\r\n\\") {
					tags += ";" + key + "=" + v
				}
			}
			line := tags + " :" + p.nick + "!lab@localhost PRIVMSG " + domain.Channel + " :" + m.Params[1]
			s.mu.Lock()
			targets := make([]*ircPeer, 0, len(s.peers))
			for other := range s.peers {
				if other.joined && other.caps {
					targets = append(targets, other)
				}
			}
			s.mu.Unlock()
			for _, target := range targets {
				target.send(line)
			}
		case "PING":
			if len(m.Params) > 0 {
				p.send("PONG :" + m.Params[0])
			}
		case "QUIT":
			return
		}
		if !registered && p.nick != "" && user && capEnd {
			registered = true
			p.send(":spindle.local 001 " + p.nick + " :Welcome to the Spindle protocol lab")
		}
	}
}
