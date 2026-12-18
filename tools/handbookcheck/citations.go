package main

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// srcRef is the parsed argument of a (src: ...) or (test: ...) citation.
type srcRef struct {
	Path, Symbol, Title string
	Line                int
}

var lineSuffixRe = regexp.MustCompile(`^(.*):(\d+)$`)

// parseSrcArg accepts path#Symbol, path#"test title" and path:line.
func parseSrcArg(arg string) (srcRef, error) {
	var ref srcRef
	if i := strings.Index(arg, "#"); i >= 0 {
		ref.Path = strings.TrimSpace(arg[:i])
		sym := strings.TrimSpace(arg[i+1:])
		switch {
		case sym == "":
			return srcRef{}, fmt.Errorf("%q has an empty symbol after #", arg)
		case len(sym) >= 2 && sym[0] == '"' && sym[len(sym)-1] == '"':
			ref.Title = sym[1 : len(sym)-1]
		default:
			ref.Symbol = sym
		}
	} else if m := lineSuffixRe.FindStringSubmatch(arg); m != nil {
		ref.Path = m[1]
		n, err := strconv.Atoi(m[2])
		if err != nil || n < 1 {
			return srcRef{}, fmt.Errorf("%q has a bad line number", arg)
		}
		ref.Line = n
	} else {
		return srcRef{}, fmt.Errorf("%q needs #Symbol, #\"title\" or :line", arg)
	}
	if ref.Path == "" || strings.HasPrefix(ref.Path, "/") || hasDotDotSegment(ref.Path) {
		return srcRef{}, fmt.Errorf("%q must be a repo-relative path", arg)
	}
	return ref, nil
}

// hasDotDotSegment reports whether a path has a ".." segment. "a..b.go" is a legal name.
func hasDotDotSegment(p string) bool {
	for _, s := range strings.Split(p, "/") {
		if s == ".." {
			return true
		}
	}
	return false
}

// testRefProblem returns "" when a test citation names a test: a Go Test, Benchmark,
// Fuzz or Example function in a _test.go file, or a TypeScript or Playwright test
// cited by its title in a .test. or .spec. file or under e2e/.
func testRefProblem(ref srcRef) string {
	if ref.Line > 0 {
		return `tests are cited by #TestName or #"title", not by line`
	}
	p := ref.Path
	switch ext := strings.ToLower(path.Ext(p)); {
	case ext == ".go":
		if !strings.HasSuffix(p, "_test.go") {
			return "a Go test must be in a _test.go file"
		}
		if ref.Title != "" || !goTestName(ref.Symbol) {
			return fmt.Sprintf("%s is not a Test, Benchmark, Fuzz or Example function", ref.Symbol)
		}
	case codeExts[ext]:
		if !strings.Contains(p, ".test.") && !strings.Contains(p, ".spec.") && !strings.HasPrefix(p, "e2e/") && !strings.Contains(p, "/e2e/") {
			return "a TypeScript test must be in a .test. or .spec. file, or under e2e/"
		}
		if ref.Title == "" {
			return `TypeScript and Playwright tests are cited by #"title"`
		}
	default:
		return "a test citation must name a Go or TypeScript test file"
	}
	return ""
}

// goTestName reports whether name is a function name the go test tool runs: Test,
// Benchmark, Fuzz or Example, then nothing or a name that does not start lowercase.
func goTestName(name string) bool {
	for _, prefix := range []string{"Test", "Benchmark", "Fuzz", "Example"} {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rest := name[len(prefix):]
		if rest == "" || !unicode.IsLower(rune(rest[0])) {
			return true
		}
	}
	return false
}

// parseOpenAPITags reads the top-level tags list of an OpenAPI document.
func parseOpenAPITags(src string) []tagRef {
	var out []tagRef
	in := false
	for i, raw := range splitLines(src) {
		if strings.HasPrefix(raw, "tags:") {
			in = true
			continue
		}
		if in && raw != "" && raw[0] != ' ' && raw[0] != '-' {
			break
		}
		if !in {
			continue
		}
		t := strings.TrimSpace(raw)
		if !strings.HasPrefix(t, "- name:") {
			continue
		}
		name := strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "- name:")), `"'`)
		out = append(out, tagRef{Name: name, Line: i + 1})
	}
	return out
}

// tagRef is an OpenAPI tag name with its line.
type tagRef struct {
	Name string
	Line int
}

// migFile is one migration file's path and content.
type migFile struct{ Path, Content string }

var (
	createTableRe = regexp.MustCompile(`(?i)create\s+table\s+(?:if\s+not\s+exists\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	dropTableRe   = regexp.MustCompile(`(?i)drop\s+table\s+(?:if\s+exists\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
)

// tablesFromMigrations returns the tables alive after the migrations run in the
// given order, each mapped to the file that created it.
func tablesFromMigrations(files []migFile) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		for _, m := range createTableRe.FindAllStringSubmatch(f.Content, -1) {
			out[m[1]] = f.Path
		}
		for _, m := range dropTableRe.FindAllStringSubmatch(f.Content, -1) {
			delete(out, m[1])
		}
	}
	return out
}
