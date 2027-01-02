package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/cannedresponse"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/plugin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	"github.com/stretchr/testify/require"
)

// TestHandleError_MapsSentinelsToStatus runs entirely without a database
// (package server, not server_test, so it can call the unexported handleError
// directly): it pins the four sentinels this PR's fixes touch (#276, #277)
// plus the 500 fallthrough, so a reshuffle of their rows in the
// errorAnswers table is caught here instead of only through an integration
// test. It does not cover every sentinel handleError maps — the rest are
// exercised through their own handlers' integration tests. Runs in CI's
// non-DB `go test ./...` step.
func TestHandleError_MapsSentinelsToStatus(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{
			name:       "wrapped ticket.ErrNotClosed maps to 409 (#277, #349)",
			err:        fmt.Errorf("creating follow-up: %w", ticket.ErrNotClosed),
			wantStatus: http.StatusConflict,
		},
		{
			name:       "wrapped ticket.ErrValidation maps to 400",
			err:        fmt.Errorf("no valid reopen target status is configured: %w", ticket.ErrValidation),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "ticket.ErrNotFound (attachment) maps to 404 (#418)",
			err:        fmt.Errorf("getting attachment abc: %w", ticket.ErrNotFound),
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "group.ErrNotFound maps to 404 (#418)",
			err:        fmt.Errorf("group abc: %w", group.ErrNotFound),
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "group.ErrValidation maps to 400 (#418)",
			err:        fmt.Errorf("group name: %w", group.ErrValidation),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "group.ErrInvalidReference maps to 400 (#418)",
			err:        fmt.Errorf("scope reference: %w", group.ErrInvalidReference),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "group.ErrNameTaken maps to 409 (#418)",
			err:        fmt.Errorf("%w: NewName", group.ErrNameTaken),
			wantStatus: http.StatusConflict,
		},
		{
			name:       "auth.ErrNotFound (webhook/API key) maps to 404 (#418)",
			err:        fmt.Errorf("webhook abc: %w", auth.ErrNotFound),
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "plugin.ErrNotFound maps to 404 (#418)",
			err:        fmt.Errorf("plugin abc: %w", plugin.ErrNotFound),
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "category.ErrNotFound maps to 404 (#418)",
			err:        fmt.Errorf("category abc: %w", category.ErrNotFound),
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "category.ErrValidation maps to 400 (#418)",
			err:        fmt.Errorf("category name: %w", category.ErrValidation),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "category.ErrCategoryInUse maps to 409 (#418)",
			err:        fmt.Errorf("%w: attached to 2 tickets", category.ErrCategoryInUse),
			wantStatus: http.StatusConflict,
		},
		{
			name:       "category.ErrTypeInUse maps to 409 (#418)",
			err:        fmt.Errorf("%w: attached to 1 ticket", category.ErrTypeInUse),
			wantStatus: http.StatusConflict,
		},
		{
			name:       "category.ErrItemInUse maps to 409 (#418)",
			err:        fmt.Errorf("%w: attached to 3 tickets", category.ErrItemInUse),
			wantStatus: http.StatusConflict,
		},
		{
			name:       "sla.ErrValidation maps to 400 (#276)",
			err:        sla.ErrValidation,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "sla.ErrUnknownCategory maps to 400 (#276)",
			err:        sla.ErrUnknownCategory,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "an unrecognized error falls through to 500",
			err:        errors.New("boom"),
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handleError(rec, tc.err)
			require.Equal(t, tc.wantStatus, rec.Code)
		})
	}
}

// A COMMIT that failed may have saved the change. The answer says so, so that a
// person or a client looks before repeating it, and it does not show the cause.
func TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved(t *testing.T) {
	const want = "the change may have been saved; check before trying again"
	unknown := fmt.Errorf("committing transaction: %w: %w", ticket.ErrCommitUnknown, errors.New("connection reset"))
	cases := []struct {
		name   string
		answer func(http.ResponseWriter, error)
		err    error
	}{
		{name: "handleError, a ticket create", answer: handleError, err: fmt.Errorf("creating ticket: %w", unknown)},
		{name: "writeDoorError, the create door", answer: writeDoorError, err: fmt.Errorf("creating ticket: %w", unknown)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			tc.answer(rr, tc.err)
			require.Equal(t, http.StatusInternalServerError, rr.Code)
			var body struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body), "body: %s", rr.Body.String())
			require.Equal(t, "outcome_unknown", body.Error.Code)
			require.Equal(t, want, body.Error.Message)
			require.NotContains(t, rr.Body.String(), "connection reset")
		})
	}
}

// TestHandleError_KnownErrors pins the status, code and message of every error
// handleError knows, bare and wrapped. An empty message means the answer carries
// the error's own words. No database.
func TestHandleError_KnownErrors(t *testing.T) {
	const ended = "Your session has ended. Sign in again."
	cases := []struct {
		err     error
		status  int
		code    string
		message string
	}{
		{userstore.ErrNotFound, 404, "not_found", ""},
		{user.ErrNotFound, 404, "not_found", ""},
		{ticketstore.ErrNotFound, 404, "not_found", ""},
		{cannedresponse.ErrNotFound, 404, "not_found", ""},
		{tag.ErrNotFound, 404, "not_found", ""},
		{ticket.ErrStatusNotFound, 404, "not_found", ""},
		{group.ErrNotFound, 404, "not_found", ""},
		{auth.ErrNotFound, 404, "not_found", ""},
		{plugin.ErrNotFound, 404, "not_found", ""},
		{category.ErrNotFound, 404, "not_found", ""},
		{customfield.ErrNotFound, 404, "not_found", ""},
		{sla.ErrNotFound, 404, "not_found", ""},
		{errSessionEnded, 401, "session_ended", ended},
		{fmt.Errorf("sealing setting: %w", admin.ErrSecretKeyChanged), 503, "secret_key_changed", "This server is running with an out-of-date SESSION_SECRET, so it cannot save secrets. An administrator must restart it with the current one."},
		{user.ErrSessionStale, 401, "session_ended", ended},
		{webauthn.ErrSessionStale, 401, "session_ended", ended},
		{user.ErrOwnAccount, 409, "own_account", "Another administrator must change this on your account."},
		{user.ErrExemptNeedsAdmin, 400, "bad_request", "Only an administrator can be exempt from the allowed-domain list."},
		{user.ErrServiceAccount, 409, "service_account", ""},
		{ticket.ErrReplyTooLong, 400, "body_too_long", ""},
		{ticket.ErrFollowerNotEligible, 422, "follower_not_eligible", ""},
		{ticket.ErrInvalidTextFormat, 400, "invalid_format", ""},
		{ticket.ErrValidation, 400, "bad_request", ""},
		{tag.ErrValidation, 400, "bad_request", ""},
		{ticket.ErrNotClosed, 409, "ticket_not_closed", "this applies only to a closed ticket"},
		{ticket.ErrFollowUpExists, 409, "follow_up_exists", "this ticket already has a follow-up"},
		{ticket.ErrReporterDeleted, 409, "reporter_deleted", "the account that reported this ticket has been deleted: restore the account, or open a new ticket"},
		{&ticket.ReopenRefusedError{}, 409, "ticket_closed", ""},
		{ticket.ErrClosed, 409, "ticket_closed", "this ticket is closed"},
		{ticket.ErrReopenWindowClosed, 409, "reopen_window_closed", ticket.ErrReopenWindowClosed.Error()},
		{customfield.ErrValidation, 400, "bad_request", ""},
		{customfield.ErrConflict, 409, "conflict", ""},
		{customfield.ErrInvalidReference, 400, "invalid_reference", ""},
		{customfield.ErrForbidden, 403, "forbidden", ""},
		{ticket.ErrLinkAlreadyExists, 409, "link_already_exists", "this link already exists"},
		{sla.ErrPolicyInUse, 409, "policy_in_use", ""},
		{sla.ErrPolicyExists, 409, "policy_exists", ""},
		{ticket.ErrStatusInUse, 409, "status_in_use", ""},
		{ticket.ErrStatusInactive, 409, "status_inactive", ""},
		{ticket.ErrStatusNameTaken, 409, "status_name_taken", ""},
		{ticket.ErrSystemStatusImmutable, 403, "forbidden", ""},
		{group.ErrInvalidReference, 400, "invalid_reference", ""},
		{group.ErrNameTaken, 409, "group_name_taken", ""},
		{group.ErrInUse, 409, "group_in_use", "This group is used by tickets, so it cannot be deleted. Archive it instead."},
		{category.ErrCategoryInUse, 409, "category_in_use", ""},
		{category.ErrTypeInUse, 409, "type_in_use", ""},
		{category.ErrItemInUse, 409, "item_in_use", ""},
		{user.ErrEmailTaken, 409, "email_taken", ""},
		{user.ErrValidation, 400, "bad_request", ""},
		{registration.ErrInvalidEmail, 400, "bad_request", ""},
		{ticket.ErrInvalidLinkType, 400, "bad_request", ""},
		{ticket.ErrInvalidStatusName, 400, "bad_request", ""},
		{sla.ErrValidation, 400, "bad_request", ""},
		{sla.ErrUnknownCategory, 400, "bad_request", ""},
		{group.ErrValidation, 400, "bad_request", ""},
		{category.ErrValidation, 400, "bad_request", ""},
		{ticket.ErrSelfLink, 400, "cannot_link_self", ticket.ErrSelfLink.Error()},
	}
	for _, c := range cases {
		for name, err := range map[string]error{"bare": c.err, "wrapped": fmt.Errorf("doing it: %w", c.err)} {
			t.Run(c.code+" "+name+" "+c.err.Error(), func(t *testing.T) {
				w := httptest.NewRecorder()
				handleError(w, err)

				require.Equal(t, c.status, w.Code)
				var got struct {
					Error struct{ Code, Message string }
				}
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
				require.Equal(t, c.code, got.Error.Code)
				want := c.message
				if want == "" {
					want = err.Error()
					var refused *ticket.ReopenRefusedError
					if errors.As(err, &refused) {
						want = refused.Error()
					}
				}
				require.Equal(t, want, got.Error.Message)
			})
		}
	}
}
