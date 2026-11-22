package lab

import (
	"context"
	"fmt"
	"strings"
	"time"

	"spindle.local/spindle/internal/wire"
)

// SampleLine is one chat message. When is "YYYY-MM-DD HH:MM" in UTC.
type SampleLine struct{ When, Nick, Text string }

// SampleDecision is a decision saved from some of the sample's lines. Sources
// are indexes into Sample.Lines. Through is the last line of the discussion
// the decision came from; the decision is saved after that line is sent.
type SampleDecision struct {
	Title, Summary string
	Sources        []int
	Through        int
}

// Sample is one fictional study discussion. Lines[:HistoryLines] is the
// history, whose decisions are saved while seeding. Lines[HistoryLines:] is
// the live chat. Live is the decision a participant should save; it is never
// saved by the seed. Target is the History entry task 1 asks about.
//
// This table is the only source of the seeded chat, the saved decisions and
// docs/study/<name>.txt. Edit it, then run
// `go test ./internal/lab -run Transcript -update`.
type Sample struct {
	Name         string
	Lines        []SampleLine
	HistoryLines int
	History      []SampleDecision
	Target       int
	Live         SampleDecision
}

var samples = []Sample{sampleRetry, sampleCache}

// SampleNames lists the valid values of `spindle demo --sample`.
func SampleNames() []string {
	names := make([]string, len(samples))
	for i, s := range samples {
		names[i] = s.Name
	}
	return names
}

func LookupSample(name string) (Sample, bool) {
	for _, s := range samples {
		if s.Name == name {
			return s, true
		}
	}
	return Sample{}, false
}

// Transcript renders the lines as plain text, one "[date time] nick: text"
// line per message, with nothing that marks a decision.
func (s Sample) Transcript() string {
	var b strings.Builder
	for _, l := range s.Lines {
		fmt.Fprintf(&b, "[%s] %s: %s\n", l.When, l.Nick, l.Text)
	}
	return b.String()
}

// SaveFunc saves a decision from the given IRC message IDs through the real
// workspace save path. It returns when the decision is in the archive.
type SaveFunc func(ctx context.Context, operationID string, messageIDs []string, title, summary string) error

// SeedSample sends a sample's chat through real IRC clients, stamped with the
// table's times, and saves its history decisions with save. Messages carry
// the author's nick and are never presented as anything but sample data.
func SeedSample(ctx context.Context, irc *IRC, name string, save SaveFunc) error {
	s, ok := LookupSample(name)
	if !ok {
		return fmt.Errorf("unknown sample %q", name)
	}
	defer irc.SetClock(nil)
	clients := map[string]*wire.IRCClient{}
	for _, l := range s.Lines {
		if clients[l.Nick] != nil {
			continue
		}
		c, err := wire.ConnectIRC(ctx, irc.Endpoint(), l.Nick, nil, nil, nil)
		if err != nil {
			return err
		}
		defer c.Close()
		clients[l.Nick] = c
	}
	at := func(i int) (time.Time, error) {
		return time.ParseInLocation("2006-01-02 15:04", s.Lines[i].When, time.UTC)
	}
	ids := make([]string, len(s.Lines))
	next := 0
	for i, l := range s.Lines {
		when, err := at(i)
		if err != nil {
			return err
		}
		irc.SetClock(func() time.Time { return when })
		m, err := clients[l.Nick].Send(ctx, l.Text, "sample", requestID(name, i))
		if err != nil {
			return err
		}
		ids[i] = m.ID
		if next < len(s.History) && s.History[next].Through == i {
			d := s.History[next]
			picked := make([]string, len(d.Sources))
			for j, src := range d.Sources {
				picked[j] = ids[src]
			}
			// The room announcement of the save is stamped just after the discussion.
			irc.SetClock(func() time.Time { return when.Add(time.Minute) })
			if err := save(ctx, fmt.Sprintf("sample-%s-decision-%d", name, next+1), picked, d.Title, d.Summary); err != nil {
				return fmt.Errorf("saving %q: %w", d.Title, err)
			}
			next++
		}
	}
	return nil
}

func requestID(name string, i int) string { return fmt.Sprintf("sample-%s-line-%02d", name, i) }

// day is one history discussion that ends in a saved decision. Sources are
// indexes into Lines, counted within the day.
type day struct {
	Lines          []SampleLine
	Sources        []int
	Title, Summary string
}

// build joins the history days and the live chat into one Sample.
func build(name string, target int, days []day, live []SampleLine, liveSources []int, liveTitle, liveSummary string) Sample {
	s := Sample{Name: name, Target: target}
	for _, d := range days {
		start := len(s.Lines)
		s.Lines = append(s.Lines, d.Lines...)
		decision := SampleDecision{Title: d.Title, Summary: d.Summary, Through: len(s.Lines) - 1}
		for _, i := range d.Sources {
			decision.Sources = append(decision.Sources, start+i)
		}
		s.History = append(s.History, decision)
	}
	s.HistoryLines = len(s.Lines)
	s.Lines = append(s.Lines, live...)
	s.Live = SampleDecision{Title: liveTitle, Summary: liveSummary}
	for _, i := range liveSources {
		s.Live.Sources = append(s.Live.Sources, s.HistoryLines+i)
	}
	s.Live.Through = len(s.Lines) - 1
	return s
}

func m(when, nick, text string) SampleLine { return SampleLine{When: when, Nick: nick, Text: text} }
