package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// importRefusal is returned when a capture run cannot be imported. Nothing was written.
type importRefusal struct {
	Problems []string
}

func (r *importRefusal) Error() string {
	return fmt.Sprintf("import refused, nothing written: %d problems", len(r.Problems))
}

// importResult says what an import did. Notes are the notes that show a shot whose
// bytes changed; the author re-reads their alt text and captions before committing.
type importResult struct {
	Copied  []string
	Changed []string
	Deleted []string
	Notes   []string
	Rewrote []string // notes whose caption shas changed
}

func (r *importResult) Write(w io.Writer) {
	fmt.Fprintf(w, "copied %d shots: %s\n", len(r.Copied), strings.Join(r.Copied, ", "))
	fmt.Fprintf(w, "changed bytes: %s\n", orNone(r.Changed))
	fmt.Fprintf(w, "deleted: %s\n", orNone(r.Deleted))
	fmt.Fprintf(w, "notes showing a changed shot (re-read alt text and captions): %s\n", orNone(r.Notes))
	fmt.Fprintf(w, "notes with rewritten caption shas: %s\n", orNone(r.Rewrote))
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

var (
	shotNameRe    = regexp.MustCompile(`^[0-9A-Za-z._-]+\.png$`)
	captureDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// readRun reads and checks one capture run: manifest.txt, png/ and source.txt. It
// returns the manifest names, the sha and date from source.txt, and every problem.
func readRun(dir string) ([]string, string, string, []string) {
	man, err := os.ReadFile(filepath.Join(dir, "manifest.txt"))
	if err != nil {
		return nil, "", "", []string{"manifest.txt: " + err.Error()}
	}
	var probs, names []string
	for _, l := range splitLines(string(man)) {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if !shotNameRe.MatchString(l) {
			probs = append(probs, fmt.Sprintf("manifest line %q is not a shot file name", l))
			continue
		}
		names = append(names, l)
	}
	if len(names) == 0 && len(probs) == 0 {
		probs = append(probs, "manifest.txt is empty")
	}
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, "png", n))
		if err != nil {
			probs = append(probs, fmt.Sprintf("%s: not in png/", n))
		} else if !bytes.HasPrefix(data, []byte(pngSig)) {
			probs = append(probs, fmt.Sprintf("%s: not a PNG", n))
		}
	}
	src, err := os.ReadFile(filepath.Join(dir, "source.txt"))
	if err != nil {
		return names, "", "", append(probs, "source.txt: "+err.Error())
	}
	kv := map[string]string{}
	for _, l := range splitLines(string(src)) {
		if f := strings.Fields(l); len(f) == 2 {
			kv[f[0]] = f[1]
		}
	}
	sha, date := kv["sha"], kv["captured"]
	if !shaRe.MatchString(sha) {
		probs = append(probs, fmt.Sprintf("source.txt: sha %q is not a full 40-character sha", sha))
	}
	if !captureDateRe.MatchString(date) {
		probs = append(probs, "source.txt: captured date is missing or not YYYY-MM-DD")
	}
	if kv["clean"] != "yes" {
		probs = append(probs, "source.txt: clean is not yes: the product tree was dirty when captured")
	}
	return names, sha, date, probs
}

// importShots copies the shots of one full capture run into the vault's screenshot
// folder, rewrites the caption shas of the notes that show them, deletes the shots
// the run did not produce, and writes capture.txt. Every check runs before the first
// write: a refused run leaves the vault unchanged.
func importShots(root, dir string) (*importResult, error) {
	names, sha, date, probs := readRun(dir)
	inRun := map[string]bool{}
	for _, n := range names {
		inRun[n] = true
	}
	notes, err := loadVault(root)
	if err != nil {
		return nil, err
	}
	type shotRef struct {
		note *Note
		line int
		name string
	}
	var refs []shotRef
	for _, n := range notes {
		if n.scalar("type") == "template" {
			continue
		}
		for _, im := range imageRefs(n.Body.Masked) {
			rel, prob := shotPath(n.Rel, im.Target)
			if prob != "" {
				continue // the checker reports it
			}
			name := path.Base(rel)
			refs = append(refs, shotRef{n, im.Line, name})
			if !inRun[name] {
				probs = append(probs, fmt.Sprintf("%s:%d: shows %s, which this run did not produce", n.Rel, im.Line, name))
			}
		}
	}
	if len(probs) > 0 {
		return nil, &importRefusal{Problems: probs}
	}

	shotsDir := filepath.Join(root, shotDir)
	res := &importResult{Copied: names}
	changed := map[string]bool{}
	for _, name := range names {
		newBytes, err := os.ReadFile(filepath.Join(dir, "png", name))
		if err != nil {
			return nil, err
		}
		old, err := os.ReadFile(filepath.Join(shotsDir, name))
		if err != nil || !bytes.Equal(old, newBytes) {
			changed[name] = true
			res.Changed = append(res.Changed, name)
		}
	}

	// The caption sha of every note that shows a shot of this run.
	newSha12 := sha[:12]
	rewrites := map[*Note]string{}
	for _, r := range refs {
		i := captionIndex(r.note.Body.Masked, r.line)
		if i < 0 {
			continue
		}
		m := captionRe.FindStringSubmatch(strings.TrimSpace(r.note.Body.Masked[i]))
		if m == nil {
			continue
		}
		if _, ok := rewrites[r.note]; !ok {
			rewrites[r.note] = r.note.Content
		}
		lines := strings.Split(rewrites[r.note], "\n")
		lines[i] = strings.Replace(lines[i], "captured at "+m[6], "captured at "+newSha12, 1)
		rewrites[r.note] = strings.Join(lines, "\n")
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if changed[r.name] && !seen[r.note.Rel] {
			seen[r.note.Rel] = true
			res.Notes = append(res.Notes, r.note.Rel)
		}
	}
	for _, n := range notes {
		if c, ok := rewrites[n]; ok && c != n.Content {
			res.Rewrote = append(res.Rewrote, n.Rel)
		}
	}

	// Writes. Nothing above touched the vault.
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		return nil, err
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, "png", name))
		if err != nil {
			return nil, err
		}
		if err := writeAtomic(filepath.Join(shotsDir, name), data); err != nil {
			return nil, err
		}
	}
	entries, err := os.ReadDir(shotsDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Name() == "capture.txt" || inRun[e.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(shotsDir, e.Name())); err != nil {
			return nil, err
		}
		res.Deleted = append(res.Deleted, e.Name())
	}
	capture := fmt.Sprintf("sha %s\ncaptured %s\n", sha, date)
	if err := writeAtomic(filepath.Join(shotsDir, "capture.txt"), []byte(capture)); err != nil {
		return nil, err
	}
	for _, n := range notes {
		if c, ok := rewrites[n]; ok && c != n.Content {
			if err := writeAtomic(filepath.Join(root, n.Rel), []byte(c)); err != nil {
				return nil, err
			}
		}
	}
	return res, nil
}

// writeAtomic replaces the file at name with data, through a temporary file in the
// same folder, with mode 0644.
func writeAtomic(name string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), name)
}
