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
	"strings"

	"github.com/myerscode/tiv/internal/server"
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

// writeReport writes report to path, choosing the format from the extension:
// .html (or .htm) writes a self-contained HTML report, .json writes a saved
// report artifact that reopens later without the original plan or state. Any
// other extension is refused, naming the two it accepts, rather than writing a
// file nothing can read back.
func writeReport(path string, report *view.Report) error {
	ext := strings.ToLower(filepath.Ext(path))

	var write func(io.Writer) error
	var note string
	switch ext {
	case ".html", ".htm":
		write = func(w io.Writer) error { return server.Export(w, report) }
		note = "Wrote self-contained HTML report; it lists your infrastructure, so review it before sharing"
	case ".json":
		write = func(w io.Writer) error { return view.WriteArtifact(w, report) }
		note = "Wrote saved report; reopen it with tiv " + report.Kind
	default:
		return fmt.Errorf("output %q must end in .html or .json", path)
	}

	// Write beside the target and rename, so a failed write never leaves a
	// truncated report, and the file is private (0600): it holds infrastructure
	// names and values.
	file, err := os.CreateTemp(filepath.Dir(path), ".tiv-*"+ext)
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	defer func() { _ = os.Remove(file.Name()) }() // no-op once renamed
	if err := write(file); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	ui.Info(note, "path", path)
	return nil
}
