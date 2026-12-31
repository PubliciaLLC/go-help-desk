package mcp

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// Every error whose words REST and MCP share reaches a tool caller in those
// words, never as "<op> failed".
func TestStoreErr_SaysTheSharedWords(t *testing.T) {
	for _, known := range ticket.SharedWordingErrors() {
		text, ok := ticket.SharedWording(known)
		require.True(t, ok)
		require.NotEmpty(t, text)

		res, err := storeErr(context.Background(), "create ticket", fmt.Errorf("wrapped: %w", known))
		require.NoError(t, err)
		got := resultText(t, res)
		require.NotEqual(t, "create ticket failed", got, known)
		require.Contains(t, got, text, known)
	}
}
