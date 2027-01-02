package connection

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseRedirect(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		own      string
		wantKind RedirectKind
		wantHost string
		wantErr  bool
	}{
		{"https", "https://claude.ai/api/mcp/auth_callback", "help.example.com", RedirectWeb, "claude.ai", false},
		{"https with port and query", "https://App.Example.com:8443/cb?x=1", "help.example.com", RedirectWeb, "app.example.com", false},
		{"https no path", "https://claude.ai", "help.example.com", RedirectWeb, "claude.ai", false},
		{"loopback ipv4", "http://127.0.0.1:6274/oauth/callback", "help.example.com", RedirectLoopback, "localhost", false},
		{"loopback ipv6", "http://[::1]:8080/cb", "help.example.com", RedirectLoopback, "localhost", false},
		{"loopback localhost no port", "http://localhost/cb", "help.example.com", RedirectLoopback, "localhost", false},
		{"loopback localhost upper", "http://LOCALHOST:8787/callback", "help.example.com", RedirectLoopback, "localhost", false},
		{"https own host", "https://help.example.com/cb", "help.example.com", "", "", true},
		{"https own host any case and port", "https://HELP.example.com:8443/cb", "help.example.com:443", "", "", true},
		{"plain http other host", "http://example.com/cb", "help.example.com", "", "", true},
		{"plain http lookalike", "http://localhost.evil.com/cb", "help.example.com", "", "", true},
		{"private use scheme", "cursor://anysphere.cursor-retrieval/callback", "help.example.com", "", "", true},
		{"javascript", "javascript:alert(1)", "help.example.com", "", "", true},
		{"fragment", "https://claude.ai/cb#x", "help.example.com", "", "", true},
		{"empty fragment", "https://claude.ai/cb#", "help.example.com", "", "", true},
		{"userinfo", "https://user:pw@claude.ai/cb", "help.example.com", "", "", true},
		{"userinfo trick", "https://claude.ai@evil.com/cb", "help.example.com", "", "", true},
		{"backslash", `https://claude.ai\@evil.com/cb`, "help.example.com", "", "", true},
		{"space", "https://claude.ai/a b", "help.example.com", "", "", true},
		{"non ascii", "https://claude.ai/café", "help.example.com", "", "", true},
		{"control", "https://claude.ai/a\tb", "help.example.com", "", "", true},
		{"unicode host", "https://bücher.example/cb", "help.example.com", "", "", true},
		{"percent in host", "https://claude%2eai/cb", "help.example.com", "", "", true},
		{"no host", "https:///cb", "help.example.com", "", "", true},
		{"opaque", "https:claude.ai/cb", "help.example.com", "", "", true},
		{"empty", "", "help.example.com", "", "", true},
		{"relative", "/cb", "help.example.com", "", "", true},
		{"too long", "https://claude.ai/" + strings.Repeat("a", 2000), "help.example.com", "", "", true},
		{"exactly 2000", "https://claude.ai/" + strings.Repeat("a", 2000-len("https://claude.ai/")), "help.example.com", RedirectWeb, "claude.ai", false},
		{"bad port", "https://claude.ai:99999/cb", "help.example.com", "", "", true},
		{"loopback with userinfo", "http://a@localhost/cb", "help.example.com", "", "", true},
		{"https loopback host stays web", "https://localhost/cb", "help.example.com", RedirectWeb, "localhost", false},
		{"no own host given", "https://help.example.com/cb", "", RedirectWeb, "help.example.com", false},
		// A dev help desk at http://localhost:8080 must not be a place an app can send the browser back to.
		{"loopback issuer, own port", "http://localhost:8080/cb", "localhost:8080", "", "", true},
		{"loopback issuer, own port as 127.0.0.1", "http://127.0.0.1:8080/cb", "localhost:8080", "", "", true},
		{"loopback issuer 127.0.0.1, own port as localhost", "http://localhost:8080/cb", "127.0.0.1:8080", "", "", true},
		{"loopback issuer ipv6, own port", "http://[::1]:8080/cb", "[::1]:8080", "", "", true},
		{"loopback issuer without a port is port 80", "http://localhost/cb", "localhost", "", "", true},
		{"loopback issuer, another port is an app", "http://localhost:6274/cb", "localhost:8080", RedirectLoopback, "localhost", false},
		{"loopback issuer, an https redirect on its port is a web address", "https://localhost:8080/cb", "localhost:8080", "", "", true},
		{"public issuer's port means nothing to a loopback app", "http://localhost:8080/cb", "help.example.com:8080", RedirectLoopback, "localhost", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRedirect(tc.raw, tc.own)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidRedirect) {
					t.Errorf("err = %v, want ErrInvalidRedirect", err)
				}
				return
			}
			if got.Raw != tc.raw || got.Kind != tc.wantKind || got.Host != tc.wantHost {
				t.Errorf("got %+v, want kind %s host %s", got, tc.wantKind, tc.wantHost)
			}
		})
	}
}

func TestHashKey(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"web unchanged", "https://claude.ai/cb?x=1", "https://claude.ai/cb?x=1"},
		{"web port kept", "https://claude.ai:8443/cb", "https://claude.ai:8443/cb"},
		{"loopback port removed", "http://127.0.0.1:6274/oauth/callback", "http://127.0.0.1/oauth/callback"},
		{"loopback localhost", "http://localhost:8787/callback?a=b", "http://localhost/callback?a=b"},
		{"loopback ipv6", "http://[::1]:9/cb", "http://[::1]/cb"},
		{"loopback no port", "http://localhost/cb", "http://localhost/cb"},
		{"loopback host case", "http://LocalHost:1/cb", "http://localhost/cb"},
		{"unparseable unchanged", "::not a uri", "::not a uri"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HashKey(tc.in); got != tc.want {
				t.Errorf("HashKey(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestMatches(t *testing.T) {
	reg := []string{"https://claude.ai/api/mcp/auth_callback", "http://127.0.0.1:5000/cb"}
	cases := []struct {
		name, presented, want string
		ok                    bool
	}{
		{"exact web", "https://claude.ai/api/mcp/auth_callback", reg[0], true},
		{"web differs by byte", "https://claude.ai/api/mcp/auth_callback/", "", false},
		{"web differs by case", "https://Claude.ai/api/mcp/auth_callback", "", false},
		{"web port is not ignored", "https://claude.ai:444/api/mcp/auth_callback", "", false},
		{"loopback exact", "http://127.0.0.1:5000/cb", reg[1], true},
		{"loopback any port", "http://127.0.0.1:61234/cb", reg[1], true},
		{"loopback no port", "http://127.0.0.1/cb", reg[1], true},
		{"loopback path differs", "http://127.0.0.1:5000/other", "", false},
		{"loopback query differs", "http://127.0.0.1:5000/cb?x=1", "", false},
		{"loopback host differs", "http://localhost:5000/cb", "", false},
		{"loopback scheme differs", "https://127.0.0.1:5000/cb", "", false},
		{"empty", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Matches(reg, tc.presented)
			if ok != tc.ok || got != tc.want {
				t.Errorf("Matches = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
	if _, ok := Matches(nil, "https://claude.ai/x"); ok {
		t.Error("nothing registered matched")
	}
}

func TestAllowList_EntryForms(t *testing.T) {
	list := `["https://claude.ai/api/mcp/auth_callback","https://chatgpt.com/connector/","Example.COM","localhost"]`
	a, err := ParseAllowList([]byte(list), true)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, uri string
		want      bool
	}{
		{"exact entry", "https://claude.ai/api/mcp/auth_callback", true},
		{"exact entry, other path", "https://claude.ai/api/mcp/other", false},
		{"exact entry, query added", "https://claude.ai/api/mcp/auth_callback?x=1", false},
		{"prefix entry", "https://chatgpt.com/connector/oauth", true},
		{"prefix entry itself", "https://chatgpt.com/connector/", true},
		{"prefix sibling", "https://chatgpt.com/connectors/x", false},
		{"prefix dot segment", "https://chatgpt.com/connector/../admin", false},
		{"prefix encoded dot segment", "https://chatgpt.com/connector/%2e%2e/admin", false},
		{"prefix host lookalike", "https://chatgpt.com.evil.com/connector/x", false},
		{"bare host any path", "https://example.com/anything/at/all", true},
		{"bare host, port", "https://example.com:8443/x", true},
		{"bare host other subdomain", "https://a.example.com/x", false},
		{"bare host lookalike", "https://example.com.evil.com/x", false},
		{"localhost any port", "http://localhost:6274/oauth/callback", true},
		{"loopback ipv4", "http://127.0.0.1:1234/cb", true},
		{"loopback ipv6", "http://[::1]:1234/cb", true},
		{"unlisted web", "https://evil.com/cb", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := ParseRedirect(tc.uri, "")
			if err != nil {
				t.Fatal(err)
			}
			if got := a.Admits(r); got != tc.want {
				t.Errorf("Admits(%q) = %v, want %v", tc.uri, got, tc.want)
			}
		})
	}
}

// A bare host entry admits that host on every port and every https path. That is
// the documented behaviour, not an oversight: an administrator who wants one
// port or one path writes an exact URI or a prefix.
func TestAllowList_HostEntryIgnoresThePort(t *testing.T) {
	a, err := ParseAllowList([]byte(`["claude.ai"]`), true)
	if err != nil {
		t.Fatal(err)
	}
	for uri, want := range map[string]bool{
		"https://claude.ai/cb":      true,
		"https://claude.ai:8443/cb": true,
		"https://claude.ai:1/x?y=1": true,
		"https://evil.claude.ai/cb": false,
	} {
		r, err := ParseRedirect(uri, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Admits(r); got != want {
			t.Errorf("Admits(%q) = %v, want %v", uri, got, want)
		}
	}
	exact, err := ParseAllowList([]byte(`["https://claude.ai:443/cb"]`), true)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := ParseRedirect("https://claude.ai:8443/cb", "")
	if exact.Admits(r) {
		t.Error("an exact entry names its port")
	}
}

func TestAllowList_LoopbackExactEntryIgnoresPort(t *testing.T) {
	a, err := ParseAllowList([]byte(`["http://localhost:8787/callback"]`), true)
	if err != nil {
		t.Fatal(err)
	}
	for uri, want := range map[string]bool{
		"http://localhost:8787/callback": true,
		"http://localhost:9999/callback": true,
		"http://localhost:8787/other":    false,
		"http://127.0.0.1:8787/callback": false,
	} {
		r, err := ParseRedirect(uri, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Admits(r); got != want {
			t.Errorf("Admits(%q) = %v, want %v", uri, got, want)
		}
	}
}

func TestAllowList_NoRestriction(t *testing.T) {
	r, _ := ParseRedirect("https://anything.example/cb", "")
	for name, tc := range map[string]struct {
		raw     []byte
		present bool
	}{
		"absent":      {nil, false},
		"absent text": {[]byte(`["junk"`), false},
		"empty array": {[]byte(`[]`), true},
		"spaced":      {[]byte(" [ ] "), true},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := ParseAllowList(tc.raw, tc.present)
			if err != nil {
				t.Fatal(err)
			}
			if !a.Admits(r) {
				t.Error("no restriction must admit everything")
			}
		})
	}
	var zero AllowList
	if !zero.Admits(r) {
		t.Error("the zero AllowList is unrestricted")
	}
}

func TestAllowList_UnreadableFailsClosed(t *testing.T) {
	long := make([]string, MaxAllowListEntries+1)
	for i := range long {
		long[i] = `"a.example"`
	}
	cases := map[string]string{
		"not json":           `https://claude.ai`,
		"truncated":          `["claude.ai"`,
		"object":             `{"hosts":["claude.ai"]}`,
		"null":               `null`,
		"string":             `"claude.ai"`,
		"number entry":       `[1]`,
		"null entry":         `[null]`,
		"empty entry":        `[""]`,
		"blank entry":        `["  "]`,
		"entry with scheme":  `["ftp://claude.ai/cb"]`,
		"http web entry":     `["http://claude.ai/cb"]`,
		"fragment entry":     `["https://claude.ai/cb#x"]`,
		"userinfo entry":     `["https://a@claude.ai/cb"]`,
		"host with path":     `["claude.ai/cb"]`,
		"host with port":     `["claude.ai:443"]`,
		"host with space":    `["claude ai"]`,
		"host with wildcard": `["*.claude.ai"]`,
		"unicode host":       "[\"bücher.example\"]",
		"trailing garbage":   `["claude.ai"] x`,
		"too many entries":   "[" + strings.Join(long, ",") + "]",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseAllowList([]byte(raw), true)
			if !errors.Is(err, ErrAllowListUnreadable) {
				t.Fatalf("err = %v, want ErrAllowListUnreadable", err)
			}
		})
	}
	// An unreadable list must never read as unrestricted.
	a, err := ParseAllowList([]byte(`["claude.ai"`), true)
	if err == nil {
		t.Fatalf("got %+v, no error", a)
	}
	r, _ := ParseRedirect("https://evil.com/cb", "")
	if a.Admits(r) {
		t.Error("an unreadable list admitted something: a caller that ignores the error must not get an open list")
	}
}

func TestScopes(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    []string
		wantErr error
	}{
		{"empty means both", "", []string{"tickets:read", "tickets:write"}, nil},
		{"blank means both", "   ", []string{"tickets:read", "tickets:write"}, nil},
		{"read", "tickets:read", []string{"tickets:read"}, nil},
		{"write implies read", "tickets:write", []string{"tickets:read", "tickets:write"}, nil},
		{"both in either order", "tickets:write tickets:read", []string{"tickets:read", "tickets:write"}, nil},
		{"duplicates and extra spaces", "tickets:read  tickets:read\ttickets:read", []string{"tickets:read"}, nil},
		{"oidc scopes ignored", "openid profile email offline_access tickets:read", []string{"tickets:read"}, nil},
		{"only ignored means both", "openid offline_access", []string{"tickets:read", "tickets:write"}, nil},
		{"unknown strings ignored", "foo bar:baz * tickets:read", []string{"tickets:read"}, nil},
		{"settings write refused", "tickets:read settings:write", nil, ErrInvalidScope},
		{"other read refused", "users:read", nil, ErrInvalidScope},
		{"audit read refused", "audit:read", nil, ErrInvalidScope},
		{"requester search refused", "requester_search:read", nil, ErrInvalidScope},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Scopes(tc.raw)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
	if got := Grantable(); !reflect.DeepEqual(got, []string{"tickets:read", "tickets:write"}) {
		t.Errorf("Grantable = %v", got)
	}
	g := Grantable()
	g[0] = "x"
	if Grantable()[0] != "tickets:read" {
		t.Error("Grantable returns a fresh slice")
	}
}

func TestResource(t *testing.T) {
	const iss = "https://help.example.com"
	cases := []struct {
		name, presented, want string
		wantErr               bool
	}{
		{"absent", "", iss + "/mcp", false},
		{"issuer", iss, iss + "/mcp", false},
		{"issuer slash", iss + "/", iss + "/mcp", false},
		{"mcp", iss + "/mcp", iss + "/mcp", false},
		{"mcp slash", iss + "/mcp/", iss + "/mcp", false},
		{"mcp sse", iss + "/mcp/sse", iss + "/mcp", false},
		{"case in scheme and host", "HTTPS://Help.Example.COM/mcp", iss + "/mcp", false},
		{"default port dropped", "https://help.example.com:443/mcp", iss + "/mcp", false},
		{"other port", "https://help.example.com:8443/mcp", "", true},
		{"other host", "https://evil.example.com/mcp", "", true},
		{"other scheme", "http://help.example.com/mcp", "", true},
		{"other path", iss + "/mcp/message", "", true},
		{"api path", iss + "/api/v1", "", true},
		{"path case", iss + "/MCP", "", true},
		{"query", iss + "/mcp?x=1", "", true},
		{"fragment", iss + "/mcp#x", "", true},
		{"userinfo", "https://a@help.example.com/mcp", "", true},
		{"junk", "::nope", "", true},
		{"path escape", iss + "/mcp/../x", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resource(iss, tc.presented)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr && !errors.Is(err, ErrInvalidTarget) {
				t.Errorf("err = %v, want ErrInvalidTarget", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	// A loopback issuer on its default and non-default port.
	if got, err := Resource("http://localhost:8080", "http://LOCALHOST:8080/mcp/sse"); err != nil || got != "http://localhost:8080/mcp" {
		t.Errorf("loopback issuer: %q, %v", got, err)
	}
	if got, err := Resource("http://localhost:80", "http://localhost/mcp"); err != nil || got != "http://localhost:80/mcp" {
		t.Errorf("default http port: %q, %v", got, err)
	}
}

func TestVerifyPKCE(t *testing.T) {
	// RFC 7636, Appendix B.
	const (
		verifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
		challenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	)
	cases := []struct {
		name, challenge, verifier string
		want                      bool
	}{
		{"RFC 7636 appendix B", challenge, verifier, true},
		{"wrong verifier", challenge, strings.Repeat("a", 43), false},
		{"challenge as verifier (plain)", challenge, challenge, false},
		{"verifier too short", challenge, verifier[:42], false},
		{"verifier too long", challenge, strings.Repeat("a", 129), false},
		{"verifier with reserved character", challenge, verifier[:42] + "+", false},
		{"verifier with space", challenge, verifier[:42] + " ", false},
		{"empty challenge", "", verifier, false},
		{"empty verifier", challenge, "", false},
		{"challenge case changed", strings.ToLower(challenge), verifier, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := VerifyPKCE(tc.challenge, tc.verifier); got != tc.want {
				t.Errorf("VerifyPKCE = %v, want %v", got, tc.want)
			}
		})
	}
	// 128 unreserved characters is the longest accepted verifier.
	long := strings.Repeat("a-._~Z9", 19)[:128]
	if !VerifyPKCE(s256(long), long) {
		t.Error("a 128-character verifier of every unreserved class must verify")
	}
}

func TestNewSecret(t *testing.T) {
	for _, prefix := range []string{AccessPrefix, RefreshPrefix, ""} {
		raw, hash, err := NewSecret(prefix)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(raw, prefix) {
			t.Errorf("%q lacks prefix %q", raw, prefix)
		}
		body := strings.TrimPrefix(raw, prefix)
		if len(body) != 43 || strings.ContainsAny(body, "+/=") {
			t.Errorf("body %q is not 32 bytes of unpadded base64url", body)
		}
		if len(hash) != 64 {
			t.Errorf("hash %q is not 64 hex characters", hash)
		}
		if _, err := hex.DecodeString(hash); err != nil {
			t.Errorf("hash is not hex: %v", err)
		}
		if hash != HashSecret(raw) {
			t.Error("the hash covers the whole secret, prefix included, and is what HashSecret returns")
		}
		raw2, hash2, _ := NewSecret(prefix)
		if raw == raw2 || hash == hash2 {
			t.Error("two secrets were equal")
		}
	}
}

func TestNewClientID(t *testing.T) {
	id, err := NewClientID()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != len("ghd_pc_")+32 || !strings.HasPrefix(id, "ghd_pc_") {
		t.Fatalf("id = %q", id)
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(id, "ghd_pc_")); err != nil || strings.ToLower(id) != id {
		t.Errorf("id %q is not lowercase hex", id)
	}
	other, _ := NewClientID()
	if id == other {
		t.Error("two client ids were equal")
	}
}

func TestValidName(t *testing.T) {
	cases := []struct {
		name, in, want string
		wantErr        bool
	}{
		{"plain", "Claude", "Claude", false},
		{"trimmed", "  Claude Code \t", "Claude Code", false},
		{"inner space", "MCP Inspector", "MCP Inspector", false},
		{"non ascii letters", "Ünïcode Ünit", "Ünïcode Ünit", false},
		{"100 runes", strings.Repeat("é", 100), strings.Repeat("é", 100), false},
		{"101 runes", strings.Repeat("é", 101), "", true},
		{"empty", "", "", true},
		{"only a Hangul filler", "\u3164", "", true},
		{"only blank braille", "\u2800\u2800", "", true},
		{"only a combining mark", "\u0301", "", true},
		{"an emoji", "\U0001F916", "\U0001F916", false},
		{"only spaces", "   ", "", true},
		{"control (Cc)", "Claude\x07", "", true},
		{"newline (Cc)", "Claude\nCode", "", true},
		{"zero width space (Cf)", "Cla\u200bude", "", true},
		{"right to left override (Cf)", "Claude\u202e", "", true},
		{"line separator (Zl)", "Claude\u2028Code", "", true},
		{"leading line separator is trimmed like other space", "\u2028Claude", "Claude", false},
		{"paragraph separator (Zp)", "Claude\u2029Code", "", true},
		{"byte order mark (Cf)", "\ufeffClaude", "", true},
		{"invalid utf-8", "Claude\xff", "", true},
		{"nbsp is not a space (Zs)", "Claude\u00a0Code", "", true},
		{"em space is not a space (Zs)", "Claude\u2003Code", "", true},
		{"ideographic space is not a space (Zs)", "Claude\u3000Code", "", true},
		{"NUL", "Claude\x00", "", true},
		{"plain space stays", "Claude Code", "Claude Code", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidName(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr && !errors.Is(err, ErrInvalidName) {
				t.Errorf("err = %v, want ErrInvalidName", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMetadataHash(t *testing.T) {
	s := func(v string) *string { return &v }
	base := MetadataHash(s("Claude"), []string{"https://b.example/cb", "https://a.example/cb"}, s("id"), s("1.0"))
	if len(base) != 64 {
		t.Fatalf("hash %q is not 64 hex characters", base)
	}
	same := map[string]string{
		"uri order": MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://b.example/cb"}, s("id"), s("1.0")),
		"duplicate": MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://b.example/cb", "https://a.example/cb"}, s("id"), s("1.0")),
	}
	for name, got := range same {
		if got != base {
			t.Errorf("%s changed the hash", name)
		}
	}
	differ := map[string]string{
		"name":         MetadataHash(s("Claude2"), []string{"https://a.example/cb", "https://b.example/cb"}, s("id"), s("1.0")),
		"no name":      MetadataHash(nil, []string{"https://a.example/cb", "https://b.example/cb"}, s("id"), s("1.0")),
		"empty name":   MetadataHash(s(""), []string{"https://a.example/cb", "https://b.example/cb"}, s("id"), s("1.0")),
		"uri":          MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://c.example/cb"}, s("id"), s("1.0")),
		"fewer uris":   MetadataHash(s("Claude"), []string{"https://a.example/cb"}, s("id"), s("1.0")),
		"software id":  MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://b.example/cb"}, s("id2"), s("1.0")),
		"no soft id":   MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://b.example/cb"}, nil, s("1.0")),
		"version":      MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://b.example/cb"}, s("id"), s("1.1")),
		"no version":   MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://b.example/cb"}, s("id"), nil),
		"web port":     MetadataHash(s("Claude"), []string{"https://a.example:444/cb", "https://b.example/cb"}, s("id"), s("1.0")),
		"web path":     MetadataHash(s("Claude"), []string{"https://a.example/cb2", "https://b.example/cb"}, s("id"), s("1.0")),
		"field shifts": MetadataHash(s("Claude"), []string{"https://a.example/cb", "https://b.example/cb"}, s("id1.0"), nil),
	}
	for name, got := range differ {
		if got == base {
			t.Errorf("%s did not change the hash", name)
		}
	}

	// Loopback ports are out of the hash: one assistant that registers on a
	// random port each run is one client.
	a := MetadataHash(s("Claude Code"), []string{"http://127.0.0.1:50001/callback"}, nil, nil)
	b := MetadataHash(s("Claude Code"), []string{"http://127.0.0.1:61777/callback"}, nil, nil)
	c := MetadataHash(s("Claude Code"), []string{"http://127.0.0.1/callback"}, nil, nil)
	if a != b || a != c {
		t.Error("loopback ports changed the hash")
	}
	d := MetadataHash(s("Claude Code"), []string{"http://localhost:50001/callback"}, nil, nil)
	e := MetadataHash(s("Claude Code"), []string{"http://127.0.0.1:50001/callback2"}, nil, nil)
	if a == d || a == e {
		t.Error("loopback host and path are in the hash")
	}
	// Two loopback URIs that differ only in port are one URI.
	if MetadataHash(nil, []string{"http://localhost:1/cb", "http://localhost:2/cb"}, nil, nil) != MetadataHash(nil, []string{"http://localhost:3/cb"}, nil, nil) {
		t.Error("ports collapse, so these two sets are equal")
	}
}

func TestRedirectTo(t *testing.T) {
	cases := []struct {
		name, uri string
		params    url.Values
		want      string
	}{
		{"no query", "https://claude.ai/cb", url.Values{"code": {"abc"}, "state": {"s"}}, "https://claude.ai/cb?code=abc&state=s"},
		{"existing query", "https://claude.ai/cb?x=1", url.Values{"code": {"abc"}}, "https://claude.ai/cb?x=1&code=abc"},
		{"trailing question mark", "https://claude.ai/cb?", url.Values{"code": {"abc"}}, "https://claude.ai/cb?code=abc"},
		{"escaping", "http://127.0.0.1:1/cb", url.Values{"state": {"a b&c=d/é"}}, "http://127.0.0.1:1/cb?state=a+b%26c%3Dd%2F%C3%A9"},
		{"iss is escaped", "https://x.example/cb", url.Values{"iss": {"https://help.example.com"}}, "https://x.example/cb?iss=https%3A%2F%2Fhelp.example.com"},
		{"no params", "https://claude.ai/cb", nil, "https://claude.ai/cb"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RedirectTo(tc.uri, tc.params); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// One character rule for everything a registrant types that a page or a list
// shows back: names, software_id and software_version.
func TestValidText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		ok       bool
	}{
		{"ascii", "claude-code 1.2.3", true},
		{"non ascii letters", "Ünïcode", true},
		{"NUL", "a\x00b", false},
		{"invalid utf-8", "a\xffb", false},
		{"bidi override (Cf)", "a\u202eb", false},
		{"zero width (Cf)", "a\u200bb", false},
		{"control (Cc)", "a\tb", false},
		{"line separator (Zl)", "a\u2028b", false},
		{"paragraph separator (Zp)", "a\u2029b", false},
		{"nbsp (Zs)", "a\u00a0b", false},
		{"thin space (Zs)", "a\u2009b", false},
		{"plain space", "a b", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validText(tc.in); got != tc.ok {
				t.Errorf("validText(%q) = %v, want %v", tc.in, got, tc.ok)
			}
		})
	}
}

func TestValidClientID(t *testing.T) {
	good := "ghd_pc_" + strings.Repeat("a1", 16)
	for in, want := range map[string]bool{
		good:                                    true,
		"":                                      false,
		good + "0":                              false,
		good[:len(good)-1]:                      false,
		"ghd_pc_" + strings.Repeat("A1", 16):    false,
		"GHD_PC_" + strings.Repeat("a1", 16):    false,
		"ghd_pc_" + strings.Repeat("g1", 16):    false,
		"ghd_pc_\x00" + strings.Repeat("a", 31): false,
		"ghd_pc_" + strings.Repeat("a", 31) + "\n": false,
	} {
		if got := validClientID(in); got != want {
			t.Errorf("validClientID(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestParseRedirectOddHosts: a host that the browser reads as a number must be
// a number the matchers can read, and a label may not start with a hyphen, so
// that no registration is accepted and then refused when it is matched.
func TestParseRedirectOddHosts(t *testing.T) {
	refused := []string{
		"https://1.2.3.4.5/cb",
		"https://256.1.1.1/cb",
		"https://4294967296/cb",
		"https://example.0x/cb",
		"https://08.1.1.1/cb",
		"https://0x1g.1/cb",
		"https://a.-b.example/cb",
		"https://-a.example/cb",
	}
	for _, raw := range refused {
		t.Run(raw, func(t *testing.T) {
			if _, err := ParseRedirect(raw, ""); !errors.Is(err, ErrInvalidRedirect) {
				t.Errorf("ParseRedirect(%q) err = %v, want ErrInvalidRedirect", raw, err)
			}
		})
	}
	accepted := []string{"https://0x7f.1/cb", "https://127.1/cb", "https://1.2.3.4/cb", "https://claude.ai/cb", "https://a-b.example/cb"}
	for _, raw := range accepted {
		t.Run(raw, func(t *testing.T) {
			if _, err := ParseRedirect(raw, ""); err != nil {
				t.Errorf("ParseRedirect(%q) err = %v, want nil", raw, err)
			}
		})
	}
}
