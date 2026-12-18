// Command handbookcheck checks the Go Help Desk handbook vault: frontmatter,
// links, citations at verified_at, the inventory, coverage and staleness.
//
// Usage:
//
//	go run ./tools/handbookcheck -root docs/handbook -repo . -base origin/v1.3.0-beta
//
// -import-shots DIR instead copies a screenshot capture run into the vault's
// assets/screenshots folder; see importshots.go.
//
// Exit status is 1 when any finding is an error. Structural categories are
// errors by default; -errors all (or a list such as coverage,staleness) promotes
// more. The check exits 2 when it cannot run at all.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// appendTo appends what write produces to the named file, creating it if needed.
func appendTo(name string, write func(io.Writer)) error {
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	write(f)
	return f.Close()
}

func main() {
	root := flag.String("root", "docs/handbook", "handbook vault folder")
	repoDir := flag.String("repo", ".", "git repository root (DESIGN.md, code and migrations are read here)")
	base := flag.String("base", "origin/v1.3.0-beta", "branch that every verified_at must be an ancestor of")
	head := flag.String("head", "HEAD", "commit that staleness is measured against")
	errs := flag.String("errors", "structural", "categories that fail: structural, all, or a comma list of categories")
	changed := flag.String("changed-from", "", "pull request base ref: prompt for notes whose code the PR changes (base...HEAD)")
	summary := flag.String("summary", "", "file to append a markdown summary to; set to $GITHUB_STEP_SUMMARY in CI")
	writeMap := flag.Bool("write-source-map", false, "regenerate _meta/source-map.md from code_sources before checking")
	writeBoard := flag.Bool("write-status-board", false, "regenerate _meta/status-board.md from the notes before checking")
	writeTOC := flag.Bool("write-toc", false, "regenerate toc.md (table of contents) from home and the maps of content before checking")
	writeIndex := flag.Bool("write-index", false, "regenerate index.md from titles, aliases, the glossary and the index sources before checking")
	importDir := flag.String("import-shots", "", "import a screenshot capture run (its manifest.txt, png/ and source.txt) into the vault's assets/screenshots, then exit")
	flag.Parse()

	if *importDir != "" {
		res, err := importShots(*root, *importDir)
		var refused *importRefusal
		if errors.As(err, &refused) {
			fmt.Fprintln(os.Stderr, "handbookcheck: import refused, nothing written:")
			for _, p := range refused.Problems {
				fmt.Fprintln(os.Stderr, "  "+p)
			}
			os.Exit(1)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "handbookcheck:", err)
			os.Exit(2)
		}
		res.Write(os.Stdout)
		return
	}

	cats, err := parseErrorCategories(*errs)
	if err != nil {
		fmt.Fprintln(os.Stderr, "handbookcheck:", err)
		os.Exit(2)
	}
	rep, err := run(Options{Root: *root, Repo: *repoDir, Base: *base, Head: *head, Errors: cats,
		ChangedFrom: *changed, WriteSourceMap: *writeMap, WriteTOC: *writeTOC, WriteIndex: *writeIndex, WriteStatusBoard: *writeBoard})
	if err != nil {
		fmt.Fprintln(os.Stderr, "handbookcheck:", err)
		os.Exit(2)
	}
	if *summary != "" {
		if err := appendTo(*summary, rep.WriteSummary); err != nil {
			fmt.Fprintln(os.Stderr, "handbookcheck:", err)
			os.Exit(2)
		}
	}
	rep.Write(os.Stdout)
	if rep.Errors() > 0 {
		os.Exit(1)
	}
}
