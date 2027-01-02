package server_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// The SPA handler serves only what is in its file system, and never a dotfile
// or a file of a restricted kind (see ui.RestrictedFile). The fixture holds
// real secrets under those names, so a 404 that still leaked the bytes would
// show here.

const (
	dotEnvBody   = "DATABASE_URL=postgres://u:hunter2@db/ghd\n"
	pemBody      = "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\n"
	sourceMapBod = `{"version":3,"sources":["src/secret.ts"],"sourcesContent":["const k = 'hunter2'"]}`
	gitConfigBod = "[remote \"origin\"]\n\turl = https://token@example.invalid/x\n"
)

func restrictedFixture() fstest.MapFS {
	return fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte(shellFixture)},
		"app.js":        &fstest.MapFile{Data: []byte("export {}")},
		"assets/app.js": &fstest.MapFile{Data: []byte("export {}")},
		"app.js.map":    &fstest.MapFile{Data: []byte(sourceMapBod)},
		"secrets.pem":   &fstest.MapFile{Data: []byte(pemBody)},
		".env":          &fstest.MapFile{Data: []byte(dotEnvBody)},
		".env.local":    &fstest.MapFile{Data: []byte(dotEnvBody)},
		"backend/.env":  &fstest.MapFile{Data: []byte(dotEnvBody)},
		".git/config":   &fstest.MapFile{Data: []byte(gitConfigBod)},
	}
}

func restrictedHandler() http.Handler {
	return server.NewSPAHandler(restrictedFixture(), func(context.Context) string { return defaultBlock }, "http://localhost:8080")
}

func TestSPAHandler_RefusesRestrictedPaths(t *testing.T) {
	secrets := []string{"hunter2", "PRIVATE KEY", "secret.ts", "token@example"}
	cases := []struct {
		name string
		path string
	}{
		{"dotfile", "/.env"},
		{"dotfile with suffix", "/.env.local"},
		{"dotfile in a directory", "/backend/.env"},
		{"dot directory", "/.git/config"},
		{"traversal to a dotfile", "/static/../.env"},
		{"percent-encoded dots", "/%2e%2eenv"},
		{"percent-encoded dot and name", "/.%65nv"},
		{"encoded traversal", "/%2e%2e/.env"},
		{"restricted extension", "/secrets.pem"},
		{"source map", "/app.js.map"},
		{"upper-case extension", "/SECRETS.PEM"},
	}
	h := restrictedHandler()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))
			res := rr.Result()
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)

			require.Equal(t, http.StatusNotFound, res.StatusCode, "path %q", tc.path)
			require.NotContains(t, string(body), "<!doctype", "the app shell must not be served")
			require.Equal(t, "nosniff", res.Header.Get("X-Content-Type-Options"))
			require.Equal(t, "DENY", res.Header.Get("X-Frame-Options"))
			require.NotEmpty(t, res.Header.Get("Content-Security-Policy"))
			for _, s := range secrets {
				require.NotContains(t, string(body), s)
			}
		})
	}
}

func TestSPAHandler_ServesOrdinaryPaths(t *testing.T) {
	cases := []struct {
		name, path, wantType string
		wantBody             string
	}{
		{"root is the shell", "/", "text/html", "<div id=\"root\">"},
		{"index by name is the shell", "/index.html", "text/html", "<div id=\"root\">"},
		{"asset", "/app.js", "", "export {}"},
		{"nested asset", "/assets/app.js", "", "export {}"},
		{"client-side route", "/tickets/123", "text/html", "<div id=\"root\">"},
	}
	h := restrictedHandler()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))
			res := rr.Result()
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)

			require.Equal(t, http.StatusOK, res.StatusCode, "path %q", tc.path)
			if tc.wantType != "" {
				require.True(t, strings.HasPrefix(res.Header.Get("Content-Type"), tc.wantType))
			}
			require.Contains(t, string(body), tc.wantBody)
		})
	}
}
