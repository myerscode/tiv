package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/myerscode/tiv/internal/console"
	"github.com/myerscode/tiv/internal/server"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
	"github.com/spf13/cobra"
)

// reportFlags are the flags the plan and state commands share: where the
// report goes, and the directory terraform runs in.
type reportFlags struct {
	port     int
	open     bool
	chdir    string
	console  bool
	browser  bool
	markdown bool
	output   string
}

// register adds the shared flags to cmd. They are registered in one place so
// the two commands cannot drift apart.
func (f *reportFlags) register(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.IntVar(&f.port, "port", 0, fmt.Sprintf("port to serve the report on (default %d, falling back to a random port)", server.DefaultPort))
	flags.BoolVar(&f.open, "open", true, "open the report in your browser")
	flags.StringVar(&f.chdir, "chdir", "", "directory to run terraform in (passed through as terraform -chdir)")
	flags.BoolVar(&f.console, "console", false, "render the report as an interactive terminal UI")
	flags.BoolVar(&f.browser, "browser", false, "serve the report in the browser (the current default)")
	flags.BoolVar(&f.markdown, "markdown", false, "write the report to stdout as Markdown with Mermaid diagrams")
	flags.StringVarP(&f.output, "output", "o", "", "write the report to this file instead of serving it: .html (self-contained viewer) or .json (saved report, reopen with tiv)")
	cmd.MarkFlagsMutuallyExclusive("console", "browser", "markdown", "output")
}

// checkOutput refuses an --output path that is the input file, named by flag or
// found by default. Writing the report over it would replace the user's
// terraform export, and the next run would reopen a stale report instead. It
// runs before any input is read or terraform is run.
func (f *reportFlags) checkOutput(cmd *cobra.Command, in inputSource) error {
	if f.output == "" {
		return nil
	}
	projectPath, err := projectPath(f.chdir)
	if err != nil {
		return err
	}
	inputs := make([]string, 0, len(in.defaults)+1)
	if cmd.Flags().Changed(in.flag) {
		inputs = append(inputs, *in.flagPath)
	}
	for _, name := range in.defaults {
		inputs = append(inputs, filepath.Join(projectPath, name))
	}
	// No file at the output path yet means nothing to overwrite.
	if out, statErr := os.Stat(f.output); statErr == nil {
		for _, input := range inputs {
			if info, err := os.Stat(input); err == nil && os.SameFile(out, info) {
				return fmt.Errorf("--output %s would overwrite the %s input; choose another path", f.output, in.noun)
			}
		}
	}
	return nil
}

// present delivers report the way the flags ask: to a file, as Markdown on
// stdout, in the terminal, or (the default) in the browser.
func (f *reportFlags) present(cmd *cobra.Command, report *view.Report, markdown func(io.Writer, *view.Report) error) error {
	switch {
	case f.output != "":
		noteBrowserFlagsIgnored(cmd)
		return writeReport(f.output, report)
	case f.markdown:
		noteBrowserFlagsIgnored(cmd)
		return markdown(cmd.OutOrStdout(), report)
	case f.console:
		noteBrowserFlagsIgnored(cmd)
		return console.Run(cmd.Context(), report)
	}
	return server.Serve(cmd.Context(), report, server.Options{Port: f.port, Open: f.open})
}

// inputSource describes where a command reads its input from, in precedence
// order: its explicit flag, piped stdin, then default files in the project.
type inputSource struct {
	noun     string   // "plan" or "state", for messages
	flag     string   // name of the explicit path flag
	flagPath *string  // value of that flag
	defaults []string // default file names, looked up in the project directory
}

// reportFromInput builds a report from the first input source that exists. It
// returns nil with no error when there is none, so the caller can fall back to
// running terraform. A default file that cannot be used is skipped with a
// warning; a file named by flag or piped in is an error.
func reportFromInput(cmd *cobra.Command, in inputSource, projectPath string, parse func([]byte) (*view.Report, error)) (*view.Report, error) {
	build := func(raw []byte) (*view.Report, error) {
		if view.IsArtifact(raw) {
			noteBuildFlagsIgnored(cmd)
		}
		return parse(raw)
	}

	if cmd.Flags().Changed(in.flag) {
		ui.Debug("reading "+in.noun+" from flag", "path", *in.flagPath)
		raw, err := os.ReadFile(*in.flagPath)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", *in.flagPath, err)
		}
		return build(raw)
	}

	if stdinIsPiped() {
		ui.Debug("reading " + in.noun + " from stdin")
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, fmt.Errorf("reading stdin: %w", err)
		}
		return build(raw)
	}

	candidates := make([]string, len(in.defaults))
	for i, name := range in.defaults {
		candidates[i] = filepath.Join(projectPath, name)
	}
	if path := firstExistingFile(candidates...); path != "" {
		ui.Debug("reading "+in.noun+" from default file", "path", path)
		raw, err := os.ReadFile(path)
		if err == nil {
			var report *view.Report
			if report, err = build(raw); err == nil {
				return report, nil
			}
		}
		ui.Warn("Ignoring unusable "+in.noun+" file", "path", path, "reason", err)
	}
	return nil, nil
}

// buildFlags only shape a report built from terraform: where terraform runs and
// the variables a plan is made with.
var buildFlags = []string{"chdir", "var", "var-file"}

// noteBuildFlagsIgnored warns about any build flag given alongside a saved
// report, which is reopened as it was saved.
func noteBuildFlagsIgnored(cmd *cobra.Command) {
	var ignored []string
	for _, name := range buildFlags {
		if flag := cmd.Flags().Lookup(name); flag != nil && flag.Changed {
			ignored = append(ignored, "--"+name)
		}
	}
	if len(ignored) > 0 {
		ui.Warn("Ignoring flags that do not apply to a saved report", "flags", strings.Join(ignored, ", "))
	}
}

// reopenArtifact returns the report saved in raw when raw is a saved tiv
// report, and handled=false when it is not one. A saved report of another kind
// is refused, naming the command that opens it.
func reopenArtifact(raw []byte, kind string) (report *view.Report, handled bool, err error) {
	if !view.IsArtifact(raw) {
		return nil, false, nil
	}
	report, err = view.ReadArtifact(raw)
	if err != nil {
		return nil, true, err
	}
	// The report shows the infrastructure as it was, not as it is now.
	ui.Info("Reopening a saved report", "generated", report.GeneratedAt.Format("2006-01-02 15:04"))
	if report.Kind != kind {
		return nil, true, fmt.Errorf("this is a saved %s report; open it with tiv %s", report.Kind, report.Kind)
	}
	return report, true, nil
}
