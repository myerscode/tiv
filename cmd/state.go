package cmd

import (
	"context"
	"fmt"

	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/state"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	stateFilePath string
	stateFlags    reportFlags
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

		if stateFlags.output != "" {
			if err := validateOutput(stateFlags.output, inputFlagPath(cmd, stateInput())); err != nil {
				return err
			}
		}

		report, err := resolveStateReport(cmd.Context(), cmd)
		if err != nil {
			return err
		}

		return stateFlags.present(cmd, report, markdown.State)
	},
}

func init() {
	stateCmd.Flags().StringVar(&stateFilePath, "state", "", "path to the Terraform state JSON file")
	stateFlags.register(stateCmd)

	rootCmd.AddCommand(stateCmd)
}

// stateInput describes where the state command looks for its input.
func stateInput() inputSource {
	return inputSource{noun: "state", flag: "state", flagPath: &stateFilePath, defaults: []string{state.DefaultFileName, state.RawFileName}}
}

// resolveStateReport resolves the state source and returns a report: an
// explicit --state flag wins, then piped stdin, then default state files in the
// current directory, and finally running terraform ourselves with an HCL scan
// as last resort. A flag, stdin or default file that holds a saved tiv report
// is reopened directly instead of being parsed as state; terraform is never run
// to reopen one.
func resolveStateReport(ctx context.Context, cmd *cobra.Command) (*view.Report, error) {
	projectPath, err := projectPath(stateFlags.chdir)
	if err != nil {
		return nil, err
	}

	input := stateInput()
	if report, err := reportFromInput(cmd, input, projectPath, func(raw []byte) (*view.Report, error) {
		return stateReportFromBytes(raw, projectPath)
	}); report != nil || err != nil {
		return report, err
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
	if report, handled, err := reopenArtifact(raw, "state"); handled {
		return report, err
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
	wd, err := projectPath(stateFlags.chdir)
	if err != nil {
		return nil, err
	}

	var showErr error
	if runner, err := terraform.New(wd); err == nil {
		ui.Debug("running terraform show", "chdir", stateFlags.chdir)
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
