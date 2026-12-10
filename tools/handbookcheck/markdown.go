package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Heading is one ATX heading outside a fenced code block.
type Heading struct {
	Level  int    // 1..6
	Text   string // heading text as written, trimmed (inline code kept)
	Line   int    // 1-based
	Parent int    // index of the nearest earlier heading with a lower level, or -1
}

// Body is the markdown after the frontmatter. Masked is aligned with Lines:
// fenced code is blanked and inline code is replaced by spaces, so links and
// citations inside code are never checked. Unclosed is the line of a code fence
// that is still open at the end of the file, or 0.
type Body struct {
	Lines    []string
	Masked   []string
	Heads    []Heading
	Unclosed int
}

// WikiLink is an Obsidian [[target#heading|alias]] link.
type WikiLink struct {
	Line            int
	Target, Heading string
}

// MDLink is a link or image target: inline, reference-style, or HTML href/src.
// Image is set for an inline image (![alt](x)) and for an HTML img src; those are
// checked by the images category, not as links.
type MDLink struct {
	Line   int
	Target string
	Image  bool
}

// ImageRef is an inline image, ![Alt](Target), outside code.
type ImageRef struct {
	Line        int
	Alt, Target string
}

// ImageForm is an image written in a form the vault does not allow: an Obsidian
// embed, an HTML img tag, or a reference-style image. Form names it.
type ImageForm struct {
	Line int
	Form string // "embed", "img" or "reference"
}

// Cite is a citation in live text (outside code). Kind is src, test, spec or doc.
// For src and test, Arg is the text after "kind: ". For spec and doc, Arg is the
// document path and Section the heading text.
type Cite struct {
	Line      int
	Kind, Arg string
	Section   string
}

// Item is one list item under a section. Line and End are 1-based and inclusive;
// End is the last line of the item's continuation text.
type Item struct {
	Line, End int
}

var (
	headingRe    = regexp.MustCompile(`^(#{1,6}) +(.*?)\s*$`)
	inlineCodeRe = regexp.MustCompile("`[^`]*`")
	fenceRunRe   = regexp.MustCompile("^\\s{0,3}(`{3,}|~{3,})(.*)$")
	wikiRe       = regexp.MustCompile(`\[\[([^\]|#]*)(?:#([^\]|]*))?(?:\|[^\]]*)?\]\]`)
	// One level of nested brackets is allowed in the link text.
	mdLinkRe  = regexp.MustCompile(`\[(?:[^\[\]]|\[[^\[\]]*\])*\]\(([^)\s]*)(?:\s+"[^"]*")?\)`)
	refDefRe  = regexp.MustCompile(`^\s{0,3}\[[^\]]+\]:\s*(\S+)`)
	htmlRefRe = regexp.MustCompile(`(?i)\b(?:href|src)\s*=\s*["']([^"']*)["']`)
	citeRe    = regexp.MustCompile(`\((src|test): ([^)]*)\)`)
	sectionRe = regexp.MustCompile(`\((spec|doc): ([^,)]+), section "(.+?)"\)`)
	citeOpen  = regexp.MustCompile(`\((src|test|spec|doc): `)
	itemRe    = regexp.MustCompile(`^\s{0,3}(?:\d+[.)]|[-*+])\s+`)
	imageRe   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	embedRe   = regexp.MustCompile(`!\[\[([^\]|#]*)(?:#[^\]|]*)?(?:\|[^\]]*)?\]\]`)
	imgTagRe  = regexp.MustCompile(`(?i)<img\b[^>]*>`)
	refImgRe  = regexp.MustCompile(`!\[[^\]]*\]\[[^\]]*\]`)
)

// splitLines splits file content into lines without the trailing newline.
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// fenceOpen reports whether raw opens a code fence, and its character and length.
// A backtick fence's info string may not contain a backtick (CommonMark), so a
// line such as ```a``` is inline code, not a fence.
func fenceOpen(raw string) (byte, int, bool) {
	m := fenceRunRe.FindStringSubmatch(raw)
	if m == nil {
		return 0, 0, false
	}
	if m[1][0] == '`' && strings.Contains(m[2], "`") {
		return 0, 0, false
	}
	return m[1][0], len(m[1]), true
}

// isFenceClose reports whether raw closes a fence opened with n characters of ch.
// A closing fence uses the same character, is at least as long, and has no info string.
func isFenceClose(raw string, ch byte, n int) bool {
	s := strings.TrimRight(raw, " \t")
	t := strings.TrimLeft(s, " ")
	if len(s)-len(t) > 3 || len(t) < n {
		return false
	}
	return strings.Trim(t, string(ch)) == ""
}

// maskCode blanks fenced code and inline code. Lines before start are blanked.
// It returns the masked lines and the line of a fence left open at the end, or 0.
func maskCode(lines []string, start int) ([]string, int) {
	out := make([]string, len(lines))
	inFence := false
	var ch byte
	var n, openLine int
	for i, raw := range lines {
		if i < start {
			continue
		}
		if inFence {
			if isFenceClose(raw, ch, n) {
				inFence = false
			}
			continue
		}
		if c, k, ok := fenceOpen(raw); ok {
			inFence, ch, n, openLine = true, c, k, i+1
			continue
		}
		out[i] = inlineCodeRe.ReplaceAllStringFunc(raw, func(s string) string {
			return strings.Repeat(" ", len(s))
		})
	}
	if inFence {
		return out, openLine
	}
	return out, 0
}

func parseHeadings(lines, masked []string) []Heading {
	var hs []Heading
	for i, raw := range lines {
		if masked[i] == "" {
			continue
		}
		m := headingRe.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		hs = append(hs, Heading{Level: len(m[1]), Text: m[2], Line: i + 1})
	}
	for i := range hs {
		hs[i].Parent = -1
		for j := i - 1; j >= 0; j-- {
			if hs[j].Level < hs[i].Level {
				hs[i].Parent = j
				break
			}
		}
	}
	return hs
}

// parseBody reads the body starting at line index start (0-based).
func parseBody(lines []string, start int) Body {
	m, unclosed := maskCode(lines, start)
	return Body{Lines: lines, Masked: m, Heads: parseHeadings(lines, m), Unclosed: unclosed}
}

// embedKey names an embed, ![[target]], by line and target, so that the wikilink
// check can skip it: an embed is an image form, reported by the images category.
func embedKeys(masked []string) map[string]bool {
	out := map[string]bool{}
	for i, l := range masked {
		for _, m := range embedRe.FindAllStringSubmatch(l, -1) {
			out[fmt.Sprintf("%d %s", i+1, strings.TrimSpace(m[1]))] = true
		}
	}
	return out
}

func wikilinks(masked []string) []WikiLink {
	var out []WikiLink
	for i, l := range masked {
		for _, m := range wikiRe.FindAllStringSubmatch(l, -1) {
			out = append(out, WikiLink{Line: i + 1, Target: strings.TrimSpace(m[1]), Heading: strings.TrimSpace(m[2])})
		}
	}
	return out
}

// mdlinks returns every inline link, reference definition and HTML href or src in
// the live text.
func mdlinks(masked []string) []MDLink {
	var out []MDLink
	for i, l := range masked {
		for _, m := range mdLinkRe.FindAllStringSubmatchIndex(l, -1) {
			img := m[0] > 0 && l[m[0]-1] == '!'
			out = append(out, MDLink{Line: i + 1, Target: l[m[2]:m[3]], Image: img})
		}
		for _, m := range refDefRe.FindAllStringSubmatch(l, -1) {
			out = append(out, MDLink{Line: i + 1, Target: m[1]})
		}
		tags := imgTagRe.FindAllStringIndex(l, -1)
		for _, m := range htmlRefRe.FindAllStringSubmatchIndex(l, -1) {
			img := false
			for _, t := range tags {
				img = img || (m[0] >= t[0] && m[0] < t[1])
			}
			out = append(out, MDLink{Line: i + 1, Target: l[m[2]:m[3]], Image: img})
		}
	}
	return out
}

// imageRefs returns every inline image, ![alt](target), in the live text.
func imageRefs(masked []string) []ImageRef {
	var out []ImageRef
	for i, l := range masked {
		for _, m := range imageRe.FindAllStringSubmatch(l, -1) {
			out = append(out, ImageRef{Line: i + 1, Alt: m[1], Target: m[2]})
		}
	}
	return out
}

// imageForms returns the image forms the vault refuses: embeds, img tags and
// reference-style images.
func imageForms(masked []string) []ImageForm {
	var out []ImageForm
	for i, l := range masked {
		for range embedRe.FindAllString(l, -1) {
			out = append(out, ImageForm{Line: i + 1, Form: "embed"})
		}
		for range imgTagRe.FindAllString(l, -1) {
			out = append(out, ImageForm{Line: i + 1, Form: "img"})
		}
		for range refImgRe.FindAllString(l, -1) {
			out = append(out, ImageForm{Line: i + 1, Form: "reference"})
		}
	}
	return out
}

// scanCitations finds every citation in the live text of a body. A citation inside
// inline code is not live and is skipped. An opener such as "(src: " that no
// well-formed citation on the same line consumes is returned as a malformed
// citation, so that a citation the validators cannot parse is never silently
// ignored.
func scanCitations(b Body) ([]Cite, []problem) {
	var cites []Cite
	var probs []problem
	for i, raw := range b.Lines {
		if b.Masked[i] == "" {
			continue // fenced code, or blank
		}
		spans := inlineCodeRe.FindAllStringIndex(raw, -1)
		live := func(pos int) bool {
			for _, s := range spans {
				if pos >= s[0] && pos < s[1] {
					return false
				}
			}
			return true
		}
		consumed := map[int]bool{}
		for _, m := range citeRe.FindAllStringSubmatchIndex(raw, -1) {
			if !live(m[0]) {
				continue
			}
			consumed[m[0]] = true
			cites = append(cites, Cite{Line: i + 1, Kind: raw[m[2]:m[3]], Arg: strings.TrimSpace(raw[m[4]:m[5]])})
		}
		for _, m := range sectionRe.FindAllStringSubmatchIndex(raw, -1) {
			if !live(m[0]) {
				continue
			}
			consumed[m[0]] = true
			cites = append(cites, Cite{Line: i + 1, Kind: raw[m[2]:m[3]], Arg: strings.TrimSpace(raw[m[4]:m[5]]),
				Section: raw[m[6]:m[7]]})
		}
		for _, m := range citeOpen.FindAllStringIndex(raw, -1) {
			if live(m[0]) && !consumed[m[0]] {
				probs = append(probs, problem{i + 1, fmt.Sprintf("malformed citation %q: spec and doc need `, section \"...\")`, src and test need `: <path>#Symbol)`", strings.TrimSpace(raw[m[0]:]))})
			}
		}
	}
	return cites, probs
}

// sectionItems returns the list items under every level-2 heading with the given text.
// An item runs from its marker to the next blank line or marker.
func sectionItems(b Body, title string) []Item {
	var out []Item
	for hi, h := range b.Heads {
		if h.Level != 2 || h.Text != title {
			continue
		}
		end := len(b.Masked)
		for _, n := range b.Heads[hi+1:] {
			if n.Level <= 2 {
				end = n.Line - 1
				break
			}
		}
		var cur *Item
		flush := func() {
			if cur != nil {
				out = append(out, *cur)
				cur = nil
			}
		}
		for i := h.Line; i < end; i++ {
			mt := b.Masked[i]
			if itemRe.MatchString(mt) {
				flush()
				cur = &Item{Line: i + 1, End: i + 1}
				continue
			}
			if strings.TrimSpace(mt) == "" {
				flush()
				continue
			}
			if cur != nil {
				cur.End = i + 1
			}
		}
		flush()
	}
	return out
}

// splitHeadingPath splits "Ancestor > Heading" into its segments.
func splitHeadingPath(want string) []string {
	segs := strings.Split(want, " > ")
	for i := range segs {
		segs[i] = strings.TrimSpace(segs[i])
	}
	return segs
}

// countHeadings counts the headings that want names: the leaf text, with its
// ancestors appearing in order above it.
func countHeadings(heads []Heading, want string) int {
	segs := splitHeadingPath(want)
	leaf := segs[len(segs)-1]
	wanted := segs[:len(segs)-1]
	n := 0
	for _, h := range heads {
		if h.Text != leaf {
			continue
		}
		var root []string // ancestors, root first
		for p := h.Parent; p >= 0; p = heads[p].Parent {
			root = append([]string{heads[p].Text}, root...)
		}
		j := 0
		for _, a := range root {
			if j < len(wanted) && a == wanted[j] {
				j++
			}
		}
		if j == len(wanted) {
			n++
		}
	}
	return n
}

// headingProblem returns "" when want names exactly one heading. Otherwise it says
// why: no heading has that text, or the text repeats and needs its ancestor.
// want is the heading text, or "Ancestor > Heading".
func headingProblem(heads []Heading, want string) string {
	switch n := countHeadings(heads, want); {
	case n == 1:
		return ""
	case n == 0:
		return fmt.Sprintf("no heading %q", want)
	default:
		return fmt.Sprintf("heading %q is repeated; write the nearest unique ancestor, then ' > ', then the heading", want)
	}
}
