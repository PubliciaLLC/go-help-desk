package server_test

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// The request each RouteCaps key is sent (DESIGN H5.3, "each variant has a body
// in parityBodies"). A key names a route, and a route needs path parameters, a
// body and sometimes a query; these are the fixture's. Bodies are strict JSON
// (an undeclared member is 400 unknown_field), sent with Content-Type
// application/json, and a route with an optional body gets none for its base key.
//
// This is step 1's version: every key has a request, enough for each to reach its
// handler for the callers the spike runs (staff and the administrator), and the
// requests of step 2a's review refine it. The unit of work is the key; what a key
// is sent does not depend on the caller except in three places, all named:
// parityTicket (the ticket a caller is sent to), the on-behalf and phone bodies
// (a staff caller names a reporter; the same body is sent to everyone, so that a
// requester is refused for what the cell says and not for a body that says
// nothing).

// parityReq is one request, ready to send.
type parityReq struct {
	Method, Path string
	Body         any    // marshalled as JSON when Raw is nil
	Raw          []byte // a body that is not JSON (multipart)
	ContentType  string
	Header       map[string]string
}

// parityBody is what a key adds to its route.
type parityBody struct {
	Body        any
	Query       string
	Raw         []byte
	ContentType string
}

// harnessSkips is every key the matrix does not send, and why. Nothing is skipped
// without a line here (DESIGN H5.4: never silently), and TestParityHarness_EverySkipIsAKeyWithAReason
// holds each to a real key. Each is a route whose answer in this harness is a 5xx
// that says "not available", which the golden refuses by rule (H5.2: a 5xx row
// fails); none is a fault of the route.
var harnessSkips = map[string]string{
	"GET /api/v1/auth/oidc/login":                                 sso,
	"GET /api/v1/auth/oidc/callback":                              sso,
	"GET /api/v1/auth/saml/login":                                 sso,
	"POST /api/v1/auth/saml/acs":                                  sso,
	"GET /api/v1/auth/saml/complete":                              sso,
	"GET /api/v1/auth/saml/metadata":                              sso,
	"POST /api/v1/auth/forgot-password":                           "answers 503 email_not_configured: the harness has no SMTP, and a configured one would make /admin/email-templates/{name}/test dial it",
	"POST /api/v1/admin/email-templates/{name}/test":              "answers 503 email_not_configured: the harness has no SMTP (a mail sent is not a thing a savepoint can take back)",
	"POST /api/v1/tickets/{id}/attachments/{attachId}/reputation": "answers 503 reputation_unavailable: no lookup service is configured, and a configured one is a call to the network",
	"POST /api/v1/admin/plugins":                                  "answers 501 not_implemented: WASM plugin upload is not built",
	"DELETE /api/v1/admin/plugins/{id}":                           "answers 501 not_implemented: plugin uninstall is not built",
}

const sso = "answers 503 oidc_not_configured or saml_not_configured: no identity provider is wired in the harness (the answer with one, 302, is pinned by handler_oidc_test.go and handler_passkey_required_sso_test.go; R.15 says what step 2 adds)"

// parityBodies is the body or query a key is sent. A key with no entry is sent
// with none.
var parityBodies = map[string]func(fx *parityFixture) parityBody{
	// ---- Public and sign-in
	"POST /api/v1/setup": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"email": "first@test.local", "display_name": "First", "password": "a-long-enough-password"}}
	},
	"POST /api/v1/auth/local/login": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"email": "nobody@test.local", "password": "wrong-password"}}
	},
	"POST /api/v1/auth/forgot-password": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"email": "nobody@test.local"}}
	},
	"POST /api/v1/auth/reset-password": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"token": "not-a-token", "password": "a-long-enough-password"}}
	},
	"POST /api/v1/auth/signup": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"email": "newcomer@test.local", "display_name": "New", "password": "a-long-enough-password"}}
	},
	"GET /api/v1/auth/verify-email": func(fx *parityFixture) parityBody { return parityBody{Query: "token=not-a-token"} },
	"POST /api/v1/auth/verify-email": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"token": "not-a-token", "display_name": "New", "password": "a-long-enough-password"}}
	},
	"GET /api/v1/auth/oidc/callback": func(fx *parityFixture) parityBody { return parityBody{Query: "state=x&code=y"} },
	"POST /api/v1/auth/saml/acs": func(fx *parityFixture) parityBody {
		return parityBody{Raw: []byte("SAMLResponse=x"), ContentType: "application/x-www-form-urlencoded"}
	},
	"POST /api/v1/auth/local/mfa/verify": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"code": "000000"}}
	},
	"POST /api/v1/auth/local/passkey/finish": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{}} },
	"POST /api/v1/auth/oauth/token": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"grant_type": "client_credentials", "client_id": "nobody", "client_secret": "nothing"}}
	},
	"GET /api/v1/branding/icons/{file}": func(fx *parityFixture) parityBody { return parityBody{} },

	// ---- The guest form and the guest link
	"POST /api/v1/guest/tickets": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{
			"category_id": idStr(fx.tree.cat), "guest_email": "walkin@test.local", "guest_name": "Walk In",
			"subject": "Parity guest", "description": "from the form",
		}}
	},
	"GET /api/v1/guest/fields": func(fx *parityFixture) parityBody { return parityBody{Query: "category_id=" + idStr(fx.tree.cat)} },
	"POST /api/v1/guest/resend": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"email": "guest@test.local"}}
	},
	"POST /api/v1/guest/replies": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"body": "Still broken"}}
	},
	"POST /api/v1/guest/attachments": func(fx *parityFixture) parityBody { return parityFile("note.txt") },

	// ---- /me
	"POST /api/v1/me/api-keys": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "mine", "scopes": []string{"tickets:read"}, "expires_at": inYears(1)}}
	},
	"PATCH /api/v1/me/password": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"current_password": "password", "new_password": "a-different-password-1"}}
	},
	"POST /api/v1/me/mfa/enroll/confirm": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"code": "000000"}}
	},
	"POST /api/v1/me/passkeys/register/finish": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{}, Query: "name=parity"}
	},
	"POST /api/v1/me/reauth": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"password": "password"}}
	},
	"PATCH /api/v1/me/appearance": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"theme": "dark"}}
	},
	"PATCH /api/v1/me/email-preferences": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"email_notify_activity": false}}
	},

	// ---- Reference data
	"GET /api/v1/dashboard":    func(fx *parityFixture) parityBody { return parityBody{Query: "tz=UTC"} },
	"GET /api/v1/reports/kpi":  func(fx *parityFixture) parityBody { return parityBody{Query: "tz=UTC"} },
	"GET /api/v1/users/lookup": func(fx *parityFixture) parityBody { return parityBody{Query: "q=Reporting"} },
	"GET /api/v1/tickets/fields": func(fx *parityFixture) parityBody {
		return parityBody{Query: "category_id=" + idStr(fx.tree.cat) + "&type_id=" + idStr(fx.tree.typ) + "&item_id=" + idStr(fx.tree.item)}
	},

	// ---- The ticket list and its variants
	"GET /api/v1/tickets#?scope=visible":    func(fx *parityFixture) parityBody { return parityBody{Query: "scope=visible"} },
	"GET /api/v1/tickets#?scope=all":        func(fx *parityFixture) parityBody { return parityBody{Query: "scope=all"} },
	"GET /api/v1/tickets#?scope=unassigned": func(fx *parityFixture) parityBody { return parityBody{Query: "scope=unassigned"} },
	"GET /api/v1/tickets#?scope=assigned_to_me": func(fx *parityFixture) parityBody {
		return parityBody{Query: "scope=assigned_to_me"}
	},
	"GET /api/v1/tickets#?assignee_group_id=other": func(fx *parityFixture) parityBody {
		return parityBody{Query: "assignee_group_id=" + idStr(fx.g2)}
	},
	"GET /api/v1/tickets#?requester=x": func(fx *parityFixture) parityBody { return parityBody{Query: "requester=Reporting"} },
	"GET /api/v1/tickets#?reporter_id=x": func(fx *parityFixture) parityBody {
		return parityBody{Query: "reporter_id=" + idStr(fx.reqID)}
	},
	"GET /api/v1/tickets#?item_id=":   func(fx *parityFixture) parityBody { return parityBody{Query: "item_id=" + idStr(fx.tree.item)} },
	"GET /api/v1/tickets#?limit=0":    func(fx *parityFixture) parityBody { return parityBody{Query: "limit=0"} },
	"GET /api/v1/tickets#?limit=1000": func(fx *parityFixture) parityBody { return parityBody{Query: "limit=1000"} },

	// ---- Filing a ticket
	"POST /api/v1/tickets": func(fx *parityFixture) parityBody { return parityBody{Body: newTicket(fx, nil)} },
	"POST /api/v1/tickets#plain": func(fx *parityFixture) parityBody {
		return parityBody{Body: newTicket(fx, map[string]any{"format": "plain"})}
	},
	"POST /api/v1/tickets#priority": func(fx *parityFixture) parityBody {
		return parityBody{Body: newTicket(fx, map[string]any{"priority": "high"})}
	},
	"POST /api/v1/tickets#item": func(fx *parityFixture) parityBody {
		return parityBody{Body: newTicket(fx, map[string]any{"type_id": idStr(fx.tree.typ), "item_id": idStr(fx.tree.item)})}
	},
	"POST /api/v1/tickets#on_behalf_id": func(fx *parityFixture) parityBody {
		return parityBody{Body: newTicket(fx, map[string]any{"reporter_user_id": idStr(fx.reqID)})}
	},
	"POST /api/v1/tickets#on_behalf_email": func(fx *parityFixture) parityBody {
		return parityBody{Body: newTicket(fx, map[string]any{"reporter_email": "otherperson@test.local", "guest_name": canaryPerson})}
	},
	"POST /api/v1/tickets#phone": func(fx *parityFixture) parityBody {
		return parityBody{Body: newTicket(fx, map[string]any{"source_channel": "phone", "reporter_user_id": idStr(fx.reqID)})}
	},
	"POST /api/v1/tickets#hidden_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: newTicket(fx, map[string]any{"custom_fields": map[string]any{idStr(fx.itemField.ID): "x"}})}
	},

	// ---- One ticket
	"PATCH /api/v1/tickets/{id}": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{}} },
	"PATCH /api/v1/tickets/{id}#status": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"status_id": idStr(fx.statusNext)}}
	},
	"PATCH /api/v1/tickets/{id}#assignee": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"assignee_user_id": idStr(fx.staffID)}}
	},
	"PATCH /api/v1/tickets/{id}#clear_assignee": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"clear_assignee": true}}
	},
	"PATCH /api/v1/tickets/{id}#priority": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"priority": "high"}}
	},
	"PATCH /api/v1/tickets/{id}#cti": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"category_id": idStr(fx.tree.cat), "type_id": idStr(fx.tree.otherTyp)}}
	},
	"POST /api/v1/tickets/{id}/replies":          func(fx *parityFixture) parityBody { return parityBody{Body: reply(nil)} },
	"POST /api/v1/tickets/{id}/replies#public":   func(fx *parityFixture) parityBody { return parityBody{Body: reply(map[string]any{"internal": false})} },
	"POST /api/v1/tickets/{id}/replies#internal": func(fx *parityFixture) parityBody { return parityBody{Body: reply(map[string]any{"internal": true})} },
	"POST /api/v1/tickets/{id}/replies#silent": func(fx *parityFixture) parityBody {
		return parityBody{Body: reply(map[string]any{"notify_customer": false})}
	},
	"POST /api/v1/tickets/{id}/resolve": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"notes": "Replaced the dock"}}
	},
	"POST /api/v1/tickets/{id}/links": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"target_id": idStr(fx.tkLink), "link_type": "caused_by"}}
	},
	"POST /api/v1/tickets/{id}/links#resolve_as_duplicate": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"target_id": idStr(fx.tkLink), "link_type": "duplicate_of", "resolve_as_duplicate": true, "resolution_notes": "the same dock"}}
	},
	"POST /api/v1/tickets/{id}/tags": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "parity-new"}}
	},
	"POST /api/v1/tickets/{id}/attachments": func(fx *parityFixture) parityBody { return parityFile("log.txt") },
	"PUT /api/v1/tickets/{id}/custom-fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{idStr(fx.typeField.ID): "T-2"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#form_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{idStr(fx.typeField.ID): "T-3"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#hidden_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{idStr(fx.itemField.ID): "H-2"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#non_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{idStr(uuid.MustParse("00000000-0000-4000-8000-0000000000f1")): "x"}}
	},

	// ---- Administration
	"GET /api/v1/admin/scopes":                 func(fx *parityFixture) parityBody { return parityBody{Query: "role=staff"} },
	"GET /api/v1/admin/users":                  func(fx *parityFixture) parityBody { return parityBody{Query: "per_page=5"} },
	"GET /api/v1/admin/audit#?via=bogus":       func(fx *parityFixture) parityBody { return parityBody{Query: "via=bogus"} },
	"GET /api/v1/admin/audit#?credential_id=x": func(fx *parityFixture) parityBody { return parityBody{Query: "credential_id=x"} },
	"POST /api/v1/admin/api-keys": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "issued", "scopes": []string{"tickets:read"}, "expires_at": inYears(1)}}
	},
	"POST /api/v1/admin/canned-responses": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Another", "body": "Hello again"}}
	},
	"PATCH /api/v1/admin/canned-responses/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Renamed", "body": "Hello"}}
	},
	"POST /api/v1/admin/categories":       func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"name": "Parity category"}} },
	"PATCH /api/v1/admin/categories/{id}": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"name": "Renamed"}} },
	"POST /api/v1/admin/categories/{id}/fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"field_def_id": idStr(fx.spare.ID)}}
	},
	"PATCH /api/v1/admin/categories/{id}/fields/{assignmentId}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"required_on_new": true}}
	},
	"POST /api/v1/admin/categories/{id}/types": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Parity type"}}
	},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Renamed"}}
	},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"field_def_id": idStr(fx.spare.ID)}}
	},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/fields/{assignmentId}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"required_on_new": true}}
	},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/items": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Parity item"}}
	},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Renamed"}}
	},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"field_def_id": idStr(fx.spare.ID)}}
	},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"required_on_new": true}}
	},
	"POST /api/v1/admin/custom-fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Parity new field", "field_type": "text"}}
	},
	"PUT /api/v1/admin/custom-fields/order": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"field_def_ids": []string{idStr(fx.catFld.ID), idStr(fx.typeField.ID), idStr(fx.itemField.ID)}}}
	},
	"PATCH /api/v1/admin/custom-fields/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Renamed field"}}
	},
	"PUT /api/v1/admin/email-templates/{name}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"subject": "Parity subject", "body": "Parity body"}}
	},
	"POST /api/v1/admin/email-templates/{name}/preview": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"subject": "Parity subject", "body": "Parity body"}}
	},
	"POST /api/v1/admin/email-templates/{name}/test": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"subject": "Parity subject", "body": "Parity body"}}
	},
	"POST /api/v1/admin/groups":       func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"name": "Parity group"}} },
	"PATCH /api/v1/admin/groups/{id}": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"name": "Renamed"}} },
	"POST /api/v1/admin/groups/{id}/members": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"user_id": idStr(fx.reqID)}}
	},
	"POST /api/v1/admin/groups/{id}/scopes": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"category_id": idStr(fx.tree.otherCat)}}
	},
	"DELETE /api/v1/admin/groups/{id}/scopes": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"category_id": idStr(fx.tree.cat)}}
	},
	"POST /api/v1/admin/oauth-clients": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Parity client", "scopes": []string{"tickets:read"}}}
	},
	"PUT /api/v1/admin/oidc": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"enabled": false}} },
	"PUT /api/v1/admin/saml": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"regenerate_cert": false}} },
	"PATCH /api/v1/admin/plugins/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"enabled": true}}
	},
	"PATCH /api/v1/admin/settings": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"attachment_max_mb": 5}}
	},
	"PATCH /api/v1/admin/settings/icon": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"background": "#ffffff"}}
	},
	"POST /api/v1/admin/settings/icon": func(fx *parityFixture) parityBody { return parityFileAs("icon", "icon.png") },
	"POST /api/v1/admin/settings/logo": func(fx *parityFixture) parityBody { return parityFileAs("logo", "logo.png") },
	"POST /api/v1/admin/sla/policies": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Another SLA", "response_target_min": 30, "resolution_target_min": 240}}
	},
	"PATCH /api/v1/admin/sla/policies/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Renamed SLA"}}
	},
	"POST /api/v1/admin/statuses": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Another status", "color": "#445566"}}
	},
	"PATCH /api/v1/admin/statuses/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Renamed status"}}
	},
	"POST /api/v1/admin/tags": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"name": "another-tag"}} },
	"POST /api/v1/admin/users": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"display_name": "Newcomer", "email": "newcomer@test.local", "role": "user", "password": "a-long-enough-password"}}
	},
	"PATCH /api/v1/admin/users/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"display_name": "Renamed person"}}
	},
	"POST /api/v1/admin/users/{id}/password": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"new_password": "a-different-password-2"}}
	},
	"POST /api/v1/admin/webhooks": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"url": "https://8.8.8.8/another", "events": []string{"ticket.created"}}}
	},
	"PATCH /api/v1/admin/webhooks/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"enabled": false}}
	},
}

// newTicket is the body of a new ticket, with a key's own members added.
func newTicket(fx *parityFixture, extra map[string]any) map[string]any {
	b := map[string]any{"subject": "Parity new ticket", "description": "Filed by the matrix", "category_id": idStr(fx.tree.cat)}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func reply(extra map[string]any) map[string]any {
	b := map[string]any{"body": "Parity reply"}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func parityFile(name string) parityBody { return parityFileAs("file", name) }

// parityFileAs is a multipart body with one file under the form field.
func parityFileAs(field, name string) parityBody {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(field, name)
	if err != nil {
		panic(err) // a bytes.Buffer does not fail
	}
	content := []byte("parity upload")
	if strings.HasSuffix(name, ".png") {
		var img bytes.Buffer
		side := 8
		if strings.HasPrefix(name, "icon") {
			side = 512 // the icon must be at least 512 square
		}
		if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, side, side))); err != nil {
			panic(err)
		}
		content = img.Bytes()
	}
	_, _ = fw.Write(content)
	_ = mw.Close()
	return parityBody{Raw: buf.Bytes(), ContentType: mw.FormDataContentType()}
}

// parityRequest is the request a key sends for a caller, and false for a key the
// matrix does not send (harnessSkips).
func parityRequest(key string, c parityCaller, fx *parityFixture) (parityReq, bool) {
	if _, skipped := harnessSkips[key]; skipped {
		return parityReq{}, false
	}
	return parityBuild(key, c, fx), true
}

// parityBuild is the request of a key, skipped or not.
func parityBuild(key string, c parityCaller, fx *parityFixture) parityReq {
	route, variant := capability.SplitKey(key)
	method, path, _ := strings.Cut(route, " ")
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, "{") {
			segs[i] = parityParam(segs[i-1], strings.Trim(s, "{}"), route, c, fx)
		}
	}
	pr := parityReq{Method: method, Path: strings.Join(segs, "/")}
	// A query variant is its own query unless an entry says otherwise.
	query := ""
	if strings.HasPrefix(variant, "?") {
		query = variant[1:]
	}
	if f, ok := parityBodies[key]; ok {
		b := f(fx)
		pr.Body, pr.Raw, pr.ContentType = b.Body, b.Raw, b.ContentType
		if b.Query != "" {
			query = b.Query
		}
	}
	if query != "" {
		pr.Path += "?" + query
	}
	return pr
}

// parityTicket is the ticket a caller is sent to on a /tickets/{id} route: the
// out-of-scope one for staff@out, the closed one for the routes that need a Closed
// ticket to say anything (reopen, follow-up), the in-scope one otherwise; and for
// the requester-role OAuth client, whose account is not the seeded requester's,
// the tickets it reported.
func parityTicket(route string, c parityCaller, fx *parityFixture) uuid.UUID {
	closed := strings.HasSuffix(route, "/reopen") || strings.HasSuffix(route, "/follow-up")
	switch {
	case c.Out:
		return fx.tkOut
	case c.ID == "oauth_user_role" && closed:
		return fx.tkSvcClosed
	case c.ID == "oauth_user_role":
		return fx.tkSvc
	case closed:
		return fx.tkClosed
	}
	return fx.tkIn
}

// parityParam is the value of one path parameter: the name says which, and for
// {id} the segment before it says what it is the id of.
func parityParam(prev, name, route string, c parityCaller, fx *parityFixture) string {
	switch name {
	case "typeId":
		return idStr(fx.tree.typ)
	case "itemId":
		return idStr(fx.tree.item)
	case "assignmentId":
		switch {
		case strings.Contains(route, "/items/{itemId}/fields"):
			return idStr(fx.itmAssign)
		case strings.Contains(route, "/types/{typeId}/fields"):
			return idStr(fx.typAssign)
		}
		return idStr(fx.catAssign)
	case "attachId":
		return idStr(fx.attach)
	case "targetId":
		return idStr(fx.tkLink)
	case "linkType":
		return "related_to"
	case "tagId":
		return idStr(fx.tag)
	case "userId":
		if strings.Contains(route, "/groups/") {
			return idStr(fx.staffID) // a member of the group
		}
		return idStr(fx.adminID) // an account that may follow a ticket
	case "credId", "delivery":
		return "00000000-0000-4000-8000-0000000000c1"
	case "name":
		return fx.template
	case "file":
		return "icon-192.png"
	}
	switch prev {
	case "tickets":
		return idStr(parityTicket(route, c, fx))
	case "categories":
		return idStr(fx.tree.cat)
	case "groups":
		return idStr(fx.g1)
	case "users":
		return idStr(fx.otherUser.ID)
	case "webhooks":
		return idStr(fx.hook)
	case "canned-responses":
		return idStr(fx.canned)
	case "api-keys":
		return idStr(fx.keyID)
	case "oauth-clients":
		return idStr(fx.clientRow)
	case "policies":
		return idStr(fx.sla)
	case "statuses":
		return idStr(fx.status)
	case "tags":
		return idStr(fx.tag)
	case "custom-fields":
		return idStr(fx.itemField.ID)
	}
	return "00000000-0000-4000-8000-0000000000c2" // plugins, passkeys: nothing of the fixture's
}

// parityRouteKeys is every RouteCaps key, sorted: the rows of a caller's cross product.
func parityRouteKeys() []string {
	keys := make([]string, 0, len(capability.RouteCaps))
	for k := range capability.RouteCaps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
