package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/myerscode/tiv/internal/console"
	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/plan"
	"github.com/myerscode/tiv/internal/server"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	planFilePath string
	planPort     int
	planOpen     bool
	planChdir    string
	planVars     []string
	planVarFiles []string
	planConsole  bool
	planBrowser  bool
	planMarkdown bool
	planOutput   string
)

var planCmd = &cobra.Command{
	Use:   "plan",
	Short: "Visualize a Terraform plan in the browser or the terminal",
	Long: "Visualize a Terraform plan in the browser: what will be added,\n" +
		"changed, and destroyed, with attribute diffs and a dependency graph.\n\n" +
		"The plan is read from (in order of precedence):\n" +
		"  1. the --plan flag\n" +
		"  2. piped stdin, e.g. terraform show -json plan.out | tiv plan\n" +
		"  3. " + plan.DefaultFileName + " in the --chdir directory (default: current)\n" +
		"  4. running terraform plan for you in the --chdir directory\n\n" +
		"Pass --console to read the report in the terminal instead of the browser.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true

		report, err := resolvePlanReport(cmd.Context(), cmd)
		if err != nil {
			return err
		}

		switch {
		case planOutput != "":
			noteBrowserFlagsIgnored(cmd)
			return writeReport(planOutput, report)
		case planMarkdown:
			noteBrowserFlagsIgnored(cmd)
			return markdown.Plan(cmd.OutOrStdout(), report)
		case planConsole:
			noteBrowserFlagsIgnored(cmd)
			return console.Run(cmd.Context(), report)
		}
		return server.Serve(cmd.Context(), report, server.Options{Port: planPort, Open: planOpen})
	},
}

func init() {
	planCmd.Flags().StringVar(&planFilePath, "plan", "", "path to the Terraform plan JSON file")
	planCmd.Flags().IntVar(&planPort, "port", 0, fmt.Sprintf("port to serve the report on (default %d, falling back to a random port)", server.DefaultPort))
	planCmd.Flags().BoolVar(&planOpen, "open", true, "open the report in your browser")
	planCmd.Flags().StringVar(&planChdir, "chdir", "", "directory to run terraform in (passed through as terraform -chdir)")
	planCmd.Flags().StringArrayVar(&planVars, "var", nil, "set a Terraform input variable, e.g. --var 'region=eu-west-1' (repeatable, passed through to terraform plan)")
	planCmd.Flags().StringArrayVar(&planVarFiles, "var-file", nil, "path to a Terraform variable file (repeatable, passed through to terraform plan)")
	planCmd.Flags().BoolVar(&planConsole, "console", false, "render the report as an interactive terminal UI")
	planCmd.Flags().BoolVar(&planBrowser, "browser", false, "serve the report in the browser (the current default)")
	planCmd.Flags().BoolVar(&planMarkdown, "markdown", false, "write the report to stdout as Markdown with Mermaid diagrams")
	planCmd.Flags().StringVarP(&planOutput, "output", "o", "", "write the report to this file instead of serving it: .html (self-contained viewer) or .json (saved report, reopen with tiv)")
	planCmd.MarkFlagsMutuallyExclusive("console", "browser", "markdown", "output")

	rootCmd.AddCommand(planCmd)
}

// resolvePlanReport resolves the plan source and returns a report: an explicit
// --plan flag wins, then piped stdin, then the default plan file in the current
// directory, and finally running terraform ourselves. A flag, stdin or default
// file that holds a saved tiv report is reopened directly instead of being
// parsed as a plan; terraform is never run to reopen one.
func resolvePlanReport(ctx context.Context, cmd *cobra.Command) (*view.Report, error) {
	projectPath, err := projectPath(planChdir)
	if err != nil {
		return nil, err
	}

	if cmd.Flags().Changed("plan") {
		ui.Debug("reading plan from flag", "path", planFilePath)
		raw, err := os.ReadFile(planFilePath)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", planFilePath, err)
		}
		return planReportFromBytes(raw, projectPath)
	}

	if stdinIsPiped() {
		ui.Debug("reading plan from stdin")
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, fmt.Errorf("reading stdin: %w", err)
		}
		return planReportFromBytes(raw, projectPath)
	}

	if path := firstExistingFile(filepath.Join(projectPath, plan.DefaultFileName)); path != "" {
		ui.Debug("reading plan from default file", "path", path)
		if raw, err := os.ReadFile(path); err == nil {
			report, err := planReportFromBytes(raw, projectPath)
			if err == nil {
				return report, nil
			}
			ui.Warn("Ignoring unusable plan file", "path", path, "reason", err)
		}
	}

	runner, err := terraform.New(planChdir)
	if err != nil {
		return nil, fmt.Errorf("no plan input found and cannot run terraform: %w", err)
	}

	ui.Debug("running terraform plan", "chdir", planChdir, "vars", len(planVars), "var-files", len(planVarFiles))
	var content []byte
	err = ui.Spin(ctx, "No plan input found; running terraform plan…", func(ctx context.Context) error {
		var planErr error
		content, planErr = runner.Plan(ctx, terraform.PlanOptions{Vars: planVars, VarFiles: planVarFiles})
		return planErr
	})
	if err != nil {
		return nil, err
	}
	normalized, err := plan.Normalize(content)
	if err != nil {
		return nil, err
	}
	return view.BuildPlan(normalized, projectPath)
}

// planReportFromBytes reopens a saved tiv report when raw holds one, or else
// normalizes raw as plan JSON and builds a report from it. A saved report of
// the wrong kind is refused, naming the command that opens it.
func planReportFromBytes(raw []byte, projectPath string) (*view.Report, error) {
	if view.IsArtifact(raw) {
		ui.Debug("reopening saved report")
		report, err := view.ReadArtifact(raw)
		if err != nil {
			return nil, err
		}
		if report.Kind != "plan" {
			return nil, fmt.Errorf("this is a saved %s report; open it with tiv %s", report.Kind, report.Kind)
		}
		return report, nil
	}
	normalized, err := plan.Normalize(raw)
	if err != nil {
		return nil, err
	}
	return view.BuildPlan(normalized, projectPath)
}
