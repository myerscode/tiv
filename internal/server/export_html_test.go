package server_test

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/server"
	"github.com/myerscode/tiv/internal/view"
)

// resourceLoad matches an attribute or CSS rule that would fetch something
// over the network. The export must contain none: it opens from disk and makes
// no request.
var resourceLoad = regexp.MustCompile(`(?i)(src|href)\s*=\s*"[^"]*(https?:|//|/static)[^"]*"|@import|url\(\s*["']?https?:`)

func TestExport_selfContainedHTML(t *testing.T) {
	t.Parallel()

	for _, size := range fixtures.Sizes {
		for _, kind := range []string{"plan", "state"} {
			t.Run(kind+" "+size, func(t *testing.T) {
				t.Parallel()
				report := reportOf(t, kind, size)

				var buf bytes.Buffer
				if err := server.Export(&buf, report); err != nil {
					t.Fatalf("Export() error: %v", err)
				}
				html := buf.String()

				if !strings.HasPrefix(strings.TrimSpace(html), "<!DOCTYPE html>") {
					t.Error("export is not an HTML document")
				}
				// No resource is loaded over the network or from a server path.
				if loc := resourceLoad.FindString(html); loc != "" {
					t.Errorf("export would fetch a resource: %q", loc)
				}
				// The report data and the bundled graph are inlined.
				if !strings.Contains(html, `id="tiv-data"`) {
					t.Error("export has no inlined report data")
				}
				if !strings.Contains(html, "xyflow") {
					t.Error("export has no inlined graph bundle")
				}
			})
		}
	}
}

func TestExport_dataSurvivesRoundTrip(t *testing.T) {
	t.Parallel()

	report := fixtures.PlanReport(t, "Grande")
	var buf bytes.Buffer
	if err := server.Export(&buf, report); err != nil {
		t.Fatalf("Export() error: %v", err)
	}

	// The inlined JSON is the report a reader would open: pull it back out and
	// confirm the kind and graph size came through.
	data := between(t, buf.String(), `id="tiv-data">`, `</script>`)
	var got view.Report
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("inlined data is not a report: %v", err)
	}
	if got.Kind != report.Kind {
		t.Errorf("Kind = %q, want %q", got.Kind, report.Kind)
	}
	if got.Graph == nil || len(got.Graph.Nodes) != len(report.Graph.Nodes) {
		t.Errorf("graph did not survive the export")
	}
}

func between(t *testing.T, s, start, end string) string {
	t.Helper()
	i := strings.Index(s, start)
	if i < 0 {
		t.Fatalf("start marker %q not found", start)
	}
	rest := s[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		t.Fatalf("end marker %q not found", end)
	}
	return rest[:j]
}

func TestExport_carriesThirdPartyNotices(t *testing.T) {
	t.Parallel()

	// The export redistributes the bundled graph libraries, so it has to carry
	// their licenses itself: it is opened from disk, where no link resolves.
	var buf bytes.Buffer
	if err := server.Export(&buf, fixtures.StateReport(t, "Short")); err != nil {
		t.Fatalf("Export() error: %v", err)
	}
	html := buf.String()
	for _, want := range []string{"elkjs", "Eclipse Public License", "react-dom", "MIT License", "d3-zoom"} {
		if !strings.Contains(html, want) {
			t.Errorf("export notices do not mention %q", want)
		}
	}
}

func TestExport_inlinedScriptsCannotCloseTheirTag(t *testing.T) {
	t.Parallel()

	// The scripts are inlined verbatim, so a literal "</script" inside one
	// would end its element early and break the page. A rebuilt bundle that
	// contains one has to fail here rather than in a reader's browser. Each
	// inlined file is checked whole, before it is wrapped in a tag.
	for _, name := range []string{"graph.bundle.js", "app.js"} {
		body, err := server.StaticFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		if strings.Contains(strings.ToLower(string(body)), "</script") {
			t.Errorf("%s contains a closing script tag and cannot be inlined", name)
		}
	}
}
