package console_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/myerscode/tiv/internal/console"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/view"
)

// The console has no timers and no asynchronous work beyond the search
// cursor's blink, so a test never needs to wait for anything: it sends every
// key, then q, and reads the frame the program was showing when it quit.
// FinalModel blocks until Run returns and messages are handled in order, so
// the frame reflects every key with no polling.

const (
	width  = 120
	height = 40
)

// start runs the console for a report at the standard size.
func start(t *testing.T, report *view.Report, opts ...teatest.TestOption) *teatest.TestModel {
	t.Helper()
	opts = append([]teatest.TestOption{teatest.WithInitialTermSize(width, height)}, opts...)
	return teatest.NewTestModel(t, console.NewModel(report), opts...)
}

// press sends one key. Printable keys carry their text, as a terminal would
// send them; named keys such as enter and escape use their code alone.
func press(tm *teatest.TestModel, keys ...string) {
	for _, k := range keys {
		switch k {
		case "enter":
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "esc":
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
		case "space":
			tm.Send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		default:
			for _, r := range k {
				tm.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		}
	}
}

// frame quits the program and returns what was on screen, with styling
// stripped so tests read it the way a person would.
func frame(t *testing.T, tm *teatest.TestModel) string {
	t.Helper()
	press(tm, "q")
	model := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second))
	return ansi.Strip(model.View().Content)
}

func TestConsole_stateRendersReport(t *testing.T) {
	t.Parallel()

	tm := start(t, fixtures.StateReport(t, "Venti"))
	f := frame(t, tm)

	for _, want := range []string{
		"state console",
		"26 resources",
		"3 data sources",
		"5 outputs",
		"resource",
		"data source",
		"depends on",
		"used by",
		"aws_budgets_budget.monthly",
	} {
		if !strings.Contains(f, want) {
			t.Errorf("frame is missing %q", want)
		}
	}
	if !strings.Contains(f, "┏") {
		t.Error("no card is drawn as selected")
	}
}
