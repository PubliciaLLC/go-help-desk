package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
)

type originRefusedEntry struct {
	Received string    `json:"received"`
	Kind     string    `json:"kind"`
	Count    int       `json:"count"`
	Last     time.Time `json:"last"`
}

func securityWarningsBody(t *testing.T, h *harness) []byte {
	t.Helper()
	res, body := adminSession(t, h).send(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))
	return body
}

// refuseOnce sends a request the origin guard refuses and returns the status.
func refuseOnce(t *testing.T, h *harness, headers map[string]string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/local/login", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Code
}

// An administrator who can still sign in from the right address sees that other
// origins cannot (B4): the guard's recent refusals, as data. What a stranger
// sends is not a finding, so the list carries what the guard kept (an origin it
// could parse, or a Sec-Fetch-Site value), says which kind it is so a page can
// word it as "received, not verified", and is capped.
func TestSecurityWarnings_OriginRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	t.Run("an empty list is an array", func(t *testing.T) {
		var got struct {
			OriginRefused []originRefusedEntry `json:"origin_refused"`
		}
		require.NoError(t, json.Unmarshal(securityWarningsBody(t, h), &got))
		require.NotNil(t, got.OriginRefused)
		require.Empty(t, got.OriginRefused)
	})

	start := time.Now()
	require.Equal(t, http.StatusForbidden, refuseOnce(t, h, map[string]string{"Origin": "http://helpdesk:8080"}))
	require.Equal(t, http.StatusForbidden, refuseOnce(t, h, map[string]string{"Origin": "http://helpdesk:8080"}))
	require.Equal(t, http.StatusForbidden, refuseOnce(t, h, map[string]string{"Sec-Fetch-Site": "cross-site"}))
	// Not an origin: the guard refuses it and does not remember it.
	require.Equal(t, http.StatusForbidden, refuseOnce(t, h, map[string]string{"Origin": `<img src=x onerror=alert(1)>`}))

	t.Run("what was refused, with its kind and count", func(t *testing.T) {
		var got struct {
			OriginRefused []originRefusedEntry `json:"origin_refused"`
		}
		body := securityWarningsBody(t, h)
		require.NoError(t, json.Unmarshal(body, &got))
		require.Len(t, got.OriginRefused, 2)
		// Last is when the guard last refused that origin: a real time between
		// the first refusal and now, not a zero value or one the client chose.
		for i, e := range got.OriginRefused {
			require.False(t, e.Last.IsZero(), "entry %d has no last", i)
			require.False(t, e.Last.Before(start.Add(-time.Second)), "entry %d: last %s is before the refusals began", i, e.Last)
			require.False(t, e.Last.After(time.Now().Add(time.Second)), "entry %d: last %s is in the future", i, e.Last)
			got.OriginRefused[i].Last = time.Time{}
		}
		require.Equal(t, []originRefusedEntry{
			{Received: "http://helpdesk:8080", Kind: "origin", Count: 2},
			{Received: "Sec-Fetch-Site: cross-site", Kind: "fetch_site", Count: 1},
		}, got.OriginRefused)
		require.NotContains(t, string(body), "onerror", "text that is not an origin is never repeated to an administrator")
	})

	t.Run("at most five", func(t *testing.T) {
		for i := 0; i < 9; i++ {
			require.Equal(t, http.StatusForbidden, refuseOnce(t, h, map[string]string{"Origin": fmt.Sprintf("http://other%d.example", i)}))
		}
		var got struct {
			OriginRefused []originRefusedEntry `json:"origin_refused"`
		}
		require.NoError(t, json.Unmarshal(securityWarningsBody(t, h), &got))
		require.Len(t, got.OriginRefused, 5)
	})
}

// What a stranger sends is shown to an administrator, so a character that only
// changes how the text around it is drawn must not reach the page: a
// right-to-left override makes "http://evil.example" read as another host, a
// zero-width space makes two origins look like one. Two layers hold it. The
// origin guard refuses to remember an Origin with a byte outside printable
// ASCII (canonicalOrigin), so such a refusal never becomes a list entry; and
// plainText, which every shown string passes through, drops the characters
// itself, which is what the webhook host (any URL a stored webhook has) relies
// on.
func TestSecurityWarnings_OriginRefusedIsPlainText(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	require.Equal(t, http.StatusForbidden, refuseOnce(t, h, map[string]string{"Origin": "http://ev\u202eil\u200b.example"}))
	id := uuid.New()
	require.NoError(t, h.authStore.CreateWebhook(ctx, authstore.WebhookConfig{
		ID: id, URL: "https://ev\u202eil\u200b.example/hook", Events: []string{"*"}, Secret: "short", Enabled: true, CreatedAt: time.Now(),
	}))

	body := securityWarningsBody(t, h)
	var got struct {
		OriginRefused []originRefusedEntry `json:"origin_refused"`
		Short         []struct {
			ID   uuid.UUID `json:"id"`
			Host string    `json:"host"`
		} `json:"webhook_short_secret"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	require.Empty(t, got.OriginRefused, "an origin with a format character is not remembered")
	require.Len(t, got.Short, 1, string(body))
	require.Equal(t, id, got.Short[0].ID)
	require.Equal(t, "evil.example", got.Short[0].Host)
	for _, r := range []string{"\u202e", "\u200b", `\u202e`, `\u200b`} {
		require.NotContains(t, string(body), r)
	}
}

// A hook whose stored secret is under 16 characters (runes, not bytes) is named
// so it gets rotated: a shorter secret stored before 1.3.0 keeps working, and
// nothing else says it is weak. Ids and hosts only: not the secret, not the
// rest of the URL.
func TestSecurityWarnings_ShortWebhookSecret(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	mk := func(url, secret string) uuid.UUID {
		id := uuid.New()
		require.NoError(t, h.authStore.CreateWebhook(ctx, authstore.WebhookConfig{
			ID: id, URL: url, Events: []string{"*"}, Secret: secret, Enabled: true, CreatedAt: time.Now(),
		}))
		return id
	}
	short := mk("https://user:pw@short.example.com:8443/path?token=abc123", "tooshort")
	shortMulti := mk("https://multi.example.com/hook", strings.Repeat("é", 15)) // 15 runes, 30 bytes
	mk("https://none.example.com/hook", "")
	mk("https://exact.example.com/hook", strings.Repeat("a", 16))
	mk("https://multi16.example.com/hook", strings.Repeat("é", 16)) // 16 runes, 32 bytes

	body := securityWarningsBody(t, h)
	var got struct {
		Short []struct {
			ID   uuid.UUID `json:"id"`
			Host string    `json:"host"`
		} `json:"webhook_short_secret"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	byID := map[uuid.UUID]string{}
	for _, w := range got.Short {
		byID[w.ID] = w.Host
	}
	require.Equal(t, map[uuid.UUID]string{short: "short.example.com:8443", shortMulti: "multi.example.com"}, byID)
	for _, leak := range []string{"tooshort", "abc123", "user:pw", "/path", "ééééé"} {
		require.NotContains(t, string(body), leak)
	}
}

func TestSecurityWarnings_NoShortWebhookSecretIsAnEmptyArray(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	var got struct {
		Short []json.RawMessage `json:"webhook_short_secret"`
	}
	require.NoError(t, json.Unmarshal(securityWarningsBody(t, h), &got))
	require.NotNil(t, got.Short)
	require.Empty(t, got.Short)
}
