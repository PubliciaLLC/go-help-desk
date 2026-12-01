package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
)

// H6 contract 7a items 1, 2 and 5: the OAuth endpoints count a visitor by the
// address ClientAddress decides (TRUSTED_PROXIES), like /api and /mcp do. A
// request from a listed proxy is counted as the address its X-Forwarded-For
// names; a header from anyone else is ignored, so it cannot be used to start a
// fresh bucket.

const (
	fwdProxy   = "10.0.0.1"    // listed in TRUSTED_PROXIES
	fwdPeer    = "192.0.2.1"   // the harness's default peer: not listed
	fwdVisitor = "203.0.113.9" // who the proxy says it is serving
)

// viaForwarded is a request whose connecting address is peer and which carries
// an X-Forwarded-For.
func viaForwarded(peer, xff string) func(*oauthReq) {
	return func(q *oauthReq) {
		q.remote = peer + ":4321"
		if q.header == nil {
			q.header = map[string]string{}
		}
		q.header["X-Forwarded-For"] = xff
	}
}

// refusedByLimit says the request was turned away by its rate limit, however
// the endpoint words it: a 429, or authorize's page.
func refusedByLimit(rr *httptest.ResponseRecorder) bool {
	return rr.Code == http.StatusTooManyRequests ||
		(rr.Code == http.StatusFound && rr.Header().Get("Location") == "/connect?error=rate_limited")
}

func TestOAuthLimits_HonourTrustedProxies(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) {
		c.TrustedProxies = config.PrefixList{netip.MustParsePrefix(fwdProxy + "/32")}
		c.OAuthRateLimitPerMinute = 5
	})
	defer cleanup()
	connectionsOn(t, h)

	unknownApp := url.Values{"client_id": {"ghd_pc_" + strings.Repeat("0", 32)}}.Encode()
	// One entry for each bucket: the limiter (OAuthLimitersForTest's order), what
	// it allows, and a request that reaches it.
	endpoints := []struct {
		name  string
		index int
		limit int
		send  func(...func(*oauthReq)) *httptest.ResponseRecorder
	}{
		{"register by address", 1, 200, func(m ...func(*oauthReq)) *httptest.ResponseRecorder {
			return h.reg(t, app("Fwd", "https://x.example/cb"), m...)
		}},
		{"authorize", 2, 60, func(m ...func(*oauthReq)) *httptest.ResponseRecorder {
			return h.oauthAuthorize(t, unknownApp, m...)
		}},
		{"token", 3, 5, func(m ...func(*oauthReq)) *httptest.ResponseRecorder {
			return h.tokenReq(t, url.Values{"grant_type": {"client_credentials"}}, m...)
		}},
		{"revoke", 4, 600, func(m ...func(*oauthReq)) *httptest.ResponseRecorder {
			return h.revoke(t, url.Values{"token": {"nothing"}}, m...)
		}},
	}

	ctx := context.Background()
	limiters := h.srv.OAuthLimitersForTest()
	for _, e := range endpoints {
		t.Run(e.name, func(t *testing.T) {
			spend := func(key string) {
				for i := 0; i < e.limit; i++ {
					_, err := limiters[e.index].Take(ctx, key)
					require.NoError(t, err)
				}
			}

			// A header from a peer that is not listed is ignored: it starts no
			// fresh bucket, and names nobody else's.
			spend(fwdVisitor)
			require.False(t, refusedByLimit(e.send(viaForwarded(fwdPeer, fwdVisitor))),
				"an unlisted peer's X-Forwarded-For is not who it is counted as")

			// From the listed proxy the header says who the visitor is.
			require.True(t, refusedByLimit(e.send(viaForwarded(fwdProxy, fwdVisitor))),
				"counted as the visitor the proxy names")
			require.False(t, refusedByLimit(e.send(viaForwarded(fwdProxy, "203.0.113.10"))),
				"another visitor behind the same proxy has a bucket of its own")

			// And the unlisted peer is still counted as itself, whatever it writes.
			spend(fwdPeer)
			require.True(t, refusedByLimit(e.send(viaForwarded(fwdPeer, "203.0.113.77"))),
				"an unlisted peer cannot shake its own bucket by naming another address")
		})
	}
}

// The pending-request caps are keyed by the limiter's key (contract 4.3), so
// they follow the visitor behind a listed proxy and not the proxy.
func TestAuthorize_PendingCapsKeyFollowsTrustedProxies(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) {
		c.TrustedProxies = config.PrefixList{netip.MustParsePrefix(fwdProxy + "/32")}
	})
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	for _, tc := range []struct{ name, peer, xff, wantKey string }{
		{"listed proxy, IPv4 visitor", fwdProxy, fwdVisitor, fwdVisitor},
		{"listed proxy, IPv6 visitor counts as its /64", fwdProxy, "2001:db8:1:2::5", "2001:db8:1:2::/64"},
		{"unlisted peer: the header is ignored", fwdPeer, fwdVisitor, fwdPeer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := h.tx.Exec(`DELETE FROM oauth_authorization_requests`)
			require.NoError(t, err)
			require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c), viaForwarded(tc.peer, tc.xff))))
			var key string
			require.NoError(t, h.tx.QueryRow(`SELECT origin_key FROM oauth_authorization_requests`).Scan(&key))
			require.Equal(t, tc.wantKey, key)
		})
	}
}
