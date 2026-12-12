package server_test

// A decision reads a setting with the reader that returns the error. The bare
// readers of admin.Service answer "off", "none" or the default for a read that
// failed, so a route that calls one would let a fault through. Only display
// code, and one guard that a fault makes stricter, may call them.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// quietReaders are the admin.Service readers that answer a failed read as off,
// none or the default. A decision reads the erroring twin (ReadSAMLEnabled,
// ReadAllowedEmailDomains, MFARequiredFor, PasskeyRequiredFor,
// ReadAPIKeyMaxLifetimeYears, ReadAttachmentScanAddress, ReadAttachmentScanPolicy).
var quietReaders = map[string]bool{
	"SAMLEnabled":            true,
	"AllowedEmailDomains":    true,
	"MFAEnabled":             true,
	"MFAEnforcedRoles":       true,
	"PasskeyRequiredRoles":   true,
	"APIKeyMaxLifetimeYears": true,
	"AttachmentScanAddress":  true,
	"AttachmentScanPolicy":   true,
}

// quietReadersMay are the functions allowed to call a quiet reader: display
// code, plus one guard a fault makes stricter (a failed read lists no role, so
// the guard runs and may refuse; it never admits).
var quietReadersMay = map[string]bool{
	"reauthMethods":            true,
	"samlRequiredNotLoaded":    true,
	"handleAuthProviders":      true,
	"handleSignupStatus":       true,
	"passkeyStatus":            true,
	"meView":                   true,
	"handleListMyAPIKeys":      true,
	"handleListAPIKeys":        true,
	"scanStatus":               true,
	"refusePasskeySelfLockout": true,
}

// quietCallsByFunc returns, for every function in the package's non-test files,
// the quiet readers it calls on adminSvc.
func quietCallsByFunc(t *testing.T) map[string][]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	calls := map[string][]string{}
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
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !quietReaders[sel.Sel.Name] {
					return true
				}
				if recv, ok := sel.X.(*ast.SelectorExpr); ok && recv.Sel.Name == "adminSvc" {
					calls[fd.Name.Name] = append(calls[fd.Name.Name], f+": adminSvc."+sel.Sel.Name)
				}
				return true
			})
		}
	}
	return calls
}

func TestQuietSettingReaders_DecideNothing(t *testing.T) {
	calls := quietCallsByFunc(t)
	var offenders []string
	for fn, where := range calls {
		if !quietReadersMay[fn] {
			offenders = append(offenders, fn+" calls "+strings.Join(where, ", "))
		}
	}
	require.Empty(t, offenders, "a decision must read the erroring reader (ReadSAMLEnabled, ReadAllowedEmailDomains, MFARequiredFor, PasskeyRequiredFor, ReadAPIKeyMaxLifetimeYears, ReadAttachmentScanAddress, ReadAttachmentScanPolicy); a display function may call a quiet one")

	// The allow-list must not rot: each entry still calls a quiet reader.
	for fn := range quietReadersMay {
		require.NotEmpty(t, calls[fn], "%s is on the allow-list but no longer calls a quiet reader: remove it", fn)
	}
}
