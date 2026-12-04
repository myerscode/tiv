package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/plan"
	"github.com/myerscode/tiv/internal/state"
	"github.com/myerscode/tiv/internal/summary"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	summaryStatePath string
	summaryPlanFile  string
	summaryRunPlan   bool
	summaryJSON      bool
	summaryMarkdown  bool
	summaryChdir     string
)

var summaryCmd = &cobra.Command{
	Use:   "summary",
	Short: "Summarize a Terraform project from its state, plan, and configuration",
	Long: "Summarize a Terraform project: resources, providers, modules, and\n" +
		"versions, gathered from state, an optional plan, and the HCL\n" +
		"configuration in the current directory (or --chdir).\n\n" +
		"State is read from --state, then " + state.DefaultFileName + " or " + state.RawFileName +
		" in the current\ndirectory, then the backend via terraform show. A plan is only\n" +
		"included when requested: --plan-file reads a saved plan JSON file,\n" +
		"--plan runs terraform plan for you.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true

		wd, err := projectPath(summaryChdir)
		if err != nil {
			return err
		}

		s := &summary.Summary{}
		stateContent := gatherSummaryState(cmd.Context(), cmd, wd, s)
		planContent := gatherSummaryPlan(cmd.Context(), wd, s)
		gatherSummaryHCL(wd, s)

		if s.State == nil && s.Plan == nil && s.HCL == nil {
			return fmt.Errorf("nothing to summarize:\n  state: %s\n  plan: %s\n  hcl: %s", s.StateNote, s.PlanNote, s.HCLNote)
		}

		switch {
		case summaryJSON:
			encoded, err := json.MarshalIndent(s, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
			return err
		case summaryMarkdown:
			overview, err := overviewReport(stateContent, planContent, wd)
			if err != nil {
				return err
			}
			return markdown.Summary(cmd.OutOrStdout(), s, overview)
		}

		s.Render()
		return nil
	},
}

// overviewReport builds the report the Markdown summary draws its module
// overview from: the state when there is one, otherwise the plan, otherwise
// nothing. It reads the same bytes the summary did, so the two agree.
func overviewReport(stateContent, planContent []byte, wd string) (*view.Report, error) {
	switch {
	case stateContent != nil:
		return view.BuildState(stateContent, wd)
	case planContent != nil:
		return view.BuildPlan(planContent, wd)
	default:
		return nil, nil
	}
}

func init() {
	summaryCmd.Flags().StringVar(&summaryStatePath, "state", "", "path to the Terraform state JSON or raw .tfstate file")
	summaryCmd.Flags().StringVar(&summaryPlanFile, "plan-file", "", "path to a Terraform plan JSON file to include")
	summaryCmd.Flags().BoolVar(&summaryRunPlan, "plan", false, "run terraform plan and include its changes")
	summaryCmd.Flags().StringVar(&summaryChdir, "chdir", "", "directory to summarize (default: the current directory)")
	summaryCmd.Flags().BoolVar(&summaryJSON, "json", false, "output the summary as JSON")
	summaryCmd.Flags().BoolVar(&summaryMarkdown, "markdown", false, "output the summary as Markdown with a Mermaid module overview")
	summaryCmd.MarkFlagsMutuallyExclusive("plan", "plan-file")
	summaryCmd.MarkFlagsMutuallyExclusive("json", "markdown")

	rootCmd.AddCommand(summaryCmd)
}

// gatherSummaryState resolves state (flag, default files, then backend via
// terraform show) and fills the state section or its not-found note. It
// returns the canonical state JSON it summarized, nil when there was none.
func gatherSummaryState(ctx context.Context, cmd *cobra.Command, wd string, s *summary.Summary) []byte {
	var content []byte
	var source, path string

	explicit := cmd.Flags().Changed("state")
	if explicit {
		path = summaryStatePath
	} else {
		path = firstExistingFile(filepath.Join(wd, state.DefaultFileName), filepath.Join(wd, state.RawFileName))
	}

	if path != "" {
		fileContent, err := os.ReadFile(path)
		if err == nil {
			if _, normErr := state.Normalize(fileContent); normErr != nil {
				err = normErr
			}
		}

		switch {
		case err == nil:
			content = fileContent
			source = "local file"
		case explicit:
			s.StateNote = fmt.Sprintf("state file %s is unusable: %v", path, err)
			return nil
		default:
			// A leftover local file (e.g. empty after backend migration)
			// should not block reading through the backend.
			ui.Warn("Ignoring unusable state file", "path", path, "reason", err)
			path = ""
		}
	}

	var backend *terraform.Backend
	if path == "" {
		runner, err := terraform.New(wd)
		if err != nil {
			s.StateNote = "not found — no local state file, and terraform is not available to check the backend"
			return nil
		}
		out, err := runner.ShowState(ctx)
		if err != nil {
			s.StateNote = fmt.Sprintf("not found — no local state file, and the backend could not be read: %v", err)
			return nil
		}
		content = out

		source = "backend (terraform show)"
		if b, err := terraform.DiscoverBackend(wd); err == nil {
			backend = b
			source = fmt.Sprintf("backend (%s)", b.Type)
		}
	}

	normalized, err := state.Normalize(content)
	if err != nil {
		s.StateNote = fmt.Sprintf("found via %s but unusable: %v", source, err)
		return nil
	}

	info, err := summary.BuildState(normalized)
	if err != nil {
		s.StateNote = fmt.Sprintf("found via %s but could not be summarized: %v", source, err)
		return nil
	}

	meta := state.Probe(content)
	if meta.Raw {
		source = "raw local state file"
		info.Serial = meta.Serial
		info.Lineage = meta.Lineage
	}
	info.Source = source
	info.Path = path
	if backend != nil {
		info.BackendType = backend.Type
		info.BackendLocation = backend.Location
		info.BackendConfig = backend.Config
	}
	if path != "" {
		if stat, err := os.Stat(path); err == nil {
			mod := stat.ModTime()
			info.LastModified = &mod
		}
	}

	s.State = info
	return normalized
}

// gatherSummaryPlan includes a plan only when explicitly requested via
// --plan-file (a saved plan JSON file) or --plan (generated by running
// terraform plan). It returns the plan JSON it summarized, nil when there was
// none.
func gatherSummaryPlan(ctx context.Context, wd string, s *summary.Summary) []byte {
	var content []byte
	var source string

	switch {
	case summaryPlanFile != "":
		fileContent, err := plan.ReadFile(summaryPlanFile)
		if err != nil {
			s.PlanNote = fmt.Sprintf("could not read plan file %s: %v", summaryPlanFile, err)
			return nil
		}
		content = fileContent
		source = fmt.Sprintf("file (%s)", summaryPlanFile)

	case summaryRunPlan:
		runner, err := terraform.New(wd)
		if err != nil {
			s.PlanNote = fmt.Sprintf("could not generate plan: %v", err)
			return nil
		}
		var out []byte
		err = ui.Spin(ctx, "Running terraform plan…", func(ctx context.Context) error {
			var planErr error
			out, planErr = runner.Plan(ctx, terraform.PlanOptions{})
			return planErr
		})
		if err != nil {
			s.PlanNote = fmt.Sprintf("could not generate plan: %v", err)
			return nil
		}
		normalized, err := plan.Normalize(out)
		if err != nil {
			s.PlanNote = fmt.Sprintf("generated plan was unusable: %v", err)
			return nil
		}
		content = normalized
		source = "generated (terraform plan)"

	default:
		s.PlanNote = "not requested — use --plan to generate one, or --plan-file <path> to include a saved plan"
		return nil
	}

	info, err := summary.BuildPlan(content)
	if err != nil {
		s.PlanNote = fmt.Sprintf("plan could not be summarized: %v", err)
		return nil
	}
	info.Source = source
	s.Plan = info
	return content
}

// gatherSummaryHCL inspects the Terraform configuration in the working
// directory.
func gatherSummaryHCL(wd string, s *summary.Summary) {
	module, err := terraform.InspectHCL(wd)
	if err != nil {
		s.HCLNote = fmt.Sprintf("could not load configuration: %v", err)
		return
	}
	if len(module.ManagedResources) == 0 && len(module.DataResources) == 0 &&
		len(module.ModuleCalls) == 0 && len(module.Variables) == 0 {
		s.HCLNote = "no Terraform configuration found in the current directory"
		return
	}

	s.HCL = summary.BuildHCL(module)
}
