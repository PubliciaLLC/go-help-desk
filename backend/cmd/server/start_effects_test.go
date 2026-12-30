package main

import (
	"bytes"
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestRun_StartEffects starts the real server and checks two things only run()
// decides, which a test server built by hand sets for itself: how long a sign-in
// lasts, and that SLA_ENABLED turns SLA tracking on.
func TestRun_StartEffects(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	port := freePort(t)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("BASE_URL", base)
	t.Setenv("HTTP_PORT", strconv.Itoa(port))
	t.Setenv("SESSION_SECRET", gateSecretA)
	t.Setenv("ATTACHMENT_DIR", t.TempDir())
	t.Setenv("SLA_ENABLED", "true")

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- run(ctx) }()
	// Before the database is dropped, whichever way the test ends.
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-errCh:
			require.NoError(t, err)
		case <-time.After(60 * time.Second):
			t.Error("run did not stop after the context was cancelled")
		}
	})
	waitForStatus(t, port, "/health", http.StatusOK, 60*time.Second)

	t.Run("a sign-in lasts seven days", func(t *testing.T) {
		post := func(path, body string) *http.Response {
			res, err := http.Post(base+path, "application/json", bytes.NewBufferString(body))
			require.NoError(t, err)
			t.Cleanup(func() { _ = res.Body.Close() })
			return res
		}
		require.Equal(t, http.StatusCreated, post("/api/v1/setup",
			`{"email":"admin@test.local","display_name":"Admin","password":"a-long-enough-password"}`).StatusCode)
		res := post("/api/v1/auth/local/login", `{"email":"admin@test.local","password":"a-long-enough-password"}`)
		require.Equal(t, http.StatusOK, res.StatusCode)

		const week = 7 * 24 * time.Hour
		require.NotEmpty(t, res.Cookies(), "the sign-in set no cookie")
		for _, c := range res.Cookies() {
			require.Equal(t, int(week.Seconds()), c.MaxAge, "the browser's half: cookie %s", c.Name)
		}
		var left float64
		require.NoError(t, db.QueryRow(
			`SELECT extract(epoch FROM max(expires_at) - now()) FROM sessions WHERE user_id IS NOT NULL`).Scan(&left))
		require.InDelta(t, week.Seconds(), left, 60, "the server's half: the stored session")
	})

	t.Run("SLA_ENABLED turns SLA tracking on", func(t *testing.T) {
		var on string
		require.NoError(t, db.QueryRow(`SELECT value::text FROM settings WHERE key = 'sla_enabled'`).Scan(&on))
		require.Equal(t, "true", on)
	})
}
