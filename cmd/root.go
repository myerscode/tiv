// Package cmd implements the tiv commands and owns input-source
// precedence: explicit flag, piped stdin, default files, then running
// terraform on the user's behalf.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/myerscode/tiv/internal/plan"
	"github.com/myerscode/tiv/internal/server"
	"github.com/myerscode/tiv/internal/state"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	verbose bool
	quiet   bool
)

var rootCmd = &cobra.Command{
	Use:   "tiv",
	Short: "Terraform Infrastructure Viewer — visualize Terraform plans, state, and project summaries",
	PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
		// Parse errors have already printed usage. Runtime errors from
		// here on should not.
		cmd.SilenceUsage = true
		if verbose && quiet {
			return fmt.Errorf("--verbose and --quiet cannot be used together")
		}
		ui.Configure(verbose, quiet)
		return nil
	},
	SilenceErrors: true,
}

func init() {
	rootCmd.Version = version()
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "show debug output")
	rootCmd.PersistentFlags().BoolVarP(&quiet, "quiet", "q", false, "only show errors")
}

// Execute runs the root command with ctx driving cancellation for every
// subcommand, terraform invocation, and report server.
func Execute(ctx context.Context) {
	if err := rootCmd.ExecuteContext(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		ui.Error(err.Error())
		os.Exit(1)
	}
}

// buildVersion is set by the release build (-X in .goreleaser.yaml) to the
// tag being released.
var buildVersion string

// version is the release tag for a release build; otherwise the module
// version Go stamps into the binary: the tag for go install …@v1.2.3, a
// pseudo-version naming the commit for a local build.
func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.Main.Version
	}
	return "unknown"
}

// stdinIsPiped reports whether stdin carries piped or redirected data
// rather than an interactive terminal.
func stdinIsPiped() bool {
	stat, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return stat.Mode()&os.ModeCharDevice == 0
}

// projectPath resolves the directory a report is about: the --chdir value
// when set, otherwise the current working directory.
func projectPath(chdir string) (string, error) {
	if chdir != "" {
		return filepath.Abs(chdir)
	}
	return os.Getwd()
}

// firstExistingFile returns the first path that exists as a regular file.
func firstExistingFile(paths ...string) string {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// noteBrowserFlagsIgnored says so when a report that never reaches the browser
// was given the browser's flags.
func noteBrowserFlagsIgnored(cmd *cobra.Command) {
	if cmd.Flags().Changed("port") || cmd.Flags().Changed("open") {
		ui.Debug("ignoring --port and --open; they only apply to the browser report")
	}
}

// defaultInputs are the files tiv reads from the current directory when no
// input is named. Writing a report over one would replace the user's terraform
// export and make the next run reopen a stale report instead.
var defaultInputs = []string{plan.DefaultFileName, state.DefaultFileName, state.RawFileName}

// reportFormat names the format an output path selects by its extension, or
// refuses the path, naming the two extensions it accepts.
func reportFormat(path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html", ".htm":
		return "html", nil
	case ".json":
		return "json", nil
	default:
		return "", fmt.Errorf("output %q must end in .html or .json", path)
	}
}

// validateOutput refuses an output path before any input is read or terraform
// is run: one with an unsupported extension, or one that is the input file
// itself or a default input in the current directory.
func validateOutput(output, input string) error {
	if _, err := reportFormat(output); err != nil {
		return err
	}
	for _, candidate := range append([]string{input}, defaultInputs...) {
		if candidate != "" && samePath(output, candidate) {
			return fmt.Errorf("output %q would overwrite %q, an input tiv reads; write the report to another file, e.g. report.json", output, candidate)
		}
	}
	return nil
}

// samePath reports whether two paths name the same file: equal once made
// absolute, or the same existing file reached through a link.
func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if absA == absB {
		return true
	}
	infoA, errA := os.Stat(absA)
	infoB, errB := os.Stat(absB)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// writeReport writes report to path in the format its extension selects: .html
// (or .htm) writes a self-contained HTML report, .json a saved report that
// reopens later without the original plan or state.
//
// The report is written to a temporary file beside path and renamed over it
// once complete, so a failed write leaves any existing file untouched. The
// temporary file is created readable by its owner only, which the rename
// carries over: a report holds the attribute values of the infrastructure it
// describes.
func writeReport(path string, report *view.Report) error {
	format, err := reportFormat(path)
	if err != nil {
		return err
	}

	write := func(w io.Writer) error { return server.Export(w, report) }
	note := "Wrote self-contained HTML report; it lists your infrastructure, so review it before sharing"
	if format == "json" {
		write = func(w io.Writer) error { return view.WriteArtifact(w, report) }
		note = "Wrote saved report; reopen it with tiv " + report.Kind
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if err := write(tmp); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	committed = true
	ui.Info(note, "path", path)
	return nil
}
