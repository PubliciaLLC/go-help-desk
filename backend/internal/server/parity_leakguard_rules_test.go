package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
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
			bad, _ := parityJudge(mustCaller(t, "half"), tc.key, tc.profile, tc.class, parityErrorCodeOf(tc.class), "")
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
	staff := mustCaller(t, "staff")
	anon := mustCaller(t, "anon")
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
	staff, admin := mustCaller(t, "staff"), mustCaller(t, "admin")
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
	require.Equal(t, "the ticket is not Closed", leakStateOf(out, "POST /api/v1/tickets/{id}/reopen"))
	require.Equal(t, "the ticket is Closed", leakStateOf(staff, "POST /api/v1/tickets/{id}/reopen"))
	require.Equal(t, "", leakStateOf(staff, "GET /api/v1/tickets"))
}

func TestParityJudge_AnExceptionIsNeededOnlyWhereTheCellDepartsFromIt(t *testing.T) {
	req := mustCaller(t, "req")
	// A requester's priority is refused by the cell and accepted by the door.
	bad, used := parityJudge(req, "POST /api/v1/tickets#priority", "base", "2xx", "", "")
	require.Empty(t, bad)
	require.NotEmpty(t, used, "the Refused cell is departed from, so the Exception is what excuses the row")
	bad, used = parityJudge(req, "POST /api/v1/tickets#priority", "base", "403:forbidden", "", "")
	require.Empty(t, bad)
	require.Empty(t, used, "the cell's own refusal needs no Exception")
	// And an Exception of another persona excuses nothing for this one.
	staff := mustCaller(t, "staff")
	bad, _ = parityJudge(staff, "POST /api/v1/tickets#priority", "base", "409:conflict", "", "")
	require.Empty(t, bad, "a Yes cell may answer a 409 of its own")
	_ = capability.Exceptions
}

func TestParityJudge_ExercisedIsWhatARowAnswers(t *testing.T) {
	req := mustCaller(t, "req")
	row := leakResult{C: req, Key: "POST /api/v1/tickets#priority", Profile: "base", Class: "2xx"}
	require.NotEmpty(t, leakExercises(row), "a requester's 2xx on #priority is the Exception's own answer")
	row.Class = "403:forbidden"
	require.Empty(t, leakExercises(row))
	row = leakResult{C: mustCaller(t, "anon"), Key: "GET /api/v1/categories", Profile: "base", Class: "401:unauthorized"}
	require.NotEmpty(t, leakExercises(row), "a 401 with its code is the 401 Exception")
	row.Profile = "guests_on"
	require.Empty(t, leakExercises(row), "with submission on the Exception does not hold")
	row = leakResult{C: mustCaller(t, "anon"), Key: "POST /api/v1/guest/tickets", Profile: "guests_on", Class: "2xx"}
	require.NotEmpty(t, leakExercises(row), "the guest form is read as the Guest column (AnonymousAs)")
}
