package server_test

import (
	"sort"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// The timing spike (DESIGN H5.4) ran one caller over every key to decide whether
// the cross product could be committed (R.15: it can). Step 2b replaced it with
// the matrix itself (parity_rest_test.go); what is left here are the two key
// selectors it defined, which the matrix and later guards use.

// parityTicketReading is whether a key reads tickets, which scope enforcement
// narrows: the list and everything under a ticket, and the counts and reports
// that are computed over the tickets a caller may see.
func parityTicketReading(key string) bool {
	route, _ := capability.SplitKey(key)
	_, path, _ := strings.Cut(route, " ")
	for _, p := range []string{"/api/v1/tickets", "/api/v1/dashboard", "/api/v1/statuses", "/api/v1/reports/kpi"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// parityProfileKeys is the keys a profile has something to say about for a
// persona: those with a cell whose gate the profile opens or closes (GateOpen
// differs from the base for the persona), and, in scope_on, every key that reads
// tickets (the object check and the list's scope are what enforcement turns on).
func parityProfileKeys(profile string, p capability.Persona) []string {
	var out []string
	for _, key := range parityRouteKeys() {
		route, variant := capability.SplitKey(key)
		rules, ok := parityCells(key, route, variant, p)
		if !ok {
			continue
		}
		hit := profile == "scope_on" && parityTicketReading(key)
		for _, r := range rules {
			if r.Gate != "" && capability.GateOpen(profile, r.Gate, p) != capability.GateOpen(capability.BaseProfile, r.Gate, p) {
				hit = true
			}
		}
		if hit {
			out = append(out, key)
		}
	}
	return out
}

func mustCallerE(id string) parityCaller {
	c, ok := parityCallerByID(id)
	if !ok {
		panic("no caller " + id)
	}
	return c
}

func joinLines(ss []string) string {
	sort.Strings(ss)
	out := ""
	for _, s := range ss {
		out += s + "\n"
	}
	return out
}
