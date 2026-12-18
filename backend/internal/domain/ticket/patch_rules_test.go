package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

func patchViewer(kind viewer.Kind) viewer.Viewer {
	return viewer.Viewer{Kind: kind, UserID: uuid.New()}
}

// wordsOf is what a refusal says to the caller: the table cell's words.
func wordsOf(t *testing.T, err error) string {
	t.Helper()
	var r capability.Refusal
	require.ErrorAs(t, err, &r)
	return r.Msg
}

func badPriority() *ticket.Priority { p := ticket.Priority("urgent"); return &p }

func someCTI() *ticket.Classification {
	return &ticket.Classification{CategoryID: uuid.New()}
}

// H3.10, WP-D3: who may do each part of a PATCH is asked of the capability
// table first, and only then is the part looked at. A requester who sends an
// invalid priority is told they may not change priorities, not that the value
// is wrong: what the refusal says must not depend on what was sent.
func TestValidatePatch_AuthBeforeValidation(t *testing.T) {
	h := newHarness(t)
	h.store.notPeople = map[uuid.UUID]bool{}
	tk := h.seedOpen()
	ctx := context.Background()
	someone := uuid.New()

	t.Run("a requester's invalid priority is a refusal, not a 400", func(t *testing.T) {
		err := h.svc.ValidatePatch(ctx, patchViewer(viewer.Requester), tk.ID, ticket.Patch{Priority: badPriority()})
		require.ErrorIs(t, err, capability.ErrForbidden)
		require.NotErrorIs(t, err, ticket.ErrValidation)
	})
	t.Run("a requester's reclassification keeps its words, whatever the category", func(t *testing.T) {
		err := h.svc.ValidatePatch(ctx, patchViewer(viewer.Requester), tk.ID, ticket.Patch{CTI: someCTI()})
		require.ErrorIs(t, err, capability.ErrForbidden)
		require.Equal(t, "only staff can reclassify tickets", wordsOf(t, err))
	})
	t.Run("a requester's assignment is a refusal, whoever it names", func(t *testing.T) {
		h.store.notPeople[someone] = true
		err := h.svc.ValidatePatch(ctx, patchViewer(viewer.Requester), tk.ID,
			ticket.Patch{Assign: &ticket.Assignment{UserID: &someone}})
		require.ErrorIs(t, err, capability.ErrForbidden)
		require.NotErrorIs(t, err, ticket.ErrValidation)
		// Clearing the assignee is an assignment too (the flag was once left
		// unguarded, which let a reporter unassign the staff member).
		err = h.svc.ValidatePatch(ctx, patchViewer(viewer.Requester), tk.ID, ticket.Patch{Assign: &ticket.Assignment{}})
		require.ErrorIs(t, err, capability.ErrForbidden)
	})
	t.Run("the parts are asked in the order the handler asked them", func(t *testing.T) {
		v := patchViewer(viewer.Requester)
		// priority, then reclassify, then assign: the first refusal is the one said
		err := h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{Priority: badPriority(), CTI: someCTI(), Assign: &ticket.Assignment{}})
		require.ErrorIs(t, err, capability.ErrForbidden)
		require.NotEqual(t, "only staff can reclassify tickets", err.Error())
		err = h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{CTI: someCTI(), Assign: &ticket.Assignment{}})
		require.Equal(t, "only staff can reclassify tickets", wordsOf(t, err))
	})
	t.Run("a guest and a nobody are refused the same way", func(t *testing.T) {
		for _, k := range []viewer.Kind{viewer.Guest, viewer.Anonymous} {
			err := h.svc.ValidatePatch(ctx, patchViewer(k), tk.ID, ticket.Patch{Priority: badPriority()})
			require.ErrorIs(t, err, capability.ErrForbidden, k.String())
		}
	})
	t.Run("staff are validated, in today's order", func(t *testing.T) {
		v := patchViewer(viewer.Staff)
		h.store.notPeople[someone] = true
		// the priority is looked at before the assignee
		err := h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{Priority: badPriority(), Assign: &ticket.Assignment{UserID: &someone}})
		require.ErrorIs(t, err, ticket.ErrValidation)
		require.EqualError(t, err, "priority must be one of critical, high, medium, low")
		// and the assignee when nothing before it is wrong
		err = h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{Assign: &ticket.Assignment{UserID: &someone}})
		require.ErrorIs(t, err, ticket.ErrValidation)
		// a request with nothing wrong in it passes
		p := ticket.PriorityHigh
		require.NoError(t, h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{Priority: &p}))
		require.NoError(t, h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{Assign: &ticket.Assignment{}}))
		require.NoError(t, h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{}))
	})
	t.Run("a priority on a closed ticket is the state's refusal, after the value is judged", func(t *testing.T) {
		closed := h.seedOpen()
		closed.StatusID = h.closedStatus.ID
		h.store.seed(closed)
		p := ticket.PriorityHigh
		require.ErrorIs(t, h.svc.ValidatePatch(ctx, patchViewer(viewer.Admin), closed.ID, ticket.Patch{Priority: &p}), ticket.ErrClosed)
		require.ErrorIs(t, h.svc.ValidatePatch(ctx, patchViewer(viewer.Admin), closed.ID, ticket.Patch{Priority: badPriority()}), ticket.ErrValidation)
	})
}

// Every account a ticket cannot be given to is refused with the same answer: the
// refusal used to say which of deleted, disabled, a reporting user or not there
// at all it was, to anybody holding a staff credential. The one text is the
// service's, so the REST patch, the assign endpoint and MCP's assign_ticket
// cannot differ.
func TestValidatePatch_AssignmentIsTheServicesSingleText(t *testing.T) {
	h := newHarness(t)
	h.store.notPeople = map[uuid.UUID]bool{}
	tk := h.seedOpen()
	ctx := context.Background()
	v := patchViewer(viewer.Staff)

	var texts []string
	for range 3 {
		id := uuid.New()
		h.store.notPeople[id] = true
		err := h.svc.ValidatePatch(ctx, v, tk.ID, ticket.Patch{Assign: &ticket.Assignment{UserID: &id}})
		require.ErrorIs(t, err, ticket.ErrValidation)
		texts = append(texts, err.Error())
	}
	require.Equal(t, texts[0], texts[1])
	require.Equal(t, texts[0], texts[2])
	require.Contains(t, texts[0], "that account cannot be given a ticket")
}
