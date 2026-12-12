package main

import "testing"

// TestPackageNoteName: a Go package has a code-map note named pkg-<name>, where
// <name> is the package's folder name. Packages directly under backend/internal
// and backend/internal/domain take their folder name; backend/cmd/<x> takes
// cmd-<x> (the note pkg-cmd-server). Packages nested deeper (database stores,
// server/notify) are covered by their parent's note and have no note of their own.
func TestPackageNoteName(t *testing.T) {
	cases := []struct {
		dir  string
		want string
		ok   bool
	}{
		{"backend/internal/server", "pkg-server", true},
		{"backend/internal/domain/ticket", "pkg-ticket", true},
		{"backend/internal/dbgen", "pkg-dbgen", true},
		{"backend/cmd/server", "pkg-cmd-server", true},
		{"backend/internal/database/ticketstore", "", false},
		{"backend/internal/server/notify", "", false},
		{"backend/internal/domain", "", false},
		{"backend/internal", "", false},
		{"frontend/src/lib", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.dir, func(t *testing.T) {
			got, ok := packageNoteName(tc.dir)
			if ok != tc.ok || got != tc.want {
				t.Errorf("packageNoteName(%q) = %q, %v; want %q, %v", tc.dir, got, ok, tc.want, tc.ok)
			}
		})
	}
}
