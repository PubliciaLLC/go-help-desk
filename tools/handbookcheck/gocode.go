package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"regexp"
	"strconv"
)

// goSymbols returns what a Go file declares: "Name" for funcs, types, consts and
// vars; "Recv.Name" for methods; "Type.Method" for interface methods; and
// "Type.Field" for named struct fields. Parsing is by go/parser, not text matching.
func goSymbols(filename string, src []byte) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	syms := map[string]bool{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				if rn := recvTypeName(d.Recv.List[0].Type); rn != "" {
					name = rn + "." + name
				}
			}
			syms[name] = true
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					syms[s.Name.Name] = true
					addMembers(syms, s.Name.Name, s.Type)
				case *ast.ValueSpec:
					for _, n := range s.Names {
						syms[n.Name] = true
					}
				}
			}
		}
	}
	return syms, nil
}

// addMembers records the methods of an interface type or the fields of a struct
// type as "Type.Member". Embedded members have no name and are skipped.
func addMembers(syms map[string]bool, typ string, t ast.Expr) {
	var list *ast.FieldList
	switch t := t.(type) {
	case *ast.InterfaceType:
		list = t.Methods
	case *ast.StructType:
		list = t.Fields
	}
	if list == nil {
		return
	}
	for _, f := range list.List {
		for _, n := range f.Names {
			syms[typ+"."+n.Name] = true
		}
	}
}

func recvTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvTypeName(t.X)
	case *ast.ParenExpr:
		return recvTypeName(t.X)
	case *ast.IndexExpr:
		return recvTypeName(t.X)
	case *ast.IndexListExpr:
		return recvTypeName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// envRef is an environment variable name a Go file reads, with its line.
type envRef struct {
	Name string
	Line int
}

// envVars returns the environment variables a Go file reads: the envconfig tag of
// every struct field, and the literal name given to os.Getenv or os.LookupEnv.
// Other string literals, such as constants that are never read, are not variables.
func envVars(filename string, src []byte) ([]envRef, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []envRef
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			if n.Tag == nil {
				return true
			}
			tag, err := strconv.Unquote(n.Tag.Value)
			if err != nil {
				return true
			}
			if name := reflect.StructTag(tag).Get("envconfig"); name != "" {
				out = append(out, envRef{Name: name, Line: fset.Position(n.Tag.Pos()).Line})
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") || len(n.Args) == 0 {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "os" {
				return true
			}
			if bl, ok := n.Args[0].(*ast.BasicLit); ok && bl.Kind == token.STRING {
				if v, err := strconv.Unquote(bl.Value); err == nil {
					out = append(out, envRef{Name: v, Line: fset.Position(bl.Pos()).Line})
				}
			}
		}
		return true
	})
	return out, nil
}

// tsHasSymbol reports whether a TypeScript or JavaScript source declares name:
// function, const, let, var, class, type, interface or enum, optionally exported
// or default. A use in the body, a comment or a string does not count.
func tsHasSymbol(src, name string) bool {
	re := regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:async\s+)?` +
		`(?:function\*?|const|let|var|class|type|interface|enum)\s+` + regexp.QuoteMeta(name) + `\b`)
	return re.MatchString(src)
}

var operationIDRe = regexp.MustCompile(`(?m)^\s*operationId:\s*["']?([A-Za-z0-9_]+)["']?\s*$`)

// hasOperationID reports whether an OpenAPI document declares the operationId.
func hasOperationID(src, id string) bool {
	for _, m := range operationIDRe.FindAllStringSubmatch(src, -1) {
		if m[1] == id {
			return true
		}
	}
	return false
}
