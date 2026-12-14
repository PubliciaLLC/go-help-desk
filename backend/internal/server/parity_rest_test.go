package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The REST matrix (DESIGN, the route parity matrix): every caller sends every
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
// profile (H5.3: "every read row of anon, guest, req" on REST, and the requester
// connection callers on MCP, which mcpCells sends) catches the #711 bug class): a
// profile can change what a caller with no more than a requester's rights is told.
// A connection token is not here: REST answers it as it answers no credential.
func parityRequesterClass(c parityCaller) bool {
	switch c.ID {
	case "anon", "guest", "req", "oauth_user_role":
		return true
	}
	return false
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
//   - in every profile that enforces ticket scope, every key that reads tickets (parityProfileKeys has them for
//     every persona, which is what holds a requester and the administrator to
//     what enforcement must not change), and for staff@out the keys under a ticket;
//   - for req@other (a requester sent another requester's ticket), the keys under a
//     ticket in every profile.
func parityProfileSelection(c parityCaller, profile string) []string {
	if parityOnlyOnMCP(c) {
		// A connection token is a credential of /mcp: REST answers it as it answers a
		// caller with no credential in every profile, so its REST rows are the base's
		// (H5.3: "req_oauth on MCP").
		return nil
	}
	if c.Out {
		// The base is where every caller sends every key. Elsewhere staff@out is staff
		// except where scope is enforced (parityScopeEnforced), and req@other is not found for the ticket in any profile, so
		// the keys under a ticket are sent in all of them (R.21, S1).
		if !parityScopeEnforced(profile) && c.Persona != capability.Requester {
			return nil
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
	if c.ID == "cc" {
		// A signed-in copy is read as the CC column on every ticket key (PersonaFor), and
		// the copy switch changes those cells: every object-checked key is sent to it, and
		// the keys the CC column's own cells and Exceptions say something about.
		for _, key := range parityRouteKeys() {
			if _, skipped := harnessSkips[key]; !skipped && capability.ObjectChecked(key) {
				set[key] = true
			}
		}
		for _, k := range parityProfileKeys(profile, capability.CC) {
			set[k] = true
		}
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
	for _, c := range parityCallers() {
		for _, key := range paritySSOKeys() {
			plan = append(plan, parityPlanned{c, key, paritySSOProfile})
		}
	}
	return plan
}

// paritySSOProfile is the profile of the six sign-in routes the base cannot send: an
// identity provider is wired for them (TestParityMatrix_RESTSSO). It is no
// capability.Profile (no setting the table gates on is flipped) but a state of the
// server, and its rows are sent last, on an environment of their own, because the
// provider is loaded into the server's memory and no savepoint takes that back.
const paritySSOProfile = "sso_on"

// paritySSOKeys is the keys harnessSkips skips for want of an identity provider.
func paritySSOKeys() []string {
	var out []string
	for _, k := range parityRouteKeys() {
		if harnessSkips[k] == paritySSOWhy {
			out = append(out, k)
		}
	}
	return out
}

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

// parityProfileSaysSomething is whether a profile has anything to say about a gate for a
// persona: the answer flips from the base, or the profile sets a setting the gate reads
// (the answer may be the same and still be the one value that shows the cell does not
// admit what a neighbouring value would).
func parityProfileSaysSomething(profile, gate string, p capability.Persona) bool {
	return capability.GateOpen(profile, gate, p) != capability.GateOpen(capability.BaseProfile, gate, p) ||
		capability.ProfileTouches(profile, gate)
}

// parityProfileKeys is the keys a profile has something to say about for a
// persona:
//
//   - those with a cell whose gate the profile opens or closes (GateOpen differs
//     from the base for the persona) or sets a setting the gate reads
//     (parityProfileSaysSomething), the door's and a variant's: the profile that
//     exists to show a cell closed where another value would open it (closed_reopen_policy
//     "admin": the staff cell is closed in the base and closed here, and /reopen is
//     the row that shows it; R.21, S2) sends it;
//   - those whose BODY carries a capability the profile opens or closes (the audit
//     feed's diff and its follow entries: the door lets staff in either way, and
//     only the body changes);
//   - those an Exception holds for in the profile and not in the base (a departure
//     that exists only where a setting is on has to be sent there);
//   - in every profile that enforces ticket scope, every key that reads tickets (the object check and the list's
//     scope are what enforcement turns on).
func parityProfileKeys(profile string, p capability.Persona) []string {
	var out []string
	for _, key := range parityRouteKeys() {
		route, variant := capability.SplitKey(key)
		rules, ok := parityCells(key, route, variant, p)
		if !ok {
			continue
		}
		hit := parityScopeEnforced(profile) && parityTicketReading(key)
		for _, r := range rules {
			if r.Gate != "" && parityProfileSaysSomething(profile, r.Gate, p) {
				hit = true
			}
		}
		for _, c := range capability.BodyCaps(key) {
			if r, ok := capability.Lookup(c, p); ok && r.Gate != "" && parityProfileSaysSomething(profile, r.Gate, p) {
				hit = true
			}
		}
		for _, e := range capability.Exceptions {
			if e.Route == key && e.Holds(profile, p) && !e.Holds(capability.BaseProfile, p) {
				hit = true
			}
		}
		if hit {
			out = append(out, key)
		}
	}
	return out
}

// parityPlanPart is the part of the plan one test sends: the SSO rows or the rest.
func parityPlanPart(ssoRows bool) []parityPlanned {
	var out []parityPlanned
	for _, p := range parityRestPlan() {
		if (p.Profile == paritySSOProfile) == ssoRows {
			out = append(out, p)
		}
	}
	return out
}

// parityHalfAnswer is what the router says to the half-signed-in session (an
// account that owes its second factor): 403 mfa_required on every route that asks
// for a session, except the routes that are how it gets out of that state, which
// answer it as any session (the second-factor routes, enrolment and the passkeys
// beside it, "outside RequireMFA" on purpose: routes.go meRouter, so that
// somebody compelled to enrol can finish), and the routes that read no session at
// all (public, which includes logout, and guest). It returns what is wrong, "" for nothing.
func parityHalfAnswer(key, class string) string {
	route, _ := capability.SplitKey(key)
	switch parityRouteClass[route] {
	case "public", "guest":
		return ""
	}
	switch route {
	case "POST /api/v1/auth/local/mfa/verify", "POST /api/v1/auth/local/passkey/start", "POST /api/v1/auth/local/passkey/finish":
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
// savepoint's statements, so the next row does not see it. It is given the caller and
// the request, so that it can act on the ticket the request names.
//
//   - a guest may follow up only a Closed ticket, and the guest caller's ticket is the
//     open one the other guest rows (a reply) need: the guest's ticket is closed;
//   - "#second" is the follow-up a ticket already has one of (a ticket gets one,
//     R.21 M17): the first is made inside the row, by the same caller, and the row's
//     own request is the second;
//   - "#expired" is a write to a ticket that is Resolved and past the reopen window,
//     which only lifecycleAllowsReply reads (a Closed ticket is refused again by the
//     locked row, so it cannot tell the first check from the second; R.21 M15, M33b,
//     M34b): the ticket the request names is made so;
//   - the guest's "#closed" is the guest's ticket closed (the requester's is the
//     fixture's Closed ticket: parityTicket); a copy's link closes its own ticket, tkIn.
var parityArrange = map[string]func(e *parityEnv, c parityCaller, pr parityReq){
	"POST /api/v1/guest/follow-up": func(e *parityEnv, c parityCaller, pr parityReq) { parityCloseTicket(e, parityLinkTicket(e, c)) },
	"POST /api/v1/guest/follow-up#second": func(e *parityEnv, c parityCaller, pr parityReq) {
		parityCloseTicket(e, parityLinkTicket(e, c))
		e.send(c, pr)
	},
	"POST /api/v1/tickets/{id}/follow-up#second": func(e *parityEnv, c parityCaller, pr parityReq) { e.send(c, pr) },
	"POST /api/v1/guest/replies#closed":          func(e *parityEnv, c parityCaller, pr parityReq) { parityCloseTicket(e, parityLinkTicket(e, c)) },
	"POST /api/v1/guest/attachments#closed":      func(e *parityEnv, c parityCaller, pr parityReq) { parityCloseTicket(e, parityLinkTicket(e, c)) },
	"POST /api/v1/guest/replies#expired":         func(e *parityEnv, c parityCaller, pr parityReq) { parityExpireTicket(e, parityLinkTicket(e, c)) },
	"POST /api/v1/guest/attachments#expired":     func(e *parityEnv, c parityCaller, pr parityReq) { parityExpireTicket(e, parityLinkTicket(e, c)) },
	"POST /api/v1/tickets/{id}/replies#expired": func(e *parityEnv, c parityCaller, pr parityReq) {
		parityExpireTicket(e, parityPathTicket(e, pr))
	},
	"POST /api/v1/tickets/{id}/attachments#expired": func(e *parityEnv, c parityCaller, pr parityReq) {
		parityExpireTicket(e, parityPathTicket(e, pr))
	},
}

// parityLinkTicket is the ticket a guest link names: a copy's link names the account's
// ticket it is a copy of (tkIn), the guest's own link the guest's ticket.
func parityLinkTicket(e *parityEnv, c parityCaller) uuid.UUID {
	if c.ID == "cc_link" || c.ID == "cc_link_ro" {
		return e.fx.tkIn
	}
	return e.fx.guestTicket
}

// parityPathTicket is the ticket a /api/v1/tickets/<id>/... request names.
func parityPathTicket(e *parityEnv, pr parityReq) uuid.UUID {
	parts := strings.Split(pr.Path, "/")
	require.Greater(e.t, len(parts), 4, pr.Path)
	id, err := uuid.Parse(parts[4])
	require.NoError(e.t, err, pr.Path)
	return id
}

func parityCloseTicket(e *parityEnv, id uuid.UUID) {
	admin := ticket.Actor{UserID: &e.h.adminID, Role: user.RoleAdmin}
	require.NoError(e.t, e.h.ticketSvc.Close(context.Background(), id, admin))
}

// parityExpireTicket makes a ticket Resolved long past any reopen window.
func parityExpireTicket(e *parityEnv, id uuid.UUID) {
	resolved := statusIDNamed(e.t, e.h, ticket.StatusNameResolved)
	_, err := e.h.tx.ExecContext(context.Background(),
		`UPDATE tickets SET status_id = $1, resolved_at = now() - interval '400 days', closed_at = NULL WHERE id = $2`, resolved, id)
	require.NoError(e.t, err)
}

// parityRowOf is e.row, with the key's arrangement made inside the savepoint, and
// able to send the keys harnessSkips holds back when an identity provider is wired
// (the sso_on rows).
//
// A key whose stored result is read (parityProbes, parity_probes_test.go) is read
// inside the savepoint, after the request, for an answer that is a 2xx: what it saw
// and what it found wrong go to the leakResult (Saw, Probe).
func parityRowOf(e *parityEnv, c parityCaller, key, profile string) (parityRow, parityResult, parityProbed, bool) {
	arrange, arranged := parityArrange[key]
	probe, probed := parityProbes[key]
	if !arranged && !probed && profile != paritySSOProfile {
		row, res, ok := e.row(c, key, profile)
		return row, res, parityProbed{}, ok
	}
	pr, ok := parityRequest(key, c, e.fx)
	if !ok && profile == paritySSOProfile {
		pr, ok = parityBuild(key, c, e.fx), true
	}
	if !ok {
		return parityRow{}, parityResult{}, parityProbed{}, false
	}
	var res parityResult
	var seen parityProbed
	e.savepointed(func() {
		if arranged {
			arrange(e, c, pr)
		}
		res = e.send(c, pr)
		if probed && res.Status >= 200 && res.Status < 300 {
			seen.Saw, seen.Bad = probe(e, c, key, profile, pr)
		}
	})
	if e.undoDisk() {
		e.diskRows = append(e.diskRows, key)
	}
	e.spent.Rows++
	class, _ := parityClassify(res.Status, res.Body)
	return parityRow{Route: key, Caller: c.ID, Profile: profile, Class: class, Keys: parityKeys(res.ContentType, res.Body)}, res, seen, true
}

// parityProbed is what a probe read of a row and found wrong with it.
type parityProbed struct {
	Saw string
	Bad []string
}

// parityRunLimit is how long a run of the plan may take: a deadline checked between
// rows, so that a run that has stopped moving fails ONE test with the row it stopped
// at (the whole package's timeout would kill every test of the package). About 6 s
// plain and 25 s under -race on an idle machine.
const parityRunLimit = 240 * time.Second

// parityRestRun sends the plan part and returns the answers, in the plan's order,
// with what the guards read of each (a body, a path, the state of the ticket it
// names). after, when it is not nil, is called inside each profile once its rows
// are sent, and its answers (the guard's own extras) follow them.
func parityRestRun(e *parityEnv, ssoRows bool, deadline time.Time, after func(profile string) []leakResult) []leakResult {
	var out []leakResult
	byProfile := map[string][]parityPlanned{}
	var order []string
	for _, p := range parityPlanPart(ssoRows) {
		if _, seen := byProfile[p.Profile]; !seen {
			order = append(order, p.Profile)
		}
		byProfile[p.Profile] = append(byProfile[p.Profile], p)
	}
	for _, profile := range order {
		inProfile := e.withProfile
		if ssoRows {
			inProfile = func(_ string, fn func()) { fn() } // a server state, not a setting
		}
		inProfile(profile, func() {
			for _, p := range byProfile[profile] {
				if time.Now().After(deadline) {
					e.t.Fatalf("the matrix did not finish in %v: it stopped at %s", parityRunLimit, p.id())
				}
				row, res, seen, ok := parityRowOf(e, p.Caller, p.Key, profile)
				if !ok {
					e.t.Errorf("%s is in the plan and was not sent", p.id())
					continue
				}
				pr, ok := parityRequest(p.Key, p.Caller, e.fx)
				if !ok {
					pr = parityBuild(p.Key, p.Caller, e.fx)
				}
				out = append(out, leakResult{C: p.Caller, Key: p.Key, Profile: profile, Class: row.Class, Code: parityErrorCode(res.Body),
					State: leakStateFor(p.Caller, e.fx, p.Key, pr.Path), Path: pr.Path, Sent: parityBodySent(pr), Status: res.Status, Type: res.ContentType, Body: res.Body,
					Saw: seen.Saw, Probe: seen.Bad})
			}
			if after != nil {
				out = append(out, after(profile)...)
			}
		})
	}
	return out
}

// parityRestJudge is what the guards say of each answer of the plan, keyed as
// parityKnownDisagreements is: the table's cells (parityJudge, the half session
// excepted: its own rule). parityJudge reads an open cell's 4xx too, the body fault
// (a request the route would not take) and every other 4xx no Exception allows.
func parityRestJudge(rows []leakResult) map[string][]string {
	flagged := map[string][]string{}
	for _, r := range rows {
		if r.Note != "" {
			continue // the leak guard's own extras are its to judge
		}
		var bad []string
		class := parityStatusClass(r.Class)
		if r.C.ID == "half" {
			if m := parityHalfAnswer(r.Key, class); m != "" {
				bad = append(bad, m)
			}
		} else {
			bad, _ = parityJudge(r.C, r.Key, r.Profile, class, r.Code, r.State)
		}
		if len(bad) > 0 {
			flagged[r.id()] = bad
		}
	}
	return flagged
}

// parityBodySent is the request's body as it went on the wire, "" for none (a file is
// not read as text).
func parityBodySent(pr parityReq) string {
	switch {
	case pr.Raw != nil:
		return ""
	case pr.Body != nil:
		raw, err := json.Marshal(pr.Body)
		if err != nil {
			return ""
		}
		return string(raw)
	}
	return ""
}

// parityRowsOf is the golden's rows of the answers that are the plan's.
func parityRowsOf(answers []leakResult) []parityRow {
	var rows []parityRow
	for _, r := range answers {
		if r.Note == "" {
			rows = append(rows, parityRow{Route: r.Key, Caller: r.C.ID, Profile: r.Profile, Class: r.Class, Keys: parityKeys(r.Type, r.Body)})
		}
	}
	return rows
}

// parityRecord is the REST matrix as it was answered, once: the answers with their
// bodies, immutable. The golden comparison and the guards read it; none of them
// reads a live environment (a transaction, a server, a disk), which no two tests
// may share. It is built by the first test that asks, on an environment of its own,
// and the problems that environment's own checks found are kept for every test to
// report.
type parityRecord struct {
	Rows        []leakResult
	Fx          *parityFixture
	EnvProblems []string
	Report      string
}

var parityRecordShared struct {
	mu  sync.Mutex
	rec *parityRecord
}

// parityRestRecord is the record of the non-SSO part of the plan, run on first use.
func parityRestRecord(t *testing.T) *parityRecord {
	t.Helper()
	parityRecordShared.mu.Lock()
	defer parityRecordShared.mu.Unlock()
	if parityRecordShared.rec != nil {
		return parityRecordShared.rec
	}
	e, cleanup := newParityEnv(t)
	defer cleanup()
	before := e.rowCounts()
	start := time.Now()
	rows := parityRestRun(e, false, start.Add(parityRunLimit), func(profile string) []leakResult {
		return parityRunExtras(e, profile)
	})
	took := time.Since(start)
	rec := &parityRecord{Rows: rows, Fx: e.fx}
	// A row that cannot be built or sent is an error where it happens, and it is a
	// problem of the record too, so that no test that reads the record reads a matrix with a
	// hole in it: the answers are the plan's cells, and the guard's own extras (R.21, G1).
	if planned, answered := len(parityPlanPart(false)), len(parityRowsOf(rows)); planned != answered {
		rec.EnvProblems = append(rec.EnvProblems, fmt.Sprintf("the plan has %d cells and %d were answered: a row was dropped", planned, answered))
	}
	rec.Report = fmt.Sprintf("REST matrix: %d answers in %v (%.0f rows/s); requests %v, savepoints %v; rows that wrote to disk: %v",
		len(rows), took, float64(len(rows))/took.Seconds(), e.spent.Requests, e.spent.Savepoint, e.diskRows)
	if fmt.Sprint(before) != fmt.Sprint(e.rowCounts()) {
		rec.EnvProblems = append(rec.EnvProblems, "a row left a trace in the database")
	}
	if fmt.Sprint(e.disk.state) != fmt.Sprint(e.disk.read(t)) {
		rec.EnvProblems = append(rec.EnvProblems, "a row left a trace on disk")
	}
	parityRecordShared.rec = rec
	return rec
}

// parityRestCheck holds the answers of one part of the plan to the guards and to
// the traces a row may leave, and compares their rows with their part of
// rest.golden (or writes it, with -update-parity, leaving the other part as it is).
func parityRestCheck(t *testing.T, rec *parityRecord, ssoRows bool) {
	t.Helper()
	t.Log(rec.Report)
	for _, p := range rec.EnvProblems {
		t.Error(p)
	}
	flagged := parityRestJudge(rec.Rows)
	rows := parityRowsOf(rec.Rows)
	answered := map[string]leakResult{}
	for _, r := range rec.Rows {
		answered[r.id()] = r
	}

	for _, k := range paritySortedKeys(flagged) {
		if _, known := parityKnownDisagreements[k]; known {
			continue
		}
		if r := answered[k]; parityKnownRESTRow(r.C, r.Key, r.Profile, r.Class) != nil {
			continue
		}
		t.Errorf("the golden and the table disagree, and nothing says why: %s: %v", k, flagged[k])
	}
	for _, k := range paritySortedKeys(parityKnownDisagreements) {
		if _, still := flagged[k]; !still && strings.HasSuffix(k, " | "+paritySSOProfile) == ssoRows {
			t.Errorf("%s is listed as a disagreement and the guard no longer flags it: take it out of the list", k)
		}
	}

	all, err := readParityGolden(parityRestGolden)
	if *updateParity {
		if err != nil {
			all = nil // no golden yet: this part is the whole of it
		}
		require.NoError(t, writeParityGolden(parityRestGolden, parityMergeGolden(all, rows, ssoRows)))
		return
	}
	require.NoError(t, err, "no golden: run with -update-parity")
	if diff := diffParityRows(parityGoldenPart(all, ssoRows), rows); len(diff) > 0 {
		t.Errorf("rest.golden differs from what the server answers (-update-parity to regenerate):\n%s", parityJoinLines(diff))
	}
}

// parityMergeGolden is the golden after one test regenerates its part: the new rows
// and the rows of the other part as they were.
func parityMergeGolden(existing, rows []parityRow, ssoRows bool) []parityRow {
	return append(parityGoldenPart(existing, !ssoRows), rows...)
}

// parityKnownRow is a row of this matrix the guards flag whose answer is known and
// explained: not the table's to explain, so it is not a parityKnownDisagreements
// entry (those are the table and the golden at odds), but a fact about what the
// route answers. It explains ONE answer, of one route, in one profile, to one class
// of caller: a row that answers anything else, or in another profile, or to another
// kind of caller, is not explained and fails (R.21, S7: the list was keyed on route
// and profile, so a 2xx from the same route in the same profile was excused too).
type parityKnownRow struct {
	Route, Profile string
	// Callers is "every", or the name of a persona (capability.Persona.String()):
	// only the callers of that persona.
	Callers string
	// Class is the answer it explains, in the golden's spelling.
	Class string
	Why   string
}

// explains is whether the row is the one the entry is about.
func (k parityKnownRow) explains(c parityCaller, route, profile, class string) bool {
	return k.Route == route && k.Profile == profile && k.Class == class &&
		(k.Callers == "every" || k.Callers == c.Persona.String())
}

// parityKnownRESTRows is every such row, each held to still happening
// (TestParityMatrix_RESTKnownRowsStillHappen).
var parityKnownRESTRows = []parityKnownRow{
	{Route: "POST /api/v1/auth/saml/acs", Profile: "sso_on", Callers: "every", Class: "403:?",
		Why: "a refused assertion is answered by onACSError's plain 403 (the library's shape, kept): 403 with the body 'Forbidden' as text/plain, not the API's error envelope (handleSAMLACS hands the request to the library's middleware). Every other refusal in the API is the envelope; this one cannot be classified by code, which is the finding. The fix is the library's OnError, which is production code and not this step's: open an issue (the right answer is probably a redirect to the sign-in page with an error, a design decision with a UI half, not a hardening fix); the row fails the day the answer changes"},
}

// parityKnownRESTRow is the entry that explains a row, nil for none.
func parityKnownRESTRow(c parityCaller, route, profile, class string) *parityKnownRow {
	for i := range parityKnownRESTRows {
		if parityKnownRESTRows[i].explains(c, route, profile, class) {
			return &parityKnownRESTRows[i]
		}
	}
	return nil
}

// parityGoldenPart is the rows of the golden one test owns: the SSO rows, or the rest.
func parityGoldenPart(rows []parityRow, ssoRows bool) []parityRow {
	var out []parityRow
	for _, r := range rows {
		if (r.Profile == paritySSOProfile) == ssoRows {
			out = append(out, r)
		}
	}
	return out
}

// TestParityMatrix_REST sends the whole plan but the SSO rows, holds each row to the
// leak guard and to the body-fault guard, and compares the rows with rest.golden.
func TestParityMatrix_REST(t *testing.T) {
	parityRestCheck(t, parityRestRecord(t), false)
}

// TestParityMatrix_RESTSSO sends the six sign-in routes harnessSkips cannot send in
// the base (OIDC login and callback, SAML login, acs, complete and metadata) with an
// identity provider wired, as the profile sso_on. The OIDC provider is the fake of
// the OIDC tests (newOIDCHarnessOn) and SAML is loaded the way an administrator
// loads it, PUT /admin/saml against the fake metadata of the SAML tests. Both are
// loaded into the server's memory, which no savepoint takes back, so the rows run on
// an environment of their own and last. The configuration itself is the database's
// and is rolled back with the harness.
func TestParityMatrix_RESTSSO(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	newOIDCHarnessOn(t, e.h)
	idp := newFakeSAMLIdP(t)
	res := e.h.doSession(t, e.h.session(t, asAdmin), http.MethodPut, "/api/v1/admin/saml", map[string]any{
		"metadata_url": idp.URL, "cert_pem": validSAMLCert, "key_pem": validSAMLKey,
	})
	res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode, "PUT /admin/saml")
	before := e.rowCounts()
	start := time.Now()
	rows := parityRestRun(e, true, start.Add(parityRunLimit), nil)
	rec := &parityRecord{Rows: rows, Fx: e.fx, Report: fmt.Sprintf("REST matrix (sso rows): %d answers in %v", len(rows), time.Since(start))}
	if fmt.Sprint(before) != fmt.Sprint(e.rowCounts()) {
		rec.EnvProblems = append(rec.EnvProblems, "a row left a trace in the database")
	}
	if fmt.Sprint(e.disk.state) != fmt.Sprint(e.disk.read(t)) {
		rec.EnvProblems = append(rec.EnvProblems, "a row left a trace on disk")
	}
	parityRestCheck(t, rec, true)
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
	missing, stale := map[string]int{}, map[string]int{} // by route key: how many rows
	for _, p := range parityRestPlan() {
		planned[p.id()] = true
		if !have[p.id()] {
			missing[p.Key]++
		}
	}
	for _, r := range want {
		if !planned[r.id()] {
			stale[r.Route]++
		}
	}
	// One line a route and not one a row: a new route is 43 rows or more.
	for _, k := range paritySortedKeys(missing) {
		t.Errorf("no golden row for %d cells of %s (-update-parity writes them)", missing[k], k)
	}
	for _, k := range paritySortedKeys(stale) {
		t.Errorf("%d stale golden rows for %s: the plan no longer asks for them (-update-parity drops them)", stale[k], k)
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
	// Every profile that enforces scope (scope_on, cc_scope_on): every key that reads
	// tickets, for the staff callers, and staff@out the keys under a ticket.
	for _, p := range capability.Profiles {
		if !parityScopeEnforced(p.Name) {
			continue
		}
		for _, id := range []string{"staff", "staff_key:tickets:read", "oauth", "admin"} {
			for _, k := range parityRouteKeys() {
				if !parityTicketReading(k) {
					continue
				}
				if _, skipped := harnessSkips[k]; skipped {
					continue
				}
				require.Contains(t, parityProfileSelection(parityCallerOrPanic(id), p.Name), k, "%s sends %s in %s", id, k, p.Name)
			}
		}
		for _, k := range parityRouteKeys() {
			if _, skipped := harnessSkips[k]; !skipped && capability.ObjectChecked(k) {
				require.Contains(t, parityProfileSelection(parityCallerOrPanic("staff@out"), p.Name), k, "staff@out sends %s in %s", k, p.Name)
			}
		}
	}
	require.Empty(t, parityProfileSelection(parityCallerOrPanic("staff@out"), "guests_on"))

	// R.21, S1: req@other, a requester sent another requester's ticket, sends every key under a
	// ticket in every profile and no other key (the profile does not change who reported it).
	other := parityCallerOrPanic("req@other")
	for _, p := range capability.Profiles {
		if p.Name == "mcp_off" {
			continue
		}
		var want []string
		for _, k := range parityRouteKeys() {
			if _, skipped := harnessSkips[k]; !skipped && capability.ObjectChecked(k) {
				want = append(want, k)
			}
		}
		require.Equal(t, want, parityProfileSelection(other, p.Name), "req@other in %s", p.Name)
	}

	// R.21, S2: a profile that sets a setting a key's gate reads sends the key whether or not the
	// answer for the persona flipped: reopen_admin leaves the staff cell of /reopen closed (it
	// is closed in the base too) and is the profile that exists to show it.
	reopen := "POST /api/v1/tickets/{id}/reopen"
	require.Contains(t, parityProfileKeys("reopen_admin", capability.Staff), reopen)
	require.Contains(t, parityProfileSelection(parityCallerOrPanic("staff"), "reopen_admin"), reopen)
	require.Contains(t, parityProfileSelection(parityCallerOrPanic("staff_key:tickets:write"), "reopen_admin"), reopen)
	require.NotContains(t, parityProfileKeys("sla_on", capability.Staff), reopen, "a profile that touches no gate of the key does not send it")
}

// ---- Bodies are strict JSON (H5.3) -------------------------------------------

// parityTry sends one request as the caller inside a savepoint and returns its
// class, for the tests that send something other than a key's own request.
func parityTry(e *parityEnv, c parityCaller, pr parityReq) (class string, res parityResult) {
	e.savepointed(func() { res = e.send(c, pr) })
	e.undoDisk()
	class, _ = parityClassify(res.Status, res.Body)
	return class, res
}

// parityHandlerReached is whether an answer says the request got past the door and
// the router to the route's own code, which is what a test of the route's body rules
// needs: a 2xx, an answer the file declares as the route's own refusal of what the
// matrix sends, or a sign-in route's own 401 (a code other than unauthorized). A
// declared answer counts only for the callers it is declared for: a read-only copy's
// 404 on a guest route is the route's own, and an admin's 404 there is the router's.
func parityHandlerReached(key string, c parityCaller, class string) bool {
	if class == "2xx" || (strings.HasPrefix(class, "401:") && class != "401:unauthorized") {
		return true
	}
	for _, d := range parityDeclaredAnswers[key] {
		if d.Class == class && (d.For == nil || d.For(c)) {
			return true
		}
	}
	return false
}

// parityStrictCallers is who a body-rule test tries, in order: the first that
// reaches the route's handler with the request as the matrix sends it is the one
// whose body is then spoilt.
var parityStrictCallers = []string{"admin", "staff", "req", "guest", "anon"}

// parityStrictSettings is the settings a key needs on for its handler to read the
// body at all (a route that is closed by a setting answers before it decodes).
var parityStrictSettings = map[string]map[string]string{
	"POST /api/v1/auth/signup": {"self_signup_enabled": "true", "open_registration_enabled": "true"},
	// The consent page's routes answer 404 unavailable before they read a body while
	// connections are off (and they are off in the base).
	"POST /api/v1/connect/request": {"mcp_connections_enabled": "true"},
	"POST /api/v1/connect/approve": {"mcp_connections_enabled": "true"},
	"POST /api/v1/connect/deny":    {"mcp_connections_enabled": "true"},
	// The copy routes answer 403 (or 404, on a guest route) while copy recipients are off,
	// before they decode a body.
	"POST /api/v1/tickets/{id}/ccs":           {"ticket_cc_enabled": "true"},
	"POST /api/v1/tickets/{id}/ccs#can_reply": {"ticket_cc_enabled": "true"},
	"POST /api/v1/tickets#cc":                 {"ticket_cc_enabled": "true"},
	"POST /api/v1/tickets#cc_can_reply":       {"ticket_cc_enabled": "true"},
	// The copy's own link answers 403 while copy recipients are off, before it decodes its body.
	"POST /api/v1/me/cc-link": {"ticket_cc_enabled": "true"},
	"POST /api/v1/guest/ccs":  {"ticket_cc_enabled": "true"},
}

// parityStrictAlt is the routes whose body is a map (a settings patch, a ticket's
// field values): a map takes any key, so the unknown-member rule cannot apply, and
// the route refuses a key that is no setting or no field in its own words (respond.go:
// "a map target takes any key, so the unknown-field rule never applies to it").
var parityStrictAlt = map[string]string{
	"PATCH /api/v1/admin/settings":                        "400:unknown_setting",
	"PUT /api/v1/tickets/{id}/custom-fields":              "400:bad_request",
	"PUT /api/v1/tickets/{id}/custom-fields#form_field":   "400:bad_request",
	"PUT /api/v1/tickets/{id}/custom-fields#hidden_field": "400:bad_request",
	"PUT /api/v1/tickets/{id}/custom-fields#non_field":    "400:bad_request",
}

// parityStrictExempt is the routes whose answer to what the body rules ask is not
// the decoder's, because the route looks at something else first, with why.
var parityStrictExempt = map[string]string{
	"POST /api/v1/setup":                       "answers 409 already_configured before it reads the body, and the harness has users: the body rules are not reachable once an account exists (handler_setup tests cover them on an empty database)",
	"POST /api/v1/auth/local/passkey/finish":   "looks up the challenge first (400 no_challenge) and hands the body to the WebAuthn library, which reads the authenticator's response, not an object the route declares",
	"POST /api/v1/me/passkeys/register/finish": "looks up the challenge first (400 no_challenge) and hands the body to the WebAuthn library, which reads the authenticator's response, not an object the route declares",
}

// parityStrictKey is a key whose request carries a JSON body, with the caller that
// reaches its handler and the profile that lets it.
type parityStrictKey struct {
	Key     string
	Caller  parityCaller
	Profile string
}

// parityWith runs fn with settings applied inside a savepoint that is rolled back.
func parityWith(e *parityEnv, settings map[string]string, fn func()) {
	e.exec("SAVEPOINT parity_with")
	defer func() {
		e.exec("ROLLBACK TO SAVEPOINT parity_with")
		e.exec("RELEASE SAVEPOINT parity_with")
	}()
	for k, v := range settings {
		require.NoError(e.t, e.h.adminSvc.SetRaw(context.Background(), k, []byte(v)), "%s=%s", k, v)
	}
	fn()
}

func parityStrictKeys(e *parityEnv) (found []parityStrictKey, unreached []string) {
	try := func(profile string, keys []string) {
		e.withProfile(profile, func() {
			for _, key := range keys {
				if _, arranged := parityArrange[key]; arranged {
					continue // a row that needs arranging is held to its own row, not to a request sent bare
				}
				reached := false
				parityWith(e, parityStrictSettings[key], func() {
					for _, id := range parityStrictCallers {
						c := parityCallerOrPanic(id)
						pr, ok := parityRequest(key, c, e.fx)
						if !ok || pr.Body == nil || pr.Raw != nil {
							return
						}
						if class, _ := parityTry(e, c, pr); parityHandlerReached(key, c, class) {
							found = append(found, parityStrictKey{key, c, profile})
							reached = true
							return
						}
					}
				})
				if !reached {
					if pr, ok := parityRequest(key, parityCallerOrPanic("admin"), e.fx); ok && pr.Body != nil && pr.Raw == nil {
						unreached = append(unreached, key)
					}
				}
			}
		})
	}
	var rest, guest []string
	for _, key := range parityRouteKeys() {
		route, _ := capability.SplitKey(key)
		if strings.Contains(route, "/api/v1/guest/") {
			guest = append(guest, key)
		} else {
			rest = append(rest, key)
		}
	}
	try(capability.BaseProfile, rest)
	try("guests_on", guest)
	return found, unreached
}

// TestParityBodies_StrictJSON holds every route that takes a JSON body to the
// rules of decodeJSON (C-12, H5.3): the body it is sent plus one member it does
// not declare is 400 unknown_field, and the same body with another Content-Type
// is 415. The three routes whose body is optional (decodeOptionalJSON) accept
// none. It is sent by the first caller that reaches the route's own code.
func TestParityBodies_StrictJSON(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	keys, unreached := parityStrictKeys(e)
	require.NotEmpty(t, keys)
	for _, key := range unreached {
		t.Errorf("no caller reaches the handler of %s, so its body rules are untested", key)
	}
	for _, k := range keys {
		if _, exempt := parityStrictExempt[k.Key]; exempt {
			continue
		}
		e.withProfile(k.Profile, func() {
			parityWith(e, parityStrictSettings[k.Key], func() {
				pr, _ := parityRequest(k.Key, k.Caller, e.fx)
				body, isMap := pr.Body.(map[string]any)
				require.True(t, isMap, "%s: the body is not an object", k.Key)

				spoilt := pr
				spoilt.Body = map[string]any{"parity_unknown_member": 1}
				for m, v := range body {
					spoilt.Body.(map[string]any)[m] = v
				}
				want := "400:unknown_field"
				if alt, ok := parityStrictAlt[k.Key]; ok {
					want = alt
				}
				if class, _ := parityTry(e, k.Caller, spoilt); class != want {
					t.Errorf("%s as %s: a member the route does not declare was answered %s, not %s", k.Key, k.Caller.ID, class, want)
				}

				wrong := pr
				wrong.ContentType = "text/plain"
				if class, _ := parityTry(e, k.Caller, wrong); class != "415" {
					t.Errorf("%s as %s: a body sent as text/plain was answered %s, not 415", k.Key, k.Caller.ID, class)
				}

				if parityOptionalBody[k.Key] {
					none := pr
					none.Body, none.ContentType = nil, ""
					if class, _ := parityTry(e, k.Caller, none); class == "400:bad_request" || class == "415" {
						t.Errorf("%s as %s: no body was answered %s, but the route's body is optional", k.Key, k.Caller.ID, class)
					}
				}
			})
		})
	}
}

// parityOptionalBody is the routes whose body is optional (decodeOptionalJSON,
// respond.go: "and only those three").
var parityOptionalBody = map[string]bool{
	"PATCH /api/v1/tickets/{id}":        true,
	"POST /api/v1/tickets/{id}/resolve": true,
	"POST /api/v1/guest/resend":         true,
}

// TestParityMatrix_RESTKnownRowsStillHappen holds each known row to rows of the golden
// that the guard still flags and the entry explains, and holds the entry to
// explaining all of the rows of its route and profile that it claims (a caller of the
// entry's kind answered another class is a row the entry does not explain, and the
// matrix fails on it): so the list is neither longer nor shorter than the truth.
func TestParityMatrix_RESTKnownRowsStillHappen(t *testing.T) {
	rows, err := readParityGolden(parityRestGolden)
	require.NoError(t, err)
	hit := map[int]int{}
	for _, r := range rows {
		c := parityCallerT(t, r.Caller)
		flagged := len(parityGuard(c, r.Route, r.Profile, parityStatusClass(r.Class), "")) > 0
		for i, k := range parityKnownRESTRows {
			if flagged && k.explains(c, r.Route, r.Profile, r.Class) {
				hit[i]++
			}
			if k.Route == r.Route && k.Profile == r.Profile && (k.Callers == "every" || k.Callers == c.Persona.String()) && r.Class != k.Class {
				t.Errorf("%s | %s | %s answered %s, and the known row explains only %s", r.Route, r.Caller, r.Profile, r.Class, k.Class)
			}
		}
	}
	for i, k := range parityKnownRESTRows {
		require.NotZero(t, hit[i], "%s | %s is a known row and no row of the golden is flagged and explained by it any more", k.Route, k.Profile)
		require.NotEmpty(t, k.Why)
		require.Contains(t, []string{"every", "anonymous", "guest", "requester", "cc", "staff", "admin"}, k.Callers)
	}
}

// TestParityKnownRESTRow_ExplainsOnlyItsOwnAnswer: another class, another profile
// or another kind of caller is not explained.
func TestParityKnownRESTRow_ExplainsOnlyItsOwnAnswer(t *testing.T) {
	const route = "POST /api/v1/auth/saml/acs"
	staff, anon := parityCallerOrPanic("staff"), parityCallerOrPanic("anon")
	require.NotNil(t, parityKnownRESTRow(staff, route, "sso_on", "403:?"))
	require.NotNil(t, parityKnownRESTRow(anon, route, "sso_on", "403:?"))
	require.Nil(t, parityKnownRESTRow(staff, route, "sso_on", "2xx"), "a 2xx from the same route and profile is not the known 403")
	require.Nil(t, parityKnownRESTRow(staff, route, "sso_on", "403:forbidden"))
	require.Nil(t, parityKnownRESTRow(staff, route, "base", "403:?"), "another profile")
	require.Nil(t, parityKnownRESTRow(staff, "GET /api/v1/auth/saml/login", "sso_on", "403:?"), "another route")
	one := parityKnownRow{Route: route, Profile: "sso_on", Callers: "staff", Class: "403:?"}
	require.True(t, one.explains(staff, route, "sso_on", "403:?"))
	require.False(t, one.explains(anon, route, "sso_on", "403:?"), "an entry about staff does not explain an anonymous caller")
}

func TestParityMergeGolden(t *testing.T) {
	row := func(profile, class string) parityRow { return parityRow{"GET /x", "anon", profile, class, "-"} }
	existing := []parityRow{row("base", "2xx"), row("scope_on", "2xx"), row(paritySSOProfile, "3xx")}
	// The REST part is regenerated: the SSO row stays, the REST rows are the new ones.
	got := parityMergeGolden(existing, []parityRow{row("base", "403:forbidden")}, false)
	require.ElementsMatch(t, []parityRow{row("base", "403:forbidden"), row(paritySSOProfile, "3xx")}, got)
	// The SSO part is regenerated: the REST rows stay.
	got = parityMergeGolden(existing, []parityRow{row(paritySSOProfile, "5xx")}, true)
	require.ElementsMatch(t, []parityRow{row("base", "2xx"), row("scope_on", "2xx"), row(paritySSOProfile, "5xx")}, got)
	// No golden yet.
	require.Equal(t, []parityRow{row(paritySSOProfile, "3xx")}, parityMergeGolden(nil, []parityRow{row(paritySSOProfile, "3xx")}, true))
}

// ---- What the guards in this file say, held to cases ------------------------

func TestParityBodyFault(t *testing.T) {
	cases := []struct {
		name                 string
		caller, key, profile string
		class                string
		wantFault            bool
	}{
		// A caller the cell lets through, told the request is wrong or its object is not there.
		{"400 to a Yes cell", "admin", "POST /api/v1/admin/tags", "base", "400:bad_request", true},
		{"422 to a Yes cell", "staff", "POST /api/v1/tickets/{id}/replies", "base", "422:unprocessable", true},
		{"415 to a Yes cell", "admin", "POST /api/v1/admin/tags", "base", "415", true},
		{"404 to a Yes cell: the object is not there", "admin", "DELETE /api/v1/admin/tags/{id}", "base", "404:not_found", true},
		{"409 to a Yes cell", "admin", "DELETE /api/v1/admin/tags/{id}", "base", "409:tag_in_use", true},
		{"a 2xx is no fault", "admin", "POST /api/v1/admin/tags", "base", "2xx", false},
		{"a 403 is the guard's, not this one's", "admin", "POST /api/v1/admin/tags", "base", "403:forbidden", false},

		// Declared: the route is meant to refuse what the matrix sends.
		{"a declared input refusal", "admin", "GET /api/v1/tickets#?limit=0", "base", "400:invalid_limit", false},
		{"a declared refusal, another code", "admin", "GET /api/v1/tickets#?limit=0", "base", "400:bad_request", true},
		{"a declared refusal for a role only", "req", "DELETE /api/v1/me/api-keys/{id}", "base", "404:not_found", false},
		{"the same, for a role it was not declared for", "staff", "DELETE /api/v1/me/api-keys/{id}", "base", "404:not_found", true},
		// An Exception of the table.
		{"an Exception's answer to a machine caller", "staff_key:tickets:write", "POST /api/v1/tickets#phone", "base", "400:bad_request", false},
		{"the same Exception does not cover a session", "staff", "POST /api/v1/tickets#phone", "base", "400:bad_request", true},

		// Not a caller of the route's class: another guard's or the router's answer.
		{"a refused cell", "req", "POST /api/v1/admin/tags", "base", "400:bad_request", false},
		{"a closed gate", "req", "POST /api/v1/tickets/{id}/reopen", "base", "409:ticket_closed", false},
		{"a dead key", "disabled_owner_key", "GET /api/v1/tickets", "base", "400:bad_request", false},
		{"a key without the scope", "staff_key:groups:read", "POST /api/v1/tickets", "base", "400:bad_request", false},
		{"the half-signed-in session", "half", "POST /api/v1/tickets", "base", "400:bad_request", false},
		{"a machine credential on a session route", "admin_key:users:read", "POST /api/v1/admin/users", "base", "400:bad_request", false},
		{"a guest link on a session route", "guest", "GET /api/v1/tickets", "base", "400:bad_request", false},
		{"staff out of scope is told 404 under enforcement", "staff@out", "GET /api/v1/tickets/{id}", "scope_on", "404:not_found", false},
		{"and not otherwise", "staff@out", "GET /api/v1/tickets/{id}", "base", "404:not_found", true},
		{"the demoted administrator is in no group", "demoted_admin_key", "GET /api/v1/tickets/{id}", "scope_on", "404:not_found", false},
		{"anon on a guest route is no guest", "anon", "POST /api/v1/guest/replies", "guests_on", "404:not_found", false},
		{"a guest on a guest route is one", "guest", "POST /api/v1/guest/replies", "guests_on", "404:not_found", true},

		// A copy is judged in the CC column on its ticket's keys (PersonaFor), as the guard judges it.
		{"a copy follows up: the CC column refuses", "cc", "POST /api/v1/tickets/{id}/follow-up", "cc_on", "404:not_found", false},
		{"a copy's reply to a Closed ticket is the requester's refusal", "cc", "POST /api/v1/tickets/{id}/replies#closed", "cc_on", "409:ticket_closed", false},
		{"staff copied out of scope is the CC column", "staff@cc", "POST /api/v1/tickets/{id}/replies#expired", "cc_scope_on", "409:reopen_window_closed", false},
		{"and staff where it is not a copy", "staff@cc", "POST /api/v1/tickets/{id}/replies#expired", "base", "409:reopen_window_closed", true},
		{"a read-only copy's link is refused the upload", "cc_link_ro", "POST /api/v1/guest/attachments", "cc_on", "404:not_found", false},
		{"a copy's link is dead while copies are off", "cc_link", "POST /api/v1/guest/attachments", "guests_attach", "404:not_found", false},
		// WP-21 owns this row through the ledger, never through a declaration: a declaration
		// would outlive WP-21 and hide a tier-1 copy that cannot upload.
		{"a reply-tier copy's link refused the upload is no declared answer", "cc_link", "POST /api/v1/guest/attachments", "cc_on", "404:not_found", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := parityBodyFault(parityCallerT(t, tc.caller), tc.key, tc.profile, tc.class)
			if tc.wantFault {
				require.NotEmpty(t, bad, "%s %s -> %s should be a body fault", tc.caller, tc.key, tc.class)
			} else {
				require.Empty(t, bad, "%s %s -> %s should not be", tc.caller, tc.key, tc.class)
			}
		})
	}
}

func TestParityHalfAnswer(t *testing.T) {
	cases := []struct {
		key, class string
		wantBad    bool
	}{
		{"GET /api/v1/tickets", "403:mfa_required", false},
		{"GET /api/v1/tickets", "2xx", true},
		{"GET /api/v1/tickets", "403:forbidden", true},
		{"GET /api/v1/admin/users", "403:mfa_required", false},
		{"PATCH /api/v1/me/password", "403:mfa_required", false},
		{"GET /api/v1/me", "2xx", true},
		// The way out of the half-signed-in state, and what reads no session.
		{"POST /api/v1/auth/local/mfa/verify", "401:invalid_mfa_code", false},
		{"POST /api/v1/me/mfa/enroll", "2xx", false},
		{"GET /api/v1/me/passkeys", "2xx", false},
		{"POST /api/v1/auth/local/logout", "2xx", false},
		{"GET /api/v1/site", "2xx", false},
		{"GET /api/v1/guest/ticket", "404:not_found", false},
	}
	for _, tc := range cases {
		got := parityHalfAnswer(tc.key, tc.class)
		if tc.wantBad {
			require.NotEmpty(t, got, "%s %s", tc.key, tc.class)
		} else {
			require.Empty(t, got, "%s %s", tc.key, tc.class)
		}
	}
}

// ---- The golden, read for bodies that were not the route's to answer ----------

// TestParityBodies_NoYesCellAnswersABodyFault is the contract's body test (R.15):
// no row of the committed golden shows a caller the cell lets through, of the
// route's class, a 400, 415 or 422 (or a 404 or 409 for an object that was not
// there) that is not declared. The run of the matrix applies the same rule to the
// live answers; this one reads what was committed.
func TestParityBodies_NoYesCellAnswersABodyFault(t *testing.T) {
	rows, err := readParityGolden(parityRestGolden)
	require.NoError(t, err)
	for _, r := range rows {
		c := parityCallerT(t, r.Caller)
		if _, owned := parityKnownDisagreements[parityDisagreement(c, r.Route, r.Profile)]; owned {
			continue // a row a work package not yet built answers: the live guard holds the ledger both ways
		}
		for _, bad := range parityBodyFault(c, r.Route, r.Profile, parityStatusClass(r.Class)) {
			t.Errorf("%s | %s | %s: %s", r.Route, r.Caller, r.Profile, bad)
		}
	}
}

// TestParityBodies_EveryDeclaredAnswerIsGiven holds each declared answer to a row
// of the golden that gives it, so that the list of answers the matrix accepts as
// the route's own cannot outlive the route's saying them.
func TestParityBodies_EveryDeclaredAnswerIsGiven(t *testing.T) {
	rows, err := readParityGolden(parityRestGolden)
	require.NoError(t, err)
	given := map[string]bool{}
	for _, r := range rows {
		given[r.Route+"\t"+r.Class] = true
	}
	for _, key := range paritySortedKeys(parityDeclaredAnswers) {
		_, isKey := capability.RouteCaps[key]
		require.True(t, isKey, "%s is declared and is no RouteCaps key", key)
		for _, d := range parityDeclaredAnswers[key] {
			require.NotEmpty(t, d.Why, "%s %s: say why", key, d.Class)
			if !given[key+"\t"+d.Class] {
				t.Errorf("%s is declared to answer %s and no row of the golden does", key, d.Class)
			}
		}
	}
}

// TestParityBodies_TheObjectsRoutesNeedAreThere pins rows that answered a 4xx for lack
// of an object or a body the routes accept before step 2a, each now the answer the
// cell gives: one row of the golden for each, by caller and profile.
func TestParityBodies_TheObjectsRoutesNeedAreThere(t *testing.T) {
	rows, err := readParityGolden(parityRestGolden)
	require.NoError(t, err)
	got := map[string]string{}
	for _, r := range rows {
		got[r.Route+" | "+r.Caller+" | "+r.Profile] = r.Class
	}
	for _, tc := range []struct{ key, caller, profile, want string }{
		{"DELETE /api/v1/admin/categories/{id}", "admin", "base", "2xx"},
		{"DELETE /api/v1/admin/categories/{id}/types/{typeId}", "admin", "base", "2xx"},
		{"DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}", "admin", "base", "2xx"},
		{"DELETE /api/v1/admin/sla/policies/{id}", "admin", "base", "2xx"},
		{"DELETE /api/v1/me/api-keys/{id}", "admin", "base", "2xx"},
		{"DELETE /api/v1/me/api-keys/{id}", "staff", "base", "2xx"},
		{"DELETE /api/v1/admin/users/{id}/passkeys/{credId}", "admin", "base", "2xx"},
		{"POST /api/v1/admin/webhooks/{id}/deliveries/{delivery}/redeliver", "admin", "base", "2xx"},
		{"DELETE /api/v1/admin/api-keys/{id}", "admin_key:credentials:write", "base", "2xx"},
		{"PUT /api/v1/admin/custom-fields/order", "admin", "base", "2xx"},
		{"PUT /api/v1/admin/email-templates/{name}", "admin", "base", "2xx"},
		{"PUT /api/v1/tickets/{id}/custom-fields", "staff@out", "base", "2xx"},
		{"GET /api/v1/tickets/{id}/attachments/{attachId}", "staff@out", "base", "2xx"},
		{"GET /api/v1/tickets/{id}/attachments/{attachId}", "oauth_user_role", "base", "2xx"},
		{"POST /api/v1/tickets/{id}/follow-up", "staff@out", "base", "2xx"},
		{"POST /api/v1/guest/follow-up", "guest", "guests_on", "2xx"},
	} {
		require.Equal(t, tc.want, got[tc.key+" | "+tc.caller+" | "+tc.profile], "%s as %s in %s", tc.key, tc.caller, tc.profile)
	}
}
