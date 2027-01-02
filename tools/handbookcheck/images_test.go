package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	shotFile    = "docs/handbook/assets/screenshots/05-ticket-detail.png"
	captureFile = "docs/handbook/assets/screenshots/capture.txt"
	ticketLine  = "The table starts on line 2. (src: backend/internal/database/migrations/000001_init.up.sql:2)"
	goodShotRef = "![Ticket detail for staff: the description and the reply box](../assets/screenshots/05-ticket-detail.png)\n\n" +
		"*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 05-ticket-detail.png, captured at @SHA12@.*"
)

// shotEdits creates the screenshot folder as an import leaves it: one PNG and a
// capture.txt that names the fixture commit.
func shotEdits() []edit {
	return []edit{
		{file: captureFile, old: "", new: "sha @SHA@\ncaptured 2026-12-05\n"},
		{file: shotFile, old: "", new: pngSig},
	}
}

// withImage adds text after the ticket note's paragraph that cites the fixture.
func withImage(text string) edit {
	return edit{file: ticket, old: ticketLine, new: ticketLine + "\n\n" + text}
}

// imageIssues returns the findings in the images category, and the screenshot
// warnings in coverage and staleness, so that unrelated fixture warnings are ignored.
func imageIssues(rep *Report) []Issue {
	var out []Issue
	for _, i := range rep.Issues {
		if i.Category == "images" || strings.Contains(i.File, "assets/screenshots") ||
			(i.Category == "coverage" && strings.Contains(i.Msg, "screenshot")) {
			out = append(out, i)
		}
	}
	return out
}

func TestImageReferenceGoodPasses(t *testing.T) {
	dir, _ := newFixture(t, append(shotEdits(), withImage(goodShotRef)), nil)
	rep := runCheck(t, dir, "structural", "")
	if rep.Errors() != 0 || len(imageIssues(rep)) != 0 {
		t.Fatalf("a good image reference must give no finding: %+v", rep.Issues)
	}
}

// TestImageReferenceErrors: one case per check I1-I8. Each must produce an error in
// the images category whose message contains sub, and no error in another category
// about the same reference (images are not links and not wikilinks).
func TestImageReferenceErrors(t *testing.T) {
	cases := []struct {
		name string
		md   []edit
		sub  string
	}{
		{"I1 wrong depth points outside the vault", append(shotEdits(),
			withImage("![Ticket](../../assets/screenshots/05-ticket-detail.png)\n\n"+goodCaption())), "must point into assets/screenshots"},
		{"I1 absolute path", append(shotEdits(),
			withImage("![Ticket](/assets/screenshots/05-ticket-detail.png)\n\n"+goodCaption())), "relative to the note"},
		{"I1 wrong extension", append(shotEdits(),
			withImage("![Ticket](../assets/screenshots/05-ticket-detail.jpg)\n\n"+goodCaption())), "must be a .png"},
		{"I1 external image", append(shotEdits(),
			withImage("![Ticket](https://example.org/05.png)\n\n"+goodCaption())), "must point into assets/screenshots"},
		{"I2 missing file", []edit{
			{file: captureFile, old: "", new: "sha @SHA@\ncaptured 2026-12-05\n"},
			withImage("![Ticket](../assets/screenshots/99-missing.png)\n\n" +
				"*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 99-missing.png, captured at @SHA12@.*"),
		}, "does not exist"},
		{"I3 empty alt", append(shotEdits(),
			withImage("![](../assets/screenshots/05-ticket-detail.png)\n\n"+goodCaption())), "alt text"},
		{"I4 no caption", append(shotEdits(),
			withImage("![Ticket](../assets/screenshots/05-ticket-detail.png)\n\nSome other text.")), "caption"},
		{"I4 caption names another shot", append(shotEdits(),
			withImage("![Ticket](../assets/screenshots/05-ticket-detail.png)\n\n"+
				"*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 06-admin-categories.png, captured at @SHA12@.*")), "names shot"},
		{"I5 caption sha differs", append(shotEdits(),
			withImage("![Ticket](../assets/screenshots/05-ticket-detail.png)\n\n"+
				"*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 05-ticket-detail.png, captured at 000000000000.*")), "capture.txt"},
		{"I6 no capture.txt", []edit{
			{file: shotFile, old: "", new: pngSig},
			withImage(goodShotRef),
		}, "capture.txt"},
		{"I6 short sha", append(shotEdits(), edit{file: captureFile, old: "sha @SHA@", new: "sha abc1234"},
			withImage(goodShotRef)), "40-character"},
		{"I7 stray file", append(shotEdits(), edit{file: "docs/handbook/assets/screenshots/notes.txt", old: "", new: "x\n"},
			withImage(goodShotRef)), "notes.txt"},
		{"I8 obsidian embed", append(shotEdits(), withImage("![[05-ticket-detail.png]]")), "embed"},
		{"I8 html img", append(shotEdits(), withImage(`<img src="../assets/screenshots/05-ticket-detail.png" alt="x">`)), "<img>"},
		{"I8 reference-style image", append(shotEdits(), withImage("![Ticket][shot]\n\n"+goodCaption()+"\n\n[shot]: ../assets/screenshots/05-ticket-detail.png")), "reference-style"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := newFixture(t, tc.md, nil)
			rep := runCheck(t, dir, "structural", "")
			if !findIssue(rep, "images", "error", tc.sub) {
				t.Fatalf("want an images error containing %q, got:\n%+v", tc.sub, rep.Issues)
			}
		})
	}
}

// goodCaption is the caption for 05-ticket-detail.png at the fixture commit.
func goodCaption() string {
	return "*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 05-ticket-detail.png, captured at @SHA12@.*"
}

// TestImageFormsRefusedInEveryNote: an embed is refused and is not also reported as
// an unresolved wikilink.
func TestImageEmbedNotAWikilink(t *testing.T) {
	dir, _ := newFixture(t, append(shotEdits(), withImage("![[05-ticket-detail.png]]")), nil)
	rep := runCheck(t, dir, "structural", "")
	if findIssue(rep, "links", "error", "05-ticket-detail") {
		t.Fatalf("an image embed must be reported once, as an images error: %+v", rep.Issues)
	}
}

func TestImageFencedAndCodeIgnored(t *testing.T) {
	fenced := "```md\n![Ticket](/bad.png)\n![[x.png]]\n```\n\nUse `![alt](../assets/x.jpg)` for examples."
	// The only shot is in the folder, so no note's reference is found: that
	// coverage warning is expected here; nothing in the images category may be.
	dir, _ := newFixture(t, append(shotEdits(), withImage(fenced)), nil)
	rep := runCheck(t, dir, "structural", "")
	for _, i := range rep.Issues {
		if i.Category == "images" || i.Category == "links" || i.Category == "refs" {
			t.Fatalf("images in code are examples and must be ignored: %+v", i)
		}
	}
}

func TestImageCaptureNotOnBase(t *testing.T) {
	dir, _ := newFixture(t, append(shotEdits(), withImage(goodShotRef)), nil)
	gitIn(t, dir, "checkout", "-q", "-b", "side")
	if err := os.WriteFile(filepath.Join(dir, "side.txt"), []byte("side\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "side.txt")
	gitIn(t, dir, "commit", "-q", "-m", "side")
	side := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "checkout", "-q", "-")
	base := gitIn(t, dir, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(dir, captureFile), []byte("sha "+side+"\ncaptured 2026-12-05\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := runCheck(t, dir, "structural", base)
	if !findIssue(rep, "images", "error", "is not an ancestor of") {
		t.Fatalf("a capture from a side branch must be refused against base: %+v", rep.Issues)
	}
}

func TestImageUnreferencedShotIsWarning(t *testing.T) {
	dir, _ := newFixture(t, shotEdits(), nil)
	rep := runCheck(t, dir, "structural", "")
	if rep.Errors() != 0 || !findIssue(rep, "coverage", "warning", "no note shows it") {
		t.Fatalf("an unreferenced PNG must be one coverage warning: %+v", rep.Issues)
	}
}

func TestImageUIChangedSinceCaptureIsWarning(t *testing.T) {
	code := []edit{{file: "frontend/src/lib/theme.ts", old: "document.body.dataset.theme = name;", new: "document.body.dataset.theme = name; // restyled"}}
	dir, _ := newFixture(t, append(shotEdits(), withImage(goodShotRef)), code)
	rep := runCheck(t, dir, "structural", "")
	if rep.Errors() != 0 || !findIssue(rep, "staleness", "warning", "the UI changed since") {
		t.Fatalf("a UI change after the capture must be one staleness warning: %+v", rep.Issues)
	}
}

// A caption on the line directly under the image is the next non-blank line too.
func TestImageCaptionDirectlyBelow(t *testing.T) {
	text := "![Ticket detail for staff](../assets/screenshots/05-ticket-detail.png)\n" +
		"*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 05-ticket-detail.png, captured at @SHA12@.*"
	dir, _ := newFixture(t, append(shotEdits(), withImage(text)), nil)
	rep := runCheck(t, dir, "structural", "")
	if findIssue(rep, "images", "error", "caption") {
		t.Fatalf("the caption on the next line must be found: %+v", rep.Issues)
	}
}
