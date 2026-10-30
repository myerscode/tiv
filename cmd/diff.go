package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/myerscode/tiv/internal/compare"
	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

var (
	diffJSON     bool
	diffMarkdown bool
)

var diffCmd = &cobra.Command{
	Use:   "diff BASE HEAD",
	Short: "Compare two Terraform plans",
	Long: "Compare two Terraform plans: the changes the head plan adds, drops,\n" +
		"or makes differently from the base plan, attribute by attribute, and\n" +
		"the outputs it changes differently.\n\n" +
		"BASE and HEAD are each plan JSON (terraform show -json plan.out) or a\n" +
		"plan report saved with tiv plan -o. Typically BASE is planned from the\n" +
		"main branch and HEAD from a pull request against the same state:\n\n" +
		"  terraform show -json base.tfplan > base.json\n" +
		"  terraform show -json head.tfplan > head.json\n" +
		"  tiv diff base.json head.json\n\n" +
		"tiv diff never runs terraform.",
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true

		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		base, err := readPlanSide(args[0], wd)
		if err != nil {
			return fmt.Errorf("base plan: %w", err)
		}
		head, err := readPlanSide(args[1], wd)
		if err != nil {
			return fmt.Errorf("head plan: %w", err)
		}

		comparison, err := compare.Plans(base, head, args[0], args[1])
		if err != nil {
			return err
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
			return markdown.Comparison(cmd.OutOrStdout(), comparison)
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

// readPlanSide reads one side of a comparison from path: plan JSON, or a saved
// plan report, which is reopened as it was saved.
func readPlanSide(path, projectPath string) (*view.Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return planReportFromBytes(raw, projectPath)
}
