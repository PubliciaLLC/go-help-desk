package main

import (
	"context"
	"database/sql"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
)

// TestRun_StaysUpInMaintenanceThenServesAfterRotate is the whole start: it does
// not exit while its secrets wait, the site answers maintenance on the port, and
// once the migration runs it serves normally on the same port, with no restart.
func TestRun_StaysUpInMaintenanceThenServesAfterRotate(t *testing.T) {
	runMaintenanceScenario(t, func(t *testing.T, dsn string) {
		db := openSQL(t, dsn)
		_, err := atreststore.Rotate(context.Background(), db, gateKey(t, gateSecretA), gateKey(t, gateSecretB), true)
		require.NoError(t, err)
	})
}

// TestRun_StaysUpInMaintenanceThenServesAfterAdopt is the same start, released
// by adopt-secrets-key instead of a rotation.
func TestRun_StaysUpInMaintenanceThenServesAfterAdopt(t *testing.T) {
	runMaintenanceScenario(t, func(t *testing.T, dsn string) {
		db := openSQL(t, dsn)
		_, err := atreststore.Adopt(context.Background(), db, gateKey(t, gateSecretB), true)
		require.NoError(t, err)
	})
}

// runMaintenanceScenario starts run with secrets sealed under A and SESSION_SECRET
// B, checks the maintenance answers, runs migrate while the process waits, and
// checks that the same process serves normally afterwards.
func runMaintenanceScenario(t *testing.T, migrate func(t *testing.T, dsn string)) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	_, err := atreststore.Open(context.Background(), db, gateKey(t, gateSecretA))
	require.NoError(t, err)
	sealSetting(t, db, gateKey(t, gateSecretA), "client-secret")

	port := freePort(t)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("BASE_URL", "http://127.0.0.1")
	t.Setenv("HTTP_PORT", strconv.Itoa(port))
	t.Setenv("SESSION_SECRET", gateSecretB)
	t.Setenv("ATTACHMENT_DIR", t.TempDir())

	// Before the start: the stored rows, by content. A start in maintenance must
	// change none of them.
	before := storedRows(t, db)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- run(ctx) }()

	waitForStatus(t, port, "/health", http.StatusServiceUnavailable, 60*time.Second)
	time.Sleep(time.Second) // let the start settle before it is measured

	// While waiting, the database shows exactly the maintenance connection, and
	// no connection under the running server's name.
	activity := connectionNames(t, db)
	require.Equal(t, 1, activity[atreststore.MaintenanceAppName], "waiting start connections: %v", activity)
	require.Zero(t, activity[atreststore.ServerAppName], "waiting start connections: %v", activity)
	require.Equal(t, before, storedRows(t, db), "a start in maintenance wrote to the database")
	goroutinesAt1 := runtime.NumGoroutine()

	// The process does not exit in maintenance: it waits through two polls.
	select {
	case err := <-errCh:
		t.Fatalf("run returned while the secrets were sealed under another key: %v", err)
	case <-time.After(2*keyPollEvery + time.Second):
	}
	require.LessOrEqual(t, runtime.NumGoroutine(), goroutinesAt1+goroutineTolerance,
		"goroutines grew while waiting across two polls (tolerance %d)", goroutineTolerance)
	require.Equal(t, before, storedRows(t, db), "a poll in maintenance wrote to the database")
	require.Equal(t, 1, connectionNames(t, db)[atreststore.MaintenanceAppName])

	// Maintenance answers every route the way the maintenance package says.
	code, body := getStatus(t, port, "/api/v1/site")
	require.Equal(t, http.StatusServiceUnavailable, code)
	require.Contains(t, body, `"code":"maintenance"`)
	code, body = getStatus(t, port, "/")
	require.Equal(t, http.StatusServiceUnavailable, code)
	require.Contains(t, body, "<h1>Maintenance in progress</h1>")
	require.NotContains(t, body, "client-secret")

	migrate(t, dsn)
	require.NotEqual(t, before, storedRows(t, db), "the migration changed nothing")

	waitForStatus(t, port, "/health", http.StatusOK, 60*time.Second)
	code, body = getStatus(t, port, "/api/v1/site")
	require.Equal(t, http.StatusOK, code, body)

	cancel()
	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(60 * time.Second):
		t.Fatal("run did not stop after the context was cancelled")
	}
}

// TestRun_NothingStartsBeforeTheSecretsGate: while the secrets wait, the port
// answers maintenance and nothing else runs. Every goroutine, and every listener,
// that run starts comes after the call that opens the secrets gate.
func TestRun_NothingStartsBeforeTheSecretsGate(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	require.NoError(t, err)

	var run *ast.FuncDecl
	for _, d := range file.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "run" {
			run = fd
		}
	}
	require.NotNil(t, run, "main.go has no run function")

	gate := token.NoPos
	var starts []token.Pos
	ast.Inspect(run.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "openSecrets" && gate == token.NoPos {
				gate = x.Pos()
			}
			// The goroutines of the background jobs are in startWorkers.
			if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "startWorkers" {
				starts = append(starts, x.Pos())
			}
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "ListenAndServe" || sel.Sel.Name == "Serve") {
				starts = append(starts, x.Pos())
			}
		case *ast.GoStmt:
			starts = append(starts, x.Pos())
		}
		return true
	})
	require.NotEqual(t, token.NoPos, gate, "run does not open the secrets gate")
	require.NotEmpty(t, starts, "run starts nothing: the check is not looking at the right code")
	for _, p := range starts {
		require.Greater(t, int(p), int(gate), "%s starts before the secrets gate", fset.Position(p))
	}
}

// goroutineTolerance is how many goroutines may come and go across the polls
// (the test server's own connection handling) without the wait counted as growing.
const goroutineTolerance = 3

// storedRows is the content of every table a start could write, as text: row
// counts for the append-only tables, and a digest of the secret columns. It is
// compared before and after a start, so a write by the start shows as a change.
func storedRows(t *testing.T, db *sql.DB) string {
	t.Helper()
	var out string
	require.NoError(t, db.QueryRow(`SELECT
		(SELECT count(*) FROM audit_log)::text || '|' ||
		(SELECT count(*) FROM notification_outbox)::text || '|' ||
		(SELECT count(*) FROM webhook_deliveries)::text || '|' ||
		(SELECT count(*) FROM secret_key_check)::text || '|' ||
		md5(coalesce((SELECT string_agg(key || '=' || value::text, ',' ORDER BY key) FROM settings), '')) || '|' ||
		md5(coalesce((SELECT string_agg(id::text || '=' || secret, ',' ORDER BY id) FROM webhook_configs), '')) || '|' ||
		md5(coalesce((SELECT string_agg(id::text || '=' || mfa_secret, ',' ORDER BY id) FROM users), ''))`).Scan(&out))
	return out
}

// connectionNames counts the connections on this database by application name.
func connectionNames(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	rows, err := db.Query(`SELECT application_name, count(*) FROM pg_stat_activity
		WHERE datname = current_database() GROUP BY 1`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		require.NoError(t, rows.Scan(&name, &n))
		out[name] = n
	}
	require.NoError(t, rows.Err())
	return out
}

// TestRun_StopsCleanlyWhileWaiting: a stop while the secrets wait is a clean
// exit. run returns nil, which main turns into status 0.
func TestRun_StopsCleanlyWhileWaiting(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	_, err := atreststore.Open(context.Background(), db, gateKey(t, gateSecretA))
	require.NoError(t, err)
	sealSetting(t, db, gateKey(t, gateSecretA), "client-secret")

	port := freePort(t)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("BASE_URL", "http://127.0.0.1")
	t.Setenv("HTTP_PORT", strconv.Itoa(port))
	t.Setenv("SESSION_SECRET", gateSecretB)
	t.Setenv("ATTACHMENT_DIR", t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- run(ctx) }()
	waitForStatus(t, port, "/health", http.StatusServiceUnavailable, 60*time.Second)

	cancel()
	select {
	case err := <-errCh:
		require.NoError(t, err, "a stop while waiting is not a failure")
	case <-time.After(60 * time.Second):
		t.Fatal("run did not stop while waiting")
	}
}
