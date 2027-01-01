package auditstore_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAudit_OnlySelfRoleChangeSetsActorRole: the stamp is the database's to
// write. Go code may set audit.Entry.ActorRole in one place only,
// database/userstore/userstore.go, where an administrator changing their own
// role has the role before the change to hand (owner decision Q3). This walks
// every non-test file under internal/ and fails on any other assignment or
// composite literal that sets the field. (The sqlc parameter struct has the
// same field name, but it is not audit.Entry, and the store passes it through.)
//
// auditstore.go is the second file allowed: it reads the stamp back into the
// entries it returns (entryOf), which is how the masked views see it. It never
// sends one to the database; Create's parameter comes from the caller's entry,
// which only userstore sets.
func TestAudit_OnlySelfRoleChangeSetsActorRole(t *testing.T) {
	allowed := map[string]bool{
		"database/userstore/userstore.go":   true,
		"database/auditstore/auditstore.go": true,
	}
	internal, err := filepath.Abs("../..")
	require.NoError(t, err)

	fset := token.NewFileSet()
	var offenders []string
	seenAllowed := false
	require.NoError(t, filepath.WalkDir(internal, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(internal, path)
		require.NoError(t, err)
		f, err := parser.ParseFile(fset, path, nil, 0)
		require.NoError(t, err, path)
		sets := func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CompositeLit:
				if isAuditEntryType(x.Type, f.Name.Name) && hasKey(x, "ActorRole") {
					return true
				}
			case *ast.AssignStmt:
				for _, lhs := range x.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "ActorRole" {
						return true
					}
				}
			}
			return false
		}
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			if sets(n) {
				found = true
			}
			return true
		})
		if found {
			if allowed[rel] {
				seenAllowed = true
			} else {
				offenders = append(offenders, rel)
			}
		}
		return nil
	}))
	require.Empty(t, offenders, "only userstore and auditstore may touch audit.Entry.ActorRole")
	require.True(t, seenAllowed, "userstore sets it for the self role change; if not, this guard tests nothing")
}

// isAuditEntryType is audit.Entry as written outside package audit, or Entry
// inside it.
func isAuditEntryType(t ast.Expr, pkg string) bool {
	switch x := t.(type) {
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		return ok && id.Name == "audit" && x.Sel.Name == "Entry"
	case *ast.Ident:
		return pkg == "audit" && x.Name == "Entry"
	}
	return false
}

func hasKey(lit *ast.CompositeLit, name string) bool {
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if id, ok := kv.Key.(*ast.Ident); ok && id.Name == name {
			return true
		}
	}
	return false
}
