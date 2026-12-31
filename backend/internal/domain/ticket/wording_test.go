package ticket_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

func TestSharedWording(t *testing.T) {
	for _, known := range ticket.SharedWordingErrors() {
		text, ok := ticket.SharedWording(fmt.Errorf("wrapped: %w", known))
		require.True(t, ok, known)
		require.NotEmpty(t, text, known)
	}
	_, ok := ticket.SharedWording(errors.New("some other fault"))
	require.False(t, ok)
}
