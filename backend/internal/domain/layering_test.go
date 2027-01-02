// Package domain_test holds the layering guard for internal/domain.
//
// .claude/CLAUDE.md, "Project layout": internal/domain is the heart of the system and must not
// import database, server or any infrastructure package; dependencies point inward. This test
// parses every non-test Go file under internal/domain and fails when one imports a package of
// this module that lives outside internal/domain, or the Postgres driver (github.com/jackc):
// a store turns a driver error into a domain error. Other third-party packages are a
// separate question. Test files are skipped, because some domain tests wire real stores.
package domain_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/publiciallc/go-help-desk/backend"

// outward reports whether path is a package of this module outside internal/domain, or
// the Postgres driver.
func outward(path string) bool {
	if strings.HasPrefix(path, "github.com/jackc/") {
		return true
	}
	return strings.HasPrefix(path, module+"/") &&
		!strings.HasPrefix(path, module+"/internal/domain/")
}

func TestLayering_Outward(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"context", false},
		{"github.com/google/uuid", false},
		{"github.com/jackc/pgx/v5/pgconn", true},
		{module + "/internal/domain/user", false},
		{module + "/internal/ratelimit", true},
		{module + "/internal/antivirus", true},
		{module + "/internal/database/userstore", true},
		{module + "/internal/dbgen", true},
		{module + "/internal/server", true},
		{module + "/internal/domainx", true},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			if got := outward(tc.path); got != tc.want {
				t.Errorf("outward(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestLayering_DomainImportsNothingOutward(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if outward(p) {
				t.Errorf("%s imports %s", filepath.ToSlash(path), p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
