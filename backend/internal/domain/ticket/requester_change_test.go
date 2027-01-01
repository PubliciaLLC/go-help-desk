package ticket_test

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The requester change (#857) runs over the in-memory doubles and the harness of
// service_reply_test.go. A ticket is seeded on one shape of requester, changed
// to another, and the fields, the guest links, the copies and the audit trail
// are read back.

// guestLinks counts the guest's own links on a ticket: the rows with no copy.
func guestLinks(f *fakeStore, ticketID uuid.UUID) int {
	n := 0
	for _, row := range f.guestTokens {
		if row.ticketID == ticketID && !row.ccID.Valid {
			n++
		}
	}
	return n
}

// seedRequesterTicket plants a ticket on the given requester in the given
// status. statusID is what the ticket sits in; Resolved and Closed carry their
// timestamps, as the real rows do.
func seedRequesterTicket(h *harness, req ticket.Requester, statusID uuid.UUID) ticket.Ticket {
	now := time.Now().Add(-time.Hour)
	t := ticket.Ticket{
		DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: "HD-000900", Subject: "Printer offline",
		Priority: ticket.PriorityMedium, StatusID: statusID,
		ReporterUserID: req.UserID, GuestEmail: req.GuestEmail,
		GuestName: req.GuestName, GuestPhone: req.GuestPhone,
		CreatedAt: now, UpdatedAt: now,
	}
	if statusID == h.resolvedStatus.ID {
		at := now
		t.ResolvedAt = &at
	}
	if statusID == h.closedStatus.ID {
		at := now
		t.ClosedAt = &at
	}
	h.store.seed(t)
	return t
}

func accountReq(id uuid.UUID) ticket.Requester { return ticket.Requester{UserID: &id} }

func guestReq(email, name, phone string) ticket.Requester {
	return ticket.Requester{GuestEmail: ptrStr(email), GuestName: name, GuestPhone: phone}
}

func ptrStr(s string) *string { return &s }

func changerActor() ticket.Actor {
	id := uuid.New()
	return ticket.Actor{UserID: &id, Role: user.RoleStaff}
}

func TestChangeRequester_Directions(t *testing.T) {
	cases := []struct {
		name string
		from ticket.Requester
		to   ticket.Requester
	}{
		{"account to account", accountReq(uuid.New()), accountReq(uuid.New())},
		{"guest to account", guestReq("old@example.test", "Old Name", "+1 555 0100"), accountReq(uuid.New())},
		{"account to guest", accountReq(uuid.New()), guestReq("new@example.test", "New Name", "")},
		{"guest to guest", guestReq("old@example.test", "Old", ""), guestReq("new@example.test", "New", "+44 20 0000")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			seeded := seedRequesterTicket(h, tc.from, h.newStatus.ID)

			got, err := h.svc.ChangeRequester(context.Background(), seeded.ID, tc.to, changerActor(), false)
			require.NoError(t, err)

			wantAccount := tc.to.UserID != nil
			if wantAccount {
				require.NotNil(t, got.ReporterUserID)
				require.Equal(t, *tc.to.UserID, *got.ReporterUserID)
				require.Nil(t, got.GuestEmail, "an account target clears the guest address")
				require.Empty(t, got.GuestName)
				require.Empty(t, got.GuestPhone)
			} else {
				require.Nil(t, got.ReporterUserID, "a guest target clears the account")
				require.NotNil(t, got.GuestEmail)
				require.Equal(t, *tc.to.GuestEmail, *got.GuestEmail)
				require.Equal(t, tc.to.GuestName, got.GuestName)
				require.Equal(t, tc.to.GuestPhone, got.GuestPhone)
			}

			stored, err := h.store.GetByID(context.Background(), seeded.ID)
			require.NoError(t, err)
			require.Equal(t, got.ReporterUserID, stored.ReporterUserID, "the stored row matches the answer")
			require.Equal(t, got.GuestEmail, stored.GuestEmail)
		})
	}
}

func TestChangeRequester_SameRequesterWritesNothing(t *testing.T) {
	cases := []struct {
		name string
		req  ticket.Requester
	}{
		{"same account", accountReq(uuid.New())},
		{"same guest", guestReq("ann@example.test", "Ann", "+1 555 0100")},
		{"same guest, address in other case", guestReq("Ann@Example.TEST", "Ann", "+1 555 0100")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			from := tc.req
			if from.GuestEmail != nil {
				// The stored address is lower case; the request may differ in case.
				lower := strings.ToLower(*from.GuestEmail)
				from.GuestEmail = &lower
			}
			seeded := seedRequesterTicket(h, from, h.newStatus.ID)
			audits := len(h.auditStore.entries)

			_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, tc.req, changerActor(), false)
			require.NoError(t, err)
			require.Equal(t, 0, h.store.requesterWrites, "a repeat is not a write")
			require.Len(t, h.auditStore.entries, audits, "a repeat is not audited")
		})
	}
}

// A new name or phone for the same address is a change of who the ticket is
// for, but the guest's address is the same, so the links it was sent stay.
func TestChangeRequester_GuestNameOnlyKeepsLinks(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seeded := seedRequesterTicket(h, guestReq("ann@example.test", "Ann", ""), h.newStatus.ID)
	require.NoError(t, h.store.CreateGuestToken(ctx, uuid.New(), seeded.ID, "link", time.Now().Add(time.Hour)))

	got, err := h.svc.ChangeRequester(ctx, seeded.ID, guestReq("ann@example.test", "Ann Lee", "+1 555 0100"), changerActor(), false)
	require.NoError(t, err)
	require.Equal(t, "Ann Lee", got.GuestName)
	require.Equal(t, 1, h.store.requesterWrites, "the name change is a write")
	require.Equal(t, 1, guestLinks(h.store, seeded.ID), "the same address keeps its links")
}

// A different address revokes the old guest's links. The one case that matters
// most is a Closed ticket, where the link would otherwise be read until it
// expires.
func TestChangeRequester_NewAddressDeletesGuestLinks(t *testing.T) {
	cases := []struct {
		name   string
		status func(h *harness) uuid.UUID
	}{
		{"open ticket", func(h *harness) uuid.UUID { return h.newStatus.ID }},
		{"closed ticket", func(h *harness) uuid.UUID { return h.closedStatus.ID }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			seeded := seedRequesterTicket(h, guestReq("old@example.test", "Old", ""), tc.status(h))
			require.NoError(t, h.store.CreateGuestToken(ctx, uuid.New(), seeded.ID, "old-link", time.Now().Add(time.Hour)))

			_, err := h.svc.ChangeRequester(ctx, seeded.ID, guestReq("new@example.test", "New", ""), changerActor(), false)
			require.NoError(t, err)
			require.Equal(t, 0, guestLinks(h.store, seeded.ID), "the old address's links are revoked")
		})
	}
}

// Moving a guest ticket to an account revokes the guest's links too.
func TestChangeRequester_GuestToAccountDeletesGuestLinks(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seeded := seedRequesterTicket(h, guestReq("old@example.test", "Old", ""), h.newStatus.ID)
	require.NoError(t, h.store.CreateGuestToken(ctx, uuid.New(), seeded.ID, "old-link", time.Now().Add(time.Hour)))

	_, err := h.svc.ChangeRequester(ctx, seeded.ID, accountReq(uuid.New()), changerActor(), false)
	require.NoError(t, err)
	require.Equal(t, 0, guestLinks(h.store, seeded.ID))
}

// Any status: the change changes no status, sets no timestamp and writes no
// history. A Closed ticket is not refused, and a Resolved one is not reopened.
func TestChangeRequester_AnyStatus(t *testing.T) {
	cases := []struct {
		name   string
		status func(h *harness) ticket.Status
	}{
		{"new", func(h *harness) ticket.Status { return h.newStatus }},
		{"custom status", func(h *harness) ticket.Status { return h.inProgressStatus }},
		{"resolved", func(h *harness) ticket.Status { return h.resolvedStatus }},
		{"closed", func(h *harness) ticket.Status { return h.closedStatus }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			st := tc.status(h)
			seeded := seedRequesterTicket(h, accountReq(uuid.New()), st.ID)

			got, err := h.svc.ChangeRequester(context.Background(), seeded.ID, accountReq(uuid.New()), changerActor(), false)
			require.NoError(t, err, "no status refuses the change")
			require.Equal(t, st.ID, got.StatusID)
			require.Equal(t, seeded.ResolvedAt, got.ResolvedAt)
			require.Equal(t, seeded.ClosedAt, got.ClosedAt)
			require.Equal(t, 0, h.store.historyCreates, "no status history")
			require.Zero(t, got.ReopenCount, "nothing is reopened")
		})
	}
}

// Only staff and administrators may change a requester. The requester, a copy
// (whatever its role) and a guest are refused, and nothing is written.
func TestChangeRequester_RefusesRequesterSide(t *testing.T) {
	cases := []struct {
		name  string
		actor func(reporter uuid.UUID, cc uuid.UUID) ticket.Actor
	}{
		{"the requester", func(reporter, _ uuid.UUID) ticket.Actor {
			return ticket.Actor{UserID: &reporter, Role: user.RoleUser}
		}},
		{"a copy recipient", func(reporter, cc uuid.UUID) ticket.Actor {
			return ticket.Actor{UserID: &reporter, Role: user.RoleUser, CCID: &cc}
		}},
		{"a staff member acting as a copy", func(staff, cc uuid.UUID) ticket.Actor {
			return ticket.Actor{UserID: &staff, Role: user.RoleStaff, CCID: &cc}
		}},
		{"a guest", func(_, cc uuid.UUID) ticket.Actor {
			return ticket.GuestActor(uuid.Nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			reporter := uuid.New()
			seeded := seedRequesterTicket(h, accountReq(reporter), h.newStatus.ID)

			_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, accountReq(uuid.New()), tc.actor(reporter, uuid.New()), false)
			require.ErrorIs(t, err, ticket.ErrForbidden)
			require.Equal(t, 0, h.store.requesterWrites)
			require.Empty(t, h.auditStore.entries)
		})
	}
}

// An account that may not be a requester (deleted, disabled, a service
// account) is refused as at create, and nothing is written.
func TestChangeRequester_RefusesIneligibleAccount(t *testing.T) {
	h := newHarness(t)
	target := uuid.New()
	h.store.notRequesters = map[uuid.UUID]bool{target: true}
	seeded := seedRequesterTicket(h, guestReq("old@example.test", "Old", ""), h.newStatus.ID)

	_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, accountReq(target), changerActor(), false)
	require.ErrorIs(t, err, ticket.ErrValidation)
	require.Equal(t, 0, h.store.requesterWrites)
	require.Empty(t, h.auditStore.entries)
}

// The shape is checked before anything is written, with the same wording a
// caller would see for each defect.
func TestChangeRequester_ValidatesShape(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name string
		to   ticket.Requester
	}{
		{"neither an account nor a guest", ticket.Requester{}},
		{"both an account and a guest", ticket.Requester{UserID: &id, GuestEmail: ptrStr("a@example.test"), GuestName: "A"}},
		{"a guest address with no name", ticket.Requester{GuestEmail: ptrStr("a@example.test")}},
		{"a guest name that is only spaces", ticket.Requester{GuestEmail: ptrStr("a@example.test"), GuestName: "   "}},
		{"a guest address that is not one", ticket.Requester{GuestEmail: ptrStr("not an address"), GuestName: "A"}},
		{"a NUL in the guest name", ticket.Requester{GuestEmail: ptrStr("a@example.test"), GuestName: "A\x00B"}},
		{"a NUL in the guest phone", ticket.Requester{GuestEmail: ptrStr("a@example.test"), GuestName: "A", GuestPhone: "+1\x00"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			seeded := seedRequesterTicket(h, accountReq(uuid.New()), h.newStatus.ID)

			_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, tc.to, changerActor(), false)
			require.ErrorIs(t, err, ticket.ErrValidation)
			require.Equal(t, 0, h.store.requesterWrites)
			require.Empty(t, h.auditStore.entries)
		})
	}
}

// The guest address is stored as user.ValidateEmail returns it, whoever called.
func TestChangeRequester_StoresTheNormalisedAddress(t *testing.T) {
	h := newHarness(t)
	seeded := seedRequesterTicket(h, accountReq(uuid.New()), h.newStatus.ID)

	got, err := h.svc.ChangeRequester(context.Background(), seeded.ID,
		guestReq("  Ann.Lee@Example.TEST ", "Ann Lee", ""), changerActor(), false)
	require.NoError(t, err)
	require.NotNil(t, got.GuestEmail)
	require.Equal(t, "ann.lee@example.test", *got.GuestEmail)
}

// A copy that is now the requester is removed, in the same transaction, after
// the change's own entry. Matched by account id, and by address for a row that
// is an address only; case is ignored and an unrelated copy stays.
func TestChangeRequester_RemovesCopyThatIsTheNewRequester(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	target := uuid.New()
	h.svc.SetUserEmailLookup(func(_ context.Context, id uuid.UUID) (string, error) {
		require.Equal(t, target, id)
		return "bo@example.test", nil
	})
	seeded := seedRequesterTicket(h, accountReq(uuid.New()), h.newStatus.ID)

	byID := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "bo.work@example.test",
		UserID: uuid.NullUUID{UUID: target, Valid: true}, AddedBy: "staff"}
	byAddress := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "BO@Example.TEST", AddedBy: "requester"}
	unrelated := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "cc@example.test", AddedBy: "requester"}
	h.store.ccs[seeded.ID] = []ticket.CCRecord{byID, byAddress, unrelated}

	_, err := h.svc.ChangeRequester(ctx, seeded.ID, accountReq(target), changerActor(), false)
	require.NoError(t, err)

	left, err := h.store.ListCCs(ctx, seeded.ID)
	require.NoError(t, err)
	require.Len(t, left, 1, "the two copies of the new requester are gone")
	require.Equal(t, unrelated.ID, left[0].ID)

	var actions []string
	for _, e := range h.auditStore.entries {
		actions = append(actions, e.Action)
	}
	require.Equal(t, []string{"requester_changed", "cc_removed", "cc_removed"}, actions,
		"the change's entry comes first, then one entry per removed copy")
	last := h.auditStore.entries[2]
	require.Equal(t, map[string]any{"cc_removed_by": "staff"}, last.After)
}

// The audit entry names the requester by id and by kind only. No address and
// no name is ever in it.
func TestChangeRequester_AuditCarriesIdsOnly(t *testing.T) {
	cases := []struct {
		name string
		from ticket.Requester
		to   ticket.Requester
		want [2]string // requester_kind before and after
	}{
		{"account to guest", accountReq(uuid.New()), guestReq("secret.person@example.test", "Secret Person", "+1 555 0199"), [2]string{"account", "guest"}},
		{"guest to guest", guestReq("old.person@example.test", "Old Person", ""), guestReq("new.person@example.test", "New Person", ""), [2]string{"guest", "guest"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			seeded := seedRequesterTicket(h, tc.from, h.newStatus.ID)

			_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, tc.to, changerActor(), false)
			require.NoError(t, err)
			require.Len(t, h.auditStore.entries, 1)
			e := h.auditStore.entries[0]
			require.Equal(t, "requester_changed", e.Action)
			require.Equal(t, []string{"reporter_user_id", "requester_kind"}, sortedKeys(e.Before))
			require.Equal(t, []string{"notified", "reporter_user_id", "requester_kind"}, sortedKeys(e.After))
			require.Equal(t, tc.want[0], e.Before["requester_kind"])
			require.Equal(t, tc.want[1], e.After["requester_kind"])
			for _, m := range []map[string]any{e.Before, e.After} {
				for k, v := range m {
					if s, ok := v.(string); ok {
						require.NotContains(t, s, "@", "an address is never audited (%s)", k)
						require.NotContains(t, s, "Person", "a name is never audited (%s)", k)
					}
				}
			}
		})
	}
}

// A change raises no event: no kind is announced and nothing is mailed.
func TestChangeRequester_RaisesNoEvent(t *testing.T) {
	h := newHarness(t)
	seeded := seedRequesterTicket(h, accountReq(uuid.New()), h.newStatus.ID)

	_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, guestReq("new@example.test", "New", ""), changerActor(), false)
	require.NoError(t, err)
	require.Empty(t, h.dispatcher.types(), "no event is raised for a requester change")
}

// The audit entry and the row are one transaction: an audit write that fails
// leaves the requester as it was.
func TestChangeRequester_OneTransaction(t *testing.T) {
	h := newHarness(t)
	original := uuid.New()
	seeded := seedRequesterTicket(h, accountReq(original), h.newStatus.ID)
	h.auditStore.failOnCall = 1

	_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, accountReq(uuid.New()), changerActor(), false)
	require.Error(t, err)

	stored, err := h.store.GetByID(context.Background(), seeded.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.ReporterUserID)
	require.Equal(t, original, *stored.ReporterUserID, "the failed audit write rolled the change back")
	require.Empty(t, h.auditStore.entries)
	require.Equal(t, 1, h.atomic.rollbacks)
}

// sortedKeys is the keys of m, sorted, for comparing an audit map's shape.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// A copy that a concurrent merge already removed is the outcome the change
// wants, not a failure: the change goes on, and no entry is written for a row
// this change did not delete.
func TestChangeRequester_CopyAlreadyGoneIsNotAnError(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	target := uuid.New()
	seeded := seedRequesterTicket(h, accountReq(uuid.New()), h.newStatus.ID)

	gone := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "gone@example.test",
		UserID: uuid.NullUUID{UUID: target, Valid: true}, AddedBy: "requester"}
	other := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "cc@example.test", AddedBy: "requester"}
	h.store.ccs[seeded.ID] = []ticket.CCRecord{gone, other}
	h.store.vanishedCCs = map[uuid.UUID]bool{gone.ID: true}

	got, err := h.svc.ChangeRequester(ctx, seeded.ID, accountReq(target), changerActor(), false)
	require.NoError(t, err, "a copy already gone must not roll the change back")
	require.NotNil(t, got.ReporterUserID)
	require.Equal(t, target, *got.ReporterUserID)

	stored, err := h.store.GetByID(ctx, seeded.ID)
	require.NoError(t, err)
	require.Equal(t, target, *stored.ReporterUserID, "the requester is changed")

	var actions []string
	for _, e := range h.auditStore.entries {
		actions = append(actions, e.Action)
	}
	require.Equal(t, []string{"requester_changed"}, actions, "no entry for a row this change did not delete")
}

// A guest target's address matches an email-only copy, and that copy goes.
func TestChangeRequester_GuestAddressRemovesMatchingEmailOnlyCopy(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seeded := seedRequesterTicket(h, accountReq(uuid.New()), h.newStatus.ID)
	match := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "BO@example.test", AddedBy: "requester"}
	keep := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "cc@example.test", AddedBy: "requester"}
	h.store.ccs[seeded.ID] = []ticket.CCRecord{match, keep}

	_, err := h.svc.ChangeRequester(ctx, seeded.ID, guestReq("bo@example.test", "Bo", ""), changerActor(), false)
	require.NoError(t, err)

	left, err := h.store.ListCCs(ctx, seeded.ID)
	require.NoError(t, err)
	require.Len(t, left, 1)
	require.Equal(t, keep.ID, left[0].ID)
	require.Equal(t, "cc_removed", h.auditStore.entries[1].Action)
}

// When a step after the requester row is written fails, the whole change is
// undone: the requester, the guest links and the copies are as they were, and
// nothing is audited.
func TestChangeRequester_LaterFailureRollsEverythingBack(t *testing.T) {
	cases := []struct {
		name   string
		inject func(h *harness)
		notify bool
	}{
		{"the copy's audit write fails", func(h *harness) { h.auditStore.failOnCall = 2 }, false},
		{"the copy's deletion fails", func(h *harness) { h.store.errDeleteCC = errStoreDown }, false},
		{"the copy's deletion fails, ticked", func(h *harness) { h.store.errDeleteCC = errStoreDown }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			target := uuid.New()
			h.svc.SetUserEmailLookup(func(context.Context, uuid.UUID) (string, error) { return "bo@example.test", nil })
			seeded := seedRequesterTicket(h, guestReq("old@example.test", "Old", ""), h.newStatus.ID)
			require.NoError(t, h.store.CreateGuestToken(ctx, uuid.New(), seeded.ID, "old-link", time.Now().Add(time.Hour)))
			byID := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "x@example.test",
				UserID: uuid.NullUUID{UUID: target, Valid: true}, AddedBy: "requester"}
			byAddress := ticket.CCRecord{ID: uuid.New(), TicketID: seeded.ID, Email: "bo@example.test", AddedBy: "requester"}
			h.store.ccs[seeded.ID] = []ticket.CCRecord{byID, byAddress}
			tc.inject(h)

			_, err := h.svc.ChangeRequester(ctx, seeded.ID, accountReq(target), changerActor(), tc.notify)
			require.Error(t, err)
			require.Empty(t, h.dispatcher.types(), "a rolled back change queues no mail")

			stored, err := h.store.GetByID(ctx, seeded.ID)
			require.NoError(t, err)
			require.Nil(t, stored.ReporterUserID, "the requester is still the guest")
			require.NotNil(t, stored.GuestEmail)
			require.Equal(t, "old@example.test", *stored.GuestEmail)
			require.Equal(t, 0, h.store.requesterWrites, "the requester write is undone")
			require.Equal(t, 1, guestLinks(h.store, seeded.ID), "the guest's link is still there")
			cs, err := h.store.ListCCs(ctx, seeded.ID)
			require.NoError(t, err)
			require.Len(t, cs, 2, "no copy was removed")
			require.Empty(t, h.auditStore.entries)
			require.Equal(t, 1, h.atomic.rollbacks)
		})
	}
}

// Ticking the box queues one mail, to the new requester, in the change's own
// transaction. The old requester's address is never the recipient, and a guest
// recipient is given a link when the mail is sent.
func TestChangeRequester_NotifyRaisesOneEventToTheNewRequester(t *testing.T) {
	cases := []struct {
		name      string
		from      ticket.Requester
		to        ticket.Requester
		recipient string
		guestLink bool
	}{
		{"guest to account", guestReq("old@example.test", "Old", ""), accountReq(uuid.New()), "bo@example.test", false},
		{"account to guest", accountReq(uuid.New()), guestReq("new@example.test", "New", ""), "new@example.test", true},
		{"guest to guest", guestReq("old@example.test", "Old", ""), guestReq("new@example.test", "New", ""), "new@example.test", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.svc.SetUserEmailLookup(func(context.Context, uuid.UUID) (string, error) { return "bo@example.test", nil })
			seeded := seedRequesterTicket(h, tc.from, h.newStatus.ID)

			_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, tc.to, changerActor(), true)
			require.NoError(t, err)
			require.Len(t, h.dispatcher.events, 1, "one mail, and no other event")
			ev := h.dispatcher.events[0]
			require.Equal(t, []notification.EventType{notification.EventTicketRequesterChanged}, ev.Kinds)
			require.Equal(t, tc.recipient, ev.Recipient)
			require.Equal(t, tc.guestLink, ev.GuestLink)
			require.Equal(t, "HD-000900", ev.TrackingNumber)
			require.NotEqual(t, "old@example.test", ev.Recipient, "the old requester is never mailed")
		})
	}
}

// A change that has no new person to tell raises nothing, and audits notified as
// false: the same requester, a name or phone corrected for the same address,
// and an actor who made the change to themselves.
func TestChangeRequester_NotifyMailsNobody(t *testing.T) {
	self := uuid.New()
	cases := []struct {
		name    string
		from    ticket.Requester
		to      ticket.Requester
		actor   ticket.Actor
		audited bool // a change that is not a repeat is audited, with notified false
	}{
		// A ticked repeat: the lookup answers an address for it, so only the early
		// return keeps the mail from being queued.
		{"the same account, ticked again", accountReq(self), accountReq(self), changerActor(), false},
		{"the same address with a new name", guestReq("old@example.test", "Old", ""), guestReq("old@example.test", "New", "+1 555 0100"), changerActor(), true},
		{"the actor names themselves", guestReq("old@example.test", "Old", ""), accountReq(self),
			ticket.Actor{UserID: &self, Role: user.RoleStaff}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			// Every target has an address, so only the rules above keep the mail back.
			h.svc.SetUserEmailLookup(func(context.Context, uuid.UUID) (string, error) { return "bo@example.test", nil })
			seeded := seedRequesterTicket(h, tc.from, h.newStatus.ID)

			_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, tc.to, tc.actor, true)
			require.NoError(t, err)
			require.Empty(t, h.dispatcher.types(), "nobody is mailed")
			if tc.audited {
				require.Len(t, h.auditStore.entries, 1)
				require.Equal(t, false, h.auditStore.entries[0].After["notified"])
			} else {
				require.Empty(t, h.auditStore.entries, "a repeat is not audited")
			}
		})
	}
}

// A change that is not ticked raises nothing and audits notified as false.
func TestChangeRequester_UntickedRaisesNothing(t *testing.T) {
	h := newHarness(t)
	seeded := seedRequesterTicket(h, guestReq("old@example.test", "Old", ""), h.newStatus.ID)

	_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, accountReq(uuid.New()), changerActor(), false)
	require.NoError(t, err)
	require.Empty(t, h.dispatcher.types())
	require.Len(t, h.auditStore.entries, 1)
	require.Equal(t, false, h.auditStore.entries[0].After["notified"])
}

// A ticked change that queues a mail audits notified as true.
func TestChangeRequester_NotifyAuditsNotified(t *testing.T) {
	h := newHarness(t)
	h.svc.SetUserEmailLookup(func(context.Context, uuid.UUID) (string, error) { return "bo@example.test", nil })
	seeded := seedRequesterTicket(h, guestReq("old@example.test", "Old", ""), h.newStatus.ID)

	_, err := h.svc.ChangeRequester(context.Background(), seeded.ID, accountReq(uuid.New()), changerActor(), true)
	require.NoError(t, err)
	require.Len(t, h.auditStore.entries, 1)
	require.Equal(t, true, h.auditStore.entries[0].After["notified"])
}
