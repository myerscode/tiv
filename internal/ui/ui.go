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

// Configure sets verbosity: quiet shows errors only, verbose adds debug logging
// and is ignored when quiet is set.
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

// Debug logs detail shown only with --verbose.
func Debug(msg string, keyvals ...any) { logger.Debug(msg, keyvals...) }

// Info logs progress messages hidden by --quiet.
func Info(msg string, keyvals ...any) { logger.Info(msg, keyvals...) }

// Warn logs recoverable problems hidden by --quiet.
func Warn(msg string, keyvals ...any) { logger.Warn(msg, keyvals...) }

// Error logs failures. Always shown, even in quiet mode.
func Error(msg string, keyvals ...any) { logger.Error(msg, keyvals...) }

// Header prints a section heading, owning the blank line above it. A lipgloss
// top margin can't: it pads that blank line out to the heading's width.
func Header(format string, a ...any) {
	line(Style.Header.Render(lipgloss.Sprintf(format, a...)))
}

// Label prints a title into the shared title column, leaving the line open.
func Label(format string, a ...any) {
	inline(Style.Label.Render(lipgloss.Sprintf(format, a...)))
}

// Print writes body text, continuing a line opened by Label.
func Print(format string, a ...any) {
	inline(Style.Line.Render(lipgloss.Sprintf(format, a...)))
}

// Println is Print with a line break.
func Println(format string, a ...any) {
	line(Style.Line.Render(lipgloss.Sprintf(format, a...)))
}

// Serving prints the hero line for a running report server. It is the command's
// primary output, so it prints even in quiet mode.
func Serving(kind, url string) {
	line(lipgloss.Sprintf("%s %s report %s %s",
		Style.Brand.Render("◆ tiv"),
		kind,
		Style.URL.Render(url),
		Style.Subtle.Render("(Ctrl+C to stop)")))
}

// inline writes styled text to stdout, leaving the cursor on the line. A failed
// terminal write is not worth reporting, so the error is dropped.
func inline(text string) {
	_, _ = lipgloss.Print(text)
}

// line is inline with a trailing newline.
func line(text string) {
	_, _ = lipgloss.Println(text)
}

// Plural appends an "s" to noun unless count is exactly one.
func Plural(count int, noun string) string {
	if count == 1 {
		return noun
	}
	return noun + "s"
}
