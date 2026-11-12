package wire

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"spindle.local/spindle/internal/domain"
)

const MaxArticleBytes = 64 * 1024

var ErrArticleNotFound = errors.New("article not found")

func EncodeArticle(a domain.Article) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s <member@spindle.local>\r\nSubject: %s\r\nNewsgroups: %s\r\nDate: %s\r\nMessage-ID: %s\r\nPath: spindle.local!not-for-mail\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\nX-Spindle-Origin: %s\r\n", mime.QEncoding.Encode("utf-8", a.Author), mime.QEncoding.Encode("utf-8", a.Subject), a.Group, a.Time.Format(time.RFC1123Z), a.ID, a.Origin)
	if len(a.References) > 0 {
		fmt.Fprintf(&b, "References: %s\r\n", strings.Join(a.References, " "))
	}
	if len(a.SourceIDs) > 0 {
		b.WriteString("X-Spindle-Source-IDs:")
		for _, id := range a.SourceIDs {
			fmt.Fprintf(&b, "\r\n %s", id)
		}
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	_, _ = q.Write([]byte(a.Body))
	_ = q.Close()
	return b.Bytes()
}

func DecodeArticle(raw []byte) (domain.Article, error) {
	var a domain.Article
	if len(raw) > MaxArticleBytes {
		return a, errors.New("article exceeds 64 KiB")
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return a, err
	}
	a.ID = m.Header.Get("Message-ID")
	a.Group = m.Header.Get("Newsgroups")
	a.Subject, err = (&mime.WordDecoder{}).DecodeHeader(m.Header.Get("Subject"))
	if err != nil {
		return a, err
	}
	from, err := mail.ParseAddress(m.Header.Get("From"))
	if err != nil {
		return a, err
	}
	a.Author = from.Name
	if a.Author == "" {
		a.Author = from.Address
	}
	a.Time, err = mail.ParseDate(m.Header.Get("Date"))
	if err != nil {
		return a, err
	}
	a.References = strings.Fields(m.Header.Get("References"))
	a.SourceIDs = strings.Fields(m.Header.Get("X-Spindle-Source-IDs"))
	a.Origin = m.Header.Get("X-Spindle-Origin")
	if a.Origin == "" {
		a.Origin = "nntp"
	}
	var body io.Reader = m.Body
	switch strings.ToLower(m.Header.Get("Content-Transfer-Encoding")) {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "", "8bit", "7bit":
	default:
		return a, errors.New("unsupported content transfer encoding")
	}
	b, err := io.ReadAll(io.LimitReader(body, MaxArticleBytes+1))
	if err != nil {
		return a, err
	}
	a.Body = strings.ReplaceAll(string(b), "\r\n", "\n")
	// A text article's final line ending is transport framing, not content.
	a.Body = strings.TrimSuffix(a.Body, "\n")
	if err = ValidateArticle(a); err != nil {
		return a, err
	}
	return a, nil
}

func ValidateArticle(a domain.Article) error {
	if !domain.ValidMessageID(a.ID) || a.Group != domain.Group {
		return errors.New("invalid Message-ID or newsgroup")
	}
	if err := domain.ValidateText(a.Subject, 180, false); err != nil {
		return err
	}
	if err := domain.ValidateText(a.Author, 80, false); err != nil {
		return err
	}
	if err := domain.ValidateText(a.Body, 24000, true); err != nil {
		return err
	}
	if err := domain.ValidateText(a.Origin, 40, false); err != nil {
		return err
	}
	if len(a.References) > 20 || len(a.SourceIDs) > 12 {
		return errors.New("too many references")
	}
	for _, r := range a.References {
		if !domain.ValidMessageID(r) || r == a.ID {
			return errors.New("invalid article reference")
		}
	}
	for _, id := range a.SourceIDs {
		if !domain.ValidSourceID(id) {
			return errors.New("invalid source ID")
		}
	}
	return nil
}

type NNTP struct {
	Endpoint string
	Trace    TraceFunc
}

func (n NNTP) connect(ctx context.Context) (*textproto.Conn, error) {
	c, err := Dial(ctx, n.Endpoint)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetDeadline(deadline)
	p := textproto.NewConn(c)
	if _, _, err = p.ReadCodeLine(200); err != nil {
		_ = p.Close()
		return nil, err
	}
	return p, nil
}
func (n NNTP) trace(direction, detail string) {
	if n.Trace != nil {
		n.Trace("NNTP", direction, detail)
	}
}

func (n NNTP) Post(ctx context.Context, a domain.Article) error {
	if err := ValidateArticle(a); err != nil {
		return err
	}
	p, err := n.connect(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	n.trace("out", "POST · "+a.ID)
	if err = p.PrintfLine("POST"); err != nil {
		return err
	}
	if _, _, err = p.ReadCodeLine(340); err != nil {
		return err
	}
	w := p.DotWriter()
	if _, err = w.Write(EncodeArticle(a)); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	if _, _, err = p.ReadCodeLine(240); err != nil {
		return err
	}
	n.trace("in", "240 article stored · "+a.ID)
	return nil
}

// Article verifies an intended Message-ID directly, including after a lost
// POST acknowledgement. A missing article is distinct from an offline server.
func (n NNTP) Article(ctx context.Context, id string) (domain.Article, error) {
	if !domain.ValidMessageID(id) {
		return domain.Article{}, errors.New("invalid Message-ID")
	}
	p, err := n.connect(ctx)
	if err != nil {
		return domain.Article{}, err
	}
	defer p.Close()
	n.trace("out", "ARTICLE "+id)
	if err = p.PrintfLine("ARTICLE %s", id); err != nil {
		return domain.Article{}, err
	}
	if _, _, err = p.ReadCodeLine(220); err != nil {
		var response *textproto.Error
		if errors.As(err, &response) && response.Code == 430 {
			return domain.Article{}, ErrArticleNotFound
		}
		return domain.Article{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(p.DotReader(), MaxArticleBytes+1))
	if err != nil {
		return domain.Article{}, err
	}
	a, err := DecodeArticle(raw)
	if err == nil && a.ID != id {
		return domain.Article{}, errors.New("NNTP returned a different Message-ID")
	}
	return a, err
}

func (n NNTP) Articles(ctx context.Context) ([]domain.Article, error) {
	p, err := n.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	n.trace("out", "GROUP "+domain.Group)
	if err = p.PrintfLine("GROUP %s", domain.Group); err != nil {
		return nil, err
	}
	_, summary, err := p.ReadCodeLine(211)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(summary)
	if len(fields) < 3 {
		return nil, errors.New("invalid GROUP response")
	}
	count, err := strconv.Atoi(fields[0])
	if err != nil {
		return nil, err
	}
	result := []domain.Article{}
	if count == 0 {
		return result, nil
	}
	if count > 512 {
		return nil, errors.New("lab client supports at most 512 articles; pagination required")
	}
	n.trace("out", "OVER "+fields[1]+"-"+fields[2])
	if err = p.PrintfLine("OVER %s-%s", fields[1], fields[2]); err != nil {
		return nil, err
	}
	if _, _, err = p.ReadCodeLine(224); err != nil {
		return nil, err
	}
	lines, err := p.ReadDotLines()
	if err != nil {
		return nil, err
	}
	if len(lines) > 512 {
		return nil, errors.New("oversized overview")
	}
	for _, line := range lines {
		num, _, _ := strings.Cut(line, "\t")
		if _, err = strconv.Atoi(num); err != nil {
			return nil, err
		}
		if err = p.PrintfLine("ARTICLE %s", num); err != nil {
			return nil, err
		}
		if _, _, err = p.ReadCodeLine(220); err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(p.DotReader(), MaxArticleBytes+1))
		if err != nil {
			return nil, err
		}
		a, err := DecodeArticle(raw)
		if err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	n.trace("in", fmt.Sprintf("220 · read %d article(s)", len(result)))
	return result, nil
}

// ReadCommand is used by the local fixture. The scanner's ceiling prevents
// unbounded command lines without claiming full RFC server conformance.
func ReadCommand(r *bufio.Reader) (string, error) {
	line, more, err := r.ReadLine()
	if err != nil {
		return "", err
	}
	if more || len(line) > 4096 {
		return "", errors.New("command too long")
	}
	return string(line), nil
}
