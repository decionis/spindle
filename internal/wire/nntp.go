package wire

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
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
	"unicode/utf8"

	"spindle.local/spindle/internal/domain"
)

const MaxArticleBytes = 64 * 1024

var ErrArticleNotFound = errors.New("article not found")

func EncodeArticle(a domain.Article) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nSubject: %s\r\nNewsgroups: %s\r\nDate: %s\r\nMessage-ID: %s\r\nPath: spindle.local!not-for-mail\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\nX-Spindle-Origin: %s\r\n", (&mail.Address{Name: a.Author, Address: "member@spindle.local"}).String(), encodeSubject(a.Subject), a.Group, a.Time.Format(time.RFC1123Z), a.ID, a.Origin)
	if len(a.References) > 0 {
		fmt.Fprintf(&b, "References: %s\r\n", strings.Join(a.References, "\r\n "))
	}
	if len(a.SourceIDs) > 0 {
		fmt.Fprintf(&b, "X-Spindle-Source-IDs: %s", a.SourceIDs[0])
		for _, id := range a.SourceIDs[1:] {
			fmt.Fprintf(&b, "\r\n %s", id)
		}
		b.WriteString("\r\n")
	}
	for _, source := range a.Sources {
		writeJSONHeader(&b, "X-Spindle-Source-Event", source)
	}
	for _, att := range a.Attachments {
		att.Unavailable = false // a view flag, never part of the envelope
		writeJSONHeader(&b, "X-Spindle-Attachment", att)
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	_, _ = q.Write([]byte(a.Body))
	_ = q.Close()
	return b.Bytes()
}

// encodeSubject keeps a title exact. mime.QEncoding leaves printable ASCII
// alone, so a title such as "=?utf-8?q?x?=" would be decoded by the reader into
// a different string, and the gateway would report its own article as different
// content. Such titles are always sent as encoded words.
func encodeSubject(s string) string {
	if !strings.Contains(s, "=?") {
		return mime.QEncoding.Encode("utf-8", s)
	}
	var words []string
	for s != "" {
		n := min(45, len(s))
		for n < len(s) && !utf8.RuneStart(s[n]) {
			n--
		}
		words = append(words, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(s[:n]))+"?=")
		s = s[n:]
	}
	return strings.Join(words, "\r\n ")
}

// Folding encoded JSON preserves Unicode and opaque IDs without introducing
// raw non-ASCII header bytes or lines that independent NNTP servers reject.
func writeJSONHeader(b *bytes.Buffer, name string, value any) {
	raw, _ := json.Marshal(value)
	encoded := "b64:" + base64.RawStdEncoding.EncodeToString(raw)
	fmt.Fprintf(b, "%s: %s", name, encoded[:min(72, len(encoded))])
	for encoded = encoded[min(72, len(encoded)):]; encoded != ""; encoded = encoded[min(72, len(encoded)):] {
		fmt.Fprintf(b, "\r\n %s", encoded[:min(72, len(encoded))])
	}
	b.WriteString("\r\n")
}

func readJSONHeader(raw string, value any) error {
	if strings.HasPrefix(raw, "b64:") {
		encoded := strings.Join(strings.Fields(strings.TrimPrefix(raw, "b64:")), "")
		decoded, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			return err
		}
		return json.Unmarshal(decoded, value)
	}
	return json.Unmarshal([]byte(raw), value)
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
	for _, raw := range m.Header[textproto.CanonicalMIMEHeaderKey("X-Spindle-Source-Event")] {
		var source domain.Message
		if err := readJSONHeader(raw, &source); err != nil {
			return a, errors.New("unreadable source event metadata")
		}
		a.Sources = append(a.Sources, source)
	}
	for _, raw := range m.Header[textproto.CanonicalMIMEHeaderKey("X-Spindle-Attachment")] {
		var ref domain.MediaRef
		if err := readJSONHeader(raw, &ref); err != nil || domain.ValidateMediaRef(ref) != nil || len(a.Attachments) >= domain.MaxAttachments {
			a.MediaWarning = true
			continue
		}
		a.Attachments = append(a.Attachments, ref)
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
	if len(a.Attachments) > domain.MaxAttachments {
		return errors.New("too many attachments")
	}
	for _, ref := range a.Attachments {
		if err := domain.ValidateMediaRef(ref); err != nil {
			return err
		}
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
	if len(a.Sources) > 0 {
		if len(a.Sources) != len(a.SourceIDs) {
			return errors.New("source metadata must match source IDs")
		}
		seen := map[string]bool{}
		for i, source := range a.Sources {
			if err := domain.ValidateSource(source); err != nil {
				return err
			}
			if source.ID != a.SourceIDs[i] || seen[source.EventID] {
				return errors.New("duplicate or mismatched source event")
			}
			seen[source.EventID] = true
		}
	}
	if len(EncodeArticle(a)) > MaxArticleBytes {
		return errors.New("article and metadata exceed 64 KiB")
	}
	return nil
}

type NNTP struct {
	Endpoint string
	Trace    TraceFunc
	Auth     Credentials
	RootCAs  *x509.CertPool
}

func (n NNTP) connect(ctx context.Context) (*textproto.Conn, error) {
	if !strings.HasPrefix(n.Endpoint, "nntp://") && !strings.HasPrefix(n.Endpoint, "nntps://") {
		return nil, errors.New("NNTP requires an nntp:// or nntps:// endpoint")
	}
	if err := n.Auth.validate(n.Endpoint); err != nil {
		return nil, err
	}
	c, err := dial(ctx, n.Endpoint, n.RootCAs)
	if err != nil {
		return nil, verifyError("NNTP", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetDeadline(deadline)
	p := textproto.NewConn(c)
	ok := false
	defer func() {
		if !ok {
			_ = p.Close()
		}
	}()
	code, _, err := p.ReadCodeLine(0)
	if err != nil {
		return nil, err
	}
	if code != 200 && code != 201 {
		return nil, fmt.Errorf("NNTP greeting rejected (%d)", code)
	}
	caps, err := n.capabilities(p)
	if err != nil {
		return nil, err
	}
	if n.Auth.enabled() {
		if err = n.authenticate(p); err != nil {
			return nil, err
		}
		caps, err = n.capabilities(p)
		if err != nil {
			return nil, err
		}
	}
	if caps["MODE-READER"] && !caps["READER"] {
		if err = p.PrintfLine("MODE READER"); err != nil {
			return nil, err
		}
		code, _, err = p.ReadCodeLine(0)
		if err != nil {
			return nil, err
		}
		if code != 200 && code != 201 {
			return nil, fmt.Errorf("NNTP reader mode rejected (%d)", code)
		}
		if _, err = n.capabilities(p); err != nil {
			return nil, err
		}
	}
	ok = true
	return p, nil
}

func (n NNTP) capabilities(p *textproto.Conn) (map[string]bool, error) {
	if err := p.PrintfLine("CAPABILITIES"); err != nil {
		return nil, err
	}
	code, _, err := p.ReadCodeLine(0)
	if err != nil {
		return nil, err
	}
	caps := map[string]bool{}
	if code == 500 || code == 501 || (code == 480 && n.Auth.enabled()) {
		return caps, nil
	}
	if code != 101 {
		return nil, fmt.Errorf("NNTP capabilities unavailable (%d)", code)
	}
	raw, err := io.ReadAll(io.LimitReader(p.DotReader(), 16385))
	if err != nil {
		return nil, err
	}
	if len(raw) > 16384 {
		return nil, errors.New("NNTP capability list too large")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			caps[strings.ToUpper(fields[0])] = true
		}
	}
	return caps, nil
}

func (n NNTP) authenticate(p *textproto.Conn) error {
	if err := p.PrintfLine("AUTHINFO USER %s", n.Auth.Username); err != nil {
		return err
	}
	code, _, err := p.ReadCodeLine(0)
	if err != nil {
		return errors.New("NNTP authentication interrupted")
	}
	if code == 381 {
		if err = p.PrintfLine("AUTHINFO PASS %s", n.Auth.Password); err != nil {
			return errors.New("NNTP authentication interrupted")
		}
		code, _, err = p.ReadCodeLine(0)
		if err != nil {
			return errors.New("NNTP authentication interrupted")
		}
	}
	if code != 281 {
		return fmt.Errorf("NNTP authentication rejected (%d): check the NNTP username and password settings", code)
	}
	n.trace("in", "281 authenticated")
	return nil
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

// ArchivePage scans a bounded article-number window. Next advances over holes;
// cached content and this cursor must be committed together by the caller.
type ArchivePage struct {
	Articles               []domain.Article
	Next, Low, High, Count int64
	More, Reset            bool
}

const ArchivePageSize = 64

func (n NNTP) ArticlesSince(ctx context.Context, after int64, limit int) (ArchivePage, error) {
	result := ArchivePage{Articles: []domain.Article{}}
	if after < 0 || limit < 1 || limit > 256 {
		return result, errors.New("invalid archive page cursor or limit")
	}
	p, err := n.connect(ctx)
	if err != nil {
		return result, err
	}
	defer p.Close()
	n.trace("out", "GROUP "+domain.Group)
	if err = p.PrintfLine("GROUP %s", domain.Group); err != nil {
		return result, err
	}
	_, summary, err := p.ReadCodeLine(211)
	if err != nil {
		return result, err
	}
	fields := strings.Fields(summary)
	if len(fields) < 4 || fields[3] != domain.Group {
		return result, errors.New("invalid GROUP response")
	}
	for i, target := range []*int64{&result.Count, &result.Low, &result.High} {
		*target, err = strconv.ParseInt(fields[i], 10, 64)
		if err != nil || *target < 0 {
			return result, errors.New("invalid GROUP article range")
		}
	}
	if result.Count > 0 && (result.Low < 1 || result.High < result.Low) {
		return result, errors.New("invalid GROUP article bounds")
	}
	result.Reset = after > result.High
	if result.Reset {
		after = 0
	}
	after = max(after, result.Low-1)
	result.Next = max(0, after)
	if result.Count == 0 || after >= result.High {
		return result, nil
	}
	end := after + min(int64(limit), result.High-after)
	n.trace("out", fmt.Sprintf("OVER %d-%d", after+1, end))
	if err = p.PrintfLine("OVER %d-%d", after+1, end); err != nil {
		return result, err
	}
	code, _, err := p.ReadCodeLine(0)
	if err != nil {
		return result, err
	}
	if code != 224 && code != 423 {
		return result, fmt.Errorf("NNTP overview rejected (%d)", code)
	}
	if code == 224 {
		raw, err := io.ReadAll(io.LimitReader(p.DotReader(), 256*4096+1))
		if err != nil {
			return result, err
		}
		if len(raw) > 256*4096 {
			return result, errors.New("NNTP overview page too large")
		}
		lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
		if len(lines) > limit {
			return result, errors.New("NNTP overview exceeds requested page")
		}
		seen := map[int64]bool{}
		for _, line := range lines {
			if line == "" {
				continue
			}
			columns := strings.Split(line, "\t")
			if len(columns) < 5 || len(line) > 4096 {
				return result, errors.New("invalid overview row")
			}
			number, err := strconv.ParseInt(columns[0], 10, 64)
			if err != nil || number <= after || number > end || seen[number] || !domain.ValidMessageID(columns[4]) {
				return result, errors.New("invalid overview identity or range")
			}
			seen[number] = true
			if err = p.PrintfLine("ARTICLE %d", number); err != nil {
				return result, err
			}
			code, _, err = p.ReadCodeLine(0)
			if err != nil {
				return result, err
			}
			if code == 423 || code == 430 {
				continue
			} // Expired between OVER and ARTICLE.
			if code != 220 {
				return result, fmt.Errorf("NNTP article %d rejected (%d)", number, code)
			}
			raw, err := io.ReadAll(io.LimitReader(p.DotReader(), MaxArticleBytes+1))
			if err != nil {
				return result, err
			}
			article, err := DecodeArticle(raw)
			if err != nil {
				return result, fmt.Errorf("article %d: %w", number, err)
			}
			if article.ID != columns[4] {
				return result, errors.New("NNTP article does not match overview identity")
			}
			result.Articles = append(result.Articles, article)
		}
	}
	result.Next = end
	result.More = end < result.High
	n.trace("in", fmt.Sprintf("220 · read %d article(s), through %d of %d", len(result.Articles), end, result.High))
	return result, nil
}

// Articles is the complete-reader convenience API. Gateways use ArticlesSince
// so each refresh performs bounded work and unchanged bodies are not reread.
func (n NNTP) Articles(ctx context.Context) ([]domain.Article, error) {
	result := []domain.Article{}
	var cursor int64
	for {
		page, err := n.ArticlesSince(ctx, cursor, ArchivePageSize)
		if err != nil {
			return nil, err
		}
		result = append(result, page.Articles...)
		if !page.More {
			return result, nil
		}
		if page.Next <= cursor {
			return nil, errors.New("archive cursor did not advance")
		}
		cursor = page.Next
	}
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
