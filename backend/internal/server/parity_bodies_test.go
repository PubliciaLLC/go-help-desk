package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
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
// without a line here, and TestParityHarness_ReadingChecks/EverySkipIsARealKeyThatAnswers5xx
// holds each to a real key. Each is a route whose answer in this harness is a 5xx
// that says "not available", which the golden refuses by rule (a 5xx row
// fails); none is a fault of the route.
var harnessSkips = map[string]string{
	"GET /api/v1/auth/oidc/login":                                 paritySSOWhy,
	"GET /api/v1/auth/oidc/callback":                              paritySSOWhy,
	"GET /api/v1/auth/saml/login":                                 paritySSOWhy,
	"POST /api/v1/auth/saml/acs":                                  paritySSOWhy,
	"GET /api/v1/auth/saml/complete":                              paritySSOWhy,
	"GET /api/v1/auth/saml/metadata":                              paritySSOWhy,
	"POST /api/v1/auth/forgot-password":                           "answers 503 email_not_configured: the harness has no SMTP, and a configured one would make /admin/email-templates/{name}/test dial it",
	"POST /api/v1/admin/email/resend-failed":                      "answers 503 email_not_configured: the harness has no SMTP",
	"POST /api/v1/admin/email-templates/{name}/test":              "answers 503 email_not_configured: the harness has no SMTP (a mail sent is not a thing a savepoint can take back)",
	"POST /api/v1/tickets/{id}/attachments/{attachId}/reputation": "answers 503 reputation_unavailable: no lookup service is configured, and a configured one is a call to the network",
	"POST /api/v1/admin/plugins":                                  "answers 501 not_implemented: WASM plugin upload is not built",
	"DELETE /api/v1/admin/plugins/{id}":                           "answers 501 not_implemented: plugin uninstall is not built",
}

const paritySSOWhy = "answers 503 oidc_not_configured or saml_not_configured: no identity provider is wired in the harness (the answer with one, 302, is pinned by handler_oidc_test.go and handler_passkey_required_sso_test.go; R.15 says what step 2 adds)"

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
	// A client that exists, and a secret that is not its own: the answer is the one a client
	// that does not exist gets (invalid_client), and the compare of the secret is what says it
	// (R.21, M28b: every other row names a client that is not there).
	"POST /api/v1/auth/oauth/token#wrong_secret": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"grant_type": "client_credentials", "client_id": fx.clientID, "client_secret": "not-the-secret"}}
	},
	"GET /api/v1/branding/icons/{file}": func(fx *parityFixture) parityBody { return parityBody{} },

	// ---- The guest form and the guest link
	"POST /api/v1/guest/tickets": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{
			"category_id": parityID(fx.tree.cat), "guest_email": "walkin@test.local", "guest_name": "Walk In",
			"subject": "Parity guest", "description": "from the form",
		}}
	},
	// The guest form's body members that a guest may not use and the form accepts and
	// ignores (D7): the variants that make the Exceptions' answers rows.
	"POST /api/v1/guest/tickets#priority": func(fx *parityFixture) parityBody {
		return parityGuestForm(fx, map[string]any{"priority": "high"})
	},
	"POST /api/v1/guest/tickets#type": func(fx *parityFixture) parityBody {
		return parityGuestForm(fx, map[string]any{"type_id": parityID(fx.tree.typ)})
	},
	"POST /api/v1/guest/tickets#item": func(fx *parityFixture) parityBody {
		return parityGuestForm(fx, map[string]any{"type_id": parityID(fx.tree.typ), "item_id": parityID(fx.tree.item)})
	},
	"GET /api/v1/guest/fields": func(fx *parityFixture) parityBody { return parityBody{Query: "category_id=" + parityID(fx.tree.cat)} },
	"POST /api/v1/guest/resend": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"email": "guest@test.local"}}
	},
	"POST /api/v1/guest/replies#internal": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"body": "Still broken", "internal": true}}
	},
	"POST /api/v1/guest/replies": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"body": "Still broken"}}
	},
	// The guest's reply and file on a ticket that is Closed, and on one that is Resolved past
	// the reopen window (parityArrange makes the ticket so, inside the row).
	"POST /api/v1/guest/replies#closed": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"body": "Still broken"}}
	},
	"POST /api/v1/guest/replies#expired": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"body": "Still broken"}}
	},
	"POST /api/v1/guest/attachments":         func(fx *parityFixture) parityBody { return parityFile("note.txt") },
	"POST /api/v1/guest/attachments#closed":  func(fx *parityFixture) parityBody { return parityFile("note.txt") },
	"POST /api/v1/guest/attachments#expired": func(fx *parityFixture) parityBody { return parityFile("note.txt") },

	// ---- MCP connections: parity_connections_test.go
	"POST /api/v1/connect/request": parityConnectHandle,
	"POST /api/v1/connect/deny":    parityConnectHandle,
	"POST /api/v1/connect/approve": parityConnectApprove,

	// ---- /me
	"POST /api/v1/me/api-keys": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "mine", "scopes": []string{"tickets:read"}, "expires_at": inYears(1)}}
	},
	"POST /api/v1/me/cc-link": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"token": fx.cc.link}}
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
		return parityBody{Query: "category_id=" + parityID(fx.tree.cat) + "&type_id=" + parityID(fx.tree.typ) + "&item_id=" + parityID(fx.tree.item)}
	},

	// ---- The ticket list and its variants
	"GET /api/v1/tickets#?scope=visible":    func(fx *parityFixture) parityBody { return parityBody{Query: "scope=visible"} },
	"GET /api/v1/tickets#?scope=all":        func(fx *parityFixture) parityBody { return parityBody{Query: "scope=all"} },
	"GET /api/v1/tickets#?scope=unassigned": func(fx *parityFixture) parityBody { return parityBody{Query: "scope=unassigned"} },
	"GET /api/v1/tickets#?scope=assigned_to_me": func(fx *parityFixture) parityBody {
		return parityBody{Query: "scope=assigned_to_me"}
	},
	"GET /api/v1/tickets#?assignee_group_id=other": func(fx *parityFixture) parityBody {
		return parityBody{Query: "assignee_group_id=" + parityID(fx.g2)}
	},
	"GET /api/v1/tickets#?requester=x": func(fx *parityFixture) parityBody { return parityBody{Query: "requester=Reporting"} },
	"GET /api/v1/tickets#?reporter_id=x": func(fx *parityFixture) parityBody {
		return parityBody{Query: "reporter_id=" + parityID(fx.reqID)}
	},
	"GET /api/v1/tickets#?item_id=":   func(fx *parityFixture) parityBody { return parityBody{Query: "item_id=" + parityID(fx.tree.item)} },
	"GET /api/v1/tickets#?limit=0":    func(fx *parityFixture) parityBody { return parityBody{Query: "limit=0"} },
	"GET /api/v1/tickets#?limit=1000": func(fx *parityFixture) parityBody { return parityBody{Query: "limit=1000"} },

	// ---- Filing a ticket
	"POST /api/v1/tickets": func(fx *parityFixture) parityBody { return parityBody{Body: parityNewTicketBody(fx, nil)} },
	"POST /api/v1/tickets#plain": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"format": "plain"})}
	},
	"POST /api/v1/tickets#priority": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"priority": "high"})}
	},
	"POST /api/v1/tickets#item": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"type_id": parityID(fx.tree.typ), "item_id": parityID(fx.tree.item)})}
	},
	"POST /api/v1/tickets#on_behalf_id": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"reporter_user_id": parityID(fx.reqID)})}
	},
	"POST /api/v1/tickets#on_behalf_email": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"reporter_email": "otherperson@test.local", "guest_name": canaryPerson})}
	},
	"PUT /api/v1/tickets/{id}/requester": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"reporter_user_id": parityID(fx.otherUser.ID)}}
	},
	"POST /api/v1/tickets#phone": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"source_channel": "phone", "reporter_user_id": parityID(fx.reqID)})}
	},
	"POST /api/v1/tickets#hidden_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"custom_fields": map[string]any{parityID(fx.itemField.ID): "x"}})}
	},

	// ---- One ticket
	"PATCH /api/v1/tickets/{id}": func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{}} },
	"PATCH /api/v1/tickets/{id}#status": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"status_id": parityID(fx.statusNext)}}
	},
	"PATCH /api/v1/tickets/{id}#assignee": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"assignee_user_id": parityID(fx.staffID)}}
	},
	"PATCH /api/v1/tickets/{id}#clear_assignee": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"clear_assignee": true}}
	},
	"PATCH /api/v1/tickets/{id}#priority": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"priority": "high"}}
	},
	"PATCH /api/v1/tickets/{id}#cti": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"category_id": parityID(fx.tree.cat), "type_id": parityID(fx.tree.otherTyp)}}
	},
	"POST /api/v1/tickets/{id}/replies": func(fx *parityFixture) parityBody { return parityBody{Body: parityReplyBody(nil)} },
	"POST /api/v1/tickets/{id}/replies#public": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityReplyBody(map[string]any{"internal": false})}
	},
	"POST /api/v1/tickets/{id}/replies#internal": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityReplyBody(map[string]any{"internal": true})}
	},
	"POST /api/v1/tickets/{id}/replies#closed":  func(fx *parityFixture) parityBody { return parityBody{Body: parityReplyBody(nil)} },
	"POST /api/v1/tickets/{id}/replies#expired": func(fx *parityFixture) parityBody { return parityBody{Body: parityReplyBody(nil)} },
	"POST /api/v1/tickets/{id}/replies#silent": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityReplyBody(map[string]any{"notify_customer": false})}
	},
	"POST /api/v1/tickets/{id}/resolve": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"notes": "Replaced the dock"}}
	},
	"POST /api/v1/tickets/{id}/links": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"target_id": parityID(fx.tkLink), "link_type": "caused_by"}}
	},
	"POST /api/v1/tickets/{id}/links#resolve_as_duplicate": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"target_id": parityID(fx.tkLink), "link_type": "duplicate_of", "resolve_as_duplicate": true, "resolution_notes": "the same dock"}}
	},
	// The second ticket of a link is one the staff member cannot open (while scope is enforced):
	// canViewTicketID is what refuses it, which a link to a ticket in reach never reaches.
	"POST /api/v1/tickets/{id}/links#target_out": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"target_id": parityID(fx.tkOut), "link_type": "caused_by"}}
	},
	"POST /api/v1/tickets/{id}/tags": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "parity-new"}}
	},
	"POST /api/v1/tickets/{id}/attachments":         func(fx *parityFixture) parityBody { return parityFile("log.txt") },
	"POST /api/v1/tickets/{id}/attachments#closed":  func(fx *parityFixture) parityBody { return parityFile("log.txt") },
	"POST /api/v1/tickets/{id}/attachments#expired": func(fx *parityFixture) parityBody { return parityFile("log.txt") },
	"PUT /api/v1/tickets/{id}/custom-fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{parityID(fx.typeField.ID): "T-2"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#form_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{parityID(fx.typeField.ID): "T-3"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#hidden_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{parityID(fx.itemField.ID): "H-2"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#non_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{parityID(uuid.MustParse("00000000-0000-4000-8000-0000000000f1")): "x"}}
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
		return parityBody{Body: map[string]any{"field_def_id": parityID(fx.spare.ID)}}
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
		return parityBody{Body: map[string]any{"field_def_id": parityID(fx.spare.ID)}}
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
		return parityBody{Body: map[string]any{"field_def_id": parityID(fx.spare.ID)}}
	},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"required_on_new": true}}
	},
	"POST /api/v1/admin/custom-fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Parity new field", "field_type": "text"}}
	},
	"PUT /api/v1/admin/custom-fields/order": func(fx *parityFixture) parityBody {
		ids := []string{}
		for _, id := range fx.parityExtras.fieldOrder {
			ids = append(ids, parityID(id))
		}
		return parityBody{Body: map[string]any{"field_def_ids": ids}}
	},
	"PATCH /api/v1/admin/custom-fields/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Renamed field"}}
	},
	// The outgoing-mail server (#872): a loopback port nothing listens on, so a
	// test send is refused at once and never depends on the resolver.
	"PUT /api/v1/admin/email/smtp": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"host": "127.0.0.1", "port": 1, "user": "", "from": "help@example.test", "security": "auto"}}
	},
	"PUT /api/v1/admin/email/sending": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"enabled": false}}
	},
	"POST /api/v1/admin/email/smtp/test": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"to": "someone@example.test"}}
	},
	"PUT /api/v1/admin/email-templates/{name}": func(fx *parityFixture) parityBody {
		x := fx.parityExtras
		return parityBody{Body: map[string]any{"subject": x.tplSubject, "body": x.tplBody}}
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
		return parityBody{Body: map[string]any{"user_id": parityID(fx.reqID)}}
	},
	"POST /api/v1/admin/groups/{id}/scopes": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"category_id": parityID(fx.tree.otherCat)}}
	},
	"DELETE /api/v1/admin/groups/{id}/scopes": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"category_id": parityID(fx.tree.cat)}}
	},
	"POST /api/v1/admin/oauth-clients": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"name": "Parity client", "scopes": []string{"tickets:read"}}}
	},
	"DELETE /api/v1/admin/oidc/links": func(fx *parityFixture) parityBody { return parityBody{Query: "provider=https://retired.test"} },
	"DELETE /api/v1/admin/saml/links": func(fx *parityFixture) parityBody { return parityBody{Query: "provider=https://retired.test"} },
	"PUT /api/v1/admin/oidc":          func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"enabled": false}} },
	"PUT /api/v1/admin/saml":          func(fx *parityFixture) parityBody { return parityBody{Body: map[string]any{"regenerate_cert": false}} },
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
		return parityBody{Body: map[string]any{"name": "Another SLA", "priority": "high", "response_target_min": 30, "resolution_target_min": 240}}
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
	"POST /api/v1/admin/users/import": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{
			"import_id": "6f1c2d3e-4a5b-4c6d-8e7f-9a0b1c2d3e4f", "password_mode": "generate", "notify": false,
			"rows": []any{map[string]any{"line": 2, "email": "imported@test.local", "display_name": "Imported Person", "role": "user"}},
		}}
	},
	"POST /api/v1/admin/users/import/preview": func(fx *parityFixture) parityBody {
		return parityBody{Raw: []byte("email,display_name\nimported@test.local,Imported Person\n"), ContentType: "text/csv"}
	},
	"PATCH /api/v1/admin/users/{id}": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"display_name": "Renamed person"}}
	},
	"PUT /api/v1/admin/users/{id}/domain-exemption": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"exempt": true}}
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

// parityOutBodies is the body a key is sent when the caller is staff@out, whose
// ticket (tkOut) is in General and so has other fields than the in-scope one.
var parityOutBodies = map[string]func(fx *parityFixture) parityBody{
	// A ticket cannot be linked to itself, and the caller's own is tkOut.
	"POST /api/v1/tickets/{id}/links#target_out": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"target_id": parityID(fx.tkLink), "link_type": "caused_by"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{parityID(fx.parityExtras.outField.ID): "G-1"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#form_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{parityID(fx.parityExtras.outField.ID): "G-2"}}
	},
	"PUT /api/v1/tickets/{id}/custom-fields#hidden_field": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{parityID(fx.parityExtras.outField.ID): "G-3"}}
	},
}

// parityNewTicketBody is the body of a new ticket, with a key's own members added.
func parityNewTicketBody(fx *parityFixture, extra map[string]any) map[string]any {
	b := map[string]any{"subject": "Parity new ticket", "description": "Filed by the matrix", "category_id": parityID(fx.tree.cat)}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func parityReplyBody(extra map[string]any) map[string]any {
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
	route, variant := captest.SplitKey(key)
	method, path, _ := strings.Cut(route, " ")
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, "{") {
			segs[i] = parityParam(segs[i-1], strings.Trim(s, "{}"), route, variant, c, fx)
		}
	}
	// The variant that revokes a key that is not the caller's own: any other key.
	if variant == "other_key" {
		segs[len(segs)-1] = parityID(fx.keyID)
	}
	pr := parityReq{Method: method, Path: strings.Join(segs, "/")}
	// A query variant is its own query unless an entry says otherwise.
	query := ""
	if strings.HasPrefix(variant, "?") {
		query = variant[1:]
	}
	f, ok := parityBodies[key]
	if g, cp := parityCopyBodies[key]; cp && !ok {
		f, ok = g, true
	}
	if g, out := parityOutBodies[key]; out && c.Out {
		f, ok = g, true
	}
	if ok {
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
// out-of-scope one for staff@out and req@other, the closed one for the routes that
// need a Closed ticket to say anything (reopen, follow-up) and the variants that are
// the route called on one (#closed), the in-scope one otherwise; and for
// the requester-role OAuth client, whose account is not the seeded requester's,
// the tickets it reported.
func parityTicket(route, variant string, c parityCaller, fx *parityFixture) uuid.UUID {
	closed := strings.HasSuffix(route, "/reopen") || strings.HasSuffix(route, "/follow-up") || variant == "closed"
	switch {
	case c.Out && closed:
		return fx.parityExtras.tkOutClosed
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
func parityParam(prev, name, route, variant string, c parityCaller, fx *parityFixture) string {
	x := fx.parityExtras
	// The three deletes of the choice tree (and of a group) are sent what nothing uses (a delete of
	// an entry a ticket points at is 409 in_use, which is the cell's business no
	// more than a body fault is): an empty category; a type with nothing under it;
	// an item.
	switch route {
	case "DELETE /api/v1/admin/categories/{id}":
		if name == "id" {
			return parityID(x.emptyCat)
		}
	case "DELETE /api/v1/admin/categories/{id}/types/{typeId}":
		return parityID(map[string]uuid.UUID{"id": x.spareCat, "typeId": x.emptyType}[name])
	case "DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}":
		return parityID(map[string]uuid.UUID{"id": x.spareCat, "typeId": x.spareType, "itemId": x.spareItem}[name])
	case "DELETE /api/v1/admin/groups/{id}":
		// A group no ticket holds: a group in use is 409 group_in_use (S-4), which is
		// the cell's business no more than a body fault is.
		return parityID(x.spareGroup)
	case "DELETE /api/v1/admin/sla/policies/{id}":
		return parityID(x.spareSLA)
	case "PUT /api/v1/admin/users/{id}/domain-exemption":
		// An administrator who is not the caller: the exemption is an
		// administrator's to hold, and not the caller's own to change.
		return parityID(x.spareAdmin)
	case "DELETE /api/v1/me/api-keys/{id}":
		return parityID(x.ownKey[parityAccountOf(c, fx)])
	case "DELETE /api/v1/me/connections/{id}":
		return parityID(x.connGrant[parityAccountOf(c, fx)])
	case "DELETE /api/v1/admin/users/{id}/connections/{grantId}":
		if name == "grantId" {
			return parityID(x.connGrant[fx.otherUser.ID])
		}
	}
	switch name {
	case "typeId":
		return parityID(fx.tree.typ)
	case "itemId":
		return parityID(fx.tree.item)
	case "assignmentId":
		switch {
		case strings.Contains(route, "/items/{itemId}/fields"):
			return parityID(fx.itmAssign)
		case strings.Contains(route, "/types/{typeId}/fields"):
			return parityID(fx.typAssign)
		}
		return parityID(fx.catAssign)
	case "ccId":
		return parityID(copyRowFor(c, fx, variant))
	case "attachId":
		switch {
		case c.Out:
			return parityID(x.outAttach)
		case c.ID == "oauth_user_role":
			return parityID(x.svcAttach)
		}
		return parityID(fx.attach)
	case "targetId":
		return parityID(fx.tkLink)
	case "linkType":
		return "related_to"
	case "tagId":
		return parityID(fx.tag)
	case "userId":
		if strings.Contains(route, "/groups/") {
			return parityID(fx.staffID) // a member of the group
		}
		return parityID(fx.adminID) // an account that may follow a ticket
	case "credId":
		return parityID(x.passkey)
	case "delivery":
		return parityID(x.delivery)
	case "name":
		return fx.template
	case "file":
		return "icon-192.png"
	}
	switch prev {
	case "tickets":
		return parityID(parityTicket(route, variant, c, fx))
	case "categories":
		return parityID(fx.tree.cat)
	case "groups":
		return parityID(fx.g1)
	case "users":
		return parityID(fx.otherUser.ID)
	case "webhooks":
		return parityID(fx.hook)
	case "canned-responses":
		return parityID(fx.canned)
	case "api-keys":
		if id, ok := x.callerKey[c.ID]; ok {
			return parityID(id) // a machine credential may revoke only itself
		}
		return parityID(fx.keyID)
	case "oauth-clients":
		return parityID(fx.clientRow)
	case "policies":
		return parityID(fx.sla)
	case "statuses":
		return parityID(fx.status)
	case "tags":
		return parityID(fx.tag)
	case "custom-fields":
		return parityID(fx.itemField.ID)
	}
	return "00000000-0000-4000-8000-0000000000c2" // plugins, passkeys: nothing of the fixture's
}

// parityRouteKeys is every RouteCaps key, sorted: the rows of a caller's cross product.
func parityRouteKeys() []string {
	keys := make([]string, 0, len(captest.RouteCaps))
	for k := range captest.RouteCaps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---- Is a 4xx the matrix's answer, or the body's fault? ----------------------

// parityOfRouteClass is whether the caller is one the route is made for, so that
// its answer is the handler's and not the router's refusal of a caller of another
// class: a guest link on a session route, a key without the scope, a dead key, a
// half-signed-in session and a machine credential on a session-only route are
// answered before any handler reads the body.
func parityOfRouteClass(c parityCaller, key, profile string) bool {
	route, _ := captest.SplitKey(key)
	switch parityRouteClass[route] {
	case "guest":
		return c.Persona == capability.Guest
	case "public":
		return true
	}
	switch {
	case c.ID == "half", parityNoRESTCredential(c):
		return false
	case c.Persona == capability.Anonymous || c.Persona == capability.Guest:
		return parityCatalogue(route) && captest.GateOpen(profile, "guest_submission_enabled", c.Persona)
	case (c.Kind == "key" || c.Kind == "demoted_admin_key") && !parityKeyHolds(c.Scopes, parityScopesFor(key)):
		return false
	case parityRouteClass[route] == "session" && c.Machine:
		return false
	}
	return true
}

// parityDeclared is a 4xx answer to a caller the cell lets through that is the
// right answer: the request is meant to be refused for its input or its object, or
// the object it names cannot be in a fixture, and the route says so.
type parityDeclared struct {
	Class, Why string
	For        func(c parityCaller) bool // nil: every caller
	Profile    string                    // "": in every profile
}

// parityCopyReadOnlyCaller is a For: the caller is the copy whose row is read-only (cc_link_ro).
func parityCopyReadOnlyCaller(c parityCaller) bool { return c.ID == "cc_link_ro" }

// parityPersonaIs is a For: the callers read as one of the personas.
func parityPersonaIs(ps ...capability.Persona) func(c parityCaller) bool {
	return func(c parityCaller) bool {
		for _, p := range ps {
			if c.Persona == p {
				return true
			}
		}
		return false
	}
}

// parityDeclaredAnswers is every such answer, by key. A 400, 404, 409, 415 or 422 to
// a caller of the route's class whom the cell lets through, that is not here and is
// not an Exception of the table, is the body's fault: the matrix has asked the route
// something it cannot answer, and the row says nothing about the cell. Each entry is
// held to a row that answers it (TestParityBodies_EveryDeclaredAnswerIsGiven), so
// the list cannot outlive its reason.
var parityDeclaredAnswers = map[string][]parityDeclared{
	// ---- Requests that are meant to be refused for their input.
	// The test send reads and checks its body, then needs a server to send through.
	// The matrix's base has none, so the answer is 409 before anything is dialled (#872).
	"POST /api/v1/admin/email/smtp/test": {{Class: "409:email_not_configured",
		Why: "the matrix's base has no outgoing-mail server, so the test has nothing to send through: the body is read, and refused before anything is dialled"}},
	"GET /api/v1/tickets#?limit=0": {{Class: "400:invalid_limit",
		Why: "a page size of zero is no page size: the paging rule refuses it (§13 DC1) for every caller the list lets in"}},
	"GET /api/v1/admin/audit#?via=bogus": {{Class: "400:bad_request",
		Why: "via names no provenance (R.12): the variant exists to show the filter is refused, with 400, not ignored"}},
	"GET /api/v1/admin/audit#?credential_id=x": {{Class: "400:bad_request",
		Why: "credential_id is not an id (R.12): the variant exists to show the filter is refused, with 400, not ignored"}},
	"PUT /api/v1/tickets/{id}/custom-fields#non_field": {{Class: "400:bad_request",
		Why: "the variant writes a field that is not on the ticket's form: ValuesFor/CanEditValue refuse it, which is what the variant is for (R.15)"}},

	// ---- The confirmation of a parked SAML identity (SAML, step 2). The matrix's
	// sessions are minted from session data with nothing parked in them, which is the
	// state the route answers 409 to, for every signed-in caller. The parked state, the
	// refusals and the 204 are TestSAMLRelink_*'s.
	"POST /api/v1/auth/saml/relink": {{Class: "409:saml_relink_not_pending",
		Why: "no SAML identity is parked in a session the matrix minted: the route answers 409 saml_relink_not_pending to every signed-in caller, the parked state being made only by a SAML sign-in the matrix does not run"}},

	// ---- Requests that name a ticket in the state a write is refused in (R.21, S4): the
	// rows exist to show the refusal, so it is the answer, and the cell is the requester's
	// own ("own, not Closed": DESIGN's table), which says yes to a ticket that is open.
	// A link that is not converted to the caller opens nothing (WP-19, design §4 route 7): every
	// signed-in caller but the copy whose link it is gets the generic 404. The cell is open to
	// all of them. This is declared here, not as a table Exception: the judge reads a 404 to an
	// open cell as a body fault, and counts only the declared answers and the Exceptions of
	// the state, so a table Exception would be exercised and never needed.
	"POST /api/v1/me/cc-link": {{Class: "404:not_found", For: func(c parityCaller) bool { return c.ID != "cc" },
		Why: "a link not converted to the caller opens nothing: handleMeCCLink answers the generic 404 not_found for every mismatch, staff included"}},

	"POST /api/v1/tickets/{id}/replies#closed": {{Class: "409:ticket_closed", For: parityPersonaIs(capability.Requester, capability.CC),
		Why: "a Closed ticket is read-only for its requester (#349): the reply is refused, whichever of the two checks (the first read, the locked row) says it. A copy is the requester's side (R0 P1, P2): the same lifecycle refusal."}},
	"POST /api/v1/tickets/{id}/replies#expired": {{Class: "409:reopen_window_closed", For: parityPersonaIs(capability.Requester, capability.CC),
		Why: "a Resolved ticket past its reopen window takes no reply from its requester: only lifecycleAllowsReply reads the window, so this is the row that shows the first check (a Closed ticket is refused again by the locked row). A copy is the requester's side (R0 P1, P2): the same lifecycle refusal."}},
	"POST /api/v1/tickets/{id}/attachments#closed": {{Class: "409:ticket_closed", For: parityPersonaIs(capability.Requester, capability.CC),
		Why: "a Closed ticket is read-only for its requester (#349): the upload is refused. A copy is the requester's side (R0 P1, P2): the same lifecycle refusal."}},
	"POST /api/v1/tickets/{id}/attachments#expired": {{Class: "409:reopen_window_closed", For: parityPersonaIs(capability.Requester, capability.CC),
		Why: "a Resolved ticket past its reopen window takes no upload from its requester (CanUploadAttachment: the window is read by the first check only). A copy is the requester's side (R0 P1, P2): the same lifecycle refusal."}},
	// A read-only copy's link (tier 3, staff-added) reads the ticket and writes nothing: its
	// reply is the generic 404 in every state, the link being refused by its row, not its
	// position (WP-11b 2; the design's Exception for the read-only link, which a state cannot
	// name, since a tier is not one of leakStateOf's states).
	"POST /api/v1/guest/replies": {{Class: "404:not_found", For: parityCopyReadOnlyCaller,
		Why: "a read-only copy's link is refused the reply by its row (CanAccessUpdate reads the tier): the generic 404, as a guest is refused what is not theirs"}},
	"POST /api/v1/guest/replies#closed": {{Class: "404:not_found", For: parityPersonaIs(capability.Guest),
		Why: "a guest's reply to a Closed ticket is refused, and the guest is told no more than not found (the closed state is not one a guest is told about)"}},
	"POST /api/v1/guest/replies#expired": {{Class: "409:reopen_window_closed", For: parityPersonaIs(capability.Guest),
		Why: "a Resolved ticket past its reopen window takes no reply from a guest (CanGuestUpdate reads the window)"},
		{Class: "404:not_found", For: parityCopyReadOnlyCaller,
			Why: "a read-only copy's link is refused the reply by its row before the lifecycle is read: the generic 404"}},
	"POST /api/v1/guest/attachments": {{Class: "404:not_found", For: parityCopyReadOnlyCaller,
		Why: "a read-only copy's link uploads nothing (tier 3, design §2.4 step 3), before any budget or byte is spent: the generic 404"}},
	"POST /api/v1/guest/attachments#closed": {{Class: "404:not_found", For: parityPersonaIs(capability.Guest),
		Why: "a guest's upload to a Closed ticket is refused, and the guest is told not found"}},
	"POST /api/v1/guest/attachments#expired": {{Class: "409:reopen_window_closed", For: parityPersonaIs(capability.Guest),
		Why: "a Resolved ticket past its reopen window takes no upload from a guest (CanGuestUploadAttachment reads the window)"},
		{Class: "404:not_found", For: parityCopyReadOnlyCaller,
			Why: "a read-only copy's link is refused the upload by its row before the lifecycle is read: the generic 404"},
	},
	"POST /api/v1/tickets/{id}/follow-up#second": {{Class: "409:follow_up_exists",
		Why: "a Closed ticket has one follow-up (M17): the first is made inside the row, and the row's own request is the second"}},
	"POST /api/v1/guest/follow-up#second": {{Class: "404:not_found", For: parityPersonaIs(capability.Guest),
		Why: "a guest's second follow-up is answered not found (ErrFollowUpExists is not a state the guest is told about, handleGuestFollowUp)"}},
	"POST /api/v1/tickets/{id}/links#target_out": {{Class: "404:not_found", For: parityPersonaIs(capability.Staff), Profile: "scope_on",
		Why: "the second ticket of a link is one the staff member cannot open while scope is enforced: canViewTicketID says not found (M18b); with scope off, and for an administrator, it is a link"},
		{Class: "404:not_found", For: parityPersonaIs(capability.Staff), Profile: "cc_scope_on",
			Why: "the same, with copy recipients on: the second ticket is one the staff member cannot open while scope is enforced"}},

	// ---- Routes whose body is a one-time secret the matrix cannot hold: a token
	// mailed once, a code from an authenticator, a WebAuthn ceremony. The route's
	// answer to a caller it lets in, with a token or a code that is not one, is the
	// refusal named; the success path is pinned by the route's own tests
	// (handler_password_reset_test.go, handler_signup_test.go, handler_mfa_*_test.go,
	// handler_passkey*_test.go).
	"POST /api/v1/auth/reset-password": {{Class: "422:token_invalid",
		Why: "the link is 256 random bits mailed once (handler_password_reset.go); the matrix sends a token that is not one"}},
	"GET /api/v1/auth/verify-email": {{Class: "422:token_invalid",
		Why: "the verification link is a token mailed once; the matrix sends one that is not"}},
	"POST /api/v1/auth/verify-email": {{Class: "422:token_invalid",
		Why: "the verification link is a token mailed once; the matrix sends one that is not"}},
	"POST /api/v1/me/mfa/enroll/confirm": {{Class: "400:invalid_code",
		Why: "the code comes from an authenticator holding the secret enrol minted; a row cannot enrol and then confirm, and a code of 000000 is not one"}},
	"POST /api/v1/me/passkeys/register/finish": {{Class: "400:no_challenge",
		Why: "finish answers the ceremony register/start opened, which a row cannot hold; with none open the route says so"}},
	"POST /api/v1/auth/local/passkey/start": {{Class: "400:no_passkey",
		Why: "the account holds no passkey to be challenged with (a passkey on a fixture account changes how every session of it is treated, so none is held)"}},
	"POST /api/v1/auth/local/passkey/finish": {{Class: "400:no_challenge",
		Why: "finish answers the challenge start opened, which a row cannot hold"}},

	// ---- Routes whose object cannot be in the fixture.
	"POST /api/v1/me/sessions/end-unverified": {{Class: "409:no_second_factor",
		Why: "the account holds no second factor, so nothing is restricted and there is nothing to end (S1 WP4): a state check. The fixture's accounts hold none, and the matrix sends no body"}},
	"POST /api/v1/setup": {{Class: "409:already_configured",
		Why: "setup answers 409 once any user exists (H5.1: an object-state check, not a setting); the harness has users"}},
	"PATCH /api/v1/admin/plugins/{id}": {{Class: "404:not_found",
		Why: "plugin upload answers 501 (not built), so no plugin can exist to patch: 404 is the only answer there is"}},
	// ---- The consent page's routes, sent a handle that names no request (parity_connections_test.go).
	"POST /api/v1/connect/request": {{Class: "404:request_not_found",
		Why: "a handle is 256 random bits held with a cookie the matrix cannot hold: with none that names a request, the route says there is none; the answers for a request that exists are pinned by TestConsent_*"}},
	"POST /api/v1/connect/deny": {{Class: "404:request_not_found",
		Why: "as /connect/request: no handle of the matrix names a request"}},
	"POST /api/v1/connect/approve": {{Class: "404:request_not_found",
		Why: "as /connect/request: no handle of the matrix names a request, and approving one is pinned by TestConsent_*"}},
	"DELETE /api/v1/me/passkeys/{id}": {{Class: "404:not_found",
		Why: "a passkey on a fixture account changes how every session of it is treated (a session that has not proved the key is refused the removal), so none is held; the route says there is no such passkey on the account"}},
	// ---- A guest names a copy row, and its ticket has none: the copy row is another
	// ticket's, which the route answers as no row (TestGuestRemoveCC_AnotherTicketsRowIsTheSame404).
	"DELETE /api/v1/guest/ccs/{ccId}": {{Class: "404:not_found", For: parityPersonaIs(capability.Guest),
		Why: "the guest's ticket has no copy rows, and the row the matrix names is another ticket's: the route answers it as no row, the same 404"}},
	"DELETE /api/v1/me/api-keys/{id}": {{Class: "404:not_found", For: func(c parityCaller) bool { return c.Role == user.RoleUser },
		Why: "a requester cannot own an API key (creation refuses it), so there is none for them to revoke"}},
}

// parityOutOfGroup is whether the caller is a staff account that is in none of
// the fixture's groups, so that scope enforcement puts every ticket out of its
// reach: staff@out is sent to the ticket that is out of the group's scope, and the
// demoted administrator's key belongs to an account no group has.
func parityOutOfGroup(c parityCaller) bool { return c.Out || c.ID == "demoted_admin_key" }

// parityScopeEnforced is whether a run enforces ticket scope: scope_on and cc_scope_on
// today, and any profile that sets ticket_scope_enforced later. The harness asks this,
// not the profile's name, so a profile that enforces scope is covered without a change here.
func parityScopeEnforced(profile string) bool {
	return captest.GateOpen(profile, "ticket_scope_enforced", capability.Staff)
}

// parityOutOfReach is whether the caller is sent a ticket it cannot open, in the run
// named: a staff caller sent the out-of-scope ticket only while scope is enforced (in the
// others staff may open any ticket), and a requester sent another requester's ticket in
// every run (a requester opens what they reported, and settings do not change that).
func parityOutOfReach(c parityCaller, profile string) bool {
	switch c.ID {
	case "cc", "cc_link", "cc_link_ro", "staff@cc":
		return parityCopyOutOfReach(c, profile)
	}
	switch {
	case !c.Out:
		return false
	case c.Persona == capability.Requester:
		return true
	}
	// Scope is enforced in scope_on and in cc_scope_on: the out-of-scope ticket is out of
	// reach to a staff member who is not copied on it (staff@cc is, and is handled above).
	return parityScopeEnforced(profile)
}

// parityBodyFaultStatuses are the statuses that, to a caller the cell lets
// through, say the request was wrong or its object was not there.
var parityBodyFaultStatuses = map[string]bool{"400": true, "404": true, "409": true, "415": true, "422": true}

// parityBodyFault is what is wrong with a row whose answer is a 4xx of
// parityBodyFaultStatuses to a caller of the route's class whom the cell lets
// through: the request the matrix sent is not one the route can take, so the row
// says nothing about the cell. An answer the table declares (an Exception) or
// this file declares (parityDeclaredAnswers) is not a fault. A caller sent to a
// ticket it may not open, in the run that enforces scope, is told 404 by the
// router, and that is the cell's answer, not a fault.
func parityBodyFault(c parityCaller, key, profile, class string) []string {
	status, _, _ := strings.Cut(class, ":")
	if !parityBodyFaultStatuses[status] {
		return nil
	}
	if !parityOfRouteClass(c, key, profile) {
		return nil
	}
	if (parityOutOfReach(c, profile) || (parityOutOfGroup(c) && parityScopeEnforced(profile))) && captest.ObjectChecked(key) {
		return nil
	}
	route, variant := captest.SplitKey(key)
	// The column the row is judged in, as the guard reads it (parityJudge): a copy is the
	// CC column on its ticket's keys (PersonaFor), and the declared answers' For reads it too.
	persona := parityPersonaOf(c, key, profile)
	as := c
	as.Persona = persona
	rules, ok := parityCells(key, route, variant, persona)
	if !ok || parityState(rules, profile, persona, c.Machine) != "open" {
		return nil // a refusing or closed cell has its own guard
	}
	for _, e := range captest.Exceptions {
		// An Exception that names the link's state holds only for that link: a guest's own
		// 404 is not a copy's (a copy's link with copy recipients off answers 404, a guest's
		// own link on the same route is a body fault).
		if e.When.State != "" && e.When.State != leakStateOf(c, key) {
			continue
		}
		if e.Route == key && e.Answer == class && e.Holds(profile, persona) && (!e.Machine || c.Machine) {
			return nil
		}
	}
	for _, d := range parityDeclaredAnswers[key] {
		if d.Class == class && (d.For == nil || d.For(as)) && (d.Profile == "" || d.Profile == profile) {
			return nil
		}
	}
	return []string{fmt.Sprintf("%s, whom the cell lets through, was answered %s: the request the matrix sends %s is not one the route accepts", c.ID, class, key)}
}

// ---- Objects the requests need that step 1's fixture does not hold -------------

// parityExtras is what step 2a's review added to the fixture, each for a route
// that answered a 4xx for lack of an object and not for the cell:
//
//   - the deletes of the choice tree: an empty category, a type with nothing
//     under it, an item, and an SLA policy no ticket has (the fixture's own are
//     what tickets point at, so deleting them is 409 *_in_use);
//   - a key of the caller's own account, for DELETE /me/api-keys/{id} (a caller's
//     own key is the only one that route can revoke);
//   - a passkey of Canary Otherperson (nobody signs in as them), for
//     DELETE /admin/users/{id}/passkeys/{credId};
//   - an administrator nobody is signed in as, for PUT /admin/users/{id}/domain-exemption;
//   - a delivery of the fixture's webhook, for the redeliver route;
//   - a field assigned to General, so that the ticket staff@out is sent to (it is
//     in General) has a field to write;
//   - the order of every field definition and the first email template's own text,
//     so that the reorder and the template save are bodies the routes accept.
//
// It is part of the one fixture: parityFixture embeds it, newParityEnv adds it, and
// every parity environment (the REST and MCP matrices, the twins, the guards, the
// route-policy check, the harness's own tests) has it. A fixture that had none
// answered those routes 404 or 409, and two environments of one package answered one
// request two ways.
type parityExtras struct {
	emptyCat, spareCat, spareType, emptyType, spareItem uuid.UUID
	spareGroup                                          uuid.UUID // a group no ticket holds and not the catch-all (DELETE /groups/{id})
	spareSLA                                            uuid.UUID
	ownKey                                              map[uuid.UUID]uuid.UUID // account -> a key it owns
	callerKey                                           map[string]uuid.UUID    // key caller -> the key it is (a machine credential may revoke only itself)
	passkey, delivery                                   uuid.UUID
	spareAdmin                                          uuid.UUID               // an administrator that is nobody's caller (PUT /admin/users/{id}/domain-exemption)
	connGrant                                           map[uuid.UUID]uuid.UUID // account -> a connection it holds (parity_connections_test.go)
	outField                                            customfield.FieldDef
	tkOutClosed                                         uuid.UUID            // a Closed ticket out of scope, for staff@out's reopen and follow-up
	outAttach, svcAttach                                uuid.UUID            // an attachment on tkOut and on the requester-role client's own ticket
	formHidden                                          customfield.FieldDef // a field the new-ticket form does not show, named for the staff who may list it (canaryFormHidden)
	staffOnly                                           customfield.FieldDef // a staff-only field on the in-scope ticket's category, named canaryStaffOnlyName, holding canaryStaffOnlyValue on it (#603)
	fieldOrder                                          []uuid.UUID
	tplSubject, tplBody                                 string
}

func parityAddExtras(e *parityEnv) {
	t, h, fx, ctx := e.t, e.h, e.fx, context.Background()
	t.Helper()
	fx.parityExtras = parityExtras{ownKey: map[uuid.UUID]uuid.UUID{}, callerKey: map[string]uuid.UUID{}}
	x := &fx.parityExtras

	cat := func(name string, order int) uuid.UUID {
		c, err := h.categorySvc.CreateCategory(ctx, name, "", order)
		require.NoError(t, err)
		return c.ID
	}
	typ := func(cat uuid.UUID, name string) uuid.UUID {
		ty, err := h.categorySvc.CreateType(ctx, cat, name, "", 1)
		require.NoError(t, err)
		return ty.ID
	}
	x.emptyCat = cat("Parity empty category", 92)
	x.spareCat = cat("Parity spare category", 93)
	x.spareType = typ(x.spareCat, "Parity spare type")
	x.emptyType = typ(x.spareCat, "Parity empty type")
	it, err := h.categorySvc.CreateItem(ctx, x.spareType, "Parity spare item", "", 1)
	require.NoError(t, err)
	x.spareItem = it.ID

	sg, err := h.groupSvc.Create(ctx, "Parity spare group", "")
	require.NoError(t, err)
	x.spareGroup = sg.ID

	res := h.doSession(t, h.session(t, asAdmin), http.MethodPost, "/api/v1/admin/sla/policies",
		map[string]any{"name": "Parity spare SLA", "priority": "low", "response_target_min": 60, "resolution_target_min": 480})
	var pol struct {
		ID uuid.UUID `json:"id"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&pol))
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	x.spareSLA = pol.ID

	// A key each of the two accounts that may own one already owns: the staff
	// member's is the harness's (the fixture's keyID), the administrator's the
	// first the 24 credentials left them. The administrator is at the cap of 25
	// keys, so the matrix cannot add one (POST /me/api-keys would answer 409
	// too_many_keys). A requester cannot own a key, so there is none for them.
	x.ownKey[fx.staffID] = fx.keyID
	// The copy staff account owns one key of its own, for the matrix's own-key rows.
	e.keyFor(fx.cc.staff.ID, user.RoleStaff, []string{"tickets:read"})
	copyKeys, err := h.authStore.ListByUser(ctx, fx.cc.staff.ID)
	require.NoError(t, err)
	require.NotEmpty(t, copyKeys)
	x.ownKey[fx.cc.staff.ID] = copyKeys[0].ID
	keys, err := h.authStore.ListByUser(ctx, fx.adminID)
	require.NoError(t, err)
	require.NotEmpty(t, keys)
	x.ownKey[fx.adminID] = keys[0].ID

	for _, c := range parityCallers() {
		if c.Kind != "key" {
			continue
		}
		owned, err := h.authStore.ListByUser(ctx, e.owner[c.ID])
		require.NoError(t, err)
		for _, k := range owned {
			if k.Name == "parity" && fmt.Sprint(k.Scopes) == fmt.Sprint(c.Scopes) {
				x.callerKey[c.ID] = k.ID
			}
		}
		require.NotEqual(t, uuid.Nil, x.callerKey[c.ID], "the key of %s", c.ID)
	}

	require.NoError(t, h.passkeyStore.Create(ctx, passkeyFor(fx.otherUser.ID, "parity-other-key")))
	creds, err := h.passkeyStore.ListByUser(ctx, fx.otherUser.ID)
	require.NoError(t, err)
	require.Len(t, creds, 1)
	x.passkey = creds[0].ID

	spare, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "spare-admin@test.local", DisplayName: "Spare Administrator", Role: user.RoleAdmin, Password: "password",
	})
	require.NoError(t, err)
	x.spareAdmin = spare.ID

	x.delivery = uuid.New()
	require.NoError(t, h.authStore.RecordWebhookAttempt(ctx, authstore.WebhookAttempt{
		DeliveryID: x.delivery, HookID: fx.hook, EventType: "ticket.created",
		Event:  []byte(`{"Type":"ticket.created","Payload":{},"webhook_id":"` + fx.hook.String() + `"}`),
		Result: authstore.WebhookDelivery{At: time.Now().UTC(), Status: 200},
	}))

	x.tkOutClosed = fx.file(t, h, "Closed, and not the staff member's business", fx.otherUser.ID, h.catID, nil, nil)
	require.NoError(t, h.ticketSvc.Close(ctx, x.tkOutClosed, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))
	parityCopyOnOutClosed(t, h, fx)
	attach := func(tk uuid.UUID) uuid.UUID {
		up := uploadAttachmentAs(t, h, h.apiKey, parityID(tk), "notes.txt", []byte("parity attachment"))
		var a struct {
			ID uuid.UUID `json:"id"`
		}
		require.Equal(t, http.StatusCreated, up.StatusCode)
		require.NoError(t, json.NewDecoder(up.Body).Decode(&a))
		up.Body.Close()
		return a.ID
	}
	x.outAttach, x.svcAttach = attach(fx.tkOut), attach(fx.tkSvc)

	x.outField = h.mkField(t, "Parity General field", customfield.FieldTypeText, nil, 5)
	h.attach(t, x.outField, customfield.CategoryScope, h.catID, 1)

	// A field assigned to the ticket's category that the new-ticket form does not show: the
	// requester's form never lists it, staff's does (no value on any ticket).
	x.formHidden = h.mkField(t, canaryFormHidden, customfield.FieldTypeText, nil, 6)
	_, err = h.customFieldSvc.CreateAssignment(ctx, x.formHidden.ID, customfield.CategoryScope, fx.tree.cat, 8, false, false, nil)
	require.NoError(t, err)

	// A staff-only field (#603, B1), on the new-ticket form and holding a value on the
	// in-scope ticket: neither its name nor its value may reach a requester, a copy or a
	// guest on any route or tool. It is attached under the category, so it is on every
	// form the requester's own ticket has.
	x.staffOnly = h.mkField(t, canaryStaffOnlyName, customfield.FieldTypeText, nil, 7)
	_, err = h.customFieldSvc.CreateAssignment(ctx, x.staffOnly.ID, customfield.CategoryScope, fx.tree.cat, 9, true, false, nil)
	require.NoError(t, err)
	yes := true
	_, err = h.customFieldSvc.PatchFieldDef(ctx, x.staffOnly.ID, customfield.FieldDefPatch{StaffOnly: &yes}, nil)
	require.NoError(t, err)
	require.NoError(t, h.customFieldSvc.WriteValues(ctx, fx.tkIn, map[uuid.UUID]string{x.staffOnly.ID: canaryStaffOnlyValue}))

	defs, err := h.customFieldSvc.ListFieldDefs(ctx)
	require.NoError(t, err)
	for _, d := range defs {
		x.fieldOrder = append(x.fieldOrder, d.ID)
	}

	res = h.doSession(t, h.session(t, asAdmin), http.MethodGet, "/api/v1/admin/email-templates/"+fx.template, nil)
	var tpl struct {
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&tpl))
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	x.tplSubject, x.tplBody = tpl.Subject, tpl.Body

	// The uploads above are files the savepoints cannot take back and the runner
	// would delete after the first row: they are part of the fixture now.
	e.disk = snapshotParityDisk(t, h.attachDir)

	parityAddConnections(e)
}

// parityAccountOf is the account a session caller acts as, by its role.
func parityAccountOf(c parityCaller, fx *parityFixture) uuid.UUID {
	switch c.ID {
	case "cc":
		return fx.cc.account.ID
	case "staff@cc":
		return fx.cc.staff.ID
	}
	switch c.Role {
	case user.RoleAdmin:
		return fx.adminID
	case user.RoleStaff:
		return fx.staffID
	}
	return fx.reqID
}

// parityGuestForm is the guest form's body with a key's own members added.
func parityGuestForm(fx *parityFixture, extra map[string]any) parityBody {
	b := map[string]any{
		"category_id": parityID(fx.tree.cat), "guest_email": "walkin@test.local", "guest_name": "Walk In",
		"subject": "Parity guest", "description": "from the form",
	}
	for k, v := range extra {
		b[k] = v
	}
	return parityBody{Body: b}
}
