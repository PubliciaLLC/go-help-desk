package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// A hook whose stored secret is sealed is signed with the plaintext, which the
// store reads back for the dispatcher. The receiver recomputes over that secret.
func TestWebhookSignatureV2_SealedSecretSignsWithPlaintext(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()
	ctx := context.Background()
	key, err := atrest.DeriveKey("notify-at-rest-test-session-secret-32")
	require.NoError(t, err)
	as := authstore.New(q).WithKey(key)

	srv, c := newSigCapture(t, 200)
	const plain = "a-signing-secret-of-sixteen-plus"
	wh := authstore.WebhookConfig{
		ID: uuid.New(), URL: srv.URL, Events: []string{"*"}, Enabled: true,
		Secret: plain, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	hooks, err := as.ListEnabledWebhooks(ctx)
	require.NoError(t, err)
	require.Len(t, hooks, 1)

	d := sigDispatcher(srv)
	res, _ := d.post(ctx, hooks[0], []byte(`{"a":1}`), uuid.New(), notification.EventType("ticket.created"))
	require.Equal(t, 200, res.Status)
	require.True(t, verifyV2(plain, c.hdrs[0], c.body[0]), "the receiver verifies with the plaintext secret")
	require.False(t, verifyV2("some-other-signing-secret", c.hdrs[0], c.body[0]))
}

// A hook whose secret cannot be read is paused, and the dispatcher sends it
// nothing: not signed with the wrong key, and not unsigned.
func TestWebhookDispatch_UnreadableSecretNeverSends(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	hook := authstore.WebhookConfig{
		ID: uuid.New(), URL: srv.URL, Events: []string{"*"}, Enabled: true,
		Secret: "", SecretUnreadable: true, Paused: true,
		PausedReason: authstore.SecretUnreadableReason,
	}
	d := NewWebhookDispatcher(fakeWebhookStore{hook}, fixtureBaseURL, quietLog())
	d.client = srv.Client()

	require.NoError(t, d.Dispatch(context.Background(), fixtureReplyEvent(false)))
	require.Never(t, func() bool { return hits.Load() > 0 }, 300*time.Millisecond, 20*time.Millisecond)
}
