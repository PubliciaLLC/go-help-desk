package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Every door that makes or removes a link records it on the source ticket: who,
// which other ticket, and what kind of link.
func TestLinks_AreAudited(t *testing.T) {
	ctx := context.Background()
	agent := uuid.New()
	staff := ticket.Actor{UserID: &agent, Role: user.RoleStaff}
	requireEntry := func(t *testing.T, e audit.Entry, side map[string]any, source, target uuid.UUID, lt ticket.LinkType) {
		t.Helper()
		require.Equal(t, source, e.EntityID)
		require.Equal(t, &agent, e.ActorID)
		require.Equal(t, map[string]any{"target_ticket_id": target, "link_type": lt}, side)
		shown, _ := audit.Redact(side, nil)
		require.Len(t, shown, 2, "the audit view shows both")
	}

	t.Run("add, then remove", func(t *testing.T) {
		h := newHarness(t)
		source, target := h.seedOpen(), h.seedOpen()
		require.NoError(t, addLinkAs(h.svc, ctx, source.ID, target.ID, ticket.LinkCausedBy, staff))
		require.NoError(t, removeLinkAs(h.svc, ctx, source.ID, target.ID, ticket.LinkCausedBy, staff))

		require.Len(t, h.auditStore.entries, 2)
		e := onlyEntry(t, h.auditStore.entries, "linked")
		requireEntry(t, e, e.After, source.ID, target.ID, ticket.LinkCausedBy)
		require.Nil(t, e.Before)
		e = onlyEntry(t, h.auditStore.entries, "unlinked")
		requireEntry(t, e, e.Before, source.ID, target.ID, ticket.LinkCausedBy)
		require.Nil(t, e.After)
	})
	t.Run("resolve as duplicate", func(t *testing.T) {
		h := newHarness(t)
		source, target := h.seedOpen(), h.seedOpen()
		_, err := resolveAsDuplicateAs(h.svc, ctx, source.ID, target.ID, "dup", staff)
		require.NoError(t, err)
		e := onlyEntry(t, h.auditStore.entries, "linked")
		requireEntry(t, e, e.After, source.ID, target.ID, ticket.LinkDuplicateOf)

		// The link is there already, so resolving again records no second one.
		_, err = resolveAsDuplicateAs(h.svc, ctx, source.ID, target.ID, "other words", staff)
		require.NoError(t, err)
		onlyEntry(t, h.auditStore.entries, "linked")
	})
	t.Run("a follow-up", func(t *testing.T) {
		h := newHarness(t)
		orig := h.seedOpen()
		orig.StatusID = h.closedStatus.ID
		h.store.seed(orig)
		got, err := h.svc.CreateFollowUp(ctx, orig.ID, "GHD", ticket.ChannelWeb, staff)
		require.NoError(t, err)
		e := onlyEntry(t, h.auditStore.entries, "linked")
		requireEntry(t, e, e.After, orig.ID, got.ID, ticket.LinkParentChild)
	})
}

// The entry and the link commit together or not at all.
func TestLinks_AnAuditFailureLeavesTheLinkAsItWas(t *testing.T) {
	ctx := context.Background()
	agent := uuid.New()
	staff := ticket.Actor{UserID: &agent, Role: user.RoleStaff}
	h := newHarness(t)
	source, target := h.seedOpen(), h.seedOpen()

	h.auditStore.err = errStoreDown
	require.ErrorIs(t, addLinkAs(h.svc, ctx, source.ID, target.ID, ticket.LinkRelatedTo, staff), errStoreDown)
	links, _ := h.store.ListLinks(ctx, source.ID)
	require.Empty(t, links)

	h.auditStore.err = nil
	require.NoError(t, addLinkAs(h.svc, ctx, source.ID, target.ID, ticket.LinkRelatedTo, staff))
	h.auditStore.err = errStoreDown
	require.ErrorIs(t, removeLinkAs(h.svc, ctx, source.ID, target.ID, ticket.LinkRelatedTo, staff), errStoreDown)
	links, _ = h.store.ListLinks(ctx, source.ID)
	require.Len(t, links, 1)
}

// A follow-up's "created" entry names its original by the same rule as a link:
// only to a viewer who may open that ticket. The rest of the entry stays.
func TestAuditEntriesFor_TheOriginalOfAFollowUp(t *testing.T) {
	followUp, original := uuid.New(), uuid.New()
	entries := []audit.Entry{{EntityID: followUp, Action: "created",
		After: map[string]any{"follow_up_of": original.String(), "status_id": "s"}}}
	limited := patchViewer(viewer.Staff)
	limited.Scope.Enforced = true

	for name, tc := range map[string]struct {
		v       viewer.Viewer
		mayOpen bool
		named   bool
	}{
		"limited staff who may open it":     {limited, true, true},
		"limited staff who may not open it": {limited, false, false},
		"an administrator":                  {patchViewer(viewer.Admin), false, true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ticket.AuditEntriesFor(tc.v, entries, func(id uuid.UUID) (bool, error) {
				return id == followUp || tc.mayOpen, nil
			})
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, "s", got[0].After["status_id"])
			require.Equal(t, tc.named, got[0].After["follow_up_of"] != nil)
			require.Contains(t, entries[0].After, "follow_up_of", "the entry passed in is not edited")
		})
	}
}
