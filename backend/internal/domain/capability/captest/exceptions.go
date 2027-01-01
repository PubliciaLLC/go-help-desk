package captest

import (
	. "github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// EveryPersona is the Persona of an Exception that holds for all of them.
const EveryPersona Persona = -1

// GateState is one setting's state in a run: open or closed, as GateOpen says it
// for the persona the Exception is about.
type GateState struct {
	Gate string
	Open bool
}

// Condition is when an Exception holds: every GateState true in the run (by
// GateOpen, for the Exception's persona; for EveryPersona, for any), and State,
// the part that is not a setting, spelled in words for the fixture to arrange
// ("the ticket is Closed"). The zero Condition holds always.
type Condition struct {
	Gates []GateState
	State string
}

// Exception is a place where a door's answer departs from what the capability's
// cell says, declared with its reason so that the matrix's leak guard reads it
// as a fact and not as a leak. A cell that refuses and a door that answers 2xx
// with a warning is one; so is a gated cell whose door says 409, and an input
// refusal where the cell says yes.
//
// Answer is a class the door ADDITIONALLY may answer, in the run and for the
// caller the Exception names (its persona, Machine, and When): it never replaces
// what the cell says and is never the one answer a caller must get. A class spelt
// with no code ("401") is a STATUS: it admits every answer of that status whatever
// its code (the golden spells a 401 "401:<code>", and the router's unauthorized and a
// sign-in route's own invalid_credentials are different answers of one status). A caller
// the cell lets through may still get the cell's own answer, and one the cell
// refuses may still get the refusal; the guard reads the Exception as one more
// permitted class and nothing more. Outside When it has no say.
type Exception struct {
	Route   string    // a RouteCaps key, variant included
	Cap     Cap       // the capability whose cell the answer departs from; one the key exercises
	Persona Persona   // whose cell, or EveryPersona
	Machine bool      // only when the caller is a machine credential
	When    Condition // in which run, and in which state of the object, it holds
	Answer  string    // the class also permitted, in the golden's class spelling ("2xx", "409:ticket_closed")
	Why     string
}

// Holds is whether the Exception's gates all read as it says in the run named by
// profile, for persona p (an Exception about one persona holds for no other).
func (e Exception) Holds(profile string, p Persona) bool {
	if e.Persona != EveryPersona && e.Persona != p {
		return false
	}
	for _, g := range e.When.Gates {
		if GateOpen(profile, g.Gate, p) != g.Open {
			return false
		}
	}
	return true
}

// Quirk is a difference in what a route's body says, which is not a departure of
// class: every caller the cell lets through is let through and every caller it
// refuses is refused. It is declared so that a golden that differs from what the
// cell would lead one to expect is read as a fact and not as a leak.
type Quirk struct {
	Route string // a RouteCaps key
	Cap   Cap    // the capability whose cell it is a quirk of
	Why   string
}

// Quirks is every one.
var Quirks = []Quirk{
	{"GET /api/v1/guest/fields", FieldsForm,
		"every caller is answered as the guest form's viewer (guestFormViewer), whatever credential it carries: a requester or a staff credential gets the guest's list of fields, not its own. The cells of the other personas are not read on this route; the body is the same for them all"},
}

// offPosition is the guest position Off: no guest submission and no guest copies.
// It is the one position in which a requester cannot copy (S6).
var offPosition = Condition{Gates: []GateState{{"guest_submission_enabled", false}, {"guest_cc_enabled", false}}}

// Exceptions is every one, none undeclared. (R.5, R.6, R.8, R.4, R.14.)
var Exceptions = concat(
	[]Exception{
		{Route: "POST /api/v1/tickets#priority", Cap: TicketCreatePriority, Persona: Requester, Answer: "2xx",
			Why: "a requester may not set a priority: it is not applied and the answer reports it under warnings (reason not_offered). The cell is a refusal; the door is not"},
		{Route: "POST /api/v1/tickets#item", Cap: TicketCreateItem, Persona: Requester, Answer: "2xx",
			When: Condition{Gates: []GateState{{"users_show_items", false}}},
			Why:  "with users_show_items off an item is not applied and the answer reports it under warnings (reason not_offered), where the gated cell would refuse"},
		{Route: "POST /api/v1/tickets/{id}/replies#silent", Cap: TicketReplySilent, Persona: Requester, Answer: "2xx",
			Why: "a requester's notify_customer false is not honoured: the reply is stored with notify_customer true and the answer carries warnings (field notify_customer, reason not_offered)"},
		{Route: "POST /api/v1/tickets/{id}/replies#silent", Cap: TicketReplySilent, Persona: CC, Answer: "2xx",
			Why: "a copy's notify_customer false is not honoured, as a requester's is: the reply is stored with notify_customer true and the answer carries warnings (not_offered)"},
		{Route: "POST /api/v1/guest/tickets#priority", Cap: TicketCreatePriority, Persona: Guest, Answer: "2xx",
			When: Condition{Gates: []GateState{{"guest_submission_enabled", true}}},
			Why:  "the guest form's priority is accepted and ignored (D7): the ticket is filed without it"},
		{Route: "POST /api/v1/guest/tickets#type", Cap: TicketCreateType, Persona: Guest, Answer: "2xx",
			When: Condition{Gates: []GateState{{"guest_submission_enabled", true}, {"guests_show_types", false}}},
			Why:  "with guests_show_types off a guest's type_id is accepted and ignored (D7)"},
		{Route: "POST /api/v1/guest/tickets#item", Cap: TicketCreateItem, Persona: Guest, Answer: "2xx",
			When: Condition{Gates: []GateState{{"guest_submission_enabled", true}, {"guests_show_items", false}}},
			Why:  "with guests_show_items off a guest's item_id is accepted and ignored (D7)"},
		{Route: "POST /api/v1/guest/replies#internal", Cap: TicketReplyInternal, Persona: Guest, Answer: "2xx",
			When: Condition{Gates: []GateState{{"guest_submission_enabled", true}}},
			Why:  "a guest's internal flag is accepted and ignored (D7): the reply is public"},
		{Route: "POST /api/v1/tickets#phone", Cap: TicketCreatePhone, Persona: Staff, Machine: true, Answer: "400:bad_request",
			Why: "a machine credential may not file by phone: an input refusal with its own words (DC5), not the cell's 403"},
		{Route: "POST /api/v1/tickets#phone", Cap: TicketCreatePhone, Persona: Admin, Machine: true, Answer: "400:bad_request",
			Why: "a machine credential may not file by phone: an input refusal with its own words (DC5), not the cell's 403"},
		{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Staff, Answer: "409:ticket_closed",
			When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is Closed"},
			Why:  "with closed_reopen_policy not admitting staff the handler asks Require, which reads no gate, so the gate is not read where the matrix reads it: the door answers 409 where the cell says 403"},
		{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Admin, Answer: "409:ticket_closed",
			When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is Closed"},
			Why:  "with closed_reopen_policy not admitting administrators the handler asks Require, which reads no gate, so the gate is not read where the matrix reads it: the door answers 409 where the cell says 403"},
		{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Staff, Answer: "409:ticket_not_closed",
			When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is not Closed"},
			Why:  "the handler asks Require, which reads no gate, and Service.Reopen answers a ticket that is not Closed with 409 ticket_not_closed before the policy is read"},
		{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Admin, Answer: "409:ticket_not_closed",
			When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is not Closed"},
			Why:  "the handler asks Require, which reads no gate, and Service.Reopen answers a ticket that is not Closed with 409 ticket_not_closed before the policy is read"},
	},

	// ---- GET /tickets: a refusal the cell names and a door that answers 2xx, and
	// the reverse.
	each(Exception{Route: "GET /api/v1/tickets#?scope=assigned_to_me", Cap: ListQueues, Answer: "2xx",
		Why: "a requester has no queues: queueFor returns QueueAny for reporter visibility before it reads the scope, and scope is no requesterRules row, so the scope is ignored and the answer is the requester's own tickets (ticket/scope.go)"},
		Requester, CC),
	[]Exception{
		{Route: "GET /api/v1/tickets#?assignee_group_id=other", Cap: ListGroupNotMember, Persona: Staff, Answer: "403:forbidden",
			When: Condition{Gates: []GateState{{"ticket_scope_enforced", true}}},
			Why:  "ResolveQueue refuses a group the staff member is not in only while scope enforcement is on (the viewer's Scope.Enforced), in the words 'you are not a member of that group'; with it off the cell is Yes and the answer 200"},
	},

	// ---- The guest routes answer 404 for every caller while their gate is
	// closed, and not the 403 forbidden a closed gate otherwise is: a route that
	// advertised itself with another answer would say it exists (#424).
	each404("POST /api/v1/guest/tickets", TicketCreate, "guest_submission_enabled"),
	each404("GET /api/v1/guest/fields", FieldsForm, "guest_submission_enabled"),
	// The variants that name a body member are the same route: it answers 404 for
	// them too, where the cell of their own capability is gated (a type, an item).
	each404("POST /api/v1/guest/tickets#type", TicketCreateType, "guest_submission_enabled"),
	each404("POST /api/v1/guest/tickets#item", TicketCreateItem, "guest_submission_enabled"),
	each404("POST /api/v1/guest/resend", GuestResend, "guest_submission_enabled"),
	each404("GET /api/v1/guest/ticket", TicketRead, "guest_submission_enabled"),
	each404("POST /api/v1/guest/replies", TicketReplyPublic, "guest_submission_enabled"),
	each404("POST /api/v1/guest/follow-up", TicketFollowUp, "guest_submission_enabled"),
	each404("POST /api/v1/guest/attachments", TicketAttach, "guest_attachments_enabled"),
	// The variants that send the route in the state a write is refused in (a ticket Closed,
	// or Resolved past the reopen window, or already followed up) are the same routes.
	each404("POST /api/v1/guest/replies#closed", TicketReplyPublic, "guest_submission_enabled"),
	each404("POST /api/v1/guest/replies#expired", TicketReplyPublic, "guest_submission_enabled"),
	each404("POST /api/v1/guest/follow-up#second", TicketFollowUp, "guest_submission_enabled"),
	each404("POST /api/v1/guest/attachments#closed", TicketAttach, "guest_attachments_enabled"),
	each404("POST /api/v1/guest/attachments#expired", TicketAttach, "guest_attachments_enabled"),

	// The copy routes (WP-11): a guest's link to its copies is closed by the
	// guest position, and every one of them by the copy switch.
	each404("GET /api/v1/guest/ccs", TicketCCsRead, "guest_submission_enabled"),
	each404("POST /api/v1/guest/ccs", TicketCCsAdd, "guest_submission_enabled"),
	each404("DELETE /api/v1/guest/ccs/{ccId}", TicketCCsRemove, "guest_submission_enabled"),
	each404("GET /api/v1/guest/ccs", TicketCCsRead, "ticket_cc_enabled"),
	each404("POST /api/v1/guest/ccs", TicketCCsAdd, "ticket_cc_enabled"),
	each404("DELETE /api/v1/guest/ccs/{ccId}", TicketCCsRemove, "ticket_cc_enabled"),
	each404("DELETE /api/v1/guest/ccs/{ccId}#other", TicketCCsRemove, "guest_submission_enabled"),
	each404("DELETE /api/v1/guest/ccs/{ccId}#other", TicketCCsRemove, "ticket_cc_enabled"),
	[]Exception{
		// A copy's own link is refused every other row, and the add (the generic 404).
		{Route: "POST /api/v1/guest/ccs", Cap: TicketCCsAdd, Persona: Guest, Answer: "404:not_found",
			When: Condition{State: "the link is a copy's"},
			Why:  "a copy's own link never adds: the guest's generic 404, as for the guest's follow-up"},
		// A copy's link is dead while copy recipients are off: every guest route it reaches
		// answers the generic 404 then (TestCCLink_DiesWhenTicketCCIsOff), where the guest's
		// own link reads its ticket in guest submission.
		{Route: "GET /api/v1/guest/ticket", Cap: TicketRead, Persona: Guest, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", false}}, State: "the link is a copy's"},
			Why:  "a copy's link reads nothing while copy recipients are off: the switch ends every CC link (ccLinkMayReach)"},
		// A copy's link replies (WP-11b 2): while the copy switch is off the link reads
		// nothing, so its reply is the generic 404 (ccLinkMayReach); with the switch on, and
		// guest submission off (the third position), a copy's link replies on an account's
		// ticket. A read-only copy is refused the reply by its row, which the matrix declares
		// (parityDeclaredAnswers), since a tier is not a state an Exception can name.
		{Route: "POST /api/v1/guest/replies", Cap: TicketReplyPublic, Persona: Guest, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", false}}, State: "the link is a copy's"},
			Why:  "a copy's link replies nothing while copy recipients are off: the switch ends every CC link (ccLinkMayReach), so the reply is the generic 404"},
		{Route: "POST /api/v1/guest/replies#expired", Cap: TicketReplyPublic, Persona: Guest, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", false}}, State: "the link is a copy's"},
			Why:  "a copy's link answers a reply in a Resolved-past-window state with the generic 404 while copy recipients are off: the switch ends the link first"},
		// A copy's link uploads nothing while copy recipients are off: the switch ends every CC
		// link (design §2.2; §2.4 step 2, GuestUploadsFor). Permanent: WP-21 keeps this answer.
		{Route: "POST /api/v1/guest/attachments", Cap: TicketAttach, Persona: Guest, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", false}}, State: "the link is a copy's"},
			Why:  "a copy's link uploads nothing while copy recipients are off: the switch ends every CC link, so the upload is the generic 404"},
		{Route: "POST /api/v1/guest/attachments#expired", Cap: TicketAttach, Persona: Guest, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", false}}, State: "the link is a copy's"},
			Why:  "the #expired variant of the same upload: the switch ends the link before the lifecycle is read"},
		// A copy's link uploads only while ticket_cc_attachments_enabled is on (S8). It does
		// not read guest_attachments_enabled: the guest's own cell is the guest column, and
		// the copy's answer is this Exception. The #expired variant is the same, before the
		// lifecycle is read.
		{Route: "POST /api/v1/guest/attachments", Cap: TicketAttach, Persona: Guest, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", true}, {"ticket_cc_attachments_enabled", false}}, State: "the link is a copy's"},
			Why:  "a copy's link uploads nothing while ticket_cc_attachments_enabled is off, whatever guest_attachments_enabled says (guestUploadsMayReach)"},
		{Route: "POST /api/v1/guest/attachments#expired", Cap: TicketAttach, Persona: Guest, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", true}, {"ticket_cc_attachments_enabled", false}}, State: "the link is a copy's"},
			Why:  "the #expired variant: the copy uploads switch ends the link before the lifecycle is read"},
		// A copy's signed-in upload is governed by the same switch as its link (SF1): while
		// ticket_cc_attachments_enabled is off it is the generic 404, before the lifecycle is
		// read (handleUploadAttachment). The reporter and staff are not copies and are not
		// governed by it; with the switch on the copy's cell stands.
		{Route: "POST /api/v1/tickets/{id}/attachments", Cap: TicketAttach, Persona: CC, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_attachments_enabled", false}}},
			Why:  "a copy's signed-in upload is refused while ticket_cc_attachments_enabled is off, as its link is: the generic 404 (handleUploadAttachment)"},
		{Route: "POST /api/v1/tickets/{id}/attachments#closed", Cap: TicketAttach, Persona: CC, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_attachments_enabled", false}}},
			Why:  "the #closed variant: the switch answers before the lifecycle is read, so a Closed ticket is the generic 404 too"},
		{Route: "POST /api/v1/tickets/{id}/attachments#expired", Cap: TicketAttach, Persona: CC, Answer: "404:not_found",
			When: Condition{Gates: []GateState{{"ticket_cc_attachments_enabled", false}}},
			Why:  "the #expired variant: the switch answers before the lifecycle is read, so a Resolved-past-window ticket is the generic 404 too"},
		{Route: "POST /api/v1/guest/replies", Cap: TicketReplyPublic, Persona: Guest, Answer: "2xx",
			When: Condition{Gates: []GateState{{"guest_submission_enabled", false}, {"guest_cc_enabled", true}, {"ticket_cc_enabled", true}}, State: "the link is a copy's"},
			Why:  "in the third guest position a copy's link replies on an account's ticket, though the guest cells are closed: the copy's reply is the copy's own write (ccLinkMayReach)"},
		{Route: "POST /api/v1/guest/replies#expired", Cap: TicketReplyPublic, Persona: Guest, Answer: "409:reopen_window_closed",
			When: Condition{Gates: []GateState{{"guest_submission_enabled", false}, {"guest_cc_enabled", true}, {"ticket_cc_enabled", true}}, State: "the link is a copy's"},
			Why:  "in the third guest position a copy's link replies on an account's ticket; past the reopen window it is refused as the guest is (lifecycleAllowsReply), though the guest cells are closed"},
		// A copy's own link never follows up: the follow-up is the guest's, and the copy's
		// answer is the generic 404 (handleGuestFollowUp).
		{Route: "POST /api/v1/guest/follow-up", Cap: TicketFollowUp, Persona: Guest, Answer: "404:not_found",
			When: Condition{State: "the link is a copy's"},
			Why:  "a copy's link does not follow up: the guest's generic 404, as for a guest's second follow-up"},
		{Route: "DELETE /api/v1/guest/ccs/{ccId}#other", Cap: TicketCCsRemove, Persona: Guest, Answer: "404:not_found",
			Why: "a guest's link removes only the rows it may (a guest's own link: the rows it added; a copy's: its own row); another row is the generic 404, the same as no row (handleGuestRemoveCC)"},
		{Route: "DELETE /api/v1/tickets/{id}/ccs/{ccId}#other", Cap: TicketCCsRemove, Persona: Requester, Answer: "403:forbidden",
			Why: "a requester removes the rows it added; another row is 403 forbidden (the requester side may see the row, not remove it)"},
		{Route: "DELETE /api/v1/tickets/{id}/ccs/{ccId}#other", Cap: TicketCCsRemove, Persona: CC, Answer: "403:forbidden",
			Why: "a copy removes itself only; another row is 403 forbidden"},
		// S6 (the owner's ruling): in the guest position Off, which is no guest
		// submission and no guest copies, a requester cannot copy at all, on the add or
		// at creation. The refusal is the switch's own words, whatever the address, so
		// the answer says nothing about accounts. The cell stays open for a requester in
		// the other positions, so the refusal is an Exception: a class the door answers
		// in this position only. Staff copy in every position.
		{Route: "POST /api/v1/tickets/{id}/ccs", Cap: TicketCCsAdd, Persona: Requester, When: offPosition, Answer: "403:forbidden",
			Why: "a requester cannot add copies while the guest position is Off: refuseCCsOff, as with the switch off (requesterCopiesOff)"},
		{Route: "POST /api/v1/tickets#cc", Cap: TicketCreateCC, Persona: Requester, When: offPosition, Answer: "403:forbidden",
			Why: "a requester cannot copy at creation while the guest position is Off: refuseCCsOff before anything is read (handleCreateTicket)"},
		{Route: "POST /api/v1/tickets/{id}/ccs#can_reply", Cap: TicketCCsGrantReply, Persona: Requester, Answer: "400:bad_request",
			Why: "the Can reply box is an input refusal, not a permission: a requester who sends it is answered 400 bad_request, as for #phone"},
		// Answered only while copy recipients are on: with the switch off the create is refused
		// first (refuseCCsOff), so the input refusal is not what a caller sees there.
		{Route: "POST /api/v1/tickets#cc_can_reply", Cap: TicketCCsGrantReply, Persona: Requester, Answer: "400:bad_request",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", true}}},
			Why:  "a requester who sends cc_can_reply is refused 400 bad_request, whatever the value"},
		{Route: "POST /api/v1/tickets#cc_can_reply", Cap: TicketCCsGrantReply, Persona: CC, Answer: "400:bad_request",
			When: Condition{Gates: []GateState{{"ticket_cc_enabled", true}}},
			Why:  "a copy who sends cc_can_reply is refused 400 bad_request"},
	},

	// ---- The consent page's routes answer 404 unavailable, with their own code, for
	// every caller while connections are off (the switch, or an allow-list that
	// cannot be read), and not the 403 forbidden of a closed gate: the page is a
	// public one, and its three answers are the ones DESIGN lists.
	eachUnavailable("POST /api/v1/connect/request", MCPConnectRequest),
	eachUnavailable("POST /api/v1/connect/deny", MCPConnectRequest),
	eachUnavailable("POST /api/v1/connect/approve", MCPConnect),
	// ...and approving asks for a fresh proof before the handler reads the switch
	// (RequireRecentAuth is the route's middleware), so a stale session is asked to
	// confirm it is them whether or not connections are on. Only a session of one
	// of the three roles reaches it: RequireRole answers anonymous and guest
	// callers 401 first.
	each(Exception{Route: "POST /api/v1/connect/approve", Cap: MCPConnect, Answer: "403:reauth_required",
		When: Condition{Gates: []GateState{{"mcp_connections_enabled", false}}},
		Why:  "RequireRecentAuth is a middleware of the route and answers a stale session before the handler reads the switch: while connections are off a stale session is asked to confirm it is them, not told unavailable"},
		Requester, CC, Staff, Admin),
	// The two public routes refuse a key or an OAuth client in the handler, after the
	// switch: a public route has no cell that says "a session, not a key".
	machineRefused("POST /api/v1/connect/request"),
	machineRefused("POST /api/v1/connect/deny"),

	// ---- The catalogue: a caller with no session is refused 401 while guest
	// submission is off (requireSignedInOrGuestsEnabled), and a level the caller
	// may not see is the empty answer, 200 (#711), never a refusal.
	each(Exception{Route: "GET /api/v1/categories", Cap: CatalogueCategories, Answer: "401",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", false}}},
		Why:  "requireSignedInOrGuestsEnabled answers a caller with no actor 401 while guest submission is off; a guest has no actor on this route either, so the Guest cell reads the same"},
		Anonymous, Guest),
	each(Exception{Route: "GET /api/v1/categories/{id}/types", Cap: CatalogueTypes, Answer: "401",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", false}}},
		Why:  "requireSignedInOrGuestsEnabled answers a caller with no actor 401 while guest submission is off"},
		Anonymous, Guest),
	each(Exception{Route: "GET /api/v1/categories/{id}/types", Cap: CatalogueTypes, Answer: "2xx",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", true}, {"guests_show_types", false}}},
		Why:  "a level the caller may not see is the empty answer of a category with no children (#711), so a refusal is not a different answer to learn from: 200 and []"},
		Anonymous, Guest),
	each(Exception{Route: "GET /api/v1/categories/{id}/types/{typeId}/items", Cap: CatalogueItems, Answer: "401",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", false}}},
		Why:  "requireSignedInOrGuestsEnabled answers a caller with no actor 401 while guest submission is off"},
		Anonymous, Guest),
	each(Exception{Route: "GET /api/v1/categories/{id}/types/{typeId}/items", Cap: CatalogueItems, Answer: "2xx",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", true}, {"guests_show_items", false}}},
		Why:  "a level the caller may not see is the empty answer (#711): 200 and []"},
		Anonymous, Guest),
	each(Exception{Route: "GET /api/v1/categories/{id}/types/{typeId}/items", Cap: CatalogueItems, Answer: "2xx",
		When: Condition{Gates: []GateState{{"users_show_items", false}}},
		Why:  "a level the caller may not see is the empty answer (#711): 200 and [] (the shipped default for a requester)"},
		Requester, CC),

	// ---- Self-service signup is off by default, and answers with its own code.
	each(Exception{Route: "POST /api/v1/auth/signup", Cap: AuthSignUp, Answer: "403:signup_disabled",
		When: Condition{Gates: []GateState{{"self_signup_enabled", false}}},
		Why:  "handleSignup answers 403 with its own code, signup_disabled, while self_signup_enabled is off: not the forbidden of a closed gate (handler_signup.go)"},
		Anonymous, Guest, Requester, CC, Staff, Admin),

	// ---- A key revokes itself and nothing else.
	[]Exception{
		{Route: "DELETE /api/v1/admin/api-keys/{id}#other_key", Cap: AdminCredentialsSession, Persona: Admin, Machine: true, Answer: "404:not_found",
			When: Condition{State: "the key is another's"},
			Why:  "a machine credential may revoke only its own key: for any other id handleDeleteAPIKey answers 404 not_found, so that the answer does not say which ids exist (the cell says session-only: a session may revoke any key)"},
	},

	// ---- Staff keys.
	[]Exception{
		{Route: "POST /api/v1/me/api-keys", Cap: AccountAPIKeysCreate, Persona: Staff, Answer: "403:api_keys_not_allowed",
			When: Condition{Gates: []GateState{{"staff_can_create_api_keys", false}}},
			Why:  "handleCreateMyAPIKey refuses a staff member while the setting is off with its own code, api_keys_not_allowed, not forbidden (handler_me_apikeys.go)"},
	},
)

// each is e spelt out once for each persona named.
func each(e Exception, ps ...Persona) []Exception {
	out := make([]Exception, 0, len(ps))
	for _, p := range ps {
		e.Persona = p
		out = append(out, e)
	}
	return out
}

// each404 is the guest routes' closed gate: 404 not_found for every caller.
func each404(route string, c Cap, gate string) []Exception {
	return []Exception{{Route: route, Cap: c, Persona: EveryPersona, Answer: "404:not_found",
		When: Condition{Gates: []GateState{{gate, false}}},
		Why:  "every /guest route answers 404 not_found while its gate is closed, whatever the caller and whatever the token, so that a closed instance advertises nothing (#424)"}}
}

// eachUnavailable is the consent page's closed gate: 404 unavailable for every caller.
func eachUnavailable(route string, c Cap) []Exception {
	return []Exception{{Route: route, Cap: c, Persona: EveryPersona, Answer: "404:unavailable",
		When: Condition{Gates: []GateState{{"mcp_connections_enabled", false}}},
		Why:  "the consent page's routes answer 404 unavailable while mcp_connections_enabled is off (or the redirect allow-list cannot be read), for every caller and before anything else is looked at, so a closed instance tells nobody what it holds (handler_connect.go connectOpen)"}}
}

// machineRefused is a key's or an OAuth client's answer on a consent route that is public
// in the router's terms: 403 session_required, once connections are on.
func machineRefused(route string) []Exception {
	return each(Exception{Route: route, Cap: MCPConnectRequest, Machine: true, Answer: "403:session_required",
		When: Condition{Gates: []GateState{{"mcp_connections_enabled", true}}},
		Why:  "the route reads no credential, so the router lets a key through; the handler refuses a key or an OAuth client, whose connection would not be a person's (handler_connect.go connectOpen), and the cell of a public route cannot say so"},
		Requester, Staff, Admin)
}

func concat(lists ...[]Exception) []Exception {
	var out []Exception
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}
