package server

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"sync"

	"github.com/myerscode/tiv/internal/view"
)

// Export writes a self-contained HTML report to w. The file embeds the report
// data, the stylesheets and the bundled graph script inline, so it opens from
// disk with no server and makes no network request. It reveals the same
// infrastructure names and topology the served report does; treat it as a
// shareable artifact and review it before sending it on.
func Export(w io.Writer, report *view.Report) error {
	pages, err := templates()
	if err != nil {
		return err
	}
	set, ok := pages[report.Kind]
	if !ok {
		return fmt.Errorf("unknown report kind %q", report.Kind)
	}

	assets, err := inlined()
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := set.ExecuteTemplate(&buf, "layout", page{Report: report, Assets: &assets}); err != nil {
		return fmt.Errorf("rendering %s HTML export: %w", report.Kind, err)
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("writing HTML export: %w", err)
	}
	return nil
}

// inlineAssets holds the embedded files the export inlines, each as a type the
// template can emit without re-escaping.
type inlineAssets struct {
	AppCSS    template.CSS
	XYFlowCSS template.CSS
	GraphJS   template.JS
	AppJS     template.JS
	// Notices is plain text, escaped into the page like any other value.
	Notices string
}

// inlined is the export's inlined assets, read from the embedded files once.
var inlined = sync.OnceValues(readInlineAssets)

// readInlineAssets loads the stylesheets and scripts the export inlines from
// the embedded files. The graph script is the bundled, self-contained build.
//
//nolint:gosec // G203: all four files are our own embedded build output
func readInlineAssets() (inlineAssets, error) {
	read := func(name string) ([]byte, error) {
		b, err := webFS.ReadFile("web/static/" + name)
		if err != nil {
			return nil, fmt.Errorf("reading embedded %s: %w", name, err)
		}
		return b, nil
	}

	appCSS, err := read("app.css")
	if err != nil {
		return inlineAssets{}, err
	}
	xyflowCSS, err := read("xyflow.css")
	if err != nil {
		return inlineAssets{}, err
	}
	graphJS, err := read("graph.bundle.js")
	if err != nil {
		return inlineAssets{}, err
	}
	appJS, err := read("app.js")
	if err != nil {
		return inlineAssets{}, err
	}
	notices, err := read("THIRD_PARTY_NOTICES.txt")
	if err != nil {
		return inlineAssets{}, err
	}

	return inlineAssets{
		AppCSS:    template.CSS(appCSS),
		XYFlowCSS: template.CSS(xyflowCSS),
		GraphJS:   template.JS(graphJS),
		AppJS:     template.JS(appJS),
		Notices:   string(notices),
	}, nil
}
