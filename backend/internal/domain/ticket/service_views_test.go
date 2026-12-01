package ticket_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The service-level halves of the ticket views (H3 WP-B): links are staff data
// and the service refuses anyone else itself, an identifier names a ticket one
// way, an attachment is found on its own ticket or not at all, and the status
// counts are by assignment.

// viewerOfActor is the viewer a ticket actor stands for, as the builder would
// have made it for an account of that role.
func viewerOfActor(a ticket.Actor) viewer.Viewer {
	v := viewer.Viewer{Kind: viewer.KindOfRole(a.Role, true)}
	if a.UserID != nil {
		v.UserID = *a.UserID
	}
	return v
}

// The link methods take a viewer first, so a test that is not about the viewer
// states its actor once and gets the viewer that goes with it.
func addLinkAs(svc *ticket.Service, ctx context.Context, src, dst uuid.UUID, lt ticket.LinkType, a ticket.Actor) error {
	return svc.AddLink(ctx, viewerOfActor(a), src, dst, lt, a)
}

func removeLinkAs(svc *ticket.Service, ctx context.Context, src, dst uuid.UUID, lt ticket.LinkType, a ticket.Actor) error {
	return svc.RemoveLink(ctx, viewerOfActor(a), src, dst, lt, a)
}

func resolveAsDuplicateAs(svc *ticket.Service, ctx context.Context, src, dst uuid.UUID, notes string, a ticket.Actor) (ticket.Ticket, error) {
	return svc.ResolveAsDuplicate(ctx, viewerOfActor(a), src, dst, notes, a)
}

// ── H3.6 ─────────────────────────────────────────────────────────────────────

// A link is staff data, so the service refuses the user role itself, before it
// looks at anything else: an invalid link type, a self-link or a missing ticket
// from a requester is a 403, never a 400 or a 404 that would tell them which
// part of the request was wrong (D13: authorisation before validation).
func TestService_AddLink_RefusesUserRoleBeforeValidating(t *testing.T) {
	h := newHarness(t)
	src, dst := h.seedOpen(), h.seedOpen()
	me := uuid.New()
	asRequester := viewer.Viewer{Kind: viewer.Requester, UserID: me}
	actor := ticket.Actor{UserID: &me, Role: user.RoleUser}
	ctx := context.Background()

	cases := []struct {
		name string
		call func() error
	}{
		{"invalid type", func() error { return h.svc.AddLink(ctx, asRequester, src.ID, dst.ID, ticket.LinkType("nope"), actor) }},
		{"self link", func() error { return h.svc.AddLink(ctx, asRequester, src.ID, src.ID, ticket.LinkRelatedTo, actor) }},
		{"valid link", func() error { return h.svc.AddLink(ctx, asRequester, src.ID, dst.ID, ticket.LinkRelatedTo, actor) }},
		{"ticket that is not there", func() error {
			return h.svc.AddLink(ctx, asRequester, uuid.New(), uuid.New(), ticket.LinkRelatedTo, actor)
		}},
		{"remove, invalid type", func() error {
			return h.svc.RemoveLink(ctx, asRequester, src.ID, dst.ID, ticket.LinkType("nope"), actor)
		}},
		{"remove", func() error { return h.svc.RemoveLink(ctx, asRequester, src.ID, dst.ID, ticket.LinkRelatedTo, actor) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.call()
			require.ErrorIs(t, err, capability.ErrForbidden)
			require.NotErrorIs(t, err, ticket.ErrInvalidLinkType)
			require.NotErrorIs(t, err, ticket.ErrSelfLink)
		})
	}
	// Resolving as a duplicate refuses a requester by the status rule first, with
	// the refusal they have always had; the self-link is still not what they hear.
	for _, dstID := range []uuid.UUID{dst.ID, src.ID} {
		_, err := h.svc.ResolveAsDuplicate(ctx, asRequester, src.ID, dstID, "dup", actor)
		require.ErrorIs(t, err, ticket.ErrForbidden)
		require.NotErrorIs(t, err, ticket.ErrSelfLink)
	}
	// ... and a viewer that is not staff is refused by the links rule whatever
	// role the actor carries.
	_, err := h.svc.ResolveAsDuplicate(ctx, asRequester, src.ID, src.ID, "dup", ticket.Actor{UserID: &me, Role: user.RoleStaff})
	require.ErrorIs(t, err, capability.ErrForbidden)
	require.NotErrorIs(t, err, ticket.ErrSelfLink)
	links, _ := h.store.ListLinks(ctx, src.ID)
	require.Empty(t, links, "nothing was written")
}

// An anonymous viewer, a guest and a viewer nobody built are refused the same
// way: only staff and administrators write links.
func TestService_Links_EveryoneButStaffIsRefused(t *testing.T) {
	h := newHarness(t)
	src, dst := h.seedOpen(), h.seedOpen()
	ctx := context.Background()
	for _, v := range []viewer.Viewer{{}, {Kind: viewer.Guest, GuestTicketID: src.ID}, {Kind: viewer.Requester, UserID: uuid.New()}} {
		require.ErrorIs(t, h.svc.AddLink(ctx, v, src.ID, dst.ID, ticket.LinkRelatedTo, ticket.Actor{Role: user.RoleStaff}), capability.ErrForbidden, v.Kind.String())
		require.ErrorIs(t, h.svc.RemoveLink(ctx, v, src.ID, dst.ID, ticket.LinkRelatedTo, ticket.Actor{Role: user.RoleStaff}), capability.ErrForbidden, v.Kind.String())
	}
	staff, admin := uuid.New(), uuid.New()
	require.NoError(t, h.svc.AddLink(ctx, viewer.Viewer{Kind: viewer.Staff, UserID: staff}, src.ID, dst.ID, ticket.LinkRelatedTo, ticket.Actor{UserID: &staff, Role: user.RoleStaff}))
	require.NoError(t, h.svc.RemoveLink(ctx, viewer.Viewer{Kind: viewer.Admin, UserID: admin}, src.ID, dst.ID, ticket.LinkRelatedTo, ticket.Actor{UserID: &admin, Role: user.RoleAdmin}))
}

// ── H3.9 ─────────────────────────────────────────────────────────────────────

func TestByIdentifier_CaseAndSpaces(t *testing.T) {
	h := newHarness(t)
	tk := h.seedOpen()
	tk.TrackingNumber = "GHD-2026-000042"
	h.store.seed(tk)
	ctx := context.Background()

	for _, ident := range []string{
		tk.ID.String(),
		strings.ToUpper(tk.ID.String()),
		"GHD-2026-000042",
		"ghd-2026-000042",
		"  Ghd-2026-000042\t\n",
	} {
		got, err := h.svc.ByIdentifier(ctx, ident)
		require.NoError(t, err, "%q", ident)
		require.Equal(t, tk.ID, got.ID, "%q", ident)
	}
	for _, ident := range []string{"", "   ", "GHD-2026-999999", uuid.NewString()} {
		_, err := h.svc.ByIdentifier(ctx, ident)
		require.Error(t, err, "%q", ident)
	}
}

// A fault is not a miss: the store's error comes back as it is.
func TestByIdentifier_AFaultIsReturned(t *testing.T) {
	h := newHarness(t)
	boom := errors.New("db down")
	h.store.errGetByID = boom
	_, err := h.svc.ByIdentifier(context.Background(), uuid.NewString())
	require.ErrorIs(t, err, boom)
}

// ── H3.5 the oracle ──────────────────────────────────────────────────────────

// An attachment that is on another ticket and one that does not exist are one
// answer, word for word: the caller learns nothing about an id they do not own.
func TestAttachmentOn_AnotherTicketsAttachmentIsAMissingOne(t *testing.T) {
	h := newHarness(t)
	mine, theirs := h.seedOpen(), h.seedOpen()
	att := ticket.Attachment{ID: uuid.New(), TicketID: theirs.ID, Filename: "secret.pdf"}
	h.store.attachments = map[uuid.UUID]ticket.Attachment{att.ID: att}
	ctx := context.Background()

	got, err := h.svc.AttachmentOn(ctx, theirs.ID, att.ID)
	require.NoError(t, err)
	require.Equal(t, att.ID, got.ID)

	_, refused := h.svc.AttachmentOn(ctx, mine.ID, att.ID)
	require.ErrorIs(t, refused, ticket.ErrNotFound)
	missingID := uuid.New()
	_, missing := h.svc.AttachmentOn(ctx, mine.ID, missingID)
	require.ErrorIs(t, missing, ticket.ErrNotFound)

	// Word for word, modulo the id the caller sent: nothing in the refusal says
	// the attachment exists, or on which ticket.
	require.Equal(t, "not found: attachment "+att.ID.String(), refused.Error())
	require.Equal(t, "not found: attachment "+missingID.String(), missing.Error())
}

// ── H3.8 ─────────────────────────────────────────────────────────────────────

func TestStatusesWithCounts_PerKind(t *testing.T) {
	h := newHarness(t)
	h.statuses.perStatus = map[uuid.UUID]int64{h.newStatus.ID: 3, h.resolvedStatus.ID: 1}
	ctx := context.Background()
	me := uuid.New()

	cases := []struct {
		name string
		v    viewer.Viewer
		ask  string
	}{
		{"admin counts every ticket", viewer.Viewer{Kind: viewer.Admin, UserID: me}, "all"},
		{"staff counts by assignment", viewer.Viewer{Kind: viewer.Staff, UserID: me, Scope: viewer.Scope{Enforced: true, GroupIDs: []uuid.UUID{uuid.New()}}}, "assignee:" + me.String()},
		{"staff, enforcement off, still by assignment", viewer.Viewer{Kind: viewer.Staff, UserID: me}, "assignee:" + me.String()},
		{"a requester counts their own", viewer.Viewer{Kind: viewer.Requester, UserID: me}, "reporter:" + me.String()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h.statuses.countAsks = nil
			got, err := h.svc.StatusesWithCounts(ctx, c.v)
			require.NoError(t, err)
			require.Equal(t, []string{c.ask}, h.statuses.countAsks, "one grouped question")
			counts := map[uuid.UUID]int64{}
			for _, st := range got {
				counts[st.ID] = st.TicketCount
			}
			require.Equal(t, int64(3), counts[h.newStatus.ID])
			require.Equal(t, int64(1), counts[h.resolvedStatus.ID])
			require.Equal(t, int64(0), counts[h.closedStatus.ID], "a status nobody holds counts 0")
			require.Len(t, got, 5, "every status, held or not")
		})
	}
}

// Today a nil actor counts every ticket; now nobody who is nobody is counted for.
func TestStatusesWithCounts_AnonymousRefused(t *testing.T) {
	h := newHarness(t)
	for _, v := range []viewer.Viewer{{}, {Kind: viewer.Guest, GuestTicketID: uuid.New()}} {
		h.statuses.countAsks = nil
		got, err := h.svc.StatusesWithCounts(context.Background(), v)
		require.ErrorIs(t, err, capability.ErrForbidden, v.Kind.String())
		require.Nil(t, got)
		require.Empty(t, h.statuses.countAsks, "nothing was counted for them")
	}
}
