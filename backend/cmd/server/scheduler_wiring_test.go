package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot holds the wiring that
// TestAuditProvenance_SchedulerIsSystem cannot see: that helper proves
// schedulerContext stamps "system", not that startWorkers() (which run() calls;
// TestRun_StartsEveryBackgroundJob holds that) uses it. Reading main.go:
// the scheduler root is made once, from startWorkers()'s ctx, by schedulerContext, and
// no goroutine started after it touches ctx except to wait on it (ctx.Done,
// ctx.Err). A job started on ctx would write NULL provenance, and one started
// on a plain context.WithCancel(ctx) would lose "system" quietly.
func TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	require.NoError(t, err)

	var run *ast.FuncDecl
	for _, d := range file.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "startWorkers" {
			run = fd
		}
	}
	require.NotNil(t, run, "main.go has no startWorkers()")

	isIdent := func(e ast.Expr, name string) bool {
		id, ok := e.(*ast.Ident)
		return ok && id.Name == name
	}

	declares := func(fl *ast.FieldList, name string) bool {
		for _, f := range fl.List {
			for _, n := range f.Names {
				if n.Name == name {
					return true
				}
			}
		}
		return false
	}

	// The scheduler root: exactly one call to schedulerContext in the whole file,
	// inside run(), on run()'s own ctx.
	var roots []*ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && isIdent(c.Fun, "schedulerContext") {
			roots = append(roots, c)
		}
		return true
	})
	require.Len(t, roots, 1, "the scheduler root is made once")
	root := roots[0]
	require.True(t, root.Pos() >= run.Pos() && root.End() <= run.End(), "and inside startWorkers()")
	require.Len(t, root.Args, 1)
	require.True(t, isIdent(root.Args[0], "ctx"), "from startWorkers()'s ctx")

	// Every goroutine started after it uses ctx only to wait on it.
	jobs := 0
	ast.Inspect(run.Body, func(n ast.Node) bool {
		g, ok := n.(*ast.GoStmt)
		if !ok || g.Pos() < root.End() {
			return true
		}
		jobs++
		var parents []ast.Node
		ast.Inspect(g.Call, func(m ast.Node) bool {
			if m == nil {
				parents = parents[:len(parents)-1]
				return true
			}
			if fl, ok := m.(*ast.FuncLit); ok && declares(fl.Type.Params, "ctx") {
				return false // its own ctx parameter shadows startWorkers()'s
			}
			if id, ok := m.(*ast.Ident); ok && id.Name == "ctx" {
				waits := false
				if len(parents) > 0 {
					if sel, ok := parents[len(parents)-1].(*ast.SelectorExpr); ok && sel.X == m {
						waits = sel.Sel.Name == "Done" || sel.Sel.Name == "Err"
					}
				}
				if !waits {
					t.Errorf("main.go:%d: a goroutine started after the scheduler root uses ctx; give it the scheduler's context (sweepCtx)", fset.Position(id.Pos()).Line)
				}
			}
			parents = append(parents, m)
			return true
		})
		return false
	})
	require.Greater(t, jobs, 3, "the scan must see the scheduled jobs, or it proves nothing")
}
