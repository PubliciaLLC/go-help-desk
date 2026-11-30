package server_test

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// The timing spike (DESIGN H5.4: "WP-H-b starts by timing one caller (staff) x all
// the routes") and the first golden. One caller, the staff session, sends every
// key of RouteCaps in the base profile; staff@out sends the keys under a ticket in
// the profile that enforces scope; staff sends the keys a profile opens a gate on,
// in that profile. Each row goes through the leak guard. R.15 has the numbers and
// what they decided.

// parityRestGolden is the committed golden of the REST matrix. In step 1 it holds
// the spike's rows; step 2b regenerates it with every caller.
var parityRestGolden = filepath.Join("testdata", "parity", "rest.golden")

// paritySpikeCallers is who the spike runs.
var paritySpikeCallers = []string{"staff"}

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

// paritySpike runs the spike rows and returns them with what the guard says of
// each, keyed as parityKnownDisagreements is.
func paritySpike(e *parityEnv) (rows []parityRow, flagged map[string][]string) {
	flagged = map[string][]string{}
	run := func(c parityCaller, key, profile string) {
		row, res, ok := e.row(c, key, profile)
		if !ok {
			return
		}
		rows = append(rows, row)
		if bad := parityGuard(c, key, profile, row.Class, parityErrorCode(res.Body)); len(bad) > 0 {
			flagged[parityDisagreement(c, key, profile)] = bad
		}
	}
	for _, id := range paritySpikeCallers {
		c := mustCallerE(id)
		for _, key := range parityRouteKeys() {
			run(c, key, capability.BaseProfile)
		}
		for _, p := range capability.Profiles {
			if p.Name == "mcp_off" {
				continue // no REST key: the MCP matrix runs it
			}
			keys := parityProfileKeys(p.Name, c.Persona)
			if len(keys) == 0 {
				continue
			}
			e.withProfile(p.Name, func() {
				for _, key := range keys {
					run(c, key, p.Name)
				}
			})
		}
	}
	out := mustCallerE("staff@out")
	e.withProfile("scope_on", func() {
		for _, key := range parityRouteKeys() {
			if capability.ObjectChecked(key) {
				run(out, key, "scope_on")
			}
		}
	})
	return rows, flagged
}

func mustCallerE(id string) parityCaller {
	c, ok := parityCallerByID(id)
	if !ok {
		panic("no caller " + id)
	}
	return c
}

func TestParitySpike_StaffEveryRoute(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()

	start := time.Now()
	rows, flagged := paritySpike(e)
	took := time.Since(start)
	t.Logf("spike: %d rows in %v (%.0f rows/s); requests %v, savepoints %v", len(rows), took,
		float64(len(rows))/took.Seconds(), e.spent.Requests, e.spent.Savepoint)

	for _, k := range sortedKeys(flagged) {
		if _, known := parityKnownDisagreements[k]; known {
			continue
		}
		t.Errorf("the golden and the table disagree, and nothing says why: %s: %v", k, flagged[k])
	}
	for _, k := range sortedKeys(parityKnownDisagreements) {
		if _, still := flagged[k]; !still {
			t.Errorf("%s is listed as a disagreement and the guard no longer flags it: take it out of the list", k)
		}
	}

	if *updateParity {
		require.NoError(t, writeParityGolden(parityRestGolden, rows))
		return
	}
	want, err := readParityGolden(parityRestGolden)
	require.NoError(t, err, "no golden: run with -update-parity")
	if diff := diffParityRows(want, rows); len(diff) > 0 {
		t.Errorf("rest.golden differs from what the server answers (-update-parity to regenerate):\n%s", fmt.Sprint(joinLines(diff)))
	}
}

func joinLines(ss []string) string {
	sort.Strings(ss)
	out := ""
	for _, s := range ss {
		out += s + "\n"
	}
	return out
}
