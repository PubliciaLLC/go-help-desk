package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// unstampAudit makes every audit and status row look as one written before
// migration 000098: no stamp, and role_stamped false. Reads of such a row fall
// back to audit_role_snapshot (#888).
func unstampAudit(t *testing.T, h *harness) {
	t.Helper()
	ctx := context.Background()
	_, err := h.tx.ExecContext(ctx, `UPDATE audit_log SET actor_role = NULL, named_roles = NULL, role_stamped = false`)
	require.NoError(t, err)
	_, err = h.tx.ExecContext(ctx, `UPDATE ticket_status_history SET changed_by_role = NULL, role_stamped = false`)
	require.NoError(t, err)
}

// setSnapshot sets the role the account held when the upgrade ran.
func setSnapshot(t *testing.T, h *harness, id uuid.UUID, role string) {
	t.Helper()
	ctx := context.Background()
	_, err := h.tx.ExecContext(ctx, `DELETE FROM audit_role_snapshot WHERE id = $1`, id)
	require.NoError(t, err)
	if role == "" {
		return
	}
	_, err = h.tx.ExecContext(ctx, `INSERT INTO audit_role_snapshot (id, role) VALUES ($1, $2)`, id, role)
	require.NoError(t, err)
}

// An unstamped row whose person has no snapshot row reads no role, and a
// person with no role is a requester: masked in the admin log, in the feed, in
// the names of a change, and in the status timeline. Without that rule these
// would be named.
func TestAudit_UnknownRoleIsMaskedEverywhere(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := createTicketVia(t, h, h.doAsUser)
	plantEntry(t, h, id, "planted_named", map[string]any{"assignee_user_id": h.staffID.String()}, nil)

	unstampAudit(t, h)
	setSnapshot(t, h, h.userID, "")
	setSnapshot(t, h, h.staffID, "")

	created := maskEntryFor(t, maskEntriesFor(t, h, "admin", id), "created")
	require.Equal(t, "Requester", created.ActorName)
	require.True(t, created.ActorMasked)
	created = maskEntryFor(t, maskEntriesFor(t, h, "ticket", id), "created")
	require.Equal(t, "Requester", created.ActorName)
	require.True(t, created.ActorMasked)

	_, es := namesView(t, h, h.doAsAdmin, "admin", id)
	require.Equal(t, namesResolve{Name: "Requester", Masked: true},
		entryNamed(t, es, "planted_named").Names[h.staffID.String()], "a named person with no role is masked")

	for _, r := range statusHistoryAsAdmin(t, h, id) {
		if r.ChangedByUserID != nil && *r.ChangedByUserID == h.userID.String() {
			require.True(t, r.ChangedByMasked)
			require.Equal(t, "Requester", r.ChangedByName)
		}
	}
}

// An unstamped row reads the snapshot, not users.role: the snapshot is the role
// the person held when the upgrade ran, and a role change made since does not
// reach the old row (#888). Falling back to users.role in the feed, the names
// or the status timeline would flip each of these.
func TestAudit_UnstampedRowsReadTheSnapshotNotTheCurrentRole(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	id := createTicketVia(t, h, h.doAsUser)
	plantEntry(t, h, id, "planted_named", map[string]any{"assignee_user_id": h.staffID.String()}, nil)

	unstampAudit(t, h)
	// Requester at the upgrade, staff now: old rows stay masked.
	setSnapshot(t, h, h.userID, "user")
	require.NoError(t, h.userSvc.SetRole(ctx, h.userID, user.RoleStaff, nil))
	// Staff at the upgrade, requester now: old rows stay named.
	setSnapshot(t, h, h.staffID, "staff")
	require.NoError(t, h.userSvc.SetRole(ctx, h.staffID, user.RoleUser, nil))

	for _, view := range []string{"admin", "ticket"} {
		created := maskEntryFor(t, maskEntriesFor(t, h, view, id), "created")
		require.Equal(t, "Requester", created.ActorName, view)
		require.True(t, created.ActorMasked, view)
	}

	_, es := namesView(t, h, h.doAsAdmin, "admin", id)
	require.False(t, entryNamed(t, es, "planted_named").Names[h.staffID.String()].Masked,
		"the snapshot says staff: named, though a requester now")

	// The status timeline: the requester's row stays masked, and the row of the
	// person the snapshot says was staff stays named.
	seen := map[string]bool{}
	for _, r := range statusHistoryAsAdmin(t, h, id) {
		if r.ChangedByUserID == nil {
			continue
		}
		seen[*r.ChangedByUserID] = true
		switch *r.ChangedByUserID {
		case h.userID.String():
			require.True(t, r.ChangedByMasked, "snapshot user: masked")
		}
	}
	require.True(t, seen[h.userID.String()], "the requester's status row is on the timeline")
}

// The status timeline reads the row's role the same way: a staff member made a
// requester stays named on a status they changed as staff.
func TestStatusHistory_DemotedStaffStaysNamed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	id := createTicketVia(t, h, h.do)
	require.NoError(t, h.userSvc.SetRole(ctx, h.staffID, user.RoleUser, nil))
	require.NoError(t, h.adminSvc.SetString(ctx, admin.KeyAuditMaskRequesterNames, admin.MaskRequesterNamesTicketLog))

	var rows int
	for _, r := range statusHistoryAsAdmin(t, h, id) {
		if r.ChangedByUserID == nil || *r.ChangedByUserID != h.staffID.String() {
			continue
		}
		rows++
		require.False(t, r.ChangedByMasked)
		require.Equal(t, "Staff", r.ChangedByName)
	}
	require.NotZero(t, rows, "the staff member's status row is on the timeline")
}

// Over HTTP: a search by name finds an actor's entry as the role they held
// when it was written. Made staff after a requester entry, the entry stays out
// of the masked search; the entry written as staff is found.
func TestAdminAudit_QUsesTheRoleWhenWrittenAcrossARoleChange(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	id := createTicketVia(t, h, h.doAsUser)
	require.NoError(t, h.userSvc.SetRole(ctx, h.userID, user.RoleStaff, nil))
	require.NoError(t, h.auditStore.Create(ctx, audit.Entry{
		ID: uuid.New(), ActorID: &h.userID, EntityType: "ticket", EntityID: uuid.MustParse(id),
		Action: "as_staff", CreatedAt: time.Now().UTC(),
	}))

	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/audit?q=Reporting%20User&limit=500", nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var page struct {
		Entries []struct {
			ActorID *string `json:"actor_id"`
			Action  string  `json:"action"`
		} `json:"entries"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&page))
	res.Body.Close()

	var actions []string
	for _, e := range page.Entries {
		if e.ActorID != nil && *e.ActorID == h.userID.String() {
			actions = append(actions, e.Action)
		}
	}
	require.Equal(t, []string{"as_staff"}, actions,
		"the requester entry is masked out of the search; the entry written as staff is found")
}
