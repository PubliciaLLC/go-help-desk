package captest_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
)

// departure is one place the code answers differently from the table's cell, as
// the reviewers and the builders found it, with the code that does it: a file
// under backend/internal and a name that must appear in it. The registry below is
// the other half of captest.Exceptions: an Exception with no entry here is a
// claim nobody has traced to the code, and an entry with no Exception is a
// departure the matrix would read as a leak.
type departure struct {
	route    string
	cap      capability.Cap
	answer   string
	who      []capability.Persona // nil: every persona
	machine  bool
	state    string
	evidence string // "path/under/internal name"
}

var P = struct{ Anon, Guest, Req, CC, Staff, Admin capability.Persona }{
	capability.Anonymous, capability.Guest, capability.Requester, capability.CC, capability.Staff, capability.Admin,
}

var knownDepartures = []departure{
	{route: "POST /api/v1/tickets#priority", cap: capability.TicketCreatePriority, answer: "2xx", who: []capability.Persona{P.Req}, evidence: "domain/ticket/create_rules.go ShapeCreate"},
	{route: "POST /api/v1/tickets#item", cap: capability.TicketCreateItem, answer: "2xx", who: []capability.Persona{P.Req}, evidence: "domain/ticket/create_rules.go ShapeCreate"},
	{route: "POST /api/v1/tickets/{id}/replies#silent", cap: capability.TicketReplySilent, answer: "2xx", who: []capability.Persona{P.Req}, evidence: "domain/ticket/reply_rules.go ShapeReply"},
	{route: "POST /api/v1/guest/tickets#priority", cap: capability.TicketCreatePriority, answer: "2xx", who: []capability.Persona{P.Guest}, evidence: "server/handler_guest.go handleGuestCreateTicket"},
	{route: "POST /api/v1/guest/tickets#type", cap: capability.TicketCreateType, answer: "2xx", who: []capability.Persona{P.Guest}, evidence: "server/handler_guest.go handleGuestCreateTicket"},
	{route: "POST /api/v1/guest/tickets#item", cap: capability.TicketCreateItem, answer: "2xx", who: []capability.Persona{P.Guest}, evidence: "server/handler_guest.go handleGuestCreateTicket"},
	{route: "POST /api/v1/guest/replies#internal", cap: capability.TicketReplyInternal, answer: "2xx", who: []capability.Persona{P.Guest}, evidence: "server/handler_guest.go handleGuestAddReply"},
	{route: "POST /api/v1/tickets#phone", cap: capability.TicketCreatePhone, answer: "400:bad_request", who: []capability.Persona{P.Staff, P.Admin}, machine: true, evidence: "domain/ticket/create_rules.go ChannelFor"},
	{route: "POST /api/v1/tickets/{id}/reopen", cap: capability.TicketReopenClosed, answer: "409:ticket_closed", who: []capability.Persona{P.Staff, P.Admin}, state: "the ticket is Closed", evidence: "domain/ticket/service.go forceReopenGate"},
	{route: "POST /api/v1/tickets/{id}/reopen", cap: capability.TicketReopenClosed, answer: "409:ticket_not_closed", who: []capability.Persona{P.Staff, P.Admin}, state: "the ticket is not Closed", evidence: "domain/ticket/service.go ErrNotClosed"},
	{route: "GET /api/v1/tickets#?scope=assigned_to_me", cap: capability.ListQueues, answer: "2xx", who: []capability.Persona{P.Req, P.CC}, evidence: "domain/ticket/scope.go queueFor"},
	{route: "GET /api/v1/tickets#?assignee_group_id=other", cap: capability.ListGroupNotMember, answer: "403:forbidden", who: []capability.Persona{P.Staff}, evidence: "domain/ticket/scope.go ResolveQueue"},
	{route: "POST /api/v1/guest/tickets", cap: capability.TicketCreate, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestCreateTicket"},
	{route: "POST /api/v1/guest/tickets#type", cap: capability.TicketCreateType, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestCreateTicket"},
	{route: "POST /api/v1/guest/tickets#item", cap: capability.TicketCreateItem, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestCreateTicket"},
	{route: "GET /api/v1/guest/fields", cap: capability.FieldsForm, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestFields"},
	{route: "POST /api/v1/guest/resend", cap: capability.GuestResend, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestResend"},
	{route: "GET /api/v1/guest/ticket", cap: capability.TicketRead, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestGetTicket"},
	{route: "POST /api/v1/guest/replies", cap: capability.TicketReplyPublic, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestAddReply"},
	{route: "POST /api/v1/guest/follow-up", cap: capability.TicketFollowUp, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestFollowUp"},
	{route: "POST /api/v1/guest/attachments", cap: capability.TicketAttach, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestUploadAttachment"},
	// The variants that send the guest routes in the state a write is refused in (R.21): the
	// same handlers, so the same 404 while the gate is closed.
	{route: "POST /api/v1/guest/replies#closed", cap: capability.TicketReplyPublic, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestAddReply"},
	{route: "POST /api/v1/guest/replies#expired", cap: capability.TicketReplyPublic, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestAddReply"},
	{route: "POST /api/v1/guest/follow-up#second", cap: capability.TicketFollowUp, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestFollowUp"},
	{route: "POST /api/v1/guest/attachments#closed", cap: capability.TicketAttach, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestUploadAttachment"},
	{route: "POST /api/v1/guest/attachments#expired", cap: capability.TicketAttach, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestUploadAttachment"},
	// The copy routes (WP-11): a guest's copy link is closed by the guest position and the copy
	// switch (404 for every caller), a copy's own link is refused the add and every other row,
	// and the Can reply box is an input refusal (400) for a requester and for a copy.
	{route: "GET /api/v1/guest/ccs", cap: capability.TicketCCsRead, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestListCCs"},
	{route: "POST /api/v1/guest/ccs", cap: capability.TicketCCsAdd, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestAddCC"},
	{route: "POST /api/v1/guest/replies", cap: capability.TicketReplyPublic, answer: "404:not_found", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest_position.go guestLinkMayReach"},
	{route: "POST /api/v1/guest/replies#expired", cap: capability.TicketReplyPublic, answer: "404:not_found", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest_position.go guestLinkMayReach"},
	{route: "POST /api/v1/guest/attachments", cap: capability.TicketAttach, answer: "404:not_found", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest.go handleGuestUploadAttachment"},
	{route: "POST /api/v1/guest/attachments#expired", cap: capability.TicketAttach, answer: "404:not_found", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest.go handleGuestUploadAttachment"},
	// A copy's signed-in upload is refused while ticket_cc_attachments_enabled is off, as its
	// link is, and the refusal comes before the lifecycle (SF1).
	{route: "POST /api/v1/tickets/{id}/attachments", cap: capability.TicketAttach, answer: "404:not_found", who: []capability.Persona{P.CC}, evidence: "server/handler_attachments.go handleUploadAttachment"},
	{route: "POST /api/v1/tickets/{id}/attachments#closed", cap: capability.TicketAttach, answer: "404:not_found", who: []capability.Persona{P.CC}, evidence: "server/handler_attachments.go handleUploadAttachment"},
	{route: "POST /api/v1/tickets/{id}/attachments#expired", cap: capability.TicketAttach, answer: "404:not_found", who: []capability.Persona{P.CC}, evidence: "server/handler_attachments.go handleUploadAttachment"},
	{route: "POST /api/v1/guest/replies", cap: capability.TicketReplyPublic, answer: "2xx", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest.go handleGuestAddReply"},
	{route: "POST /api/v1/guest/replies#expired", cap: capability.TicketReplyPublic, answer: "409:reopen_window_closed", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest.go guestWriteError"},
	{route: "POST /api/v1/guest/ccs", cap: capability.TicketCCsAdd, answer: "404:not_found", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest.go handleGuestAddCC"},
	{route: "DELETE /api/v1/guest/ccs/{ccId}", cap: capability.TicketCCsRemove, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestRemoveCC"},
	{route: "DELETE /api/v1/guest/ccs/{ccId}#other", cap: capability.TicketCCsRemove, answer: "404:not_found", who: []capability.Persona{P.Guest}, evidence: "server/handler_guest.go handleGuestRemoveCC"},
	{route: "DELETE /api/v1/guest/ccs/{ccId}#other", cap: capability.TicketCCsRemove, answer: "404:not_found", evidence: "server/handler_guest.go handleGuestRemoveCC"},
	{route: "GET /api/v1/guest/ticket", cap: capability.TicketRead, answer: "404:not_found", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest_position.go guestLinkMayReach"},
	{route: "POST /api/v1/guest/follow-up", cap: capability.TicketFollowUp, answer: "404:not_found", who: []capability.Persona{P.Guest}, state: "the link is a copy's", evidence: "server/handler_guest.go handleGuestFollowUp"},
	{route: "POST /api/v1/tickets/{id}/replies#silent", cap: capability.TicketReplySilent, answer: "2xx", who: []capability.Persona{P.CC}, evidence: "domain/ticket/reply_rules.go ShapeReply"},
	{route: "DELETE /api/v1/tickets/{id}/ccs/{ccId}#other", cap: capability.TicketCCsRemove, answer: "403:forbidden", who: []capability.Persona{P.Req}, evidence: "server/handler_ccs.go handleRemoveCC"},
	{route: "DELETE /api/v1/tickets/{id}/ccs/{ccId}#other", cap: capability.TicketCCsRemove, answer: "403:forbidden", who: []capability.Persona{P.CC}, evidence: "server/handler_ccs.go handleRemoveCC"},
	{route: "POST /api/v1/tickets/{id}/ccs#can_reply", cap: capability.TicketCCsGrantReply, answer: "400:bad_request", who: []capability.Persona{P.Req}, evidence: "server/handler_ccs.go handleAddCCs"},
	{route: "POST /api/v1/tickets#cc_can_reply", cap: capability.TicketCCsGrantReply, answer: "400:bad_request", who: []capability.Persona{P.Req, P.CC}, evidence: "domain/ticket/create_rules.go ShapeCreate"},
	{route: "GET /api/v1/categories", cap: capability.CatalogueCategories, answer: "401", who: []capability.Persona{P.Anon, P.Guest}, evidence: "server/server.go requireSignedInOrGuestsEnabled"},
	{route: "GET /api/v1/categories/{id}/types", cap: capability.CatalogueTypes, answer: "401", who: []capability.Persona{P.Anon, P.Guest}, evidence: "server/server.go requireSignedInOrGuestsEnabled"},
	{route: "GET /api/v1/categories/{id}/types", cap: capability.CatalogueTypes, answer: "2xx", who: []capability.Persona{P.Anon, P.Guest}, evidence: "domain/catalogue/tree.go TypesOf"},
	{route: "GET /api/v1/categories/{id}/types/{typeId}/items", cap: capability.CatalogueItems, answer: "401", who: []capability.Persona{P.Anon, P.Guest}, evidence: "server/server.go requireSignedInOrGuestsEnabled"},
	{route: "GET /api/v1/categories/{id}/types/{typeId}/items", cap: capability.CatalogueItems, answer: "2xx", who: []capability.Persona{P.Anon, P.Guest, P.Req, P.CC}, evidence: "domain/catalogue/tree.go ItemsOf"},
	{route: "POST /api/v1/connect/request", cap: capability.MCPConnectRequest, answer: "404:unavailable", evidence: "server/handler_connect.go connectOpen"},
	{route: "POST /api/v1/connect/deny", cap: capability.MCPConnectRequest, answer: "404:unavailable", evidence: "server/handler_connect.go connectOpen"},
	{route: "POST /api/v1/connect/approve", cap: capability.MCPConnect, answer: "404:unavailable", evidence: "server/handler_connect.go connectOpen"},
	{route: "POST /api/v1/connect/approve", cap: capability.MCPConnect, answer: "403:reauth_required", who: []capability.Persona{P.Req, P.CC, P.Staff, P.Admin}, evidence: "middleware/auth.go RequireRecentAuth"},
	{route: "POST /api/v1/connect/request", cap: capability.MCPConnectRequest, answer: "403:session_required", who: []capability.Persona{P.Req, P.Staff, P.Admin}, machine: true, evidence: "server/handler_connect.go connectOpen"},
	{route: "POST /api/v1/connect/deny", cap: capability.MCPConnectRequest, answer: "403:session_required", who: []capability.Persona{P.Req, P.Staff, P.Admin}, machine: true, evidence: "server/handler_connect.go connectOpen"},
	{route: "POST /api/v1/auth/signup", cap: capability.AuthSignUp, answer: "403:signup_disabled", who: []capability.Persona{P.Anon, P.Guest, P.Req, P.CC, P.Staff, P.Admin}, evidence: "server/handler_signup.go signup_disabled"},
	{route: "DELETE /api/v1/admin/api-keys/{id}#other_key", cap: capability.AdminCredentialsSession, answer: "404:not_found", who: []capability.Persona{P.Admin}, machine: true, state: "the key is another's", evidence: "server/handler_admin_credentials.go handleDeleteAPIKey"},
	// S6: in the guest position Off a requester cannot copy (requesterCopiesOff), on the
	// add or at creation; the refusal is the switch's own words.
	{route: "POST /api/v1/tickets/{id}/ccs", cap: capability.TicketCCsAdd, answer: "403:forbidden", who: []capability.Persona{P.Req}, evidence: "server/handler_ccs.go requesterCopiesOff"},
	{route: "POST /api/v1/tickets#cc", cap: capability.TicketCreateCC, answer: "403:forbidden", who: []capability.Persona{P.Req}, evidence: "server/handler_tickets.go requesterCopiesOff"},
	{route: "POST /api/v1/me/api-keys", cap: capability.AccountAPIKeysCreate, answer: "403:api_keys_not_allowed", who: []capability.Persona{P.Staff}, evidence: "server/handler_me_apikeys.go api_keys_not_allowed"},
}

// tuples spells departures and Exceptions the same way, one string per persona
// (EveryPersona as "*"), so the two lists compare as sets.
func (d departure) tuples() []string {
	who := d.who
	if who == nil {
		who = []capability.Persona{captest.EveryPersona}
	}
	var out []string
	for _, p := range who {
		out = append(out, spell(d.route, d.cap, d.answer, p, d.machine, d.state))
	}
	return out
}

func spell(route string, c capability.Cap, answer string, p capability.Persona, machine bool, state string) string {
	who := "*"
	if p != captest.EveryPersona {
		who = p.String()
	}
	return fmt.Sprintf("%s | %s | %s | %s | machine=%v | %s", route, c, answer, who, machine, state)
}

// Every Exception is a departure somebody traced to the code, and every
// departure traced is an Exception: delete one and this fails, add one with no
// evidence and this fails. The evidence names a file and a name that must be in
// it, so a handler that is renamed or moved takes its Exception with it.
func TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing(t *testing.T) {
	want := map[string]bool{}
	for _, d := range knownDepartures {
		require.NotEmpty(t, d.evidence, d.route)
		path, name, ok := strings.Cut(d.evidence, " ")
		require.True(t, ok, "%s: evidence is a path and a name", d.route)
		src, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		require.NoError(t, err, "%s: evidence file %s", d.route, path)
		require.Contains(t, string(src), name, "%s: %s does not mention %q", d.route, path, name)
		for _, tup := range d.tuples() {
			require.False(t, want[tup], "%s listed twice", tup)
			want[tup] = true
		}
	}
	got := map[string]bool{}
	for _, e := range captest.Exceptions {
		tup := spell(e.Route, e.Cap, e.Answer, e.Persona, e.Machine, e.When.State)
		got[tup] = true
	}
	var missing, extra []string
	for tup := range want {
		if !got[tup] {
			missing = append(missing, tup)
		}
	}
	for tup := range got {
		if !want[tup] {
			extra = append(extra, tup)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	require.Empty(t, missing, "a traced departure with no Exception: the matrix would read it as a leak")
	require.Empty(t, extra, "an Exception nobody has traced to the code (add it to knownDepartures with its evidence)")
}

// The quirks are traced the same way.
func TestQuirks_AreTracedToTheCode(t *testing.T) {
	evidence := map[string]string{"GET /api/v1/guest/fields": "server/handler_guest.go guestFormViewer"}
	for _, q := range captest.Quirks {
		e, ok := evidence[q.Route]
		require.True(t, ok, "%s has no evidence", q.Route)
		path, name, _ := strings.Cut(e, " ")
		src, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		require.NoError(t, err)
		require.Contains(t, string(src), name)
	}
	require.Len(t, evidence, len(captest.Quirks))
}
