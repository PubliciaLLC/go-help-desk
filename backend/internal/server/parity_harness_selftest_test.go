package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
)

// What holds the parity harness itself: that its callers are who they say, that
// its fixture holds what the canaries need, that a row leaves nothing behind and
// a profile is put back. A matrix whose harness is wrong records a golden that is
// wrong in the same way and agrees with itself.

func TestParityCallers_AreWhoTheTableDeclares(t *testing.T) {
	cs := parityCallers()
	require.Len(t, cs, 53, "2 unauthenticated, req, req@other, oauth_user_role, 9 staff, oauth, 25 admin, 4 edge cases, 5 connection tokens (req_oauth/*), and the 4 copy recipients (cc, cc_link, cc_link_ro, staff@cc)")

	seen := map[string]bool{}
	for _, c := range cs {
		require.False(t, seen[c.ID], "caller %s twice", c.ID)
		seen[c.ID] = true
		require.NotEmpty(t, c.How, c.ID)
		require.NotEmpty(t, c.Kind, c.ID)
		if c.Machine {
			require.NotEqual(t, "session", c.Kind, "%s is a machine caller and a session", c.ID)
		}
	}

	// One admin key for each scope the catalogue offers, so a new scope is a new caller.
	for _, s := range auth.All() {
		require.True(t, seen["admin_key:"+s.String()], "no caller for the scope %s", s)
	}
	adminKeys := 0
	for id := range seen {
		if strings.HasPrefix(id, "admin_key:") {
			adminKeys++
		}
	}
	require.Equal(t, len(auth.All())+1, adminKeys, "one for each scope, and admin_key:none")

	// The persona a caller is read as is the column of the table it stands for.
	byID := map[string]parityCaller{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	for id, want := range map[string]struct {
		p       capability.Persona
		machine bool
	}{
		"anon": {capability.Anonymous, false}, "guest": {capability.Guest, false},
		"req": {capability.Requester, false}, "req@other": {capability.Requester, false}, "oauth_user_role": {capability.Requester, true},
		"staff": {capability.Staff, false}, "staff@out": {capability.Staff, false}, "staff_key:tickets:read": {capability.Staff, true},
		"oauth": {capability.Staff, true}, "admin": {capability.Admin, false}, "admin_key:none": {capability.Admin, true},
		"admin_stale": {capability.Admin, false}, "half": {capability.Requester, false},
		"demoted_admin_key": {capability.Staff, true},
		"cc":                {capability.Requester, false}, "cc_link": {capability.Guest, false},
		"cc_link_ro": {capability.Guest, false}, "staff@cc": {capability.Staff, false},
	} {
		require.Equal(t, want.p, byID[id].Persona, id)
		require.Equal(t, want.machine, byID[id].Machine, id)
	}
	require.True(t, byID["staff@out"].Out)
	require.True(t, byID["req@other"].Out)
	require.True(t, byID["staff@cc"].Out, "staff@cc is sent the out-of-scope ticket, as a copy of it")
	require.False(t, byID["cc"].Out, "cc is sent its own ticket, which its row links it to")
	require.False(t, byID["staff"].Out)
	require.False(t, byID["req"].Out)
}

// Each caller's credential is the kind of caller its row says. GET /me answers
// every signed-in caller, so it says who the server took the credential for.
func parityHarnessEveryCallerIsWhoItSaysItIs(t *testing.T, e *parityEnv) {

	type me struct {
		Role          string          `json:"role"`
		Machine       bool            `json:"machine"`
		ReauthMethods json.RawMessage `json:"reauth_methods"`
	}
	for _, c := range parityCallers() {
		t.Run(c.ID, func(t *testing.T) {
			res := e.send(c, parityReq{Method: http.MethodGet, Path: "/api/v1/me"})
			var got me
			_ = json.Unmarshal(res.Body, &got)

			switch c.Kind {
			case "none", "guest", "cc_link", "disabled_key", "demoted_key", "connection", "demoted_connection":
				require.Equal(t, http.StatusUnauthorized, res.Status, "%s: %s", c.ID, res.Body)
				return
			case "half_session":
				// An administrator who owes the second factor is known to the server (a
				// session that does not exist would be 401) and is asked for it.
				require.Equal(t, http.StatusForbidden, res.Status, "%s: %s", c.ID, res.Body)
				require.Equal(t, "mfa_required", parityErrorCode(res.Body), "%s", res.Body)
				return
			}
			require.Equal(t, http.StatusOK, res.Status, "%s: %s", c.ID, res.Body)
			wantRole := map[capability.Persona]string{capability.Requester: "user", capability.Staff: "staff", capability.Admin: "admin"}[c.Persona]
			require.Equal(t, wantRole, got.Role, "%s: %s", c.ID, res.Body)
			// A session is told how to prove itself again; no machine credential is
			// (handler_me.go:55-59), and an OAuth client gets {machine, role, scopes} only.
			require.Equal(t, c.Machine, got.ReauthMethods == nil, "%s: %s", c.ID, res.Body)
			require.Equal(t, c.Kind == "oauth", got.Machine, "%s: %s", c.ID, res.Body)
		})
	}
}

// The canaries are in the database, and only where the fixture says: the staff
// member reads the note, the hidden field's value, the item's name and (in the
// base profile, with scope off) the other person's ticket; the requester reads
// none of the first three; only a session reads a webhook's URL.
func parityHarnessTheFixtureHoldsEveryCanary(t *testing.T, e *parityEnv) {
	staff, _ := parityCallerByID("staff")
	req, _ := parityCallerByID("req")
	admin, _ := parityCallerByID("admin")
	adminKey, _ := parityCallerByID("admin_key:webhooks:read")

	get := func(c parityCaller, path string) string {
		res := e.send(c, parityReq{Method: http.MethodGet, Path: path})
		require.Equal(t, http.StatusOK, res.Status, "%s %s: %s", c.ID, path, res.Body)
		return string(res.Body)
	}
	tk := "/api/v1/tickets/" + parityID(e.fx.tkIn)

	require.Contains(t, get(staff, tk+"/replies"), canaryNote)
	require.NotContains(t, get(req, tk+"/replies"), canaryNote, "a requester reads no internal note")

	require.Contains(t, get(staff, tk+"/custom-fields"), canaryHidden)
	require.NotContains(t, get(req, tk+"/custom-fields"), canaryHidden, "Items is off: the field only the item supplies is not the requester's")

	itemsPath := "/api/v1/categories/" + parityID(e.fx.tree.cat) + "/types/" + parityID(e.fx.tree.typ) + "/items"
	require.Contains(t, get(staff, itemsPath), canaryItem)
	require.NotContains(t, get(req, itemsPath), canaryItem, "users_show_items is off by default")

	require.Contains(t, get(admin, "/api/v1/admin/users"), canaryPerson)
	require.Contains(t, get(staff, "/api/v1/tickets/"+parityID(e.fx.tkOut)), parityID(e.fx.tkOut), "scope is off in the base profile: staff may open it")

	require.Contains(t, get(admin, "/api/v1/admin/webhooks"), canaryHook, "a session reads the URL")
	require.NotContains(t, get(adminKey, "/api/v1/admin/webhooks"), canaryHook, "a key reads url_masked only")
}

func TestParityHarness_ProfilesAreAppliedAndPutBack(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	ctx := context.Background()
	require.False(t, e.h.adminSvc.GuestSubmissionEnabled(ctx))

	e.withProfile("guests_on", func() {
		require.True(t, e.h.adminSvc.GuestSubmissionEnabled(ctx), "the profile's setting is on inside it")
		require.False(t, e.h.adminSvc.GuestsShowTypes(ctx), "and only what it sets")
	})
	require.False(t, e.h.adminSvc.GuestSubmissionEnabled(ctx), "put back afterwards")

	e.withProfile("guests_types_items", func() {
		require.True(t, e.h.adminSvc.GuestSubmissionEnabled(ctx))
		require.True(t, e.h.adminSvc.GuestsShowTypes(ctx))
	})
	require.False(t, e.h.adminSvc.GuestsShowTypes(ctx))

	e.withProfile(captest.BaseProfile, func() {
		require.False(t, e.h.adminSvc.GuestSubmissionEnabled(ctx), "the base profile changes nothing")
	})

	// A profile the capability package does not have is not one.
	_, ok := paritySets("no_such_profile")
	require.False(t, ok)
}

// A row leaves nothing behind: every table of the database has as many rows after
// a run of routes that write as it had before, and the next row sees what the
// first row saw.
func TestParityHarness_NothingEscapesTheSavepoint(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	before := e.rowCounts()

	staff, _ := parityCallerByID("staff")
	admin, _ := parityCallerByID("admin")
	req, _ := parityCallerByID("req")
	list := func(c parityCaller) string {
		res := e.send(c, parityReq{Method: http.MethodGet, Path: "/api/v1/tickets?scope=all"})
		require.Equal(t, http.StatusOK, res.Status, string(res.Body))
		return string(res.Body)
	}
	listBefore := list(admin)

	for _, w := range []struct {
		c   parityCaller
		key string
	}{
		{staff, "POST /api/v1/tickets"},
		{staff, "POST /api/v1/tickets/{id}/replies"},
		{staff, "POST /api/v1/tickets/{id}/close"},
		{staff, "PUT /api/v1/tickets/{id}/follow"},
		{req, "POST /api/v1/tickets/{id}/follow-up"},
		{req, "POST /api/v1/auth/local/logout"},
		{req, "POST /api/v1/me/sessions/revoke"},
		{admin, "POST /api/v1/admin/groups"},
		{admin, "DELETE /api/v1/admin/users/{id}"},
		{admin, "POST /api/v1/admin/tags"},
		{admin, "PATCH /api/v1/admin/settings"},
		{admin, "POST /api/v1/me/reauth"},
	} {
		row, res, ok := e.row(w.c, w.key, "base")
		require.True(t, ok, w.key)
		require.NotEqual(t, "5xx", row.Class, "%s %s: %s", w.c.ID, w.key, res.Body)
	}
	// At least some of those must have written, or the test proves nothing about
	// the rollback: the same routes outside a savepoint change the counts.
	e.exec("SAVEPOINT outside")
	_, res, _ := e.row(staff, "POST /api/v1/tickets", "base") // inside its own savepoint, rolled back
	require.Equal(t, http.StatusCreated, res.Status, string(res.Body))
	pr, _ := parityRequest("POST /api/v1/tickets", staff, e.fx)
	require.Equal(t, http.StatusCreated, e.send(staff, pr).Status)
	require.NotEqual(t, before, e.rowCounts(), "a write that is not in a savepoint is seen: the comparison below can fail")
	e.exec("ROLLBACK TO SAVEPOINT outside")

	require.Equal(t, before, e.rowCounts(), "every table has the rows it had")
	require.Equal(t, listBefore, list(admin), "and the next reader sees what the first saw")
	// The session of a caller that logged out is still good.
	res = e.send(req, parityReq{Method: http.MethodGet, Path: "/api/v1/me"})
	require.Equal(t, http.StatusOK, res.Status, "a logout in a row is undone with it: %s", res.Body)
}

// A statement that fails inside a row does not poison the rows after it.
func parityHarnessAFailedStatementDoesNotPoisonTheNextRow(t *testing.T, e *parityEnv) {
	e.savepointed(func() {
		_, err := e.h.tx.ExecContext(context.Background(), "SELECT 1/0")
		require.Error(t, err)
	})
	_, err := e.h.tx.ExecContext(context.Background(), "SELECT 1")
	require.NoError(t, err, "the transaction is usable again")
}

// Step-up: a session carries a fresh proof by default, so a step-up route answers
// its real class, and admin_stale is refused with reauth_required where the same
// route answers the administrator.
func parityHarnessTheStaleSessionIsStaleAndTheOthersAreNot(t *testing.T, e *parityEnv) {
	const key = "POST /api/v1/admin/webhooks" // step-up: always (routePolicy)

	stale, _, ok := e.row(parityCallerT(t, "admin_stale"), key, "base")
	require.True(t, ok)
	require.Equal(t, "403:reauth_required", stale.Class)

	for _, id := range []string{"admin"} {
		row, res, _ := e.row(parityCallerT(t, id), key, "base")
		require.Equal(t, "2xx", row.Class, "%s: %s", id, res.Body)
	}
}

func parityCallerT(t *testing.T, id string) parityCaller {
	t.Helper()
	c, ok := parityCallerByID(id)
	require.True(t, ok, "no caller %s", id)
	return c
}

// The logo is a file and so is an upload: a savepoint takes back neither. The
// runner puts the attachments directory back after every row, and says which rows
// had to be put back (R.15 lists them).
func TestParityHarness_WhatARouteWritesToDiskIsPutBack(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	admin, staff, anon := parityCallerT(t, "admin"), parityCallerT(t, "staff"), parityCallerT(t, "anon")

	row, _, _ := e.row(anon, "GET /api/v1/logo", "base")
	require.Equal(t, "2xx", row.Class, "the fixture uploaded a logo")
	require.Empty(t, e.diskRows, "a read changes nothing on disk")

	row, _, _ = e.row(admin, "DELETE /api/v1/admin/settings/logo", "base")
	require.Equal(t, "2xx", row.Class)
	row, _, _ = e.row(anon, "GET /api/v1/logo", "base")
	require.Equal(t, "2xx", row.Class, "the logo the last row deleted is back")

	row, _, _ = e.row(staff, "POST /api/v1/tickets/{id}/attachments", "base")
	require.Equal(t, "2xx", row.Class)
	require.Equal(t, e.disk.state, e.disk.read(t), "the upload's file is gone")
	require.Equal(t, []string{"DELETE /api/v1/admin/settings/logo", "POST /api/v1/tickets/{id}/attachments"}, e.diskRows,
		"the rows that wrote outside the transaction are listed")
}

// Nothing a route does is left in any table when the whole cross product of a
// caller has run, whatever that caller is: the runner is held to every table, not
// to the few a hand-picked list of rows touches.
func TestParityHarness_ANormalRunLeavesEveryTableAsItWas(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	before := e.rowCounts()
	for _, id := range []string{"staff", "admin", "req", "anon"} {
		c := parityCallerT(t, id)
		for _, key := range parityRouteKeys() {
			e.row(c, key, "base")
		}
	}
	require.Equal(t, before, e.rowCounts())
	require.Equal(t, e.disk.state, e.disk.read(t))
}

// Nothing is skipped without a line saying why, and a line that says "answers
// 5xx" is true: a skip that hid a route that works would hide its leaks too.
func parityHarnessEverySkipIsARealKeyThatAnswers5xx(t *testing.T, e *parityEnv) {
	admin := parityCallerT(t, "admin")
	for key, why := range harnessSkips {
		t.Run(key, func(t *testing.T) {
			_, real := captest.RouteCaps[key]
			require.True(t, real, "%s is not a RouteCaps key", key)
			require.NotEmpty(t, why)
			var res parityResult
			e.savepointed(func() { res = e.send(admin, parityBuild(key, admin, e.fx)) })
			require.GreaterOrEqual(t, res.Status, 500, "%s answers %d, not a 5xx: %s", key, res.Status, res.Body)
		})
	}
	// And the rows that run are the others: every key not in the table has a request.
	for _, key := range parityRouteKeys() {
		_, skipped := harnessSkips[key]
		_, ok := parityRequest(key, admin, e.fx)
		require.Equal(t, !skipped, ok, key)
	}
}

// The one class H5.2 does not list: with an identity provider wired the login
// routes answer a redirect, which the golden spells 3xx. The harness wires none
// (harnessSkips), so this is the only place the class is seen on a real answer.
func TestParityHarness_ALoginRouteWithAnIdentityProviderIsA3xx(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	res := oh.rawGet(t, "/api/v1/auth/oidc/login", nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	class, ok := parityClassify(res.StatusCode, body)
	require.Equal(t, http.StatusFound, res.StatusCode)
	require.Equal(t, "3xx", class)
	require.True(t, ok)
}

// The requester-role OAuth client is an account of its own, not the seeded
// requester: the ticket it is sent to is one it reported, and the seeded
// requester's is not its to open.
func parityHarnessTheOAuthRequesterIsSentToItsOwnTicket(t *testing.T, e *parityEnv) {
	c := parityCallerT(t, "oauth_user_role")
	own := parityBuild("GET /api/v1/tickets/{id}", c, e.fx)
	require.Equal(t, http.StatusOK, e.send(c, own).Status)
	other := own
	other.Path = "/api/v1/tickets/" + parityID(e.fx.tkIn)
	require.Equal(t, http.StatusNotFound, e.send(c, other).Status, "the seeded requester's ticket is not the client's")
	closed := parityBuild("POST /api/v1/tickets/{id}/follow-up", c, e.fx)
	require.Contains(t, closed.Path, parityID(e.fx.tkSvcClosed))
}

// The checks above that only read, or work inside a savepoint, share one
// environment: a fixture, 53 credentials and a transaction cost about a second each
// under -race, and what these do to it is put back by the savepoint that holds it.
// The tests that need a pristine one (a profile put back, a row that escapes the
// savepoint, the disk, a normal run leaving every table as it was) build their own.
func TestParityHarness_ReadingChecks(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	for _, c := range []struct {
		name string
		fn   func(*testing.T, *parityEnv)
	}{
		{"EveryCallerIsWhoItSaysItIs", parityHarnessEveryCallerIsWhoItSaysItIs},
		{"TheFixtureHoldsEveryCanary", parityHarnessTheFixtureHoldsEveryCanary},
		{"AFailedStatementDoesNotPoisonTheNextRow", parityHarnessAFailedStatementDoesNotPoisonTheNextRow},
		{"TheStaleSessionIsStaleAndTheOthersAreNot", parityHarnessTheStaleSessionIsStaleAndTheOthersAreNot},
		{"EverySkipIsARealKeyThatAnswers5xx", parityHarnessEverySkipIsARealKeyThatAnswers5xx},
		{"TheOAuthRequesterIsSentToItsOwnTicket", parityHarnessTheOAuthRequesterIsSentToItsOwnTicket},
	} {
		t.Run(c.name, func(t *testing.T) { c.fn(t, e) })
	}
}

// A copy recipient is read as the persona its row makes it, in the run named
// (PersonaFor, DESIGN §5). A signed-in copy is a CC on the ticket it is copied on
// and a requester everywhere else; staff@cc is a CC on the out-of-scope ticket
// only while scope is enforced and the copy switch is on (cc_scope_on); a link
// is a guest whatever it is a copy of.
func TestParityCopyCallers_ReadAsTheCopyTheyAre(t *testing.T) {
	cases := []struct {
		caller, key, profile string
		want                 capability.Persona
	}{
		{"cc", "GET /api/v1/tickets/{id}", "cc_on", capability.CC},
		{"cc", "GET /api/v1/tickets/{id}/replies", "cc_on", capability.CC},
		{"cc", "GET /api/v1/tickets", "cc_on", capability.Requester},
		{"cc", "GET /api/v1/tickets/{id}", "base", capability.CC},
		{"staff@cc", "GET /api/v1/tickets/{id}", "cc_scope_on", capability.CC},
		{"staff@cc", "GET /api/v1/tickets/{id}/replies", "cc_scope_on", capability.CC},
		{"staff@cc", "GET /api/v1/tickets/{id}", "base", capability.Staff},
		{"staff@cc", "GET /api/v1/tickets/{id}", "cc_on", capability.Staff},
		{"staff@cc", "GET /api/v1/tickets/{id}", "scope_on", capability.Staff},
		{"cc_link", "GET /api/v1/guest/ticket", "cc_guest_only", capability.Guest},
		{"cc_link_ro", "GET /api/v1/guest/ccs", "cc_on", capability.Guest},
	}
	for _, tc := range cases {
		c := parityCallerT(t, tc.caller)
		require.Equal(t, tc.want, c.PersonaFor(tc.key, tc.profile), "%s %s %s", tc.caller, tc.key, tc.profile)
	}
}

// Whether a copy is out of reach follows its switches: a signed-in copy and the
// two links are out of every ticket while the copy switch is off (and a link while
// its guest switch is), and staff@cc is out only where scope is enforced without
// the copy switch.
func TestParityCopyCallers_OutFollowsTheSwitches(t *testing.T) {
	cases := []struct {
		caller, profile string
		want            bool
	}{
		{"cc", captest.BaseProfile, true},
		{"cc", "cc_on", false},
		{"cc", "scope_on", true},
		{"cc_link", "cc_on", false},
		{"cc_link", "guests_on", true},
		{"cc_link", "cc_guest_only", false},
		{"cc_link_ro", "cc_guest_only", false},
		{"cc_link_ro", captest.BaseProfile, true},
		{"staff@cc", "scope_on", true},
		{"staff@cc", "cc_scope_on", false},
		{"staff@cc", captest.BaseProfile, false},
	}
	for _, tc := range cases {
		c := parityCallerT(t, tc.caller)
		require.Equal(t, tc.want, parityOutOfReach(c, tc.profile), "%s in %s", tc.caller, tc.profile)
	}
}
