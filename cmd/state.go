package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/myerscode/tiv/internal/console"
	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/server"
	"github.com/myerscode/tiv/internal/state"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	stateFilePath string
	statePort     int
	stateOpen     bool
	stateChdir    string
	stateConsole  bool
	stateBrowser  bool
	stateMarkdown bool
	stateOutput   string
)

var stateCmd = &cobra.Command{
	Use:   "state",
	Short: "Visualize Terraform state in the browser or the terminal",
	Long: "Visualize Terraform state in the browser: every resource with its\n" +
		"attributes, grouped by module, with outputs and a dependency graph.\n\n" +
		"The state is read from (in order of precedence):\n" +
		"  1. the --state flag (state JSON or a raw .tfstate file)\n" +
		"  2. piped stdin, e.g. terraform show -json | tiv state\n" +
		"  3. " + state.DefaultFileName + " or " + state.RawFileName + " in the --chdir directory (default: current)\n" +
		"  4. running terraform show for you (falling back to scanning HCL files)\n\n" +
		"Pass --console to read the report in the terminal instead of the browser.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true

		report, err := resolveStateReport(cmd.Context(), cmd)
		if err != nil {
			return err
		}

		switch {
		case stateOutput != "":
			noteBrowserFlagsIgnored(cmd)
			return writeReport(stateOutput, report)
		case stateMarkdown:
			noteBrowserFlagsIgnored(cmd)
			return markdown.State(cmd.OutOrStdout(), report)
		case stateConsole:
			noteBrowserFlagsIgnored(cmd)
			return console.Run(cmd.Context(), report)
		}
		return server.Serve(cmd.Context(), report, server.Options{Port: statePort, Open: stateOpen})
	},
}

func init() {
	stateCmd.Flags().StringVar(&stateFilePath, "state", "", "path to the Terraform state JSON file")
	stateCmd.Flags().IntVar(&statePort, "port", 0, fmt.Sprintf("port to serve the report on (default %d, falling back to a random port)", server.DefaultPort))
	stateCmd.Flags().BoolVar(&stateOpen, "open", true, "open the report in your browser")
	stateCmd.Flags().StringVar(&stateChdir, "chdir", "", "directory to run terraform in (passed through as terraform -chdir)")
	stateCmd.Flags().BoolVar(&stateConsole, "console", false, "render the report as an interactive terminal UI")
	stateCmd.Flags().BoolVar(&stateBrowser, "browser", false, "serve the report in the browser (the current default)")
	stateCmd.Flags().BoolVar(&stateMarkdown, "markdown", false, "write the report to stdout as Markdown with Mermaid diagrams")
	stateCmd.Flags().StringVarP(&stateOutput, "output", "o", "", "write the report to this file instead of serving it: .html (self-contained viewer) or .json (saved report, reopen with tiv)")
	stateCmd.MarkFlagsMutuallyExclusive("console", "browser", "markdown", "output")

	rootCmd.AddCommand(stateCmd)
}

// resolveStateReport resolves the state source and returns a report: an
// explicit --state flag wins, then piped stdin, then default state files in the
// current directory, and finally running terraform ourselves with an HCL scan
// as last resort. A flag, stdin or default file that holds a saved tiv report
// is reopened directly instead of being parsed as state; terraform is never run
// to reopen one.
func resolveStateReport(ctx context.Context, cmd *cobra.Command) (*view.Report, error) {
	projectPath, err := projectPath(stateChdir)
	if err != nil {
		return nil, err
	}

	if cmd.Flags().Changed("state") {
		ui.Debug("reading state from flag", "path", stateFilePath)
		raw, err := os.ReadFile(stateFilePath)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", stateFilePath, err)
		}
		return stateReportFromBytes(raw, projectPath)
	}

	if stdinIsPiped() {
		ui.Debug("reading state from stdin")
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, fmt.Errorf("reading stdin: %w", err)
		}
		return stateReportFromBytes(raw, projectPath)
	}

	if path := firstExistingFile(filepath.Join(projectPath, state.DefaultFileName), filepath.Join(projectPath, state.RawFileName)); path != "" {
		ui.Debug("reading state from default file", "path", path)
		if raw, err := os.ReadFile(path); err == nil {
			report, err := stateReportFromBytes(raw, projectPath)
			if err == nil {
				return report, nil
			}
			ui.Warn("Ignoring unusable state file", "path", path, "reason", err)
		}
	}

	content, err := executeState(ctx)
	if err != nil {
		return nil, err
	}
	return view.BuildState(content, projectPath)
}

// stateReportFromBytes reopens a saved tiv report when raw holds one, or else
// normalizes raw as state (JSON or raw terraform.tfstate) and builds a report
// from it. A saved report of the wrong kind is refused, naming the command
// that opens it.
func stateReportFromBytes(raw []byte, projectPath string) (*view.Report, error) {
	if view.IsArtifact(raw) {
		ui.Debug("reopening saved report")
		report, err := view.ReadArtifact(raw)
		if err != nil {
			return nil, err
		}
		if report.Kind != "state" {
			return nil, fmt.Errorf("this is a saved %s report; open it with tiv %s", report.Kind, report.Kind)
		}
		return report, nil
	}
	normalized, err := state.Normalize(raw)
	if err != nil {
		return nil, err
	}
	return view.BuildState(normalized, projectPath)
}

// executeState reads state by running terraform show, falling back to
// scanning the HCL configuration when terraform is unavailable or fails.
// Both run in the --chdir directory when set.
func executeState(ctx context.Context) ([]byte, error) {
	wd, err := projectPath(stateChdir)
	if err != nil {
		return nil, err
	}

	var showErr error
	if runner, err := terraform.New(wd); err == nil {
		ui.Debug("running terraform show", "chdir", stateChdir)
		var content []byte
		err := ui.Spin(ctx, "No state input found; running terraform show…", func(ctx context.Context) error {
			var runErr error
			content, runErr = runner.ShowState(ctx)
			return runErr
		})
		if err == nil {
			normalized, normErr := state.Normalize(content)
			if normErr == nil {
				return normalized, nil
			}
			showErr = normErr
		} else {
			showErr = err
		}
	} else {
		showErr = err
	}

	ui.Warn("Falling back to scanning HCL configuration...", "reason", showErr)
	content, hclErr := terraform.ScanHCL(wd)
	if hclErr != nil {
		return nil, fmt.Errorf("no usable state found:\n  terraform show: %v\n  HCL scan: %v", showErr, hclErr)
	}
	return state.Normalize(content)
}
