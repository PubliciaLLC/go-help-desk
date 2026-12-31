package ticket

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckStatusColor(t *testing.T) {
	for _, c := range []string{"", "#fff", "#3b82f6", "#3B82F6"} {
		require.NoError(t, checkStatusColor(c), "%q", c)
	}
	for _, c := range []string{"red", "#ffff", "#3b82f6;", "#3b82f6\n", "url(x)", "3b82f6"} {
		require.ErrorIs(t, checkStatusColor(c), ErrValidation, "%q", c)
	}
}
