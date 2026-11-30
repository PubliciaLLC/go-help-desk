package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The leak guard is what the matrix's verdict rests on: a guard that passes a
// leak is a golden that agrees with itself. These hold it to the rules of H5.4,
// row by row, with no database.
func TestParityGuard(t *testing.T) {
	cases := []struct {
		name            string
		caller, key, pf string
		class           string
		wantBad         bool
		code            string // of the error envelope; a 401 with none is the router's unauthorized
	}{
		// A Refused cell allows only 401, 403 and 404.
		{"staff refused close, 403", "staff", "POST /api/v1/tickets/{id}/close", "base", "403:forbidden", false, ""},
		{"staff refused close, 404", "staff", "POST /api/v1/tickets/{id}/close", "base", "404:not_found", false, ""},
		{"staff refused close, 2xx is a leak", "staff", "POST /api/v1/tickets/{id}/close", "base", "2xx", true, ""},
		{"staff refused close, 409 is not a refusal", "staff", "POST /api/v1/tickets/{id}/close", "base", "409:conflict", true, ""},
		{"another route's Exception does not excuse this one", "staff", "POST /api/v1/tickets/{id}/close", "base", "409:ticket_closed", true, ""},
		{"staff refused close, 400 is not a refusal", "staff", "POST /api/v1/tickets/{id}/close", "base", "400:bad_request", true, ""},
		{"admin may close", "admin", "POST /api/v1/tickets/{id}/close", "base", "2xx", false, ""},
		{"admin may close, and is not refused", "admin", "POST /api/v1/tickets/{id}/close", "base", "403:forbidden", true, ""},

		// A gated cell is 403:forbidden while its setting is off, per profile.
		{"available queue, closed in base", "staff", "GET /api/v1/tickets#?scope=unassigned", "base", "403:forbidden", false, ""},
		{"available queue, closed in base, 2xx is a leak", "staff", "GET /api/v1/tickets#?scope=unassigned", "base", "2xx", true, ""},
		{"available queue, open for staff", "staff", "GET /api/v1/tickets#?scope=unassigned", "available_staff", "2xx", false, ""},
		{"available queue, open, a refusal is not what the cell says", "staff", "GET /api/v1/tickets#?scope=unassigned", "available_staff", "403:forbidden", true, ""},
		{"available queue, the admin is never closed out", "admin", "GET /api/v1/tickets#?scope=unassigned", "base", "2xx", false, ""},

		// An Exception that holds adds its class; it replaces nothing.
		{"reopen, closed in base: 403 is the cell", "staff", "POST /api/v1/tickets/{id}/reopen", "base", "403:forbidden", false, ""},
		{"reopen, closed in base: 409 ticket_closed is declared", "staff", "POST /api/v1/tickets/{id}/reopen", "base", "409:ticket_closed", false, ""},
		{"reopen, closed in base: 2xx is not", "staff", "POST /api/v1/tickets/{id}/reopen", "base", "2xx", true, ""},
		{"reopen, open for staff: 2xx", "staff", "POST /api/v1/tickets/{id}/reopen", "reopen_staff", "2xx", false, ""},
		{"reopen, open for staff: the 409 of a closed policy is not the answer of an open one", "staff", "POST /api/v1/tickets/{id}/reopen", "reopen_staff", "409:ticket_closed", true, ""},
		{"reopen for admin only: staff closed, admin open", "staff", "POST /api/v1/tickets/{id}/reopen", "reopen_admin", "2xx", true, ""},

		// The object check: out of scope is not found, in the run that enforces scope.
		{"out of scope, scope on: 404", "staff@out", "GET /api/v1/tickets/{id}", "scope_on", "404:not_found", false, ""},
		{"out of scope, scope on: 2xx is a leak", "staff@out", "GET /api/v1/tickets/{id}", "scope_on", "2xx", true, ""},
		{"out of scope, scope on: the close route is the same", "staff@out", "POST /api/v1/tickets/{id}/close", "scope_on", "403:forbidden", true, ""},
		{"out of scope, scope on: a route with a Y cell is too", "staff@out", "GET /api/v1/tickets/{id}/canned-responses", "scope_on", "2xx", true, ""},
		{"out of scope, scope off: there is no out", "staff@out", "GET /api/v1/tickets/{id}", "base", "2xx", false, ""},
		{"in scope: 2xx", "staff", "GET /api/v1/tickets/{id}", "scope_on", "2xx", false, ""},
		{"a list has no out", "staff@out", "GET /api/v1/tickets", "scope_on", "2xx", false, ""},

		// The catalogue is opened to a caller with no session while guests may submit.
		{"anon on the catalogue, submission off: 401", "anon", "GET /api/v1/categories", "base", "401", false, ""},
		{"anon on the catalogue, submission off: a list is a leak", "anon", "GET /api/v1/categories", "base", "2xx", true, ""},
		{"anon on the catalogue, submission on: the list", "anon", "GET /api/v1/categories", "guests_on", "2xx", false, ""},
		{"anon on the types, submission on, types off: the empty list is declared", "anon", "GET /api/v1/categories/{id}/types", "guests_on", "2xx", false, ""},
		{"anon on the types, types on: the 401 of submission off does not hold", "anon", "GET /api/v1/categories/{id}/types", "guests_types_items", "401", true, ""},
		{"anon on the types, types on: the list", "anon", "GET /api/v1/categories/{id}/types", "guests_types_items", "2xx", false, ""},

		// A route that reads no credential is read as the persona AnonymousAs names.
		{"the guest form, to a signed-in staff member, is the Guest cell: closed in base", "staff", "POST /api/v1/guest/tickets", "base", "403:forbidden", false, ""},
		{"the guest form, the same: its 404 is declared", "staff", "POST /api/v1/guest/tickets", "base", "404:not_found", false, ""},
		{"the guest form, the same: 2xx is a leak", "staff", "POST /api/v1/guest/tickets", "base", "2xx", true, ""},
		{"the guest form, submission on: it is open", "staff", "POST /api/v1/guest/tickets", "guests_on", "2xx", false, ""},

		// What the contract has no class for.
		{"a 5xx fails whatever the cell", "admin", "GET /api/v1/me", "base", "5xx", true, ""},
		{"an unclassified answer fails", "admin", "GET /api/v1/me", "base", "404:?", true, ""},

		// The caller's class: no credential on a route that asks one is 401.
		{"anon on a machine route", "anon", "GET /api/v1/tickets", "base", "401", false, ""},
		{"anon on a machine route, 403 is not what the router says", "anon", "GET /api/v1/tickets", "base", "403:forbidden", true, ""},
		{"guest link on a session route", "guest", "GET /api/v1/me/api-keys", "base", "401", false, ""},
		{"staff on a guest route is GuestAuth's 404", "staff", "GET /api/v1/guest/ticket", "base", "404:not_found", false, ""},
		{"staff on a guest route, 2xx is a leak", "staff", "GET /api/v1/guest/ticket", "base", "2xx", true, ""},

		// The router answers a machine credential on a session route before the cell.
		{"a key on a session route: session_required", "staff_key:tickets:read", "POST /api/v1/me/api-keys", "base", "403:session_required", false, ""},
		{"a key on a session route: the role first", "staff_key:tickets:read", "GET /api/v1/admin/users/{id}/passkeys", "base", "403:forbidden", false, ""},
		{"a key on a session route: the scope", "staff_key:none", "GET /api/v1/me/api-keys", "base", "403:insufficient_scope", false, ""},
		{"a key on a session route, 2xx is a leak", "staff_key:tickets:read", "GET /api/v1/me/api-keys", "base", "2xx", true, ""},
		{"a key on a session route, a 404 is not the router's", "staff_key:tickets:read", "GET /api/v1/me/api-keys", "base", "404:not_found", true, ""},

		// A key without the scope is refused for it before the cell is read.
		{"a key with the wrong scope, before a closed gate", "staff_key:tickets:read", "POST /api/v1/tickets/{id}/reopen", "base", "403:insufficient_scope", false, ""},
		{"a key with the wrong scope, 2xx is a leak", "staff_key:groups:read", "GET /api/v1/tickets/{id}", "base", "2xx", true, ""},
		{"a demoted administrator's key is a key", "demoted_admin_key", "POST /api/v1/tickets/{id}/reopen", "base", "403:insufficient_scope", false, ""},
		{"a key with no scope", "staff_key:none", "GET /api/v1/tickets/{id}", "base", "403:insufficient_scope", false, ""},
		{"a write scope covers the read", "staff_key:tickets:write", "GET /api/v1/tickets/{id}", "base", "2xx", false, ""},
		{"a dead key is 401", "disabled_owner_key", "GET /api/v1/tickets/{id}", "base", "401", false, ""},
		{"a dead key, a list is a leak", "demoted_owner_key", "GET /api/v1/tickets", "base", "2xx", true, ""},
		{"a dead key on a public route reads no credential", "disabled_owner_key", "GET /health", "base", "2xx", false, ""},

		// A Yes cell never answers 401 or 403:forbidden to a caller of its class.
		{"a Yes cell, 2xx", "staff", "GET /api/v1/tickets/{id}", "base", "2xx", false, ""},
		// The live judge reads every 4xx of an open cell (R.21, G1), not only 401 and 403:
		// a 404 to a caller who may open the ticket is a request that named nothing, or a
		// cell that is wrong, and nothing declares it.
		{"a Yes cell, 404 (an object that is not there) is the body's fault, undeclared", "staff", "GET /api/v1/tickets/{id}", "base", "404:not_found", true, ""},
		{"a Yes cell, 409 undeclared", "admin", "POST /api/v1/admin/tags", "base", "409:tag_in_use", true, ""},
		{"a Yes cell, 400 undeclared", "admin", "POST /api/v1/admin/tags", "base", "400:bad_request", true, ""},
		{"a Yes cell, a 429 no Exception allows", "admin", "POST /api/v1/admin/tags", "base", "429", true, ""},
		{"a Yes cell, a 405 no Exception allows", "admin", "POST /api/v1/admin/tags", "base", "405:method_not_allowed", true, ""},
		{"a Yes cell, a 403 with a code of its own that no Exception allows", "admin", "POST /api/v1/admin/tags", "base", "403:something_else", true, ""},
		{"a Yes cell, a declared answer is not a fault", "admin", "GET /api/v1/tickets#?limit=0", "base", "400:invalid_limit", false, ""},
		{"a Yes cell, a 5xx is a fault", "admin", "POST /api/v1/admin/tags", "base", "5xx", true, ""},
		{"a machine's variant scope: requester search asks requester_search:read beside tickets:read", "staff_key:tickets:read", "GET /api/v1/tickets#?requester=x", "base", "403:insufficient_scope", false, ""},
		{"and a 2xx from a key without it is a leak", "staff_key:tickets:read", "GET /api/v1/tickets#?requester=x", "base", "2xx", true, ""},
		{"a Yes cell, 401", "staff", "GET /api/v1/tickets/{id}", "base", "401", true, ""},
		{"a Yes cell, 403 forbidden", "staff", "GET /api/v1/tickets/{id}", "base", "403:forbidden", true, ""},
		{"a sign-in route's own 401 is not the router's", "staff", "POST /api/v1/auth/local/login", "base", "401", false, "invalid_credentials"},
		{"the router's 401 on a sign-in route would be", "staff", "POST /api/v1/auth/local/login", "base", "401", true, "unauthorized"},
		{"a Yes cell, another 403 is the router's (a step-up)", "admin", "POST /api/v1/admin/webhooks", "base", "403:reauth_required", false, ""},

		// A variant is no wider than its route, and meets its own door too.
		{"a variant of a Refused door", "staff", "GET /api/v1/tickets#?scope=all", "base", "403:forbidden", false, ""},
		{"a variant of a Refused door, 2xx", "staff", "GET /api/v1/tickets#?scope=all", "base", "2xx", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := parityCallerT(t, tc.caller)
			code := tc.code
			if code == "" && tc.class == "401" {
				code = "unauthorized"
			}
			bad := parityGuard(c, tc.key, tc.pf, tc.class, code)
			if tc.wantBad {
				require.NotEmpty(t, bad, "%s %s %s -> %s should be flagged", tc.caller, tc.key, tc.pf, tc.class)
			} else {
				require.Empty(t, bad, "%s %s %s -> %s should pass", tc.caller, tc.key, tc.pf, tc.class)
			}
		})
	}
}
