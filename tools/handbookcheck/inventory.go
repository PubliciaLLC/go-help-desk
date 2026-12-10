package main

import (
	"fmt"
	"regexp"
	"strings"
)

// InvRow is one row of _meta/note-inventory.md.
type InvRow struct {
	Line                                       int
	Note, Folder, MOC, WP, Model, Type, Status string
}

var invHeader = []string{"note", "folder", "moc", "wp", "model", "type", "status"}

var separatorCell = regexp.MustCompile(`^:?-+:?$`)

// parseInventory reads the inventory table. Every row must have the seven columns.
func parseInventory(lines []string) ([]InvRow, []problem) {
	var rows []InvRow
	var probs []problem
	seenHeader := false
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if !strings.HasPrefix(t, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(t, "|"), "|")
		for j := range cells {
			cells[j] = strings.TrimSpace(cells[j])
		}
		ln := i + 1
		if !seenHeader {
			seenHeader = true
			if strings.Join(cells, "|") != strings.Join(invHeader, "|") {
				probs = append(probs, problem{ln, "inventory header must be: " + strings.Join(invHeader, " | ")})
			}
			continue
		}
		if allSeparators(cells) {
			continue
		}
		if len(cells) != len(invHeader) {
			probs = append(probs, problem{ln, fmt.Sprintf("inventory row has %d cells, want %d", len(cells), len(invHeader))})
			continue
		}
		if cells[0] == "" {
			probs = append(probs, problem{ln, "inventory row has no note name"})
			continue
		}
		rows = append(rows, InvRow{Line: ln, Note: cells[0], Folder: cells[1], MOC: cells[2],
			WP: cells[3], Model: cells[4], Type: cells[5], Status: cells[6]})
	}
	if !seenHeader {
		probs = append(probs, problem{1, "no inventory table found"})
	}
	return rows, probs
}

func allSeparators(cells []string) bool {
	for _, c := range cells {
		if !separatorCell.MatchString(c) {
			return false
		}
	}
	return true
}
