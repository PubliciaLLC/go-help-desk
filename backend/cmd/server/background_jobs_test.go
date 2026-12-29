package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRun_StartsEveryBackgroundJob holds the lines of run() that start the
// background work. Each job's own code has its tests; without this one, deleting
// the line that starts it, or putting it behind a setting, failed nothing.
//
// It reads main.go because the shortest of these timers is a minute and the
// longest a day. A new job goes in the table.
func TestRun_StartsEveryBackgroundJob(t *testing.T) {
	jobs := []struct {
		job string
		// call is the method or function that does the work, as main.go names it.
		call string
		// every is the timer in the same goroutine; "" for a job that keeps its own.
		every string
	}{
		{"notification outbox", "outboxWorker.Run", ""},
		{"release check", "updatecheck.New().Run", ""},
		{"reply search index", "replyindex.New().Run", ""},
		{"SSO refresh", "srv.RefreshSSO", "time.Hour"},
		{"expired guest links", "ticketSvc.SweepExpiredGuestTokens", "time.Hour"},
		{"idempotency keys", "ticketSvc.SweepExpiredIdempotencyKeys", "time.Hour"},
		{"expired sessions", "sessionStore.DeleteExpired", "time.Hour"},
		{"SLA sweep", "slaSweeper.SweepBreaches", "slaSweepInterval"},
		{"auto-close", "autoCloseTick", "5 * time.Minute"},
		{"rate-limit counters", "rateLimitStore.DeleteExpired", "5 * time.Minute"},
		{"connection clean-up", "runConnectionCleanup", ""},
		{"audit retention", "runAuditRetention", ""},
	}

	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	require.NoError(t, err)
	i := slices.IndexFunc(file.Decls, func(d ast.Decl) bool {
		fd, ok := d.(*ast.FuncDecl)
		return ok && fd.Recv == nil && fd.Name.Name == "run"
	})
	require.GreaterOrEqual(t, i, 0, "main.go has no run()")

	// Only the statements of run() itself: a go statement inside an if is a job
	// that some setting can keep from starting. Whether a job has anything to do
	// is decided on each tick, so that a setting needs no restart.
	type started struct {
		names []string // everything the goroutine names outside an if's branches
		every string
	}
	var goroutines []started
	for _, st := range file.Decls[i].(*ast.FuncDecl).Body.List {
		g, ok := st.(*ast.GoStmt)
		if !ok {
			continue
		}
		var s started
		ast.Inspect(g.Call, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.IfStmt:
				// `if n, err := sweep(ctx); err != nil` runs the sweep; what is
				// inside the braces runs only sometimes.
				if x.Init != nil {
					ast.Inspect(x.Init, func(n ast.Node) bool {
						if e, ok := n.(ast.Expr); ok {
							s.names = append(s.names, nameOf(e))
						}
						return true
					})
				}
				return false
			case *ast.CallExpr:
				if nameOf(x.Fun) == "time.NewTicker" {
					s.every = nameOf(x.Args[0])
				}
			}
			if e, ok := n.(ast.Expr); ok {
				s.names = append(s.names, nameOf(e))
			}
			return true
		})
		goroutines = append(goroutines, s)
	}

	for _, j := range jobs {
		t.Run(j.job, func(t *testing.T) {
			var in []started
			for _, g := range goroutines {
				if slices.Contains(g.names, j.call) {
					in = append(in, g)
				}
			}
			require.Len(t, in, 1, "run() must start %s once, and not behind an if", j.call)
			require.Equal(t, j.every, in[0].every, "how often %s runs", j.call)
		})
	}
}

// nameOf writes the small expressions the table uses as main.go has them, with a
// call's arguments left out: updatecheck.New().Run, 5 * time.Minute. "" for
// anything else.
func nameOf(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.BasicLit:
		return x.Value
	case *ast.SelectorExpr:
		return nameOf(x.X) + "." + x.Sel.Name
	case *ast.CallExpr:
		return nameOf(x.Fun) + "()"
	case *ast.BinaryExpr:
		return nameOf(x.X) + " " + x.Op.String() + " " + nameOf(x.Y)
	}
	return ""
}
