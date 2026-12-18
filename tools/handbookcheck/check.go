package main

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Options configures one run. Root is the vault folder, Repo the git repository
// root. Base is the branch verified_at must be an ancestor of. Head is the commit
// that staleness is measured against. Errors is the set of categories that fail.
// ChangedFrom, when set, is the base ref of the pull request: notes whose code the
// PR changes get a prompt. WriteSourceMap regenerates the source map first.
type Options struct {
	Root, Repo, Base, Head string
	Errors                 map[string]bool
	ChangedFrom            string
	WriteSourceMap         bool
	WriteTOC               bool
	WriteIndex             bool
	WriteStatusBoard       bool
}

type shaState struct {
	commit bool   // the sha names a commit in the repository
	err    string // why verified_at is unusable, or "" when it is fine
}

type checker struct {
	opts      Options
	repo      *repo
	rep       *Report
	dispRoot  string
	notes     []*Note
	byName    map[string][]*Note
	byRel     map[string]*Note
	invByName map[string]InvRow
	headCache map[string][]Heading
	shaCache  map[string]shaState
}

const designRel = "docs/DESIGN.md"

var (
	nameRe    = regexp.MustCompile(`^[a-z]+(-[a-z]+)*$`)
	adrNameRe = regexp.MustCompile(`^adr-\d{4}-[a-z]+(-[a-z]+)*$`)
)

// run checks the vault against the repository and returns every finding.
func run(opts Options) (*Report, error) {
	if opts.Head == "" {
		opts.Head = "HEAD"
	}
	notes, err := loadVault(opts.Root)
	if err != nil {
		return nil, err
	}
	disp, err := filepath.Rel(opts.Repo, opts.Root)
	if err != nil {
		disp = opts.Root
	}
	c := &checker{
		opts:      opts,
		repo:      newRepo(opts.Repo),
		rep:       newReport(opts.Errors),
		dispRoot:  filepath.ToSlash(disp),
		invByName: map[string]InvRow{},
		headCache: map[string][]Heading{},
		shaCache:  map[string]shaState{},
	}
	if notes, err = regenerate(opts, notes); err != nil {
		return nil, err
	}
	c.setNotes(notes)
	c.loadInventory()
	for _, n := range notes {
		c.checkNote(n)
	}
	c.checkInventory()
	c.checkSourceMap()
	c.checkStatusBoard()
	c.checkTOC()
	c.checkIndex()
	c.checkCoverage()
	c.checkScreenshotFolder()
	c.checkStaleness()
	if opts.ChangedFrom != "" {
		c.checkPR(opts.ChangedFrom)
	}
	return c.rep, nil
}

// regenerate writes the generated files the options ask for. Each is written from
// the notes as they are after the one before it: the index lists the table of
// contents, and the board, written last, lists them all. They also list each
// other's titles, so the pass repeats until no file changes, and one run with
// every flag leaves a vault that a second run would not change.
func regenerate(opts Options, notes []*Note) ([]*Note, error) {
	steps := []struct {
		on    bool
		rel   string
		write func(root string, notes []*Note) error
	}{
		{opts.WriteSourceMap, sourceMapRel, writeSourceMap},
		{opts.WriteTOC, tocRel, writeTOC},
		{opts.WriteIndex, indexRel, writeIndex},
		{opts.WriteStatusBoard, statusBoardRel, writeStatusBoard},
	}
	content := func(notes []*Note, rel string) string {
		for _, n := range notes {
			if n.Rel == rel {
				return n.Content
			}
		}
		return ""
	}
	for pass := 0; pass < 4; pass++ {
		changed := false
		for _, s := range steps {
			if !s.on {
				continue
			}
			if err := s.write(opts.Root, notes); err != nil {
				return nil, err
			}
			next, err := loadVault(opts.Root)
			if err != nil {
				return nil, err
			}
			changed = changed || content(next, s.rel) != content(notes, s.rel)
			notes = next
		}
		if !changed {
			break
		}
	}
	return notes, nil
}

func (c *checker) setNotes(notes []*Note) {
	c.notes = notes
	c.rep.Notes = len(notes)
	c.byName = map[string][]*Note{}
	c.byRel = map[string]*Note{}
	for _, n := range notes {
		c.byName[n.Name] = append(c.byName[n.Name], n)
		c.byRel[n.Rel] = n
	}
}

// disp is the file name shown in findings for a vault-relative path.
func (c *checker) disp(rel string) string {
	return path.Join(c.dispRoot, rel)
}

// headings returns the headings of a repo file at sha.
func (c *checker) headings(sha, rel string) ([]Heading, error) {
	key := sha + ":" + rel
	if h, ok := c.headCache[key]; ok {
		return h, nil
	}
	data, ok, err := c.repo.file(sha, rel)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%s does not exist at verified_at", rel)
	}
	h := parseBody(splitLines(string(data)), 0).Heads
	c.headCache[key] = h
	return h, nil
}

// state describes a verified_at sha. The result is cached per sha. A value that is
// not a full sha is refused before git sees it.
func (c *checker) state(sha string) shaState {
	if st, ok := c.shaCache[sha]; ok {
		return st
	}
	var st shaState
	switch {
	case !shaRe.MatchString(sha):
		st.err = fmt.Sprintf("verified_at %q is not a full 40-character sha", sha)
	default:
		if _, err := c.repo.commit(sha); err != nil {
			st.err = fmt.Sprintf("verified_at %s is not a commit in this repository", sha)
		} else {
			st.commit = true
			if _, err := c.repo.commit(c.opts.Base); err != nil {
				st.err = fmt.Sprintf("base ref %s not found", c.opts.Base)
			} else if anc, err := c.repo.isAncestor(sha, c.opts.Base); err != nil {
				st.err = err.Error()
			} else if !anc {
				st.err = fmt.Sprintf("verified_at %s is not an ancestor of %s", sha, c.opts.Base)
			}
		}
	}
	c.shaCache[sha] = st
	return st
}

// checkNote runs every check that applies to one note.
func (c *checker) checkNote(n *Note) {
	file := c.disp(n.Rel)
	for _, p := range n.FMProbs {
		c.rep.add(file, p.Line, "frontmatter", "%s", p.Msg)
	}
	for _, p := range validateFrontmatter(n.FM) {
		c.rep.add(file, p.Line, "frontmatter", "%s", p.Msg)
	}
	if !nameRe.MatchString(n.Name) && !adrNameRe.MatchString(n.Name) {
		c.rep.add(file, 1, "names", "file name %s.md must be kebab-case with no numbers (ADR files are adr-NNNN-slug)", n.Name)
	}
	if n.scalar("type") == "template" {
		return // templates are checked for YAML shape and names only
	}
	if n.Body.Unclosed > 0 {
		c.rep.add(file, n.Body.Unclosed, "markdown", "code fence opened here is never closed; everything after it would go unchecked")
	}
	c.checkTitle(n, file)
	if n.scalar("status") == "stale" && !hasStaleCallout(n.Body.Masked) {
		c.rep.add(file, n.FM.Scalars["status"].Line, "frontmatter", "status stale needs a > [!warning] Stale: callout in the body")
	}
	cites, malformed := scanCitations(n.Body)
	for _, p := range malformed {
		c.rep.add(file, p.Line, "citations", "%s", p.Msg)
	}
	sha, usable := c.checkVerifiedAt(n, file)
	c.checkWikilinks(n, file)
	c.checkMDLinks(n, file)
	if usable {
		c.checkSectionCitations(n, file, sha, cites)
		c.checkSrcCitations(file, sha, cites)
	}
	c.checkRules(n, file, cites)
	c.checkImages(n, file)
}

func (c *checker) checkTitle(n *Note, file string) {
	title := n.scalar("title")
	line := 1
	if v, ok := n.FM.Scalars["title"]; ok {
		line = v.Line
	}
	for _, h := range n.Body.Heads {
		if h.Level == 1 {
			if h.Text != title {
				c.rep.add(file, h.Line, "frontmatter", "H1 %q must equal the title %q", h.Text, title)
			}
			return
		}
	}
	c.rep.add(file, line, "frontmatter", "note has no H1 heading matching its title")
}

func hasStaleCallout(masked []string) bool {
	for _, l := range masked {
		if strings.Contains(l, "> [!warning] Stale:") {
			return true
		}
	}
	return false
}

// checkVerifiedAt reports whether verified_at names a usable commit.
func (c *checker) checkVerifiedAt(n *Note, file string) (string, bool) {
	v, ok := n.FM.Scalars["verified_at"]
	if !ok {
		return "", false // the frontmatter check reports the missing key
	}
	st := c.state(v.Text)
	if st.err != "" {
		c.rep.add(file, v.Line, "verified-at", "%s", st.err)
	}
	return v.Text, st.commit
}

// checkWikilinks resolves [[note]], [[note#Heading]] and [[note|alias]].
func (c *checker) checkWikilinks(n *Note, file string) {
	embeds := embedKeys(n.Body.Masked)
	for _, wl := range wikilinks(n.Body.Masked) {
		if embeds[fmt.Sprintf("%d %s", wl.Line, wl.Target)] {
			continue // ![[...]] is an image form, checked by checkImages
		}
		if strings.Contains(wl.Target, "/") {
			c.rep.add(file, wl.Line, "links", "wikilinks name a note, not a path: [[%s]]", wl.Target)
			continue
		}
		var tgt *Note
		switch cands := c.byName[wl.Target]; {
		case wl.Target == "":
			tgt = n
		case len(cands) > 1:
			c.rep.add(file, wl.Line, "links", "ambiguous note name [[%s]]: %d notes share it", wl.Target, len(cands))
			continue
		case len(cands) == 1:
			tgt = cands[0]
		default:
			if row, ok := c.invByName[wl.Target]; ok && row.Status == "planned" {
				c.rep.PlannedLinks++
				continue
			}
			c.rep.add(file, wl.Line, "links", "unresolved link [[%s]]: no note has this name and it is not planned in the inventory", wl.Target)
			continue
		}
		if wl.Heading != "" {
			if prob := headingProblem(tgt.Body.Heads, wl.Heading); prob != "" {
				c.rep.add(file, wl.Line, "links", "%s in [[%s]]", prob, tgt.Name)
			}
		}
	}
}

var mdSafeRe = regexp.MustCompile(`^(https?://|mailto:|#)`)

// checkMDLinks rejects links to repo files and other relative paths, in every form:
// inline, reference-style and HTML. Images are not links and are left to checkImages.
func (c *checker) checkMDLinks(n *Note, file string) {
	for _, l := range mdlinks(n.Body.Masked) {
		if l.Image || mdSafeRe.MatchString(l.Target) {
			continue // images are checked by checkImages
		}
		c.rep.add(file, l.Line, "refs", "markdown link to %q: cite repo files with (src:), (doc:) or (spec:), and name notes with a wikilink", l.Target)
	}
}

// checkSectionCitations validates (spec: ...), (doc: ...) and design_sections.
func (c *checker) checkSectionCitations(n *Note, file, sha string, cites []Cite) {
	for _, ci := range cites {
		if ci.Kind != "spec" && ci.Kind != "doc" {
			continue
		}
		c.rep.Citations++
		target := ci.Arg
		if ci.Kind == "spec" {
			if ci.Arg != "DESIGN.md" {
				c.rep.add(file, ci.Line, "refs", "spec: citations name DESIGN.md; use doc: for %s", ci.Arg)
				continue
			}
			target = designRel
		}
		heads, err := c.headings(sha, target)
		if err != nil {
			c.rep.add(file, ci.Line, "refs", "%v", err)
			continue
		}
		if prob := headingProblem(heads, ci.Section); prob != "" {
			c.rep.add(file, ci.Line, "refs", "%s in %s at verified_at", prob, target)
		}
	}
	if v, ok := n.FM.Lists["design_sections"]; ok {
		heads, err := c.headings(sha, designRel)
		if err != nil {
			c.rep.add(file, n.FM.Keys["design_sections"], "refs", "%v", err)
			return
		}
		for _, s := range v {
			c.rep.Citations++
			if prob := headingProblem(heads, s.Text); prob != "" {
				c.rep.add(file, s.Line, "refs", "design_sections: %s in %s at verified_at", prob, designRel)
			}
		}
	}
}

// checkSrcCitations validates (src: ...) and (test: ...) at verified_at.
func (c *checker) checkSrcCitations(file, sha string, cites []Cite) {
	for _, ci := range cites {
		if ci.Kind != "src" && ci.Kind != "test" {
			continue
		}
		c.rep.Citations++
		ref, err := parseSrcArg(ci.Arg)
		if err != nil {
			c.rep.add(file, ci.Line, "citations", "(%s: %s): %v", ci.Kind, ci.Arg, err)
			continue
		}
		msg := ""
		if ci.Kind == "test" {
			msg = testRefProblem(ref)
		}
		if msg == "" {
			msg = c.srcRefProblem(sha, ref)
		}
		if msg != "" {
			c.rep.add(file, ci.Line, "citations", "(%s: %s): %s", ci.Kind, ci.Arg, msg)
		}
	}
}

var codeExts = map[string]bool{".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true}

// declarativeExts are the files cited by line: their lines do not drift in meaning.
var declarativeExts = map[string]bool{".sql": true, ".yaml": true, ".yml": true, ".toml": true, ".json": true}

// srcRefProblem returns "" when the cited path, symbol, line or title exists at sha.
func (c *checker) srcRefProblem(sha string, ref srcRef) string {
	data, ok, err := c.repo.file(sha, ref.Path)
	if err != nil {
		return err.Error()
	}
	if !ok {
		return fmt.Sprintf("%s does not exist at verified_at", ref.Path)
	}
	ext := strings.ToLower(path.Ext(ref.Path))
	if ext == ".md" {
		return "markdown is cited with spec: or doc: by heading, never by src: or by line"
	}
	if ref.Line > 0 {
		if codeExts[ext] {
			return "Go and TypeScript are cited by symbol, never by line"
		}
		if !declarativeExts[ext] && path.Base(ref.Path) != "Dockerfile" {
			return "lines are cited only for declarative files (.sql, .yaml, .yml, .toml, .json, Dockerfile)"
		}
		if n := len(splitLines(string(data))); ref.Line > n {
			return fmt.Sprintf("line %d is past end of %s (%d lines)", ref.Line, ref.Path, n)
		}
		return ""
	}
	if ref.Title != "" {
		if !strings.Contains(string(data), ref.Title) {
			return fmt.Sprintf("test title %q not found in %s", ref.Title, ref.Path)
		}
		return ""
	}
	switch {
	case ext == ".go":
		syms, err := goSymbols(ref.Path, data)
		if err != nil {
			return fmt.Sprintf("%s does not parse as Go: %v", ref.Path, err)
		}
		if !syms[ref.Symbol] {
			return fmt.Sprintf("symbol %s is not declared in %s at verified_at", ref.Symbol, ref.Path)
		}
	case ext == ".yaml" || ext == ".yml":
		if !hasOperationID(string(data), ref.Symbol) {
			return fmt.Sprintf("operationId %s not found in %s", ref.Symbol, ref.Path)
		}
	case codeExts[ext] && ext != ".go":
		if !tsHasSymbol(string(data), ref.Symbol) {
			return fmt.Sprintf("%s is not declared in %s", ref.Symbol, ref.Path)
		}
	default:
		return "symbols are cited for Go, TypeScript and OpenAPI files only"
	}
	return ""
}

// checkRules requires a src:, test: or spec: citation on every item under ## Rules
// and ## Edge cases. Only citations the validators parsed count.
func (c *checker) checkRules(n *Note, file string, cites []Cite) {
	for _, sec := range []string{"Rules", "Edge cases"} {
		for _, it := range sectionItems(n.Body, sec) {
			found := false
			for _, ci := range cites {
				if ci.Kind != "doc" && ci.Line >= it.Line && ci.Line <= it.End {
					found = true
					break
				}
			}
			if !found {
				c.rep.add(file, it.Line, "rules", "item under ## %s has no src:, test: or spec: citation", sec)
			}
		}
	}
}

// loadInventory indexes the inventory rows before any note is checked, so that
// wikilinks to planned notes can be recognised. Duplicate rows are reported here.
func (c *checker) loadInventory() {
	invNote := c.byRel["_meta/note-inventory.md"]
	if invNote == nil {
		return
	}
	rows, _ := parseInventory(invNote.Body.Lines)
	for _, r := range rows {
		if _, dup := c.invByName[r.Note]; dup {
			c.rep.add(c.disp(invNote.Rel), r.Line, "inventory", "note %s is listed twice", r.Note)
		}
		c.invByName[r.Note] = r
	}
}

// checkInventory compares _meta/note-inventory.md with the files and the MOCs.
func (c *checker) checkInventory() {
	invNote := c.byRel["_meta/note-inventory.md"]
	if invNote == nil {
		c.rep.add(c.disp("_meta/note-inventory.md"), 1, "inventory", "no _meta/note-inventory.md")
		return
	}
	invFile := c.disp(invNote.Rel)
	rows, probs := parseInventory(invNote.Body.Lines)
	for _, p := range probs {
		c.rep.add(invFile, p.Line, "inventory", "%s", p.Msg)
	}
	for _, r := range rows {
		if !contains(NoteStatuses(), r.Status) {
			c.rep.add(invFile, r.Line, "inventory", "inventory status %q for %s is not a valid status", r.Status, r.Note)
		}
		if r.Status != "planned" && len(c.byName[r.Note]) == 0 {
			c.rep.add(invFile, r.Line, "inventory", "inventory lists %s as %s but there is no file", r.Note, r.Status)
		}
	}
	for _, n := range c.notes {
		if strings.HasPrefix(n.Rel, "_meta/reviews/") {
			continue
		}
		file := c.disp(n.Rel)
		row, ok := c.invByName[n.Name]
		if !ok {
			c.rep.add(file, 1, "inventory", "%s is not in note-inventory", n.Name)
			continue
		}
		if s := n.scalar("status"); s != row.Status {
			c.rep.add(file, n.FM.Scalars["status"].Line, "inventory", "inventory says %s, frontmatter says %s", row.Status, s)
		}
		dir := path.Dir(n.Rel)
		if dir == "." {
			dir = ""
		}
		if row.Folder != dir {
			c.rep.add(invFile, row.Line, "inventory", "%s: inventory folder %q, file is in %q", n.Name, row.Folder, dir)
		}
	}
	c.checkMOCMembership(rows, invFile)
}

// checkMOCMembership requires each inventory row to be listed by exactly the
// map of content it names (or by no map, for the root).
func (c *checker) checkMOCMembership(rows []InvRow, invFile string) {
	var linkers []*Note
	for _, n := range c.notes {
		if t := n.scalar("type"); t == "moc" || t == "home" {
			linkers = append(linkers, n)
		}
	}
	for _, r := range rows {
		var listed []string
		for _, l := range linkers {
			k := countListings(l.Body.Masked, r.Note)
			if k > 1 {
				c.rep.add(invFile, r.Line, "inventory", "%s is listed %d times by %s; list it once", r.Note, k, l.Name)
			}
			if k > 0 {
				listed = append(listed, l.Name)
			}
		}
		if r.MOC == "(root)" {
			if len(listed) != 0 {
				c.rep.add(invFile, r.Line, "inventory", "%s is the root but is listed by %v", r.Note, listed)
			}
			continue
		}
		if len(listed) != 1 || listed[0] != r.MOC {
			c.rep.add(invFile, r.Line, "inventory", "%s is listed by %d maps of content %v, want exactly %s", r.Note, len(listed), listed, r.MOC)
		}
	}
}

// countListings counts the list items that start with a wikilink to name.
func countListings(masked []string, name string) int {
	re := regexp.MustCompile(`^\s{0,3}(?:\d+[.)]|[-*+])\s+\[\[` + regexp.QuoteMeta(name) + `[#|\]]`)
	n := 0
	for _, l := range masked {
		if re.MatchString(l) {
			n++
		}
	}
	return n
}

// checkSourceMap requires the committed source map to match the notes' code_sources.
// It runs only once the file is committed; until then there is nothing to compare.
func (c *checker) checkSourceMap() {
	sm := c.byRel[sourceMapRel]
	if sm == nil {
		return
	}
	sha := homeVerifiedAt(c.notes)
	if sha == "" {
		return // coverage reports the missing home note
	}
	if sm.Content != sourceMapText(c.notes, sha) {
		c.rep.add(c.disp(sm.Rel), 1, "source-map", "source map is out of date with code_sources: run go run ./tools/handbookcheck -write-source-map")
	}
}

// codePatterns returns the code_sources patterns of a note, or nil for a template.
func codePatterns(n *Note) []string {
	if n.scalar("type") == "template" {
		return nil
	}
	var pats []string
	for _, s := range n.FM.Lists["code_sources"] {
		pats = append(pats, s.Text)
	}
	return pats
}

// checkStaleness warns when code named in code_sources changed after verified_at.
func (c *checker) checkStaleness() {
	for _, n := range c.notes {
		v, ok := n.FM.Scalars["verified_at"]
		if !ok || !c.state(v.Text).commit {
			continue
		}
		pats := codePatterns(n)
		if len(pats) == 0 {
			continue
		}
		changed, err := c.repo.diff([]string{v.Text, c.opts.Head}, pats)
		if err != nil {
			c.rep.add(c.disp(n.Rel), v.Line, "staleness", "cannot compare code with verified_at: %v", err)
			continue
		}
		if len(changed) > 0 {
			c.rep.add(c.disp(n.Rel), n.FM.Keys["code_sources"], "staleness",
				"code changed since verified_at %s: %s", v.Text[:12], shortList(changed))
		}
	}
}

// checkPR prompts for each note whose code the pull request changes (the diff from
// the base ref to HEAD). It is a warning: the author decides whether the note needs
// an update or a stale marker.
func (c *checker) checkPR(from string) {
	for _, n := range c.notes {
		pats := codePatterns(n)
		if len(pats) == 0 {
			continue
		}
		changed, err := c.repo.diff([]string{from + "...HEAD"}, pats)
		if err != nil {
			c.rep.add(c.disp(n.Rel), 1, "pr", "cannot compare with %s: %v", from, err)
			continue
		}
		if len(changed) > 0 {
			c.rep.add(c.disp(n.Rel), n.FM.Keys["code_sources"], "pr",
				"this change touches code the note describes (%s): update the note, or set status: stale with a reason", shortList(changed))
		}
	}
}

// shortList joins up to five names and counts the rest.
func shortList(items []string) string {
	more := ""
	if len(items) > 5 {
		more = fmt.Sprintf(" and %d more", len(items)-5)
		items = items[:5]
	}
	return strings.Join(items, ", ") + more
}
