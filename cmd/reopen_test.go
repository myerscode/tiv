package cmd_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withStdin points os.Stdin at path for the rest of the test. A regular file is
// what a shell redirect hands tiv, so stdin reads as piped. The terminal-like
// null device reads as not piped, which keeps an empty stdin from being taken
// as input.
func withStdin(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdin
	os.Stdin = f
	t.Cleanup(func() {
		os.Stdin = original
		_ = f.Close()
	})
}

// save writes a saved report of kind from the Short sample and returns its path.
func save(t *testing.T, kind string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), kind+"-saved.json")
	flag, input := "--plan", sample(t, "plan.json")
	if kind == "state" {
		flag, input = "--state", sample(t, "state.json")
	}
	if err := runTiv(t, kind, flag, input, "-o", out); err != nil {
		t.Fatalf("saving %s report: %v", kind, err)
	}
	return out
}

// readFile reads path, failing the test when it cannot.
func readFile(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestOutput_extensionSelectsTheFormat(t *testing.T) {
	for _, kind := range []string{"plan", "state"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			flag, input := "--plan", sample(t, "plan.json")
			if kind == "state" {
				flag, input = "--state", sample(t, "state.json")
			}

			html := filepath.Join(dir, "report.html")
			if err := runTiv(t, kind, flag, input, "-o", html); err != nil {
				t.Fatalf("-o report.html: %v", err)
			}
			if page := readFile(t, html); !strings.HasPrefix(page, "<!DOCTYPE html>") || !strings.Contains(page, `id="tiv-data"`) {
				t.Error(".html did not produce a self-contained report page")
			}

			saved := filepath.Join(dir, "report.json")
			if err := runTiv(t, kind, flag, input, "-o", saved); err != nil {
				t.Fatalf("-o report.json: %v", err)
			}
			var env struct {
				Format string `json:"tiv_format"`
				Kind   string `json:"kind"`
			}
			if err := json.Unmarshal([]byte(readFile(t, saved)), &env); err != nil {
				t.Fatalf(".json is not JSON: %v", err)
			}
			if env.Format == "" || env.Kind != kind {
				t.Errorf(".json = format %q kind %q, want a saved %s report", env.Format, env.Kind, kind)
			}
		})
	}
}

func TestReopen_fromEverySource(t *testing.T) {
	for _, kind := range []string{"plan", "state"} {
		saved := save(t, kind)
		flag := "--" + kind
		defaultName := map[string]string{"plan": "plan.json", "state": "state.json"}[kind]

		t.Run(kind+" from the flag", func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "r.html")
			if err := runTiv(t, kind, flag, saved, "-o", out); err != nil {
				t.Fatalf("reopen via %s: %v", flag, err)
			}
			if !strings.Contains(readFile(t, out), `id="tiv-data"`) {
				t.Error("reopened report produced no page data")
			}
		})

		t.Run(kind+" from stdin", func(t *testing.T) {
			withStdin(t, saved)
			out := filepath.Join(t.TempDir(), "r.html")
			if err := runTiv(t, kind, "-o", out); err != nil {
				t.Fatalf("reopen via stdin: %v", err)
			}
			if !strings.Contains(readFile(t, out), `id="tiv-data"`) {
				t.Error("reopened report produced no page data")
			}
		})

		t.Run(kind+" from the default file", func(t *testing.T) {
			withStdin(t, os.DevNull)
			body := readFile(t, saved)
			t.Chdir(t.TempDir())
			if err := os.WriteFile(defaultName, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := runTiv(t, kind, "-o", "r.html"); err != nil {
				t.Fatalf("reopen via %s: %v", defaultName, err)
			}
			if !strings.Contains(readFile(t, "r.html"), `id="tiv-data"`) {
				t.Error("reopened report produced no page data")
			}
		})
	}
}

func TestReopen_refusesTheOtherKind(t *testing.T) {
	tests := []struct{ saved, command, flag string }{
		{saved: "state", command: "plan", flag: "--plan"},
		{saved: "plan", command: "state", flag: "--state"},
	}
	for _, tt := range tests {
		t.Run(tt.saved+" opened with "+tt.command, func(t *testing.T) {
			saved := save(t, tt.saved)
			out := filepath.Join(t.TempDir(), "r.html")
			err := runTiv(t, tt.command, tt.flag, saved, "-o", out)
			want := "open it with tiv " + tt.saved
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got %v, want an error naming %q", err, want)
			}
			if _, statErr := os.Stat(out); statErr == nil {
				t.Error("a refused reopen still wrote output")
			}
		})
	}
}

func TestOutput_excludesTheOtherOutputModes(t *testing.T) {
	for _, other := range []string{"--console", "--browser", "--markdown"} {
		t.Run(other, func(t *testing.T) {
			err := runTiv(t, "plan", "--plan", sample(t, "plan.json"), "-o", filepath.Join(t.TempDir(), "r.html"), other)
			if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
				t.Errorf("-o with %s = %v, want cobra's mutual-exclusion error", other, err)
			}
		})
	}
}
