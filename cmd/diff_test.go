package cmd_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// headPlan writes a copy of the Short plan with one planned value changed, and
// returns its path and the address of the changed resource.
func headPlan(t *testing.T) (string, string) {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, sample(t, "plan.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	for _, rc := range doc["resource_changes"].([]any) {
		change := rc.(map[string]any)
		actions := change["change"].(map[string]any)["actions"].([]any)
		after, ok := change["change"].(map[string]any)["after"].(map[string]any)
		if !ok || len(actions) != 1 || actions[0] != "create" {
			continue
		}
		for key, value := range after {
			if s, isString := value.(string); isString && s != "" {
				after[key] = s + "-head"
				path := filepath.Join(t.TempDir(), "head.json")
				body, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, body, 0o600); err != nil {
					t.Fatal(err)
				}
				return path, change["address"].(string)
			}
		}
	}
	t.Fatal("the Short plan has no created resource with a string attribute")
	return "", ""
}

type comparisonJSON struct {
	Added   []struct{ Address string } `json:"added"`
	Removed []struct{ Address string } `json:"removed"`
	Changed []struct {
		Address    string `json:"address"`
		Attributes []struct {
			Path string `json:"path"`
		} `json:"attributes"`
	} `json:"changed"`
	Same int `json:"same"`
}

func diffJSON(t *testing.T, base, head string) comparisonJSON {
	t.Helper()
	out, err := runTivOut(t, "diff", base, head, "--json")
	if err != nil {
		t.Fatalf("tiv diff --json: %v", err)
	}
	var c comparisonJSON
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, out)
	}
	return c
}

func TestDiff_reportsAChangedValue(t *testing.T) {
	head, address := headPlan(t)
	c := diffJSON(t, sample(t, "plan.json"), head)

	if len(c.Added)+len(c.Removed) != 0 || len(c.Changed) != 1 {
		t.Fatalf("comparison = %+v, want exactly one change planned differently", c)
	}
	if c.Changed[0].Address != address || len(c.Changed[0].Attributes) != 1 {
		t.Errorf("changed = %+v, want %s with one attribute", c.Changed[0], address)
	}
}

func TestDiff_acceptsASavedPlanReport(t *testing.T) {
	saved := save(t, "plan")
	c := diffJSON(t, saved, sample(t, "plan.json"))
	if len(c.Added)+len(c.Removed)+len(c.Changed) != 0 || c.Same == 0 {
		t.Errorf("a saved plan report differs from the plan it came from: %+v", c)
	}
}

func TestDiff_refusesBadInput(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "one plan", args: []string{"diff", "a.json"}, want: "accepts 2 arg(s)"},
		{name: "missing base", args: []string{"diff", filepath.Join(t.TempDir(), "missing.json"), sample(t, "plan.json")}, want: "base: reading"},
		{name: "state as head", args: []string{"diff", sample(t, "plan.json"), sample(t, "state.json")}, want: "cannot compare a plan with a state"},
		{name: "saved state report", args: []string{"diff", save(t, "state"), sample(t, "plan.json")}, want: "cannot compare a state with a plan"},
		{name: "two formats", args: []string{"diff", sample(t, "plan.json"), sample(t, "plan.json"), "--json", "--markdown"}, want: "none of the others can be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runTivOut(t, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestDiff_writesMarkdownAndText(t *testing.T) {
	head, address := headPlan(t)
	base := sample(t, "plan.json")

	md, err := runTivOut(t, "diff", base, head, "--markdown")
	if err != nil {
		t.Fatalf("tiv diff --markdown: %v", err)
	}
	if !strings.HasPrefix(md, "# Plan comparison") || !strings.Contains(md, "### `"+address+"`") {
		t.Errorf("Markdown comparison does not name %s:\n%s", address, md)
	}

	text, _ := runTivProcessStreams(t, t.TempDir(), "diff", base, head)
	if !strings.Contains(text, "Planned differently (1)") || !strings.Contains(text, address) {
		t.Errorf("text comparison does not name %s:\n%s", address, text)
	}
}
