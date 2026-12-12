package main

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

// mappedIn reports whether a design-map text mentions a heading key: quoted,
// in backticks, or as a whole table cell.
func mappedIn(lines []string, key string) bool {
	for _, l := range lines {
		if strings.Contains(l, `"`+key+`"`) || strings.Contains(l, "`"+key+"`") {
			return true
		}
		if !strings.Contains(l, "|") {
			continue
		}
		for _, cell := range strings.Split(l, "|") {
			if strings.TrimSpace(cell) == key {
				return true
			}
		}
	}
	return false
}

var envNameRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)

// homeVerifiedAt is the verified_at of the home note: the commit the coverage
// checks and the source map read the repository at. It is "" without a home note.
func homeVerifiedAt(notes []*Note) string {
	for _, n := range notes {
		if n.scalar("type") == "home" {
			return n.scalar("verified_at")
		}
	}
	return ""
}

// checkCoverage warns about gaps: DESIGN.md headings not mapped, migrated tables
// not in one data note, backend packages without a note, OpenAPI tags and
// environment variables not documented. All are warnings unless -errors names
// the category.
func (c *checker) checkCoverage() {
	sha := homeVerifiedAt(c.notes)
	if sha == "" || !shaRe.MatchString(sha) || !c.state(sha).commit {
		c.rep.add(c.dispRoot, 1, "coverage", "no home note with a valid verified_at, coverage is not checked")
		return
	}
	c.checkDesignCoverage(sha)
	c.checkTableCoverage(sha)
	c.checkPackageCoverage(sha)
	c.checkTagCoverage(sha)
	c.checkEnvCoverage(sha)
}

func (c *checker) checkDesignCoverage(sha string) {
	heads, err := c.headings(sha, designRel)
	if err != nil {
		c.rep.add(c.disp(designRel), 1, "citations", "%v", err)
		return
	}
	c.rep.DesignHeadings = len(heads)
	count := map[string]int{}
	for _, h := range heads {
		count[h.Text]++
	}
	var mapLines []string
	if m := c.byRel["_meta/design-map.md"]; m != nil {
		mapLines = m.Body.Lines
	}
	for _, h := range heads {
		key := h.Text
		if count[h.Text] > 1 && h.Parent >= 0 {
			key = heads[h.Parent].Text + " > " + h.Text
		}
		if !mappedIn(mapLines, key) {
			c.rep.add(designRel, h.Line, "coverage", "DESIGN.md heading %q is not mapped in _meta/design-map.md", key)
		}
	}
}

func (c *checker) checkTableCoverage(sha string) {
	files, err := c.repo.listFiles(sha, "backend/internal/database/migrations")
	if err != nil {
		c.rep.add(c.dispRoot, 1, "coverage", "cannot list migrations: %v", err)
		return
	}
	var migs []migFile
	for _, f := range files {
		if !strings.HasSuffix(f, ".up.sql") {
			continue
		}
		data, _, err := c.repo.file(sha, f)
		if err != nil {
			c.rep.add(c.dispRoot, 1, "coverage", "cannot read %s: %v", f, err)
			continue
		}
		migs = append(migs, migFile{Path: f, Content: string(data)})
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].Path < migs[j].Path })
	tables := tablesFromMigrations(migs)
	names := make([]string, 0, len(tables))
	for t := range tables {
		names = append(names, t)
	}
	sort.Strings(names)
	for _, t := range names {
		n := 0
		for _, note := range c.notes {
			if !strings.HasPrefix(note.Name, "data-") {
				continue
			}
			for _, h := range note.Body.Heads {
				if h.Level == 2 && (h.Text == t || h.Text == "`"+t+"`") {
					n++
				}
			}
		}
		if n != 1 {
			c.rep.add(tables[t], 1, "coverage", "table %s is an H2 in %d data-* notes, want exactly 1", t, n)
		}
	}
}

func (c *checker) checkPackageCoverage(sha string) {
	var dirs []string
	seen := map[string]bool{}
	for _, root := range []string{"backend/internal", "backend/cmd"} {
		files, err := c.repo.listFiles(sha, root)
		if err != nil {
			c.rep.add(c.dispRoot, 1, "coverage", "cannot list %s: %v", root, err)
			continue
		}
		for _, f := range files {
			if !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") {
				continue
			}
			if d := path.Dir(f); !seen[d] {
				seen[d] = true
				dirs = append(dirs, d)
			}
		}
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		name, ok := packageNoteName(d)
		if ok && len(c.byName[name]) == 0 {
			c.rep.add(d, 1, "coverage", "package %s has no note named %s", d, name)
		}
	}
}

// packageNoteName returns the name of the code-map note for a Go package folder,
// and false when the folder needs no note of its own. See TestPackageNoteName.
func packageNoteName(dir string) (string, bool) {
	p := strings.Split(dir, "/")
	switch {
	case len(p) == 3 && p[0] == "backend" && p[1] == "internal" && p[2] != "domain":
		return "pkg-" + p[2], true
	case len(p) == 4 && p[0] == "backend" && p[1] == "internal" && p[2] == "domain":
		return "pkg-" + p[3], true
	case len(p) == 3 && p[0] == "backend" && p[1] == "cmd":
		return "pkg-cmd-" + p[2], true
	}
	return "", false
}

func (c *checker) checkTagCoverage(sha string) {
	const spec = "docs/api/openapi.yaml"
	data, ok, err := c.repo.file(sha, spec)
	if err != nil || !ok {
		c.rep.add(spec, 1, "coverage", "cannot read %s at verified_at", spec)
		return
	}
	used := map[string]bool{}
	for _, n := range c.notes {
		for _, v := range n.FM.Lists["openapi_tags"] {
			used[v.Text] = true
		}
	}
	for _, t := range parseOpenAPITags(string(data)) {
		if !used[t.Name] {
			c.rep.add(spec, t.Line, "coverage", "OpenAPI tag %s is in no note's openapi_tags", t.Name)
		}
	}
}

func (c *checker) checkEnvCoverage(sha string) {
	files, err := c.repo.listFiles(sha, "backend/internal/config")
	if err != nil {
		c.rep.add(c.dispRoot, 1, "coverage", "cannot list config package: %v", err)
		return
	}
	envNote := c.byName["env-vars"]
	headsOf := map[string]bool{}
	if len(envNote) == 1 {
		for _, h := range envNote[0].Body.Heads {
			if h.Level == 3 {
				headsOf[h.Text] = true
				headsOf[strings.Trim(h.Text, "`")] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, f := range files {
		if !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, _, err := c.repo.file(sha, f)
		if err != nil {
			c.rep.add(f, 1, "coverage", "cannot read %s: %v", f, err)
			continue
		}
		refs, err := envVars(f, data)
		if err != nil {
			c.rep.add(f, 1, "coverage", "cannot parse %s: %v", f, err)
			continue
		}
		for _, r := range refs {
			if !envNameRe.MatchString(r.Name) || seen[r.Name] {
				continue
			}
			seen[r.Name] = true
			if !headsOf[r.Name] {
				c.rep.add(f, r.Line, "coverage", "environment variable %s is not an H3 in env-vars", r.Name)
			}
		}
	}
}
