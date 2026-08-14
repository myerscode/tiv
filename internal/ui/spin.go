package ui

import (
	"os"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
)

// Spin runs action while showing a spinner titled with title. The spinner
// is skipped when it can't or shouldn't render: quiet mode runs silently,
// and non-TTY environments (CI, piped stderr) log the title as a plain
// info line instead.
func Spin(title string, action func() error) error {
	if quiet || !term.IsTerminal(os.Stderr.Fd()) {
		if !quiet {
			Info(title)
		}
		return action()
	}

	model := spinModel{
		spinner: newSpinner(),
		title:   title,
		action:  action,
	}

	program := tea.NewProgram(model,
		tea.WithOutput(os.Stderr),
		tea.WithoutSignalHandler())

	final, err := program.Run()
	if err != nil {
		// The spinner failed to render. Run the work plainly instead.
		Info(title)
		return action()
	}

	return final.(spinModel).err
}

func newSpinner() spinner.Model {
	return spinner.New(
		spinner.WithSpinner(spinner.MiniDot),
		spinner.WithStyle(lipgloss.NewStyle().Foreground(brand)))
}

// spinModel is a minimal bubbletea model: tick the spinner until the
// action, running concurrently, reports done.
type spinModel struct {
	spinner spinner.Model
	title   string
	action  func() error
	err     error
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
	default:
		return m, nil
	}
}

func (m spinModel) View() string {
	return m.spinner.View() + " " + m.title
}
