package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// accessSites are the doors that ask Access: the gate, the reply door, the
// signed-in upload door (WP-20), MCP's ticket resolve and the replay of a create
// by its Idempotency-Key (a replay answers only while the caller may still open
// the ticket, as the gate would). They read the viewer's persona, so a copy
// reaches them.
var accessSites = []string{"requireTicketAccess", "AddReply", "handleUploadAttachment", "resolveTicket", "replayCreate"}

// pureSites ask CanView, which says only whether the viewer is the requester,
// in scope, or admin. They stay pure on purpose (M3): a copy must not link to
// the ticket it is copied on, or read history, through them.
var pureSites = []string{
	"CreateFollowUp", "StillEntitled", "TicketView", "addThread",
	"handleAddFollower", "handleAddLink",
	"handleListStatusHistory", "handleRemoveLink",
	// canViewLinkEnd: the other ticket of a link, or a follow-up's original, for
	// the links list and the audit feed.
	"canViewLinkEnd",
	// ccDeps: the copy's audit flag cc_outside_scope, which records whether a
	// staff account copied on a ticket is outside its scope. It gates nothing.
	"ccDeps",
}

// TestAccess_CallSitesAreNamed reads the non-test source of the server and MCP
// packages and checks every call that decides whether a viewer may see a ticket
// is one of the named sites. A new site is a decision: it must be added here.
func TestAccess_CallSitesAreNamed(t *testing.T) {
	access, pure := ticketVisibilitySites(t, ".", "../mcp")
	slices.Sort(access)
	slices.Sort(pure)
	wantAccess := slices.Clone(accessSites)
	slices.Sort(wantAccess)
	wantPure := slices.Clone(pureSites)
	slices.Sort(wantPure)

	require.Equal(t, wantAccess, access, "the sites that ask Access")
	require.Equal(t, wantPure, pure, "the sites that stay pure CanView")
}

// ticketVisibilitySites returns the enclosing functions of every call to
// Access, and of every call to CanView or the canViewTicket helpers.
func ticketVisibilitySites(t *testing.T, dirs ...string) (access, pure []string) {
	t.Helper()
	fset := token.NewFileSet()
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		require.NoError(t, err)
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			require.NoError(t, err)
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				// The helpers are the definition of the pure check, not a site of it.
				if fn.Name.Name == "canViewTicket" || fn.Name.Name == "canViewTicketID" {
					continue
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					switch calleeName(call.Fun) {
					case "Access":
						access = append(access, fn.Name.Name)
					case "CanView", "canViewTicket", "canViewTicketID":
						pure = append(pure, fn.Name.Name)
					}
					return true
				})
			}
		}
	}
	return dedupe(access), dedupe(pure)
}

func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		return f.Sel.Name
	case *ast.Ident:
		return f.Name
	}
	return ""
}

func dedupe(in []string) []string {
	slices.Sort(in)
	return slices.Compact(in)
}
