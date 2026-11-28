package audit

import (
	"regexp"
	"strings"
	"testing"
)

// The MCP connection entries (1.3.0, H6) record names, a fixed vocabulary and
// counts, and every key survives Redact. A token, code, verifier, handle or
// hash is not among them.
func TestAuditRedact_ConnectionFieldsShown(t *testing.T) {
	entry := map[string]any{
		"client_name": "Claude", "redirect_host": "claude.ai", "redirect_kind": "web",
		"scopes": "tickets:read,tickets:write", "owner_user_id": "8f6e1a52-0c4b-4b1e-9d57-3b0a2c9d6f10",
		"connection_reason": "refresh_reused", "connections_revoked": int64(3),
	}
	got, _ := Redact(entry, nil)
	for k, v := range entry {
		if got[k] != v {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
	for k := range entry {
		if isSensitive(k) {
			t.Errorf("%q matches the secret-name deny-list and would render as a placeholder", k)
		}
	}
	// Both sides are redacted, and nil stays nil.
	b, a := Redact(entry, nil)
	if b == nil || a != nil {
		t.Errorf("before=%v after=%v", b, a)
	}
}

var (
	hex64   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	tokenRe = regexp.MustCompile(`^ghd_(at|rt|pc)_`)
)

// Keys a connection writer might reach for by mistake are not shown: Redact
// keeps what is allow-listed and leaves the rest out or as a placeholder, so a
// token, a code, a verifier, a handle, a binding value or a hash never renders
// whatever it looks like.
func TestAuditRedact_NoTokenLikeValue(t *testing.T) {
	const hash = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	if !hex64.MatchString(hash) {
		t.Fatal("fixture is not 64 hex")
	}
	entry := map[string]any{
		"access_token": "ghd_at_AAAA", "refresh_token": "ghd_rt_AAAA", "token": "ghd_at_AAAA",
		"token_hash": hash, "code_hash": hash, "handle_hash": hash, "binding_hash": hash, "metadata_hash": hash,
		"code": "abc", "code_verifier": "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk", "verifier": "v",
		"handle": "h", "binding": "b", "code_challenge": "c", "client_id": "ghd_pc_00000000000000000000000000000000",
		// Allow-listed names still show their value, so a writer must not put one here.
		"client_name": "Claude", "connection_reason": "client",
	}
	before, after := Redact(entry, entry)
	for _, m := range []map[string]any{before, after} {
		for k, v := range m {
			s, _ := v.(string)
			switch k {
			case "client_name", "connection_reason":
			default:
				if s != redactedPlaceholder {
					t.Errorf("%s is shown as %v", k, v)
				}
			}
			if hex64.MatchString(s) || tokenRe.MatchString(s) || strings.Contains(s, "ghd_") {
				t.Errorf("%s holds a token-like value: %s", k, s)
			}
		}
	}
}

// The new keys are searchable under the spelling the writers use, and only
// under it.
func TestSearchableKeys_ConnectionFields(t *testing.T) {
	have := map[string]bool{}
	for _, k := range SearchableKeys() {
		have[k] = true
	}
	for _, k := range []string{"client_name", "redirect_host", "redirect_kind", "scopes", "owner_user_id", "connection_reason", "connections_revoked"} {
		if !have[k] {
			t.Errorf("%q is not searchable", k)
		}
	}
}
