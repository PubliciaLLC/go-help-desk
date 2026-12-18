package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Value is one frontmatter scalar or list item.
type Value struct {
	Text   string
	Quoted bool
	Line   int
}

// Frontmatter holds the flat YAML keys of a note. Keys maps each key to its line.
type Frontmatter struct {
	Scalars map[string]Value
	Lists   map[string][]Value
	Keys    map[string]int
}

// problem is a finding inside one file, located by line.
type problem struct {
	Line int
	Msg  string
}

var (
	keyRe      = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*):(?:\s+(.*))?$`)
	shaRe      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	migRe      = regexp.MustCompile(`^\d{6}$`)
	scalarKeys = map[string]bool{"title": true, "type": true, "area": true, "status": true,
		"verified_at": true, "reviewed_by": true, "owner_area": true}
	// unverified_terms is a list, and only a glossary may carry it (checked in validateFrontmatter).
	listKeys = map[string]bool{"code_sources": true, "design_sections": true,
		"migrations": true, "openapi_tags": true, "aliases": true, "unverified_terms": true}
	enums = map[string][]string{
		"type": {"home", "moc", "chapter", "note", "package", "table-group", "adr",
			"glossary", "meta", "template", "review"},
		"area": {"meta", "overview", "architecture", "data-model", "features", "security",
			"api", "frontend", "operations", "testing", "code-map", "decisions", "rebuild"},
		"status":      {"planned", "draft", "reviewed", "verified", "stale"},
		"reviewed_by": {"", "fable", "opus", "owner"},
		"owner_area":  {"backend", "frontend", "ops", "security", "data"},
	}
)

// NoteStatuses is the list of valid frontmatter status values.
func NoteStatuses() []string { return enums["status"] }

// itemMapRe matches a list item that is a map, such as "x: y".
var itemMapRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*:(\s|$)`)

// plainProblem reports an unquoted value that YAML reads differently from how it
// looks: a ": " starts a nested map, and " #" starts a comment.
func plainProblem(v Value) string {
	if v.Quoted {
		return ""
	}
	switch {
	case strings.Contains(v.Text, ": "):
		return fmt.Sprintf("value %q contains ': ', which YAML reads as a map; quote the value", v.Text)
	case strings.Contains(v.Text, " #"):
		return fmt.Sprintf("value %q has an inline comment; comments are not allowed in frontmatter", v.Text)
	}
	return ""
}

// parseScalar reads one value, unquoting "..." or '...'.
func parseScalar(s string, line int) Value {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return Value{Text: s[1 : len(s)-1], Quoted: true, Line: line}
	}
	return Value{Text: s, Line: line}
}

// parseFrontmatter reads the YAML block at the top of lines. It returns the
// index of the first body line and the problems found. Only flat keys, scalars
// and lists are accepted.
func parseFrontmatter(lines []string) (Frontmatter, int, []problem) {
	fm := Frontmatter{Scalars: map[string]Value{}, Lists: map[string][]Value{}, Keys: map[string]int{}}
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return fm, 0, []problem{{1, "no frontmatter: the file must start with ---"}}
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return fm, 0, []problem{{1, "frontmatter is not closed with ---"}}
	}
	var probs []problem
	cur := ""
	for i := 1; i < end; i++ {
		raw := lines[i]
		ln := i + 1
		t := strings.TrimSpace(raw)
		if t == "" || (strings.HasPrefix(raw, "#")) {
			continue
		}
		if strings.HasPrefix(raw, "\t") {
			probs = append(probs, problem{ln, "tabs are not allowed to indent frontmatter; YAML indents with spaces"})
			continue
		}
		if raw[0] == ' ' || raw[0] == '\t' {
			if cur == "" {
				probs = append(probs, problem{ln, "indented line with no key above it"})
				continue
			}
			if !strings.HasPrefix(t, "-") {
				probs = append(probs, problem{ln, fmt.Sprintf("%s: nested maps are not allowed", cur)})
				continue
			}
			item := parseScalar(strings.TrimSpace(strings.TrimPrefix(t, "-")), ln)
			if !item.Quoted && itemMapRe.MatchString(item.Text) {
				probs = append(probs, problem{ln, fmt.Sprintf("%s: list items must be scalars, not maps", cur)})
				continue
			}
			if p := plainProblem(item); p != "" {
				probs = append(probs, problem{ln, fmt.Sprintf("%s: %s", cur, p)})
			}
			fm.Lists[cur] = append(fm.Lists[cur], item)
			continue
		}
		m := keyRe.FindStringSubmatch(raw)
		if m == nil {
			probs = append(probs, problem{ln, "not a 'key: value' line"})
			cur = ""
			continue
		}
		key, rest := m[1], strings.TrimSpace(m[2])
		if _, dup := fm.Keys[key]; dup {
			probs = append(probs, problem{ln, fmt.Sprintf("duplicate key %s", key)})
		}
		fm.Keys[key] = ln
		cur = key
		switch {
		case rest == "":
			fm.Lists[key] = []Value{}
		case strings.HasPrefix(rest, "["):
			if !strings.HasSuffix(rest, "]") {
				probs = append(probs, problem{ln, fmt.Sprintf("%s: unterminated inline list", key)})
				continue
			}
			list := []Value{}
			if inner := strings.TrimSpace(rest[1 : len(rest)-1]); inner != "" {
				for _, part := range strings.Split(inner, ",") {
					v := parseScalar(strings.TrimSpace(part), ln)
					if p := plainProblem(v); p != "" {
						probs = append(probs, problem{ln, fmt.Sprintf("%s: %s", key, p)})
					}
					list = append(list, v)
				}
			}
			fm.Lists[key] = list
		case strings.HasPrefix(rest, "{"):
			probs = append(probs, problem{ln, fmt.Sprintf("%s: nested maps are not allowed", key)})
		default:
			v := parseScalar(rest, ln)
			if p := plainProblem(v); p != "" {
				probs = append(probs, problem{ln, fmt.Sprintf("%s: %s", key, p)})
			}
			fm.Scalars[key] = v
		}
	}
	return fm, end + 1, probs
}

// validateFrontmatter checks required keys, key shapes and values for the note's type.
func validateFrontmatter(fm Frontmatter) []problem {
	var probs []problem
	add := func(line int, f string, a ...any) { probs = append(probs, problem{line, fmt.Sprintf(f, a...)}) }

	typ := ""
	if v, ok := fm.Scalars["type"]; ok {
		typ = v.Text
	}
	required := []string{"title", "type", "area", "status", "verified_at", "reviewed_by"}
	switch typ {
	case "chapter", "note", "package", "table-group", "adr":
		required = append(required, "owner_area", "code_sources", "design_sections", "migrations", "openapi_tags")
	}
	for _, k := range required {
		_, s := fm.Scalars[k]
		_, l := fm.Lists[k]
		if !s && !l {
			add(1, "missing required key %s", k)
		}
	}
	for k, line := range fm.Keys {
		switch {
		case scalarKeys[k]:
			if _, ok := fm.Scalars[k]; !ok {
				add(line, "%s must be a single value", k)
			}
		case listKeys[k]:
			if k == "unverified_terms" && typ != "glossary" {
				add(line, "unverified_terms is only allowed on glossary notes")
			}
			if _, ok := fm.Lists[k]; !ok {
				add(line, "%s must be a list", k)
			}
		default:
			add(line, "unknown key %s", k)
		}
	}
	for k, allowed := range enums {
		v, ok := fm.Scalars[k]
		if !ok {
			continue
		}
		if !contains(allowed, v.Text) {
			add(v.Line, "%s %q is not one of %s", k, v.Text, strings.Join(allowed, ", "))
		}
	}
	if v, ok := fm.Scalars["verified_at"]; ok && !shaRe.MatchString(v.Text) {
		add(v.Line, "verified_at must be a full 40-character commit sha, got %q", v.Text)
	}
	for _, v := range fm.Lists["migrations"] {
		if !v.Quoted || !migRe.MatchString(v.Text) {
			add(v.Line, "migration %s must be a quoted six-digit string such as \"000008\"", v.Text)
		}
	}
	return probs
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
