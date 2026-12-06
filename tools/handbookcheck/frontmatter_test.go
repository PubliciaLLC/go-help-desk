package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseFrontmatter(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantStart int
		wantProbs int
		probSub   string
	}{
		{"missing", "# T", 0, 1, "no frontmatter"},
		{"unclosed", "---\ntitle: x", 0, 1, "not closed"},
		{"scalars", "---\ntitle: T\nreviewed_by: \"\"\n---\n# T", 4, 0, ""},
		{"block list", "---\nmigrations:\n  - \"000001\"\n  - 000002\n---", 5, 0, ""},
		{"inline list", "---\nopenapi_tags: [Tickets, \"Single sign-on\"]\n---", 3, 0, ""},
		{"empty inline list", "---\ncode_sources: []\n---", 3, 0, ""},
		{"nested map refused", "---\na:\n  b: 1\n---", 4, 1, "nested"},
		{"duplicate key", "---\na: 1\na: 2\n---", 4, 1, "duplicate"},
		{"tab indentation", "---\na:\n\t- x\n---", 4, 1, "tabs"},
		{"colon in plain value", "---\ntitle: Ticket: lifecycle\n---", 3, 1, "': '"},
		{"inline comment", "---\nstatus: draft  # written\n---", 3, 1, "comment"},
		{"list item map", "---\nopenapi_tags:\n  - x: y\n---", 4, 1, "scalars"},
		{"quoted colon is fine", "---\ntitle: \"Ticket: lifecycle\"\n---", 3, 0, ""},
		{"quoted list item with colon is fine", "---\nalias:\n  - \"x: y\"\n---", 4, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, start, probs := parseFrontmatter(lines(tc.src))
			if start != tc.wantStart {
				t.Errorf("start %d want %d", start, tc.wantStart)
			}
			if len(probs) != tc.wantProbs {
				t.Fatalf("probs %+v want %d", probs, tc.wantProbs)
			}
			if tc.probSub != "" && !strings.Contains(probs[0].Msg, tc.probSub) {
				t.Errorf("msg %q lacks %q", probs[0].Msg, tc.probSub)
			}
		})
	}
}

func TestParseFrontmatterValues(t *testing.T) {
	fm, _, _ := parseFrontmatter(lines("---\ntitle: T\nreviewed_by: \"\"\nmigrations:\n  - \"000001\"\n  - 000002\nopenapi_tags: [Tickets, \"Single sign-on\"]\n---"))
	if fm.Scalars["title"].Text != "T" || fm.Scalars["title"].Quoted {
		t.Errorf("title: %+v", fm.Scalars["title"])
	}
	if !fm.Scalars["reviewed_by"].Quoted {
		t.Errorf("reviewed_by should be quoted")
	}
	m := fm.Lists["migrations"]
	if len(m) != 2 || !m[0].Quoted || m[1].Quoted {
		t.Errorf("migrations: %+v", m)
	}
	if got := fm.Lists["openapi_tags"]; len(got) != 2 || got[1].Text != "Single sign-on" {
		t.Errorf("openapi_tags: %+v", got)
	}
}

const chapterFM = `---
title: Ticket lifecycle
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 0123456789abcdef0123456789abcdef01234567
reviewed_by: ""
code_sources: []
design_sections: []
migrations: ["000001"]
openapi_tags: []
---`

func TestValidateFrontmatter(t *testing.T) {
	cases := []struct {
		name string
		from string
		subs []string // replacements applied in pairs: old, new
		want string   // substring of a problem, "" for none
	}{
		{"valid chapter", chapterFM, nil, ""},
		{"template needs only base keys", "---\ntitle: \"{{title}}\"\ntype: template\narea: meta\nstatus: draft\nverified_at: 0123456789abcdef0123456789abcdef01234567\nreviewed_by: \"\"\n---", nil, ""},
		{"chapter needs owner_area", chapterFM, []string{"owner_area: backend\n", ""}, "owner_area"},
		{"bad status", chapterFM, []string{"status: draft", "status: done"}, "status"},
		{"bad type", chapterFM, []string{"type: chapter", "type: essay"}, "type"},
		{"bad area", chapterFM, []string{"area: features", "area: stuff"}, "area"},
		{"short sha", chapterFM, []string{"0123456789abcdef0123456789abcdef01234567", "0123456"}, "verified_at"},
		{"unquoted migration", chapterFM, []string{"[\"000001\"]", "[000001]"}, "quoted"},
		{"scalar where list wanted", chapterFM, []string{"openapi_tags: []", "openapi_tags: Tickets"}, "list"},
		{"unknown key", chapterFM, []string{"reviewed_by", "reviewd_by"}, "unknown key"},
		{"bad reviewed_by", chapterFM, []string{"reviewed_by: \"\"", "reviewed_by: bob"}, "reviewed_by"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.from
			for i := 0; i+1 < len(tc.subs); i += 2 {
				if !strings.Contains(src, tc.subs[i]) {
					t.Fatalf("fixture text %q not found", tc.subs[i])
				}
				src = strings.Replace(src, tc.subs[i], tc.subs[i+1], 1)
			}
			fm, _, probs := parseFrontmatter(lines(src))
			probs = append(probs, validateFrontmatter(fm)...)
			if tc.want == "" {
				if len(probs) != 0 {
					t.Fatalf("unexpected problems %+v", probs)
				}
				return
			}
			for _, p := range probs {
				if strings.Contains(p.Msg, tc.want) {
					return
				}
			}
			t.Fatalf("no problem containing %q in %+v", tc.want, probs)
		})
	}
}

func TestParseFrontmatterHasNoNilSlices(t *testing.T) {
	fm, _, _ := parseFrontmatter(lines(chapterFM))
	if !reflect.DeepEqual(fm.Lists["code_sources"], []Value{}) {
		t.Errorf("empty list should be non-nil empty slice")
	}
}

// TestUnverifiedTermsOnlyOnGlossary: the glossary may list unverified terms; no other note may.
func TestUnverifiedTermsOnlyOnGlossary(t *testing.T) {
	glossary := "---\ntitle: Glossary\ntype: glossary\narea: overview\nstatus: draft\nverified_at: 0123456789abcdef0123456789abcdef01234567\nreviewed_by: \"\"\nunverified_terms:\n  - \"Restricted session (unverified)\"\n---"
	fm, _, probs := parseFrontmatter(lines(glossary))
	probs = append(probs, validateFrontmatter(fm)...)
	if len(probs) != 0 {
		t.Fatalf("glossary with unverified_terms: %+v", probs)
	}
	chapter := strings.Replace(chapterFM, "reviewed_by: \"\"", "reviewed_by: \"\"\nunverified_terms:\n  - \"x\"", 1)
	fm, _, probs = parseFrontmatter(lines(chapter))
	probs = append(probs, validateFrontmatter(fm)...)
	found := false
	for _, p := range probs {
		found = found || strings.Contains(p.Msg, "only allowed on glossary")
	}
	if !found {
		t.Fatalf("chapter with unverified_terms must be refused: %+v", probs)
	}
}
