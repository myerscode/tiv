// Package console renders a view.Report as an interactive terminal UI: a
// dependency-layered graph of columns you can walk with the arrow keys,
// expanding any resource in place to read its attributes, plus a flat list, a
// module-grouped reading of the same report, filters, and search.
//
// It is the terminal counterpart to internal/server. Both take a ready
// view.Report and only render it: the view model stays authoritative for
// what is shown, and this package owns geometry alone — layering, windowing,
// and connector routing. Styling comes from internal/ui, so terminal output
// matches the rest of the CLI.
package console

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/view"
)

// Resource modes, taken from the canonical state representation rather than
// spelled out here, so a typo fails to compile instead of silently never
// matching.
const (
	modeManaged = string(tfjson.ManagedResourceMode)
	modeData    = string(tfjson.DataResourceMode)
)

// Run renders a report as an interactive terminal UI, blocking until the
// user quits.
func Run(ctx context.Context, report *view.Report) error {
	if report.Plan == nil && report.State == nil {
		return fmt.Errorf("the report has neither plan nor state to show")
	}
	if !term.IsTerminal(os.Stdout.Fd()) {
		return fmt.Errorf("the console report needs an interactive terminal; drop --console to open the report in the browser")
	}

	sanitize(reflect.ValueOf(report))

	program := tea.NewProgram(newModel(report), tea.WithContext(ctx))
	_, err := program.Run()
	if errors.Is(err, tea.ErrProgramKilled) || errors.Is(err, tea.ErrInterrupted) {
		return nil // context cancellation (ctrl+c via signal) is a clean quit
	}
	return err
}

// keyMap is the console keymap. Bindings carry their own help text, so the
// footer hints and the ? overlay cannot drift from what the keys do.
type keyMap struct {
	Up, Down, Left, Right key.Binding
	Top, Bottom           key.Binding
	Expand                key.Binding
	ToggleView            key.Binding
	FilterMode            key.Binding
	FilterProvider        key.Binding
	ShowUnchanged         key.Binding
	ToggleAffected        key.Binding
	Search                key.Binding
	NextMatch, PrevMatch  key.Binding
	Collapse              key.Binding
	Help                  key.Binding
	Close                 key.Binding
	Quit                  key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		Up:             key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:           key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Left:           key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "to dependency")),
		Right:          key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "to dependent")),
		Top:            key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g", "top")),
		Bottom:         key.NewBinding(key.WithKeys("G", "end"), key.WithHelp("G", "bottom")),
		Expand:         key.NewBinding(key.WithKeys("space", "enter"), key.WithHelp("space", "attributes")),
		ToggleView:     key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "graph/list/modules")),
		FilterMode:     key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "kind")),
		FilterProvider: key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "provider")),
		ShowUnchanged:  key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "unchanged")),
		ToggleAffected: key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "affected")),
		Search:         key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		NextMatch:      key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "next match")),
		PrevMatch:      key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "previous match")),
		Collapse:       key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "collapse all")),
		Help:           key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Close:          key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "dismiss")),
		Quit:           key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	}
}

// ShortHelp lists the hints shown in the footer.
func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Expand, k.ToggleView, k.Search, k.FilterMode, k.FilterProvider, k.Help, k.Quit}
}

// FullHelp lists the columns of the ? overlay.
func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Left, k.Right, k.Top, k.Bottom},
		{k.Expand, k.Collapse, k.ToggleView},
		{k.Search, k.NextMatch, k.PrevMatch},
		{k.FilterMode, k.FilterProvider, k.ShowUnchanged, k.ToggleAffected},
		{k.Help, k.Close, k.Quit},
	}
}
