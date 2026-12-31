package ticket_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// A status change to the status the ticket already has records nothing: no
// history row, no audit entry, and the row is not written.
func TestSameStatus_RecordsNothing(t *testing.T) {
	ctx := context.Background()
	admin := ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleAdmin} // only an administrator may send Closed
	for _, door := range []struct {
		name string
		call func(*prioHarness, ticket.Ticket) error
	}{
		{"PATCH", func(h *prioHarness, tk ticket.Ticket) error {
			_, err := h.svc.Update(ctx, tk.ID, ticket.Patch{StatusID: &tk.StatusID}, admin)
			return err
		}},
		{"UpdateStatus (MCP)", func(h *prioHarness, tk ticket.Ticket) error {
			_, err := h.svc.UpdateStatus(ctx, tk.ID, tk.StatusID, admin)
			return err
		}},
	} {
		for _, state := range []string{"open", "resolved", "closed"} {
			t.Run(door.name+", "+state, func(t *testing.T) {
				h := newPrioHarness(t)
				tk := h.seedMedium()
				if state != "open" {
					tk = h.seedFinished(state, ticket.PriorityMedium)
				}
				require.NoError(t, door.call(h, tk))

				require.Empty(t, h.store.history)
				require.Empty(t, h.auditStore.entries)
				got, err := h.svc.GetByID(ctx, tk.ID)
				require.NoError(t, err)
				require.Equal(t, tk.UpdatedAt.Truncate(time.Millisecond), got.UpdatedAt.Truncate(time.Millisecond))
			})
		}
	}
}

// A type or item with no category is refused in words that name the field; who
// may reclassify is still asked first.
func TestValidatePatch_ATypeOrItemNeedsItsCategory(t *testing.T) {
	h := newHarness(t)
	tk := h.seedOpen()
	some := uuid.New()
	for name, cti := range map[string]ticket.Classification{
		"type": {TypeID: &some}, "item": {ItemID: &some}, "both": {TypeID: &some, ItemID: &some},
	} {
		t.Run(name, func(t *testing.T) {
			err := h.svc.ValidatePatch(context.Background(), patchViewer(viewer.Staff), tk.ID, ticket.Patch{CTI: &cti})
			require.ErrorIs(t, err, ticket.ErrValidation)
			require.EqualError(t, err, "category_id is required with type_id or item_id")

			err = h.svc.ValidatePatch(context.Background(), patchViewer(viewer.Requester), tk.ID, ticket.Patch{CTI: &cti})
			require.Equal(t, "only staff can reclassify tickets", wordsOf(t, err))
		})
	}
}

// Resolution notes have the limit of a reply, at both doors that take them.
func TestResolutionNotes_LengthLimit(t *testing.T) {
	ctx := context.Background()
	atLimit := strings.Repeat("a", ticket.MaxReplyLength)
	staffViewer := patchViewer(viewer.Staff)
	for name, resolve := range map[string]func(*harness, uuid.UUID, uuid.UUID, string) error{
		"notes": func(h *harness, id, _ uuid.UUID, notes string) error {
			_, err := h.svc.Resolve(ctx, id, notes, reopenStaff)
			return err
		},
		"resolution_notes": func(h *harness, id, target uuid.UUID, notes string) error {
			_, err := h.svc.ResolveAsDuplicate(ctx, staffViewer, id, target, notes, reopenStaff)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			tk, target := h.seedOpen(), h.seedOpen()
			err := resolve(h, tk.ID, target.ID, atLimit+"a")
			require.ErrorIs(t, err, ticket.ErrValidation)
			require.ErrorContains(t, err, name+" must be at most 50000 bytes")
			require.Empty(t, h.auditStore.entries)
			require.NoError(t, resolve(h, tk.ID, target.ID, atLimit))
		})
	}
}
