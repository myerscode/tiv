package server

// NewEcho lets the tests build the routed handler the way Serve does and drive
// it with httptest, so no port is bound and no browser is opened. Nothing here
// reaches the production build.
var NewEcho = newEcho

// StaticFile reads an embedded static asset, so a test can check what the
// export inlines before it is wrapped in the page.
func StaticFile(name string) ([]byte, error) { return webFS.ReadFile("web/static/" + name) }
