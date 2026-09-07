// Package ui owns terminal output: styled logging via charmbracelet/log
// honoring verbose/quiet modes, and styled result lines. Logs go to stderr
// so stdout stays clean for data output (reports, JSON) and piping.
package ui

import (
	"os"

	"charm.land/lipgloss/v2"
	"charm.land/log/v2"
)

var (
	logger = log.NewWithOptions(os.Stderr, log.Options{
		ReportTimestamp: false,
	})

	quiet bool
)

// Configure sets the verbosity: quiet shows errors only, verbose enables
// debug logging. Verbose is ignored when quiet is set.
func Configure(verbose, quietMode bool) {
	quiet = quietMode
	switch {
	case quiet:
		logger.SetLevel(log.ErrorLevel)
	case verbose:
		logger.SetLevel(log.DebugLevel)
	default:
		logger.SetLevel(log.InfoLevel)
	}
}

// Debug logs progress detail shown only with --verbose.
func Debug(msg string, keyvals ...any) { logger.Debug(msg, keyvals...) }

// Info logs progress messages hidden by --quiet.
func Info(msg string, keyvals ...any) { logger.Info(msg, keyvals...) }

// Warn logs recoverable problems hidden by --quiet.
func Warn(msg string, keyvals ...any) { logger.Warn(msg, keyvals...) }

// Error logs failures. Always shown, even in quiet mode.
func Error(msg string, keyvals ...any) { logger.Error(msg, keyvals...) }

// Serving prints the hero line for a running report server to stdout. It is
// the command's primary output and prints even in quiet mode.
func Serving(kind, url string) {
	_, _ = lipgloss.Printf("%s %s report %s %s\n",
		Brand.Render("⬢ tiv"),
		kind,
		URL.Render(url),
		Subtle.Render("(Ctrl+C to stop)"))
}
