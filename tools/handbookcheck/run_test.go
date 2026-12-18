package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureRepo = "testdata/valid/repo"

// edit replaces exactly one occurrence of old in file (relative to the fixture
// repo root). An empty old creates the file with new as its content. The token
// @SHA@ in old and new is replaced by the verified_at commit, and @SHA12@ by its
// first twelve characters.
type edit struct{ file, old, new string }

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func applyEdit(t *testing.T, dir string, e edit, sha string) {
	t.Helper()
	path := filepath.Join(dir, e.file)
	old := strings.ReplaceAll(strings.ReplaceAll(e.old, "@SHA@", sha), "@SHA12@", sha[:12])
	new := strings.ReplaceAll(strings.ReplaceAll(e.new, "@SHA@", sha), "@SHA12@", sha[:12])
	if old == "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(new), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), old); n != 1 {
		t.Fatalf("edit on %s: %q matches %d times, want 1", e.file, old, n)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newFixture builds a git repo from the fixture, commits it, and points every
// verified_at at that commit. md edits are applied to the working tree. If code
// edits are given they are committed as a second commit, so the cited code
// changes after verified_at.
func newFixture(t *testing.T, md, code []edit) (string, string) {
	t.Helper()
	dir := t.TempDir()
	copyTree(t, fixtureRepo, dir)
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "fixture")
	sha := gitIn(t, dir, "rev-parse", "HEAD")
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, _ := os.ReadFile(p)
		return os.WriteFile(p, []byte(strings.ReplaceAll(string(data), "@SHA@", sha)), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range md {
		applyEdit(t, dir, e, sha)
	}
	if len(code) > 0 {
		for _, e := range code {
			applyEdit(t, dir, e, sha)
		}
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "-m", "change code")
	}
	return dir, sha
}

func runCheck(t *testing.T, dir, errs, base string) *Report {
	t.Helper()
	cats, err := parseErrorCategories(errs)
	if err != nil {
		t.Fatal(err)
	}
	if base == "" {
		base = "HEAD"
	}
	rep, err := run(Options{Root: filepath.Join(dir, "docs", "handbook"), Repo: dir, Base: base, Head: "HEAD", Errors: cats})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return rep
}

func findIssue(rep *Report, cat, sev, sub string) bool {
	for _, i := range rep.Issues {
		if i.Category == cat && i.Severity == sev && strings.Contains(i.Msg, sub) {
			return true
		}
	}
	return false
}

func TestDesignHeadingsFixtureCount(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(fixtureRepo, "docs", "DESIGN.md"))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(parseBody(splitLines(string(data)), 0).Heads); n != 6 {
		t.Fatalf("fixture DESIGN.md has %d headings, want 6 (prose lines #131 and #450. are not headings)", n)
	}
}

func TestValidFixturePasses(t *testing.T) {
	dir, _ := newFixture(t, nil, nil)
	rep := runCheck(t, dir, "structural", "")
	if rep.Errors() != 0 {
		t.Fatalf("errors: %+v", rep.Issues)
	}
	if rep.DesignHeadings != 6 {
		t.Errorf("DESIGN headings %d want 6", rep.DesignHeadings)
	}
	if rep.Notes != 9 {
		t.Errorf("notes %d want 9", rep.Notes)
	}
	if rep.PlannedLinks != 3 {
		t.Errorf("planned links %d want 3", rep.PlannedLinks)
	}
	designWarnings := 0
	for _, i := range rep.Issues {
		if i.Severity != "warning" || i.Category != "coverage" {
			t.Errorf("unexpected finding: %+v", i)
		}
		if strings.HasSuffix(i.File, "DESIGN.md") {
			designWarnings++
		}
	}
	if designWarnings != 6 {
		t.Errorf("DESIGN.md unmapped-heading warnings %d want 6", designWarnings)
	}
}

func TestFlagPromotesCoverageToErrors(t *testing.T) {
	dir, _ := newFixture(t, nil, nil)
	rep := runCheck(t, dir, "all", "")
	if rep.Errors() == 0 || !findIssue(rep, "coverage", "error", "not mapped") {
		t.Fatalf("with -errors all, coverage must be errors: %+v", rep.Issues)
	}
}

func TestStalenessIsWarningUntilFlagged(t *testing.T) {
	code := []edit{{file: "backend/internal/domain/ticket/ticket.go", old: "func helper() {}", new: "func helper() {}\n\nfunc other() {}"}}
	dir, _ := newFixture(t, nil, code)
	rep := runCheck(t, dir, "structural", "")
	if rep.Errors() != 0 || !findIssue(rep, "staleness", "warning", "changed since verified_at") {
		t.Fatalf("want staleness warning only: %+v", rep.Issues)
	}
	rep = runCheck(t, dir, "all", "")
	if !findIssue(rep, "staleness", "error", "changed since verified_at") {
		t.Fatalf("with -errors all, staleness must be an error: %+v", rep.Issues)
	}
}

const ticket = "docs/handbook/30-features/ticket-lifecycle.md"
const inv = "docs/handbook/_meta/note-inventory.md"
const moc = "docs/handbook/30-features/moc-features.md"
const home = "docs/handbook/home.md"
const pkg = "docs/handbook/90-code-map/pkg-ticket.md"

func TestStructuralErrors(t *testing.T) {
	cases := []struct {
		name string
		md   []edit
		base string
		cat  string
		sub  string
	}{
		{"unresolved wikilink", []edit{{ticket, "[[data-tickets#tickets]]", "[[data-ticket#tickets]]"}}, "", "links", "unresolved link [[data-ticket]]"},
		{"wikilink heading missing", []edit{{ticket, "[[data-tickets#tickets]]", "[[data-tickets#tables]]"}}, "", "links", `no heading "tables"`},
		{"wikilink with a path", []edit{{ticket, "[[data-tickets#tickets]]", "[[20-data-model/data-tickets#tickets]]"}}, "", "links", "not a path"},
		{"markdown link to repo file", []edit{{home, "Start here.", "Start [here](backend/internal/config/config.go)."}}, "", "refs", "markdown link"},
		{"spec heading wrong", []edit{{ticket, `section "Ticket Lifecycle")`, `section "Ticket lifecycle")`}}, "", "refs", `"Ticket lifecycle"`},
		{"design_sections heading wrong", []edit{{ticket, "  - MCP connections > Audit", "  - Other > Audit"}}, "", "refs", `"Other > Audit"`},
		{"doc heading wrong", []edit{{ticket, `section "The parity matrix (routes, tools, and who may call them)")`, `section "The parity matrix")`}}, "", "refs", `"The parity matrix"`},
		{"src symbol missing", []edit{{ticket, "ticket.go#Service.Close", "ticket.go#Service.Shut"}}, "", "citations", "Service.Shut"},
		{"src file missing at verified_at", []edit{{ticket, "ticket/ticket.go#Status)", "ticket/tickets.go#Status)"}}, "", "citations", "tickets.go"},
		{"go cited by line", []edit{{ticket, "ticket/ticket.go#Status)", "ticket/ticket.go:8)"}}, "", "citations", "by line"},
		{"line past end of file", []edit{{ticket, "000001_init.up.sql:2)", "000001_init.up.sql:99)"}}, "", "citations", "past end"},
		{"test title missing", []edit{{ticket, "names every door", "names all doors"}}, "", "citations", "test title"},
		{"test function missing", []edit{{ticket, "ticket_test.go#TestClose)", "ticket_test.go#TestCloze)"}}, "", "citations", "TestCloze"},
		{"openapi operationId missing", []edit{{ticket, "#getTicket)", "#getTickets)"}}, "", "citations", "getTickets"},
		{"rule without citation", []edit{{ticket, " (src: backend/internal/domain/ticket/ticket.go#Status)", ""}, {ticket, " (src: backend/internal/domain/ticket/ticket.go#StatusNew)", ""}}, "", "rules", "no src:, test: or spec:"},
		{"edge case without citation", []edit{{ticket, " (test: backend/internal/domain/ticket/ticket_test.go#TestClose)", ""}}, "", "rules", "no src:, test: or spec:"},
		{"unquoted migration", []edit{{ticket, `migrations: ["000001", "000002"]`, `migrations: [000001, "000002"]`}}, "", "frontmatter", "quoted"},
		{"missing required key", []edit{{ticket, "reviewed_by: \"\"\ncode_sources:", "code_sources:"}}, "", "frontmatter", "missing required key reviewed_by"},
		{"bad status", []edit{{moc, "status: draft", "status: done"}}, "", "frontmatter", `status "done"`},
		{"short verified_at", []edit{{ticket, "verified_at: @SHA@", "verified_at: abc1234"}}, "", "frontmatter", "40-character"},
		{"verified_at not a commit", []edit{{ticket, "verified_at: @SHA@", "verified_at: 1111111111111111111111111111111111111111"}}, "", "verified-at", "not a commit"},
		{"verified_at base missing", nil, "no-such-base", "verified-at", "base ref"},
		{"nested map", []edit{{home, "aliases: [handbook]", "aliases: [handbook]\nmeta:\n  x: 1"}}, "", "frontmatter", "nested"},
		{"stale without callout", []edit{{pkg, "status: draft", "status: stale"}}, "", "frontmatter", "Stale"},
		{"note missing from inventory", []edit{{"docs/handbook/30-features/extra.md", "", "---\ntitle: Extra\ntype: meta\narea: meta\nstatus: draft\nverified_at: @SHA@\nreviewed_by: \"\"\n---\n# Extra\n"}}, "", "inventory", "not in note-inventory"},
		{"inventory status differs", []edit{{inv, "| ticket-lifecycle | 30-features | moc-features | B1 | Opus | chapter | draft |", "| ticket-lifecycle | 30-features | moc-features | B1 | Opus | chapter | reviewed |"}}, "", "inventory", "inventory says reviewed"},
		{"note not listed by its moc", []edit{{moc, "- [[ticket-lifecycle]]: ticket states and the rules for them.", "- ticket-lifecycle: lost."}}, "", "inventory", "listed by 0"},
		{"inventory folder differs", []edit{{inv, "| moc-features | 30-features |", "| moc-features | 20-data-model |"}}, "", "inventory", "folder"},
		{"planned row with no file", []edit{{inv, "| glossary |  | moc-meta | A4 | Haiku | glossary | planned |", "| glossary |  | moc-meta | A4 | Haiku | glossary | draft |"}}, "", "inventory", "no file"},
		{"file name with capitals", []edit{{"docs/handbook/30-features/Bad_Name.md", "", "---\ntitle: Bad\ntype: meta\narea: meta\nstatus: draft\nverified_at: @SHA@\nreviewed_by: \"\"\n---\n# Bad\n"}}, "", "names", "kebab-case"},
		{"file name with a number", []edit{{"docs/handbook/30-features/notes-2024.md", "", "---\ntitle: Bad\ntype: meta\narea: meta\nstatus: draft\nverified_at: @SHA@\nreviewed_by: \"\"\n---\n# Bad\n"}}, "", "names", "kebab-case"},
		{"ambiguous note name", []edit{{"docs/handbook/30-features/data-tickets.md", "", "---\ntitle: Dup\ntype: meta\narea: meta\nstatus: draft\nverified_at: @SHA@\nreviewed_by: \"\"\n---\n# Dup\n"}}, "", "links", "ambiguous"},
		{"repeated heading without its ancestor", []edit{{ticket, "The table starts on line 2.", "The table starts on line 2. (spec: DESIGN.md, section \"Audit\")"}}, "", "refs", `heading "Audit" is repeated`},
		{"repeated design_sections heading without ancestor", []edit{{ticket, "  - MCP connections > Audit", "  - Audit"}}, "", "refs", `design_sections: heading "Audit" is repeated`},
		{"spec names another file", []edit{{ticket, "The table starts on line 2.", "The table starts on line 2. (spec: CONTRIBUTING.md, section \"The parity matrix (routes, tools, and who may call them)\")"}}, "", "refs", "spec: citations name DESIGN.md"},
		{"src cites a markdown file by line", []edit{{ticket, "The table starts on line 2.", "The table starts on line 2. (src: docs/DESIGN.md:3)"}}, "", "citations", "never by src"},
		{"src cites a markdown file by symbol", []edit{{ticket, "The table starts on line 2.", "The table starts on line 2. (src: docs/DESIGN.md#Ticket)"}}, "", "citations", "never by src"},
		{"ts symbol only in body", []edit{{ticket, "The table starts on line 2.", "The table starts on line 2. (src: frontend/src/lib/theme.ts#document)"}}, "", "citations", "document is not declared"},
		{"test cites a non-test", []edit{{ticket, "(test: backend/internal/domain/ticket/ticket_test.go#TestClose)", "(test: backend/internal/domain/ticket/ticket.go#Status)"}}, "", "citations", "_test.go"},
		{"test cites a non-test function", []edit{{ticket, "ticket_test.go#TestClose)", "ticket_test.go#helper)"}}, "", "citations", "not a Test"},
		{"malformed rule citation", []edit{{ticket, "The table starts on line 2.", "The table starts on line 2. (spec: DESIGN.md)"}}, "", "citations", "malformed citation"},
		{"malformed rule citation, unparseable", []edit{{ticket, "The table starts on line 2.", "The table starts on line 2. (spec: whatever I like)"}}, "", "citations", "malformed citation"},
		{"reference-style link to repo file", []edit{{home, "Start here.", "Start [here][d].\n\n[d]: backend/internal/config/config.go"}}, "", "refs", "markdown link"},
		{"html link to repo file", []edit{{home, "Start here.", "Start <a href=\"backend/internal/config/config.go\">here</a>."}}, "", "refs", "markdown link"},
		{"nested-bracket link to repo file", []edit{{home, "Start here.", "Start [spec [v1]](../../DESIGN.md)."}}, "", "refs", "markdown link"},
		{"unclosed code fence", []edit{{ticket, "## Rules", "```\n\n## Rules"}}, "", "markdown", "never closed"},
		{"unverified_terms outside glossary", []edit{{ticket, "reviewed_by: \"\"\n", "reviewed_by: \"\"\nunverified_terms: [\"x\"]\n"}}, "", "frontmatter", "only allowed on glossary"},
		{"frontmatter tab indent", []edit{{ticket, "code_sources:\n  - backend/internal/domain/ticket/**", "code_sources:\n\t- backend/internal/domain/ticket/**"}}, "", "frontmatter", "tabs"},
		{"frontmatter colon in plain value", []edit{{ticket, "status: draft", "status: draft: x"}}, "", "frontmatter", "': '"},
		{"frontmatter inline comment", []edit{{ticket, "status: draft", "status: draft  # written"}}, "", "frontmatter", "comment"},
		{"h1 differs from title", []edit{{ticket, "\n# Ticket lifecycle\n", "\n# Ticket Lifecycle\n"}}, "", "frontmatter", "must equal the title"},
		{"note listed by the wrong moc", []edit{{inv, "| ticket-lifecycle | 30-features | moc-features | B1 |", "| ticket-lifecycle | 30-features | moc-data-model | B1 |"}}, "", "inventory", "want exactly moc-data-model"},
		{"duplicate inventory row", []edit{{inv, "| ticket-lifecycle | 30-features | moc-features | B1 | Opus | chapter | draft |", "| ticket-lifecycle | 30-features | moc-features | B1 | Opus | chapter | draft |\n| ticket-lifecycle | 30-features | moc-features | B1 | Opus | chapter | draft |"}}, "", "inventory", "listed twice"},
		{"note listed twice by its moc", []edit{{moc, "- [[ticket-lifecycle]]: ticket states and the rules for them.", "- [[ticket-lifecycle]]: ticket states and the rules for them.\n- [[ticket-lifecycle]]: again."}}, "", "inventory", "listed 2 times by moc-features"},
		{"root note listed by a moc", []edit{{moc, "- [[ticket-lifecycle]]: ticket states and the rules for them.", "- [[ticket-lifecycle]]: ticket states and the rules for them.\n- [[home]]: root."}}, "", "inventory", "is the root but is listed by"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := newFixture(t, tc.md, nil)
			rep := runCheck(t, dir, "structural", tc.base)
			if !findIssue(rep, tc.cat, "error", tc.sub) {
				t.Fatalf("want error [%s] containing %q, got:\n%+v", tc.cat, tc.sub, rep.Issues)
			}
		})
	}
}

// replaceInVault rewrites old to new in every markdown file of the working tree.
func replaceInVault(t *testing.T, dir, old, new string) {
	t.Helper()
	root := filepath.Join(dir, "docs", "handbook")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(p, []byte(strings.ReplaceAll(string(data), old, new)), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestVerifiedAtMustBeAncestorOfBase pins the squash-orphan check: a sha on a side
// branch is refused against main and accepted against the branch that holds it.
func TestVerifiedAtMustBeAncestorOfBase(t *testing.T) {
	dir, _ := newFixture(t, nil, nil)
	gitIn(t, dir, "checkout", "-q", "-b", "side")
	if err := os.WriteFile(filepath.Join(dir, "side.txt"), []byte("side\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "side.txt") // not the vault: its uncommitted sha rewrite must survive the checkout
	gitIn(t, dir, "commit", "-q", "-m", "side")
	side := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "checkout", "-q", "-") // back to the branch with the fixture commit
	main := gitIn(t, dir, "rev-parse", "HEAD")
	if side == main {
		t.Fatal("side commit must differ from main")
	}
	replaceInVault(t, dir, main, side)

	rep := runCheck(t, dir, "structural", "")
	if !findIssue(rep, "verified-at", "error", "is not an ancestor of") {
		t.Fatalf("a side-branch sha must be refused against main: %+v", rep.Issues)
	}
	rep = runCheck(t, dir, "structural", "side")
	if findIssue(rep, "verified-at", "error", "") {
		t.Fatalf("the same sha is an ancestor of its own branch: %+v", rep.Issues)
	}
}

// TestSrcLineBoundary pins the last line of a file as citable and the line after it as an error.
func TestSrcLineBoundary(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(fixtureRepo, "backend", "internal", "database", "migrations", "000001_init.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	n := len(splitLines(string(data)))
	cases := []struct {
		line int
		ok   bool
	}{{n, true}, {n + 1, false}}
	names := map[int]string{n: "last line", n + 1: "past the last line"}
	for _, tc := range cases {
		t.Run(names[tc.line], func(t *testing.T) {
			md := []edit{{ticket, "000001_init.up.sql:2)", fmt.Sprintf("000001_init.up.sql:%d)", tc.line)}}
			dir, _ := newFixture(t, md, nil)
			rep := runCheck(t, dir, "structural", "")
			if got := findIssue(rep, "citations", "error", "past end"); got == tc.ok {
				t.Fatalf("line %d: past-end error = %v, want %v: %+v", tc.line, got, !tc.ok, rep.Issues)
			}
		})
	}
}

// TestStalenessIgnoresUnrelatedChanges: a change outside code_sources is not staleness.
func TestStalenessIgnoresUnrelatedChanges(t *testing.T) {
	code := []edit{{file: "backend/internal/config/config.go", old: "type Config struct {", new: "// touched\ntype Config struct {"}}
	dir, _ := newFixture(t, nil, code)
	rep := runCheck(t, dir, "all", "")
	for _, i := range rep.Issues {
		if i.Category == "staleness" {
			t.Fatalf("unrelated change made a note stale: %+v", i)
		}
	}
}

// TestTemplatesSkipLinkAndCitationChecks: templates are checked for YAML shape only.
func TestTemplatesSkipLinkAndCitationChecks(t *testing.T) {
	tpl := "---\ntitle: \"{{title}}\"\ntype: template\narea: meta\nstatus: draft\nverified_at: @SHA@\nreviewed_by: \"\"\n---\n# {{title}}\n\nSee [[does-not-exist]] and (src: nope.go#Missing).\n"
	dir, _ := newFixture(t, []edit{{"docs/handbook/_meta/template-x.md", "", tpl}}, nil)
	rep := runCheck(t, dir, "structural", "")
	for _, i := range rep.Issues {
		if strings.Contains(i.File, "template-x") && (i.Category == "links" || i.Category == "refs" || i.Category == "citations") {
			t.Fatalf("template was link- or citation-checked: %+v", i)
		}
	}
}

// TestSourceMapWriteAndCheck: the generated map is deterministic, and a committed
// map that no longer matches code_sources is an error.
func TestSourceMapWriteAndCheck(t *testing.T) {
	dir, _ := newFixture(t, nil, nil)
	root := filepath.Join(dir, "docs", "handbook")
	smCats := func(rep *Report) bool {
		for _, i := range rep.Issues {
			if i.Category == "source-map" {
				return true
			}
		}
		return false
	}
	if smCats(runCheck(t, dir, "all", "")) {
		t.Fatal("no committed source map, so nothing to compare")
	}
	cats, _ := parseErrorCategories("structural")
	if _, err := run(Options{Root: root, Repo: dir, Base: "HEAD", Head: "HEAD", Errors: cats, WriteSourceMap: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, sourceMapRel))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"| `backend/internal/domain/ticket/**` | [[ticket-lifecycle]] |", "verified_at: "} {
		if !strings.Contains(text, want) {
			t.Fatalf("source map lacks %q:\n%s", want, text)
		}
	}
	if smCats(runCheck(t, dir, "all", "")) {
		t.Fatal("freshly written source map must match")
	}
	replaceInVault(t, dir, "  - backend/internal/domain/ticket/**", "  - backend/internal/domain/other/**")
	if rep := runCheck(t, dir, "structural", ""); !findIssue(rep, "source-map", "error", "out of date") {
		t.Fatalf("changed code_sources must make the committed map stale: %+v", rep.Issues)
	}
}

// TestChangedFromPromptsForChangedCode: a pull request that changes code a note
// describes gets a warning on that note, and the warning never fails the job.
func TestChangedFromPromptsForChangedCode(t *testing.T) {
	code := []edit{{file: "backend/internal/domain/ticket/ticket.go", old: "func helper() {}", new: "func helper() {}\n\nfunc other() {}"}}
	dir, sha := newFixture(t, nil, code)
	cats, _ := parseErrorCategories("structural")
	rep, err := run(Options{Root: filepath.Join(dir, "docs", "handbook"), Repo: dir, Base: "HEAD", Head: "HEAD", Errors: cats, ChangedFrom: sha})
	if err != nil {
		t.Fatal(err)
	}
	if !findIssue(rep, "pr", "warning", "touches code the note describes") {
		t.Fatalf("want a pr prompt: %+v", rep.Issues)
	}
	if rep.Errors() != 0 {
		t.Fatalf("the pr prompt must be a warning: %+v", rep.Issues)
	}
}

// TestWriteSummaryAndAppend: the summary is markdown, and appendTo adds to the end
// of an existing file, as GITHUB_STEP_SUMMARY expects.
func TestWriteSummaryAndAppend(t *testing.T) {
	rep := newReport(map[string]bool{"citations": true})
	rep.add("docs/handbook/x.md", 3, "citations", "bad %s", "thing")
	rep.add("docs/handbook/y.md", 1, "coverage", "missing")
	var b strings.Builder
	rep.WriteSummary(&b)
	for _, want := range []string{"## Handbook check", "| 1 | 1 |", "**error** `docs/handbook/x.md:3` [citations] bad thing", "**warning**"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("summary lacks %q:\n%s", want, b.String())
		}
	}
	file := filepath.Join(t.TempDir(), "summary.md")
	for i := 0; i < 2; i++ {
		if err := appendTo(file, rep.WriteSummary); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(file)
	if n := strings.Count(string(data), "## Handbook check"); n != 2 {
		t.Fatalf("appended summary headers %d want 2", n)
	}
}

// TestFileNames: kebab-case with no numbers; ADR files are the one numbered form.
func TestFileNames(t *testing.T) {
	cases := map[string]bool{
		"ticket-lifecycle":   true,
		"adr-0001-stateless": true,
		"Bad_Name":           false,
		"notes-2024":         false,
		"double--dash":       false,
		"-leading":           false,
		"oauth2":             false,
		"adr-1-short-number": false,
	}
	for name, want := range cases {
		if got := nameRe.MatchString(name) || adrNameRe.MatchString(name); got != want {
			t.Errorf("%s: ok=%v want %v", name, got, want)
		}
	}
}

// TestEnvCoverageReadsStructTags: environment variables come from envconfig tags,
// which the old literal scan never saw.
func TestEnvCoverageReadsStructTags(t *testing.T) {
	dir, _ := newFixture(t, nil, nil)
	rep := runCheck(t, dir, "coverage", "")
	for _, name := range []string{"DATABASE_URL", "HTTP_PORT"} {
		if !findIssue(rep, "coverage", "error", "environment variable "+name+" is not an H3") {
			t.Errorf("%s from an envconfig tag is not checked: %+v", name, rep.Issues)
		}
	}
}
