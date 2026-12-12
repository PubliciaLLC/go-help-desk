package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The capability table's refusals reach the caller as the API's own 403s: the
// words are the table cell's when it has some, and the generic sentence the
// ticket service's ErrForbidden gets when it has none (DC2). A refusal that
// fell through would be a 500 for a boundary working as designed.
func TestHandleError_CapabilityErrors(t *testing.T) {
	const generic = "you do not have permission to perform this action"
	sessionWords := authmw.SessionRequiredMessage

	cases := []struct {
		name     string
		err      error
		wantCode string
		wantMsg  string
	}{
		{"bare ErrForbidden", capability.ErrForbidden, "forbidden", generic},
		{"refusal without words", capability.Refusal{Cap: "ticket.close", Err: capability.ErrForbidden}, "forbidden", generic},
		{"refusal with words", capability.Refusal{Cap: "ticket.close", Err: capability.ErrForbidden, Msg: "only admins can close tickets"},
			"forbidden", "only admins can close tickets"},
		{"refusal with words, wrapped", fmt.Errorf("closing: %w", capability.Refusal{Cap: "ticket.reopen_closed", Err: capability.ErrForbidden,
			Msg: "users cannot directly reopen tickets"}), "forbidden", "users cannot directly reopen tickets"},
		{"bare ErrSessionRequired", capability.ErrSessionRequired, "session_required", sessionWords},
		{"session-only refusal", capability.Refusal{Cap: "account.api_keys.create", Err: capability.ErrSessionRequired}, "session_required", sessionWords},
		{"session-only refusal with words", capability.Refusal{Cap: "x", Err: capability.ErrSessionRequired, Msg: "ours"}, "session_required", "ours"},
		{"ticket.ErrForbidden is unchanged", ticket.ErrForbidden, "forbidden", generic},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handleError(rec, c.err)
			require.Equal(t, http.StatusForbidden, rec.Code)
			var body struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, c.wantCode, body.Error.Code)
			require.Equal(t, c.wantMsg, body.Error.Message)
		})
	}
}
