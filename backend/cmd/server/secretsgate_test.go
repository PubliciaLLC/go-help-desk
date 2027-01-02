package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil/dbenv"
)

const (
	// gateSecretA is the secret the stored values are sealed under.
	gateSecretA = "0123456789abcdef0123456789abcdef-first-session-secret"
	// gateSecretB is the secret the process starts with.
	gateSecretB = "fedcba9876543210fedcba9876543210-second-session-secret"
	// gateCanaryLocation is the location the check row's canary is sealed at
	// (atreststore canaryLocation).
	gateCanaryLocation = "secret_key_check/canary"
	gatePlain          = "ghd key check"
)

func gateKey(t *testing.T, secret string) *atrest.Key {
	t.Helper()
	k, err := atrest.DeriveKey(secret)
	require.NoError(t, err)
	return k
}

// startDSN returns a DSN to a database of the test's own, migrated and dropped
// at cleanup. A start in these tests commits, so it cannot share a database.
func startDSN(t *testing.T) string {
	t.Helper()
	dsn := dbenv.URL(t)
	name := "ghd_start_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")
	admin, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	_, err = admin.Exec("CREATE DATABASE " + name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)")
		_ = admin.Close()
	})
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + name
	own := u.String()
	_, err = database.MigrateReport(context.Background(), database.MigrateURL(own))
	require.NoError(t, err)
	return own
}

// openSQL returns a second handle on dsn, closed at cleanup.
func openSQL(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// sealSetting stores one write-only setting sealed under key, as adminstore
// writes it: the JSON text of the value is sealed, and the envelope is stored.
func sealSetting(t *testing.T, db *sql.DB, key *atrest.Key, value string) {
	t.Helper()
	text, err := json.Marshal(value)
	require.NoError(t, err)
	sealed, err := key.Seal("settings/"+admin.KeyOIDCClientSecret, string(text))
	require.NoError(t, err)
	raw, err := json.Marshal(sealed)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, admin.KeyOIDCClientSecret, string(raw))
	require.NoError(t, err)
}

// damageCanary replaces the check row's canary with one sealed under key.
func damageCanary(t *testing.T, db *sql.DB, key *atrest.Key) {
	t.Helper()
	canary, err := key.Seal(gateCanaryLocation, gatePlain)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE secret_key_check SET canary = $1`, canary)
	require.NoError(t, err)
}

// freePort returns a TCP port nothing listens on at the moment.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	require.NoError(t, ln.Close())
	return port
}

// lockedBuffer is a log sink that a goroutine may write while a test reads.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fastGate polls every 20 ms, so a test sees a change at once.
func fastGate(log *slog.Logger) gateOpts {
	return gateOpts{poll: 20 * time.Millisecond, remind: time.Hour, log: log}
}

// getStatus asks the port for path and returns the status and the body.
func getStatus(t *testing.T, port int, path string) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + path)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// responseDump is the status line, the headers and the body of one answer, as
// text, so a test can look for a value anywhere in what a client receives.
func responseDump(t *testing.T, port int, path string) string {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + path)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var b strings.Builder
	b.WriteString(resp.Status + "\n")
	for k, vs := range resp.Header {
		b.WriteString(k + ": " + strings.Join(vs, ", ") + "\n")
	}
	b.Write(body)
	return b.String()
}

// waitForStatus polls path until it answers want, or fails after d.
func waitForStatus(t *testing.T, port int, path string, want int, d time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		code, body := getStatus(t, port, path)
		if code == want {
			return body
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: want %d, last answer %d %s", path, want, code, body)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSecretsGate_GuardResults is the start's verdict over the stored states:
// a ready start opens at once, and each wait holds the port in maintenance with
// the fix the log names, which names no secret.
func TestSecretsGate_GuardResults(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, dsn string)
		wait    bool
		wantLog string // in the log while waiting
		noLog   string // must not appear in the log
	}{
		{
			name: "waiting: unsealed for a rollback, nothing sealed under any key",
			setup: func(t *testing.T, dsn string) {
				db := openSQL(t, dsn)
				_, err := atreststore.Open(context.Background(), db, gateKey(t, gateSecretA))
				require.NoError(t, err)
				sealSetting(t, db, gateKey(t, gateSecretA), "client-secret")
				_, err = atreststore.Unseal(context.Background(), db, gateKey(t, gateSecretA), true)
				require.NoError(t, err)
			},
			wait:    true,
			wantLog: "adopt-secrets-key",
			noLog:   "rotate-secrets",
		},
		{
			name:  "ready: fresh database",
			setup: func(t *testing.T, dsn string) {},
			wait:  false,
		},
		{
			name: "ready: check row under this key and the canary opens",
			setup: func(t *testing.T, dsn string) {
				_, err := atreststore.Open(context.Background(), openSQL(t, dsn), gateKey(t, gateSecretB))
				require.NoError(t, err)
			},
			wait: false,
		},
		{
			name: "waiting for rotation: stored values sealed under the old key",
			setup: func(t *testing.T, dsn string) {
				_, err := atreststore.Open(context.Background(), openSQL(t, dsn), gateKey(t, gateSecretA))
				require.NoError(t, err)
				sealSetting(t, openSQL(t, dsn), gateKey(t, gateSecretA), "client-secret")
			},
			wait:    true,
			wantLog: "rotate-secrets --confirm",
			noLog:   "client-secret",
		},
		{
			name: "lost key: values sealed under an old key and no check row",
			setup: func(t *testing.T, dsn string) {
				sealSetting(t, openSQL(t, dsn), gateKey(t, gateSecretA), "client-secret")
			},
			wait:    true,
			wantLog: "adopt-secrets-key",
			noLog:   "rotate-secrets",
		},
		{
			name: "damaged canary: check row under this key does not open",
			setup: func(t *testing.T, dsn string) {
				db := openSQL(t, dsn)
				_, err := atreststore.Open(context.Background(), db, gateKey(t, gateSecretB))
				require.NoError(t, err)
				damageCanary(t, db, gateKey(t, gateSecretA))
			},
			wait:    true,
			wantLog: "adopt-secrets-key",
			noLog:   "rotate-secrets",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := startDSN(t)
			tc.setup(t, dsn)
			key := gateKey(t, gateSecretB)
			var logs lockedBuffer
			port := freePort(t)
			cfg := &config.Config{DatabaseURL: dsn, BaseURL: "http://127.0.0.1", HTTPPort: port, SessionSecret: gateSecretB}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			type result struct {
				gate *secretsGate
				err  error
			}
			done := make(chan result, 1)
			go func() {
				g, err := openSecrets(ctx, cfg, key, fastGate(slog.New(slog.NewJSONHandler(&logs, nil))))
				done <- result{g, err}
			}()

			if !tc.wait {
				select {
				case r := <-done:
					require.NoError(t, r.err)
					require.Nil(t, r.gate.front, "a ready start never listens in maintenance")
					r.gate.pool.Close()
				case <-time.After(15 * time.Second):
					t.Fatal("a ready start did not finish")
				}
				return
			}

			body := waitForStatus(t, port, "/health", http.StatusServiceUnavailable, 15*time.Second)
			require.JSONEq(t, `{"status":"maintenance"}`, body)
			select {
			case r := <-done:
				t.Fatalf("the start returned while waiting: %v", r.err)
			case <-time.After(200 * time.Millisecond):
			}
			require.Contains(t, logs.String(), tc.wantLog)
			if tc.noLog != "" {
				require.NotContains(t, logs.String(), tc.noLog)
			}
			require.NotContains(t, logs.String(), gateSecretA)
			require.NotContains(t, logs.String(), gateSecretB)
			require.NotContains(t, body, gateSecretA)
			// Nothing a waiting start knows reaches an answer: no key id, in any header or body.
			for _, path := range []string{"/", "/health", "/api/v1/site", "/oauth/token"} {
				dump := responseDump(t, port, path)
				require.NotContains(t, dump, key.ID(), path)
				require.NotContains(t, dump, gateSecretA, path)
				require.NotContains(t, dump, gateSecretB, path)
				require.NotContains(t, dump, "stored_key_id", path)
			}

			cancel()
			r := <-done
			require.ErrorIs(t, r.err, errStoppedWaiting)
			require.Contains(t, logs.String(), "stopping while waiting for the secrets migration")
			require.NotContains(t, logs.String(), `"level":"ERROR","msg":"fatal"`)
		})
	}
}

// TestSecretsGate_LeavesWhenTheSecretsOpen: a waiting start leaves once the
// stored values open under its key, by a rotation or by an adoption, and it
// does so without restarting: the listener it returns is the one it had.
func TestSecretsGate_LeavesWhenTheSecretsOpen(t *testing.T) {
	cases := []struct {
		name     string
		migrate  func(t *testing.T, dsn string)
		wantKeyB bool
	}{
		{
			name: "after rotate-secrets",
			migrate: func(t *testing.T, dsn string) {
				db := openSQL(t, dsn)
				_, err := atreststore.Open(context.Background(), db, gateKey(t, gateSecretA))
				require.NoError(t, err)
				sealSetting(t, db, gateKey(t, gateSecretA), "client-secret")
				_, err = atreststore.Rotate(context.Background(), db, gateKey(t, gateSecretA), gateKey(t, gateSecretB), true)
				require.NoError(t, err)
			},
		},
		{
			name: "after adopt-secrets-key",
			migrate: func(t *testing.T, dsn string) {
				db := openSQL(t, dsn)
				_, err := atreststore.Open(context.Background(), db, gateKey(t, gateSecretA))
				require.NoError(t, err)
				sealSetting(t, db, gateKey(t, gateSecretA), "client-secret")
				_, err = atreststore.Adopt(context.Background(), db, gateKey(t, gateSecretB), true)
				require.NoError(t, err)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := startDSN(t)
			_, err := atreststore.Open(context.Background(), openSQL(t, dsn), gateKey(t, gateSecretA))
			require.NoError(t, err)
			sealSetting(t, openSQL(t, dsn), gateKey(t, gateSecretA), "client-secret")

			port := freePort(t)
			cfg := &config.Config{DatabaseURL: dsn, BaseURL: "http://127.0.0.1", HTTPPort: port, SessionSecret: gateSecretB}
			keyB := gateKey(t, gateSecretB)
			type result struct {
				gate *secretsGate
				err  error
			}
			done := make(chan result, 1)
			go func() {
				g, err := openSecrets(context.Background(), cfg, keyB, fastGate(slog.Default()))
				done <- result{g, err}
			}()
			waitForStatus(t, port, "/health", http.StatusServiceUnavailable, 15*time.Second)
			select {
			case r := <-done:
				t.Fatalf("the start returned before the secrets were migrated: %v", r.err)
			case <-time.After(100 * time.Millisecond):
			}

			tc.migrate(t, dsn)

			select {
			case r := <-done:
				require.NoError(t, r.err)
				require.NotNil(t, r.gate.front, "the start keeps the listener it opened in maintenance")
				require.Equal(t, keyB.ID(), r.gate.rep.KeyID)
				r.gate.pool.Close()
				r.gate.front.srv.Close()
			case <-time.After(15 * time.Second):
				t.Fatal("the start did not leave maintenance after the migration")
			}
		})
	}
}

// TestKeyWait_DBErrorKeepsWaiting: a database that is down while the start
// waits is logged and waited out. It is not a reason to exit.
func TestKeyWait_DBErrorKeepsWaiting(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	require.NoError(t, err)
	require.NoError(t, db.Close())

	var logs lockedBuffer
	w := keyWait{db: db, key: gateKey(t, gateSecretB), poll: 20 * time.Millisecond, remind: time.Hour,
		log: slog.New(slog.NewJSONHandler(&logs, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- w.untilReady(ctx, atreststore.WaitRotation, atreststore.Detail{StoredKeyID: "aaaaaaaaaaaaaaaa", CurrentKeyID: "bbbbbbbbbbbbbbbb", CheckRow: true}, nil)
	}()
	select {
	case err := <-done:
		t.Fatalf("the wait returned on a database error: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	require.Contains(t, logs.String(), `"level":"WARN"`)
	cancel()
	require.ErrorIs(t, <-done, errStoppedWaiting)
}

// TestKeyWait_LogsIdsAndCommandOnly: the log says which key ids differ and the
// command to run, and nothing that is a secret.
func TestKeyWait_LogsIdsAndCommandOnly(t *testing.T) {
	keyA, keyB := gateKey(t, gateSecretA), gateKey(t, gateSecretB)
	var logs lockedBuffer
	w := keyWait{db: nil, key: keyB, poll: time.Hour, remind: time.Hour,
		log: slog.New(slog.NewJSONHandler(&logs, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- w.untilReady(ctx, atreststore.WaitRotation,
			atreststore.Detail{StoredKeyID: keyA.ID(), CurrentKeyID: keyB.ID(), CheckRow: true}, nil)
	}()
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), "rotate-secrets") }, 5*time.Second, 10*time.Millisecond)
	cancel()
	<-done
	out := logs.String()
	require.Contains(t, out, keyA.ID())
	require.Contains(t, out, keyB.ID())
	require.Contains(t, out, "rotate-secrets --confirm")
	require.NotContains(t, out, gateSecretA)
	require.NotContains(t, out, gateSecretB)
}
