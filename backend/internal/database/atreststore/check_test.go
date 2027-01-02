package atreststore

import (
	"context"
	"database/sql"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// TestCheck_VerdictTable pins what the read-only Check says for every stored
// state the start can meet, and that the writing Open agrees with it: a Ready
// verdict opens, and each wait verdict is refused with its sentinel.
func TestCheck_VerdictTable(t *testing.T) {
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)
	cases := []struct {
		name      string
		setup     func(t *testing.T, db *testutil.DB)
		want      Verdict
		wantStore string // Detail.StoredKeyID, when a wait is expected
		wantErr   error  // what Open refuses with, when a wait is expected
	}{
		{
			name:  "no check row and nothing sealed: fresh install",
			setup: func(t *testing.T, db *testutil.DB) {},
			want:  Ready,
		},
		{
			name: "no check row but a value sealed under another key",
			setup: func(t *testing.T, db *testutil.DB) {
				seedSealedSetting(t, db, keyB, "client-secret")
			},
			want:      WaitRotation,
			wantStore: keyB.ID(),
			wantErr:   ErrKeyMismatch,
		},
		{
			name: "check row under this key and the canary opens",
			setup: func(t *testing.T, db *testutil.DB) {
				_, err := Open(context.Background(), db.SQL, keyA)
				require.NoError(t, err)
			},
			want: Ready,
		},
		{
			name: "check row under this key and the canary is damaged",
			setup: func(t *testing.T, db *testutil.DB) {
				_, err := Open(context.Background(), db.SQL, keyA)
				require.NoError(t, err)
				// A canary sealed under another secret: well formed, and it does not open.
				wrong, err := mustKey(t, secretB).Seal(canaryLocation, canaryPlain)
				require.NoError(t, err)
				_, err = db.SQL.Exec(`UPDATE secret_key_check SET canary = $1`, wrong)
				require.NoError(t, err)
			},
			want:      WaitDamaged,
			wantStore: keyA.ID(),
			wantErr:   ErrCanaryDamaged,
		},
		{
			name: "check row under another key and nothing sealed under it: re-keys",
			setup: func(t *testing.T, db *testutil.DB) {
				_, err := Open(context.Background(), db.SQL, keyB)
				require.NoError(t, err)
			},
			want: Ready,
		},
		{
			name: "check row under another key and a value sealed under it",
			setup: func(t *testing.T, db *testutil.DB) {
				_, err := Open(context.Background(), db.SQL, keyB)
				require.NoError(t, err)
				seedSealedSetting(t, db, keyB, "client-secret")
			},
			want:      WaitRotation,
			wantStore: keyB.ID(),
			wantErr:   ErrKeyMismatch,
		},
		{
			name: "check row under this key with a value sealed under another: started and listed (ADR-0031)",
			setup: func(t *testing.T, db *testutil.DB) {
				_, err := Open(context.Background(), db.SQL, keyA)
				require.NoError(t, err)
				seedSealedSetting(t, db, keyB, "client-secret")
			},
			want: Ready,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			defer closeDB()
			ctx := context.Background()
			tc.setup(t, db)

			before := snapshot(t, db) + storedSecrets(t, db)
			got, detail, err := Check(ctx, db.SQL, keyA)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, before, snapshot(t, db)+storedSecrets(t, db), "Check writes nothing")
			if tc.want != Ready {
				require.Equal(t, tc.wantStore, detail.StoredKeyID)
			}
			require.Equal(t, keyA.ID(), detail.CurrentKeyID)

			// Open must agree with the verdict.
			_, openErr := Open(ctx, db.SQL, keyA)
			if tc.want == Ready {
				require.NoError(t, openErr)
				return
			}
			require.ErrorIs(t, openErr, tc.wantErr)
			require.Equal(t, before, snapshot(t, db)+storedSecrets(t, db), "a refused Open changes nothing")
		})
	}
}

// TestCheck_ReturnsDBErrors keeps a failed read a plain error, not a verdict:
// the caller decides whether a database that is down is a reason to wait.
func TestCheck_ReturnsDBErrors(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	require.NoError(t, db.SQL.Close())
	_, _, err := Check(context.Background(), db.SQL, mustKey(t, secretA))
	require.Error(t, err)
}

// TestFence_ServerAppNameIsTheFencedName holds the fence to the name every
// running server connects under: a connection named ServerAppName blocks a
// command, and the maintenance name does not.
func TestFence_ServerAppNameIsTheFencedName(t *testing.T) {
	require.Equal(t, "go-help-desk", ServerAppName)
	require.Equal(t, "go-help-desk-maintenance", MaintenanceAppName)
}

// TestFence_IgnoresMaintenanceConnection: a server waiting in maintenance holds
// one connection named MaintenanceAppName. The rotation still runs.
func TestFence_IgnoresMaintenanceConnection(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, keyA)
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")

	defer holdConnection(t, db.SQL, MaintenanceAppName)()

	rep, err := Rotate(ctx, db.SQL, keyA, keyB, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
}

// TestFence_StillBlocksRunningServer: a running server holds connections named
// ServerAppName, and the rotation refuses while one is open.
func TestFence_StillBlocksRunningServer(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA, keyB := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, keyA)
	require.NoError(t, err)

	defer holdConnection(t, db.SQL, ServerAppName)()

	_, err = Rotate(ctx, db.SQL, keyA, keyB, true)
	require.ErrorIs(t, err, ErrServerConnected)
}

// holdConnection keeps one connection named appName open, the way a server holds
// its connection. The returned release resets the name and returns the
// connection. The caller defers it after the database's own close, so it runs
// first: a pool close waits for connections still in use.
func holdConnection(t *testing.T, db *sql.DB, appName string) (release func()) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, "SET application_name = '"+appName+"'")
	require.NoError(t, err)
	return func() {
		_, _ = conn.ExecContext(ctx, "SET application_name = 'go-help-desk-test'")
		_ = conn.Close()
	}
}

// TestCheck_DoesNotWaitOnAWriter: a writer holding the row of a stored secret
// does not stall the verdict. Check reads without row locks, so it answers at
// once while the writer's transaction is still open.
func TestCheck_DoesNotWaitOnAWriter(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA := mustKey(t, secretA)
	_, err := Open(ctx, db.SQL, keyA)
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")

	writer, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = writer.Rollback() }()
	_, err = writer.ExecContext(ctx, `UPDATE settings SET value = value WHERE key = 'oidc_client_secret'`)
	require.NoError(t, err)

	// Under keyB the check row names keyA, so the stored values are scanned; that
	// scan is what the lock probes.
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	v, _, err := Check(cctx, db.SQL, mustKey(t, secretB))
	require.NoError(t, err, "Check waited on the writer's row lock")
	require.Equal(t, WaitRotation, v, "values sealed under keyA are found from keyB")
}

// TestJudge_ReadOnlyLeavesWritersFree: the verdict runs inside a read-only
// transaction without error, and while that transaction is open a writer can
// still update the rows the verdict read.
func TestJudge_ReadOnlyLeavesWritersFree(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyA := mustKey(t, secretA)
	_, err := Open(ctx, db.SQL, keyA)
	require.NoError(t, err)
	seedSealedSetting(t, db, keyA, "client-secret")

	tx, err := db.SQL.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	// Under keyB the stored values are scanned (the row names keyA).
	j, err := judge(ctx, dbgen.New(tx), mustKey(t, secretB), allLocations(), false)
	require.NoError(t, err, "a read-only verdict must not take row locks")
	require.Equal(t, WaitRotation, j.verdict)

	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err = db.SQL.ExecContext(cctx, `UPDATE settings SET value = value WHERE key = 'oidc_client_secret'`)
	require.NoError(t, err, "a writer was blocked by the verdict's read")
}

// TestCheck_IsReadOnlyByConstruction holds the read-only shape of the verdict
// path: check.go opens its transaction read-only, and nothing on the path
// executes a write statement. A change that adds a write to Check fails here.
func TestCheck_IsReadOnlyByConstruction(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "check.go", nil, 0)
	require.NoError(t, err)

	var checkBody *ast.BlockStmt
	var readOnlyBegin, repeatable bool
	writeName := func(name string) bool {
		for _, p := range []string{"Exec", "Insert", "Set", "Rekey", "Record", "record", "Create", "Delete", "Update", "Write", "Seal", "Clear", "Discard", "Restore", "Commit"} {
			if strings.HasPrefix(name, p) {
				return true
			}
		}
		return false
	}
	for _, d := range file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		switch fd.Name.Name {
		case "Check":
			checkBody = fd.Body
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if ce, ok := n.(*ast.CallExpr); ok {
					name := ""
					switch f := ce.Fun.(type) {
					case *ast.SelectorExpr:
						name = f.Sel.Name
					case *ast.Ident:
						name = f.Name
					}
					if writeName(name) {
						t.Errorf("Check calls %s: the verdict path must not write", name)
					}
				}
				if cl, ok := n.(*ast.CompositeLit); ok && strings.Contains(typeString(cl.Type), "TxOptions") {
					for _, e := range cl.Elts {
						kv, ok := e.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						switch kv.Key.(*ast.Ident).Name {
						case "ReadOnly":
							if id, ok := kv.Value.(*ast.Ident); ok && id.Name == "true" {
								readOnlyBegin = true
							}
						case "Isolation":
							if sel, ok := kv.Value.(*ast.SelectorExpr); ok && sel.Sel.Name == "LevelRepeatableRead" {
								repeatable = true
							}
						}
					}
				}
				return true
			})
		case "judge", "canaryOpens":
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if ce, ok := n.(*ast.CallExpr); ok {
					name := ""
					switch f := ce.Fun.(type) {
					case *ast.SelectorExpr:
						name = f.Sel.Name
					case *ast.Ident:
						name = f.Name
					}
					if writeName(name) {
						t.Errorf("%s calls %s: the verdict path must not write", fd.Name.Name, name)
					}
				}
				return true
			})
		}
	}
	require.NotNil(t, checkBody, "check.go has no Check")
	require.True(t, readOnlyBegin, "Check must begin a transaction with ReadOnly: true")
	require.True(t, repeatable, "Check must use the repeatable-read isolation level")
}

// typeString renders a composite literal's type as written, for the AST check.
func typeString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.Ident:
		return x.Name
	case *ast.UnaryExpr:
		return typeString(x.X)
	}
	return ""
}
