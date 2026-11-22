package tui

import (
	"regexp"
	"strings"
	"time"

	"spindle.local/spindle/internal/domain"
)

const contextDelimiter = "\n\n--- Context from "

// archiveSourceLine matches one source line of an archive body, as written by
// the workspace outbox: "[15:04:05 UTC] author: text".
var archiveSourceLine = regexp.MustCompile(`^\[(\d\d:\d\d:\d\d) UTC\] ([^:\s]+): (.*)$`)

// sourceRows shows the original conversation of a decision the way the live
// room shows messages: a head row "author  15:04" in local time, the wrapped
// text below, and a blank row between sources.
func (m model) sourceRows(a domain.Article, inner int) []string {
	_, context, ok := strings.Cut(a.Body, contextDelimiter)
	if !ok {
		return []string{tone("ORIGINAL CONVERSATION", memoryColor), m.highlight("No original source text is attached to this article.", inner, "")}
	}
	delimiter, rest, _ := strings.Cut(context, "\n")
	channel := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(delimiter), "---"))
	if channel == "" && len(a.Sources) > 0 {
		channel = a.Sources[0].Channel
	}
	title := "ORIGINAL CONVERSATION"
	if channel != "" {
		title += " · " + channel
	}
	rows := []string{tone(plainClip(title, inner), memoryColor)}
	add := func(author string, at time.Time, text string) {
		rows = append(rows, "", tone(plainClip(domain.Clean(author)+"  "+at.Local().Format("15:04"), inner), mutedColor))
		for _, line := range strings.Split(m.highlight(text, inner-2, ""), "\n") {
			rows = append(rows, "  "+line)
		}
	}
	if len(a.Sources) > 0 {
		for _, item := range a.Sources {
			add(item.Author, item.Time, item.Text)
		}
		return rows
	}
	// Older articles carry only the body, whose times are UTC with no date. The
	// article's own date is used as the day, so a source written just before
	// midnight UTC can be shown a day off.
	day := a.Time.UTC()
	for _, line := range strings.Split(rest, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if p := archiveSourceLine.FindStringSubmatch(line); p != nil {
			if clock, err := time.Parse("15:04:05", p[1]); err == nil {
				at := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, time.UTC)
				add(p[2], at, p[3])
				continue
			}
		}
		rows = append(rows, "", m.highlight(line, inner, ""))
	}
	return rows
}
