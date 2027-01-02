package server

import (
	"context"
	"encoding/gob"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// racingHooks is a hook store in which the row changes between the handler's
// first read and its write, which is what two concurrent edits look like to the
// one that loses the race. GetWebhook answers what the request saw first; the
// write is handed what the (locked) row holds by then.
type racingHooks struct {
	AuthStoreIface
	seenFirst authstore.WebhookConfig // what the handler's early read returns
	lockedNow authstore.WebhookConfig // what the write finds under the lock
	written   *authstore.WebhookConfig
}

func (r *racingHooks) GetWebhook(context.Context, uuid.UUID) (authstore.WebhookConfig, error) {
	if r.written != nil {
		return *r.written, nil
	}
	return r.seenFirst, nil
}

func (r *racingHooks) UpdateWebhookAudited(_ context.Context, _ uuid.UUID, mutate func(authstore.WebhookConfig) (authstore.WebhookConfig, *audit.Entry, error)) error {
	after, _, err := mutate(r.lockedNow)
	if err != nil {
		return err
	}
	r.written = &after
	return nil
}

// A PATCH is built on the hook as the write finds it, not on the one the request
// read first (review Opus S1): through the handler, with a session that has not
// proved itself lately.
func TestWebhookUpdate_IsBuiltOnTheLockedRow(t *testing.T) {
	gob.Register(auth.SessionData{})
	cookies := sessions.NewCookieStore([]byte("0123456789abcdef0123456789abcdef"))
	admin := uuid.New()
	sessionFor := func(t *testing.T, provedAt time.Time) *http.Cookie {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		sess, err := cookies.New(req, auth.SessionName)
		require.NoError(t, err)
		sess.Values[auth.SessionDataKey] = auth.SessionData{UserID: admin, Role: user.RoleAdmin, MFAPassed: true, ProvedAt: provedAt}
		require.NoError(t, cookies.Save(req, rec, sess))
		return rec.Result().Cookies()[0]
	}

	const old, moved = "https://8.8.8.8/old", "https://8.8.4.4/moved"
	key := uuid.New()
	hookID := uuid.New()
	patch := func(t *testing.T, hooks *racingHooks, c *http.Cookie, body string) *httptest.ResponseRecorder {
		t.Helper()
		s := &Server{authStore: hooks}
		mux := chi.NewRouter()
		mux.Use(authmw.SessionAuth(cookies))
		mux.Patch("/hooks/{id}", s.handleUpdateWebhook)
		req := httptest.NewRequest(http.MethodPatch, "/hooks/"+hookID.String(), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	// The request read the hook at `old`, tied to a key; a fresh session then
	// moved it to `moved` and unlinked it.
	race := func() *racingHooks {
		return &racingHooks{
			seenFirst: authstore.WebhookConfig{ID: hookID, URL: old, Events: []string{"*"}, Enabled: true, APIKeyID: &key},
			lockedNow: authstore.WebhookConfig{ID: hookID, URL: moved, Events: []string{"*"}, Enabled: true},
		}
	}
	stale := func(t *testing.T) *http.Cookie { return sessionFor(t, time.Now().Add(-20*time.Minute)) }

	t.Run("a stale session's edit of the events does not put the old address or the key link back", func(t *testing.T) {
		hooks := race()
		rec := patch(t, hooks, stale(t), `{"events":["ticket.closed"]}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotNil(t, hooks.written)
		require.Equal(t, moved, hooks.written.URL)
		require.Nil(t, hooks.written.APIKeyID)
		require.Equal(t, []string{"ticket.closed"}, hooks.written.Events)
	})

	t.Run("an address the session saw first, which is a re-point by the time of the write, asks for proof and writes nothing", func(t *testing.T) {
		hooks := race()
		// The whole form, as the SPA sends it: the address it read, unchanged as far
		// as that session knew, so the early read lets it through.
		rec := patch(t, hooks, stale(t), `{"url":"`+old+`","events":["ticket.closed"]}`)
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		var out struct{ Error struct{ Code string } }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.Equal(t, "reauth_required", out.Error.Code)
		require.Nil(t, hooks.written, "nothing was written")
	})

	t.Run("a fresh session's whole-form save is its own choice of address", func(t *testing.T) {
		hooks := race()
		rec := patch(t, hooks, sessionFor(t, time.Now()), `{"url":"`+old+`","events":["ticket.closed"]}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, old, hooks.written.URL)
		require.Nil(t, hooks.written.APIKeyID)
	})
}
