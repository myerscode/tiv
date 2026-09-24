package ui_test

import (
	"image/color"
	"testing"

	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
)

// rgba reduces a colour to its channels, so two colours compare by what they
// look like rather than by whichever type lipgloss happened to build them as.
func rgba(c color.Color) [4]uint32 {
	r, g, b, a := c.RGBA()
	return [4]uint32{r, g, b, a}
}

func sameColor(a, b color.Color) bool { return rgba(a) == rgba(b) }

func TestActionColor(t *testing.T) {
	t.Parallel()

	// Every action a plan can take has a colour of its own, so a reader can
	// tell them apart at a glance.
	known := view.PlanActions
	for i, action := range known {
		if ui.ActionColor(action) == nil {
			t.Fatalf("ActionColor(%q) = nil", action)
		}
		for _, other := range known[i+1:] {
			if sameColor(ui.ActionColor(action), ui.ActionColor(other)) {
				t.Errorf("ActionColor(%q) and ActionColor(%q) are the same colour", action, other)
			}
		}
	}

	// A read refreshes a data source, so it shares the data source colour.
	if !sameColor(ui.ActionColor(view.ActionRead), ui.ModeColor("data")) {
		t.Error("ActionColor(read) should match ModeColor(data)")
	}

	// Anything that is not an action falls back to the muted colour, and so
	// never masquerades as one of the real actions.
	for _, unknown := range []string{"", view.ActionNoop, "bogus"} {
		got := ui.ActionColor(unknown)
		if !sameColor(got, ui.ColorMuted) {
			t.Errorf("ActionColor(%q) should be the muted colour", unknown)
		}
		for _, action := range known {
			if sameColor(got, ui.ActionColor(action)) {
				t.Errorf("ActionColor(%q) collides with ActionColor(%q)", unknown, action)
			}
		}
	}
}

func TestModeColor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode string
		want color.Color
	}{
		{name: "data source", mode: "data", want: ui.ColorData},
		{name: "managed resource", mode: "managed", want: ui.ColorManaged},
		{name: "empty mode is treated as managed", mode: "", want: ui.ColorManaged},
		{name: "unknown mode is treated as managed", mode: "bogus", want: ui.ColorManaged},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ui.ModeColor(tt.mode); !sameColor(got, tt.want) {
				t.Errorf("ModeColor(%q) = %v, want %v", tt.mode, rgba(got), rgba(tt.want))
			}
		})
	}

	if sameColor(ui.ColorData, ui.ColorManaged) {
		t.Error("data sources and managed resources must not share a colour")
	}
}

// TestApplyTheme mutates the package's colours and styles, so it runs
// sequentially and restores the default theme afterwards.
func TestApplyTheme(t *testing.T) {
	t.Cleanup(func() { ui.ApplyTheme(true) })

	ui.ApplyTheme(true)
	dark := map[string]color.Color{
		"managed": ui.ColorManaged, "data": ui.ColorData, "muted": ui.ColorMuted,
		"create": ui.ColorCreate, "delete": ui.ColorDelete,
	}
	darkLabel := ui.Style.Label.Render("Source:")

	ui.ApplyTheme(false)
	for name, was := range dark {
		now := map[string]color.Color{
			"managed": ui.ColorManaged, "data": ui.ColorData, "muted": ui.ColorMuted,
			"create": ui.ColorCreate, "delete": ui.ColorDelete,
		}[name]
		if sameColor(was, now) {
			t.Errorf("%s colour did not change between dark and light themes", name)
		}
	}
	if ui.Style.Label.Render("Source:") == darkLabel {
		t.Error("styles were not rebuilt for the light theme")
	}

	// The relationships the rest of the code relies on hold in both themes.
	if sameColor(ui.ColorData, ui.ColorManaged) {
		t.Error("light theme: data and managed share a colour")
	}
	if !sameColor(ui.ActionColor(view.ActionRead), ui.ColorData) {
		t.Error("light theme: read no longer matches the data colour")
	}
}
