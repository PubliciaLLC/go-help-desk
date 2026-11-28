package admin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// GET /site reports a logo only when it is a path on this site: the content
// security policy blocks any other, and a value stored by an earlier release
// (an https URL, a scheme-relative one) reads as no logo (C-20). No migration.
func TestSite_LogoURLOnlyIfSameSitePath(t *testing.T) {
	cases := []struct {
		name   string
		stored string
		want   string
	}{
		{"the upload's own path", "/api/v1/logo?v=1700000000", "/api/v1/logo?v=1700000000"},
		{"the upload's path, short version", "/api/v1/logo?v=3", "/api/v1/logo?v=3"},
		{"the upload's path without a version", "/api/v1/logo", "/api/v1/logo"},
		{"another path on this site is not the upload's", "/other", ""},
		{"a bare path is not the upload's", "/x", ""},
		{"a longer name that only starts like the upload's", "/api/v1/logoX", ""},
		{"a sub-path of the upload's", "/api/v1/logo/x", ""},
		{"tab between the slashes: a browser strips it to //", "/\t/evil.example/x", ""},
		{"newline between the slashes", "/\n/evil", ""},
		{"carriage return between the slashes", "/\r/evil", ""},
		{"a backslash", `/\evil`, ""},
		{"a backslash later on", "/api/v1/logo?v=1\\x", ""},
		{"a tab inside the upload's own path", "/api/v1/logo?v=\t1", ""},
		{"a DEL byte", "/api/v1/logo?v=\x7f1", ""},
		{"scheme-relative reads as another origin", "//x", ""},
		{"slash backslash reads as another origin", `/\x`, ""},
		{"an https URL", "https://x", ""},
		{"an http URL", "http://x/logo.png", ""},
		{"a javascript URL", "javascript:alert(1)", ""},
		{"a relative word", "logo.png", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeAdminStore()
			b, err := json.Marshal(tc.stored)
			require.NoError(t, err)
			require.NoError(t, st.Set(context.Background(), admin.KeySiteLogoURL, b))
			require.Equal(t, tc.want, admin.NewService(st).SiteLogoURL(context.Background()))
		})
	}
	t.Run("no row", func(t *testing.T) {
		require.Equal(t, "", admin.NewService(newFakeAdminStore()).SiteLogoURL(context.Background()))
	})
}
