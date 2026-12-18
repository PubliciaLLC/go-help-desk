package main

import "testing"

func TestParseInventory(t *testing.T) {
	good := "# Inv\n\n| note | folder | moc | wp | model | type | status |\n|---|---|---|---|---|---|---|\n| home |  | (root) | A1 | Opus | home | draft |\n| glossary |  | moc-meta | A4 | Haiku | glossary | planned |\n"
	rows, probs := parseInventory(lines(good))
	if len(probs) != 0 || len(rows) != 2 {
		t.Fatalf("rows %+v probs %+v", rows, probs)
	}
	if rows[0].Note != "home" || rows[0].MOC != "(root)" || rows[0].Folder != "" || rows[1].Status != "planned" || rows[1].Line != 6 {
		t.Errorf("row values: %+v", rows)
	}
	cases := []struct {
		name string
		src  string
		want int
	}{
		{"wrong header", "| note | folder | moc |\n|---|---|---|\n| a | b | c |", 2},
		{"short row", "| note | folder | moc | wp | model | type | status |\n|---|---|---|---|---|---|---|\n| a | b | c |", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, probs := parseInventory(lines(tc.src))
			if len(probs) != tc.want {
				t.Fatalf("probs %+v", probs)
			}
		})
	}
}
