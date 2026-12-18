package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSecretsAtRest_StoresAreWiredWithTheKey holds the wiring the store tests
// cannot see: they build their stores with WithKey themselves. A store in
// main.go built without the key fails closed (writes are refused, sealed values
// read as unset), which is an outage rather than a leak, but it must not pass
// unnoticed. Each store that holds a secret is checked here.
func TestSecretsAtRest_StoresAreWiredWithTheKey(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	require.NoError(t, err)

	built := map[string]ast.Expr{}
	ast.Inspect(file, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return true
		}
		for i, lhs := range as.Lhs {
			if id, ok := lhs.(*ast.Ident); ok {
				built[id.Name] = as.Rhs[i]
			}
		}
		return true
	})

	for _, name := range []string{"uStore", "aStore", "authStore"} {
		e, ok := built[name]
		require.True(t, ok, "main.go does not build %s", name)
		call, ok := e.(*ast.CallExpr)
		require.True(t, ok, "%s is not built by a call", name)
		sel, ok := call.Fun.(*ast.SelectorExpr)
		require.True(t, ok && sel.Sel.Name == "WithKey", "%s must be built WithKey(atKey), not dropped", name)
		require.Len(t, call.Args, 1, "%s: WithKey takes the secrets key", name)
		arg, ok := call.Args[0].(*ast.Ident)
		require.True(t, ok && arg.Name == "atKey", "%s must be keyed with atKey, the key the start check opened", name)
	}
}
