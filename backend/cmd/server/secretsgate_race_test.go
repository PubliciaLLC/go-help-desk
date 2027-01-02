package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// sealSettingErr is sealSetting without t, for a hook that runs off the test's
// goroutine.
func sealSettingErr(db *sql.DB, key *atrest.Key, value string) error {
	text, err := json.Marshal(value)
	if err != nil {
		return err
	}
	sealed, err := key.Seal("settings/"+admin.KeyOIDCClientSecret, string(text))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(sealed)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, admin.KeyOIDCClientSecret, string(raw))
	return err
}

type gateResult struct {
	gate *secretsGate
	err  error
}

// startGate runs openSecrets in a goroutine and returns its result channel.
func startGate(ctx context.Context, dsn string, port int, key *atrest.Key, o gateOpts) <-chan gateResult {
	cfg := &config.Config{DatabaseURL: dsn, BaseURL: "http://127.0.0.1", HTTPPort: port, SessionSecret: gateSecretB}
	done := make(chan gateResult, 1)
	go func() {
		g, err := openSecrets(ctx, cfg, key, o)
		done <- gateResult{g, err}
	}()
	return done
}

// TestStart_OpenRaceReturnsToMaintenance: the verdict said Ready, and before the
// open another writer sealed a value under the old key. The open refuses, and the
// start goes back to waiting in maintenance instead of exiting. Once the state is
// fixed (adopt), the same start leaves.
func TestStart_OpenRaceReturnsToMaintenance(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	keyA, keyB := gateKey(t, gateSecretA), gateKey(t, gateSecretB)
	port := freePort(t)

	var logs lockedBuffer
	var raced atomic.Bool
	o := fastGate(slog.New(slog.NewJSONHandler(&logs, nil)))
	o.beforeOpen = func() {
		if !raced.CompareAndSwap(false, true) {
			return
		}
		if err := sealSettingErr(db, keyA, "client-secret"); err != nil {
			panic(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := startGate(ctx, dsn, port, keyB, o)

	waitForStatus(t, port, "/health", 503, 15*time.Second)
	select {
	case r := <-done:
		t.Fatalf("the start left maintenance on a refused open: %v", r.err)
	case <-time.After(300 * time.Millisecond):
	}
	require.True(t, raced.Load(), "the race was not staged")
	require.Contains(t, logs.String(), "no check row")

	_, err := atreststore.Adopt(context.Background(), db, keyB, true)
	require.NoError(t, err)
	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.NotNil(t, r.gate.front, "the start keeps its maintenance listener")
		r.gate.pool.Close()
		r.gate.front.srv.Close()
	case <-time.After(15 * time.Second):
		t.Fatal("the start did not leave maintenance after the adoption")
	}
}

// TestStart_TwoWaitingReplicasStartOnce: two replicas wait on the same database,
// the migration runs once, and both leave with the same report.
func TestStart_TwoWaitingReplicasStartOnce(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	keyA, keyB := gateKey(t, gateSecretA), gateKey(t, gateSecretB)
	_, err := atreststore.Open(context.Background(), db, keyA)
	require.NoError(t, err)
	sealSetting(t, db, keyA, "client-secret")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p1, p2 := freePort(t), freePort(t)
	d1 := startGate(ctx, dsn, p1, keyB, fastGate(slog.Default()))
	d2 := startGate(ctx, dsn, p2, keyB, fastGate(slog.Default()))
	waitForStatus(t, p1, "/health", 503, 15*time.Second)
	waitForStatus(t, p2, "/health", 503, 15*time.Second)

	_, err = atreststore.Rotate(context.Background(), db, keyA, keyB, true)
	require.NoError(t, err)

	for _, d := range []<-chan gateResult{d1, d2} {
		select {
		case r := <-d:
			require.NoError(t, r.err)
			require.Equal(t, keyB.ID(), r.gate.rep.KeyID)
			r.gate.pool.Close()
			r.gate.front.srv.Close()
		case <-time.After(15 * time.Second):
			t.Fatal("a waiting replica did not leave maintenance after the rotation")
		}
	}
}

// TestKeyWait_DamagedCanaryKeepsWaiting: a damaged check row is not Ready, so
// the wait holds. A wait that treated it as Ready would open and close the
// fenced pool on every poll.
func TestKeyWait_DamagedCanaryKeepsWaiting(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	keyB := gateKey(t, gateSecretB)
	_, err := atreststore.Open(context.Background(), db, keyB)
	require.NoError(t, err)
	damageCanary(t, db, gateKey(t, gateSecretA))

	w := keyWait{db: db, key: keyB, poll: 20 * time.Millisecond, remind: time.Hour, log: slog.Default()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- w.untilReady(ctx, atreststore.WaitDamaged, atreststore.Detail{CurrentKeyID: keyB.ID(), CheckRow: true}, nil)
	}()
	select {
	case err := <-done:
		t.Fatalf("a damaged check row was taken as ready: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	require.ErrorIs(t, <-done, errStoppedWaiting)
}

// TestKeyWait_BackoffDoublesToTheCapAndResets: the delay between tries of a
// failing database read starts at base, doubles to the cap, and returns to base
// after a success.
func TestKeyWait_BackoffDoublesToTheCapAndResets(t *testing.T) {
	b := &backoff{base: 5 * time.Second, max: 60 * time.Second}
	var got []time.Duration
	for i := 0; i < 6; i++ {
		got = append(got, b.fail())
	}
	require.Equal(t, []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second,
		40 * time.Second, 60 * time.Second, 60 * time.Second}, got)
	b.reset()
	require.Equal(t, 5*time.Second, b.fail(), "a success restarts the sequence")
}

// TestKeyWait_DBOutageLogsClassNotDialText: a database that refuses the
// connection is logged with the error class only. The driver's text names the
// host, port, user and database, and none of that reaches the log.
func TestKeyWait_DBOutageLogsClassNotDialText(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://outage_user:x@127.0.0.1:1/outage_db?sslmode=disable&connect_timeout=1")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	var logs lockedBuffer
	w := keyWait{db: db, key: gateKey(t, gateSecretB), poll: 20 * time.Millisecond, remind: time.Hour,
		log: slog.New(slog.NewJSONHandler(&logs, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- w.untilReady(ctx, atreststore.WaitRotation, atreststore.Detail{CheckRow: true}, nil)
	}()
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), `"error_class"`) }, 10*time.Second, 10*time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, errStoppedWaiting)
	out := logs.String()
	require.Contains(t, out, `"retry_in"`)
	for _, leak := range []string{"outage_user", "outage_db", "127.0.0.1", "127.0.0.1:1"} {
		require.NotContains(t, out, leak)
	}
}

// TestErrClass_NamesTheKindAndTheSQLSTATE: a plain failure is named by its type,
// a server error by its SQLSTATE, and neither carries the message text.
func TestErrClass_NamesTheKindAndTheSQLSTATE(t *testing.T) {
	pg := &pgconn.PgError{Code: "57P01", Message: "terminating connection due to administrator command host=secret-host"}
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"deadline", context.DeadlineExceeded, "timeout"},
		{"canceled", context.Canceled, "canceled"},
		{"server error", fmt.Errorf("reading: %w", pg), "sqlstate=57P01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := errClass(tc.err)
			require.Contains(t, got, tc.want)
			require.NotContains(t, got, "secret-host")
		})
	}
}

// TestKeyWait_BackoffIsWiredIntoThePoll: the poll loop waits for the delay the
// backoff returns. Driven by a fake clock against a failing database: the first
// wait is the poll interval, then the failures double to the cap. A poll loop
// that ignored the backoff would wait the poll interval every time.
func TestKeyWait_BackoffIsWiredIntoThePoll(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://outage_user:x@127.0.0.1:1/outage_db?sslmode=disable&connect_timeout=1")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var waits []time.Duration
	w := keyWait{db: db, key: gateKey(t, gateSecretB), poll: 5 * time.Second, remind: time.Hour,
		log: slog.Default(),
		after: func(d time.Duration) <-chan time.Time {
			mu.Lock()
			waits = append(waits, d)
			n := len(waits)
			mu.Unlock()
			if n == 8 {
				cancel()
			}
			ch := make(chan time.Time, 1)
			ch <- time.Now()
			return ch
		}}
	err = w.untilReady(ctx, atreststore.WaitRotation, atreststore.Detail{CheckRow: true}, nil)
	require.ErrorIs(t, err, errStoppedWaiting)
	mu.Lock()
	defer mu.Unlock()
	require.GreaterOrEqual(t, len(waits), 8)
	require.Equal(t, []time.Duration{
		5 * time.Second, // the first wait is the poll interval
		5 * time.Second, // the first failure waits the base
		10 * time.Second,
		20 * time.Second,
		40 * time.Second,
		60 * time.Second,
		60 * time.Second,
	}, waits[:7])
}

// TestKeyWait_ReadTimeoutBoundsAHungDatabase: a database that accepts the
// connection and never answers is given up on within the read bound.
func TestKeyWait_ReadTimeoutBoundsAHungDatabase(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
		}
	}()
	db, err := sql.Open("pgx", fmt.Sprintf("postgres://u@%s/db?sslmode=disable", ln.Addr().String()))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	w := keyWait{db: db, key: gateKey(t, gateSecretB), poll: time.Second, remind: time.Hour,
		log: slog.Default(), timeout: 300 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	start := time.Now()
	_, _, err = w.read(ctx)
	elapsed := time.Since(start)
	require.Error(t, err)
	require.Less(t, elapsed, 2*time.Second, "the read did not time out within its bound")
}

// TestSecretsGate_StaleNodeAfterRotationIsWarned: after a rotation from A to B, a
// node that still holds A waits. Its log names the mistake first, then the
// rotation, and warns that adopt-secrets-key discards every value that does not
// open under its key, so it must not run from that node.
func TestSecretsGate_StaleNodeAfterRotationIsWarned(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	keyA, keyB := gateKey(t, gateSecretA), gateKey(t, gateSecretB)
	_, err := atreststore.Open(context.Background(), db, keyA)
	require.NoError(t, err)
	sealSetting(t, db, keyA, "client-secret")
	_, err = atreststore.Rotate(context.Background(), db, keyA, keyB, true)
	require.NoError(t, err)

	var logs lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	port := freePort(t)
	done := startGate(ctx, dsn, port, keyA, fastGate(slog.New(slog.NewJSONHandler(&logs, nil))))
	waitForStatus(t, port, "/health", 503, 15*time.Second)

	out := logs.String()
	require.Contains(t, out, keyB.ID(), "the stored key id is named")
	require.Contains(t, out, "out of date")
	first := strings.Index(out, "If SESSION_SECRET was changed by mistake, set it back and restart")
	rotate := strings.Index(out, "rotate-secrets --confirm")
	adopt := strings.Index(out, "adopt-secrets-key")
	require.True(t, first >= 0 && first < rotate && rotate < adopt, "the safety line must come first")

	cancel()
	require.ErrorIs(t, (<-done).err, errStoppedWaiting)
}

// TestServerAppName_IsWhatTheRealPoolSends: the fence matches the name the
// application pool connects under, so the constant and the connection agree.
func TestServerAppName_IsWhatTheRealPoolSends(t *testing.T) {
	dsn := startDSN(t)
	keyB := gateKey(t, gateSecretB)
	cfg := &config.Config{DatabaseURL: dsn, BaseURL: "http://127.0.0.1", HTTPPort: freePort(t), SessionSecret: gateSecretB}
	g, err := openSecrets(context.Background(), cfg, keyB, fastGate(slog.Default()))
	require.NoError(t, err)
	defer g.pool.Close()
	var name string
	require.NoError(t, g.pool.QueryRow(context.Background(),
		`SELECT application_name FROM pg_stat_activity WHERE pid = pg_backend_pid()`).Scan(&name))
	require.Equal(t, atreststore.ServerAppName, name)
}

// TestStart_UnsealBetweenVerdictAndOpenWaits: the verdict said Ready under the
// start's key, and before the open `unseal-secrets` wrote the values back as
// plaintext and left the unseal marker. The open refuses and the start waits
// instead of sealing the plaintext again. Adoption releases it.
func TestStart_UnsealBetweenVerdictAndOpenWaits(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	keyA := gateKey(t, gateSecretA)
	_, err := atreststore.Open(context.Background(), db, keyA)
	require.NoError(t, err)
	sealSetting(t, db, keyA, "client-secret")
	port := freePort(t)

	var logs lockedBuffer
	var raced atomic.Bool
	o := fastGate(slog.New(slog.NewJSONHandler(&logs, nil)))
	o.beforeOpen = func() {
		if !raced.CompareAndSwap(false, true) {
			return
		}
		if _, err := atreststore.Unseal(context.Background(), db, keyA, true); err != nil {
			panic(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := startGate(ctx, dsn, port, keyA, o)

	waitForStatus(t, port, "/health", 503, 15*time.Second)
	select {
	case r := <-done:
		t.Fatalf("the start left maintenance on an unsealed database: %v", r.err)
	case <-time.After(300 * time.Millisecond):
	}
	require.True(t, raced.Load(), "the race was not staged")
	require.Contains(t, logs.String(), "unsealed for a rollback")
	var stored string
	require.NoError(t, db.QueryRow(`SELECT value #>> '{}' FROM settings WHERE key = 'oidc_client_secret'`).Scan(&stored))
	require.Equal(t, "client-secret", stored, "the plaintext was sealed again")

	_, err = atreststore.Adopt(context.Background(), db, keyA, true)
	require.NoError(t, err)
	select {
	case r := <-done:
		require.NoError(t, r.err)
		r.gate.pool.Close()
		r.gate.front.srv.Close()
	case <-time.After(15 * time.Second):
		t.Fatal("the start did not leave maintenance after the adoption")
	}
}
