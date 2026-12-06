package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// sourceMapRel is the generated source map, relative to the vault root.
const sourceMapRel = "_meta/source-map.md"

// sourceMapText renders the map from each code_sources pattern to the notes that
// list it. Patterns and note names are sorted, so the same notes give the same text.
func sourceMapText(notes []*Note, verifiedAt string) string {
	byPat := map[string]map[string]bool{}
	for _, n := range notes {
		for _, p := range codePatterns(n) {
			if byPat[p] == nil {
				byPat[p] = map[string]bool{}
			}
			byPat[p][n.Name] = true
		}
	}
	pats := make([]string, 0, len(byPat))
	for p := range byPat {
		pats = append(pats, p)
	}
	sort.Strings(pats)

	var b strings.Builder
	fmt.Fprintf(&b, "---\ntitle: Source map\ntype: meta\narea: meta\nstatus: draft\nverified_at: %s\nreviewed_by: \"\"\n---\n", verifiedAt)
	b.WriteString("# Source map\n\n")
	b.WriteString("Generated from the code_sources of every note by `go run ./tools/handbookcheck -write-source-map`. Do not edit by hand.\n\n")
	b.WriteString("| code path | notes |\n|---|---|\n")
	for _, p := range pats {
		names := make([]string, 0, len(byPat[p]))
		for nm := range byPat[p] {
			names = append(names, "[["+nm+"]]")
		}
		sort.Strings(names)
		fmt.Fprintf(&b, "| `%s` | %s |\n", p, strings.Join(names, ", "))
	}
	return b.String()
}

// writeSourceMap writes the generated source map into the vault.
func writeSourceMap(root string, notes []*Note) error {
	sha := homeVerifiedAt(notes)
	if sha == "" {
		return fmt.Errorf("cannot write %s: no home note with a verified_at", sourceMapRel)
	}
	return os.WriteFile(filepath.Join(root, sourceMapRel), []byte(sourceMapText(notes, sha)), 0o644)
}
