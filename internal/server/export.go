package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io"

	"github.com/myerscode/tiv/internal/view"
)

// Export writes a self-contained HTML report to w. The file embeds the report
// data, the stylesheets and the bundled graph script inline, so it opens from
// disk with no server and makes no network request. It reveals the same
// infrastructure names and topology the served report does; treat it as a
// shareable artifact and review it before sending it on.
func Export(w io.Writer, report *view.Report) error {
	pages, err := parseInlineTemplates()
	if err != nil {
		return err
	}
	page, ok := pages[report.Kind]
	if !ok {
		return fmt.Errorf("unknown report kind %q", report.Kind)
	}

	assets, err := readInlineAssets()
	if err != nil {
		return err
	}

	data := struct {
		*view.Report
		Assets inlineAssets
	}{Report: report, Assets: assets}

	var buf bytes.Buffer
	if err := page.ExecuteTemplate(&buf, "layout", data); err != nil {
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
}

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

	return inlineAssets{
		AppCSS:    template.CSS(appCSS),
		XYFlowCSS: template.CSS(xyflowCSS),
		GraphJS:   template.JS(graphJS),
		AppJS:     template.JS(appJS),
	}, nil
}

// parseInlineTemplates loads a standalone-document template set per page: the
// inline layout, the shared partials and that page body. Each page defines its
// own "content", so the pages are parsed into separate sets, exactly as the
// served renderer does.
func parseInlineTemplates() (map[string]*template.Template, error) {
	funcs := template.FuncMap{
		"json": func(v any) (template.JS, error) {
			encoded, err := json.Marshal(v)
			//nolint:gosec // G203: input is our own marshaled view model
			return template.JS(encoded), err
		},
		"nest": func(rows any, depth int) map[string]any { return map[string]any{"Rows": rows, "Depth": depth} },
		"inc":  func(n int) int { return n + 1 },
	}

	pages := map[string]*template.Template{}
	for _, page := range []string{"plan", "state"} {
		set, err := template.New(page).Funcs(funcs).ParseFS(webFS,
			"web/templates/layout-inline.tmpl",
			"web/templates/partials/*.tmpl",
			"web/templates/"+page+".tmpl")
		if err != nil {
			return nil, fmt.Errorf("parsing %s HTML export templates: %w", page, err)
		}
		pages[page] = set
	}
	return pages, nil
}
