package database_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// #682: a migration test that runs a down step against a real table, on the
// shared test database, takes an ACCESS EXCLUSIVE lock on a table every other
// package's tests also read. It then waits for them, and they for it, until the
// go test timeout. Such a test has to run on a database of its own
// (testutil.NewIsolatedDB) or on temporary copies of the tables (CREATE TEMP
// TABLE, as beginIsolated067 does).
//
// This guard finds the next one by reading the _test.go files in this package.
// A Test function is refused when, directly or through a helper it calls, it
//
//   - opens the shared database (it mentions testutil.NewDB),
//   - runs a down step (a ".down.sql" path, or a constant that holds one), and
//   - does not make temporary tables (a "CREATE TEMP TABLE" string).
//
// It is a text-level check, not a proof: it does not follow a function passed as
// a value other than testutil.NewDB, and it cannot tell a migration that is
// only DML from one that is DDL, which is what migrationIsolationExceptions is
// for. It catches the mistake that was made five times: copying an earlier
// migration test and keeping its NewDB.

// migrationIsolationExceptions lists tests that run a down step on the shared
// database and are safe, with the reason. An entry that is no longer needed
// fails the guard, so the list cannot go stale.
var migrationIsolationExceptions = map[string]string{
	"TestMigration072_KeyCleanup": "its up and down are data-only (DELETE and UPDATE), so they take row locks, never a table lock",
}

type fnFacts struct {
	test                                         bool
	refsShared, refsIsolated, refsTemp, refsDown bool
	calls                                        []string
}

// unsafeMigrationTests returns the names of the tests in the given Go sources
// (file name to text) that break the rule above, sorted.
func unsafeMigrationTests(t *testing.T, sources map[string]string) []string {
	t.Helper()
	fset := token.NewFileSet()
	consts := map[string]string{} // package-level string constants
	var decls []*ast.FuncDecl
	for name, src := range sources {
		file, err := parser.ParseFile(fset, name, src, 0)
		require.NoError(t, err, name)
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				if d.Tok != token.CONST {
					continue
				}
				for _, spec := range d.Specs {
					vs := spec.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if i < len(vs.Values) {
							if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
								if v, err := strconv.Unquote(lit.Value); err == nil {
									consts[n.Name] = v
								}
							}
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil && d.Body != nil {
					decls = append(decls, d)
				}
			}
		}
	}

	facts := map[string]*fnFacts{}
	for _, d := range decls {
		f := &fnFacts{test: strings.HasPrefix(d.Name.Name, "Test")}
		ast.Inspect(d.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && x.Name == "testutil" {
					switch n.Sel.Name {
					case "NewDB":
						f.refsShared = true
					case "NewIsolatedDB":
						f.refsIsolated = true
					}
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING {
					if v, err := strconv.Unquote(n.Value); err == nil {
						if strings.Contains(v, "CREATE TEMP TABLE") {
							f.refsTemp = true
						}
						if strings.HasSuffix(v, ".down.sql") {
							f.refsDown = true
						}
					}
				}
			case *ast.CallExpr:
				if id, ok := n.Fun.(*ast.Ident); ok {
					f.calls = append(f.calls, id.Name)
				}
			case *ast.Ident:
				if v, ok := consts[n.Name]; ok && strings.HasSuffix(v, ".down.sql") {
					f.refsDown = true
				}
			}
			return true
		})
		facts[d.Name.Name] = f
	}

	// Shared, temp and down reach a function through the helpers it calls.
	shared, temp, down := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for name, f := range facts {
		shared[name], temp[name], down[name] = f.refsShared, f.refsTemp, f.refsDown
	}
	for changed := true; changed; {
		changed = false
		for name, f := range facts {
			for _, c := range f.calls {
				if _, known := facts[c]; !known {
					continue
				}
				for _, m := range []map[string]bool{shared, temp, down} {
					if m[c] && !m[name] {
						m[name] = true
						changed = true
					}
				}
			}
		}
	}

	var bad []string
	for name, f := range facts {
		if f.test && shared[name] && down[name] && !temp[name] && !f.refsIsolated {
			bad = append(bad, name)
		}
	}
	sort.Strings(bad)
	return bad
}

func TestMigrationTests_RunningADownStepOnRealTablesNeedAnIsolatedDatabase(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	require.NoError(t, err)
	require.NotEmpty(t, files, "the guard reads this package's test files")
	sources := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		sources[f] = string(b)
	}

	var unexplained []string
	flagged := map[string]bool{}
	for _, name := range unsafeMigrationTests(t, sources) {
		flagged[name] = true
		if _, ok := migrationIsolationExceptions[name]; !ok {
			unexplained = append(unexplained, name)
		}
	}
	require.Empty(t, unexplained, "these run a down step on the shared test database without temporary tables; "+
		"use testutil.NewIsolatedDB (see TestMigration057_EmailTemplateOverrides) or CREATE TEMP TABLE copies (see beginIsolated067)")
	for name := range migrationIsolationExceptions {
		require.True(t, flagged[name], "%s is listed in migrationIsolationExceptions but the guard no longer flags it: remove the entry", name)
	}
}

// The guard has to catch what it exists to catch, and not refuse what is safe.
func TestMigrationIsolationGuard_Detection(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "shared database and a down file, directly",
			src: `package x
func TestA(t *testing.T) {
	db, c := testutil.NewDB(t)
	execMigrationFile(t, ctx, tx, "migrations/000001_a.down.sql", nil)
}`,
			want: []string{"TestA"},
		},
		{
			name: "the down file is a constant",
			src: `package x
const aDown = "migrations/000001_a.down.sql"
func TestA(t *testing.T) {
	db, c := testutil.NewDB(t)
	execMigrationFile(t, ctx, tx, aDown, nil)
}`,
			want: []string{"TestA"},
		},
		{
			name: "the shared database is opened by a helper",
			src: `package x
func fixture(t *testing.T) { testutil.NewDB(t) }
func TestA(t *testing.T) {
	fixture(t)
	execMigrationFile(t, ctx, tx, "migrations/000001_a.down.sql", nil)
}`,
			want: []string{"TestA"},
		},
		{
			name: "the down step is run by a helper",
			src: `package x
func rollback(t *testing.T) { execMigrationFile(t, ctx, tx, "migrations/000001_a.down.sql", nil) }
func TestA(t *testing.T) {
	testutil.NewDB(t)
	rollback(t)
}`,
			want: []string{"TestA"},
		},
		{
			name: "a database of its own is safe",
			src: `package x
func TestA(t *testing.T) {
	testutil.NewIsolatedDB(t)
	execMigrationFile(t, ctx, tx, "migrations/000001_a.down.sql", nil)
}`,
		},
		{
			name: "temporary copies of the tables are safe, directly or through a helper",
			src: `package x
func begin(t *testing.T) { tx.Exec("CREATE TEMP TABLE tickets (id int)") }
func TestA(t *testing.T) {
	testutil.NewDB(t)
	begin(t)
	execMigrationFile(t, ctx, tx, "migrations/000001_a.down.sql", nil)
}
func TestB(t *testing.T) {
	testutil.NewDB(t)
	tx.Exec("CREATE TEMP TABLE users (id int)")
	execMigrationFile(t, ctx, tx, "migrations/000002_b.down.sql", nil)
}`,
		},
		{
			name: "an up step on the shared database is not this guard's business",
			src: `package x
func TestA(t *testing.T) {
	testutil.NewDB(t)
	execMigrationFile(t, ctx, tx, "migrations/000001_a.up.sql", nil)
}`,
		},
		{
			name: "a helper that is not a test is never reported by name",
			src: `package x
func helper(t *testing.T) {
	testutil.NewDB(t)
	execMigrationFile(t, ctx, tx, "migrations/000001_a.down.sql", nil)
}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, unsafeMigrationTests(t, map[string]string{"x_test.go": tc.src}))
		})
	}
}
