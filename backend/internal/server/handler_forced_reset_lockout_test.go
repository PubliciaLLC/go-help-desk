package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
)

// A #453 password_reset_required refusal is a RIGHT password, so it is not a
// failed guess: it must not be counted against the address's sign-in budget,
// and it must not clear failures that were already counted (only a completed
// sign-in does that). Both halves are pinned here, with and without email, since
// with email on the same refusal also queues a reset link and charges the
// separate forgot-password budget, which must stay a separate counter.
func TestLogin_ForcedResetRefusalLeavesTheLockoutCounterAlone(t *testing.T) {
	const (
		budget = 3
		wrong  = "wrong"
		forced = "forced" // the right password, past its grace: 403 password_reset_required
	)
	cases := []struct {
		name  string
		steps []string
		want  []int
	}{
		{
			name:  "forced refusals spend no budget",
			steps: []string{forced, forced, forced, forced, forced, wrong, wrong, wrong, wrong},
			want: []int{
				http.StatusForbidden, http.StatusForbidden, http.StatusForbidden, http.StatusForbidden, http.StatusForbidden,
				http.StatusUnauthorized, http.StatusUnauthorized, http.StatusUnauthorized, http.StatusTooManyRequests,
			},
		},
		{
			name:  "a forced refusal does not clear earlier failures",
			steps: []string{wrong, wrong, forced, wrong, wrong},
			want: []int{
				http.StatusUnauthorized, http.StatusUnauthorized, http.StatusForbidden,
				http.StatusUnauthorized, http.StatusTooManyRequests,
			},
		},
	}
	for _, email := range []struct {
		name   string
		mutate func(*config.Config)
	}{
		{"email off", nil},
		{"email on", emailOn},
	} {
		for _, tc := range cases {
			t.Run(email.name+"/"+tc.name, func(t *testing.T) {
				h, cleanup := newHarnessCfg(t, budget, "", email.mutate)
				defer cleanup()
				withExpiry(t, h, 31) // the seeded user's hash is now past its grace
				s := &session{h: h}

				var got []int
				for _, step := range tc.steps {
					password := "password"
					if step == wrong {
						password = "not-the-password"
					}
					res, _ := postSignIn(t, h, s, map[string]any{"email": "user@test.local", "password": password})
					got = append(got, res.StatusCode)
				}
				require.Equal(t, tc.want, got)
			})
		}
	}
}
