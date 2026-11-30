package server_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// H3.10, WP-D3: a ticket or custom field handler refuses only malformed input.
// Who may do a thing is the capability table's, what a request may contain is
// the service's or the door's, and a handler that decides either itself is how
// REST and MCP drifted apart: the checks lived in the handlers, and MCP had its
// own copies.
//
// This reads the two files DESIGN's rule names and finds every sweepRefusal a
// function there writes itself: a call to Error(w, status, code, message), or a
// handleError of a sentinel the handler made up. Each must be in the list below,
// and each entry of the list must still be needed, so the list cannot grow
// unseen or go stale.

// sweepFiles are the files the rule covers.
var sweepFiles = []string{"handler_tickets.go", "handler_custom_fields.go"}

// sweepRefusal is one Error(w, status, ...) a function may write. message is the
// literal it says, or "*" for one that is not a literal (the domain's words).
type sweepRefusal struct{ status, message string }

// sweepAllowed is every sweepRefusal the sweepFiles files may write themselves, by function.
var sweepAllowed = map[string][]sweepRefusal{
	// The parse refusals: the request could not be read.
	"handleAddLink":             {{"StatusBadRequest", "resolve_as_duplicate can only be used with duplicate_of link type"}},
	"handleRemoveLink":          {{"StatusBadRequest", "invalid target ID"}, {"StatusBadRequest", "invalid link type"}},
	"handleUpdateFieldDef":      {{"StatusBadRequest", "invalid field def id"}},
	"handleReorderFieldDefs":    {{"StatusBadRequest", "field_def_ids is required: a list of field ids"}},
	"handleFieldDefUsage":       {{"StatusBadRequest", "invalid field def id"}},
	"handleListFieldPlacements": {{"StatusBadRequest", "invalid field def id"}},
	"handleResolveFieldsForCTI": {{"StatusBadRequest", "category_id is required"}, {"StatusBadRequest", "invalid type_id"}, {"StatusBadRequest", "invalid item_id"}},
	"assignmentInURL":           {{"StatusBadRequest", "invalid assignment id"}},
	// The domain's refusals, written in the status its own kind names: the
	// decision was made by the domain, the helper only says it.
	"refusePaging":     {{"StatusBadRequest", "*"}},
	"writeFilterError": {{"StatusBadRequest", "*"}, {"StatusForbidden", "*"}},
	// The credential is not a person: a fact about the caller's credential, not a
	// decision about the request.
	"requireUserIdentity": {{"StatusForbidden", "*"}},
	// Not there is a fact about the world, not a sweepRefusal.
	"handleFieldDefNotFound": {{"StatusNotFound", "not found"}},
}

// sweepSeen is one sweepRefusal a function writes.
type sweepSeen struct {
	fn string
	sweepRefusal
	line int
}

func sweepRefusals(t *testing.T) (found []sweepSeen, sentinels []sweepSeen) {
	t.Helper()
	fset := token.NewFileSet()
	for _, name := range sweepFiles {
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		require.NoError(t, err, name)
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				id, ok := call.Fun.(*ast.Ident)
				if !ok {
					return true
				}
				line := fset.Position(call.Pos()).Line
				switch id.Name {
				case "Error":
					if len(call.Args) < 4 {
						return true
					}
					r := sweepRefusal{status: sweepStatusOf(call.Args[1]), message: "*"}
					if lit, ok := call.Args[3].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						r.message, _ = strconv.Unquote(lit.Value)
					}
					found = append(found, sweepSeen{fd.Name.Name, r, line})
				case "handleError":
					// handleError(w, pkg.ErrSomething): a sweepRefusal the handler chose.
					if len(call.Args) == 2 {
						if sel, ok := call.Args[1].(*ast.SelectorExpr); ok && strings.HasPrefix(sel.Sel.Name, "Err") {
							sentinels = append(sentinels, sweepSeen{fd.Name.Name, sweepRefusal{"handleError", sel.Sel.Name}, line})
						}
					}
				}
				return true
			})
		}
	}
	return found, sentinels
}

func sweepStatusOf(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.BasicLit:
		return x.Value
	}
	return "?"
}

func TestHandlers_RefuseOnlyMalformedInput(t *testing.T) {
	found, sentinels := sweepRefusals(t)

	t.Run("every sweepRefusal a handler writes is on the list", func(t *testing.T) {
		for _, f := range found {
			ok := false
			for _, a := range sweepAllowed[f.fn] {
				if a == f.sweepRefusal {
					ok = true
				}
			}
			require.True(t, ok, "%s writes %s %q (line %d): a handler refuses only input it cannot read. Who may do this is the capability table's (capability.Require), what the request may hold is the service's or the door's; if this is a parse sweepRefusal, add it to the list with its words",
				f.fn, f.status, f.message, f.line)
		}
	})

	t.Run("no handler hands handleError a sentinel of its own choosing", func(t *testing.T) {
		for _, s := range sentinels {
			require.Failf(t, "a sweepRefusal chosen in a handler", "%s hands handleError %s (line %d): the service or the capability table says no, not the handler", s.fn, s.message, s.line)
		}
	})

	t.Run("every entry of the list is still needed", func(t *testing.T) {
		have := map[string]map[sweepRefusal]bool{}
		for _, f := range found {
			if have[f.fn] == nil {
				have[f.fn] = map[sweepRefusal]bool{}
			}
			have[f.fn][f.sweepRefusal] = true
		}
		for fn, rs := range sweepAllowed {
			for _, r := range rs {
				require.True(t, have[fn][r], "%s no longer writes %s %q: take it off the list", fn, r.status, r.message)
			}
		}
	})
}

// The refusals the sweep moved are asked of what now owns them, not just absent
// from the handlers: each of these handlers still has to ask.
func TestHandlers_AskTheirOwners(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "handler_tickets.go", nil, 0)
	require.NoError(t, err)

	calls := map[string]map[string]bool{} // function -> "pkg.Name" or "Name" called
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		calls[fd.Name.Name] = map[string]bool{}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				switch f := x.Fun.(type) {
				case *ast.SelectorExpr:
					if p, ok := f.X.(*ast.Ident); ok {
						calls[fd.Name.Name][p.Name+"."+f.Sel.Name] = true
					}
					calls[fd.Name.Name]["."+f.Sel.Name] = true
				}
			case *ast.SelectorExpr:
				if p, ok := x.X.(*ast.Ident); ok {
					calls[fd.Name.Name][p.Name+"."+x.Sel.Name] = true
				}
			}
			return true
		})
	}
	for fn, want := range map[string][]string{
		"handleUpdateTicket": {".ValidatePatch"},
		"handleReopenTicket": {"capability.Require", "capability.TicketReopenClosed"},
		"handleCloseTicket":  {"capability.Require", "capability.TicketClose"},
		"handleListTickets":  {".ListTickets"},
	} {
		for _, c := range want {
			require.True(t, calls[fn][c], "%s must call %s", fn, c)
		}
	}
}
