package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func lines(s string) []string { return splitLines(s) }

func TestParseBodyHeadings(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string // "level text parentIndex"
	}{
		{"nested", "# A\n## B\n### C\n## D", []string{"1 A -1", "2 B 0", "3 C 1", "2 D 0"}},
		{"fenced hash ignored", "# A\n```\n# not\n```\n## B", []string{"1 A -1", "2 B 0"}},
		{"tilde fence and inline code", "~~~\n# x\n~~~\n`# y`", nil},
		{"hash digit is prose", "#131, so all five\n#450.\n# Real", []string{"1 Real -1"}},
		{"hashtag is prose", "#tag", nil},
		{"longer fence is closed only by an equal or longer fence",
			"````md\n```\n# inside\n```\n````\n## After", []string{"2 After -1"}},
		{"three backticks do not close four", "````\n```\n# inside\n````\n# After", []string{"1 After -1"}},
		{"closing fence may not carry an info string", "```\n# x\n```md\n```\n# After", []string{"1 After -1"}},
		{"four backticks on one line are inline code", "```a```\n# Real", []string{"1 Real -1"}},
		{"heading with inline code keeps the code", "## Tokens (`POST /oauth/token`)", []string{"2 Tokens (`POST /oauth/token`) -1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := parseBody(lines(tc.src), 0)
			var got []string
			for _, h := range b.Heads {
				got = append(got, fmt.Sprintf("%d %s %d", h.Level, h.Text, h.Parent))
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestUnclosedFence(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want int // line of the open fence, 0 when closed
	}{
		{"closed", "```\nx\n```\n", 0},
		{"open at end", "text\n```\n# x", 2},
		{"four closed by four", "````\n```\n````", 0},
		{"four open, three does not close", "text\n````\n```\nx", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseBody(lines(tc.src), 0).Unclosed; got != tc.want {
				t.Fatalf("Unclosed %d want %d", got, tc.want)
			}
		})
	}
}

func TestWikilinks(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []WikiLink
	}{
		{"plain and heading", "[[a]] and [[b#H|shown]]", []WikiLink{{1, "a", ""}, {1, "b", "H"}}},
		{"inline code masked", "`[[c]]` then [[d]]", []WikiLink{{1, "d", ""}}},
		{"heading only", "[[#Own]]", []WikiLink{{1, "", "Own"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := parseBody(lines(tc.src), 0)
			got := wikilinks(b.Masked)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
		})
	}
}

func TestMDLinks(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"inline", "[x](backend/y.go)", []string{"backend/y.go"}},
		{"image", "![i](p.png)", []string{"p.png"}},
		{"safe forms", "[ok](https://example.org) [f](#frag)", []string{"https://example.org", "#frag"}},
		{"code masked", "(not a link) `[x](code.go)`", nil},
		{"nested brackets in text", "[spec [v1]](../../DESIGN.md)", []string{"../../DESIGN.md"}},
		{"reference definition", "See [the spec][d].\n[d]: ../../DESIGN.md", []string{"../../DESIGN.md"}},
		{"html href", `<a href="../../DESIGN.md">spec</a>`, []string{"../../DESIGN.md"}},
		{"html src", `<img src='p.png'>`, []string{"p.png"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := parseBody(lines(tc.src), 0)
			var got []string
			for _, l := range mdlinks(b.Masked) {
				got = append(got, l.Target)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestScanCitations(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		cites []Cite
		probs int
	}{
		{"src and test", "(src: a/b.go#Foo) (test: a/c_test.ts#\"names, in order\")",
			[]Cite{{1, "src", "a/b.go#Foo", ""}, {1, "test", "a/c_test.ts#\"names, in order\"", ""}}, 0},
		{"spec and doc with sections", "(spec: DESIGN.md, section \"Custom Fields > Audit\") (doc: CONTRIBUTING.md, section \"The parity matrix (routes, tools, and who may call them)\")",
			[]Cite{{1, "spec", "DESIGN.md", "Custom Fields > Audit"}, {1, "doc", "CONTRIBUTING.md", "The parity matrix (routes, tools, and who may call them)"}}, 0},
		{"inline code is not live", "`(src: a.go#Foo)` and `(spec: DESIGN.md, section \"X\")`", nil, 0},
		{"section heading with inline code", "(spec: DESIGN.md, section \"Tokens (`POST /oauth/token`)\")",
			[]Cite{{1, "spec", "DESIGN.md", "Tokens (`POST /oauth/token`)"}}, 0},
		{"spec without section is malformed", "1. Rule. (spec: DESIGN.md)", nil, 1},
		{"unparseable spec is malformed", "1. Made up rule. (spec: whatever I like)", nil, 1},
		{"wrapped citation is malformed", "1. Closing is tested. (test: backend/internal/domain/ticket/\n   ticket_test.go#TestNope)", nil, 1},
		{"nested opener is malformed", "(src: a/b.go#Foo (test: c_test.go#TestX)", []Cite{{1, "src", "a/b.go#Foo (test: c_test.go#TestX", ""}}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cites, probs := scanCitations(parseBody(lines(tc.src), 0))
			if tc.cites == nil {
				if len(cites) != 0 {
					t.Fatalf("cites %+v want none", cites)
				}
			} else if !reflect.DeepEqual(cites, tc.cites) {
				t.Fatalf("cites %+v want %+v", cites, tc.cites)
			}
			if len(probs) != tc.probs {
				t.Fatalf("problems %+v want %d", probs, tc.probs)
			}
		})
	}
}

func TestSectionItems(t *testing.T) {
	src := "# T\n\n## Rules\n\n1. First rule (src: a.go#A)\n   continued here (spec: DESIGN.md, section \"X\")\n2. Second, no cite\n\n## Other\n\n1. not counted\n"
	b := parseBody(lines(src), 0)
	items := sectionItems(b, "Rules")
	want := []Item{{Line: 5, End: 6}, {Line: 7, End: 7}}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("items %+v want %+v", items, want)
	}
}

func TestHeadingProblem(t *testing.T) {
	src := "# DESIGN\n## Custom Fields\n### Audit\n## MCP\n### Audit\n## Ticket Lifecycle\n## Tokens (`POST /oauth/token`)"
	heads := parseBody(lines(src), 0).Heads
	cases := []struct {
		want string
		ok   bool
	}{
		{"Ticket Lifecycle", true},
		{"Custom Fields > Audit", true},
		{"MCP > Audit", true},
		{"Tokens (`POST /oauth/token`)", true},
		{"Other > Audit", false},
		{"Ticket lifecycle", false},
		{"Missing", false},
		{"Audit", false}, // repeated: the ancestor is required
		{"Custom Fields", true},
	}
	for _, tc := range cases {
		prob := headingProblem(heads, tc.want)
		if (prob == "") != tc.ok {
			t.Errorf("headingProblem(%q) = %q, want ok=%v", tc.want, prob, tc.ok)
		}
	}
}

func TestHeadingProblemRepeatedSaysAncestor(t *testing.T) {
	heads := parseBody(lines("## A\n### Audit\n## B\n### Audit"), 0).Heads
	if prob := headingProblem(heads, "Audit"); !strings.Contains(prob, "repeated") {
		t.Fatalf("want a repeated-heading problem, got %q", prob)
	}
}

// WP1: image references are parsed separately from links, so that the link check
// can skip them and the image check can name them.
func TestImageRefs(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []ImageRef
	}{
		{"alt and target", "![Ticket detail](../../assets/screenshots/05-ticket-detail.png)",
			[]ImageRef{{1, "Ticket detail", "../../assets/screenshots/05-ticket-detail.png"}}},
		{"empty alt is still an image", "![](a.png)", []ImageRef{{1, "", "a.png"}}},
		{"second line counted", "text\n![b](b.png)", []ImageRef{{2, "b", "b.png"}}},
		{"inline code masked", "`![x](a.png)` and ![y](b.png)", []ImageRef{{1, "y", "b.png"}}},
		{"fenced code masked", "```\n![x](a.png)\n```\n![y](b.png)", []ImageRef{{4, "y", "b.png"}}},
		{"plain link is not an image", "[text](x.md)", nil},
		{"absolute target is still parsed", "![a](/assets/x.png)", []ImageRef{{1, "a", "/assets/x.png"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := parseBody(lines(tc.src), 0)
			got := imageRefs(b.Masked)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
		})
	}
}

func TestImageFormsOtherThanInline(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []ImageForm
	}{
		{"obsidian embed", "![[05-ticket-detail.png]]", []ImageForm{{1, "embed"}}},
		{"html img", `<img src="a.png" alt="a">`, []ImageForm{{1, "img"}}},
		{"reference image", "![alt][shot]", []ImageForm{{1, "reference"}}},
		{"masked in code", "`![[x.png]]` `<img src=a.png>`\n```\n![alt][r]\n```", nil},
		{"ordinary link is not a form", "[[note]] and [text](x.md)", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := parseBody(lines(tc.src), 0)
			got := imageForms(b.Masked)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
		})
	}
}

// Existing mdlinks output is unchanged; each entry says whether it is an image,
// and checkMDLinks skips the images.
func TestMDLinksImageFlag(t *testing.T) {
	b := parseBody(lines("![i](p.png) [l](q.md) <img src=\"r.png\">"), 0)
	want := []MDLink{{1, "p.png", true}, {1, "q.md", false}, {1, "r.png", true}}
	if got := mdlinks(b.Masked); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}
