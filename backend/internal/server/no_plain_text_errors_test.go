package server_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Nothing that refuses a request under /api/ may write plain text: an error is
// the envelope (internal/apierr), so a client has one shape to parse. The usual
// way this breaks is the next middleware or handler reaching for http.Error or
// http.NotFound, which answer in text/plain, so this reads the source and
// fails with the file and line.
//
// The allow-list is the answers that are plain text by design. Each entry is a
// file and how many such calls it may hold, with the reason; a new call in a
// listed file still fails.
func TestNoPlainTextErrorWriters(t *testing.T) {
	allowed := map[string]struct {
		count  int
		reason string
	}{
		"handler_logo.go":      {1, "the logo is an image; its 404 is http.NotFound by design"},
		"handler_site_icon.go": {2, "the icon and manifest are files; their 404s are http.NotFound by design, pinned by handler_site_icon_test.go"},
		"spa.go":               {3, "the SPA shell and static files are not /api/; their 404 is the file server's; a dotfile or restricted file name is a plain 404 by design (DESIGN.md, the SPA paragraph)"},
	}
	// The SAML plain-text answers (ACS 403, session, login 500) are written by
	// the samlsp library, not by this code, so they need no entry here.

	found := map[string][]string{} // file -> "name:line" of each call
	for _, dir := range []string{".", "../middleware"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		require.NoError(t, err)
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			require.NoError(t, err)
			for i, line := range strings.Split(string(src), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "//") {
					continue
				}
				if strings.Contains(line, "http.Error(") || strings.Contains(line, "http.NotFound(") {
					key := filepath.Base(f)
					found[key] = append(found[key], fmt.Sprintf("%s:%d", f, i+1))
				}
			}
		}
	}

	for file, sites := range found {
		a, ok := allowed[file]
		if !ok {
			t.Errorf("plain-text error writer in %s: write the envelope with apierr.Write (or Error) instead", strings.Join(sites, ", "))
			continue
		}
		if len(sites) > a.count {
			t.Errorf("%s may hold %d plain-text writers (%s) but has %d: %s", file, a.count, a.reason, len(sites), strings.Join(sites, ", "))
		}
	}
	for file, a := range allowed {
		if len(found[file]) < a.count {
			t.Errorf("%s is allowed %d plain-text writers but has %d: shrink the allow-list", file, a.count, len(found[file]))
		}
	}
}
