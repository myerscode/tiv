package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/myerscode/tiv/internal/compare"
	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/plan"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	diffJSON     bool
	diffMarkdown bool
)

var diffCmd = &cobra.Command{
	Use:   "diff BASE HEAD",
	Short: "Compare two Terraform plans or two states",
	Long: "Compare two Terraform plans or two states.\n\n" +
		"Plans: the changes the head plan adds, drops, or makes differently from\n" +
		"the base plan, attribute by attribute, and the outputs it changes\n" +
		"differently. BASE and HEAD are each plan JSON (terraform show -json\n" +
		"plan.out) or a plan report saved with tiv plan -o. Typically BASE is\n" +
		"planned from the main branch and HEAD from a pull request:\n\n" +
		"  terraform show -json base.tfplan > base.json\n" +
		"  terraform show -json head.tfplan > head.json\n" +
		"  tiv diff base.json head.json\n\n" +
		"States: the resources the head state adds or drops, and the attributes\n" +
		"and outputs whose values differ. BASE and HEAD are each state JSON\n" +
		"(terraform show -json), a raw terraform.tfstate, or a state report saved\n" +
		"with tiv state -o, snapshots of the same infrastructure at two times:\n\n" +
		"  terraform show -json > before.json\n" +
		"  terraform show -json > after.json\n" +
		"  tiv diff before.json after.json\n\n" +
		"Both sides must be the same kind. tiv diff never runs terraform.",
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true

		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		base, err := readSide(args[0], wd)
		if err != nil {
			return fmt.Errorf("base: %w", err)
		}
		head, err := readSide(args[1], wd)
		if err != nil {
			return fmt.Errorf("head: %w", err)
		}
		if base.Kind != head.Kind {
			return fmt.Errorf("cannot compare a %s with a %s: base (%s) is a %s and head (%s) is a %s; "+
				"compare two plans or two states", base.Kind, head.Kind, args[0], base.Kind, args[1], head.Kind)
		}

		var comparison interface{ Render() }
		var writeMarkdown func(io.Writer) error
		if base.Kind == "state" {
			c, err := compare.States(base, head, args[0], args[1])
			if err != nil {
				return err
			}
			comparison, writeMarkdown = c, func(w io.Writer) error { return markdown.StateComparison(w, c) }
		} else {
			c, err := compare.Plans(base, head, args[0], args[1])
			if err != nil {
				return err
			}
			comparison, writeMarkdown = c, func(w io.Writer) error { return markdown.Comparison(w, c) }
		}

		switch {
		case diffJSON:
			encoded, err := json.MarshalIndent(comparison, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
			return err
		case diffMarkdown:
			return writeMarkdown(cmd.OutOrStdout())
		}
		comparison.Render()
		return nil
	},
}

func init() {
	diffCmd.Flags().BoolVar(&diffJSON, "json", false, "write the comparison to stdout as JSON")
	diffCmd.Flags().BoolVar(&diffMarkdown, "markdown", false, "write the comparison to stdout as Markdown")
	diffCmd.MarkFlagsMutuallyExclusive("json", "markdown")

	rootCmd.AddCommand(diffCmd)
}

// readSide reads one side of a comparison from path and says what it is. A
// saved report is reopened as it was saved and states its own kind. Anything
// else is plan JSON if it normalizes as a plan, or else state (JSON or a raw
// terraform.tfstate); input that is neither fails with the state error, which
// names how to produce state.
func readSide(path, projectPath string) (*view.Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if view.IsArtifact(raw) {
		report, err := view.ReadArtifact(raw)
		if err != nil {
			return nil, err
		}
		ui.Info("Reopening a saved report", "path", path, "generated", report.GeneratedAt.Format("2006-01-02 15:04"))
		return report, nil
	}
	if normalized, err := plan.Normalize(raw); err == nil {
		return view.BuildPlan(normalized, projectPath)
	}
	return stateReportFromBytes(raw, projectPath)
}
