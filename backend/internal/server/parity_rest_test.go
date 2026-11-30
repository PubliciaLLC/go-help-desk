package server_test

import (
	"context"
	"fmt"
	"net/http"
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
		if harnessSkips[k] == sso {
			out = append(out, k)
		}
	}
	return out
}

// parityPlanPart is the part of the plan one test sends: the SSO rows or the rest.
func parityPlanPart(ssoRows bool) []parityPlanned {
	var out []parityPlanned
	for _, p := range parityRestPlan() {
		if (p.Profile == paritySSOProfile) == ssoRows && paritySampled(p.Caller) {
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
// savepoint's statements, so the next row does not see it. A guest may follow up
// only a Closed ticket, and the guest caller's ticket is the open one the other
// guest rows (a reply) need.
var parityArrange = map[string]func(e *parityEnv){
	"POST /api/v1/guest/follow-up": func(e *parityEnv) {
		admin := ticket.Actor{UserID: &e.h.adminID, Role: user.RoleAdmin}
		require.NoError(e.t, e.h.ticketSvc.Close(context.Background(), e.fx.guestTicket, admin))
	},
}

// parityRowOf is e.row, with the key's arrangement made inside the savepoint, and
// able to send the keys harnessSkips holds back when an identity provider is wired
// (the sso_on rows).
func parityRowOf(e *parityEnv, c parityCaller, key, profile string) (parityRow, parityResult, bool) {
	arrange, arranged := parityArrange[key]
	if !arranged && profile != paritySSOProfile {
		return e.row(c, key, profile)
	}
	pr, ok := parityRequest(key, c, e.fx)
	if !ok && profile == paritySSOProfile {
		pr, ok = parityBuild(key, c, e.fx), true
	}
	if !ok {
		return parityRow{}, parityResult{}, false
	}
	var res parityResult
	e.savepointed(func() {
		if arranged {
			arrange(e)
		}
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
func parityRestRun(e *parityEnv, ssoRows bool) (rows []parityRow, flagged map[string][]string) {
	flagged = map[string][]string{}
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

// parityRestCheck runs one part of the plan on e, holds the rows to the guards and
// to the traces a row may leave, and compares them with their part of rest.golden
// (or writes it, with -update-parity, leaving the other part as it is).
func parityRestCheck(t *testing.T, e *parityEnv, ssoRows bool) {
	t.Helper()
	before := e.rowCounts()
	start := time.Now()
	rows, flagged := parityRestRun(e, ssoRows)
	took := time.Since(start)
	t.Logf("REST matrix (sso rows: %v): %d rows in %v (%.0f rows/s); requests %v, savepoints %v; rows that wrote to disk: %v",
		ssoRows, len(rows), took, float64(len(rows))/took.Seconds(), e.spent.Requests, e.spent.Savepoint, e.diskRows)

	require.Equal(t, before, e.rowCounts(), "a row left a trace in the database")
	require.Equal(t, e.disk.state, e.disk.read(t), "a row left a trace on disk")

	for _, k := range sortedKeys(flagged) {
		if _, known := parityKnownDisagreements[k]; known {
			continue
		}
		if _, known := parityKnownRESTRows[parityRowKey(k)]; known {
			continue
		}
		t.Errorf("the golden and the table disagree, and nothing says why: %s: %v", k, flagged[k])
	}
	for _, k := range sortedKeys(parityKnownDisagreements) {
		if _, still := flagged[k]; !still && strings.HasSuffix(k, " | "+paritySSOProfile) == ssoRows {
			t.Errorf("%s is listed as a disagreement and the guard no longer flags it: take it out of the list", k)
		}
	}

	all, err := readParityGolden(parityRestGolden)
	if *updateParity && rpRace {
		t.Fatal("-update-parity under -race would write the sampled rows only: regenerate without -race")
	}
	if *updateParity {
		if err != nil {
			all = nil // no golden yet: this part is the whole of it
		}
		require.NoError(t, writeParityGolden(parityRestGolden, parityMergeGolden(all, rows, ssoRows)))
		return
	}
	require.NoError(t, err, "no golden: run with -update-parity")
	if diff := diffParityRows(paritySampledRows(parityGoldenPart(all, ssoRows)), rows); len(diff) > 0 {
		t.Errorf("rest.golden differs from what the server answers (-update-parity to regenerate):\n%s", joinLines(diff))
	}
}

// parityMergeGolden is the golden after one test regenerates its part: the new rows
// and the rows of the other part as they were.
func parityMergeGolden(existing, rows []parityRow, ssoRows bool) []parityRow {
	return append(parityGoldenPart(existing, !ssoRows), rows...)
}

// parityKnownRESTRows is every row of this matrix the guards flag whose answer is
// known and explained, for every caller, keyed "route | profile": a row that is not
// the table's to explain, so it is not a parityKnownDisagreements entry (those are
// the table and the golden at odds), but a fact about what the route answers. Each
// is held to still being flagged (TestParityMatrix_RESTKnownRowsStillHappen).
var parityKnownRESTRows = map[string]string{
	"POST /api/v1/auth/saml/acs | sso_on": "a refused assertion is answered by the SAML library's own handler: 403 with the body 'Forbidden' as text/plain, not the API's error envelope (handleSAMLACS hands the request to the library's middleware). Every other refusal in the API is the envelope; this one cannot be classified by code, which is the finding. The fix is the library's OnError, which is production code and not this step's",
}

// parityRowKey is "route | profile" of a "caller | route | profile" disagreement key.
func parityRowKey(k string) string {
	parts := strings.SplitN(k, " | ", 2)
	if len(parts) != 2 {
		return k
	}
	return parts[1]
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
	e, cleanup := newParityMatrixEnv(t)
	defer cleanup()
	parityRestCheck(t, e, false)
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
	e, cleanup := newParityMatrixEnv(t)
	defer cleanup()
	newOIDCHarnessOn(t, e.h)
	idp := newFakeSAMLIdP(t)
	res := e.h.doSession(t, e.h.session(t, asAdmin), http.MethodPut, "/api/v1/admin/saml", map[string]any{
		"metadata_url": idp.URL, "cert_pem": validSAMLCert, "key_pem": validSAMLKey,
	})
	res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode, "PUT /admin/saml")
	parityRestCheck(t, e, true)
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
// matrix sends, or a sign-in route's own 401 (a code other than unauthorized).
func parityHandlerReached(key, class string) bool {
	if class == "2xx" || (strings.HasPrefix(class, "401:") && class != "401:unauthorized") {
		return true
	}
	for _, d := range parityDeclaredAnswers[key] {
		if d.Class == class {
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
				reached := false
				parityWith(e, parityStrictSettings[key], func() {
					for _, id := range parityStrictCallers {
						c := mustCallerE(id)
						pr, ok := parityRequest(key, c, e.fx)
						if !ok || pr.Body == nil || pr.Raw != nil {
							return
						}
						if _, arranged := parityArrange[key]; arranged {
							continue // a row that needs arranging is held to its own row
						}
						if class, _ := parityTry(e, c, pr); parityHandlerReached(key, class) {
							found = append(found, parityStrictKey{key, c, profile})
							reached = true
							return
						}
					}
				})
				if !reached {
					if pr, ok := parityRequest(key, mustCallerE("admin"), e.fx); ok && pr.Body != nil && pr.Raw == nil {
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
	e, cleanup := newParityMatrixEnv(t)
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

// TestParityMatrix_RESTKnownRowsStillHappen holds each known row to a row of the golden
// the guard still flags, so the list is neither longer nor shorter than the truth.
func TestParityMatrix_RESTKnownRowsStillHappen(t *testing.T) {
	rows, err := readParityGolden(parityRestGolden)
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, r := range rows {
		c := mustCaller(t, r.Caller)
		if len(parityGuard(c, r.Route, r.Profile, parityStatusClass(r.Class), "")) > 0 {
			seen[r.Route+" | "+r.Profile] = true
		}
	}
	for _, k := range sortedKeys(parityKnownRESTRows) {
		require.True(t, seen[k], "%s is a known row and no row of the golden is flagged for it any more", k)
		require.NotEmpty(t, parityKnownRESTRows[k])
	}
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := parityBodyFault(mustCaller(t, tc.caller), tc.key, tc.profile, tc.class)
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
		c := mustCaller(t, r.Caller)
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
	for _, key := range sortedKeys(parityDeclaredAnswers) {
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
