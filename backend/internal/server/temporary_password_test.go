package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// CSV import with generated passwords (#876), from the import to the sign-in.

type accountMail struct {
	to, password string
	expiresAt    time.Time
	sso          bool
}

// sendWelcomeRows runs the queued account-created rows through the step the
// worker runs, and returns what it would have mailed.
func sendWelcomeRows(t *testing.T, h *harness) []accountMail {
	t.Helper()
	var sent []accountMail
	step := notify.AccountCreatedStep(h.userSvc,
		func(_ context.Context, to string, sso bool) error {
			sent = append(sent, accountMail{to: to, sso: sso})
			return nil
		},
		notify.TemporaryPasswords{
			SAMLRequired: h.adminSvc.ReadSAMLEnabled,
			Issue:        h.userSvc.IssueTemporaryPassword,
			Send: func(_ context.Context, to, password string, expiresAt time.Time) error {
				sent = append(sent, accountMail{to: to, password: password, expiresAt: expiresAt})
				return nil
			},
		})
	for _, raw := range welcomeEvents(t, h) {
		ev, err := notification.DecodeEvent([]byte(raw))
		require.NoError(t, err)
		require.NoError(t, step(context.Background(), ev))
	}
	return sent
}

// importGenerated imports one account in generate mode and mails it.
func importGenerated(t *testing.T, h *harness, s *session, email string) (uuid.UUID, accountMail) {
	t.Helper()
	status, body := postImport(t, s, importURL+"?password_mode=generate", "text/csv", importCSV(email))
	require.Equal(t, http.StatusOK, status, "body: %s", body)
	u, err := h.userSvc.GetByEmail(context.Background(), email)
	require.NoError(t, err)
	require.Empty(t, u.PasswordHash, "the request hashes nothing")
	require.True(t, u.FirstPasswordAllowed)
	sent := sendWelcomeRows(t, h)
	require.Len(t, sent, 1)
	require.Equal(t, email, sent[0].to)
	return u.ID, sent[0]
}

func expiryOf(t *testing.T, h *harness, id uuid.UUID) *time.Time {
	t.Helper()
	u, err := h.userSvc.GetByIDAdmin(context.Background(), id)
	require.NoError(t, err)
	return u.TemporaryPasswordExpiresAt
}

func expireNow(t *testing.T, h *harness, id uuid.UUID) {
	t.Helper()
	_, err := h.tx.Exec(`UPDATE users SET temporary_password_expires_at = now() - interval '1 minute' WHERE id = $1`, id)
	require.NoError(t, err)
}

func TestTemporaryPassword_SignInAndChangeIt(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	const email = "temp@test.local"
	id, mail := importGenerated(t, h, adminSession(t, h), email)

	stored := expiryOf(t, h, id)
	require.NotNil(t, stored)
	require.True(t, stored.Equal(mail.expiresAt), "the row %s and the mail %s agree", stored, mail.expiresAt)
	require.NotContains(t, h.rawAudit(t, id), mail.password)
	require.Equal(t, "temporary_password_issued", h.entriesFor(t, "user", id)[0].Action)
	require.Empty(t, sendWelcomeRows(t, h), "a row run again mails nobody: the account has its password")

	s := &session{h: h}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{"email": email, "password": mail.password})
	require.Equal(t, http.StatusOK, res.StatusCode, "%s", body)
	u, err := h.userSvc.GetByID(context.Background(), id)
	require.NoError(t, err)
	require.True(t, u.MustChangePassword)

	res, body = s.send(t, http.MethodPatch, "/api/v1/me/password",
		map[string]any{"current_password": mail.password, "new_password": "my-own-password-now"})
	require.Less(t, res.StatusCode, 300, "%s", body)
	require.Nil(t, expiryOf(t, h, id))
}

// After the expiry the right password gets a reset link instead of a session,
// and the link's redeem clears the expiry.
func TestTemporaryPassword_ExpiredIsRefusedAndALinkSent(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	const email = "late@test.local"
	id, mail := importGenerated(t, h, adminSession(t, h), email)
	expireNow(t, h, id)

	res, body := passwordSignIn(t, h, email, "not-the-password")
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, body)
	require.Empty(t, h.resetMail.sent)

	res, body = passwordSignIn(t, h, email, mail.password)
	require.Equal(t, http.StatusForbidden, res.StatusCode, body)
	require.Equal(t, "password_reset_required", bodyErrorCode(body))
	require.Contains(t, body, "Your temporary password has expired. We have emailed you a link to choose a new password.")

	reset, resetBody := resetPassword(t, h, h.resetMail.latest(t).token, "a-brand-new-password")
	require.Equal(t, http.StatusNoContent, reset.StatusCode, resetBody)
	require.Nil(t, expiryOf(t, h, id))
	res, body = passwordSignIn(t, h, email, "a-brand-new-password")
	require.Equal(t, http.StatusOK, res.StatusCode, body)
}

func TestTemporaryPassword_ExpiredMessages(t *testing.T) {
	t.Run("the link could not be queued", func(t *testing.T) {
		h, cleanup := harnessWithEmail(t)
		defer cleanup()
		id, mail := importGenerated(t, h, adminSession(t, h), "queue@test.local")
		expireNow(t, h, id)
		countResets(h).err = context.DeadlineExceeded
		_, body := passwordSignIn(t, h, "queue@test.local", mail.password)
		require.Contains(t, body, "Your temporary password has expired. We could not send a reset link just now. Try again in a minute, or ask an administrator.")
	})
	t.Run("email off, and an administrator is not exempt", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		ctx := context.Background()
		hash, err := h.userSvc.HashPassword("temporary-pass")
		require.NoError(t, err)
		_, err = h.tx.ExecContext(ctx, `UPDATE users SET password_hash = $2, must_change_password = true,
			temporary_password_expires_at = now() - interval '1 minute' WHERE id = $1`, h.adminID, hash)
		require.NoError(t, err)
		res, body := passwordSignIn(t, h, "admin@test.local", "temporary-pass")
		require.Equal(t, http.StatusForbidden, res.StatusCode, body)
		require.Contains(t, body, "Your temporary password has expired. Ask an administrator to set a new one.")
	})
}

func TestTemporaryPassword_AnAdministratorsResetClearsTheExpiry(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	s := adminSession(t, h)
	id, _ := importGenerated(t, h, s, "reset@test.local")
	res, body := s.send(t, http.MethodPost, "/api/v1/admin/users/"+id.String()+"/password",
		map[string]any{"new_password": "set-by-an-admin"})
	require.Less(t, res.StatusCode, 300, "%s", body)
	require.Nil(t, expiryOf(t, h, id))
}

// Require SAML turned on between the import and the send: the single sign-on
// mail goes, and no password is made.
func TestTemporaryPassword_RequireSAMLAtSendTime(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	status, body := postImport(t, adminSession(t, h), importURL+"?password_mode=generate", "text/csv", importCSV("saml@test.local"))
	require.Equal(t, http.StatusOK, status, "%s", body)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
	require.Equal(t, []accountMail{{to: "saml@test.local", sso: true}}, sendWelcomeRows(t, h))
	u, err := h.userSvc.GetByEmail(context.Background(), "saml@test.local")
	require.NoError(t, err)
	require.Empty(t, u.PasswordHash)
}

// Somebody who chose a password through Forgot password before the mail went is
// left alone.
func TestTemporaryPassword_NotIssuedOverAChosenOne(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	const email = "first-own@test.local"
	status, body := postImport(t, adminSession(t, h), importURL+"?password_mode=generate", "text/csv", importCSV(email))
	require.Equal(t, http.StatusOK, status, "%s", body)
	st, answer := forgot(t, h, email)
	require.Equal(t, http.StatusAccepted, st, answer)
	reset, resetBody := resetPassword(t, h, h.resetMail.latest(t).token, "a-brand-new-password")
	require.Equal(t, http.StatusNoContent, reset.StatusCode, resetBody)

	require.Empty(t, sendWelcomeRows(t, h))
	res, b := passwordSignIn(t, h, email, "a-brand-new-password")
	require.Equal(t, http.StatusOK, res.StatusCode, b)
}

// The preview offers generate only where its password could be used and sent.
func TestTemporaryPassword_PreviewOffersGenerate(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	s := adminSession(t, h)
	got := previewImport(t, s, importCSV("p@test.local"))
	require.True(t, got.PasswordModes[string(user.PasswordGenerate)].Available)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
	got = previewImport(t, s, importCSV("p@test.local"))
	require.False(t, got.PasswordModes[string(user.PasswordGenerate)].Available)
	require.NotEmpty(t, got.PasswordModes[string(user.PasswordGenerate)].Why)
}

// Changing the address issues a new temporary password to the new one: the old
// one stops signing in and its session ends.
func TestTemporaryPassword_ChangingTheAddressIssuesANewOne(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	const email, moved = "before@test.local", "after@test.local"
	admin := adminSession(t, h)
	id, mail := importGenerated(t, h, admin, email)

	holder := &session{h: h}
	res, body := holder.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{"email": email, "password": mail.password})
	require.Equal(t, http.StatusOK, res.StatusCode, "%s", body)
	// A live session, held to the password change.
	res, body = holder.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "%s", body)

	res, body = admin.send(t, http.MethodPatch, "/api/v1/admin/users/"+id.String(), map[string]any{"email": moved})
	require.Equal(t, http.StatusOK, res.StatusCode, "%s", body)

	res, body = holder.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "%s", body)
	for _, address := range []string{email, moved} {
		res, text := passwordSignIn(t, h, address, mail.password)
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, text)
	}
	require.Nil(t, expiryOf(t, h, id))

	sent := sendWelcomeRows(t, h)
	require.Len(t, sent, 1)
	require.Equal(t, moved, sent[0].to)
	require.NotEqual(t, mail.password, sent[0].password)
	res, text := passwordSignIn(t, h, moved, sent[0].password)
	require.Equal(t, http.StatusOK, res.StatusCode, text)
}

// A mail still queued goes to the address the account has when it is sent.
func TestTemporaryPassword_AQueuedMailGoesToTheCurrentAddress(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	admin := adminSession(t, h)
	status, body := postImport(t, admin, importURL+"?password_mode=generate", "text/csv", importCSV("queued@test.local"))
	require.Equal(t, http.StatusOK, status, "%s", body)
	u, err := h.userSvc.GetByEmail(context.Background(), "queued@test.local")
	require.NoError(t, err)
	require.NoError(t, h.userSvc.UpdateProfile(context.Background(), u.ID, "current@test.local", u.DisplayName))

	sent := sendWelcomeRows(t, h)
	require.Len(t, sent, 1)
	require.Equal(t, "current@test.local", sent[0].to)
}
