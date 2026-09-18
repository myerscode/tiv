package ui_test

import (
	"testing"

	"github.com/myerscode/tiv/internal/ui"
)

func TestPlural(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		count int
		want  string
	}{
		{name: "one is singular", count: 1, want: "resource"},
		{name: "zero is plural", count: 0, want: "resources"},
		{name: "many is plural", count: 2, want: "resources"},
		{name: "negative is plural", count: -1, want: "resources"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ui.Plural(tt.count, "resource"); got != tt.want {
				t.Errorf("Plural(%d, %q) = %q, want %q", tt.count, "resource", got, tt.want)
			}
		})
	}
}
