package server_test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The REST matrix (DESIGN H5.3, H5.4; contract R.16): every caller sends every
// key of RouteCaps in the base profile, and in each profile the keys that profile
// has something to say about; the class of each answer and the keys of its body
// are the rows of testdata/parity/rest.golden.
//
// The plan (parityRestPlan) is data, with no database behind it, so that the
// golden's completeness is held by a test that sends nothing: a row exists for
// every caller x key x applicable profile and none is stale.

// parityRestGolden is the committed golden of the REST matrix.
var parityRestGolden = "testdata/parity/rest.golden"

// parityPlanned is one cell of the matrix.
type parityPlanned struct {
	Caller  parityCaller
	Key     string
	Profile string
}

func (p parityPlanned) id() string { return p.Key + "\t" + p.Caller.ID + "\t" + p.Profile }

// parityRequesterClass is the callers whose every read is checked in every
// profile (H5.3: "every read row of anon, guest, req, req_oauth" catches the #711
// bug class): a profile can change what a caller with no more than a requester's
// rights is told.
func parityRequesterClass(c parityCaller) bool {
	switch c.ID {
	case "anon", "guest", "req", "oauth_user_role", "req_oauth":
		return true
	}
	return strings.HasPrefix(c.ID, "req_oauth/")
}

// parityIsRead is whether a key reads (GET), variants included.
func parityIsRead(key string) bool {
	route, _ := capability.SplitKey(key)
	return strings.HasPrefix(route, "GET ")
}

// parityProfileSelection is the keys caller c sends in a profile other than the
// base (H5.3):
//
//   - the keys the profile has a gate on, for the caller's persona
//     (parityProfileKeys), and for a caller with no credential the guest's too,
//     since two routes read it as the Guest column (AnonymousAs) and the guest
//     routes answer it;
//   - every GET key, for the requester class (the #711 class);
//   - in scope_on, every key that reads tickets (parityProfileKeys has them for
//     every persona, which is what holds a requester and the administrator to
//     what enforcement must not change), and for staff@out the keys under a ticket.
func parityProfileSelection(c parityCaller, profile string) []string {
	if c.Out {
		if profile != "scope_on" {
			return nil // the base is where staff@out sends every key; elsewhere it is staff
		}
		var out []string
		for _, key := range parityRouteKeys() {
			if _, skipped := harnessSkips[key]; !skipped && capability.ObjectChecked(key) {
				out = append(out, key)
			}
		}
		return out
	}
	set := map[string]bool{}
	for _, k := range parityProfileKeys(profile, c.Persona) {
		set[k] = true
	}
	if c.Persona == capability.Anonymous {
		for _, k := range parityProfileKeys(profile, capability.Guest) {
			set[k] = true
		}
	}
	if parityRequesterClass(c) {
		for _, k := range parityRouteKeys() {
			if parityIsRead(k) {
				set[k] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		if _, skipped := harnessSkips[k]; !skipped {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// parityRestPlan is every cell of the REST matrix, base first, then each profile
// in the table's order. mcp_off is the MCP matrix's: no REST key reads the switch.
func parityRestPlan() []parityPlanned {
	var plan []parityPlanned
	for _, c := range parityCallers() {
		for _, key := range parityRouteKeys() {
			if _, skipped := harnessSkips[key]; !skipped {
				plan = append(plan, parityPlanned{c, key, capability.BaseProfile})
			}
		}
	}
	for _, p := range capability.Profiles {
		if p.Name == "mcp_off" {
			continue
		}
		for _, c := range parityCallers() {
			for _, key := range parityProfileSelection(c, p.Name) {
				plan = append(plan, parityPlanned{c, key, p.Name})
			}
		}
	}
	return plan
}

// parityHalfAnswer is what the router says to the half-signed-in session (an
// account that owes its second factor): 403 mfa_required on every route that asks
// for a session, except the routes that are how it gets out of that state, which
// answer it as any session (the second-factor routes, enrolment and the passkeys
// beside it, "outside RequireMFA" on purpose: routes.go meRouter, so that
// somebody compelled to enrol can finish, and logout), and the routes that read
// no session at all (public and guest). It returns what is wrong, "" for nothing.
func parityHalfAnswer(key, class string) string {
	route, _ := capability.SplitKey(key)
	switch parityRouteClass[route] {
	case "public", "guest":
		return ""
	}
	switch route {
	case "POST /api/v1/auth/local/mfa/verify", "POST /api/v1/auth/local/passkey/start", "POST /api/v1/auth/local/passkey/finish",
		"POST /api/v1/auth/local/logout":
		return ""
	}
	if strings.Contains(route, "/me/mfa/enroll") || strings.Contains(route, "/me/passkeys") {
		return ""
	}
	if class != "403:mfa_required" {
		return fmt.Sprintf("the half-signed-in session was answered %s on %s, not 403:mfa_required", class, route)
	}
	return ""
}

// parityArrange is what a key needs done to the database inside its row, before
// the request, for the request to be one the caller can make: it runs between the
// savepoint's statements, so the next row does not see it. A guest may follow up
// only a Closed ticket, and the guest caller's ticket is the open one the other
// guest rows (a reply) need.
var parityArrange = map[string]func(e *parityEnv){
	"POST /api/v1/guest/follow-up": func(e *parityEnv) {
		admin := ticket.Actor{UserID: &e.h.adminID, Role: user.RoleAdmin}
		require.NoError(e.t, e.h.ticketSvc.Close(context.Background(), e.fx.guestTicket, admin))
	},
}

// parityRowOf is e.row, with the key's arrangement made inside the savepoint.
func parityRowOf(e *parityEnv, c parityCaller, key, profile string) (parityRow, parityResult, bool) {
	arrange, ok := parityArrange[key]
	if !ok {
		return e.row(c, key, profile)
	}
	pr, ok := parityRequest(key, c, e.fx)
	if !ok {
		return parityRow{}, parityResult{}, false
	}
	var res parityResult
	e.savepointed(func() {
		arrange(e)
		res = e.send(c, pr)
	})
	if e.undoDisk() {
		e.diskRows = append(e.diskRows, key)
	}
	e.spent.Rows++
	class, _ := parityClassify(res.Status, res.Body)
	return parityRow{Route: key, Caller: c.ID, Profile: profile, Class: class, Keys: parityKeys(res.ContentType, res.Body)}, res, true
}

// parityRestRun sends the plan and returns its rows and what the guards say of
// each, keyed as parityKnownDisagreements is.
func parityRestRun(e *parityEnv) (rows []parityRow, flagged map[string][]string) {
	flagged = map[string][]string{}
	byProfile := map[string][]parityPlanned{}
	var order []string
	for _, p := range parityRestPlan() {
		if _, seen := byProfile[p.Profile]; !seen {
			order = append(order, p.Profile)
		}
		byProfile[p.Profile] = append(byProfile[p.Profile], p)
	}
	for _, profile := range order {
		e.withProfile(profile, func() {
			for _, p := range byProfile[profile] {
				row, res, ok := parityRowOf(e, p.Caller, p.Key, profile)
				if !ok {
					e.t.Errorf("%s is in the plan and was not sent", p.id())
					continue
				}
				rows = append(rows, row)
				var bad []string
				class := parityStatusClass(row.Class)
				if p.Caller.ID == "half" {
					if m := parityHalfAnswer(p.Key, class); m != "" {
						bad = append(bad, m)
					}
				} else {
					bad = parityGuard(p.Caller, p.Key, profile, class, parityErrorCode(res.Body))
				}
				bad = append(bad, parityBodyFault(p.Caller, p.Key, profile, class)...)
				if len(bad) > 0 {
					flagged[parityDisagreement(p.Caller, p.Key, profile)] = bad
				}
			}
		})
	}
	return rows, flagged
}

// TestParityMatrix_REST sends the whole plan, holds each row to the leak guard
// and to the body-fault guard, and compares the rows with rest.golden.
func TestParityMatrix_REST(t *testing.T) {
	e, cleanup := newParityMatrixEnv(t)
	defer cleanup()

	before := e.rowCounts()
	start := time.Now()
	rows, flagged := parityRestRun(e)
	took := time.Since(start)
	t.Logf("REST matrix: %d rows in %v (%.0f rows/s); requests %v, savepoints %v; rows that wrote to disk: %v",
		len(rows), took, float64(len(rows))/took.Seconds(), e.spent.Requests, e.spent.Savepoint, e.diskRows)

	require.Equal(t, before, e.rowCounts(), "a row left a trace in the database")
	require.Equal(t, e.disk.state, e.disk.read(t), "a row left a trace on disk")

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
		t.Errorf("rest.golden differs from what the server answers (-update-parity to regenerate):\n%s", joinLines(diff))
	}
}

// TestParityMatrix_RESTGoldenIsComplete holds the golden to the plan with no
// request sent: a row for every caller x key x applicable profile, and none that
// no cell of the plan asks for.
func TestParityMatrix_RESTGoldenIsComplete(t *testing.T) {
	want, err := readParityGolden(parityRestGolden)
	require.NoError(t, err)
	have := map[string]bool{}
	for _, r := range want {
		have[r.id()] = true
	}
	planned := map[string]bool{}
	for _, p := range parityRestPlan() {
		planned[p.id()] = true
		if !have[p.id()] {
			t.Errorf("no golden row for %s", strings.ReplaceAll(p.id(), "\t", " | "))
		}
	}
	for _, r := range want {
		if !planned[r.id()] {
			t.Errorf("a stale golden row: %s", strings.ReplaceAll(r.id(), "\t", " | "))
		}
	}
	require.Len(t, planned, len(parityRestPlan()), "the plan sends a cell twice")
}

// TestParityMatrix_RESTPlanShape pins what the plan is made of, apart from the
// golden: the base is the full cross product of callers and keys that are not
// skipped, and each profile holds the selection H5.3 gives it.
func TestParityMatrix_RESTPlanShape(t *testing.T) {
	keys := 0
	for _, k := range parityRouteKeys() {
		if _, skipped := harnessSkips[k]; !skipped {
			keys++
		}
	}
	base := map[string]int{}
	profiles := map[string]map[string]int{}
	for _, p := range parityRestPlan() {
		if p.Profile == capability.BaseProfile {
			base[p.Caller.ID]++
			continue
		}
		if profiles[p.Profile] == nil {
			profiles[p.Profile] = map[string]int{}
		}
		profiles[p.Profile][p.Caller.ID]++
	}
	callers := parityCallers()
	require.Len(t, base, len(callers))
	for _, c := range callers {
		require.Equal(t, keys, base[c.ID], "%s sends every key in the base", c.ID)
	}
	require.NotContains(t, profiles, "mcp_off", "no REST key reads the MCP switch")
	for _, p := range capability.Profiles {
		if p.Name == "mcp_off" {
			continue
		}
		get := 0
		for _, k := range parityRouteKeys() {
			if _, skipped := harnessSkips[k]; !skipped && parityIsRead(k) {
				get++
			}
		}
		for _, id := range []string{"anon", "guest", "req", "oauth_user_role"} {
			require.GreaterOrEqual(t, profiles[p.Name][id], get, "%s reads every GET key in %s", id, p.Name)
		}
	}
	// scope_on: every key that reads tickets, for the staff callers, and staff@out
	// the keys under a ticket.
	for _, id := range []string{"staff", "staff_key:tickets:read", "oauth", "admin"} {
		for _, k := range parityRouteKeys() {
			if !parityTicketReading(k) {
				continue
			}
			if _, skipped := harnessSkips[k]; skipped {
				continue
			}
			require.Contains(t, parityProfileSelection(mustCallerE(id), "scope_on"), k, "%s sends %s in scope_on", id, k)
		}
	}
	for _, k := range parityRouteKeys() {
		if _, skipped := harnessSkips[k]; !skipped && capability.ObjectChecked(k) {
			require.Contains(t, parityProfileSelection(mustCallerE("staff@out"), "scope_on"), k)
		}
	}
	require.Empty(t, parityProfileSelection(mustCallerE("staff@out"), "guests_on"))
}
