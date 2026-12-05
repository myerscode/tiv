package server

import (
	"github.com/labstack/echo/v5"
	"github.com/myerscode/tiv/internal/view"
)

// NewEcho lets the tests build the routed handler the way Serve does and drive
// it with httptest, so no port is bound and no browser is opened. Nothing here
// reaches the production build.
func NewEcho(report *view.Report) (*echo.Echo, error) { return newEcho(report, TestToken) }

// TestToken is the report token the handler NewEcho builds expects.
const TestToken = "test-token"

// StaticFile reads an embedded static asset, so a test can check what the
// export inlines before it is wrapped in the page.
func StaticFile(name string) ([]byte, error) { return webFS.ReadFile("web/static/" + name) }
