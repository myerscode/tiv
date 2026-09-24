package cmd

// The input-resolution helpers, reachable by the tests without becoming part
// of the package's surface.
var (
	FirstExistingFile = firstExistingFile
	ProjectPath       = projectPath
	RootCmd           = rootCmd
)
