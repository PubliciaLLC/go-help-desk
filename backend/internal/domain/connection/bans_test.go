package connection

import (
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// TestRegistrableDomain pins the consent page's domain (moved from the server
// package unchanged): the public suffix list with its private entries, so a
// tenant of a shared host is its own registrable domain.
func TestRegistrableDomain(t *testing.T) {
	cases := []struct {
		name string
		host string
		want string
	}{
		{"registered domain", "claude.ai", "claude.ai"},
		{"subdomain", "api.claude.ai", "claude.ai"},
		{"deep subdomain", "a.b.c.example.co.uk", "example.co.uk"},
		{"private suffix tenant", "evil.github.io", "evil.github.io"},
		{"tenant's subdomain", "a.evil.github.io", "evil.github.io"},
		{"the private suffix itself", "github.io", ""},
		{"a public suffix", "co.uk", ""},
		{"a top-level domain", "com", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RegistrableDomain(tc.host); got != tc.want {
				t.Errorf("RegistrableDomain(%q) = %q, want %q", tc.host, got, tc.want)
			}
		})
	}
}

// mustBan is NewBan for tables, where a refused value is a test bug.
func mustBan(t testing.TB, kind MatchKind, value string) Ban {
	t.Helper()
	b, err := NewBan(kind, value)
	if err != nil {
		t.Fatalf("NewBan(%s, %q): %v", kind, value, err)
	}
	return b
}

// blockedBy is whether an app with these redirect URIs is blocked by these bans,
// through the keys: LookupBans on the addresses, then BanSet.Blocks.
func blockedBy(bans []Ban, uris ...string) (bool, error) {
	l, err := LookupBans(uris...)
	if err != nil {
		return false, err
	}
	return NewBanSet(bans...).Blocks(l), nil
}

// bansOf is every ban the addresses offer, grouped by matcher (domain, host, path,
// uri) and in the order of the addresses, without repeats. It is built from Offers
// and ChooseBan, so the cases that pinned the old offer list pin the new API.
func bansOf(uris ...string) ([]Ban, error) {
	offers, err := Offers(uris...)
	if err != nil {
		return nil, err
	}
	var out []Ban
	seen := map[Ban]bool{}
	for _, kind := range []MatchKind{MatchDomain, MatchHost, MatchPath, MatchURI} {
		for _, o := range offers {
			var depths []int
			switch kind {
			case MatchDomain:
				if o.Domain != "" {
					depths = []int{0}
				}
			case MatchHost:
				if o.Host != "" {
					depths = []int{0}
				}
			case MatchPath:
				for d := 1; d <= len(o.Path); d++ {
					depths = append(depths, d)
				}
			case MatchURI:
				if o.URI != "" {
					depths = []int{0}
				}
			}
			for _, d := range depths {
				b, err := ChooseBan(o.RedirectURI, kind, d)
				if err != nil {
					return nil, err
				}
				if !seen[b] {
					seen[b] = true
					out = append(out, b)
				}
			}
		}
	}
	return out, nil
}

func TestNewBan(t *testing.T) {
	cases := []struct {
		name  string
		kind  MatchKind
		value string
		want  Ban
		err   error
	}{
		{"domain upper case", MatchDomain, "Example.COM", Ban{MatchDomain, "example.com"}, nil},
		{"private suffix tenant", MatchDomain, "evil.github.io", Ban{MatchDomain, "evil.github.io"}, nil},
		{"punycode domain", MatchDomain, "xn--mnchen-3ya.de", Ban{MatchDomain, "xn--mnchen-3ya.de"}, nil},
		{"host upper case", MatchHost, "APP.example", Ban{MatchHost, "app.example"}, nil},
		{"host numeric ipv4", MatchHost, "0x01020304", Ban{MatchHost, "1.2.3.4"}, nil},
		{"host ipv6 long form", MatchHost, "2001:DB8:0::1", Ban{MatchHost, "2001:db8::1"}, nil},
		{"host ipv4 mapped", MatchHost, "::ffff:1.2.3.4", Ban{MatchHost, "1.2.3.4"}, nil},
		{"path trailing slash and upper host", MatchPath, "APP.example/oauth/", Ban{MatchPath, "app.example/oauth"}, nil},
		{"path dot segments", MatchPath, "app.example/oauth/../cb", Ban{}, ErrInvalidBan},
		{"path with an escape", MatchPath, "app.example/%6Fauth", Ban{}, ErrInvalidBan},
		{"path with a double slash", MatchPath, "app.example/oauth//cb", Ban{}, ErrInvalidBan},
		{"path with a semicolon", MatchPath, "app.example/oauth;x", Ban{}, ErrInvalidBan},
		{"uri default port", MatchURI, "HTTPS://App.Example:443/cb", Ban{MatchURI, "https://app.example/cb"}, nil},
		{"uri empty path", MatchURI, "https://app.example", Ban{MatchURI, "https://app.example/"}, nil},
		{"uri keeps port and query", MatchURI, "https://app.example:8443/x?y=1", Ban{MatchURI, "https://app.example:8443/x?y=1"}, nil},
		{"uri loopback merged", MatchURI, "http://127.0.0.1:5000/cb", Ban{MatchURI, "http://localhost/cb"}, nil},

		{"domain is a public suffix", MatchDomain, "github.io", Ban{}, ErrInvalidBan},
		{"domain is a two-label suffix", MatchDomain, "co.uk", Ban{}, ErrInvalidBan},
		{"domain is a tld", MatchDomain, "com", Ban{}, ErrInvalidBan},
		{"domain is a shared host", MatchDomain, "glitch.me", Ban{}, ErrInvalidBan},
		{"domain is a tenant of a shared host", MatchDomain, "x.glitch.me", Ban{}, ErrInvalidBan},
		{"domain is railway", MatchDomain, "railway.app", Ban{}, ErrInvalidBan},
		{"domain is amazonaws", MatchDomain, "amazonaws.com", Ban{}, ErrInvalidBan},
		{"domain under a suffix the list isolates is its own", MatchDomain, "bucket.s3.amazonaws.com", Ban{MatchDomain, "bucket.s3.amazonaws.com"}, nil},
		{"domain under a suffix the list isolates is its own", MatchDomain, "d111.cloudfront.net", Ban{MatchDomain, "d111.cloudfront.net"}, nil},
		{"domain is a newly listed shared suffix", MatchDomain, "sharepoint.com", Ban{}, ErrInvalidBan},
		{"domain is a tenant of a newly listed suffix", MatchDomain, "x.fastly.net", Ban{}, ErrInvalidBan},
		{"domain is a tenant of atlassian", MatchDomain, "x.atlassian.net", Ban{}, ErrInvalidBan},
		{"domain is a company domain not in the list", MatchDomain, "render.com", Ban{MatchDomain, "render.com"}, nil},
		{"host on a shared host is its own", MatchHost, "x.glitch.me", Ban{MatchHost, "x.glitch.me"}, nil},
		{"domain is a subdomain not a registrable domain", MatchDomain, "a.example.com", Ban{}, ErrInvalidBan},
		{"domain is an ipv4", MatchDomain, "1.2.3.4", Ban{}, ErrInvalidBan},
		{"domain is a numeric ipv4", MatchDomain, "0x01020304", Ban{}, ErrInvalidBan},
		{"domain is a tail of an ipv4", MatchDomain, "3.4", Ban{}, ErrInvalidBan},
		{"domain is an ipv6", MatchDomain, "2001:db8::1", Ban{}, ErrInvalidBan},
		{"domain empty", MatchDomain, "", Ban{}, ErrInvalidBan},
		{"domain trailing dot", MatchDomain, "example.com.", Ban{}, ErrInvalidBan},
		{"domain wildcard", MatchDomain, "*.example.com", Ban{}, ErrInvalidBan},
		{"domain space", MatchDomain, "exa mple.com", Ban{}, ErrInvalidBan},
		{"domain unicode", MatchDomain, "éxample.com", Ban{}, ErrInvalidBan},
		{"host empty", MatchHost, "", Ban{}, ErrInvalidBan},
		{"host too many numeric parts", MatchHost, "1.2.3.4.5", Ban{}, ErrInvalidBan},
		{"host trailing dot", MatchHost, "app.example.", Ban{}, ErrInvalidBan},
		{"host with a scheme", MatchHost, "https://app.example", Ban{}, ErrInvalidBan},
		{"path without a slash", MatchPath, "app.example", Ban{}, ErrInvalidBan},
		{"path root only", MatchPath, "app.example/", Ban{}, ErrInvalidBan},
		{"path that normalises to root", MatchPath, "app.example/%2e%2e", Ban{}, ErrInvalidBan},
		{"path with a query", MatchPath, "app.example/a?b", Ban{}, ErrInvalidBan},
		{"path with a fragment", MatchPath, "app.example/a#b", Ban{}, ErrInvalidBan},
		{"path with a backslash", MatchPath, `app.example\a`, Ban{}, ErrInvalidBan},
		{"uri plain http off loopback", MatchURI, "http://app.example/cb", Ban{}, ErrInvalidBan},
		{"uri with userinfo", MatchURI, "https://user@app.example/", Ban{}, ErrInvalidBan},
		{"uri with a fragment", MatchURI, "https://app.example/#f", Ban{}, ErrInvalidBan},
		{"uri custom scheme", MatchURI, "com.example.app:/cb", Ban{}, ErrInvalidBan},
		{"uri empty", MatchURI, "", Ban{}, ErrInvalidBan},
		{"unknown kind", MatchKind("regex"), ".*", Ban{}, ErrInvalidBan},

		{"domain loopback name", MatchDomain, "localhost", Ban{}, ErrLoopbackMatcher},
		{"domain loopback ipv4 short", MatchDomain, "127.1", Ban{}, ErrLoopbackMatcher},
		{"host loopback ipv4", MatchHost, "127.0.0.1", Ban{}, ErrLoopbackMatcher},
		{"host loopback ipv4 hex", MatchHost, "0x7f.1", Ban{}, ErrLoopbackMatcher},
		{"host loopback ipv6", MatchHost, "::1", Ban{}, ErrLoopbackMatcher},
		{"host localhost", MatchHost, "localhost", Ban{}, ErrLoopbackMatcher},
		{"path loopback", MatchPath, "localhost/x", Ban{}, ErrLoopbackMatcher},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewBan(tc.kind, tc.value)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err = %v, want %v", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Errorf("NewBan = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestOffers(t *testing.T) {
	cases := []struct {
		name string
		uris []string
		want []Ban
	}{
		{
			name: "web host with a registrable domain",
			uris: []string{"https://claude.ai/api/mcp/auth_callback"},
			want: []Ban{
				{MatchDomain, "claude.ai"},
				{MatchHost, "claude.ai"},
				{MatchPath, "claude.ai/api"},
				{MatchPath, "claude.ai/api/mcp"},
				{MatchPath, "claude.ai/api/mcp/auth_callback"},
				{MatchURI, "https://claude.ai/api/mcp/auth_callback"},
			},
		},
		{
			name: "tenant of a shared host keeps its own domain",
			uris: []string{"https://a.evil.github.io:8443/cb"},
			want: []Ban{
				{MatchDomain, "evil.github.io"},
				{MatchHost, "a.evil.github.io"},
				{MatchPath, "a.evil.github.io/cb"},
				{MatchURI, "https://a.evil.github.io:8443/cb"},
			},
		},
		{
			name: "shared hosting tenant has no domain",
			uris: []string{"https://x.glitch.me/cb"},
			want: []Ban{
				{MatchHost, "x.glitch.me"},
				{MatchPath, "x.glitch.me/cb"},
				{MatchURI, "https://x.glitch.me/cb"},
			},
		},
		{
			name: "single label has no domain",
			uris: []string{"https://intranet/cb"},
			want: []Ban{
				{MatchHost, "intranet"},
				{MatchPath, "intranet/cb"},
				{MatchURI, "https://intranet/cb"},
			},
		},
		{
			name: "ipv4 has no domain",
			uris: []string{"https://1.2.3.4/cb"},
			want: []Ban{
				{MatchHost, "1.2.3.4"},
				{MatchPath, "1.2.3.4/cb"},
				{MatchURI, "https://1.2.3.4/cb"},
			},
		},
		{
			name: "ipv6 has no domain",
			uris: []string{"https://[2001:db8::1]/"},
			want: []Ban{
				{MatchHost, "2001:db8::1"},
				{MatchURI, "https://[2001:db8::1]/"},
			},
		},
		{
			name: "a public suffix has no domain",
			uris: []string{"https://github.io/cb"},
			want: []Ban{
				{MatchHost, "github.io"},
				{MatchPath, "github.io/cb"},
				{MatchURI, "https://github.io/cb"},
			},
		},
		{
			name: "root path offers no path",
			uris: []string{"https://app.example/"},
			want: []Ban{
				{MatchDomain, "app.example"},
				{MatchHost, "app.example"},
				{MatchURI, "https://app.example/"},
			},
		},
		{
			name: "path offers every depth",
			uris: []string{"https://app.example/oauth/cb/x"},
			want: []Ban{
				{MatchDomain, "app.example"},
				{MatchHost, "app.example"},
				{MatchPath, "app.example/oauth"},
				{MatchPath, "app.example/oauth/cb"},
				{MatchPath, "app.example/oauth/cb/x"},
				{MatchURI, "https://app.example/oauth/cb/x"},
			},
		},
		{
			name: "loopback offers the uri only",
			uris: []string{"http://127.0.0.1:6274/oauth/callback"},
			want: []Ban{{MatchURI, "http://localhost/oauth/callback"}},
		},
		{
			name: "loopback name offers the uri only",
			uris: []string{"https://localhost/cb"},
			want: []Ban{{MatchURI, "http://localhost/cb"}},
		},
		{
			name: "two uris, values grouped by matcher in order",
			uris: []string{"https://claude.ai/a", "https://claude.ai/b"},
			want: []Ban{
				{MatchDomain, "claude.ai"},
				{MatchHost, "claude.ai"},
				{MatchPath, "claude.ai/a"},
				{MatchPath, "claude.ai/b"},
				{MatchURI, "https://claude.ai/a"},
				{MatchURI, "https://claude.ai/b"},
			},
		},
		{
			name: "the same uri twice is offered once",
			uris: []string{"https://claude.ai/a", "https://claude.ai/a"},
			want: []Ban{
				{MatchDomain, "claude.ai"},
				{MatchHost, "claude.ai"},
				{MatchPath, "claude.ai/a"},
				{MatchURI, "https://claude.ai/a"},
			},
		},
		{
			name: "web and loopback together",
			uris: []string{"https://app.example/cb", "http://127.0.0.1/cb"},
			want: []Ban{
				{MatchDomain, "app.example"},
				{MatchHost, "app.example"},
				{MatchPath, "app.example/cb"},
				{MatchURI, "https://app.example/cb"},
				{MatchURI, "http://localhost/cb"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := bansOf(tc.uris...)
			if err != nil {
				t.Fatalf("bansOf: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("bansOf = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestOffersRefusesBadURI(t *testing.T) {
	_, err := bansOf("https://app.example/x#secret-token")
	if !errors.Is(err, ErrInvalidRedirect) {
		t.Fatalf("err = %v, want ErrInvalidRedirect", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Errorf("error repeats the presented address: %q", err)
	}
}

// TestPathBypassesAreBanned: every spelling reported so far is not plain, so it
// is banned on a host with a path ban, whichever way a server reads it.
func TestPathBypassesAreBanned(t *testing.T) {
	cases := []struct {
		ban string
		uri string
	}{
		{"app.example/oauth", "https://app.example/oauth/..;/x"},
		{"app.example/oauth", "https://app.example/oauth/..%2fx"},
		{"app.example/api", "https://app.example/x%2fy/../%61pi/cb"},
		{"app.example/api", "https://app.example/x%2fy/../api;v=1/cb"},
		{"app.example/oauth", "https://app.example/%6fauth/..;/x"},
		{"app.example/oauth", "https://app.example/oauth%2f..;/x"},
		{"app.example/oauth", "https://app.example/x//..;/oauth"},
		{"app.example/oauth", "https://app.example/x/%2f..%2foauth"},
		{"app.example/api", "https://app.example/x%2fy/../z/..%2fapi"},
	}
	for _, tc := range cases {
		t.Run(tc.uri, func(t *testing.T) {
			got, err := blockedBy([]Ban{mustBan(t, MatchPath, tc.ban)}, tc.uri)
			if err != nil || !got {
				t.Errorf("Blocked = %v, %v; want true, nil", got, err)
			}
		})
	}
}

// TestRawPathIsChecked: the path is the one presented, not what url.Parse makes
// of it. A plain-looking spelling of a path that is not plain is still not plain.
func TestRawPathIsChecked(t *testing.T) {
	for _, uri := range []string{"https://app.example/%6Fauth", "https://app.example/oauth%3B", "https://app.example/oauth/%2e%2e/x"} {
		a, err := parseAddress(uri)
		if err != nil {
			t.Fatalf("parseAddress(%q): %v", uri, err)
		}
		if a.plain {
			t.Errorf("parseAddress(%q) is plain; the raw path is not", uri)
		}
	}
}

// TestBanMatch is the matcher, one table per kind of ban, each with the hits,
// the misses that look like hits, and the spellings an attacker would try.
func TestBanMatch(t *testing.T) {
	cases := []struct {
		name string
		ban  Ban
		uri  string
		want bool
	}{
		// domain: the registrable domain and every host under it.
		{"domain itself", mustBan(t, MatchDomain, "example.com"), "https://example.com/", true},
		{"domain subdomain", mustBan(t, MatchDomain, "example.com"), "https://api.example.com/", true},
		{"domain deep subdomain", mustBan(t, MatchDomain, "example.com"), "https://a.b.c.d.e.f.g.h.i.j.example.com/", true},
		{"domain any port and path", mustBan(t, MatchDomain, "example.com"), "https://example.com:8443/a/b?c=1", true},
		{"domain upper case presented", mustBan(t, MatchDomain, "example.com"), "https://API.EXAMPLE.COM/", true},
		{"domain lookalike suffix", mustBan(t, MatchDomain, "example.com"), "https://evilexample.com/", false},
		{"domain lookalike notexample", mustBan(t, MatchDomain, "example.com"), "https://notexample.com/", false},
		{"domain host that ends in it", mustBan(t, MatchDomain, "example.com"), "https://example.com.evil.net/", false},
		{"domain parent", mustBan(t, MatchDomain, "example.com"), "https://com/", false},
		{"domain sibling punycode", mustBan(t, MatchDomain, "example.com"), "https://xn--exmple-cua.com/", false},
		{"domain sibling tld", mustBan(t, MatchDomain, "example.com"), "https://example.co/", false},
		{"domain not an ipv4 tail", mustBan(t, MatchDomain, "example.com"), "https://1.2.3.4/", false},
		{"domain loopback", mustBan(t, MatchDomain, "example.com"), "http://localhost:8080/example.com", false},
		{"private suffix tenant hit", mustBan(t, MatchDomain, "evil.github.io"), "https://x.evil.github.io/", true},
		{"private suffix tenant itself", mustBan(t, MatchDomain, "evil.github.io"), "https://evil.github.io/", true},
		{"private suffix sibling tenant spared", mustBan(t, MatchDomain, "evil.github.io"), "https://good.github.io/", false},

		// host: exactly that host, any port and path.
		{"host itself", mustBan(t, MatchHost, "app.example"), "https://app.example/x", true},
		{"host upper case and port", mustBan(t, MatchHost, "app.example"), "https://APP.example:9/x", true},
		{"host default port spelled out", mustBan(t, MatchHost, "app.example"), "https://app.example:443", true},
		{"host subdomain is not the host", mustBan(t, MatchHost, "app.example"), "https://sub.app.example/", false},
		{"host with the host as a label", mustBan(t, MatchHost, "app.example"), "https://app.example.evil.net/", false},
		{"host lookalike", mustBan(t, MatchHost, "app.example"), "https://xapp.example/", false},
		{"host parent", mustBan(t, MatchHost, "app.example"), "https://example/", false},
		{"ipv4 decimal", mustBan(t, MatchHost, "1.2.3.4"), "https://1.2.3.4/cb", true},
		{"ipv4 hex single number", mustBan(t, MatchHost, "1.2.3.4"), "https://0x01020304/cb", true},
		{"ipv4 decimal single number", mustBan(t, MatchHost, "1.2.3.4"), "https://16909060/cb", true},
		{"ipv4 octal octet is another address", mustBan(t, MatchHost, "1.2.3.4"), "https://0102.0.0.4/cb", false},
		{"ipv4 mixed hex parts", mustBan(t, MatchHost, "1.2.3.4"), "https://0x1.0x2.0x3.0x4/", true},
		{"ipv4 other address", mustBan(t, MatchHost, "1.2.3.4"), "https://1.2.3.5/", false},
		{"ipv4 mapped ipv6 dotted", mustBan(t, MatchHost, "1.2.3.4"), "https://[::ffff:1.2.3.4]/cb", true},
		{"ipv4 mapped ipv6 hex", mustBan(t, MatchHost, "1.2.3.4"), "https://[::ffff:102:304]/cb", true},
		{"ipv4 mapped ipv6 upper", mustBan(t, MatchHost, "1.2.3.4"), "https://[::FFFF:1.2.3.4]/cb", true},
		{"ipv4 translated is not mapped", mustBan(t, MatchHost, "1.2.3.4"), "https://[::ffff:0:1.2.3.4]/cb", false},
		{"ipv6 long form", mustBan(t, MatchHost, "2001:db8::1"), "https://[2001:DB8:0:0:0:0:0:1]/", true},
		{"ipv6 other address", mustBan(t, MatchHost, "2001:db8::1"), "https://[2001:db8::2]/", false},
		{"ipv6 bracket with port", mustBan(t, MatchHost, "2001:db8::1"), "https://[2001:db8::1]:8443/", true},
		{"punycode host is its own name", mustBan(t, MatchHost, "app.example"), "https://xn--pp-example.example/", false},

		// path: the host and a prefix of its plain path, whole segments only.
		{"path exact", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth", true},
		{"path trailing slash", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/", true},
		{"path below", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/cb", true},
		{"path deep below", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/cb/x/y", true},
		{"path lookalike digit", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth2", false},
		{"path lookalike letter", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauthx", false},
		{"path lookalike extension", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth.html", false},
		{"path upper case is another path", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/OAUTH", false},
		{"path mixed case is another path", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/Oauth", false},
		{"path under another segment", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/x/oauth", false},
		{"path root", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/", false},
		{"path no path", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example", false},
		{"path other host", mustBan(t, MatchPath, "app.example/oauth"), "https://other.example/oauth", false},
		{"path host as label", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example.evil.net/oauth", false},
		{"path host subdomain", mustBan(t, MatchPath, "app.example/oauth"), "https://x.app.example/oauth", false},
		{"path port ignored", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example:9999/oauth", true},
		{"path host upper case", mustBan(t, MatchPath, "app.example/oauth"), "https://APP.Example/oauth", true},
		{"path query ignored", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth?x=/y", true},
		{"path query is not a path", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/x?/oauth", false},
		{"path double slash", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example//oauth", true},
		{"path collapsed slashes below", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth//cb", true},
		{"path dot segment", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/./oauth", true},
		{"path dot-dot back into it", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/x/../oauth", true},
		{"path dot-dot out of it", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/../x", true},
		{"path dot-dot above root", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/../../oauth", true},
		{"path escaped dots", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/%2e%2e/oauth", true},
		{"path escaped dots mixed case", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/%2E%2e/oauth", true},
		{"path escaped single dot", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/%2e/oauth", true},
		{"path dot-dot with escaped slash", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/..%2foauth", true},
		{"path escaped slash below", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth%2Fcb", true},
		{"path escaped unreserved letter", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/%6Fauth", true},
		{"path escaped letters, upper hex", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/%6fauth", true},
		{"path escaped letters keep case", mustBan(t, MatchPath, "app.example/oAuth"), "https://app.example/%6F%41uth", true},
		{"path escaped letters wrong case", mustBan(t, MatchPath, "app.example/oAuth"), "https://app.example/%6F%61uth", true},
		{"path dot-dot-semicolon out of it reads as dot-dot", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/..;/x", true},
		{"path dot-dot-semicolon back into it", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/x/..;/oauth", true},
		{"path escaped slash after dot-dot is below", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/..%2fx", true},
		{"path escaped slash after dot-dot above", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/x/..%2foauth", true},
		{"path escaped dot-dot and slash chain", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/..%2F..%2Fx", true},
		{"path escaped dots after the ban path", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth/%2e%2e;/x", true},
		{"path dot-dot-semicolon is not plain, so banned", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/x/..;/y", true},
		{"path escaped slash then escaped letter in the browser's segment", mustBan(t, MatchPath, "app.example/api"), "https://app.example/x%2fy/../%61pi/cb", true},
		{"path escaped slash then matrix parameter", mustBan(t, MatchPath, "app.example/api"), "https://app.example/x%2fy/../api;v=1/cb", true},
		{"path escaped letter then dot-dot-semicolon", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/%6fauth/..;/x", true},
		{"path escaped slash then dot-dot-semicolon", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth%2f..;/x", true},
		{"path matrix parameters", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth;x", true},
		{"path matrix parameters in the middle", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth;jsessionid=1/cb", true},
		{"path dot-dot with parameters", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/..;/oauth", true},
		{"path escaped semicolon", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth%3Bx", true},
		{"path trailing dot is a new name", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth.", false},
		{"path trailing space is not plain, so banned", mustBan(t, MatchPath, "app.example/oauth"), "https://app.example/oauth%20", true},
		{"path below multi segment", mustBan(t, MatchPath, "app.example/oauth/cb"), "https://app.example/oauth/cb/x", true},
		{"path multi segment lookalike", mustBan(t, MatchPath, "app.example/oauth/cb"), "https://app.example/oauth/cbx", false},
		{"path multi segment parent", mustBan(t, MatchPath, "app.example/oauth/cb"), "https://app.example/oauth", false},

		// uri: the canonical exact address.
		{"uri itself", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/cb", true},
		{"uri default port", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example:443/cb", true},
		{"uri upper case host", mustBan(t, MatchURI, "https://app.example/cb"), "https://APP.example/cb", true},
		{"uri numeric host", mustBan(t, MatchURI, "https://1.2.3.4/cb"), "https://0x01020304/cb", true},
		{"uri other port", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example:8443/cb", false},
		{"uri path case", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/Cb", false},
		{"uri trailing slash", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/cb/", false},
		{"uri longer path", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/cb2", false},
		{"uri query added", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/cb?x", false},
		{"uri query exact", mustBan(t, MatchURI, "https://app.example/cb?x=1"), "https://app.example/cb?x=1", true},
		{"uri query differs", mustBan(t, MatchURI, "https://app.example/cb?x=1"), "https://app.example/cb?x=2", false},
		{"uri escape is byte exact", mustBan(t, MatchURI, "https://app.example/~cb"), "https://app.example/%7Ecb", false},
		{"uri empty path is root", mustBan(t, MatchURI, "https://app.example/"), "https://app.example", true},
		{"uri dot segment is the same address", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/x/../cb", true},
		{"uri escaped dot segment is the same address", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/x/%2E%2e/cb", true},
		{"uri dot segment ban is stored canonical", mustBan(t, MatchURI, "https://app.example/x/../cb"), "https://app.example/cb", true},
		{"uri escaped slash is another address", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/x..%2fcb", false},
		{"uri trailing question mark", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example/cb?", true},
		{"uri trailing ampersand", mustBan(t, MatchURI, "https://app.example/cb?x=1"), "https://app.example/cb?x=1&", true},
		{"uri trailing ampersands", mustBan(t, MatchURI, "https://app.example/cb?x=1"), "https://app.example/cb?x=1&&", true},
		{"uri question mark ban is stored bare", mustBan(t, MatchURI, "https://app.example/cb?"), "https://app.example/cb", true},
		{"uri ampersand in the middle is another query", mustBan(t, MatchURI, "https://app.example/cb?x=1"), "https://app.example/cb?x=1&y=2", false},
		{"uri loopback trailing question mark", mustBan(t, MatchURI, "http://localhost/cb"), "http://127.0.0.1:5000/cb?", true},
		{"uri other host", mustBan(t, MatchURI, "https://app.example/cb"), "https://app.example.evil.net/cb", false},
		{"uri loopback spelled 127.0.0.1", mustBan(t, MatchURI, "http://localhost/cb"), "http://127.0.0.1:5000/cb", true},
		{"uri loopback spelled ipv6", mustBan(t, MatchURI, "http://localhost/cb"), "http://[::1]:1/cb", true},
		{"uri loopback upper case", mustBan(t, MatchURI, "http://localhost/cb"), "http://LOCALHOST/cb", true},
		{"uri loopback any port", mustBan(t, MatchURI, "http://localhost/cb"), "http://localhost:5000/cb", true},
		{"uri loopback trailing slash", mustBan(t, MatchURI, "http://localhost/cb"), "http://localhost/cb/", false},
		{"uri loopback query", mustBan(t, MatchURI, "http://localhost/cb"), "http://localhost/cb?x=1", false},
		{"uri loopback https spelling merges", mustBan(t, MatchURI, "http://localhost/cb"), "https://localhost/cb", true},
		{"uri loopback other address", mustBan(t, MatchURI, "http://localhost/cb"), "https://app.example/cb", false},

		// loopback: no ban of any other kind reaches it.
		{"loopback not hit by host of its name", mustBan(t, MatchHost, "app.example"), "http://127.0.0.1/", false},
		{"loopback not hit by a uri on another path", mustBan(t, MatchURI, "https://app.example/x"), "http://localhost/", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := blockedBy([]Ban{tc.ban}, tc.uri)
			if err != nil {
				t.Fatalf("blockedBy(%+v, %q): %v", tc.ban, tc.uri, err)
			}
			if got != tc.want {
				t.Errorf("blockedBy(%+v, %q) = %v, want %v", tc.ban, tc.uri, got, tc.want)
			}
		})
	}
}

// TestBlockedAnyURIAnyBan: an app is blocked when ANY registered address is
// blocked by ANY ban, and a list with no ban blocks nothing.
func TestBlockedAnyURIAnyBan(t *testing.T) {
	bans := []Ban{mustBan(t, MatchDomain, "evil.example"), mustBan(t, MatchPath, "claude.ai/api")}
	cases := []struct {
		name string
		list []Ban
		uris []string
		want bool
	}{
		{"no bans", nil, []string{"https://evil.example/cb"}, false},
		{"no uris", bans, nil, false},
		{"clean app", bans, []string{"https://claude.ai/other"}, false},
		{"decoy with a banned address registered alongside", bans, []string{"https://claude.ai/other", "https://evil.example/cb"}, true},
		{"second ban hits", bans, []string{"https://claude.ai/api/x"}, true},
		{"first ban hits", bans, []string{"https://sub.evil.example/"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := blockedBy(tc.list, tc.uris...)
			if err != nil {
				t.Fatalf("Blocked: %v", err)
			}
			if got != tc.want {
				t.Errorf("Blocked = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestBlockedRefusesWhatCannotBeCompared: a presented address that is not a
// valid redirect is an error, never a quiet "not blocked", and the error does
// not repeat the address.
func TestBlockedRefusesWhatCannotBeCompared(t *testing.T) {
	bans := []Ban{mustBan(t, MatchDomain, "example.com")}
	cases := []string{
		"https://user@app.example/cb",
		"https://app.example./cb",
		"https://app%2Eexample/cb",
		"https://APP%2eexample/cb",
		`https://app.example\cb`,
		"https://app.example/cb#frag",
		"https://app.example/cb\x00",
		"https://app.example/oauth%",
		"https://app.example/%zz/oauth",
		"https://app.example/ü",
		"http://app.example/cb",
		"https://app.example:99999/cb",
		"https://app.example:0/cb",
		"https://1.2.3.4.5/cb",
		"https://256.1.1.1/cb",
		"https://4294967296/cb",
		"https://08.1.1.1/cb",
		"https://0x1g.1/cb",
		"https://example.0x/cb",
		"ftp://example.com/cb",
		"",
	}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			got, err := blockedBy(bans, raw)
			if !errors.Is(err, ErrInvalidRedirect) {
				t.Fatalf("err = %v, want ErrInvalidRedirect", err)
			}
			if got {
				t.Errorf("Blocked = true alongside an error")
			}
			if raw != "" && strings.Contains(err.Error(), raw) {
				t.Errorf("error repeats the address: %q", err)
			}
		})
	}
}

// TestCanonHost: the host as a browser reads it, on both sides of a match.
func TestCanonHost(t *testing.T) {
	cases := []struct {
		in, want string
		err      bool
	}{
		{"APP.example", "app.example", false},
		{"2130706433", "127.0.0.1", false},
		{"0177.0.0.1", "127.0.0.1", false},
		{"0x7f.1", "127.0.0.1", false},
		{"0x7F.0X0.0.1", "127.0.0.1", false},
		{"127.1", "127.0.0.1", false},
		{"0x", "0.0.0.0", false},
		{"1.256", "1.0.1.0", false},
		{"4294967295", "255.255.255.255", false},
		{"1.2.3.4", "1.2.3.4", false},
		{"2001:DB8::1", "2001:db8::1", false},
		{"2001:0db8:0000::0001", "2001:db8::1", false},
		{"::ffff:1.2.3.4", "1.2.3.4", false},
		{"::FFFF:0102:0304", "1.2.3.4", false},
		{"::ffff:0:1.2.3.4", "::ffff:0:102:304", false},
		{"xn--pp-example.example", "xn--pp-example.example", false},
		{"1.2.3.4.5", "", true},
		{"256.1", "", true},
		{"4294967296", "", true},
		{"99999999999999999999999", "", true},
		{"0x1ffffffffffffffffff", "", true},
		{"08.1", "", true},
		{"0x1g.1", "", true},
		{"example.0x", "", true},
		{"1..2", "", true},
		{"2001:db8::1%eth0", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := canonHost(tc.in)
			if tc.err {
				if err == nil {
					t.Fatalf("canonHost(%q) = %q, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("canonHost(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("canonHost(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestPlainPath: only a plain path is compared segment by segment; any other
// path is not, and is banned on a host with a path ban.
func TestPlainPath(t *testing.T) {
	plain := []string{"/", "/oauth", "/oauth/", "/oauth/cb", "/OAuth", "/oauth.", "/a-b_c~d", "/a!$&'()*+,=b", "/x"}
	for _, p := range plain {
		if !plainPath(p) {
			t.Errorf("plainPath(%q) = false, want true", p)
		}
	}
	notPlain := []string{
		"", "oauth", "//oauth", "/oauth//cb", "/./oauth", "/x/../oauth", "/..", "/x/..;/y",
		"/oauth;x", "/%6fauth", "/oauth%2f", "/oauth%", "/a:b", "/a@b", `/a\b`, "/a b", "/ü",
	}
	for _, p := range notPlain {
		if plainPath(p) {
			t.Errorf("plainPath(%q) = true, want false", p)
		}
	}
}

// TestCanonicalURI: the exact address a uri ban compares.
func TestCanonicalURI(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"https://claude.ai", "https://claude.ai/"},
		{"HTTPS://Claude.AI:443/Cb?X=Y", "https://claude.ai/Cb?X=Y"},
		{"https://claude.ai:0443/cb", "https://claude.ai/cb"},
		{"https://claude.ai:8443/cb", "https://claude.ai:8443/cb"},
		{"https://[2001:0db8::0001]:8443/cb", "https://[2001:db8::1]:8443/cb"},
		{"https://0x01020304/cb", "https://1.2.3.4/cb"},
		{"https://claude.ai/cb?", "https://claude.ai/cb"},
		{"https://claude.ai/cb?&", "https://claude.ai/cb"},
		{"https://claude.ai/cb?x=1&", "https://claude.ai/cb?x=1"},
		{"https://claude.ai/cb?x=1&&y=2&", "https://claude.ai/cb?x=1&&y=2"},
		{"https://claude.ai/cb?x&y", "https://claude.ai/cb?x&y"},
		{"https://claude.ai/x/../cb", "https://claude.ai/cb"},
		{"https://claude.ai/x/%2E%2e/cb", "https://claude.ai/cb"},
		{"https://claude.ai/x/..%2fcb", "https://claude.ai/x/..%2fcb"},
		{"https://claude.ai/x/..;/cb", "https://claude.ai/x/..;/cb"},
		{"https://claude.ai/cb/..", "https://claude.ai/"},
		{"https://claude.ai/a/.", "https://claude.ai/a/"},
		{"https://claude.ai//cb", "https://claude.ai//cb"},
		{"http://127.0.0.1:5000/x/../cb?", "http://localhost/cb"},
		{"https://claude.ai/%7Ecb", "https://claude.ai/%7Ecb"},
		{"http://127.0.0.1:5000/cb?x=1", "http://localhost/cb?x=1"},
		{"http://[::1]:1/", "http://localhost/"},
		{"http://LOCALHOST", "http://localhost/"},
		{"https://127.0.0.2:9/x", "http://localhost/x"},
		{"https://[::ffff:127.0.0.1]/x", "http://localhost/x"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			a, err := parseAddress(tc.in)
			if err != nil {
				t.Fatalf("parseAddress(%q): %v", tc.in, err)
			}
			if a.uri != tc.want {
				t.Errorf("uri = %q, want %q", a.uri, tc.want)
			}
		})
	}
}

func TestBlockedSentences(t *testing.T) {
	if ErrAppBlocked.Error() != "this app is blocked by the administrator of this help desk" {
		t.Errorf("ErrAppBlocked = %q", ErrAppBlocked)
	}
	if BlockedPageText != "An administrator of this help desk has blocked this app." {
		t.Errorf("BlockedPageText = %q", BlockedPageText)
	}
	if BlockedPageAsk != BlockedPageText+" Ask them if you think this is a mistake." {
		t.Errorf("BlockedPageAsk = %q", BlockedPageAsk)
	}
	if LoopbackBanWarning != "This blocks every app on this computer that returns to this path (on any port). An app can come back by using a different path." {
		t.Errorf("LoopbackBanWarning = %q", LoopbackBanWarning)
	}
	if PageBlocked != "blocked" {
		t.Errorf("PageBlocked = %q", PageBlocked)
	}
}

// FuzzBlocked checks properties, not only that nothing panics: an address that
// is not a valid redirect is an error and never a match; an address is always
// blocked by the bans it offers itself; and its canonical form is a fixed point.
func FuzzBlocked(f *testing.F) {
	for _, s := range []string{
		"https://example.com/", "https://a.example.com:443/x?y", "http://127.0.0.1:1/cb",
		"https://[::ffff:1.2.3.4]/", "https://0x7f.1/", "https://%2e%2e.example/", "https://a\\b",
		"https://app.example/oauth/..;/x", "https://app.example/oauth/..%2fx", "https://app.example/cb?&",
		"https://app.example/%6fauth/..;/x", "https://app.example/oauth%2f..;/x",
	} {
		f.Add(s)
	}
	bans := []Ban{
		mustBan(f, MatchDomain, "example.com"), mustBan(f, MatchHost, "1.2.3.4"),
		mustBan(f, MatchPath, "a.example/x"), mustBan(f, MatchPath, "app.example/oauth"),
		mustBan(f, MatchURI, "http://localhost/cb"),
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := blockedBy(bans, raw)
		if err != nil {
			if got {
				t.Fatalf("blocked with an error for %q", raw)
			}
			return
		}
		a, err := parseAddress(raw)
		if err != nil {
			t.Fatalf("Blocked accepted %q but parseAddress refused it: %v", raw, err)
		}
		// Fail closed: a path that is not plain is banned on a host with a path ban.
		if !a.plain {
			for _, b := range bans {
				if b.Kind == MatchPath && hostOfBan(b) == a.host && !got {
					t.Fatalf("%q is not a plain path on a host with a path ban, and is not banned", raw)
				}
			}
		}
		own, err := bansOf(raw)
		if err != nil {
			t.Fatalf("bansOf(%q): %v", raw, err)
		}
		for _, b := range own {
			if again, err := NewBan(b.Kind, b.Value); err != nil || again != b {
				t.Fatalf("offered ban %+v for %q is not a fixed point: %+v, %v", b, raw, again, err)
			}
		}
		if blocked, err := blockedBy(own, raw); err != nil || !blocked {
			t.Fatalf("address %q is not blocked by its own offered bans: %v, %v", raw, blocked, err)
		}
		// A uri ban is byte-exact, so only the other kinds must survive a respelling.
		var spelled []Ban
		for _, b := range bans {
			if b.Kind != MatchURI {
				spelled = append(spelled, b)
			}
		}
		if hit, _ := blockedBy(spelled, raw); !hit {
			return
		}
		for _, m := range spellingMutations(raw) {
			if got, err := blockedBy(spelled, m); err != nil || !got {
				t.Fatalf("%q is blocked, but its spelling %q is not (%v)", raw, m, err)
			}
		}
		if again, err := parseAddress(a.uri); err != nil || again.uri != a.uri {
			t.Fatalf("canonical %q of %q does not canonicalise to itself (%v)", a.uri, raw, err)
		}
	})
}

// hostOfBan is the host part of a ban's value (not meaningful for uri).
func hostOfBan(b Ban) string {
	h, _, _ := strings.Cut(b.Value, "/")
	return h
}

// FuzzNewBan: a ban NewBan accepts is canonical (it is its own canonical form),
// and it is never a loopback ban of a kind other than uri.
func FuzzNewBan(f *testing.F) {
	for _, s := range []string{"example.com", "APP.example", "0x01020304", "app.example/oauth/../cb", "https://app.example/cb?", "localhost"} {
		for _, k := range []MatchKind{MatchDomain, MatchHost, MatchPath, MatchURI} {
			f.Add(string(k), s)
		}
	}
	f.Fuzz(func(t *testing.T, kind, value string) {
		b, err := NewBan(MatchKind(kind), value)
		if err != nil {
			return
		}
		again, err := NewBan(b.Kind, b.Value)
		if err != nil || again != b {
			t.Fatalf("NewBan(%q, %q) = %+v, but its value re-vets as %+v (%v)", kind, value, b, again, err)
		}
		if _, err := blockedBy([]Ban{b}, "https://app.example/x"); err != nil {
			t.Fatalf("NewBan(%q, %q) accepted a ban that Blocked refuses: %v", kind, value, err)
		}
		if b.Kind != MatchURI && isLoopback(hostOfBan(b)) {
			t.Fatalf("NewBan(%q, %q) accepted a loopback address for a %s ban", kind, value, b.Kind)
		}
	})
}

// FuzzParseRedirectHost: a redirect ParseRedirect accepts has a host that the
// matchers can read, so registration and matching agree.
func FuzzParseRedirectHost(f *testing.F) {
	for _, s := range []string{"https://claude.ai/cb", "https://1.2.3.4/cb", "https://0x7f.1/", "https://a.-b.example/", "https://1.2.3.4.5/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if _, err := ParseRedirect(raw, ""); err != nil {
			return
		}
		if _, err := parseAddress(raw); err != nil {
			t.Fatalf("ParseRedirect accepted %q, but the matchers refuse it: %v", raw, err)
		}
	})
}

// TestBanLengthAndFixedPoint: a ban that a presented address can be banned by
// is stored, and it stays the same when it is vetted again, though its
// canonical form can be a little longer than the presented limit.
func TestBanLengthAndFixedPoint(t *testing.T) {
	pad := func(prefix string) string {
		return prefix + strings.Repeat("a", maxRedirectBytes-len(prefix))
	}
	cases := []struct {
		name string
		uri  string
	}{
		{"2000-byte loopback ipv6 uri", pad("http://[::1]:1/")},
		{"2000-byte uri with an empty path", pad("https://h?")},
		{"2000-byte loopback with a trailing ampersand", pad("http://[::1]/?x=")[:maxRedirectBytes-1] + "&"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.uri) > maxRedirectBytes {
				t.Fatalf("test bug: %d bytes", len(tc.uri))
			}
			b, err := NewBan(MatchURI, tc.uri)
			if err != nil {
				t.Fatalf("NewBan: %v", err)
			}
			again, err := NewBan(b.Kind, b.Value)
			if err != nil || again != b {
				t.Fatalf("stored ban %+v does not re-vet to itself: %+v, %v", b, again, err)
			}
			if got, err := blockedBy([]Ban{b}, tc.uri); err != nil || !got {
				t.Errorf("Blocked = %v, %v; want true, nil", got, err)
			}
		})
	}
}

// TestOffersAreFixedPoints: every ban offered is one NewBan accepts unchanged.
func TestOffersAreFixedPoints(t *testing.T) {
	for _, uri := range []string{
		"https://app.example/x%2fy/../%61pi/cb",
		"https://a.evil.github.io:8443/x/../cb?&",
		"https://[::ffff:127.0.0.1]:5000/x/..;/cb?",
		"https://0x7f.1/a/%2e%2E/b?q&",
	} {
		vals, err := bansOf(uri)
		if err != nil {
			t.Fatalf("bansOf(%q): %v", uri, err)
		}
		for _, b := range vals {
			again, err := NewBan(b.Kind, b.Value)
			if err != nil || again != b {
				t.Errorf("bansOf(%q) offered %+v; NewBan gives %+v, %v", uri, b, again, err)
			}
		}
	}
}

// TestPathBanRefusesNonPlain: a path ban must be plain. Any path that is not
// plain, a malformed escape included, is refused as a ban.
func TestPathBanRefusesNonPlain(t *testing.T) {
	for _, v := range []string{"app.example/%zz", "app.example/a%2", "app.example/a%", "app.example/%g1/b"} {
		if _, err := NewBan(MatchPath, v); !errors.Is(err, ErrInvalidBan) {
			t.Errorf("NewBan(path, %q) err = %v, want ErrInvalidBan", v, err)
		}
	}
}

// spellingMutations writes one unreserved letter of the path as an escape. A
// blocked address must stay blocked: the escape makes the path not plain, and a
// host with a path ban bans every path that is not plain. The converse does not
// hold (decoding an escape can give a plain path outside the ban), so it is not
// asserted.
func spellingMutations(raw string) []string {
	start := strings.Index(raw, "://")
	if start < 0 {
		return nil
	}
	slash := strings.IndexByte(raw[start+3:], '/')
	if slash < 0 {
		return nil
	}
	path := start + 3 + slash
	var out []string
	for i := path; i < len(raw); i++ {
		c := raw[i]
		if c == '%' {
			i += 2 // an existing escape is not a letter to encode
			continue
		}
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			out = append(out, raw[:i]+fmt.Sprintf("%%%02X", c)+raw[i+1:])
			break
		}
	}
	return out
}

// TestBlockedChecksFormNotPolicy: a stored ban is checked for its form only. The
// shared-hosting and public-suffix policy belongs to NewBan, so a list update
// cannot make one stored ban refuse every app.
func TestBlockedChecksFormNotPolicy(t *testing.T) {
	cases := []struct {
		name string
		ban  Ban
		uri  string
		want bool
	}{
		{"shared hosting domain stored", Ban{MatchDomain, "glitch.me"}, "https://x.glitch.me/", true},
		{"public suffix stored", Ban{MatchDomain, "co.uk"}, "https://a.co.uk/", true},
		{"a tld stored", Ban{MatchDomain, "com"}, "https://a.com/", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := blockedBy([]Ban{tc.ban}, tc.uri)
			if err != nil || got != tc.want {
				t.Errorf("Blocked = %v, %v; want %v, nil", got, err, tc.want)
			}
		})
	}
}

// TestPathBanForOtherHostIsNotAffected: a path ban reads only its own host; a
// path on another host that is not plain is not that ban's business.
func TestPathBanForOtherHostIsNotAffected(t *testing.T) {
	bans := []Ban{mustBan(t, MatchPath, "app.example/oauth")}
	got, err := blockedBy(bans, "https://other.example/%6fauth", "https://other.example/x//..;/oauth")
	if err != nil || got {
		t.Errorf("Blocked = %v, %v; want false, nil", got, err)
	}
}

// TestOffersNoPathForNonPlain: a path that is not plain offers no path ban.
func TestOffersNoPathForNonPlain(t *testing.T) {
	for _, uri := range []string{"https://app.example//oauth", "https://app.example/oauth/..", "https://app.example/oauth%20x", "https://app.example/oauth;x", "https://app.example/%2e/oauth"} {
		vals, err := bansOf(uri)
		if err != nil {
			t.Fatalf("bansOf(%q): %v", uri, err)
		}
		for _, b := range vals {
			if b.Kind == MatchPath {
				t.Errorf("bansOf(%q) offers path ban %+v", uri, b)
			}
		}
	}
}

// TestBlockedVetsEveryAddressFirst: an invalid address anywhere in the list is an
// error even when an earlier one would be banned, and nothing is matched.
func TestBlockedVetsEveryAddressFirst(t *testing.T) {
	got, err := blockedBy([]Ban{mustBan(t, MatchHost, "app.example")}, "https://app.example/x", "ftp://a.example/x")
	if !errors.Is(err, ErrInvalidRedirect) || got {
		t.Errorf("Blocked = %v, %v; want false and ErrInvalidRedirect", got, err)
	}
}

// TestNewBanRefusesCanonicalGrowthPastLimit: a uri at the presented limit whose
// canonical form grows past the ban limit is refused, not stored.
func TestNewBanRefusesCanonicalGrowthPastLimit(t *testing.T) {
	raw := "https://0/" + strings.Repeat("a", maxBanBytes-len("https://0/"))
	if len(raw) != maxBanBytes {
		t.Fatalf("test bug: %d bytes", len(raw))
	}
	if _, err := NewBan(MatchURI, raw); !errors.Is(err, ErrInvalidBan) {
		t.Errorf("NewBan err = %v, want ErrInvalidBan", err)
	}
}

// TestIPv4LongFormsRefused: a dotted address with five or six parts is not an
// address the browser reads, so it is refused as a ban and as a redirect.
func TestIPv4LongFormsRefused(t *testing.T) {
	for _, v := range []string{"1.2.3.4.0", "1.2.3.4.5.6"} {
		if _, err := NewBan(MatchHost, v); !errors.Is(err, ErrInvalidBan) {
			t.Errorf("NewBan(host, %q) err = %v, want ErrInvalidBan", v, err)
		}
		if _, err := ParseRedirect("https://"+v+"/cb", ""); !errors.Is(err, ErrInvalidRedirect) {
			t.Errorf("ParseRedirect(%q) err = %v, want ErrInvalidRedirect", v, err)
		}
	}
}

// TestSingleDotEscapeIsDropped: "%2e" is a single-dot segment to a browser, so
// the canonical uri drops it.
func TestSingleDotEscapeIsDropped(t *testing.T) {
	b, err := NewBan(MatchURI, "https://claude.ai/a/%2e/b")
	if err != nil || b.Value != "https://claude.ai/a/b" {
		t.Errorf("NewBan = %+v, %v; want https://claude.ai/a/b", b, err)
	}
}

// TestLoopbackNeverMatchesOtherKinds: NewBan refuses a loopback name for any
// kind but uri, so these bans are built by hand, to pin the lookup's own guard.
func TestLoopbackNeverMatchesOtherKinds(t *testing.T) {
	cases := []struct {
		name string
		ban  Ban
		uri  string
	}{
		{"host named localhost", Ban{MatchHost, "localhost"}, "http://127.0.0.1:5000/"},
		{"domain named localhost", Ban{MatchDomain, "localhost"}, "http://localhost/"},
		{"path under localhost", Ban{MatchPath, "localhost/x"}, "http://localhost/x"},
		{"host named 127.0.0.1", Ban{MatchHost, "127.0.0.1"}, "http://[::1]/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := blockedBy([]Ban{tc.ban}, tc.uri)
			if err != nil || got {
				t.Errorf("blockedBy(%+v, %q) = %v, %v; want false, nil", tc.ban, tc.uri, got, err)
			}
		})
	}
}

// keysOf is the keys of these bans, in order.
func keysOf(bans []Ban) []BanKey {
	var out []BanKey
	for _, b := range bans {
		out = append(out, b.Key())
	}
	return out
}

// TestBanKey_Golden pins the key form. oauth_app_bans.match_key is the same rule
// in SQL (PR 2), so changing the form needs a data migration. The values are
// SHA-256 of kind, a zero byte, and the canonical value.
func TestBanKey_Golden(t *testing.T) {
	cases := []struct {
		name string
		ban  Ban
		want string
	}{
		{"domain", Ban{MatchDomain, "example.com"}, "05d504ff83cf98ff7d8bb10b50ef552f84855ac3dcb47fb6f0aed65f7a51becf"},
		{"host", Ban{MatchHost, "app.example"}, "f34428d8e4f6900f1fe9806797bc29a0a531422b7694f669e2ea0c1900edd3cb"},
		{"path", Ban{MatchPath, "app.example/oauth"}, "d77b2d9cb86515a1dba91548046652317d5ad7e65c3d0b53d02910b6840d31e7"},
		{"uri", Ban{MatchURI, "https://app.example/cb"}, "d64a5c4a7518ea75816db6e6eecd222f999b727009f2d4c689d1cbb105c3dc32"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			k := tc.ban.Key()
			if got := hex.EncodeToString(k[:]); got != tc.want {
				t.Errorf("Key(%+v) = %s, want %s", tc.ban, got, tc.want)
			}
		})
	}
}

// TestLookupBans_Keys: the exact keys of an address, in the order uri, host,
// domain (the host and each parent), then path depths; and the hosts of a path
// that is not plain.
func TestLookupBans_Keys(t *testing.T) {
	cases := []struct {
		name  string
		uri   string
		want  []Ban
		hosts []string
	}{
		{
			name: "web address, three labels, two segments",
			uri:  "https://app.example.com/x/y",
			want: []Ban{
				{MatchURI, "https://app.example.com/x/y"},
				{MatchHost, "app.example.com"},
				{MatchDomain, "app.example.com"}, {MatchDomain, "example.com"}, {MatchDomain, "com"},
				{MatchPath, "app.example.com/x"}, {MatchPath, "app.example.com/x/y"},
			},
		},
		{
			name: "ipv4 address",
			uri:  "https://1.2.3.4/cb",
			want: []Ban{
				{MatchURI, "https://1.2.3.4/cb"},
				{MatchHost, "1.2.3.4"},
				{MatchDomain, "1.2.3.4"}, {MatchDomain, "2.3.4"}, {MatchDomain, "3.4"}, {MatchDomain, "4"},
				{MatchPath, "1.2.3.4/cb"},
			},
		},
		{
			name: "ipv6 address, root path",
			uri:  "https://[2001:db8::1]/",
			want: []Ban{
				{MatchURI, "https://[2001:db8::1]/"},
				{MatchHost, "2001:db8::1"},
				{MatchDomain, "2001:db8::1"},
			},
		},
		{
			name: "root path has no path keys",
			uri:  "https://app.example/",
			want: []Ban{
				{MatchURI, "https://app.example/"},
				{MatchHost, "app.example"},
				{MatchDomain, "app.example"}, {MatchDomain, "example"},
			},
		},
		{
			name: "loopback: uri only",
			uri:  "http://127.0.0.1:6274/oauth/callback",
			want: []Ban{{MatchURI, "http://localhost/oauth/callback"}},
		},
		{
			name: "path that is not plain: no path key, host in Hosts",
			uri:  "https://app.example/x;y/cb",
			want: []Ban{
				{MatchURI, "https://app.example/x;y/cb"},
				{MatchHost, "app.example"},
				{MatchDomain, "app.example"}, {MatchDomain, "example"},
			},
			hosts: []string{"app.example"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, err := LookupBans(tc.uri)
			if err != nil {
				t.Fatalf("LookupBans(%q): %v", tc.uri, err)
			}
			if want := keysOf(tc.want); !reflect.DeepEqual(l.Keys, want) {
				t.Errorf("Keys = %x, want %x", l.Keys, want)
			}
			if !reflect.DeepEqual(l.Hosts, tc.hosts) {
				t.Errorf("Hosts = %v, want %v", l.Hosts, tc.hosts)
			}
		})
	}
}

// TestLookupBans_PathKeyEqualsBanKey: at every depth, the key the lookup builds
// with its running hash is the key of the ban ChooseBan gives.
func TestLookupBans_PathKeyEqualsBanKey(t *testing.T) {
	uri := "https://app.example.com/a/b/c" + strings.Repeat("/s", 297)
	l, err := LookupBans(uri)
	if err != nil {
		t.Fatalf("LookupBans: %v", err)
	}
	have := map[BanKey]bool{}
	for _, k := range l.Keys {
		have[k] = true
	}
	for d := 1; d <= 300; d++ {
		b, err := ChooseBan(uri, MatchPath, d)
		if err != nil {
			t.Fatalf("ChooseBan depth %d: %v", d, err)
		}
		if !have[b.Key()] {
			t.Errorf("depth %d: key of %+v is not among the lookup keys", d, b)
		}
	}
}

// TestLookupBans_LinearKeys: ten addresses of 2,000 bytes give exactly one key
// per segment, one per label, and two more (uri and host) each.
func TestLookupBans_LinearKeys(t *testing.T) {
	var uris []string
	bound := 0
	for i := 0; i < 10; i++ {
		raw := fmt.Sprintf("https://h%d.example.com/", i) + strings.Repeat("ab/", 600)
		if len(raw) > maxRedirectBytes {
			t.Fatalf("test bug: %d bytes", len(raw))
		}
		uris = append(uris, raw)
		bound += 600 + 3 + 2
	}
	l, err := LookupBans(uris...)
	if err != nil {
		t.Fatalf("LookupBans: %v", err)
	}
	if len(l.Keys) != bound {
		t.Errorf("%d keys, want %d", len(l.Keys), bound)
	}
}

// TestOffers_PathOnceAsSegments: a path is offered once, as its segments, and the
// worst legal registration offers at most four times its own bytes.
func TestOffers_PathOnceAsSegments(t *testing.T) {
	var segs []string
	for i := 1; i <= 20; i++ {
		segs = append(segs, fmt.Sprintf("s%d", i))
	}
	offers, err := Offers("https://app.example/" + strings.Join(segs, "/"))
	if err != nil {
		t.Fatalf("Offers: %v", err)
	}
	if len(offers) != 1 || len(offers[0].Path) != 20 {
		t.Fatalf("offers = %+v, want one offer with 20 segments", offers)
	}

	in, out := 0, 0
	for _, raw := range worstRegistration() {
		in += len(raw)
		offers, err := Offers(raw)
		if err != nil {
			t.Fatalf("Offers: %v", err)
		}
		o := offers[0]
		out += len(o.URI) + len(o.Host) + len(o.Domain)
		for _, s := range o.Path {
			out += len(s) + 1
		}
	}
	if out > 4*in {
		t.Errorf("offers are %d bytes for %d bytes presented, want at most 4x", out, in)
	}
}

// TestChooseBan: each kind, each depth position, and every refusal.
func TestChooseBan(t *testing.T) {
	cases := []struct {
		name  string
		uri   string
		kind  MatchKind
		depth int
		want  Ban
		err   error
	}{
		{"domain", "https://app.example.com/x", MatchDomain, 0, Ban{MatchDomain, "example.com"}, nil},
		{"host", "https://app.example.com/x", MatchHost, 0, Ban{MatchHost, "app.example.com"}, nil},
		{"uri", "https://app.example.com/x", MatchURI, 0, Ban{MatchURI, "https://app.example.com/x"}, nil},
		{"path depth first", "https://app.example.com/a/b/c", MatchPath, 1, Ban{MatchPath, "app.example.com/a"}, nil},
		{"path depth middle", "https://app.example.com/a/b/c", MatchPath, 2, Ban{MatchPath, "app.example.com/a/b"}, nil},
		{"path depth last", "https://app.example.com/a/b/c", MatchPath, 3, Ban{MatchPath, "app.example.com/a/b/c"}, nil},
		{"path depth zero", "https://app.example.com/a/b/c", MatchPath, 0, Ban{}, ErrInvalidBan},
		{"path depth negative", "https://app.example.com/a/b/c", MatchPath, -1, Ban{}, ErrInvalidBan},
		{"path depth past the end", "https://app.example.com/a/b/c", MatchPath, 4, Ban{}, ErrInvalidBan},
		{"domain with a depth", "https://app.example.com/x", MatchDomain, 1, Ban{}, ErrInvalidBan},
		{"uri with a depth", "https://app.example.com/x", MatchURI, 1, Ban{}, ErrInvalidBan},
		{"path on a path that is not plain", "https://app.example.com/x;y", MatchPath, 1, Ban{}, ErrInvalidBan},
		{"path on the root", "https://app.example.com/", MatchPath, 1, Ban{}, ErrInvalidBan},
		{"path on loopback", "http://127.0.0.1/x", MatchPath, 1, Ban{}, ErrLoopbackMatcher},
		{"host on loopback", "http://127.0.0.1/x", MatchHost, 0, Ban{}, ErrLoopbackMatcher},
		{"domain on shared hosting", "https://x.glitch.me/cb", MatchDomain, 0, Ban{}, ErrInvalidBan},
		{"host on shared hosting", "https://x.glitch.me/cb", MatchHost, 0, Ban{MatchHost, "x.glitch.me"}, nil},
		{"address that does not parse", "ftp://x.example.com/", MatchHost, 0, Ban{}, ErrInvalidRedirect},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ChooseBan(tc.uri, tc.kind, tc.depth)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err = %v, want %v", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Errorf("ChooseBan = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestBanSet_ManyBans: with 10,000 bans, the first, the last and a near miss of
// each kind answer correctly.
func TestBanSet_ManyBans(t *testing.T) {
	var bans []Ban
	for i := 0; i < 2500; i++ {
		bans = append(bans,
			mustBan(t, MatchDomain, fmt.Sprintf("site%d.example", i)),
			mustBan(t, MatchHost, fmt.Sprintf("h%d.example", i)),
			mustBan(t, MatchPath, fmt.Sprintf("p%d.example/x", i)),
			mustBan(t, MatchURI, fmt.Sprintf("https://u%d.example/cb", i)))
	}
	set := NewBanSet(bans...)
	check := func(uri string, want bool) {
		t.Helper()
		l, err := LookupBans(uri)
		if err != nil {
			t.Fatalf("LookupBans(%q): %v", uri, err)
		}
		if got := set.Blocks(l); got != want {
			t.Errorf("Blocks(%q) = %v, want %v", uri, got, want)
		}
	}
	check("https://site0.example/", true)
	check("https://a.site2499.example/", true)
	check("https://xsite0.example/", false)
	check("https://h0.example/x", true)
	check("https://h2499.example:8443/", true)
	check("https://sh0.example/", false)
	check("https://p0.example/x/y", true)
	check("https://p2499.example/x", true)
	check("https://p0.example/xy", false)
	check("https://p0.example/", false)
	check("https://u0.example/cb", true)
	check("https://u2499.example/cb", true)
	check("https://u0.example/cbx", false)
}

// worstRegistration is ten addresses of just under 2,000 bytes, each a long path.
func worstRegistration() []string {
	var uris []string
	for i := 0; i < 10; i++ {
		uris = append(uris, fmt.Sprintf("https://h%d.example.com/", i)+strings.Repeat("ab/", 650))
	}
	return uris
}

func BenchmarkLookupBans(b *testing.B) {
	typical := "https://app.example.com/oauth/callback"
	worst := worstRegistration()
	b.Run("typical", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := LookupBans(typical); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("worst", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := LookupBans(worst...); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkOffers(b *testing.B) {
	typical := "https://app.example.com/oauth/callback"
	worst := worstRegistration()
	b.Run("typical", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := Offers(typical); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("worst", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := Offers(worst...); err != nil {
				b.Fatal(err)
			}
		}
	})
}
