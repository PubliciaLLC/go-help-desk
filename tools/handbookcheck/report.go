package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// Categories of findings. Structural ones are errors by default; coverage and
// staleness are warnings until the coverage phase closes.
var allCategories = []string{"frontmatter", "names", "markdown", "links", "refs", "citations", "rules",
	"inventory", "source-map", "status-board", "toc", "index", "verified-at", "images", "coverage", "staleness", "pr"}

var warningOnly = map[string]bool{"coverage": true, "staleness": true, "pr": true}

// parseErrorCategories turns the -errors flag into the set of categories that
// are errors. Tokens: "structural" (everything but coverage and staleness),
// "all", or category names, comma separated.
func parseErrorCategories(s string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, tok := range strings.Split(s, ",") {
		tok = strings.TrimSpace(tok)
		switch {
		case tok == "":
		case tok == "structural":
			for _, c := range allCategories {
				if !warningOnly[c] {
					out[c] = true
				}
			}
		case tok == "all":
			for _, c := range allCategories {
				out[c] = true
			}
		case contains(allCategories, tok):
			out[tok] = true
		default:
			return nil, fmt.Errorf("unknown error category %q (want structural, all, or one of %s)",
				tok, strings.Join(allCategories, ", "))
		}
	}
	return out, nil
}

// Issue is one finding. Severity is "error" or "warning".
type Issue struct {
	File, Category, Severity, Msg string
	Line                          int
}

// Report collects findings and counts for a run.
type Report struct {
	Issues         []Issue
	errCats        map[string]bool
	Notes          int
	PlannedLinks   int
	DesignHeadings int
	Citations      int
}

func newReport(errCats map[string]bool) *Report {
	return &Report{errCats: errCats}
}

// add records a finding. The severity comes from the category and the -errors flag.
func (r *Report) add(file string, line int, cat, format string, args ...any) {
	if line < 1 {
		line = 1
	}
	sev := "warning"
	if r.errCats[cat] {
		sev = "error"
	}
	r.Issues = append(r.Issues, Issue{File: file, Line: line, Category: cat, Severity: sev,
		Msg: fmt.Sprintf(format, args...)})
}

// Errors and Warnings count the findings by severity.
func (r *Report) Errors() int   { return r.count("error") }
func (r *Report) Warnings() int { return r.count("warning") }

func (r *Report) count(sev string) int {
	n := 0
	for _, i := range r.Issues {
		if i.Severity == sev {
			n++
		}
	}
	return n
}

// WriteSummary writes the findings as markdown, for the GitHub step summary.
func (r *Report) WriteSummary(w io.Writer) {
	fmt.Fprintf(w, "## Handbook check\n\n")
	fmt.Fprintf(w, "| errors | warnings | notes | citations checked | DESIGN.md headings |\n|---|---|---|---|---|\n")
	fmt.Fprintf(w, "| %d | %d | %d | %d | %d |\n\n", r.Errors(), r.Warnings(), r.Notes, r.Citations, r.DesignHeadings)
	if len(r.Issues) == 0 {
		fmt.Fprintf(w, "No findings.\n\n")
		return
	}
	for _, i := range sortedIssues(r.Issues) {
		fmt.Fprintf(w, "- **%s** `%s:%d` [%s] %s\n", i.Severity, i.File, i.Line, i.Category, i.Msg)
	}
	fmt.Fprintf(w, "\n")
}

func sortedIssues(in []Issue) []Issue {
	iss := append([]Issue(nil), in...)
	sort.SliceStable(iss, func(i, j int) bool {
		if iss[i].File != iss[j].File {
			return iss[i].File < iss[j].File
		}
		return iss[i].Line < iss[j].Line
	})
	return iss
}

// Write prints the findings sorted by file and line, then a summary line.
func (r *Report) Write(w io.Writer) {
	for _, i := range sortedIssues(r.Issues) {
		fmt.Fprintf(w, "%s:%d: %s: [%s] %s\n", i.File, i.Line, i.Severity, i.Category, i.Msg)
	}
	fmt.Fprintf(w, "handbookcheck: %d errors, %d warnings, %d links to planned notes (not errors), %d notes, %d citations checked, %d DESIGN.md headings\n",
		r.Errors(), r.Warnings(), r.PlannedLinks, r.Notes, r.Citations, r.DesignHeadings)
}
