package sla_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// One policy per priority and category, "any" being a value like the others.
func TestSLAService_ASecondPolicyForTheSamePlaceIsRefused(t *testing.T) {
	ctx := context.Background()
	high, low := ticket.PriorityHigh, ticket.PriorityLow
	cat, other := uuid.New(), uuid.New()
	policy := func(p *ticket.Priority, c *uuid.UUID) sla.Policy {
		return sla.Policy{Name: "P", Priority: p, CategoryID: c, ResponseTargetMin: 60, ResolutionTargetMin: 480}
	}
	places := map[string]sla.Policy{
		"priority and category": policy(&high, &cat),
		"priority only":         policy(&high, nil),
		"category only":         policy(nil, &cat),
		"catch-all":             policy(nil, nil),
	}
	for name, place := range places {
		t.Run(name, func(t *testing.T) {
			svc := sla.NewService(newFakeSLAStore(), nil)
			_, err := svc.CreatePolicy(ctx, place)
			require.NoError(t, err)
			_, err = svc.CreatePolicy(ctx, place)
			require.ErrorIs(t, err, sla.ErrPolicyExists)

			moved, err := svc.CreatePolicy(ctx, policy(&low, &other))
			require.NoError(t, err)
			moved.Priority, moved.CategoryID = place.Priority, place.CategoryID
			require.ErrorIs(t, svc.UpdatePolicy(ctx, moved), sla.ErrPolicyExists)
		})
	}

	t.Run("the four places do not collide with each other", func(t *testing.T) {
		svc := sla.NewService(newFakeSLAStore(), nil)
		for name, place := range places {
			_, err := svc.CreatePolicy(ctx, place)
			require.NoError(t, err, name)
		}
	})
}

// Two policies for one place could be saved before 1.3.0. Either can still be
// edited where it stands, and moved away.
func TestSLAService_ADuplicateFromBeforeCanStillBeEdited(t *testing.T) {
	ctx := context.Background()
	high := ticket.PriorityHigh
	store := newFakeSLAStore()
	svc := sla.NewService(store, nil)
	first := sla.Policy{ID: uuid.New(), Name: "A", ResponseTargetMin: 60, ResolutionTargetMin: 60}
	second := sla.Policy{ID: uuid.New(), Name: "B", ResponseTargetMin: 60, ResolutionTargetMin: 10080}
	require.NoError(t, store.CreatePolicy(ctx, first))
	require.NoError(t, store.CreatePolicy(ctx, second))

	for _, p := range []sla.Policy{first, second} {
		p.Name += " renamed"
		require.NoError(t, svc.UpdatePolicy(ctx, p))
	}
	second.Priority = &high
	require.NoError(t, svc.UpdatePolicy(ctx, second))
	second.Priority = nil
	require.ErrorIs(t, svc.UpdatePolicy(ctx, second), sla.ErrPolicyExists, "it left, so it cannot come back")
}
