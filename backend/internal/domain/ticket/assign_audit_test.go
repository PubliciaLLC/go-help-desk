package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The feed answers "who was this given to?" from the entry's before and after,
// so an assignment a person makes records both, as routing and the deletion of an
// account do.
func TestAssign_TheAuditEntrySaysWhoTheTicketWentTo(t *testing.T) {
	h := newHarness(t)
	id := h.seedOpen().ID
	ann, bob, group := uuid.New(), uuid.New(), uuid.New()
	actor := ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}

	for _, step := range []struct {
		action              string
		person, group       *uuid.UUID
		personWas, groupWas any
	}{
		{"assigned", &ann, nil, nil, nil},
		{"assigned", &bob, &group, ann.String(), nil},
		{"unassigned", nil, nil, bob.String(), group.String()},
	} {
		h.auditStore.entries = nil
		_, err := h.svc.Assign(context.Background(), id, step.person, step.group, actor)
		require.NoError(t, err)

		require.NotEmpty(t, h.auditStore.entries)
		e := h.auditStore.entries[0]
		require.Equal(t, step.action, e.Action)
		require.Equal(t, step.personWas, e.Before["assignee_user_id"])
		require.Equal(t, step.groupWas, e.Before["assignee_group_id"])
		require.Equal(t, orNil(step.person), e.After["assignee_user_id"])
		require.Equal(t, orNil(step.group), e.After["assignee_group_id"])
	}
}

func orNil(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}
