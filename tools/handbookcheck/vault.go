package main

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Note is one markdown file in the vault.
type Note struct {
	Rel     string // slash path under the vault root, e.g. "30-features/ticket-lifecycle.md"
	Name    string // file name without .md
	Body    Body
	FM      Frontmatter
	FMProbs []problem
	Content string // the file as read, for generated files that must match
}

func (n *Note) scalar(k string) string {
	if v, ok := n.FM.Scalars[k]; ok {
		return v.Text
	}
	return ""
}

func newNote(rel, content string) *Note {
	lines := splitLines(content)
	fm, start, probs := parseFrontmatter(lines)
	return &Note{
		Rel:     rel,
		Name:    strings.TrimSuffix(path.Base(rel), ".md"),
		Content: content,
		Body:    parseBody(lines, start),
		FM:      fm,
		FMProbs: probs,
	}
}

// loadVault reads every .md file under root, skipping hidden folders and _inbox.
func loadVault(root string) ([]*Note, error) {
	var notes []*Note
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "_inbox") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".md") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		notes = append(notes, newNote(filepath.ToSlash(rel), string(data)))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].Rel < notes[j].Rel })
	return notes, nil
}
