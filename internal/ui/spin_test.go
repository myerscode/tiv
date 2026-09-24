package ui_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/charmbracelet/x/term"
	"github.com/myerscode/tiv/internal/ui"
)

// Spin and Configure share process-wide state (the quiet flag, the logger),
// so these tests run sequentially and restore the defaults afterwards. Under
// go test stderr is a pipe, which is the non-terminal path they exercise; on a
// real terminal they skip rather than spin.

var errAction = errors.New("terraform exploded")

func TestSpin_notATerminal(t *testing.T) {
	requireNoTerminal(t)
	t.Cleanup(func() { ui.Configure(false, false) })
	ui.Configure(false, false)

	var ran bool
	err := ui.Spin(t.Context(), "doing the thing", func(ctx context.Context) error {
		ran = true
		if ctx.Err() != nil {
			t.Errorf("action received a context that was already done: %v", ctx.Err())
		}
		return errAction
	})

	if !ran {
		t.Fatal("Spin did not run the action")
	}
	if !errors.Is(err, errAction) {
		t.Errorf("Spin() = %v, want the action's own error back unchanged", err)
	}
}

func TestSpin_cancelledContextReachesAction(t *testing.T) {
	requireNoTerminal(t)
	t.Cleanup(func() { ui.Configure(false, false) })
	ui.Configure(false, false)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := ui.Spin(ctx, "doing the thing", func(ctx context.Context) error {
		// The work underneath (a terraform subprocess) must see the
		// cancellation so it can stop.
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Spin() = %v, want the cancellation to reach the action", err)
	}
}

func TestSpin_quiet(t *testing.T) {
	requireNoTerminal(t)
	t.Cleanup(func() { ui.Configure(false, false) })

	// Quiet mode never draws a spinner and never logs the title; it just runs
	// the work.
	ui.Configure(false, true)

	var ran bool
	if err := ui.Spin(t.Context(), "doing the thing", func(context.Context) error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("Spin() unexpected error: %v", err)
	}
	if !ran {
		t.Fatal("Spin did not run the action in quiet mode")
	}
}

func requireNoTerminal(t *testing.T) {
	t.Helper()
	if term.IsTerminal(os.Stderr.Fd()) {
		t.Skip("stderr is a terminal; the spinner would draw and this test covers the plain path")
	}
}
