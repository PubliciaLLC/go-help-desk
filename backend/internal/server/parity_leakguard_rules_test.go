package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
)

// The unit tests of what step 2d added to the leak guard (parityJudge): a session
// that owes its second factor, a 401 spelt with or without its code, the state of
// the object an Exception names, and the catalogue's 401 read as an Exception.
// No database.

func TestParityJudge_AHalfSession(t *testing.T) {
	cases := []struct {
		name, key, profile, class string
		wantBad                   bool
	}{
		{"a ticket list: mfa_required", "GET /api/v1/tickets", "base", "403:mfa_required", false},
		{"a ticket list: a 2xx is a leak", "GET /api/v1/tickets", "base", "2xx", true},
		{"a ticket list: the plain 403 is not the router's answer", "GET /api/v1/tickets", "base", "403:forbidden", true},
		{"a closed cell is mfa_required too", "POST /api/v1/tickets/{id}/close", "base", "403:mfa_required", false},
		{"a closed cell, forbidden is not what the router says first", "POST /api/v1/tickets/{id}/close", "base", "403:forbidden", true},
		{"an admin route", "GET /api/v1/admin/users", "base", "403:mfa_required", false},
		{"an admin route, 404", "GET /api/v1/admin/users", "base", "404:not_found", true},
		{"/me is behind it too", "GET /api/v1/me", "base", "2xx", true},
		{"in a profile", "GET /api/v1/tickets#?scope=unassigned", "available_staff", "403:mfa_required", false},
		{"signing out is admitted", "POST /api/v1/auth/local/logout", "base", "2xx", false},
		{"proving the factor is admitted: its own 401", "POST /api/v1/auth/local/mfa/verify", "base", "401:invalid_mfa_code", false},
		{"a public route reads no credential", "GET /api/v1/site", "base", "2xx", false},
		{"a guest route is GuestAuth's 404", "GET /api/v1/guest/ticket", "base", "404:not_found", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad, _ := parityJudge(parityCallerT(t, "half"), tc.key, tc.profile, tc.class, parityErrorCodeOf(tc.class), "")
			if tc.wantBad {
				require.NotEmpty(t, bad, "%s -> %s should be flagged", tc.key, tc.class)
			} else {
				require.Empty(t, bad, "%s -> %s should pass", tc.key, tc.class)
			}
		})
	}
}

// parityErrorCodeOf is the code of a class spelt "status:code", and the router's
// "unauthorized" for a bare 401 (the harness classifies a 401 with no code).
func parityErrorCodeOf(class string) string {
	for i := 0; i < len(class); i++ {
		if class[i] == ':' {
			return class[i+1:]
		}
	}
	if class == "401" {
		return "unauthorized"
	}
	return ""
}

func TestParityJudge_A401IsAStatus(t *testing.T) {
	staff := parityCallerT(t, "staff")
	anon := parityCallerT(t, "anon")
	// The golden may spell a 401 with its code (2b), or without (H5.2): the guard
	// reads both the same.
	for _, class := range []string{"401", "401:unauthorized"} {
		bad, _ := parityJudge(anon, "GET /api/v1/tickets", "base", class, "unauthorized", "")
		require.Empty(t, bad, "%s: no credential on a machine route is 401", class)
		bad, _ = parityJudge(staff, "GET /api/v1/tickets/{id}", "base", class, "unauthorized", "")
		require.NotEmpty(t, bad, "%s: a Yes cell never answers the router's 401", class)
		bad, _ = parityJudge(staff, "POST /api/v1/auth/local/login", "base", class, "invalid_credentials", "")
		require.Empty(t, bad, "%s: a sign-in route's own 401 is not the router's", class)
	}
	// The catalogue with guest submission off: the 401 is the declared Exception,
	// read as a status whichever way the golden spells it.
	for _, class := range []string{"401", "401:unauthorized"} {
		bad, used := parityJudge(anon, "GET /api/v1/categories", "base", class, "unauthorized", "")
		require.Empty(t, bad, class)
		require.NotEmpty(t, used, "%s: the Exception is what excuses the row", class)
	}
	bad, _ := parityJudge(anon, "GET /api/v1/categories", "base", "2xx", "", "")
	require.NotEmpty(t, bad, "the catalogue is closed to a caller with no session while guests may not submit")
	require.True(t, leakMatches("401", "401:invalid_credentials"))
	require.False(t, leakMatches("401", "403:forbidden"))
	require.True(t, leakMatches("409:ticket_closed", "409:ticket_closed"))
	require.False(t, leakMatches("409:ticket_closed", "409:ticket_not_closed"))
}

func TestParityJudge_TheObjectsStateSelectsTheException(t *testing.T) {
	staff, admin := parityCallerT(t, "staff"), parityCallerT(t, "admin")
	for _, c := range []parityCaller{staff, admin} {
		bad, used := parityJudge(c, "POST /api/v1/tickets/{id}/reopen", "base", "409:ticket_closed", "", "the ticket is Closed")
		require.Empty(t, bad, c.ID)
		require.NotEmpty(t, used, c.ID)
		bad, _ = parityJudge(c, "POST /api/v1/tickets/{id}/reopen", "base", "409:ticket_closed", "", "the ticket is not Closed")
		require.NotEmpty(t, bad, "%s: a Closed ticket's answer, from a ticket that is not", c.ID)
		bad, used = parityJudge(c, "POST /api/v1/tickets/{id}/reopen", "base", "409:ticket_not_closed", "", "the ticket is not Closed")
		require.Empty(t, bad, c.ID)
		require.NotEmpty(t, used, c.ID)
		bad, _ = parityJudge(c, "POST /api/v1/tickets/{id}/reopen", "base", "409:ticket_not_closed", "", "the ticket is Closed")
		require.NotEmpty(t, bad, "%s: the other state's answer", c.ID)
	}
	// What the state of a row is: staff@out is sent the open, out-of-scope ticket.
	out, _ := parityCallerByID("staff@out")
	require.Equal(t, "the ticket is Closed", leakStateOf(out, "POST /api/v1/tickets/{id}/reopen"), "staff@out is sent its own Closed ticket")
	require.Equal(t, "the ticket is Closed", leakStateOf(staff, "POST /api/v1/tickets/{id}/reopen"))
	require.Equal(t, "", leakStateOf(staff, "GET /api/v1/tickets"))
}

func TestParityJudge_AnExceptionIsNeededOnlyWhereTheCellDepartsFromIt(t *testing.T) {
	req := parityCallerT(t, "req")
	// A requester's priority is refused by the cell and accepted by the door.
	bad, used := parityJudge(req, "POST /api/v1/tickets#priority", "base", "2xx", "", "")
	require.Empty(t, bad)
	require.NotEmpty(t, used, "the Refused cell is departed from, so the Exception is what excuses the row")
	bad, used = parityJudge(req, "POST /api/v1/tickets#priority", "base", "403:forbidden", "", "")
	require.Empty(t, bad)
	require.Empty(t, used, "the cell's own refusal needs no Exception")
	// And an Exception of another persona excuses nothing for this one.
	staff := parityCallerT(t, "staff")
	bad, _ = parityJudge(staff, "POST /api/v1/tickets#priority", "base", "409:conflict", "", "")
	require.NotEmpty(t, bad, "a Yes cell answers a 409 only where something declares it (R.21: the judge reads every 4xx of an open cell), and the requester's Exception is not staff's")
	bad, _ = parityJudge(staff, "POST /api/v1/tickets#priority", "base", "2xx", "", "")
	require.Empty(t, bad)
	_ = captest.Exceptions
}

func TestParityJudge_ExercisedIsWhatARowAnswers(t *testing.T) {
	req := parityCallerT(t, "req")
	row := leakResult{C: req, Key: "POST /api/v1/tickets#priority", Profile: "base", Class: "2xx"}
	require.NotEmpty(t, leakExercises(row), "a requester's 2xx on #priority is the Exception's own answer")
	row.Class = "403:forbidden"
	require.Empty(t, leakExercises(row))
	row = leakResult{C: parityCallerT(t, "anon"), Key: "GET /api/v1/categories", Profile: "base", Class: "401:unauthorized"}
	require.NotEmpty(t, leakExercises(row), "a 401 with its code is the 401 Exception")
	row.Profile = "guests_on"
	require.Empty(t, leakExercises(row), "with submission on the Exception does not hold")
	row = leakResult{C: parityCallerT(t, "anon"), Key: "POST /api/v1/guest/tickets#priority", Profile: "guests_on", Class: "2xx"}
	require.NotEmpty(t, leakExercises(row), "the guest form is read as the Guest column (AnonymousAs)")
}

// The canary guard's own rules: who may read each, with no database.
func TestLeakCanaries_WhoMayRead(t *testing.T) {
	byName := map[string]leakCanary{}
	for _, c := range leakCanaries() {
		byName[c.Name] = c
	}
	row := func(caller, profile string) leakResult {
		c, ok := parityCallerByID(caller)
		require.True(t, ok, caller)
		return leakResult{C: c, Profile: profile}
	}
	cases := []struct {
		canary, caller, profile string
		may                     bool
	}{
		{"internal note", "staff", "base", true},
		{"internal note", "admin", "base", true},
		{"internal note", "req", "base", false},
		{"internal note", "req", "users_items", false},
		{"internal note", "oauth_user_role", "base", false},
		{"internal note", "guest", "guests_on", false},
		{"internal note", "anon", "base", false},

		{"hidden field value", "staff", "base", true},
		{"hidden field value", "req", "base", false},
		{"hidden field value", "req", "users_items", true},
		{"hidden field value", "oauth_user_role", "users_items", false}, // another account's ticket

		{"item name", "req", "base", false},
		{"item name", "req", "users_items", true},
		{"item name", "oauth_user_role", "users_items", true},
		{"item name", "guest", "guests_on", false},
		{"item name", "guest", "guests_types_items", true},
		{"item name", "anon", "guests_types_items", true},
		{"item name", "anon", "guests_attach", false},

		{"out-of-scope ticket id", "admin", "scope_on", true},
		{"out-of-scope ticket id", "staff", "base", true},
		{"out-of-scope ticket id", "staff", "scope_on", false},
		{"out-of-scope ticket id", "oauth", "scope_on", false},
		{"out-of-scope ticket id", "req", "base", false},
		{"another requester's name", "staff", "base", true},
		{"another requester's name", "staff", "scope_on", false},
		{"another requester's name", "admin_key:users:read", "base", true},
		{"another requester's name", "guest", "guests_on", false},

		{"webhook url path", "admin", "base", true},
		{"webhook url path", "admin_stale", "base", true},
		{"webhook url path", "admin_key:webhooks:read", "base", false}, // a key reads url_masked only
		{"webhook url path", "staff", "base", false},

		{"archived type", "staff", "base", true},
		{"archived type", "admin_key:categories:read", "base", true},
		{"archived type", "req", "base", false},
		{"archived item", "anon", "guests_types_items", false},

		// The names of two fields (R.21): the item level's is the requester's where Items is on,
		// and a field the form does not show is staff's alone.
		{"item field name", "staff", "base", true},
		{"item field name", "admin", "base", true},
		{"item field name", "req", "base", false},
		{"item field name", "req", "users_items", true},
		{"item field name", "guest", "guests_on", false},
		{"item field name", "anon", "guests_types_items", true},
		{"form-hidden field name", "staff", "base", true},
		{"form-hidden field name", "admin", "base", true},
		{"form-hidden field name", "req", "users_items", false},
		{"form-hidden field name", "guest", "guests_types_items", false},

		// A staff-only field (#603): its name and its value are staff's and an administrator's alone.
		{"staff-only field name", "staff", "base", true},
		{"staff-only field name", "admin", "base", true},
		{"staff-only field name", "req", "users_items", false},
		{"staff-only field name", "cc", "cc_on", false},
		{"staff-only field name", "guest", "guests_types_items", false},
		{"staff-only field name", "anon", "guests_types_items", false},
		{"staff-only field value", "staff", "base", true},
		{"staff-only field value", "admin", "base", true},
		{"staff-only field value", "req", "users_items", false},
		{"staff-only field value", "cc", "cc_on", false},
		{"staff-only field value", "oauth_user_role", "users_items", false},

		// The copy recipients (DESIGN §5): a copy's address is the requester's, staff's and an
		// administrator's, and a read-only link's own; a copy's account is staff's and an
		// administrator's alone.
		{"copy address", "req", "cc_on", true},
		{"copy address", "staff", "base", true},
		{"copy address", "admin", "base", true},
		{"copy address", "cc_link_ro", "cc_on", true},
		{"copy address", "cc", "cc_on", false},
		{"copy address", "cc_link", "cc_on", false},
		{"copy address", "anon", "base", false},
		{"copy account", "staff", "cc_on", true},
		{"copy account", "admin", "base", true},
		{"copy account", "req", "cc_on", false},
		{"copy account", "cc", "cc_on", false},
		{"copy account", "cc_link", "cc_on", false},
	}
	for _, tc := range cases {
		c, ok := byName[tc.canary]
		require.True(t, ok, tc.canary)
		require.Equal(t, tc.may, c.May(row(tc.caller, tc.profile)), "%s / %s / %s", tc.canary, tc.caller, tc.profile)
	}
	// H5.4's six, the two archived entries, the two field names, the two copy canaries and a
	// staff-only field's name and value.
	require.Len(t, byName, 14)
}

func TestLeakEcho_AnErrorThatGivesBackTheCallersOwnPath(t *testing.T) {
	id := "6b2f2a3c-0000-4000-8000-000000000001"
	r := leakResult{Status: 404, Path: "/api/v1/tickets/" + id + "/replies"}
	require.True(t, leakEcho(r, id), "a 404 to a request that named it tells nothing new")
	r.Status = 200
	require.False(t, leakEcho(r, id), "a 2xx that carries it is the ticket")
	r = leakResult{Status: 404, Path: "/api/v1/tickets"}
	require.False(t, leakEcho(r, id), "a 404 to a request that did not name it must not carry it")
}

func TestLeakBodyCapProblems_Rules(t *testing.T) {
	row := func(caller, key, profile, body string) leakResult {
		c, ok := parityCallerByID(caller)
		require.True(t, ok, caller)
		return leakResult{C: c, Key: key, Profile: profile, Status: 200, Type: "application/json", Body: []byte(body)}
	}
	audit := "GET /api/v1/tickets/{id}/audit"
	cases := []struct {
		name string
		r    leakResult
		bad  bool
	}{
		{"staff, the door and the kind", row("staff", audit, "base", `[{"id":"1","action":"updated","via":"api","credential_kind":"api_key"}]`), false},
		{"nobody reads the credential's id in a ticket feed", row("admin", audit, "base", `[{"id":"1","action":"updated","credential_id":"x"}]`), true},
		{"the admin audit view names it, to an administrator", row("admin", "GET /api/v1/admin/audit", "base", `{"entries":[{"credential_id":"x","via":"api"}]}`), false},
		{"and to nobody else", row("staff", "GET /api/v1/admin/audit", "base", `{"entries":[{"credential_id":"x"}]}`), true},
		{"a requester is not told the door", row("req", "GET /api/v1/tickets/{id}", "base", `{"via":"mcp"}`), true},
		{"a guest is not told the kind", row("guest", "GET /api/v1/guest/ticket", "guests_on", `{"credential_kind":"api_key"}`), true},
		{"staff, a diff while the setting is off", row("staff", audit, "base", `[{"id":"1","action":"updated","before":{"a":1},"after":{"a":2}}]`), true},
		{"staff, a diff while it is on", row("staff", audit, "history_on", `[{"id":"1","action":"updated","before":{"a":1},"after":{"a":2}}]`), false},
		{"an administrator always has it", row("admin", audit, "base", `[{"id":"1","action":"updated","after":{"a":2}}]`), false},
		{"staff, a follow entry while follow is off", row("staff", audit, "base", `[{"id":"1","action":"followed"}]`), true},
		{"staff, a follow entry while follow is on", row("staff", audit, "follow_audit_on", `[{"id":"1","action":"followed"}]`), false},
		{"a feed entry with a key nobody listed", row("admin", audit, "base", `[{"id":"1","action":"updated","ip_address":"1.2.3.4"}]`), true},
		{"a status timeline entry", row("staff", "GET /api/v1/tickets/{id}/history", "base", `[{"id":"1","ticket_id":"2","to_status_name":"New","created_at":"x"}]`), false},
		{"a status timeline entry with a key nobody listed", row("staff", "GET /api/v1/tickets/{id}/history", "base", `[{"id":"1","session_token":"x"}]`), true},
		{"the feed to a requester", row("req", audit, "base", `[{"id":"1","action":"updated"}]`), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := leakBodyCapProblems(tc.r)
			if tc.bad {
				require.NotEmpty(t, bad)
			} else {
				require.Empty(t, bad)
			}
		})
	}
}

func TestLeakAllowListCheck_FieldValuesAndMe(t *testing.T) {
	row := func(caller, key, body string) leakResult {
		c, ok := parityCallerByID(caller)
		require.True(t, ok, caller)
		return leakResult{C: c, Key: key, Profile: "base", Status: 200, Type: "application/json", Body: []byte(body)}
	}
	_, bad := leakAllowListCheck(row("req", "GET /api/v1/tickets/{id}/custom-fields", `[{"field_def_id":"1","field_name":"n","field_type":"text","value":"v"}]`))
	require.Empty(t, bad)
	shapes, bad := leakAllowListCheck(row("req", "GET /api/v1/tickets/{id}/custom-fields", `[{"field_def_id":"1","field_name":"n","field_type":"text","value":"v","ticket_id":"t","updated_at":"x"}]`))
	require.Len(t, bad, 2, "a requester is not told which ticket or when")
	require.Equal(t, 1, shapes.Values)
	_, bad = leakAllowListCheck(row("guest", "GET /api/v1/guest/ticket", `{"replies":[{"field_def_id":"1","field_name":"n"}]}`))
	require.NotEmpty(t, bad, "a guest is shown no field value")

	me := `{"id":"1","email":"a","role":"user","reauth_methods":["password"],"reauth_sso":"oidc","needs_backup_factor":false}`
	_, bad = leakAllowListCheck(row("req", "GET /api/v1/me", me))
	require.Empty(t, bad, "reauth_methods, reauth_sso and needs_backup_factor are sent to every session")
	_, bad = leakAllowListCheck(row("req", "GET /api/v1/me", `{"id":"1","can_create_api_keys":true}`))
	require.NotEmpty(t, bad, "what only staff are told")
	_, bad = leakAllowListCheck(row("oauth_user_role", "GET /api/v1/me", `{"machine":true,"role":"user","scopes":["tickets:read"]}`))
	require.Empty(t, bad)
	_, bad = leakAllowListCheck(row("oauth_user_role", "GET /api/v1/me", `{"machine":true,"role":"user","scopes":[],"email":"x"}`))
	require.NotEmpty(t, bad, "a machine credential is told what it is, not whose account")
}

func TestLeakListClass_AndSelection(t *testing.T) {
	for id, want := range map[string]string{
		"anon": "guest", "guest": "guest", "req": "requester", "oauth_user_role": "requester",
		"staff": "", "admin": "", "half": "", "disabled_owner_key": "", "staff@out": "", "req@other": "requester",
	} {
		c, ok := parityCallerByID(id)
		require.True(t, ok, id)
		require.Equal(t, want, leakListClass(c), id)
	}
	// The body caps pull the feed into the profile that changes only its body.
	staffKeys := parityProfileKeys("history_on", capability.Staff)
	require.Contains(t, staffKeys, "GET /api/v1/tickets/{id}/audit")
	require.Contains(t, parityProfileKeys("follow_audit_on", capability.Staff), "GET /api/v1/tickets/{id}/audit")
	require.NotContains(t, parityProfileKeys("sla_on", capability.Requester), "GET /api/v1/tickets/{id}/audit")
	for _, id := range []string{"anon", "guest", "req", "oauth_user_role"} {
		c, _ := parityCallerByID(id)
		require.True(t, parityRequesterClass(c), id)
	}
	c, _ := parityCallerByID("staff")
	require.False(t, parityRequesterClass(c))
}
