package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The one table that turns a refusal from the upsert into a /login?error= code,
// for both providers. The only difference between them is what a missing subject
// is called: the token or the assertion it came from.
func TestSSORefusalCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		// want is the code for an OIDC caller; for a SAML caller the malformed
		// one is invalid_assertion.
		want string
		ok   bool
	}{
		{"a disabled account", user.ErrUserDisabled, "account_disabled", true},
		{"an account that cannot be linked", user.ErrAccountLinkRefused, "account_link_refused", true},
		{"a missing subject", user.ErrSubjectRequired, "invalid_id_token", true},
		{"no usable email address", user.ErrEmailRequired, "email_not_verified", true},
		{"an email address that is not valid", fmt.Errorf("%w: bad", user.ErrValidation), "invalid_email", true},
		{"a domain that is not allowed", user.ErrDomainNotAllowed, "domain_not_allowed", true},
		{"an address another account holds", user.ErrEmailTaken, "email_taken", true},
		{"a wrapped refusal is still found", fmt.Errorf("upserting: %w", user.ErrUserDisabled), "account_disabled", true},
		{"a fault", errors.New("connection reset"), "", false},
		{"no error at all", nil, "", false},
	}
	for _, tc := range cases {
		for _, provider := range []struct{ name, malformed string }{
			{"oidc", "invalid_id_token"},
			{"saml", "invalid_assertion"},
		} {
			t.Run(tc.name+"/"+provider.name, func(t *testing.T) {
				want := tc.want
				if want == "invalid_id_token" {
					want = provider.malformed
				}
				got, ok := ssoRefusalCode(tc.err, provider.malformed)
				require.Equal(t, tc.ok, ok)
				require.Equal(t, want, got)
			})
		}
	}
}

// A refusal that wraps several sentinels is answered by the first the table
// lists, so the answer does not depend on which caller asks.
func TestSSORefusalCode_AnErrorThatWrapsTwoSentinels(t *testing.T) {
	err := fmt.Errorf("%w: %w", user.ErrUserDisabled, user.ErrValidation)
	got, ok := ssoRefusalCode(err, "invalid_id_token")
	require.True(t, ok)
	require.Equal(t, "account_disabled", got)
}

func TestCapLogText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"short", "access_denied", "access_denied"},
		{"exactly the limit", strings.Repeat("a", logTextMax), strings.Repeat("a", logTextMax)},
		{"one byte over", strings.Repeat("a", logTextMax+1), strings.Repeat("a", logTextMax) + "…"},
		{"a long text", strings.Repeat("b", 1<<20), strings.Repeat("b", logTextMax) + "…"},
		// 'é' is two bytes: after one leading byte, the cut at 200 falls inside the
		// 100th one, and the half character goes.
		{"a cut inside a character", "x" + strings.Repeat("é", 150), "x" + strings.Repeat("é", 99) + "…"},
		{"invalid UTF-8 becomes a question mark", "a\xffb", "a?b"},
		{"control characters become spaces", "a\nb\r\tc\x00d\x7f", "a b  c d "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := capLogText(tc.in)
			require.Equal(t, tc.want, got)
			require.True(t, utf8.ValidString(got))
		})
	}
}

// The cut text is at most the limit plus the ellipsis, which is three bytes.
// DESIGN says so; this pins the number it says.
func TestCapLogText_NeverMoreThanTheLimitPlusTheEllipsis(t *testing.T) {
	for _, in := range []string{
		strings.Repeat("x", 5000),
		strings.Repeat("é", 5000),
		strings.Repeat("€", 5000),          // three bytes each
		strings.Repeat("\U0001F600", 5000), // four bytes each
	} {
		require.LessOrEqual(t, len(capLogText(in)), logTextMax+len("…"))
	}
}

// Re-authentication: the provider must say the person was asked just now, and
// the account must be the one the browser is signed in as. One rule for both
// providers; each passes the lookup of its own subject.
func TestReauthRefusal(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-10 * time.Second)
	stale := now.Add(-time.Hour)
	me := uuid.New()
	someoneElse := uuid.New()
	boom := errors.New("the database is down")

	found := func(id uuid.UUID) func(context.Context) (user.User, error) {
		return func(context.Context) (user.User, error) { return user.User{ID: id}, nil }
	}
	cases := []struct {
		name      string
		held      uuid.UUID
		authnAt   time.Time
		known     func(context.Context) (user.User, error)
		wantCode  string
		wantErr   error
		wantAsked bool // whether the subject was looked up at all
	}{
		{"a fresh proof by the same account", me, fresh, found(me), "", nil, true},
		{"a stale proof", me, stale, found(me), "reauth_not_proved", nil, false},
		{"no proof time at all", me, time.Time{}, found(me), "reauth_not_proved", nil, false},
		{"another account", me, fresh, found(someoneElse), "reauth_wrong_account", nil, true},
		{"a subject nobody holds", me, fresh, func(context.Context) (user.User, error) { return user.User{}, user.ErrNotFound }, "reauth_wrong_account", nil, true},
		{"a lookup that fails", me, fresh, func(context.Context) (user.User, error) { return user.User{}, boom }, "", boom, true},
		{"no signed-in account to compare with", uuid.Nil, fresh, found(someoneElse), "", nil, false},
		{"no signed-in account and a stale proof", uuid.Nil, stale, found(someoneElse), "reauth_not_proved", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asked := false
			known := func(ctx context.Context) (user.User, error) {
				asked = true
				return tc.known(ctx)
			}
			code, err := reauthRefusal(context.Background(), tc.held, tc.authnAt, now, known)
			require.Equal(t, tc.wantCode, code)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.wantAsked, asked)
		})
	}
}
