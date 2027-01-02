package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// statusBoardRel is the generated status board, relative to the vault root.
const statusBoardRel = "_meta/status-board.md"

// statusBoardText renders one row per note, with its status and verified_at.
// Review records and the board itself are not listed; the board's own row would
// make its text depend on itself. The notes come in path order, so the same
// notes give the same text.
func statusBoardText(notes []*Note, verifiedAt string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\ntitle: Status board\ntype: meta\narea: meta\nstatus: draft\nverified_at: %s\nreviewed_by: \"\"\n---\n", verifiedAt)
	b.WriteString("# Status board\n\n")
	b.WriteString("Generated from the frontmatter of every note by `go run ./tools/handbookcheck -write-status-board`. Do not edit by hand.\n\n")
	b.WriteString("| note | status | verified_at |\n|---|---|---|\n")
	for _, n := range notes {
		if n.scalar("type") == "review" || n.Rel == statusBoardRel {
			continue
		}
		fmt.Fprintf(&b, "| [[%s]] | %s | %s |\n", n.Name, n.scalar("status"), n.scalar("verified_at"))
	}
	return b.String()
}

// writeStatusBoard writes the generated status board into the vault.
func writeStatusBoard(root string, notes []*Note) error {
	sha := homeVerifiedAt(notes)
	if sha == "" {
		return fmt.Errorf("cannot write %s: no home note with a verified_at", statusBoardRel)
	}
	return os.WriteFile(filepath.Join(root, statusBoardRel), []byte(statusBoardText(notes, sha)), 0o644)
}

// checkStatusBoard requires the committed status board to match the notes. Like
// the source map, it is compared only once the file is committed.
func (c *checker) checkStatusBoard() {
	sb := c.byRel[statusBoardRel]
	if sb == nil {
		return
	}
	sha := homeVerifiedAt(c.notes)
	if sha == "" {
		return // coverage reports the missing home note
	}
	if sb.Content != statusBoardText(c.notes, sha) {
		c.rep.add(c.disp(sb.Rel), 1, "status-board", "status board is out of date with the notes: run go run ./tools/handbookcheck -write-status-board")
	}
}
