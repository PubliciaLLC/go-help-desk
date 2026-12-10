package server_test

// A decision on a guest or copy switch reads it with the read that returns the
// error (admin.Service.ReadGuestSwitches or ReadGuestSubmission). The bare
// helpers of admin.Service return "off" for a read that failed, so a route that
// calls one would answer a fault as "turned off" (F2). Only the display reads may
// use them: they decide nothing, and a 500 on GET /site would break the login page
// during a blip.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// bareSwitchHelpers are the admin.Service readers that treat a failed read as off.
var bareSwitchHelpers = map[string]bool{
	"TicketCCEnabled":            true,
	"TicketCCAttachmentsEnabled": true,
	"GuestCCEnabled":             true,
	"GuestSubmissionEnabled":     true,
	"GuestAttachmentsEnabled":    true,
	"GuestUploadsSwitch":         true,
}

// displayOnly are the functions allowed to read a bare helper: the display reads.
var displayOnly = map[string]bool{
	"handleGetSiteConfig": true,
	"emailStatus":         true,
}

func TestGuestSwitches_DecisionsUseTheErroringRead(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var offenders []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		require.NoError(t, err, f)
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil || displayOnly[fd.Name.Name] {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !bareSwitchHelpers[sel.Sel.Name] {
					return true
				}
				recv, ok := sel.X.(*ast.SelectorExpr)
				if ok && recv.Sel.Name == "adminSvc" {
					offenders = append(offenders, f+": "+fd.Name.Name+" calls adminSvc."+sel.Sel.Name)
				}
				return true
			})
		}
	}
	require.Empty(t, offenders, "decide with ReadGuestSwitches or ReadGuestSubmission, which return the read error")
}
