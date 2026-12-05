package cmd

import "github.com/spf13/pflag"

// The input-resolution helpers, reachable by the tests without becoming part
// of the package's surface.
var (
	FirstExistingFile = firstExistingFile
	ProjectPath       = projectPath
	RootCmd           = rootCmd
	ValidateOutput    = validateOutput
	WriteReport       = writeReport
)

// ResetFlags returns every flag on the root command and its subcommands to its
// default and clears its Changed mark. Cobra keeps both between Execute calls,
// so without this one test's --output or --plan leaks into the next.
func ResetFlags() {
	reset := func(f *pflag.Flag) {
		if slice, ok := f.Value.(pflag.SliceValue); ok {
			_ = slice.Replace(nil)
		} else {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	}
	rootCmd.PersistentFlags().VisitAll(reset)
	for _, sub := range rootCmd.Commands() {
		sub.Flags().VisitAll(reset)
	}
}
