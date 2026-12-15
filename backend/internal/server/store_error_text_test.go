package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/cannedresponse"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// errDriver reads like what a database driver says: it names a table and a
// driver. None of it is for the caller.
var errDriver = errors.New(`pq: relation "secret_internal_table" does not exist`)

// The fakes embed the interface and override only what the handlers reach, so
// a call to anything else panics on the nil embedded value instead of passing.
type failingTagStore struct{ tag.Store }

func (failingTagStore) ListAll(context.Context) ([]tag.Tag, error)    { return nil, errDriver }
func (failingTagStore) ListActive(context.Context) ([]tag.Tag, error) { return nil, errDriver }
func (failingTagStore) SoftDelete(context.Context, uuid.UUID) error   { return errDriver }
func (failingTagStore) Restore(context.Context, uuid.UUID) error      { return errDriver }
func (failingTagStore) ListForTicket(context.Context, uuid.UUID) ([]tag.Tag, error) {
	return nil, errDriver
}
func (failingTagStore) RemoveFromTicket(context.Context, uuid.UUID, uuid.UUID) error {
	return errDriver
}

type failingCannedStore struct{ cannedresponse.Store }

func (failingCannedStore) List(context.Context) ([]cannedresponse.CannedResponse, error) {
	return nil, errDriver
}
func (failingCannedStore) Delete(context.Context, uuid.UUID) error { return errDriver }

type stubTicketStore struct{ ticket.Store }

func (stubTicketStore) GetByID(_ context.Context, id uuid.UUID) (ticket.Ticket, error) {
	return ticket.Ticket{ID: id, CategoryID: uuid.New()}, nil
}

// A store failure is a 500 that says nothing of the store. The tag and canned
// response handlers sent err.Error() as the message, so a driver's text (table
// names, constraint names) reached whoever asked. The code stays, because the
// API description documents it; the detail goes to the log.
func TestStoreFailure_DoesNotLeakDriverText(t *testing.T) {
	s := &Server{
		tags:            tag.NewService(failingTagStore{}),
		cannedResponses: cannedresponse.NewService(failingCannedStore{}),
		tickets:         ticket.NewService(stubTicketStore{}, nil, nil, nil, nil, nil),
	}
	cases := []struct {
		name     string
		handler  http.HandlerFunc
		method   string
		params   map[string]string
		ticket   bool
		wantCode string
	}{
		{"list tags", s.handleAdminListTags, http.MethodGet, nil, false, "list_failed"},
		{"delete tag", s.handleAdminDeleteTag, http.MethodDelete, map[string]string{"id": uuid.NewString()}, false, "delete_failed"},
		{"restore tag", s.handleAdminRestoreTag, http.MethodPost, map[string]string{"id": uuid.NewString()}, false, "restore_failed"},
		{"list active tags", s.handleListActiveTags, http.MethodGet, nil, false, "list_failed"},
		{"list ticket tags", s.handleListTicketTags, http.MethodGet, nil, true, "list_failed"},
		{"remove ticket tag", s.handleRemoveTicketTag, http.MethodDelete, map[string]string{"tagId": uuid.NewString()}, true, "remove_failed"},
		{"list canned responses", s.handleAdminListCannedResponses, http.MethodGet, nil, false, "list_failed"},
		{"delete canned response", s.handleAdminDeleteCannedResponse, http.MethodDelete, map[string]string{"id": uuid.NewString()}, false, "delete_failed"},
		{"list ticket canned responses", s.handleListTicketCannedResponses, http.MethodGet, nil, true, "list_failed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rc := chi.NewRouteContext()
			for k, v := range c.params {
				rc.URLParams.Add(k, v)
			}
			ctx := context.WithValue(context.Background(), chi.RouteCtxKey, rc)
			if c.ticket {
				ctx = context.WithValue(ctx, ticketIDKey{}, uuid.New())
			}
			req := httptest.NewRequest(c.method, "/", nil).WithContext(ctx)
			rr := httptest.NewRecorder()

			c.handler(rr, req)

			require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
			var got struct {
				Error struct{ Code string }
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
			require.Equal(t, c.wantCode, got.Error.Code)
			require.False(t, strings.Contains(rr.Body.String(), "secret_internal_table") ||
				strings.Contains(rr.Body.String(), "pq:"),
				"the response carries the store's text: %s", rr.Body.String())
		})
	}
}
