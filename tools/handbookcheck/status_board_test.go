package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStatusBoardWriteAndCheck: the generated board lists every note except
// review records, with its status and verified_at. A committed board that no
// longer matches the notes is an error, and nothing is compared until it exists.
func TestStatusBoardWriteAndCheck(t *testing.T) {
	dir, _ := newFixture(t, nil, nil)
	root := filepath.Join(dir, "docs", "handbook")
	boardCats := func(rep *Report) bool {
		for _, i := range rep.Issues {
			if i.Category == "status-board" {
				return true
			}
		}
		return false
	}
	if boardCats(runCheck(t, dir, "all", "")) {
		t.Fatal("no committed status board, so nothing to compare")
	}
	cats, _ := parseErrorCategories("structural")
	if _, err := run(Options{Root: root, Repo: dir, Base: "HEAD", Head: "HEAD", Errors: cats, WriteStatusBoard: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, statusBoardRel))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"| [[ticket-lifecycle]] | draft | " + fixtureSha(t, dir) + " |"} {
		if !strings.Contains(text, want) {
			t.Fatalf("status board lacks %q:\n%s", want, text)
		}
	}
	if boardCats(runCheck(t, dir, "all", "")) {
		t.Fatal("freshly written status board must match")
	}
	replaceInVault(t, dir, "status: draft\nverified_at: "+fixtureSha(t, dir)+"\nreviewed_by: \"\"\ncode_sources:\n  - backend/internal/domain/ticket/**",
		"status: reviewed\nverified_at: "+fixtureSha(t, dir)+"\nreviewed_by: \"\"\ncode_sources:\n  - backend/internal/domain/ticket/**")
	if rep := runCheck(t, dir, "structural", ""); !findIssue(rep, "status-board", "error", "out of date") {
		t.Fatalf("a changed status must make the committed board stale: %+v", rep.Issues)
	}
}

// fixtureSha is the verified_at commit of the fixture repository.
func fixtureSha(t *testing.T, dir string) string {
	t.Helper()
	return gitIn(t, dir, "rev-parse", "HEAD")
}

// TestStatusBoardListsTheGeneratedSourceMap: one run that writes both generated
// files leaves a board that matches the notes, including the source map written
// in the same run.
func TestStatusBoardListsTheGeneratedSourceMap(t *testing.T) {
	dir, _ := newFixture(t, nil, nil)
	root := filepath.Join(dir, "docs", "handbook")
	cats, _ := parseErrorCategories("structural")
	if _, err := run(Options{Root: root, Repo: dir, Base: "HEAD", Head: "HEAD", Errors: cats,
		WriteSourceMap: true, WriteStatusBoard: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, statusBoardRel))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "| [[source-map]] | draft |") {
		t.Fatalf("board written with the source map must list it:\n%s", data)
	}
	if rep := runCheck(t, dir, "structural", ""); findIssue(rep, "status-board", "error", "") {
		t.Fatalf("board written in the same run as the source map must match: %+v", rep.Issues)
	}
}
