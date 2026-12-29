package server_test

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/outboxstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// Mail the worker gave up on can be queued again by an administrator (content-6).

const resendFailedPath = "/api/v1/admin/email/resend-failed"

func failedMail(t *testing.T, h *harness, event []byte) uuid.UUID {
	t.Helper()
	store := outboxstore.New(h.q)
	id := uuid.New()
	require.NoError(t, store.Enqueue(context.Background(), id, "email", event))
	require.NoError(t, store.Fail(context.Background(), id, "gave up"))
	return id
}

func failedMailCount(t *testing.T, h *harness) int64 {
	t.Helper()
	n, err := outboxstore.New(h.q).CountFailedEmail(context.Background())
	require.NoError(t, err)
	return n
}

func resendAudit(t *testing.T, h *harness) []audit.Entry {
	t.Helper()
	entries, err := h.auditStore.ListByEntity(context.Background(), "email",
		uuid.NewSHA1(uuid.NameSpaceOID, []byte("email:failed")), 50, 0)
	require.NoError(t, err)
	return entries
}

func failedCountWarning(t *testing.T, h *harness) int {
	t.Helper()
	res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var w struct {
		Email struct {
			FailedCount *int `json:"failed_count"`
		} `json:"email"`
	}
	decodeJSON(t, res, &w)
	require.NotNil(t, w.Email.FailedCount, "failed_count is always present")
	return *w.Email.FailedCount
}

func TestResendFailedEmail_QueuesOnceAndIsAudited(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	failedMail(t, h, []byte(`{"type":"ticket.created"}`))
	failedMail(t, h, []byte(`{"type":"ticket.created"}`))
	require.Equal(t, 2, failedCountWarning(t, h))

	call := func() string {
		res := h.doAsAdminSession(t, http.MethodPost, resendFailedPath, nil)
		b, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		return string(b)
	}
	require.JSONEq(t, `{"queued":2}`, call())
	require.Zero(t, failedMailCount(t, h))
	require.Zero(t, failedCountWarning(t, h))

	require.JSONEq(t, `{"queued":0}`, call())
	entries := resendAudit(t, h)
	require.Len(t, entries, 1, "a call that queued nothing writes no entry")
	require.Equal(t, "failed_email_requeued", entries[0].Action)
	require.Equal(t, map[string]any{"count": float64(2)}, entries[0].After)
}

func TestResendFailedEmail_OnlyASignedInAdministrator(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	failedMail(t, h, []byte(`{"type":"ticket.created"}`))

	res := h.doAsAdmin(t, http.MethodPost, resendFailedPath, nil) // an API key
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	res = h.doSession(t, h.session(t, asStaff), http.MethodPost, resendFailedPath, nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	require.Equal(t, int64(1), failedMailCount(t, h))
	require.Empty(t, resendAudit(t, h))
}

// With email off the dispatcher reports every send as done, and the worker
// would delete the requeued rows as sent.
func TestResendFailedEmail_EmailOffChangesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	failedMail(t, h, []byte(`{"type":"ticket.created"}`))

	res := h.doAsAdminSession(t, http.MethodPost, resendFailedPath, nil)
	b, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusServiceUnavailable, res.StatusCode, string(b))
	require.Equal(t, "email_not_configured", errCode(t, b))
	require.Equal(t, int64(1), failedMailCount(t, h))
	require.Empty(t, resendAudit(t, h))
}

// A requeued mail keeps its queue time, so sending it days later does not remove
// a guest link that a newer mail has delivered since.
func TestResendFailedEmail_AnOldMailLeavesANewerGuestLink(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	ctx := context.Background()
	tk, newer := seedGuestTicket(t, h)
	id := failedMail(t, h, []byte(`{"type":"ticket.created"}`))
	// The harness is one transaction, where now() stands still: date the mail
	// back so it is older than the link above.
	_, err := h.tx.ExecContext(ctx, `UPDATE notification_outbox SET created_at = now() - interval '3 days' WHERE id = $1`, id)
	require.NoError(t, err)

	res := h.doAsAdminSession(t, http.MethodPost, resendFailedPath, nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	rows, err := outboxstore.New(h.q).Claim(ctx, "email", 100, time.Minute)
	require.NoError(t, err)
	var queued time.Time
	for _, r := range rows {
		if r.ID == id {
			queued = r.QueuedAt
		}
	}
	require.False(t, queued.IsZero(), "the requeued mail was not claimed")

	_, ok, err := h.srv.PrepareGuestLink(ctx, notification.Event{TicketID: tk.ID, GuestLink: true, QueuedAt: queued})
	require.NoError(t, err)
	require.True(t, ok)
	_, err = h.ticketSvc.GuestLinkForToken(ctx, newer)
	require.NoError(t, err, "the old mail removed a newer link")
}
