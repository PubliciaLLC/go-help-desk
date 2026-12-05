package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseSrcArg(t *testing.T) {
	cases := []struct {
		arg  string
		want srcRef
		err  bool
	}{
		{"a/b.go#Foo", srcRef{Path: "a/b.go", Symbol: "Foo"}, false},
		{"a/b.go#Service.Close", srcRef{Path: "a/b.go", Symbol: "Service.Close"}, false},
		{"db/000001_x.up.sql:12", srcRef{Path: "db/000001_x.up.sql", Line: 12}, false},
		{"a/c.test.ts#\"names, in order\"", srcRef{Path: "a/c.test.ts", Title: "names, in order"}, false},
		{"a/b.go", srcRef{}, true},
		{"a/b.go#", srcRef{}, true},
		{"../x.go#A", srcRef{}, true},
		{"a/../x.go#A", srcRef{}, true},
		{"a..b.go#A", srcRef{Path: "a..b.go", Symbol: "A"}, false},
		{"/abs.go#A", srcRef{}, true},
	}
	for _, tc := range cases {
		got, err := parseSrcArg(tc.arg)
		if (err != nil) != tc.err {
			t.Errorf("%q: err %v want err %v", tc.arg, err, tc.err)
			continue
		}
		if !tc.err && !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %+v want %+v", tc.arg, got, tc.want)
		}
	}
}

func TestTestRefProblem(t *testing.T) {
	cases := []struct {
		name string
		ref  srcRef
		want string // substring of the problem, "" for none
	}{
		{"go test func", srcRef{Path: "a/ticket_test.go", Symbol: "TestClose"}, ""},
		{"go benchmark", srcRef{Path: "a/ticket_test.go", Symbol: "BenchmarkClose"}, ""},
		{"go fuzz", srcRef{Path: "a/ticket_test.go", Symbol: "FuzzClose"}, ""},
		{"go example", srcRef{Path: "a/ticket_test.go", Symbol: "ExampleClose"}, ""},
		{"go bare Test", srcRef{Path: "a/ticket_test.go", Symbol: "Test"}, ""},
		{"Testing is not a test", srcRef{Path: "a/ticket_test.go", Symbol: "Testing"}, "not a Test"},
		{"plain func in go test file", srcRef{Path: "a/ticket_test.go", Symbol: "Close"}, "not a Test"},
		{"go test in non-test file", srcRef{Path: "a/ticket.go", Symbol: "TestClose"}, "_test.go"},
		{"go test by title", srcRef{Path: "a/ticket_test.go", Title: "x"}, "not a Test"},
		{"ts test by title", srcRef{Path: "frontend/src/lib/door.test.ts", Title: "names every door"}, ""},
		{"playwright under e2e", srcRef{Path: "e2e/login.ts", Title: "logs in"}, ""},
		{"ts test by symbol", srcRef{Path: "frontend/src/lib/door.test.ts", Symbol: "applyTheme"}, `#"title"`},
		{"ts file that is not a test", srcRef{Path: "frontend/src/lib/theme.ts", Title: "x"}, ".test. or .spec."},
		{"test by line", srcRef{Path: "a/ticket_test.go", Line: 3}, "not by line"},
		{"test in a markdown file", srcRef{Path: "docs/x.md", Symbol: "A"}, "Go or TypeScript test"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := testRefProblem(tc.ref)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("unexpected problem %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("problem %q lacks %q", got, tc.want)
			}
		})
	}
}

func TestParseOpenAPITags(t *testing.T) {
	src := "openapi: 3.0.3\ntags:\n  - name: Tickets\n    description: x\n  - name: \"Single sign-on\"\npaths:\n  /x:\n    get:\n      tags: [Tickets]\n"
	got := parseOpenAPITags(src)
	if len(got) != 2 || got[0].Name != "Tickets" || got[0].Line != 3 || got[1].Name != "Single sign-on" {
		t.Fatalf("got %+v", got)
	}
}

func TestTablesFromMigrations(t *testing.T) {
	files := []migFile{
		{"m/000001_a.up.sql", "CREATE TABLE tickets (id int);"},
		{"m/000002_b.up.sql", "create table if not exists ticket_followers (x int);"},
		{"m/000003_c.up.sql", "DROP TABLE tickets;"},
	}
	got := tablesFromMigrations(files)
	want := map[string]string{"ticket_followers": "m/000002_b.up.sql"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestMappedIn(t *testing.T) {
	cases := []struct {
		name string
		line string
		key  string
		want bool
	}{
		{"quoted", `- "Ticket Lifecycle" -> ticket-lifecycle`, "Ticket Lifecycle", true},
		{"backticked", "- `Custom Fields > Audit` -> x", "Custom Fields > Audit", true},
		{"table cell", "| Ticket Lifecycle | ticket-lifecycle |", "Ticket Lifecycle", true},
		{"prose only", "The Audit section is elsewhere.", "Audit", false},
	}
	for _, tc := range cases {
		if got := mappedIn(lines(tc.line), tc.key); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestParseErrorCategories(t *testing.T) {
	got, err := parseErrorCategories("structural")
	if err != nil || !got["verified-at"] || got["coverage"] || got["staleness"] {
		t.Fatalf("structural: %v %v", got, err)
	}
	got, err = parseErrorCategories("all")
	if err != nil || !got["coverage"] || !got["staleness"] {
		t.Fatalf("all: %v %v", got, err)
	}
	got, err = parseErrorCategories("coverage,staleness")
	if err != nil || len(got) != 2 {
		t.Fatalf("list: %v %v", got, err)
	}
	if _, err := parseErrorCategories("bogus"); err == nil {
		t.Fatal("want error for unknown category")
	}
}
