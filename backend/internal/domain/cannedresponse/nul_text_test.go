package cannedresponse_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/cannedresponse"
)

// A NUL in a canned response's name or body is ErrValidation on create and on
// update: Postgres cannot store the character (J5).
func TestService_NULInNameOrBodyIsErrValidation(t *testing.T) {
	ctx := context.Background()
	svc := cannedresponse.NewService(newFakeStore())
	cr, err := svc.Create(ctx, "C1", "body", nil, nil, 0)
	require.NoError(t, err)

	cases := map[string]func() error{
		"create name": func() error { _, err := svc.Create(ctx, "a\x00b", "body", nil, nil, 0); return err },
		"create body": func() error { _, err := svc.Create(ctx, "C2", "a\x00b", nil, nil, 0); return err },
		"update name": func() error { x := cr; x.Name = "a\x00b"; _, err := svc.Update(ctx, x); return err },
		"update body": func() error { x := cr; x.Body = "a\x00b"; _, err := svc.Update(ctx, x); return err },
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, call(), cannedresponse.ErrValidation)
		})
	}
}
