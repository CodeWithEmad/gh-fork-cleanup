package cleanup

import (
	"bufio"
	"context"
	"fmt"
	"io"
)

// scanner is a wrapper around [bufio.Scanner] that allows reading input with context cancellation.
type scanner struct {
	*bufio.Scanner
}

func newScanner(r io.Reader) *scanner {
	return &scanner{Scanner: bufio.NewScanner(r)}
}

// Read reads the next line, respecting the provided context.
// It returns an error if the context is canceled or if there is an error scanning the input.
func (s *scanner) Read(ctx context.Context) error {
	// bufio.Scanner cannot be canceled, so scan in a goroutine. The channel is
	// buffered so the goroutine can finish even if nobody is waiting anymore.
	scanned := make(chan error, 1)
	go func() {
		s.Scan()
		scanned <- s.Err()
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-scanned:
		if err != nil {
			return fmt.Errorf("error scanning input: %w", err)
		}
		return nil
	}
}
