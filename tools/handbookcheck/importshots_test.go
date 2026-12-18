package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const runSha = "0123456789abcdef0123456789abcdef01234567"

// oldCaption is the caption the note carries before an import; the import rewrites
// its sha to runSha[:12].
const oldCaption = "*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 05-ticket-detail.png, captured at aaaaaaaaaaaa.*"

// makeRun writes a capture run's output directory: manifest.txt, png/ and source.txt.
// Each name in files gets PNG bytes; source is the source.txt content.
func makeRun(t *testing.T, manifest string, files []string, source string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.txt"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "png"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, "png", f), []byte(pngSig+"new "+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "source.txt"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func goodSource() string {
	return "sha " + runSha + "\ncaptured 2026-12-05\nclean yes\n"
}

// vaultWithShots is a vault with one note that shows 05 (captioned with the old sha)
// and an old 05 and an old 06 in the folder, plus a capture.txt for an old run.
func vaultWithShots(t *testing.T, extra ...edit) string {
	t.Helper()
	md := []edit{
		withImage("![Ticket detail for staff](../assets/screenshots/05-ticket-detail.png)\n\n" + oldCaption +
			"\n\nNot a caption: captured at aaaaaaaaaaaa, so it stays."),
		{file: shotFile, old: "", new: pngSig + "old 05"},
		{file: "docs/handbook/assets/screenshots/06-stale.png", old: "", new: pngSig + "old 06"},
		{file: captureFile, old: "", new: "sha " + strings.Repeat("b", 40) + "\ncaptured 2026-11-01\n"},
	}
	md = append(md, extra...)
	dir, _ := newFixture(t, md, nil)
	return filepath.Join(dir, "docs", "handbook")
}

// snapshot maps each file under root to its bytes, so a refused import can be shown
// to have written nothing.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestImportCopiesRewritesAndDeletes(t *testing.T) {
	root := vaultWithShots(t)
	run := makeRun(t, "05-ticket-detail.png\n", []string{"05-ticket-detail.png"}, goodSource())

	res, err := importShots(root, run)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	shot := filepath.Join(root, "assets", "screenshots", "05-ticket-detail.png")
	got, _ := os.ReadFile(shot)
	if string(got) != pngSig+"new 05-ticket-detail.png" {
		t.Fatalf("05 not copied from the run: %q", got)
	}
	info, _ := os.Stat(shot)
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("copied shot mode %v want 0644", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(root, "assets", "screenshots", "06-stale.png")); !os.IsNotExist(err) {
		t.Fatalf("06 was not produced by the run and must be deleted: %v", err)
	}
	cap, _ := os.ReadFile(filepath.Join(root, "assets", "screenshots", "capture.txt"))
	if string(cap) != "sha "+runSha+"\ncaptured 2026-12-05\n" {
		t.Fatalf("capture.txt %q", cap)
	}
	note, _ := os.ReadFile(filepath.Join(root, "30-features", "ticket-lifecycle.md"))
	s := string(note)
	if !strings.Contains(s, "captured at "+runSha[:12]+".*") {
		t.Fatalf("caption sha not rewritten:\n%s", s)
	}
	if !strings.Contains(s, "Not a caption: captured at aaaaaaaaaaaa, so it stays.") {
		t.Fatalf("a line that is not a caption was changed:\n%s", s)
	}
	if !strings.Contains(strings.Join(res.Notes, "\n"), "ticket-lifecycle.md") {
		t.Fatalf("summary must name the note whose shot changed: %+v", res)
	}
	if !contains(res.Changed, "05-ticket-detail.png") || !contains(res.Deleted, "06-stale.png") {
		t.Fatalf("summary lists changed %v deleted %v", res.Changed, res.Deleted)
	}
}

// TestImportRefusalChangesNothing: each refusal names its problem, and the vault is
// byte-for-byte what it was before the call.
func TestImportRefusalChangesNothing(t *testing.T) {
	cases := []struct {
		name string
		root func(t *testing.T) string
		run  func(t *testing.T) string
		sub  string
	}{
		{"empty manifest", vaultWithShotsFn(), func(t *testing.T) string {
			return makeRun(t, "", []string{"05-ticket-detail.png"}, goodSource())
		}, "manifest.txt is empty"},
		{"path in manifest", vaultWithShotsFn(), func(t *testing.T) string {
			return makeRun(t, "../x.png\n", []string{"05-ticket-detail.png"}, goodSource())
		}, "not a shot file name"},
		{"listed file missing", vaultWithShotsFn(), func(t *testing.T) string {
			return makeRun(t, "05-ticket-detail.png\n06-missing.png\n", []string{"05-ticket-detail.png"}, goodSource())
		}, "06-missing.png: not in png/"},
		{"file is not a PNG", vaultWithShotsFn(), func(t *testing.T) string {
			dir := makeRun(t, "05-ticket-detail.png\n", []string{"05-ticket-detail.png"}, goodSource())
			if err := os.WriteFile(filepath.Join(dir, "png", "05-ticket-detail.png"), []byte("hello"), 0o644); err != nil {
				t.Fatal(err)
			}
			return dir
		}, "not a PNG"},
		{"short sha", vaultWithShotsFn(), func(t *testing.T) string {
			return makeRun(t, "05-ticket-detail.png\n", []string{"05-ticket-detail.png"}, "sha abc1234\ncaptured 2026-12-05\nclean yes\n")
		}, "40-character"},
		{"tree was dirty", vaultWithShotsFn(), func(t *testing.T) string {
			return makeRun(t, "05-ticket-detail.png\n", []string{"05-ticket-detail.png"}, "sha "+runSha+"\ncaptured 2026-12-05\nclean no\n")
		}, "clean"},
		{"no capture date", vaultWithShotsFn(), func(t *testing.T) string {
			return makeRun(t, "05-ticket-detail.png\n", []string{"05-ticket-detail.png"}, "sha "+runSha+"\nclean yes\n")
		}, "captured"},
		{"note shows a shot the run did not produce", vaultWithShotsFn(), func(t *testing.T) string {
			return makeRun(t, "05-ticket-detail.png\n", []string{"05-ticket-detail.png"}, goodSource())
		}, "06-stale.png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := tc.root(t)
			run := tc.run(t)
			if tc.name == "note shows a shot the run did not produce" {
				// Add a reference to a shot the run does not produce, from another note.
				data, err := os.ReadFile(filepath.Join(root, "30-features", "ticket-lifecycle.md"))
				if err != nil {
					t.Fatal(err)
				}
				s := strings.Replace(string(data), "../assets/screenshots/05-ticket-detail.png", "../assets/screenshots/06-stale.png", 1)
				if err := os.WriteFile(filepath.Join(root, "30-features", "ticket-lifecycle.md"), []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, root)
			_, err := importShots(root, run)
			ref, ok := err.(*importRefusal)
			if !ok {
				t.Fatalf("want a refusal, got %v", err)
			}
			if !strings.Contains(strings.Join(ref.Problems, "\n"), tc.sub) {
				t.Fatalf("problems %q do not mention %q", ref.Problems, tc.sub)
			}
			after := snapshot(t, root)
			if len(before) != len(after) {
				t.Fatalf("a refused import changed the file list: %d before, %d after", len(before), len(after))
			}
			for k, v := range before {
				if after[k] != v {
					t.Fatalf("a refused import changed %s", k)
				}
			}
		})
	}
}

// vaultWithShotsFn adapts vaultWithShots to the table: each case builds its own vault.
func vaultWithShotsFn() func(t *testing.T) string {
	return func(t *testing.T) string { return vaultWithShots(t) }
}

func TestImportNoteReferenceProblemNamesNoteAndLine(t *testing.T) {
	root := vaultWithShots(t, edit{file: shotFile, old: "", new: pngSig + "x"})
	data, _ := os.ReadFile(filepath.Join(root, "30-features", "ticket-lifecycle.md"))
	s := strings.Replace(string(data), "../assets/screenshots/05-ticket-detail.png", "../assets/screenshots/07-gone.png", 1)
	if err := os.WriteFile(filepath.Join(root, "30-features", "ticket-lifecycle.md"), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	run := makeRun(t, "05-ticket-detail.png\n", []string{"05-ticket-detail.png"}, goodSource())
	_, err := importShots(root, run)
	ref, ok := err.(*importRefusal)
	if !ok {
		t.Fatalf("want a refusal, got %v", err)
	}
	if !strings.Contains(strings.Join(ref.Problems, "\n"), "30-features/ticket-lifecycle.md:") ||
		!strings.Contains(strings.Join(ref.Problems, "\n"), "07-gone.png") {
		t.Fatalf("problem must name the note, line and shot: %q", ref.Problems)
	}
}
