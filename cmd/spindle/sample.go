package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/workspace"
)

// sampleMarker records which study sample a data folder holds. It is written
// after seeding finishes, so its presence means the sample is complete.
const sampleMarker = "sample.json"

func validateSample(name string) error {
	if name == "" {
		return nil
	}
	if _, ok := lab.LookupSample(name); !ok {
		return fmt.Errorf("unknown sample %q; valid samples: %s", name, strings.Join(lab.SampleNames(), ", "))
	}
	return nil
}

// sampleDataDir keeps each study sample apart from the normal demo and from
// the other sample, so a study run never mixes with a person's own data.
func sampleDataDir(sample string) string {
	name := "demo-sample-" + sample
	if base, err := os.UserConfigDir(); err == nil {
		return filepath.Join(base, "spindle", name)
	}
	return "." + name
}

// seedDemo fills a fresh demo folder. Without a sample it keeps the original
// five-message seed. With one, it seeds once: a folder that already holds the
// same sample is reused, and anything else is refused rather than mixed.
func seedDemo(ctx context.Context, w *workspace.Workspace, irc *lab.IRC, data, sample string) error {
	if sample == "" {
		if len(w.Snapshot().Messages) == 0 {
			return lab.Seed(ctx, irc.Endpoint())
		}
		return nil
	}
	marker := filepath.Join(data, sampleMarker)
	raw, err := os.ReadFile(marker)
	switch {
	case err == nil:
		var have struct {
			Sample string `json:"sample"`
		}
		if json.Unmarshal(raw, &have) != nil || have.Sample == "" {
			return fmt.Errorf("%s in %s is unreadable; use a fresh --data folder", sampleMarker, data)
		}
		if have.Sample != sample {
			return fmt.Errorf("%s holds the %q sample; use a fresh --data folder for %q", data, have.Sample, sample)
		}
		return nil
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if len(w.Snapshot().Messages) > 0 {
		return fmt.Errorf("%s already holds a conversation; use a fresh --data folder for the %q sample", data, sample)
	}
	s, _ := lab.LookupSample(sample)
	// An article time has one-second precision and the decisions list newest
	// first, ties broken by random ID. Each save waits for the clock second
	// after the previous save, so the display order is the table order reversed.
	var lastSecond time.Time
	save := func(ctx context.Context, operationID string, ids []string, title, summary string) error {
		events, err := waitForEvents(ctx, w, ids)
		if err != nil {
			return err
		}
		if _, err := pollUntil(ctx, func() bool { return time.Now().Truncate(time.Second).After(lastSecond) }); err != nil {
			return err
		}
		_, err = w.Resurrect(ctx, operationID, nil, title, summary, workspace.ResurrectionOptions{SourceEventIDs: events})
		lastSecond = time.Now().Truncate(time.Second)
		return err
	}
	if err := lab.SeedSample(ctx, irc, sample, save); err != nil {
		return err
	}
	// Wait until the workspace has received every line and each room announcement.
	if _, err := pollUntil(ctx, func() bool { return len(w.Snapshot().Messages) >= len(s.Lines)+len(s.History) }); err != nil {
		return fmt.Errorf("the sample chat did not arrive: %w", err)
	}
	out, err := json.Marshal(map[string]string{"sample": sample})
	if err != nil {
		return err
	}
	return os.WriteFile(marker, out, 0o600)
}

// waitForEvents maps IRC message IDs to the workspace's source event IDs, once
// the workspace has received those messages from the server.
func waitForEvents(ctx context.Context, w *workspace.Workspace, ids []string) ([]string, error) {
	var events []string
	_, err := pollUntil(ctx, func() bool {
		known := map[string]string{}
		for _, m := range w.Snapshot().Messages {
			known[m.ID] = m.EventID
		}
		events = events[:0]
		for _, id := range ids {
			if known[id] == "" {
				return false
			}
			events = append(events, known[id])
		}
		return true
	})
	return append([]string(nil), events...), err
}

func pollUntil(ctx context.Context, ok func() bool) (bool, error) {
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for !ok() {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-timeout.C:
			return false, errors.New("timed out waiting for the workspace")
		case <-time.After(10 * time.Millisecond):
		}
	}
	return true, nil
}
