package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// Each row is a claim Postgres cannot store. Every path that looks up or writes
// the subject or the name must answer invalid_id_token, with no ERROR line and
// nothing changed (J1). Each row has its own harness: a failed write aborts the
// transaction, so the first answer is the only one a harness can be asked for.
func TestOIDCCallback_ANULInTheSubjectOrNameIsInvalidIDToken(t *testing.T) {
	t.Run("adopt existing local account, name NUL", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		victim, ok := findUser(t, oh.harness, "user@test.local")
		require.True(t, ok)
		logs := captureSignInLog(t)

		resp := oh.login(t, fakeOIDCClaims{
			Subject: "adopt-sub", Email: "user@test.local", EmailVerified: true, Name: "A\x00B",
		})

		requireLoginRefused(t, oh.harness, resp, "invalid_id_token")
		after, _ := findUser(t, oh.harness, "user@test.local")
		require.Equal(t, victim.DisplayName, after.DisplayName)
		require.Empty(t, after.OIDCSubject, "a refused sign-in must not link the subject")
		require.NotContains(t, logs.String(), "level=ERROR")
	})

	t.Run("returning account, name NUL", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		first := oh.login(t, fakeOIDCClaims{
			Subject: "ret-sub", Email: "ret@test.local", EmailVerified: true, Name: "A B",
		})
		first.Body.Close()
		require.Equal(t, http.StatusSeeOther, first.StatusCode)
		logs := captureSignInLog(t)

		resp := oh.login(t, fakeOIDCClaims{
			Subject: "ret-sub", Email: "ret@test.local", EmailVerified: true, Name: "A\x00B",
		})

		requireLoginRefused(t, oh.harness, resp, "invalid_id_token")
		stored, ok := findUser(t, oh.harness, "ret@test.local")
		require.True(t, ok)
		require.Equal(t, "A B", stored.DisplayName)
		require.NotContains(t, logs.String(), "level=ERROR")
	})

	t.Run("first sign-in, subject NUL", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		logs := captureSignInLog(t)

		resp := oh.login(t, fakeOIDCClaims{
			Subject: "s\x001", Email: "fresh-sub@test.local", EmailVerified: true, Name: "Fresh",
		})

		requireLoginRefused(t, oh.harness, resp, "invalid_id_token")
		_, ok := findUser(t, oh.harness, "fresh-sub@test.local")
		require.False(t, ok, "a subject the database cannot store must not create an account")
		require.NotContains(t, logs.String(), "level=ERROR")
	})

	t.Run("adopt existing local account, subject NUL", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		logs := captureSignInLog(t)

		resp := oh.login(t, fakeOIDCClaims{
			Subject: "a\x002", Email: "user@test.local", EmailVerified: true, Name: "User",
		})

		requireLoginRefused(t, oh.harness, resp, "invalid_id_token")
		after, _ := findUser(t, oh.harness, "user@test.local")
		require.Empty(t, after.OIDCSubject)
		require.NotContains(t, logs.String(), "level=ERROR")
	})

	t.Run("require SAML on, subject NUL", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		require.NoError(t, oh.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
		logs := captureSignInLog(t)

		resp := oh.login(t, fakeOIDCClaims{
			Subject: "s\x004", Email: "saml-on@test.local", EmailVerified: true, Name: "Saml",
		})

		requireLoginRefused(t, oh.harness, resp, "invalid_id_token")
		require.NotContains(t, logs.String(), "level=ERROR")
	})

	t.Run("re-authentication, subject NUL", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		cookies := oh.signedInViaOIDC(t)
		loc, cookies, _ := oh.reauthStart(t, cookies, "?reauth=1")
		logs := captureSignInLog(t)

		res := oh.finishWith(t, loc, cookies, fakeOIDCClaims{
			Subject: "reauth-sub\x00", Email: ssoClaims.Email, EmailVerified: true,
			Name: ssoClaims.Name, AuthTime: time.Now().Add(-time.Minute),
		})

		require.Equal(t, http.StatusSeeOther, res.StatusCode)
		require.Equal(t, "/login?error=invalid_id_token", res.Header.Get("Location"))
		require.NotContains(t, logs.String(), "level=ERROR")
	})

	t.Run("re-authentication, name NUL", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		cookies := oh.signedInViaOIDC(t)
		loc, cookies, _ := oh.reauthStart(t, cookies, "?reauth=1")
		logs := captureSignInLog(t)

		res := oh.finishWith(t, loc, cookies, fakeOIDCClaims{
			Subject: ssoClaims.Subject, Email: ssoClaims.Email, EmailVerified: true,
			Name: "Re\x00", AuthTime: time.Now().Add(-time.Minute),
		})

		require.Equal(t, http.StatusSeeOther, res.StatusCode)
		require.Equal(t, "/login?error=invalid_id_token", res.Header.Get("Location"))
		require.NotContains(t, logs.String(), "level=ERROR")
	})
}
