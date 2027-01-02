package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Screenshots live in one folder of the vault and are copied there by the import
// (see importshots.go). A note shows one with ![alt](relative path) followed by a
// caption line, and the caption carries the sha the shot was captured at.
const (
	shotDir    = "assets/screenshots"
	captureRel = shotDir + "/capture.txt"
)

// captionRe is the caption shape. Its groups are the screen, the persona, the phase,
// the shot file and the 12-character capture sha.
// pngSig is the eight-byte PNG file signature.
const pngSig = "\x89PNG\r\n\x1a\n"

var captionRe = regexp.MustCompile(`^\*Screen: (.+), (signed in as [^,()]+ \((admin|staff|user)\)|signed out), (empty instance|main seed|extras seed)\. Shot ([0-9A-Za-z._-]+\.png), captured at ([0-9a-f]{12})\.\*$`)

// shotPath resolves an image target written in the note at noteRel to a vault-relative
// path. It returns "" and a message when the target is not an allowed screenshot.
func shotPath(noteRel, target string) (string, string) {
	switch {
	case strings.HasPrefix(target, "/"):
		return "", fmt.Sprintf("image path %q must be relative to the note", target)
	case strings.Contains(target, "://"):
		return "", fmt.Sprintf("image %q must point into %s/ in this vault", target, shotDir)
	}
	rel := path.Clean(path.Join(path.Dir(noteRel), target))
	if rel == ".." || strings.HasPrefix(rel, "../") || path.Dir(rel) != shotDir {
		return "", fmt.Sprintf("image %q must point into %s/ in this vault", target, shotDir)
	}
	if !strings.HasSuffix(rel, ".png") {
		return "", fmt.Sprintf("image %q must be a .png", target)
	}
	return rel, ""
}

// captureSha reads the sha line of capture.txt. The problem is "" when the file
// exists and holds a sha line; otherwise it says why not.
func (c *checker) captureSha() (string, string) {
	data, err := os.ReadFile(filepath.Join(c.opts.Root, captureRel))
	if err != nil {
		return "", "capture.txt is missing"
	}
	for _, l := range splitLines(string(data)) {
		if sha, ok := strings.CutPrefix(l, "sha "); ok {
			return strings.TrimSpace(sha), ""
		}
	}
	return "", "capture.txt has no sha line"
}

// captionIndex returns the index of the first non-blank line at or after from
// (0-based), or -1. Passing an image's 1-based line number starts at the line below it.
func captionIndex(masked []string, from int) int {
	for i := from; i < len(masked); i++ {
		if strings.TrimSpace(masked[i]) != "" {
			return i
		}
	}
	return -1
}

// checkImages applies I1-I8 to one note.
func (c *checker) checkImages(n *Note, file string) {
	for _, f := range imageForms(n.Body.Masked) {
		c.rep.add(file, f.Line, "images", "%s", formMessage(f.Form))
	}
	for _, im := range imageRefs(n.Body.Masked) {
		if strings.TrimSpace(im.Alt) == "" {
			c.rep.add(file, im.Line, "images", "image %q has no alt text: say what the reader should see", im.Target)
		}
		rel, prob := shotPath(n.Rel, im.Target)
		if prob != "" {
			c.rep.add(file, im.Line, "images", "%s", prob)
		} else if _, err := os.Stat(filepath.Join(c.opts.Root, rel)); err != nil {
			c.rep.add(file, im.Line, "images", "image %s does not exist in %s", im.Target, shotDir)
		}
		c.checkCaption(n, file, im)
	}
}

// checkCaption applies I4 and I5 to the caption after an image.
func (c *checker) checkCaption(n *Note, file string, im ImageRef) {
	var line string
	if i := captionIndex(n.Body.Masked, im.Line); i >= 0 {
		line = n.Body.Masked[i]
	}
	m := captionRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		c.rep.add(file, im.Line, "images", "image %s must be followed by a caption: *Screen: <screen>, <signed in as NAME (role) | signed out>, <seed>. Shot <file>.png, captured at <12 hex>.*", path.Base(im.Target))
		return
	}
	if m[5] != path.Base(im.Target) {
		c.rep.add(file, im.Line, "images", "caption names shot %s but the image is %s", m[5], path.Base(im.Target))
	}
	sha, prob := c.captureSha()
	if prob == "" && !strings.HasPrefix(sha, m[6]) {
		c.rep.add(file, im.Line, "images", "caption says captured at %s but %s says %s", m[6], captureRel, sha[:min(12, len(sha))])
	}
}

func formMessage(form string) string {
	switch form {
	case "embed":
		return "Obsidian embed ![[...]] is not allowed here: write ![alt](relative path to the .png) and a caption line"
	case "img":
		return "HTML <img> tag is not allowed here: write ![alt](relative path to the .png) and a caption line"
	default:
		return "reference-style image is not allowed here: write ![alt](relative path to the .png) inline and a caption line"
	}
}

// checkScreenshotFolder checks the folder as a whole: I6 and I7 (the folder holds
// only PNGs and capture.txt, and capture.txt names a commit on base), W1 (a PNG no
// note shows) and W2 (the UI changed since the capture).
func (c *checker) checkScreenshotFolder() {
	dir := filepath.Join(c.opts.Root, shotDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		c.rep.add(c.disp(shotDir), 1, "images", "cannot read the screenshot folder: %v", err)
		return
	}
	shown := map[string]bool{}
	for _, n := range c.notes {
		if n.scalar("type") == "template" {
			continue
		}
		for _, im := range imageRefs(n.Body.Masked) {
			if rel, prob := shotPath(n.Rel, im.Target); prob == "" {
				shown[rel] = true
			}
		}
	}
	capFile := c.disp(captureRel)
	for _, e := range entries {
		rel := shotDir + "/" + e.Name()
		switch {
		case e.Name() == "capture.txt":
		case e.IsDir() || !strings.HasSuffix(e.Name(), ".png"):
			c.rep.add(c.disp(rel), 1, "images", "%s is not allowed in %s: only .png files and capture.txt", e.Name(), shotDir)
		case !shown[rel]:
			c.rep.add(c.disp(rel), 1, "coverage", "screenshot %s is in %s but no note shows it", e.Name(), shotDir)
		}
	}
	if len(entries) == 0 {
		return
	}
	sha, prob := c.captureSha()
	if prob != "" {
		c.rep.add(capFile, 1, "images", "%s", prob)
		return
	}
	if !shaRe.MatchString(sha) {
		c.rep.add(capFile, 1, "images", "sha %q in capture.txt is not a full 40-character sha", sha)
		return
	}
	if st := c.state(sha); st.err != "" {
		c.rep.add(capFile, 1, "images", "capture.txt: %s", st.err)
		return
	}
	changed, err := c.repo.diff([]string{sha, c.opts.Head}, []string{"frontend/src", "backend/internal/ui"})
	if err != nil {
		c.rep.add(capFile, 1, "staleness", "cannot compare the UI with the capture: %v", err)
		return
	}
	if len(changed) > 0 {
		c.rep.add(capFile, 1, "staleness", "screenshots captured at %s; the UI changed since (%d files: %s); take a new set with screenshots.sh --vault",
			sha[:12], len(changed), shortList(changed))
	}
}
