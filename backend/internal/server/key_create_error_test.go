package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Every refusal the key insert can make has an answer of its own on both create
// routes (they share issueAPIKey): none of them is the 500 an unmapped store
// error becomes. The refusals that need a race to reach, a disabled owner, a
// requester, a changed role, are pinned here because no request can stage them:
// the actor's role is read from the database on every request, so a stale
// cookie never gets as far as the insert.
func TestKeyCreateError_AnswersEveryRefusalOfTheInsert(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"the 26th key", fmt.Errorf("creating API key for x: %w", auth.ErrTooManyKeys), http.StatusConflict, "too_many_keys"},
		{"a requester", fmt.Errorf("creating API key for x: %w", auth.ErrRequesterCannotOwnKey), http.StatusBadRequest, "requester_cannot_own_key"},
		{"a disabled owner", fmt.Errorf("creating API key for x: %w", user.ErrUserDisabled), http.StatusBadRequest, "user_disabled"},
		{"a role that changed", fmt.Errorf("creating API key for x: %w", user.ErrRoleChanged), http.StatusConflict, "conflict"},
		{"an owner who is gone", fmt.Errorf("creating API key for x: %w", user.ErrNotFound), http.StatusNotFound, "not_found"},
		{"anything else is a fault", errors.New("connection reset"), http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			keyCreateError(rec, tc.err)
			require.Equal(t, tc.wantStatus, rec.Code, "body: %s", rec.Body)
			var body struct {
				Error struct{ Code, Message string }
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, tc.wantCode, body.Error.Code)
			if tc.wantCode == "too_many_keys" {
				require.Equal(t, "Revoke a key before creating another; an account holds at most 25.", body.Error.Message)
			}
		})
	}
}
