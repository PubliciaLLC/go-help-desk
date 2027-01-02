package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
)

// C-16: "no user yet" and the writes were separate steps, so two requests at
// the same moment both passed the test and made two administrators. Real
// commits on connections of their own: the rolled-back harness is one
// connection and cannot show a race.
func TestSetup_ConcurrentRequestsMakeOneAdmin(t *testing.T) {
	h, db, cleanup := newCommittedBareHarness(t)
	defer cleanup()

	// Widen the window between "no user yet" and the insert, so the race is
	// there to be lost every time rather than once in a while: without the lock
	// all ten requests pass the test inside it.
	for _, stmt := range []string{
		`CREATE FUNCTION slow_user_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(0.3); RETURN NEW; END $$`,
		`CREATE TRIGGER slow_user_insert BEFORE INSERT ON users FOR EACH ROW EXECUTE FUNCTION slow_user_insert()`,
	} {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}

	// The requests are built here, on the test goroutine: require off it would
	// FailNow the wrong goroutine. The goroutines only serve.
	const n = 10
	reqs := make([]*http.Request, n)
	for i := range reqs {
		body, err := json.Marshal(map[string]any{
			"email": fmt.Sprintf("admin%d@example.com", i), "display_name": "Admin",
			"password": "correct-horse-battery", "category": fmt.Sprintf("Cat %d", i),
		})
		require.NoError(t, err)
		reqs[i] = httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewReader(body))
		reqs[i].Header.Set("Content-Type", "application/json")
	}
	statuses := make([]int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, reqs[i])
			statuses[i] = rr.Code
		}(i)
	}
	close(start)
	wg.Wait()

	created, conflicts := 0, 0
	for _, s := range statuses {
		switch s {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflicts++
		}
	}
	require.Equal(t, 1, created, "statuses: %v", statuses)
	require.Equal(t, n-1, conflicts, "statuses: %v", statuses)

	var users, admins, cats int
	require.NoError(t, db.QueryRow(`SELECT count(*), count(*) FILTER (WHERE role = 'admin') FROM users`).Scan(&users, &admins))
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM categories`).Scan(&cats))
	require.Equal(t, 1, users)
	require.Equal(t, 1, admins)
	require.Equal(t, 1, cats, "one category: the loser's must not be left behind")
}

func setupReqBody(extra map[string]any) map[string]any {
	b := map[string]any{"email": "admin@example.com", "display_name": "Admin", "password": "correct-horse-battery"}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func setupError(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	var e struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	_ = json.NewDecoder(res.Body).Decode(&e)
	return e.Error.Code
}

const testSetupToken = "setup-token-0123456789"

func TestSetup_TokenRequiredWhenConfigured(t *testing.T) {
	h, cleanup := newBareHarnessCfg(t, func(c *config.Config) { c.SetupToken = testSetupToken })
	defer cleanup()

	t.Run("status says so", func(t *testing.T) {
		res := h.doUnauth(t, http.MethodGet, "/api/v1/setup/status", nil)
		defer res.Body.Close()
		var st map[string]bool
		require.NoError(t, json.NewDecoder(res.Body).Decode(&st))
		require.Equal(t, map[string]bool{"needed": true, "token_required": true}, st)
	})
	for name, extra := range map[string]map[string]any{
		"missing":   nil,
		"wrong":     {"setup_token": "not-the-token"},
		"empty":     {"setup_token": ""},
		"a prefix":  {"setup_token": testSetupToken[:10]},
		"too long":  {"setup_token": testSetupToken + "x"},
		"different": {"setup_token": "SETUP-TOKEN-0123456789"},
	} {
		t.Run(name+" is 403", func(t *testing.T) {
			res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", setupReqBody(extra))
			require.Equal(t, http.StatusForbidden, res.StatusCode)
			require.Equal(t, "setup_token_invalid", setupError(t, res))
		})
	}
	t.Run("a refused token created nothing", func(t *testing.T) {
		res := h.doUnauth(t, http.MethodGet, "/api/v1/setup/status", nil)
		defer res.Body.Close()
		var st map[string]bool
		require.NoError(t, json.NewDecoder(res.Body).Decode(&st))
		require.True(t, st["needed"])
	})
	t.Run("the right token sets up", func(t *testing.T) {
		res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", setupReqBody(map[string]any{"setup_token": testSetupToken}))
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
	})
}

func TestSetup_TokenMessageNamesTheSetting(t *testing.T) {
	h, cleanup := newBareHarnessCfg(t, func(c *config.Config) { c.SetupToken = testSetupToken })
	defer cleanup()
	res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", setupReqBody(nil))
	defer res.Body.Close()
	var e struct {
		Error struct{ Message string } `json:"error"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&e))
	require.Equal(t, "the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with", e.Error.Message)
}

// Unset, setup is as it was: no token asked for, and a token sent is a
// declared field, not an unknown one.
func TestSetup_TokenUnsetChangesNothing(t *testing.T) {
	h, cleanup := newBareHarness(t)
	defer cleanup()

	res := h.doUnauth(t, http.MethodGet, "/api/v1/setup/status", nil)
	var st map[string]bool
	require.NoError(t, json.NewDecoder(res.Body).Decode(&st))
	res.Body.Close()
	require.Equal(t, map[string]bool{"needed": true, "token_required": false}, st)

	res = h.doUnauth(t, http.MethodPost, "/api/v1/setup", setupReqBody(map[string]any{"setup_token": "anything"}))
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
}

// The 409 comes first: once an instance is set up, nobody is told whether a
// token is wanted by being refused for lacking one.
func TestSetup_TokenIsCheckedAfterThe409(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) { c.SetupToken = testSetupToken })
	defer cleanup()

	res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", setupReqBody(map[string]any{"setup_token": "wrong"}))
	require.Equal(t, http.StatusConflict, res.StatusCode)
	require.Equal(t, "already_configured", setupError(t, res))
}

// Setup follows the same origin rule as every other route.
func TestSetup_FollowsTheOriginRule(t *testing.T) {
	const own = "https://help.example.com"
	h, cleanup := newBareHarnessCfg(t, func(c *config.Config) { c.BaseURL = own })
	defer cleanup()
	raw, err := json.Marshal(setupReqBody(nil))
	require.NoError(t, err)
	post := func(origin string) *http.Response {
		return h.send(newReq(http.MethodPost, "/api/v1/setup", string(raw),
			map[string]string{"Content-Type": "application/json", "Origin": origin}))
	}

	res := post("https://other.example")
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	require.Equal(t, "origin_not_allowed", setupError(t, res))
	require.True(t, setupNeeded(t, h), "a refused request set nothing up")

	res = post(own)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
}
