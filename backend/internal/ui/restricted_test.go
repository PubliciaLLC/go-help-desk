package ui

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// badEmbedPath reports whether a path in the embedded build must not be there:
// a dotfile or dot directory, an underscore-prefixed element, or a restricted name.
func badEmbedPath(p string) bool {
	for _, el := range strings.Split(p, "/") {
		if strings.HasPrefix(el, ".") || strings.HasPrefix(el, "_") {
			return true
		}
	}
	return RestrictedFile(p)
}

// badPaths lists every file in fsys that badEmbedPath refuses.
func badPaths(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	var bad []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != "." && badEmbedPath(p) {
			bad = append(bad, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking: %v", err)
	}
	return bad
}

func TestEmbeddedFilesAreServable(t *testing.T) {
	if bad := badPaths(t, FS()); len(bad) > 0 {
		t.Fatalf("embedded build holds files the web server must never serve: %v", bad)
	}
}

func TestBadEmbedPathCatchesRestrictedNames(t *testing.T) {
	cases := []struct {
		name string
		path string
		bad  bool
	}{
		{"dotfile", ".env", true},
		{"dot directory", ".git/config", true},
		{"underscore file", "_x", true},
		{"underscore directory", "_internal/app.js", true},
		{"pem", "a.pem", true},
		{"source map", "app.js.map", true},
		{"key", "server.key", true},
		{"sql dump", "dump.sql", true},
		{"sqlite", "data.sqlite", true},
		{"backup", "index.html.bak", true},
		{"log", "debug.log", true},
		{"id_rsa", "keys/id_rsa", true},
		{"Dockerfile", "Dockerfile", true},
		{"compose file", "docker-compose.prod.yml", true},
		{"compose yaml", "docker-compose.yaml", true},
		{"compose short name yml", "compose.yml", true},
		{"compose short name yaml", "deploy/compose.yaml", true},
		{"id_ed25519", "keys/id_ed25519", true},
		{"id_ecdsa", "id_ecdsa", true},
		{"sqlite3", "data.sqlite3", true},
		{"zip", "backup.zip", true},
		{"gzip", "dump.sql.gz", true},
		{"htpasswd", "conf/.htpasswd", true},
		{"ordinary yaml", "config.yaml", false},
		{"ordinary bundle", "assets/index-4f2a.js", false},
		{"ordinary stylesheet", "assets/index.css", false},
		{"index", "index.html", false},
		{"favicon", "favicon.svg", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := badEmbedPath(tc.path); got != tc.bad {
				t.Fatalf("badEmbedPath(%q) = %v, want %v", tc.path, got, tc.bad)
			}
		})
	}
}

func TestBadPathsFindsEachBadName(t *testing.T) {
	fsys := fstest.MapFS{
		".env":          &fstest.MapFile{},
		".git/config":   &fstest.MapFile{},
		"_x":            &fstest.MapFile{},
		"a.pem":         &fstest.MapFile{},
		"app.js.map":    &fstest.MapFile{},
		"index.html":    &fstest.MapFile{},
		"assets/app.js": &fstest.MapFile{},
	}
	got := badPaths(t, fsys)
	want := map[string]bool{".env": true, ".git": true, ".git/config": true, "_x": true, "a.pem": true, "app.js.map": true}
	if len(got) != len(want) {
		t.Fatalf("badPaths = %v, want the %d paths above", got, len(want))
	}
	for _, p := range got {
		if !want[p] {
			t.Errorf("unexpected bad path %q", p)
		}
	}
}
