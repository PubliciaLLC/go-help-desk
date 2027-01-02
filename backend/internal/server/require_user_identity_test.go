package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// requireUserIdentity is the refusal for a credential that arrives with no user
// (DESIGN, the OAuth service-user section). No route reaches it today, so the
// sweep does not see it act; this pins it directly.
func TestRequireUserIdentity(t *testing.T) {
	cases := []struct {
		name  string
		actor *authmw.Actor
		want  bool
	}{
		{"no actor", nil, false},
		{"an actor with the nil user id", &authmw.Actor{UserID: uuid.Nil}, false},
		{"an actor with a user", &authmw.Actor{UserID: uuid.New()}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			if tc.actor != nil {
				r = r.WithContext(authmw.WithActor(r.Context(), tc.actor))
			}
			w := httptest.NewRecorder()

			require.Equal(t, tc.want, (&Server{}).requireUserIdentity(w, r))
			if tc.want {
				require.Empty(t, w.Body.String(), "a user is let through and nothing is written")
				return
			}
			require.Equal(t, http.StatusForbidden, w.Code)
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), w.Body.String())
			require.Equal(t, "user_identity_required", body.Error.Code)
		})
	}
}
