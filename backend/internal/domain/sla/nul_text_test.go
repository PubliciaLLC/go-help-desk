package sla_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
)

// A NUL in a policy's name is ErrValidation on create and update: Postgres
// cannot store the character (J5).
func TestSLAService_PolicyNameWithANULIsErrValidation(t *testing.T) {
	ctx := context.Background()
	svc := sla.NewService(newFakeSLAStore(), nil)
	created, err := svc.CreatePolicy(ctx, sla.Policy{Name: "P", ResponseTargetMin: 60, ResolutionTargetMin: 480})
	require.NoError(t, err)

	_, err = svc.CreatePolicy(ctx, sla.Policy{Name: "a\x00b", ResponseTargetMin: 60, ResolutionTargetMin: 480})
	require.ErrorIs(t, err, sla.ErrValidation)
	require.Contains(t, err.Error(), "must not contain a NUL character")

	created.Name = "a\x00b"
	require.ErrorIs(t, svc.UpdatePolicy(ctx, created), sla.ErrValidation)
}
