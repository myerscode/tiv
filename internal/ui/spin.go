package ui

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
)

// Spin runs action while showing a spinner titled with title. Pressing
// ctrl+c cancels the context handed to action, so the work underneath
// (e.g. a terraform subprocess) stops too. The spinner is skipped when it
// can't or shouldn't render: quiet mode runs silently, and non-TTY
// environments (CI, piped stderr) log the title as a plain info line.
func Spin(ctx context.Context, title string, action func(context.Context) error) error {
	if quiet || !term.IsTerminal(os.Stderr.Fd()) {
		if !quiet {
			Info(title)
		}
		return action(ctx)
	}

	actionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var started atomic.Bool
	model := spinModel{
		spinner: newSpinner(),
		title:   title,
		cancel:  cancel,
		action: func() error {
			started.Store(true)
			return action(actionCtx)
		},
	}

	program := tea.NewProgram(model,
		tea.WithOutput(os.Stderr),
		tea.WithoutSignalHandler())

	final, err := program.Run()
	if err != nil {
		if started.Load() {
			// The action already ran (or is finishing); never run it twice.
			return fmt.Errorf("spinner failed mid-run: %v", err)
		}
		// The spinner failed before doing any work. Run it plainly instead.
		Info(title)
		return action(ctx)
	}

	m, ok := final.(spinModel)
	if !ok {
		return fmt.Errorf("unexpected spinner model %T", final)
	}
	return m.err
}

func newSpinner() spinner.Model {
	return spinner.New(
		spinner.WithSpinner(spinner.MiniDot),
		spinner.WithStyle(lipgloss.NewStyle().Foreground(ColorBrand)))
}

// spinModel is a minimal bubbletea model: tick the spinner until the
// action, running concurrently, reports done. ctrl+c cancels the action's
// context and keeps spinning until the action acknowledges by returning.
type spinModel struct {
	spinner    spinner.Model
	title      string
	action     func() error
	cancel     context.CancelFunc
	cancelling bool
	err        error
}

type spinDoneMsg struct{ err error }

func (m spinModel) Init() tea.Cmd {
	return tea.Batch(
		m.spinner.Tick,
		func() tea.Msg { return spinDoneMsg{err: m.action()} },
	)
}

func (m spinModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinDoneMsg:
		m.err = msg.err
		return m, tea.Quit
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			m.cancelling = true
			m.cancel()
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m spinModel) View() string {
	title := m.title
	if m.cancelling {
		title += " (cancelling…)"
	}
	return m.spinner.View() + " " + title
}
