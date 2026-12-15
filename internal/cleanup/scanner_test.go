package cleanup

import (
	"context"
	"errors"
	"io"
	"testing"
)

func TestReadStopsWhenCanceled(t *testing.T) {
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() }) // lets the pending scan finish
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := newScanner(r).Read(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}
