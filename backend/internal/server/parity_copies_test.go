package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The copy recipients of the parity matrix (DESIGN §5, WP-13). Four callers are
// copies: cc (a signed-in account copied on the requester's ticket, tier 1), cc_link
// and cc_link_ro (a copy's own link to that ticket, tier 1 and tier 3), and staff@cc
// (the out-of-scope staff member copied on tkOut by staff, tier 2). The fixture
// holds one row for each, plus the rows the canaries need. A row is written through
// the store, as the copy tests of the server package write them: the add door's
// budgets are not what the matrix is testing.

const (
	// canaryCCAddress is the address of the read-only copy (tier 3, staff-added). The
	// requester reads it on the ticket it copied; a signed-in copy and a link to a
	// different copy never do.
	canaryCCAddress = "canary-cc-other@example.test"
	// canaryCCAccount is the display name of the linked account that holds a copy row on
	// the in-scope ticket. Only staff and administrators are told which account a copy
	// is, and its state.
	canaryCCAccount = "Canary CC Holder"
	// parityHolderEmail is the address of canaryCCAccount's account: a copy the ticket
	// routes add by its account, which is linked to it.
	parityHolderEmail = "parity-cc-holder@test.local"
)

// parityCopies is the copy rows of the fixture, and the accounts they name.
type parityCopies struct {
	account     user.User // cc: a signed-in account, copied on tkIn by the requester (tier 1)
	holder      user.User // the account of canaryCCAccount, copied on tkIn by the requester
	ccRow       uuid.UUID // cc's own row on tkIn
	holdRow     uuid.UUID // the holder's row on tkIn
	linkRow     uuid.UUID // cc_link's row on tkIn: email-only, added by the requester (tier 1)
	roRow       uuid.UUID // cc_link_ro's row on tkIn: email-only, added by staff (tier 3)
	staff       user.User // staff@cc: a second staff account in no group, so out of scope (the seeded staff is not a copy)
	staffOn     uuid.UUID // staff@cc's row on tkOut: that account, added by staff (tier 2)
	outRow      uuid.UUID // another email-only row on tkOut, added by staff
	ccClosed    uuid.UUID // cc's row on tkClosed (tier 1, by the requester)
	link        string    // cc's own link on ccRow, revoked as a conversion leaves it: the body of POST /me/cc-link
	staffClosed uuid.UUID // staff@cc's row on tkOutClosed (tier 2, by staff)
}

// parityAddCopies writes the copy rows and the internal note of tkOut that the
// copy callers are judged by. It runs once, on the harness transaction, before any
// row runs.
func parityAddCopies(t *testing.T, h *harness, fx *parityFixture) {
	t.Helper()
	ctx := context.Background()
	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}

	account := func(email, name string, role user.Role) user.User {
		u, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: email, DisplayName: name, Role: role, Password: "password"})
		require.NoError(t, err)
		return u
	}
	insert := func(tk uuid.UUID, email string, uid uuid.NullUUID, addedBy string, canReply, staffGrant bool) uuid.UUID {
		id := uuid.New()
		_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
			ID: id, TicketID: tk, Email: email, UserID: uid, AddedBy: addedBy,
			CanReply: canReply, StaffGrant: staffGrant,
		})
		require.NoError(t, err)
		return id
	}

	c := &fx.cc
	c.account = account("parity-cc@test.local", "Parity CC", user.RoleUser)
	c.holder = account(parityHolderEmail, canaryCCAccount, user.RoleUser)
	c.ccRow = insert(fx.tkIn, c.account.Email, uuid.NullUUID{UUID: c.account.ID, Valid: true}, "requester", true, false)
	// cc's link, minted and then revoked as a conversion revokes it: POST /me/cc-link trades
	// it for tkIn (WP-19). Only cc holds a link that opens a ticket for its caller.
	raw, hashed, terr := auth.GenerateToken()
	require.NoError(t, terr)
	require.NoError(t, h.ticketStore.CreateCCGuestToken(ctx, uuid.New(), fx.tkIn, c.ccRow, hashed, time.Now().Add(ticket.GuestTokenTTL)))
	require.NoError(t, h.ticketStore.RevokeCCTokens(ctx, c.ccRow))
	c.link = raw
	// cc is copied on the Closed ticket too, so that its #closed, reopen and follow-up rows
	// meet a ticket it is a copy of (a copy not on the ticket is a stranger, whose 404 says
	// nothing about a copy's rules).
	c.ccClosed = insert(fx.tkClosed, c.account.Email, uuid.NullUUID{UUID: c.account.ID, Valid: true}, "requester", true, false)
	c.holdRow = insert(fx.tkIn, c.holder.Email, uuid.NullUUID{UUID: c.holder.ID, Valid: true}, "requester", true, false)
	c.linkRow = insert(fx.tkIn, "parity-cc-link@example.test", uuid.NullUUID{}, "requester", true, false)
	c.roRow = insert(fx.tkIn, canaryCCAddress, uuid.NullUUID{}, "staff", false, true)
	c.staff = account("parity-cc-staff@test.local", "Parity CC Staff", user.RoleStaff)
	c.staffOn = insert(fx.tkOut, c.staff.Email, uuid.NullUUID{UUID: c.staff.ID, Valid: true}, "staff", true, true)
	c.outRow = insert(fx.tkOut, "parity-out-copy@example.test", uuid.NullUUID{}, "staff", false, true)

	// tkOut carries an internal note, which only the staff member copied there, at
	// tier 2, may read (the canary the copies are judged by).
	_, err := h.ticketSvc.AddReply(ctx, fx.tkOut, canaryNote, ticket.TextFormatPlain, true, false, "", staff, 0, uuid.Nil)
	require.NoError(t, err)
}

// copyLinkCred mints a copy's own link on tkIn and returns what puts it on a request.
func (e *parityEnv) copyLinkCred(c parityCaller) func(*http.Request) {
	raw, hashed, err := auth.GenerateToken()
	require.NoError(e.t, err)
	row := map[string]uuid.UUID{"cc_link": e.fx.cc.linkRow, "cc_link_ro": e.fx.cc.roRow}[c.ID]
	require.NoError(e.t, e.h.ticketStore.CreateCCGuestToken(context.Background(), uuid.New(), e.fx.tkIn, row, hashed, time.Now().Add(ticket.GuestTokenTTL)))
	return func(r *http.Request) { r.Header.Set("Authorization", "Guest "+raw) }
}

// parityTicketRoute is whether a route is one of /tickets/{id}: the keys a copy is
// read on by its row (the object-checked keys of the ticket).
func parityTicketRoute(route string) bool {
	return strings.Contains(route, "/tickets/{id}")
}

// PersonaFor is the column of the capability table a caller is read as on a key, in
// the run named (DESIGN §5). A signed-in copy is a CC on the ticket it is copied on
// and a requester everywhere else. staff@cc is a CC on the out-of-scope ticket only
// where scope is enforced, copy recipients are on and the guest position is not
// Off (cc_scope_on), and staff everywhere else. A link is a guest whatever it is a copy of. Every other caller
// is its own column.
func (c parityCaller) PersonaFor(key, profile string) capability.Persona {
	route, _ := capability.SplitKey(key)
	switch c.ID {
	case "cc":
		if parityTicketRoute(route) {
			return capability.CC
		}
		return capability.Requester
	case "staff@cc":
		if parityTicketRoute(route) && capability.GateOpen(profile, "ticket_scope_enforced", capability.Staff) &&
			capability.GateOpen(profile, "ticket_cc_enabled", capability.Staff) &&
			(capability.GateOpen(profile, "guest_cc_enabled", capability.Guest) ||
				capability.GateOpen(profile, "guest_submission_enabled", capability.Guest)) {
			return capability.CC
		}
		return capability.Staff
	}
	return c.Persona
}

// copyRowFor is the copy row a caller names in {ccId}: its own row, when the route is
// its own (remove me), and another row of the same ticket for the variant #other.
func copyRowFor(c parityCaller, fx *parityFixture, variant string) uuid.UUID {
	own, other := fx.cc.linkRow, fx.cc.roRow
	if c.Out {
		// A caller sent the out-of-scope ticket names a row of that ticket.
		own, other = fx.cc.outRow, fx.cc.staffOn
	}
	switch c.ID {
	case "cc":
		own, other = fx.cc.ccRow, fx.cc.roRow
	case "cc_link":
		own, other = fx.cc.linkRow, fx.cc.roRow
	case "cc_link_ro":
		own, other = fx.cc.roRow, fx.cc.linkRow
	case "staff@cc":
		own, other = fx.cc.staffOn, fx.cc.outRow
	}
	if variant == "other" {
		return other
	}
	return own
}

// parityCopyBodies is the body of each copy key the matrix sends. A key that is not
// here is sent with no body. The ticket routes add an account's address: an account
// needs no position (an address with no account needs the guest one), so the answer
// is the same in every copy profile.
var parityCopyBodies = map[string]func(fx *parityFixture) parityBody{
	"POST /api/v1/tickets/{id}/ccs": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"emails": []string{parityHolderEmail}}}
	},
	"POST /api/v1/tickets/{id}/ccs#can_reply": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"emails": []string{parityHolderEmail}, "can_reply": true}}
	},
	"POST /api/v1/guest/ccs": func(fx *parityFixture) parityBody {
		return parityBody{Body: map[string]any{"emails": []string{"parity-guest-copy@example.test"}}}
	},
	"POST /api/v1/tickets#cc": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"cc": []string{parityHolderEmail}})}
	},
	"POST /api/v1/tickets#cc_can_reply": func(fx *parityFixture) parityBody {
		return parityBody{Body: parityNewTicketBody(fx, map[string]any{"cc": []string{parityHolderEmail}, "cc_can_reply": true})}
	},
}

// parityCopyOutOfReach is whether a copy is sent a ticket it cannot open, in the run
// named. A signed-in copy is out of its ticket while copy recipients are off. A link
// is out while copy recipients are off, and while its position admits no link (a
// guest position of off: neither guest submission nor copy-only). staff@cc is out
// only where scope is enforced and copies are off: with copies on it is a copy of
// the ticket, and with scope off it is staff.
func parityCopyOutOfReach(c parityCaller, profile string) bool {
	if c.ID == "staff@cc" {
		return capability.GateOpen(profile, "ticket_scope_enforced", capability.Staff) &&
			!capability.GateOpen(profile, "ticket_cc_enabled", capability.Staff)
	}
	if !capability.GateOpen(profile, "ticket_cc_enabled", capability.Requester) {
		return true
	}
	if c.Persona == capability.Guest {
		return !capability.GateOpen(profile, "guest_submission_enabled", capability.Guest) &&
			!capability.GateOpen(profile, "guest_cc_enabled", capability.Guest)
	}
	return false
}

// parityCopyOnOutClosed copies staff@cc on the out-of-scope Closed ticket (tier 2, by staff):
// its #closed, reopen and follow-up rows are sent there (parityTicket), and must meet a ticket
// it is a copy of. tkOutClosed is made with the extras, after parityAddCopies.
func parityCopyOnOutClosed(t *testing.T, h *harness, fx *parityFixture) {
	t.Helper()
	id := uuid.New()
	_, err := h.ticketStore.InsertCC(context.Background(), ticketstore.CC{
		ID: id, TicketID: fx.parityExtras.tkOutClosed, Email: fx.cc.staff.Email,
		UserID: uuid.NullUUID{UUID: fx.cc.staff.ID, Valid: true}, AddedBy: "staff",
		CanReply: true, StaffGrant: true,
	})
	require.NoError(t, err)
	fx.cc.staffClosed = id
}
