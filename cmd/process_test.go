package cmd_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/myerscode/tiv/cmd"
)

// helperArgs carries the arguments for TestHelperTiv, separated by the ASCII
// unit separator, which no argument here contains.
const helperArgs = "TIV_TEST_HELPER_ARGS"

// TestHelperTiv is not a test: runTivProcess re-runs the test binary to call it,
// so tiv runs in a process of its own whose stderr, where its logs go, the
// parent can read.
func TestHelperTiv(_ *testing.T) {
	encoded := os.Getenv(helperArgs)
	if encoded == "" {
		return
	}
	root := cmd.RootCmd
	root.SetArgs(strings.Split(encoded, "\x1f"))
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// runTivProcess runs tiv with args in dir and returns what it wrote to stderr.
func runTivProcess(t *testing.T, dir string, args ...string) string {
	t.Helper()
	_, stderr := runTivProcessStreams(t, dir, args...)
	return stderr
}

// runTivProcessStreams runs tiv with args in dir and returns its stdout and
// stderr. PATH is emptied so a fall-through to running terraform fails at once
// rather than starting it.
func runTivProcessStreams(t *testing.T, dir string, args ...string) (string, string) {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestHelperTiv$") //nolint:gosec // G204: re-runs this test binary
	c.Dir = dir
	c.Env = append(os.Environ(), helperArgs+"="+strings.Join(args, "\x1f"), "PATH=")
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	_ = c.Run()
	return stdout.String(), stderr.String()
}

func TestDefaultInput_unreadableFileIsReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not use Unix permission bits")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads files regardless of their mode")
	}

	for _, tt := range []struct{ command, file string }{
		{command: "plan", file: "plan.json"},
		{command: "state", file: "state.json"},
	} {
		t.Run(tt.command, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, tt.file)
			if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}

			stderr := runTivProcess(t, dir, tt.command, "-o", "report.html")
			want := "Ignoring unusable " + tt.command + " file"
			if !strings.Contains(stderr, want) || !strings.Contains(stderr, "permission denied") {
				t.Errorf("stderr does not report the unreadable %s:\n%s", tt.file, stderr)
			}
		})
	}
}

func TestReopen_warnsAboutBuildFlags(t *testing.T) {
	tests := []struct {
		kind  string
		args  []string
		flags []string // named in the warning
	}{
		{kind: "plan", args: []string{"--chdir", ".", "--var", "a=b", "--var-file", "x.tfvars"}, flags: []string{"--chdir", "--var", "--var-file"}},
		{kind: "state", args: []string{"--chdir", "."}, flags: []string{"--chdir"}},
		{kind: "plan"},
	}
	// Saving runs tiv in this process, which is sequential; the reopens run in
	// processes of their own and so in parallel.
	saved := map[string]string{"plan": save(t, "plan"), "state": save(t, "state")}
	for _, tt := range tests {
		t.Run(tt.kind+" "+strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			args := append([]string{tt.kind, "--" + tt.kind, saved[tt.kind], "-o", "report.json"}, tt.args...)
			stderr := runTivProcess(t, dir, args...)

			const warning = "Ignoring flags that do not apply to a saved report"
			if len(tt.flags) == 0 {
				if strings.Contains(stderr, warning) {
					t.Errorf("warned with no build flags given:\n%s", stderr)
				}
				return
			}
			if !strings.Contains(stderr, warning) {
				t.Fatalf("no warning about ignored flags:\n%s", stderr)
			}
			for _, flag := range tt.flags {
				if !strings.Contains(stderr, flag) {
					t.Errorf("warning does not name %s:\n%s", flag, stderr)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "report.json")); err != nil {
				t.Errorf("the reopened report was not written: %v", err)
			}
		})
	}
}
