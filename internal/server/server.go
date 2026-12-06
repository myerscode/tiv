// Package server serves a tiv report in the browser: a temporary
// localhost-only echo server rendering embedded Go templates from a view
// model, with a JSON API for the interactive graph.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/myerscode/tiv/internal/terraform"
	"github.com/myerscode/tiv/internal/ui"
	"github.com/myerscode/tiv/internal/view"
)

//go:embed web
var webFS embed.FS

// DefaultPort is tried first. When taken, a random free port is used.
const DefaultPort = 4747

// loopbackHost is the only host the report server answers to. Validating the
// Host header against it stops a DNS-rebinding page from reaching the report
// through a name that resolves to 127.0.0.1.
const loopbackHost = "127.0.0.1"

// contentSecurityPolicy locks the report down to its own origin. The graph
// libraries are bundled and served from /static, so scripts need no CDN and no
// inline allowance. 'unsafe-inline' remains only for styles, which React Flow
// injects inline and cannot be given a nonce here.
const contentSecurityPolicy = "default-src 'none'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"connect-src 'self'; " +
	"img-src 'self' data:; " +
	"font-src 'self' data:; " +
	"base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'none'"

// Options control how the report is served.
type Options struct {
	// Port to listen on. 0 means DefaultPort with fallback to random.
	Port int
	// Open the report in the default browser once serving.
	Open bool
}

// Serve renders the report over a temporary localhost web server, blocking
// until ctx is cancelled or the server fails.
func Serve(ctx context.Context, report *view.Report, opts Options) error {
	token, err := newToken()
	if err != nil {
		return err
	}
	e, err := newEcho(report, token)
	if err != nil {
		return err
	}

	listener, err := listen(opts.Port)
	if err != nil {
		return err
	}

	url := fmt.Sprintf("http://%s/?token=%s", listener.Addr(), token)
	ui.Serving(report.Kind, url)

	if opts.Open {
		ui.Debug("opening browser", "url", url)
		if err := openBrowser(url); err != nil {
			ui.Warn("Could not open browser automatically; open the URL manually", "error", err)
		}
	}

	// Generous limits: the report is local, but a stuck client should not hold a
	// connection open for the life of the server.
	srv := &http.Server{
		Handler:           e,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()

	select {
	case <-ctx.Done():
		// The parent ctx is already cancelled at this point; deriving the
		// grace period from it would skip the graceful drain entirely.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		//nolint:contextcheck // shutdown timeout must outlive the cancelled parent
		return srv.Shutdown(shutdownCtx)
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// listen binds to localhost on the requested port. When no port is
// requested and the default is taken, it falls back to a random free port
// with a notice.
func listen(port int) (net.Listener, error) {
	requested := port
	if requested == 0 {
		requested = DefaultPort
	}

	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", requested))
	if err == nil {
		return listener, nil
	}

	// A port the user named errors instead of falling back.
	if port != 0 {
		return nil, fmt.Errorf("listening on port %d: %w", port, err)
	}

	listener, randomErr := net.Listen("tcp", "127.0.0.1:0")
	if randomErr != nil {
		return nil, fmt.Errorf("listening on a local port: %w", randomErr)
	}
	ui.Warn("Default port is in use, using a random port instead", "default", DefaultPort)
	return listener, nil
}

// newEcho builds the echo instance with renderer, routes, and embedded
// static assets.
func newEcho(report *view.Report, token string) (*echo.Echo, error) {
	pages, err := templates()
	if err != nil {
		return nil, err
	}

	e := echo.New()
	e.Renderer = &renderer{pages: pages}
	// secureHeaders runs first so a rejected request carries them too.
	e.Use(secureHeaders, loopbackOnly)

	// The page and the API carry the report; the static assets are the same
	// embedded files for every report and carry none of it.
	gate := requireToken(token)
	e.GET("/", func(c *echo.Context) error {
		return c.Render(http.StatusOK, report.Kind, page{Report: report})
	}, gate)
	e.GET("/api/report", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, report)
	}, gate)

	static, err := fs.Sub(webFS, "web/static")
	if err != nil {
		return nil, fmt.Errorf("preparing static assets: %w", err)
	}
	e.StaticFS("/static", static)

	return e, nil
}

// newToken makes the per-run secret the report's URL carries. Binding to
// loopback keeps other machines out; the token keeps out other users and
// processes on this one, which can reach any loopback port.
func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating the report token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// requireToken rejects a request that does not carry the run's token.
func requireToken(token string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			given := c.Request().URL.Query().Get("token")
			if subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
				return c.String(http.StatusForbidden, "missing or wrong report token; open the URL tiv printed")
			}
			return next(c)
		}
	}
}

// loopbackOnly rejects any request whose Host header is not the loopback
// address. The server binds 127.0.0.1, so a request arriving under another
// host name was steered here by DNS rebinding; it never reaches the report.
func loopbackOnly(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		host := c.Request().Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != loopbackHost {
			return c.String(http.StatusBadRequest, "unexpected host")
		}
		return next(c)
	}
}

// secureHeaders sets the report's response headers. The report is a one-shot
// local view of possibly sensitive infrastructure data, so it denies framing,
// MIME sniffing, referrer leakage and cross-origin embedding, caches nothing,
// and constrains every resource to the report's own origin and the graph CDN.
func secureHeaders(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		h := c.Response().Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		return next(c)
	}
}

// page is what the layout renders: the report, and for a standalone export the
// assets it inlines. Assets is nil for the served report, which links them
// from /static instead.
type page struct {
	*view.Report
	Assets *inlineAssets
}

// renderer adapts html/template to echo's Renderer interface. Each page
// name maps to its own template set (layout + partials + page) so page
// "content" definitions don't collide.
type renderer struct {
	pages map[string]*template.Template
}

func (r *renderer) Render(_ *echo.Context, w io.Writer, name string, data any) error {
	page, ok := r.pages[name]
	if !ok {
		return fmt.Errorf("unknown report template %q", name)
	}
	return page.ExecuteTemplate(w, "layout", data)
}

// templates is the parsed template set per page. The templates are embedded
// and never change, so they are parsed once and shared; a parsed html/template
// is safe to execute concurrently.
var templates = sync.OnceValues(parseTemplates)

// parseTemplates loads a template set per page from the embedded files.
func parseTemplates() (map[string]*template.Template, error) {
	funcs := template.FuncMap{
		"json": func(v any) (template.JS, error) {
			encoded, err := json.Marshal(v)
			// json.Marshal escapes <, >, and & so the payload cannot
			// break out of its <script> element.
			//nolint:gosec // G203: input is our own marshaled view model
			return template.JS(encoded), err
		},
		// nest and inc carry the depth of nested attributes through the
		// recursive row templates, which indent by it.
		"nest": func(rows any, depth int) map[string]any { return map[string]any{"Rows": rows, "Depth": depth} },
		"inc":  func(n int) int { return n + 1 },
		// shortProvider shows "aws" on cards; the full source is the title.
		"shortProvider": terraform.ShortProvider,
	}

	pages := map[string]*template.Template{}
	for _, page := range []string{"plan", "state"} {
		set, err := template.New(page).Funcs(funcs).ParseFS(webFS,
			"web/templates/layout.tmpl",
			"web/templates/partials/*.tmpl",
			"web/templates/"+page+".tmpl")
		if err != nil {
			return nil, fmt.Errorf("parsing %s report templates: %w", page, err)
		}
		pages[page] = set
	}
	return pages, nil
}

// openBrowser opens url in the platform default browser.
//
//nolint:gosec // G204: url is our own loopback listener address, not user input
func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "linux":
		return exec.Command("xdg-open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		return fmt.Errorf("unsupported platform %s", runtime.GOOS)
	}
}
