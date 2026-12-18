package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// C-13 on the routes that make a credential: the name rules and the scope list
// rules are the same on every one of them.

// keyRoutes are the two routes that make an API key. Both go through
// issueAPIKey, and a rule that held on one and not the other is the bug.
var keyRoutes = []string{meKeys, adminKeys}

func (h *harness) createKeyAt(t *testing.T, path, name string, scopes []string) (*http.Response, []byte) {
	t.Helper()
	res := h.createCredential(t, path, map[string]any{"name": name, "scopes": scopes, "expires_at": inYears(1)})
	return res, readAll(t, res)
}

// storedKey is the one key the request made: the harness owns a key of its own
// ("admin-test-key"), which is not it.
func (h *harness) storedKey(t *testing.T, name string) auth.APIKey {
	t.Helper()
	keys, err := h.authStore.ListByUser(context.Background(), h.adminID)
	require.NoError(t, err)
	for _, k := range keys {
		if k.Name == name {
			return k
		}
	}
	require.Failf(t, "no such key", "no key named %q among %d", name, len(keys))
	return auth.APIKey{}
}

func TestCreateAPIKey_NameRules(t *testing.T) {
	cases := []struct {
		name string
		in   string
		ok   bool
	}{
		{"empty", "", false},
		{"spaces", "    ", false},
		{"101 runes", strings.Repeat("a", 101), false},
		{"100 runes", strings.Repeat("a", 100), true},
		{"a newline", "a\nb", false},
		{"200,000 characters", strings.Repeat("x", 200000), false},
		{"a right-to-left override", "backup\u202Eyek-nimda", false},
		{"only a zero-width space", "\u200b", false},
		{"a line separator", "a\u2028b", false},
	}
	// One harness per route: a refusal writes nothing, and the one name that is
	// accepted is made once, so the cases cannot disturb each other.
	for _, path := range keyRoutes {
		t.Run(path, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					res, b := h.createKeyAt(t, path, tc.in, []string{"tickets:read"})
					if tc.ok {
						require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
						return
					}
					require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %.300s", b)
					require.Equal(t, "invalid_name", errCode(t, b))
				})
			}
		})
	}
}

// A body wrong in two ways gets one answer on every credential route, so the
// name is judged first on the key routes as it is on the OAuth client one.
func TestCreateAPIKey_NameIsJudgedFirst(t *testing.T) {
	for _, path := range keyRoutes {
		t.Run(path, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			res := h.createCredential(t, path, map[string]any{"name": "", "scopes": []string{}, "expires_at": "not a date"})
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %.300s", b)
			require.Equal(t, "invalid_name", errCode(t, b))
		})
	}
}

func TestCreateAPIKey_NameIsStoredTrimmed(t *testing.T) {
	for _, path := range keyRoutes {
		t.Run(path, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			res, b := h.createKeyAt(t, path, "  padded name  ", []string{"tickets:read"})
			require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
			h.storedKey(t, "padded name") // under the trimmed name, or the test fails
		})
	}
}

func TestCreateAPIKey_DuplicateScopesStoredOnce(t *testing.T) {
	for _, path := range keyRoutes {
		t.Run(path, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			res, b := h.createKeyAt(t, path, "dupes", []string{"tickets:read", "tickets:write", "tickets:read", "tickets:write"})
			require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
			require.Equal(t, []string{"tickets:read", "tickets:write"}, h.storedKey(t, "dupes").Scopes)
		})
	}
}

func TestCreateOAuthClient_NameRules(t *testing.T) {
	cases := []struct {
		name string
		in   string
		ok   bool
	}{
		{"empty", "", false},
		{"spaces", "    ", false},
		{"101 runes", strings.Repeat("a", 101), false},
		{"100 runes", strings.Repeat("a", 100), true},
		{"a newline", "a\nb", false},
		{"200,000 characters", strings.Repeat("x", 200000), false},
		{"a right-to-left override", "backup\u202Eyek-nimda", false},
		{"only a zero-width space", "\u200b", false},
		{"a line separator", "a\u2028b", false},
	}
	h, cleanup := newHarness(t)
	defer cleanup()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := h.createCredential(t, "/api/v1/admin/oauth-clients", map[string]any{"name": tc.in, "scopes": []string{"tickets:read"}})
			b := readAll(t, res)
			if tc.ok {
				require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
				return
			}
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %.300s", b)
			require.Equal(t, "invalid_name", errCode(t, b))
		})
	}
}

func TestCreateOAuthClient_NameTrimmedAndScopesStoredOnce(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.createCredential(t, "/api/v1/admin/oauth-clients", map[string]any{
		"name": "  sync  ", "scopes": []string{"tickets:read", "tickets:read", "tickets:write"},
	})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
	clients, err := h.authStore.ListOAuthClients(context.Background())
	require.NoError(t, err)
	var found bool
	for _, c := range clients {
		if c.Name == "sync" {
			found = true
			require.Equal(t, []string{"tickets:read", "tickets:write"}, c.Scopes)
		}
	}
	require.True(t, found, "the client is stored under the trimmed name")
}
