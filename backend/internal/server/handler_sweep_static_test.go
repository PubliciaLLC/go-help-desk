package server_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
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
// sweepScan reads every function of the two files DESIGN's rule names and
// reports each way a function there could answer a refusal or decide by who is
// asking (sweepFinding). Every finding must be in sweepAllowed with the reason
// it is not a decision, and every entry must still be needed, so the list
// cannot grow unseen or go stale. The checker itself is tested on source
// written in the tests below: a detection nothing exercises is a detection that
// can be deleted unseen.

// sweepFiles are the files the rule covers.
var sweepFiles = []string{"handler_tickets.go", "handler_custom_fields.go"}

// The kinds of finding.
const (
	sweepError    = "error"    // Error(w, status, code, message): detail "Status|message", message "*" when not a literal
	sweepSentinel = "sentinel" // an Err* name inside what a handler hands handleError or Error: detail is the name
	sweepLiteral  = "literal"  // a capability.Refusal or ticket.FilterError built here: detail is the type
	sweepStatus   = "status"   // JSON(w, status), w.WriteHeader(status) or http.Error with an error status: detail "writer:status"
	sweepWho      = "who"      // user.Role*, viewer.<Kind> or .IsStaff() mentioned: detail is what
)

// sweepFinding is one thing a swept function does.
type sweepFinding struct{ fn, kind, detail string }

type sweepSeen struct {
	sweepFinding
	line int
}

// sweepAllowed is every finding the swept files may have, with why it is no
// decision about who may do what or what a request may hold.
var sweepAllowed = map[sweepFinding]string{
	// The parse refusals: the request could not be read.
	{"handleAddLink", sweepError, "StatusBadRequest|resolve_as_duplicate can only be used with duplicate_of link type"}: "a rule about the request's own words (a flag that only means something with one link type), not about who is asking",
	{"handleRemoveLink", sweepError, "StatusBadRequest|invalid target ID"}:                                              "a path value that is not an id",
	{"handleRemoveLink", sweepError, "StatusBadRequest|invalid link type"}:                                              "a path value that is not a link type",
	{"handleUpdateFieldDef", sweepError, "StatusBadRequest|invalid field def id"}:                                       "a path value that is not an id",
	{"handleReorderFieldDefs", sweepError, "StatusBadRequest|field_def_ids is required: a list of field ids"}:           "a body with no list",
	{"handleFieldDefUsage", sweepError, "StatusBadRequest|invalid field def id"}:                                        "a path value that is not an id",
	{"handleListFieldPlacements", sweepError, "StatusBadRequest|invalid field def id"}:                                  "a path value that is not an id",
	{"handleResolveFieldsForCTI", sweepError, "StatusBadRequest|category_id is required"}:                               "a query value that is missing",
	{"handleResolveFieldsForCTI", sweepError, "StatusBadRequest|invalid type_id"}:                                       "a query value that is not an id",
	{"handleResolveFieldsForCTI", sweepError, "StatusBadRequest|invalid item_id"}:                                       "a query value that is not an id",
	{"assignmentInURL", sweepError, "StatusBadRequest|invalid assignment id"}:                                           "a path value that is not an id",
	// The domain's refusals, written in the status its own kind names: the
	// decision was made by the domain, the helper only says it. Their words are
	// not literals, so each is tied to the functions that may call it
	// (sweepCalledBy) instead of a message.
	{"refusePaging", sweepError, "StatusBadRequest|*"}:       "pageParams's refusal of a limit or offset that is not a whole number in range, in its own words",
	{"writeFilterError", sweepError, "StatusBadRequest|*"}:   "ticket.FilterError of kind invalid: the filter's own refusal, said in the status its kind names",
	{"writeFilterError", sweepError, "StatusForbidden|*"}:    "ticket.FilterError of kind forbidden or missing scope: the door or the filter decided, this only says it",
	{"requireUserIdentity", sweepError, "StatusForbidden|*"}: "the credential is not a person: a fact about the credential, not a decision about the request",
	// Not there is a fact about the world, not a refusal.
	{"handleFieldDefNotFound", sweepError, "StatusNotFound|not found"}: "a lookup that found nothing",
	// A 404 for an id in the URL that belongs to another scope: where the thing is,
	// not who may see it.
	{"assignmentInURL", sweepSentinel, "ErrNotFound"}: "an assignment named in the URL that is not on this scope is a 404, as an unknown one is; not a role rule",
	// A display mask over what the caller is shown, not a refusal: it hides
	// who did something, and goes to the view helpers when they take the viewer.
	{"maskStatusHistory", sweepWho, "user.RoleUser"}:      "a display mask on a status history entry's actor, not an answer to a request",
	{"handleListTicketAudit", sweepWho, "user.RoleUser"}:  "hides the assignment entries from a requester's view of the audit trail: a display mask, not a refusal",
	{"handleListTicketAudit", sweepWho, "user.RoleAdmin"}: "picks whether the diff is shown: a display mask, the admin settings still decide",
	{"handleListTicketAudit", sweepWho, "user.RoleStaff"}: "picks whether the diff is shown: a display mask, the admin settings still decide",
}

// sweepCalledBy names, for each helper whose refusal has no literal words, every
// function that may call it. A helper that says whatever it was given is only as
// safe as what it is given.
var sweepCalledBy = map[string][]string{
	"refusePaging":        {"writeListError", "handleListAdminAudit", "handleListAllConnections"},
	"writeFilterError":    {"writeListError", "handleGetKPI"},
	"requireUserIdentity": {"handleUpdateTicket", "handleResolveTicket", "handleReopenTicket", "handleCloseTicket", "handleAddLink", "handleChangeRequester"},
}

// sweepScan reports what every function of one file does that the rule watches.
func sweepScan(fset *token.FileSet, file *ast.File) []sweepSeen {
	var found []sweepSeen
	add := func(fn string, n ast.Node, kind, detail string) {
		found = append(found, sweepSeen{sweepFinding{fn, kind, detail}, fset.Position(n.Pos()).Line})
	}
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		fn := fd.Name.Name
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				switch f := x.Fun.(type) {
				case *ast.Ident:
					switch f.Name {
					case "Error":
						if len(x.Args) < 4 {
							return true
						}
						msg := "*"
						if lit, ok := x.Args[3].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							msg, _ = strconv.Unquote(lit.Value)
						}
						add(fn, x, sweepError, sweepStatusOf(x.Args[1])+"|"+msg)
						for _, a := range x.Args[1:] {
							for _, name := range sweepSentinels(a) {
								add(fn, x, sweepSentinel, name)
							}
						}
					case "handleError":
						// handleError(w, <anything naming an Err*>): a refusal the
						// handler chose, however it is wrapped.
						if len(x.Args) >= 2 {
							for _, name := range sweepSentinels(x.Args[1]) {
								add(fn, x, sweepSentinel, name)
							}
						}
					case "JSON":
						if len(x.Args) >= 2 && sweepIsErrorStatus(x.Args[1]) {
							add(fn, x, sweepStatus, "JSON:"+sweepStatusOf(x.Args[1]))
						}
					}
				case *ast.SelectorExpr:
					switch {
					case f.Sel.Name == "WriteHeader" && len(x.Args) == 1 && sweepIsErrorStatus(x.Args[0]):
						add(fn, x, sweepStatus, "WriteHeader:"+sweepStatusOf(x.Args[0]))
					case sweepIsPkg(f.X, "http") && f.Sel.Name == "Error" && len(x.Args) == 3:
						add(fn, x, sweepStatus, "http.Error:"+sweepStatusOf(x.Args[2]))
					}
				}
			case *ast.CompositeLit:
				if sel, ok := x.Type.(*ast.SelectorExpr); ok {
					if (sweepIsPkg(sel.X, "capability") && sel.Sel.Name == "Refusal") ||
						(sweepIsPkg(sel.X, "ticket") && sel.Sel.Name == "FilterError") {
						add(fn, x, sweepLiteral, sel.X.(*ast.Ident).Name+"."+sel.Sel.Name)
					}
				}
			case *ast.SelectorExpr:
				switch {
				case sweepIsPkg(x.X, "user") && strings.HasPrefix(x.Sel.Name, "Role") && len(x.Sel.Name) > len("Role"):
					add(fn, x, sweepWho, "user."+x.Sel.Name)
				case sweepIsPkg(x.X, "viewer") && sweepViewerKinds[x.Sel.Name]:
					add(fn, x, sweepWho, "viewer."+x.Sel.Name)
				case x.Sel.Name == "IsStaff":
					add(fn, x, sweepWho, "IsStaff()")
				}
			}
			return true
		})
	}
	return found
}

// sweepViewerKinds are the viewer.Kind values.
var sweepViewerKinds = map[string]bool{"Anonymous": true, "Guest": true, "Requester": true, "Staff": true, "Admin": true}

func sweepIsPkg(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// sweepSentinels is every sentinel error name anywhere in e: a selector named
// Err* (ticket.ErrForbidden, wrapped in fmt.Errorf or not) or a package-local
// errX. A bare err is not one.
func sweepSentinels(e ast.Expr) []string {
	var names []string
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			// (Error and Errorf are the methods and fmt.Errorf, not sentinels.)
			if strings.HasPrefix(x.Sel.Name, "Err") && len(x.Sel.Name) > len("Err") && x.Sel.Name != "Error" && x.Sel.Name != "Errorf" {
				names = append(names, x.Sel.Name)
			}
		case *ast.Ident:
			if len(x.Name) > len("err") && strings.HasPrefix(x.Name, "err") && x.Name[3] >= 'A' && x.Name[3] <= 'Z' {
				names = append(names, x.Name)
			}
		}
		return true
	})
	return names
}

// sweepSuccess are the http.Status names of statuses that answer a request that
// worked. Any other status a handler writes by itself is a refusal or a fault,
// and a status that is not a constant could be either.
var sweepSuccess = map[string]bool{
	"StatusOK": true, "StatusCreated": true, "StatusAccepted": true, "StatusNoContent": true,
	"StatusPartialContent": true, "StatusMultiStatus": true,
	"StatusMovedPermanently": true, "StatusFound": true, "StatusSeeOther": true, "StatusNotModified": true,
	"StatusTemporaryRedirect": true, "StatusPermanentRedirect": true,
}

func sweepIsErrorStatus(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		return !(sweepIsPkg(x.X, "http") && sweepSuccess[x.Sel.Name])
	case *ast.BasicLit:
		n, err := strconv.Atoi(x.Value)
		return err != nil || n >= 400
	}
	return true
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

func sweepScanSource(t *testing.T, name, src string) []sweepSeen {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	require.NoError(t, err, name)
	return sweepScan(fset, file)
}

func sweepSweptFiles(t *testing.T) []sweepSeen {
	t.Helper()
	var found []sweepSeen
	for _, name := range sweepFiles {
		src, err := os.ReadFile(filepath.Join(".", name))
		require.NoError(t, err, name)
		found = append(found, sweepScanSource(t, name, string(src))...)
	}
	return found
}

// sweepCallSites is every function in the package's own (non-test) files that
// calls name, directly or as a method.
func sweepCallSites(t *testing.T, name string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	callers := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		require.NoError(t, err, f)
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					switch f := call.Fun.(type) {
					case *ast.Ident:
						if f.Name == name {
							callers[fd.Name.Name] = true
						}
					case *ast.SelectorExpr:
						if f.Sel.Name == name {
							callers[fd.Name.Name] = true
						}
					}
				}
				return true
			})
		}
	}
	return callers
}

func TestHandlers_RefuseOnlyMalformedInput(t *testing.T) {
	found := sweepSweptFiles(t)

	t.Run("every finding is on the list", func(t *testing.T) {
		for _, f := range found {
			_, ok := sweepAllowed[f.sweepFinding]
			require.True(t, ok, "%s: %s %q (line %d): a handler refuses only input it cannot read. Who may do this is the capability table's (capability.Require), what the request may hold is the service's or the door's, and a handler does not branch on who is asking; if this is not that, add it to sweepAllowed with the reason",
				f.fn, f.kind, f.detail, f.line)
		}
	})

	t.Run("every entry of the list is still needed", func(t *testing.T) {
		have := map[sweepFinding]bool{}
		for _, f := range found {
			have[f.sweepFinding] = true
		}
		for k := range sweepAllowed {
			require.True(t, have[k], "%s no longer has %s %q: take it off the list", k.fn, k.kind, k.detail)
		}
	})

	t.Run("every entry says why", func(t *testing.T) {
		for k, why := range sweepAllowed {
			require.NotEmpty(t, strings.TrimSpace(why), "%s %s %q has no reason", k.fn, k.kind, k.detail)
		}
	})

	t.Run("a refusal with no words of its own is tied to who may call it", func(t *testing.T) {
		for k := range sweepAllowed {
			if k.kind == sweepError && strings.HasSuffix(k.detail, "|*") {
				require.NotEmpty(t, sweepCalledBy[k.fn], "%s says whatever it was given: list the functions that may call it in sweepCalledBy", k.fn)
			}
		}
		for fn, want := range sweepCalledBy {
			got := sweepCallSites(t, fn)
			ok := map[string]bool{}
			for _, w := range want {
				ok[w] = true
				require.True(t, got[w], "%s no longer calls %s: take it off sweepCalledBy", w, fn)
			}
			for c := range got {
				require.True(t, ok[c], "%s calls %s, whose words are not its own: either add it to sweepCalledBy with a reason it is safe or let the domain say it", c, fn)
			}
		}
	})
}

// Each way a handler could decide for itself is found, and the clean control is
// not. These feed the checker source of their own, so a detection that stops
// working fails here and not only when somebody writes the case the swept files
// do not have today.
func TestSweepScan_FindsEachWayAHandlerCouldDecide(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []sweepFinding // nil: nothing to find
	}{
		{"a parse refusal is a finding the list must name", `Error(w, http.StatusBadRequest, "bad_request", "invalid id")`,
			[]sweepFinding{{"f", sweepError, "StatusBadRequest|invalid id"}}},
		{"a sentinel handed to handleError", `handleError(w, ticket.ErrForbidden)`,
			[]sweepFinding{{"f", sweepSentinel, "ErrForbidden"}}},
		{"a sentinel wrapped in fmt.Errorf", `handleError(w, fmt.Errorf("no: %w", ticket.ErrForbidden))`,
			[]sweepFinding{{"f", sweepSentinel, "ErrForbidden"}}},
		{"a package-local sentinel", `handleError(w, errNotYours)`,
			[]sweepFinding{{"f", sweepSentinel, "errNotYours"}}},
		{"a sentinel in the words of an Error call", `Error(w, http.StatusBadRequest, "bad_request", ticket.ErrValidation.Error())`,
			[]sweepFinding{{"f", sweepError, "StatusBadRequest|*"}, {"f", sweepSentinel, "ErrValidation"}}},
		{"a capability.Refusal built here", `r := capability.Refusal{Status: 403}; _ = r`,
			[]sweepFinding{{"f", sweepLiteral, "capability.Refusal"}}},
		{"a ticket.FilterError built here", `handleError(w, &ticket.FilterError{Kind: ticket.FilterForbidden})`,
			[]sweepFinding{{"f", sweepLiteral, "ticket.FilterError"}}},
		{"JSON with a 4xx status", `JSON(w, http.StatusForbidden, nil)`,
			[]sweepFinding{{"f", sweepStatus, "JSON:StatusForbidden"}}},
		{"JSON with a status that is not a constant", `JSON(w, code, nil)`,
			[]sweepFinding{{"f", sweepStatus, "JSON:?"}}},
		{"WriteHeader with a 4xx status", `w.WriteHeader(http.StatusConflict)`,
			[]sweepFinding{{"f", sweepStatus, "WriteHeader:StatusConflict"}}},
		{"WriteHeader with a literal 403", `w.WriteHeader(403)`,
			[]sweepFinding{{"f", sweepStatus, "WriteHeader:403"}}},
		{"http.Error", `http.Error(w, "no", http.StatusForbidden)`,
			[]sweepFinding{{"f", sweepStatus, "http.Error:StatusForbidden"}}},
		{"a comparison with a role", `if a.Role == user.RoleStaff { return }`,
			[]sweepFinding{{"f", sweepWho, "user.RoleStaff"}}},
		{"a switch on a role", `switch a.Role { case user.RoleAdmin: }`,
			[]sweepFinding{{"f", sweepWho, "user.RoleAdmin"}}},
		{"a comparison with a viewer kind", `if v.Kind != viewer.Requester { return }`,
			[]sweepFinding{{"f", sweepWho, "viewer.Requester"}}},
		{"IsStaff", `if v.IsStaff() { return }`,
			[]sweepFinding{{"f", sweepWho, "IsStaff()"}}},

		// The control: what a handler is meant to do raises nothing.
		{"success writers, the type of a role and a bare err are not findings", `
			var roles map[uuid.UUID]user.Role
			_ = roles
			if err != nil { handleError(w, err); return }
			JSON(w, http.StatusOK, nil)
			JSON(w, http.StatusCreated, nil)
			w.WriteHeader(http.StatusNoContent)
			var fe *ticket.FilterError
			_ = errors.As(err, &fe)`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "package server\nfunc f(w http.ResponseWriter, a *actor, v viewer.Viewer, err error, code int) {\n" + tc.body + "\n}\n"
			var got []sweepFinding
			for _, s := range sweepScanSource(t, "synthetic.go", src) {
				got = append(got, s.sweepFinding)
			}
			require.ElementsMatch(t, tc.want, got)
		})
	}

	// And a finding the list does not name is a failure of the real test: the
	// list is keyed by function, kind and detail, so a refusal moved to another
	// function does not ride on its old entry.
	t.Run("an entry belongs to the function that has it", func(t *testing.T) {
		_, ok := sweepAllowed[sweepFinding{"someOtherHandler", sweepSentinel, "ErrNotFound"}]
		require.False(t, ok)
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
