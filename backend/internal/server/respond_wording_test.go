package server

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The same errors reach a REST caller in the same words.
func TestHandleError_SaysTheSharedWords(t *testing.T) {
	for _, known := range ticket.SharedWordingErrors() {
		text, _ := ticket.SharedWording(known)
		w := httptest.NewRecorder()
		handleError(w, fmt.Errorf("wrapped: %w", known))
		require.Contains(t, w.Body.String(), text, known)
	}
}
