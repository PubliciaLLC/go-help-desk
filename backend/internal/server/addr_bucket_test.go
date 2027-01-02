package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// doFrom sends a request as if it came from remoteAddr ("[ip]:port"), with
// the given extra headers.
func (h *harness) doFrom(t *testing.T, method, path, remoteAddr string, headers map[string]string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.RemoteAddr = remoteAddr
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// addressBudgetCase is one anonymous route that draws on the per-address
// AUTH_RATE_LIMIT_PER_MINUTE budget.
type addressBudgetCase struct {
	name   string
	key    string // the route's part of the auth:<key>: counter key
	email  bool   // the route is only mounted with email on
	gate   func(t *testing.T, h *harness) func() map[string]string
	method string
	path   string
	body   any
}

// harness is one with the route's budget at limit a minute.
func (tc addressBudgetCase) harness(t *testing.T, limit int) (*harness, func()) {
	if tc.email {
		return newHarnessCfg(t, limit, "", emailOn)
	}
	return newHarnessWithRateLimit(t, limit)
}

func addressBudgetCases() []addressBudgetCase {
	token := strings.Repeat("a", 64)
	// Each gate sets up the route and returns a func that yields the headers
	// for one request. A follow-up reopens the ticket it follows, so each
	// request gets a ticket of its own; the budget is what they share.
	none := func(t *testing.T, h *harness) func() map[string]string {
		return func() map[string]string { return nil }
	}
	signupOn := func(t *testing.T, h *harness) func() map[string]string {
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySelfSignupEnabled, true))
		return none(t, h)
	}
	guestOn := func(t *testing.T, h *harness) func() map[string]string {
		enableGuests(t, h)
		return none(t, h)
	}
	ccOn := func(t *testing.T, h *harness) func() map[string]string {
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestCCEnabled, true))
		return none(t, h)
	}
	followUpOn := func(t *testing.T, h *harness) func() map[string]string {
		enableGuests(t, h)
		return func() map[string]string {
			tk, guestToken := seedGuestTicketFor(t, h, "jim@example.test")
			closeGuestTicket(t, h, tk)
			return map[string]string{"Authorization": "Guest " + guestToken}
		}
	}
	return []addressBudgetCase{
		{"signup", "signup", false, signupOn, http.MethodPost, "/api/v1/auth/signup", map[string]any{"email": "a@example.test"}},
		{"verify-email GET", "verify-email", false, none, http.MethodGet, "/api/v1/auth/verify-email?token=" + token, nil},
		{"verify-email POST", "verify-email", false, none, http.MethodPost, "/api/v1/auth/verify-email", map[string]any{"token": token, "display_name": "X", "password": "a-long-enough-one"}},
		{"guest ticket", "guest-submit", false, guestOn, http.MethodPost, "/api/v1/guest/tickets", map[string]any{}},
		{"guest fields", "guest-fields", false, guestOn, http.MethodGet, "/api/v1/guest/fields", nil},
		{"guest follow-up", "guest-submit", false, followUpOn, http.MethodPost, "/api/v1/guest/follow-up", map[string]any{}},
		{"guest resend", "guest-resend", false, ccOn, http.MethodPost, "/api/v1/guest/resend", map[string]any{}},
		{"forgot-password", "forgot-password", true, none, http.MethodPost, "/api/v1/auth/forgot-password", map[string]any{"email": "a@example.test"}},
		{"reset-password", "reset-password", true, none, http.MethodPost, "/api/v1/auth/reset-password", map[string]any{"token": token, "new_password": "a-long-enough-one"}},
	}
}

// AUTH_RATE_LIMIT_PER_MINUTE=0 turns every one of these budgets off (DESIGN,
// "Credential throttling"): more requests than the default of 10 a minute, none
// refused, nothing counted.
func TestAddressBudgets_LimitZeroTurnsThemAllOff(t *testing.T) {
	for _, tc := range addressBudgetCases() {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := tc.harness(t, 0)
			defer cleanup()
			next := tc.gate(t, h)
			for i := range 12 {
				res := h.doFrom(t, tc.method, tc.path, "[2001:db8:99:2::1]:1234", next(), tc.body)
				res.Body.Close()
				require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "request %d", i+1)
			}
			require.Empty(t, rateRows(t, h, "auth:"))
		})
	}
}

// TestAddressBudgets_CountAnIPv6ClientByIts64 pins that every per-address
// budget keys an IPv6 client on its /64: a second host in the same /64 shares
// the first host's count, and the next /64 is a new client. Each row uses its
// own /64, so the guest-submit key that two routes share is not a factor.
func TestAddressBudgets_CountAnIPv6ClientByIts64(t *testing.T) {
	cases := addressBudgetCases()
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := tc.harness(t, 1)
			defer cleanup()
			next := tc.gate(t, h)
			base := fmt.Sprintf("2001:db8:%x:2", 0x10+i)
			first := h.doFrom(t, tc.method, tc.path, fmt.Sprintf("[%s::1]:1234", base), next(), tc.body)
			first.Body.Close()
			require.NotEqual(t, http.StatusTooManyRequests, first.StatusCode, "the first request is within budget")

			second := h.doFrom(t, tc.method, tc.path, fmt.Sprintf("[%s:ffff::9]:1", base), next(), tc.body)
			defer second.Body.Close()
			require.Equal(t, http.StatusTooManyRequests, second.StatusCode, "a second host in the /64 shares its budget")
			require.Equal(t, "rate_limited", rateLimitedCode(t, second))

			third := h.doFrom(t, tc.method, tc.path, fmt.Sprintf("[2001:db8:%x:3::1]:1", 0x10+i), next(), tc.body)
			defer third.Body.Close()
			require.NotEqual(t, http.StatusTooManyRequests, third.StatusCode, "the next /64 is another client")

			rows := rateRows(t, h, "auth:"+tc.key+":")
			require.Contains(t, rows, fmt.Sprintf("auth:%s:%s::/64", tc.key, base), "rows: %v", rows)
			for k := range rows {
				require.NotContains(t, k, base+"::1", "no key holds a full address: %s", k)
				require.NotContains(t, k, base+":ffff::9", "no key holds a full address: %s", k)
			}
		})
	}
}

// rateLimitedCode is the error code of a JSON error body.
func rateLimitedCode(t *testing.T, res *http.Response) string {
	t.Helper()
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return out.Error.Code
}
