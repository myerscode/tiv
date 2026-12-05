package cmd_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/myerscode/tiv/cmd"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
)

// runTiv runs the root command with args and returns its error. Tests that
// call it run sequentially: the cobra root command and the ui logger are
// process-wide, so both are reset before the run and restored after it.
func runTiv(t *testing.T, args ...string) error {
	t.Helper()
	_, err := runTivOut(t, args...)
	return err
}

// runTivOut is runTiv, returning what the command wrote to its output.
func runTivOut(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd.ResetFlags()
	root := cmd.RootCmd
	var stdout bytes.Buffer
	root.SetArgs(append([]string{"--quiet"}, args...))
	root.SetOut(&stdout)
	root.SetErr(io.Discard)
	t.Cleanup(func() {
		cmd.ResetFlags()
		root.SetArgs(nil)
		root.SetOut(nil)
		root.SetErr(nil)
		ui.Configure(false, false)
	})
	err := root.ExecuteContext(context.Background())
	return stdout.String(), err
}

// sample returns the absolute path of a file in the Short sample, so a test can
// change directory and still find it.
func sample(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "samples", "Short", name))
	if err != nil {
		t.Fatalf("resolving sample: %v", err)
	}
	return path
}

func TestValidateOutput(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	input := filepath.Join(dir, "input.json")
	if err := os.WriteFile(input, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(input, link); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		output string
		input  string
		want   string // substring of the error; empty means accepted
	}{
		{name: "a separate file", output: filepath.Join(dir, "report.json"), input: input},
		{name: "html output", output: filepath.Join(dir, "report.html"), input: input},
		{name: "the input itself", output: input, input: input, want: "would overwrite"},
		{name: "the input by another spelling", output: filepath.Join(dir, "sub", "..", "input.json"), input: input, want: "would overwrite"},
		{name: "a link to the input", output: link, input: input, want: "would overwrite"},
		{name: "the default plan file", output: "plan.json", want: "would overwrite"},
		{name: "the default state file", output: "state.json", want: "would overwrite"},
		{name: "a raw state file", output: "terraform.tfstate", want: "must end in .html or .json"},
		{name: "an unknown extension", output: filepath.Join(dir, "report.txt"), want: "must end in .html or .json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := cmd.ValidateOutput(tt.output, tt.input)
			if tt.want == "" {
				if err != nil {
					t.Errorf("ValidateOutput(%q) = %v, want accepted", tt.output, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("ValidateOutput(%q) = %v, want an error containing %q", tt.output, err, tt.want)
			}
		})
	}
}

func TestOutput_refusesToOverwriteTheDefaultInput(t *testing.T) {
	original, err := os.ReadFile(sample(t, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("plan.json", original, 0o600); err != nil { //nolint:gosec // G703: fixed name in a test temp dir
		t.Fatal(err)
	}

	err = runTiv(t, "plan", "-o", "plan.json")
	if err == nil || !strings.Contains(err.Error(), "would overwrite") {
		t.Fatalf("tiv plan -o plan.json = %v, want a refusal", err)
	}
	after, err := os.ReadFile("plan.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, original) {
		t.Error("plan.json changed although the write was refused")
	}
}

func TestOutput_refusesToOverwriteTheNamedInput(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "my-state.json")
	original, err := os.ReadFile(sample(t, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, original, 0o600); err != nil { //nolint:gosec // G703: path built from t.TempDir()
		t.Fatal(err)
	}

	err = runTiv(t, "state", "--state", input, "-o", input)
	if err == nil || !strings.Contains(err.Error(), "would overwrite") {
		t.Fatalf("tiv state --state x -o x = %v, want a refusal", err)
	}
	after, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, original) {
		t.Error("the input changed although the write was refused")
	}
}

func TestOutput_badExtensionRefusedBeforeInputIsRead(t *testing.T) {
	// The named input does not exist: a refusal that names the extension shows
	// the output was checked first, before anything tried to read the input.
	out := filepath.Join(t.TempDir(), "report.txt")
	err := runTiv(t, "plan", "--plan", filepath.Join(t.TempDir(), "missing.json"), "-o", out)
	if err == nil || !strings.Contains(err.Error(), "must end in .html or .json") {
		t.Fatalf("got %v, want the extension refusal", err)
	}
	if _, statErr := os.Stat(out); statErr == nil {
		t.Error("a refused output was written")
	}
}

func TestOutput_writesReportsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not use Unix permission bits")
	}

	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.json")
	if err := os.WriteFile(existing, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Widen it after creation so the umask cannot narrow it back.
	if err := os.Chmod(existing, 0o644); err != nil { //nolint:gosec // G302: deliberately world-readable, to prove the overwrite narrows it
		t.Fatal(err)
	}

	for _, out := range []string{
		filepath.Join(dir, "new.html"),
		filepath.Join(dir, "new.json"),
		existing,
	} {
		if err := runTiv(t, "state", "--state", sample(t, "state.json"), "-o", out); err != nil {
			t.Fatalf("writing %s: %v", out, err)
		}
		info, err := os.Stat(out)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s has mode %o, want 600", filepath.Base(out), mode)
		}
	}
}

func TestWriteReport_failedWriteLeavesTheExistingFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	out := filepath.Join(dir, "report.html")
	if err := os.WriteFile(out, []byte("previous report"), 0o600); err != nil {
		t.Fatal(err)
	}

	// A report of a kind the export has no page for fails while rendering.
	if err := cmd.WriteReport(out, &view.Report{Kind: "unknown"}); err == nil {
		t.Fatal("WriteReport() = nil, want the render error")
	}

	body, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "previous report" {
		t.Errorf("existing report was changed to %q", body)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("directory holds %v, want only report.html: a temporary file was left behind", names)
	}
}
