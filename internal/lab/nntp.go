package lab

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/wire"
)

type News struct {
	listener   net.Listener
	path       string
	mu         sync.Mutex
	articles   []domain.Article
	clients    map[net.Conn]bool
	wg         sync.WaitGroup
	acceptDone chan struct{}
}

func StartNews(path string) (*News, error) { return StartNewsAt(path, "127.0.0.1:0") }

// StartNewsAt starts the fixture on addr ("host:port") with the articles saved
// in path. It lets a test restart the server on the address a workspace already
// uses. The host must be a loopback IP address.
func StartNewsAt(path, addr string) (*News, error) {
	if err := requireLoopback(addr); err != nil {
		return nil, err
	}
	s := &News{path: path, articles: []domain.Article{}, clients: map[net.Conn]bool{}, acceptDone: make(chan struct{})}
	if err := domain.LoadJSON(path, &s.articles); err != nil {
		return nil, err
	}
	for _, a := range s.articles {
		if err := wire.ValidateArticle(a); err != nil {
			return nil, fmt.Errorf("invalid saved article: %w", err)
		}
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s.listener = l
	go func() {
		defer close(s.acceptDone)
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			s.mu.Lock()
			s.clients[c] = true
			s.mu.Unlock()
			s.wg.Add(1)
			go s.serve(c)
		}
	}()
	return s, nil
}
func (s *News) Endpoint() string { return "nntp://" + s.listener.Addr().String() }
func (s *News) Close() {
	_ = s.listener.Close()
	<-s.acceptDone
	s.mu.Lock()
	for c := range s.clients {
		_ = c.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// all returns the current articles without copying them. post never edits
// s.articles in place: it builds a new slice and swaps it in, so a caller may
// read the returned slice after the lock is released. The capacity is clipped
// so an append by a caller cannot write into the shared array. Copying here
// made every ARTICLE command O(n), and a full sync O(n²).
func (s *News) all() []domain.Article {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.articles[:len(s.articles):len(s.articles)]
}

func (s *News) post(a domain.Article) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, old := range s.articles {
		if old.ID == a.ID {
			old.Time = a.Time
			if reflect.DeepEqual(old, a) {
				return nil
			}
			return errors.New("Message-ID already exists with different content")
		}
	}
	next := append(append([]domain.Article(nil), s.articles...), a)
	if err := domain.SaveJSON(s.path, next); err != nil {
		return err
	}
	s.articles = next
	return nil
}

func (s *News) serve(c net.Conn) {
	defer s.wg.Done()
	defer c.Close()
	defer func() { s.mu.Lock(); delete(s.clients, c); s.mu.Unlock() }()
	reader := bufio.NewReaderSize(c, 4096)
	writer := textproto.NewWriter(bufio.NewWriter(c))
	dotReader := textproto.NewReader(reader)
	send := func(code int, text string) { _ = writer.PrintfLine("%d %s", code, text) }
	send(200, "Spindle local NNTP lab; posting allowed")
	groupSelected := false
	for {
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		line, err := wire.ReadCommand(reader)
		if err != nil {
			return
		}
		command, arg, _ := strings.Cut(line, " ")
		command = strings.ToUpper(command)
		switch command {
		case "CAPABILITIES":
			send(101, "Capability list follows")
			w := writer.DotWriter()
			_, _ = io.WriteString(w, "VERSION 2\nREADER\nPOST\nOVER\nLIST ACTIVE\n")
			_ = w.Close()
		case "MODE":
			send(200, "Reader mode")
		case "QUIT":
			send(205, "Closing connection")
			return
		case "LIST":
			articles := s.all()
			send(215, "List follows")
			w := writer.DotWriter()
			low := 0
			if len(articles) > 0 {
				low = 1
			}
			_, _ = fmt.Fprintf(w, "%s %d %d y\n", domain.Group, len(articles), low)
			_ = w.Close()
		case "GROUP":
			if arg != domain.Group {
				send(411, "No such newsgroup")
				continue
			}
			groupSelected = true
			articles := s.all()
			low := 0
			if len(articles) > 0 {
				low = 1
			}
			send(211, fmt.Sprintf("%d %d %d %s", len(articles), low, len(articles), domain.Group))
		case "OVER":
			if !groupSelected {
				send(412, "Select a group first")
				continue
			}
			articles := s.all()
			lo, hi := 1, len(articles)
			if arg != "" {
				l, h, _ := strings.Cut(arg, "-")
				lo, _ = strconv.Atoi(l)
				if h != "" {
					hi, _ = strconv.Atoi(h)
				} else {
					hi = lo
				}
			}
			if lo < 1 {
				lo = 1
			}
			if hi > len(articles) {
				hi = len(articles)
			}
			send(224, "Overview follows")
			w := writer.DotWriter()
			for i := lo - 1; i < hi; i++ {
				a := articles[i]
				_, _ = fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%d\t%d\n", i+1, a.Subject, a.Author, a.Time.Format(time.RFC1123Z), a.ID, strings.Join(a.References, " "), len(wire.EncodeArticle(a)), strings.Count(a.Body, "\n")+1)
			}
			_ = w.Close()
		case "ARTICLE", "HEAD", "BODY":
			articles := s.all()
			index := -1
			if strings.HasPrefix(arg, "<") {
				for i, a := range articles {
					if a.ID == arg {
						index = i
						break
					}
				}
			} else {
				if !groupSelected {
					send(412, "Select a group first")
					continue
				}
				num, e := strconv.Atoi(arg)
				if e == nil {
					index = num - 1
				}
			}
			if index < 0 || index >= len(articles) {
				send(430, "No such article")
				continue
			}
			a := articles[index]
			raw := wire.EncodeArticle(a)
			code := 220
			if command == "HEAD" {
				raw = []byte(strings.SplitN(string(raw), "\r\n\r\n", 2)[0])
				code = 221
			}
			if command == "BODY" {
				raw = []byte(strings.SplitN(string(raw), "\r\n\r\n", 2)[1])
				code = 222
			}
			send(code, fmt.Sprintf("%d %s", index+1, a.ID))
			w := writer.DotWriter()
			_, _ = w.Write(raw)
			_ = w.Close()
		case "POST":
			send(340, "Send article; end with a dot on its own line")
			raw, e := io.ReadAll(io.LimitReader(dotReader.DotReader(), wire.MaxArticleBytes+1))
			if e != nil {
				return
			}
			if len(raw) > wire.MaxArticleBytes {
				send(441, "Article too large")
				return
			}
			a, e := wire.DecodeArticle(raw)
			if e == nil {
				e = s.post(a)
			}
			if e != nil {
				send(441, "Posting failed: "+domain.Clean(e.Error()))
				continue
			}
			send(240, "Article received "+a.ID)
		default:
			send(500, "Command not supported by local lab")
		}
	}
}
