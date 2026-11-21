//go:build windows

package record

import (
	"context"
	"errors"
	"io"
	"testing"
)

func TestRecordUnsupportedOnWindows(t *testing.T) {
	_, err := Record(context.Background(), Config{Cols: 80, Rows: 24, Output: io.Discard})
	var u ErrUnsupported
	if !errors.As(err, &u) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
	if err.Error() != UnsupportedMessage {
		t.Errorf("message %q", err.Error())
	}
}
