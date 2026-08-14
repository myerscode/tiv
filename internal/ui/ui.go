// Package ui owns terminal output: styled logging via charmbracelet/log
// honoring verbose/quiet modes, and styled result lines. Logs go to stderr
// so stdout stays clean for data output (reports, JSON) and piping.
package ui

import (
	"fmt"
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/log"
)

// brand is the tiv accent color, matching the web report.
const brand = lipgloss.Color("#0d9488")

var (
	logger = log.NewWithOptions(os.Stderr, log.Options{
		ReportTimestamp: false,
	})

	quiet bool

	brandStyle = lipgloss.NewStyle().Foreground(brand).Bold(true)
	urlStyle   = lipgloss.NewStyle().Foreground(brand).Bold(true).Underline(true)
	dimStyle   = lipgloss.NewStyle().Faint(true)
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
	fmt.Printf("%s %s report %s %s\n",
		brandStyle.Render("⬢ tiv"),
		kind,
		urlStyle.Render(url),
		dimStyle.Render("(Ctrl+C to stop)"))
}
