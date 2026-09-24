package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/myerscode/tiv/cmd"
	"github.com/myerscode/tiv/internal/fixtures"
)

func TestFirstExistingFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	first := filepath.Join(dir, "state.json")
	second := filepath.Join(dir, "terraform.tfstate")
	missing := filepath.Join(dir, "nope.json")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}

	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{name: "first existing wins", paths: []string{first, second}, want: first},
		{name: "missing paths are skipped", paths: []string{missing, second}, want: second},
		{name: "none exist", paths: []string{missing}, want: ""},
		{name: "no paths", paths: nil, want: ""},
		{name: "a directory is not a file", paths: []string{dir, first}, want: first},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := cmd.FirstExistingFile(tt.paths...); got != tt.want {
				t.Errorf("FirstExistingFile(%v) = %q, want %q", tt.paths, got, tt.want)
			}
		})
	}
}

func TestProjectPath(t *testing.T) {
	t.Parallel()

	t.Run("no chdir is the working directory", func(t *testing.T) {
		t.Parallel()
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		got, err := cmd.ProjectPath("")
		if err != nil {
			t.Fatalf("ProjectPath() unexpected error: %v", err)
		}
		if got != wd {
			t.Errorf("ProjectPath(\"\") = %q, want %q", got, wd)
		}
	})

	t.Run("chdir is made absolute", func(t *testing.T) {
		t.Parallel()
		got, err := cmd.ProjectPath("../samples")
		if err != nil {
			t.Fatalf("ProjectPath() unexpected error: %v", err)
		}
		if !filepath.IsAbs(got) || filepath.Base(got) != "samples" {
			t.Errorf("ProjectPath(\"../samples\") = %q, want an absolute path ending in samples", got)
		}
	})
}

// The command tests run the real root command. Cobra keeps flag state on the
// package-level command between runs, so they run sequentially and each one
// only asserts on the error it provokes before any input is read.

func TestPlanCommand_badFlagFile(t *testing.T) {
	err := execute(t, "plan", "--plan", filepath.Join(t.TempDir(), "missing.json"))
	if err == nil {
		t.Fatal("plan accepted a --plan file that does not exist")
	}
	if !strings.Contains(err.Error(), "reading plan file") {
		t.Errorf("error %q does not say what it was doing", err)
	}
}

func TestPlanCommand_stateGivenAsPlan(t *testing.T) {
	err := execute(t, "plan", "--plan", fixtures.SamplePath(t, "Short", "state.json"))
	if err == nil {
		t.Fatal("plan accepted state JSON")
	}
	for _, want := range []string{"looks like Terraform state JSON", "tiv state"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
}

func TestStateCommand_planGivenAsState(t *testing.T) {
	err := execute(t, "state", "--state", fixtures.SamplePath(t, "Short", "plan.json"))
	if err == nil {
		t.Fatal("state accepted plan JSON")
	}
	for _, want := range []string{"looks like Terraform plan JSON", "tiv plan"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
}

func TestStateCommand_consoleAndBrowser(t *testing.T) {
	err := execute(t, "state", "--state", fixtures.SamplePath(t, "Short", "state.json"), "--console", "--browser")
	if err == nil {
		t.Fatal("state accepted --console and --browser together")
	}
	for _, want := range []string{"console", "browser"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

func TestRootCommand_verboseAndQuiet(t *testing.T) {
	err := execute(t, "summary", "--verbose", "--quiet")
	if err == nil {
		t.Fatal("root accepted --verbose and --quiet together")
	}
	if !strings.Contains(err.Error(), "cannot be used together") {
		t.Errorf("error %q does not explain the conflict", err)
	}
}

// execute runs one command line against the root command and returns its
// error, with output captured so a test never writes to the real terminal.
func execute(t *testing.T, args ...string) error {
	t.Helper()
	root := cmd.RootCmd
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	t.Cleanup(func() {
		root.SetOut(nil)
		root.SetErr(nil)
		root.SetArgs(nil)
	})
	return root.ExecuteContext(t.Context())
}
