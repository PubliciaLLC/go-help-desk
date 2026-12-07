package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// accessFixture is one ticket with a reporter, a staff member whose scope does
// not cover it, and an account that is copied on it.
type accessFixture struct {
	h        *harness
	t        ticket.Ticket
	reporter uuid.UUID
	copied   uuid.UUID
	rowID    uuid.UUID
	// granted is an account whose row was added by staff with a staff grant:
	// the role rule makes its row reads internal notes for staff, not for it.
	granted    uuid.UUID
	grantedRow uuid.UUID
}

func newAccessFixture(t *testing.T) accessFixture {
	t.Helper()
	h := newHarness(t)
	f := accessFixture{h: h, reporter: uuid.New(), copied: uuid.New(), rowID: uuid.New(), granted: uuid.New(), grantedRow: uuid.New()}
	reporter := f.reporter
	f.t = ticket.Ticket{
		ID:             uuid.New(),
		CategoryID:     uuid.New(),
		ReporterUserID: &reporter,
	}
	h.store.seed(f.t)
	h.store.ccLinks[ccLinkKey{f.t.ID, f.copied}] = ticket.LinkedCC{
		ID:  f.rowID,
		Row: ticket.CCRow{Linked: true, AddedBy: ticket.AddedByRequester, CanReply: true},
	}
	h.store.ccLinks[ccLinkKey{f.t.ID, f.granted}] = ticket.LinkedCC{
		ID:  f.grantedRow,
		Row: ticket.CCRow{Linked: true, AddedBy: ticket.AddedByStaff, CanReply: true, StaffGrant: true},
	}
	return f
}

// outOfScope is a staff member whose enforced scope covers no ticket of the
// fixture: they reach it only as a copy, if at all.
func outOfScope(id uuid.UUID) viewer.Viewer {
	return viewer.Viewer{
		Kind:            viewer.Staff,
		UserID:          id,
		Scope:           viewer.Scope{Enforced: true},
		TicketCCEnabled: true,
		Via:             viewer.ViaWeb,
	}
}

func TestAccess_Table(t *testing.T) {
	f := newAccessFixture(t)
	ccOff := func(v viewer.Viewer) viewer.Viewer { v.TicketCCEnabled = false; return v }

	cases := []struct {
		name      string
		v         viewer.Viewer
		wantOpen  bool
		wantPers  capability.Persona
		wantParty capability.Party
		wantRow   uuid.UUID
		// wantTier is the tier a CC persona gets (P3). Checked only for the CC persona.
		wantTier ticket.CCTier
	}{
		{
			name:     "admin",
			v:        viewer.Viewer{Kind: viewer.Admin, UserID: uuid.New()},
			wantOpen: true, wantPers: capability.Admin,
		},
		{
			name: "staff in scope keeps the staff persona",
			v: viewer.Viewer{Kind: viewer.Staff, UserID: f.reporter,
				Scope: viewer.Scope{Enforced: true}},
			wantOpen: true, wantPers: capability.Staff,
		},
		{
			name:     "staff with no copy row is out of reach",
			v:        outOfScope(uuid.New()),
			wantOpen: false,
		},
		{
			name:      "staff out of scope but copied is the CC persona",
			v:         outOfScope(f.copied),
			wantOpen:  true,
			wantPers:  capability.CC,
			wantParty: capability.PartyCC,
			wantRow:   f.rowID,
			wantTier:  ticket.CCReply,
		},
		{
			name:      "staff out of scope on a staff-granted row reads notes",
			v:         outOfScope(f.granted),
			wantOpen:  true,
			wantPers:  capability.CC,
			wantParty: capability.PartyCC,
			wantRow:   f.grantedRow,
			wantTier:  ticket.CCReplyNotes,
		},
		{
			name:      "requester on a staff-granted row reads as a requester: reply, not notes",
			v:         viewer.Viewer{Kind: viewer.Requester, UserID: f.granted, TicketCCEnabled: true},
			wantOpen:  true,
			wantPers:  capability.CC,
			wantParty: capability.PartyCC,
			wantRow:   f.grantedRow,
			wantTier:  ticket.CCReply,
		},
		{
			name:     "staff copied while ticket_cc_enabled is off is out of reach",
			v:        ccOff(outOfScope(f.copied)),
			wantOpen: false,
		},
		{
			name:     "requester who reported it is the requester",
			v:        viewer.Viewer{Kind: viewer.Requester, UserID: f.reporter, TicketCCEnabled: true},
			wantOpen: true, wantPers: capability.Requester,
		},
		{
			name:      "requester copied on it is the CC persona",
			v:         viewer.Viewer{Kind: viewer.Requester, UserID: f.copied, TicketCCEnabled: true},
			wantOpen:  true,
			wantPers:  capability.CC,
			wantParty: capability.PartyCC,
			wantRow:   f.rowID,
			wantTier:  ticket.CCReply,
		},
		{
			name:     "requester copied while ticket_cc_enabled is off is out of reach",
			v:        ccOff(viewer.Viewer{Kind: viewer.Requester, UserID: f.copied}),
			wantOpen: false,
		},
		{
			name:     "requester with no copy row is out of reach",
			v:        viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New(), TicketCCEnabled: true},
			wantOpen: false,
		},
		{
			name:     "guest sees nothing here",
			v:        viewer.Viewer{Kind: viewer.Guest, GuestTicketID: f.t.ID, TicketCCEnabled: true},
			wantOpen: false,
		},
		{
			name:     "anonymous sees nothing",
			v:        viewer.Viewer{},
			wantOpen: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := f.h.svc.Access(context.Background(), tc.v, f.t)
			require.NoError(t, err)
			require.Equal(t, tc.wantOpen, got.Open, "open")
			if !tc.wantOpen {
				return
			}
			require.Equal(t, tc.wantPers, got.Persona, "persona")
			require.Equal(t, tc.wantParty, got.Party, "party")
			require.Equal(t, tc.wantRow, got.CCRowID, "copy row")
			if tc.wantPers == capability.CC {
				require.Equal(t, tc.wantTier, got.CCAccess, "copy tier")
			}
		})
	}
}

// TestAccess_NoCCQueryForReporterOrStaffInScope pins M12: the copy row is read
// only after CanView has said no, so the reporter and staff in scope pay nothing.
func TestAccess_NoCCQueryForReporterOrStaffInScope(t *testing.T) {
	f := newAccessFixture(t)
	ctx := context.Background()

	cases := []struct {
		name string
		v    viewer.Viewer
	}{
		{"reporter", viewer.Viewer{Kind: viewer.Requester, UserID: f.reporter, TicketCCEnabled: true}},
		{"staff in scope", viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New(),
			Scope: viewer.Scope{Enforced: true, Scopes: []viewer.ScopeRule{{CategoryID: f.t.CategoryID}}}, TicketCCEnabled: true}},
		{"staff, scope not enforced", viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New(), TicketCCEnabled: true}},
		{"admin", viewer.Viewer{Kind: viewer.Admin, UserID: uuid.New(), TicketCCEnabled: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := f.h.store.ccLinkCalls
			got, err := f.h.svc.Access(ctx, tc.v, f.t)
			require.NoError(t, err)
			require.True(t, got.Open)
			require.Equal(t, before, f.h.store.ccLinkCalls, "the copy row must not be read")
		})
	}
}

// TestAccess_StoreFaultIsAnError: a failed copy-row read is a fault, not "out
// of reach", so the caller answers 500 rather than a 404 that hides the fault.
func TestAccess_StoreFaultIsAnError(t *testing.T) {
	f := newAccessFixture(t)
	f.h.store.errLinkedCC = errStoreDown
	_, err := f.h.svc.Access(context.Background(), outOfScope(f.copied), f.t)
	require.ErrorIs(t, err, errStoreDown)
}

// TestAsCopy_IsRequesterShaped: the viewer a copy recipient's request carries
// is a requester with the copy row attached, and keeps its own identity. No
// staff scope survives it.
func TestAsCopy_IsRequesterShaped(t *testing.T) {
	f := newAccessFixture(t)
	v := outOfScope(f.copied)
	v.Scopes = []string{"tickets:read"}

	got, err := f.h.svc.Access(context.Background(), v, f.t)
	require.NoError(t, err)

	shaped := got.AsCopy(v)
	require.Equal(t, viewer.Requester, shaped.Kind)
	require.Equal(t, f.copied, shaped.UserID)
	require.NotNil(t, shaped.CC)
	require.Equal(t, f.rowID, shaped.CC.RowID)
	require.Equal(t, viewer.Scope{}, shaped.Scope, "a copy holds no staff scope")
	require.Equal(t, v.Scopes, shaped.Scopes, "credential scopes are unchanged")
	require.Equal(t, v.Via, shaped.Via)
	require.Equal(t, v.Machine, shaped.Machine)
}

// TestCopyViewer_CarriesTheRequesterLevels: a copy sees the catalogue a
// requester sees, not the staff member's own; any other persona keeps its own.
func TestCopyViewer_CarriesTheRequesterLevels(t *testing.T) {
	f := newAccessFixture(t)
	f.h.svc.SetCopyLevels(func(_ context.Context, who catalogue.Who) catalogue.Levels {
		require.Equal(t, catalogue.Requester, who)
		return catalogue.Levels{Types: true}
	})
	staffLevels := catalogue.Levels{Types: true, Items: true}
	v := outOfScope(f.copied)
	v.Levels = staffLevels

	cc, err := f.h.svc.Access(context.Background(), v, f.t)
	require.NoError(t, err)
	require.Equal(t, catalogue.Levels{Types: true}, f.h.svc.CopyViewer(context.Background(), v, cc).Levels)

	own, err := f.h.svc.Access(context.Background(), viewer.Viewer{Kind: viewer.Admin, UserID: uuid.New()}, f.t)
	require.NoError(t, err)
	admin := viewer.Viewer{Kind: viewer.Admin, Levels: staffLevels}
	require.Equal(t, staffLevels, f.h.svc.CopyViewer(context.Background(), admin, own).Levels)
}
