package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/myerscode/tiv/internal/fixtures"
)

// loopbackRequest builds a GET carrying the loopback host the server answers to.
func loopbackRequest(path string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "127.0.0.1:4747"
	return req
}

func TestServer_securityHeadersOnEveryRoute(t *testing.T) {
	t.Parallel()

	report := fixtures.PlanReport(t, "Short")
	routes := []string{"/", "/api/report", "/static/app.css"}

	wantHeaders := map[string]func(string) bool{
		"X-Content-Type-Options":       func(v string) bool { return v == "nosniff" },
		"Referrer-Policy":              func(v string) bool { return v == "no-referrer" },
		"Cross-Origin-Resource-Policy": func(v string) bool { return v == "same-origin" },
		"Cache-Control":                func(v string) bool { return v == "no-store" },
		"Content-Security-Policy":      func(v string) bool { return v != "" },
	}

	for _, route := range routes {
		t.Run(route, func(t *testing.T) {
			t.Parallel()
			rec := serve(t, report, loopbackRequest(route))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200", route, rec.Code)
			}
			for name, ok := range wantHeaders {
				got := rec.Header().Get(name)
				if !ok(got) {
					t.Errorf("%s header = %q on %s", name, got, route)
				}
			}
		})
	}
}

func TestServer_cspConstrainsResources(t *testing.T) {
	t.Parallel()

	rec := serve(t, fixtures.StateReport(t, "Short"), loopbackRequest("/"))
	csp := rec.Header().Get("Content-Security-Policy")

	// The policy denies by default and forbids framing and object embedding,
	// so a report cannot be reframed or made to load a plugin.
	for _, want := range []string{
		"default-src 'none'",
		"frame-ancestors 'none'",
		"object-src 'none'",
		"base-uri 'none'",
	} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing %q:\n%s", want, csp)
		}
	}

	// Scripts come only from the report's own origin: the graph libraries are
	// bundled and served from /static, with no CDN and no inline script. A
	// client fetches the report payload from the same origin too.
	if !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("CSP does not confine scripts to the report origin:\n%s", csp)
	}
	if strings.Contains(csp, "esm.sh") {
		t.Errorf("CSP still allows the CDN after bundling:\n%s", csp)
	}
	if !strings.Contains(csp, "connect-src 'self'") {
		t.Errorf("CSP does not permit same-origin fetches:\n%s", csp)
	}
}

func TestServer_rejectsNonLoopbackHost(t *testing.T) {
	t.Parallel()

	report := fixtures.PlanReport(t, "Short")

	tests := []struct {
		name string
		host string
		want int
	}{
		{name: "loopback ip", host: "127.0.0.1:4747", want: http.StatusOK},
		{name: "loopback no port", host: "127.0.0.1", want: http.StatusOK},
		{name: "rebinding name", host: "attacker.example.com", want: http.StatusBadRequest},
		{name: "localhost name", host: "localhost:4747", want: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/api/report", nil)
			req.Host = tt.host
			rec := serve(t, report, req)
			if rec.Code != tt.want {
				t.Errorf("host %q = %d, want %d", tt.host, rec.Code, tt.want)
			}
		})
	}
}

func TestServer_servesThirdPartyNotices(t *testing.T) {
	t.Parallel()

	report := fixtures.PlanReport(t, "Short")
	page := serve(t, report, loopbackRequest("/"))
	if !strings.Contains(page.Body.String(), `href="/static/THIRD_PARTY_NOTICES.txt"`) {
		t.Error("the report does not link to the third-party notices")
	}
	notices := serve(t, report, loopbackRequest("/static/THIRD_PARTY_NOTICES.txt"))
	if notices.Code != http.StatusOK || !strings.Contains(notices.Body.String(), "elkjs") {
		t.Errorf("GET notices = %d, body missing elkjs", notices.Code)
	}
}

func TestServer_doesNotServeGraphSource(t *testing.T) {
	t.Parallel()

	// Only the bundle runs in the page; its unbundled source lives outside the
	// embedded tree and must not be reachable from the report.
	rec := serve(t, fixtures.PlanReport(t, "Short"), loopbackRequest("/static/graph.js"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /static/graph.js = %d, want 404", rec.Code)
	}
}

func TestServer_securityHeadersOnErrorResponses(t *testing.T) {
	t.Parallel()

	report := fixtures.PlanReport(t, "Short")
	tests := []struct {
		name, method, host, path string
		want                     int
	}{
		{name: "rejected host", method: http.MethodGet, host: "evil.example", path: "/", want: http.StatusBadRequest},
		{name: "unknown route", method: http.MethodGet, host: "127.0.0.1", path: "/nope", want: http.StatusNotFound},
		{name: "wrong method", method: http.MethodPost, host: "127.0.0.1", path: "/api/report", want: http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Host = tt.host
			rec := serve(t, report, req)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
			if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Error("error response is missing the security headers")
			}
		})
	}
}
