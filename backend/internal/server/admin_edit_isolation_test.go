package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Demoting somebody revokes their sessions even when the rest of the request
// fails.
//
// The order was: write the role, write the profile, revoke. So any failure in
// between — a blank display name, an address that belongs to somebody else —
// left the demotion committed and the session alive, answering 400. Retrying
// with a good body then saw the role already changed, so it never revoked at
// all: a demoted administrator kept full authority for the life of the
// cookie and could promote themselves straight back.
//
// "Demote this person and fix their address" is an ordinary thing to do in
// one request, and it is exactly the shape that triggered it.
func TestUpdateUser_ADemotionRevokesEvenWhenTheRestFails(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	victim, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "second-admin@test.local", DisplayName: "Second Admin",
		Role: user.RoleAdmin, Password: "password",
	})
	require.NoError(t, err)

	// A live session for them.
	theirs := &session{h: h}
	res, body := theirs.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "second-admin@test.local", "password": "password"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	res, _ = theirs.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "precondition: the session works")

	// Demote them, with a profile change that fails AFTER the role is written.
	//
	// It used to be a blank display name. That is now refused before any write
	// (#419), so a demotion sent with one changes nothing and has nothing to
	// revoke; the case that is left is a failure the handler cannot see coming.
	// A statement that errors would poison the harness's single transaction,
	// so the failure is staged instead: this trigger swallows the profile
	// write, which then matches no row and is refused, with the role already
	// committed.
	_, err = h.tx.ExecContext(ctx, `
		CREATE FUNCTION ghd_test_refuse_profile() RETURNS trigger LANGUAGE plpgsql
		AS $$ BEGIN RETURN NULL; END $$`)
	require.NoError(t, err)
	_, err = h.tx.ExecContext(ctx, `
		CREATE TRIGGER ghd_test_refuse_profile BEFORE UPDATE OF email ON users
		FOR EACH ROW EXECUTE FUNCTION ghd_test_refuse_profile()`)
	require.NoError(t, err)
	admin := loggedInAdmin(t, h)
	res, body = admin.send(t, http.MethodPatch, "/api/v1/admin/users/"+victim.ID.String(),
		map[string]any{"role": "user", "email": "second-admin-renamed@test.local"})
	require.Equal(t, http.StatusNotFound, res.StatusCode,
		"the profile write should have been refused: %s", body)

	// The demotion happened...
	stored, err := h.userSvc.GetByIDAdmin(ctx, victim.ID)
	require.NoError(t, err)
	require.Equal(t, user.RoleUser, stored.Role)

	// ...so the authority granted under the old role must be gone.
	res, _ = theirs.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode,
		"a demoted administrator is still holding an administrator session")
}

// The profile write touches the address and the name, and nothing else.
//
// It used to write the WHOLE row from a copy read at the top of the request —
// role, password hash, MFA secret, federated subjects — so anything that
// changed in between was silently written back. Measured at service level:
// read a user for a rename, have them set a new password, let the rename
// land, and the new password is refused while the old one works again. The
// same shape undoes an MFA enrolment and another administrator's role change.
//
// What actually prevents it is the shape: UpdateProfile takes an id, an
// address and a name, so there is nothing else for it to write. This test
// records that and checks the columns survive — it is not a trap a
// regression would spring, because reintroducing the fault means widening
// the method again, and a test cannot catch a signature that has not been
// widened yet.
//
// It is here because the reasoning is worth keeping next to the code. Two
// versions of this test were written before this one: one raced two
// requests, which cannot be staged from outside a handler that reads the row
// fresh, and one mutated the service to re-read, which is not the defect
// either. Both passed against the broken code.
func TestUpdateProfile_WritesOnlyTheAddressAndTheName(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// Everything about this account changes AFTER a caller would have read
	// it: a new password, a promotion.
	_, err := h.userSvc.SetPassword(ctx, h.staffID, "a-brand-new-passphrase", h.currentProof(t, h.staffID), false)
	require.NoError(t, err)
	require.NoError(t, h.userSvc.SetRole(ctx, h.staffID, user.RoleAdmin, nil))

	// And then the rename lands.
	require.NoError(t, h.userSvc.UpdateProfile(ctx, h.staffID, "renamed@test.local", "Renamed Staff"))

	stored, err := h.userSvc.GetByIDAdmin(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, "renamed@test.local", stored.Email, "the rename should have happened")
	require.Equal(t, "Renamed Staff", stored.DisplayName)

	require.Equal(t, user.RoleAdmin, stored.Role,
		"the rename reverted a role change made in between")

	_, err = h.userSvc.VerifyPassword(ctx, "renamed@test.local", "a-brand-new-passphrase")
	require.NoError(t, err, "the rename wrote an older copy of the row back over the new password")
	_, err = h.userSvc.VerifyPassword(ctx, "renamed@test.local", "password")
	require.Error(t, err, "the old password works again, so the whole row was overwritten")
}

// An unknown category is refused before a tracking number is taken.
//
// Only a reporting user's category was checked, and that check asks whether
// it is open to them rather than whether it exists — so staff and MCP reached
// the foreign key, answered 500, and left a permanent gap in the numbering on
// every attempt.
func TestCreateTicket_AnUnknownCategoryDoesNotBurnANumber(t *testing.T) {
	h, cleanup := newIsolatedHarness(t)
	defer cleanup()

	before := latestTicketNumber(t, h)

	res := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "Nowhere", "description": "x",
		"category_id": "11111111-1111-1111-1111-111111111111",
	})
	body, _ := readAllBody(res)
	res.Body.Close()
	require.Equal(t, http.StatusBadRequest, res.StatusCode,
		"an unknown category is the caller's mistake, not an internal error: %s", body)

	// Another package's tests draw tracking numbers from the same sequence
	// when they share the database (#550), and a rollback does not give a
	// number back. This is that neighbour, made deterministic.
	drawTrackingNumberElsewhere(t)

	after := createTicketAsUser(t, h, "After the refusal")
	require.Equal(t, before+1, trackingSeq(t, after.TrackingNumber),
		"the refused request consumed a tracking number")
}

// Reclassifying a ticket is held to the same rules as classifying one.
//
// The checks were on the create path only, so the pairing that path refuses
// was one PATCH away: a category from one tree with an item from another, or
// an item with no type at all. Group routing keys on this triple, so a ticket
// could be routed on a pairing that does not exist — and an unknown id
// answered 500 from the foreign key instead of saying which id was wrong.
func TestUpdateTicket_ReclassificationIsCheckedToo(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// Two separate trees.
	other, err := h.categorySvc.CreateCategoryWithDescription(ctx, "Other tree", "", 90)
	require.NoError(t, err)
	otherType, err := h.categorySvc.CreateTypeWithDescription(ctx, other.ID, "Other type", "", 1)
	require.NoError(t, err)
	otherItem, err := h.categorySvc.CreateItemWithDescription(ctx, otherType.ID, "Other item", "", 1)
	require.NoError(t, err)

	tk := createTicketAsUser(t, h, "To be reclassified")

	cases := []struct {
		name string
		body map[string]any
	}{
		{
			name: "an item from another tree",
			body: map[string]any{"category_id": h.catID.String(), "item_id": otherItem.ID.String()},
		},
		{
			name: "an item with no type",
			body: map[string]any{"category_id": other.ID.String(), "item_id": otherItem.ID.String()},
		},
		{
			name: "a category that does not exist",
			body: map[string]any{"category_id": "22222222-2222-2222-2222-222222222222"},
		},
		{
			name: "a type with no category",
			body: map[string]any{"type_id": otherType.ID.String()},
		},
		{
			name: "an item with no category",
			body: map[string]any{"item_id": otherItem.ID.String()},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := h.do(t, http.MethodPatch, "/api/v1/tickets/"+tk.ID.String(), tc.body)
			body, _ := readAllBody(res)
			res.Body.Close()
			require.Equal(t, http.StatusBadRequest, res.StatusCode,
				"stored a classification that does not hang together: %s", body)
		})
	}

	// And an honest reclassification still works.
	res := h.do(t, http.MethodPatch, "/api/v1/tickets/"+tk.ID.String(), map[string]any{
		"category_id": other.ID.String(),
		"type_id":     otherType.ID.String(),
		"item_id":     otherItem.ID.String(),
	})
	body, _ := readAllBody(res)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "a coherent triple was refused: %s", body)
}

// A refusal says which thing refused.
//
// The three guarded writes report one bit — applied, or not — and the service
// turned every "not" into ErrLastAdmin. So acting on an account that had been
// deleted, or on an id matching nothing at all, came back as "this is the
// only administrator, so it cannot be disabled, demoted or deleted": a
// confident statement about a different account's situation.
//
// Asserted against the service rather than over HTTP. The delete route has
// its own lookup in front of it (the handler reads the account first), which
// answers 404 for a missing row before the guarded write is ever reached — so an
// HTTP test passes whatever the service returns, and the first version of
// this test did exactly that: it went green against the unfixed code.
func TestUserService_ARefusalNamesTheRightReason(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	t.Run("an id that matches nothing is not the last administrator", func(t *testing.T) {
		err := h.userSvc.SoftDelete(ctx, uuid.New(), nil)
		require.ErrorIs(t, err, user.ErrNotFound,
			"a nonexistent account was reported as the only administrator: %v", err)
	})

	t.Run("an account already deleted is gone, not the last administrator", func(t *testing.T) {
		made, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email:       "deleted-refusal-" + uuid.NewString() + "@test.local",
			DisplayName: "Soon Deleted",
			Role:        user.RoleStaff,
			Password:    "a-real-passphrase",
		})
		require.NoError(t, err)
		require.NoError(t, h.userSvc.SoftDelete(ctx, made.ID, nil))

		require.ErrorIs(t, h.userSvc.SoftDelete(ctx, made.ID, nil), user.ErrNotFound,
			"deleting an already-deleted account claimed it was the only administrator")
		require.ErrorIs(t, h.userSvc.Disable(ctx, made.ID, nil), user.ErrNotFound,
			"disabling a deleted account claimed it was the only administrator")
		require.ErrorIs(t, h.userSvc.SetRole(ctx, made.ID, user.RoleAdmin, nil), user.ErrNotFound,
			"promoting a deleted account claimed it was the only administrator")
	})

	// And the real last-administrator case still says so, or this would trade
	// one wrong message for another.
	t.Run("the actual last administrator still says so", func(t *testing.T) {
		require.ErrorIs(t, h.userSvc.SetRole(ctx, h.adminID, user.RoleUser, nil), user.ErrLastAdmin)
	})
}
