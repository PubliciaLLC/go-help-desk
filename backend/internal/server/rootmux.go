package server

import "net/http"

// NewRootMux is the mux the process serves: everything that is not under the
// /api router's own chain. main builds it and so do the tests, so a path that
// works in a test is a path that works in production.
//
//   - /mcp and /mcp/ go to mcpHandler (already wrapped by ProtectMCP; this mux
//     sits outside srv's middleware chain, and mounted bare every MCP tool was
//     once reachable with no credentials).
//   - /api/ and /health go to srv.
//   - /.well-known/ and /oauth/ go to srv.OAuthHandler(): discovery,
//     registration and the rest of the MCP connection endpoints. They answer in
//     the OAuth shape, read no session and take no cookie.
//   - everything else is the SPA.
func NewRootMux(srv *Server, mcpHandler, spa http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	// "/mcp" must be registered as well as "/mcp/": the mux answers an exact
	// "/mcp" with a 307 to "/mcp/" before any handler runs, so without this line
	// the Streamable HTTP endpoint is redirected ahead of the auth chain, and
	// clients that do not re-POST across a redirect cannot connect. The CI smoke
	// check on /mcp reads 307 instead of 401 if it goes missing.
	mux.Handle("/mcp", mcpHandler)  // Streamable HTTP
	mux.Handle("/mcp/", mcpHandler) // /mcp/ (Streamable HTTP alias), /mcp/sse, /mcp/message
	mux.Handle("/api/", srv)
	mux.Handle("/health", srv)
	oauth := srv.OAuthHandler()
	mux.Handle("/.well-known/", oauth)
	mux.Handle("/oauth/", oauth)
	mux.Handle("/", spa)
	return mux
}
