package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// A validation refusal reaches the caller; anything else does not.
//
// This exists because the first version of storeErr called itself on the
// validation branch. Go turns a runaway stack into a fatal runtime error, not
// a panic, so the recoverer could not catch it: any staff MCP caller sending
// an empty subject took the whole server down, repeatably. An LLM-driven
// client sends an empty subject by accident.
//
// The test is a plain call, no server, because that is all it takes — and
// nothing in the MCP suite drove a validation failure through this function,
// which is exactly why it shipped.
func TestStoreErr_DoesNotCallItself(t *testing.T) {
	t.Run("a validation refusal is passed to the caller", func(t *testing.T) {
		err := fmt.Errorf("%w: subject is required", ticket.ErrValidation)
		res, callErr := storeErr(context.Background(), "create ticket", err)
		if callErr != nil {
			t.Fatalf("unexpected error: %v", callErr)
		}
		if !strings.Contains(resultText(t, res), "subject is required") {
			t.Errorf("the caller cannot see what was wrong with their request: %v", res)
		}
	})

	t.Run("anything else is summarised", func(t *testing.T) {
		err := errors.New(`violates foreign key constraint "tickets_reporter_user_id_fkey" (SQLSTATE 23503)`)
		res, callErr := storeErr(context.Background(), "create ticket", err)
		if callErr != nil {
			t.Fatalf("unexpected error: %v", callErr)
		}
		text := resultText(t, res)
		if strings.Contains(text, "constraint") || strings.Contains(text, "SQLSTATE") {
			t.Errorf("the database's own words reached the caller: %s", text)
		}
		if !strings.Contains(text, "create ticket") {
			t.Errorf("the caller is not told which operation failed: %s", text)
		}
	})
}

// What a door refuses reaches the caller in the door's words, and not as
// "<op> failed" with a line at ERROR. REST writes each of these with a status;
// a tool has the words only, so these hold the words (F1, H3-H5).
func TestStoreErr_MapsWhatTheDoorsRefuse(t *testing.T) {
	cell := capability.Refusal{Cap: capability.TicketReplyInternal, Err: capability.ErrForbidden, Msg: "only staff can post internal notes"}
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"a shaped refusal is its bare sentence", shapeLike("subject is required"), "subject is required"},
		{"a capability refusal says the cell's words", cell, "only staff can post internal notes"},
		{"a capability refusal with no words says REST's sentence", capability.Refusal{Cap: capability.TicketAssign, Err: capability.ErrForbidden}, "you do not have permission to perform this action"},
		{"a session-only refusal says the router's", capability.Refusal{Cap: capability.AccountSecurity, Err: capability.ErrSessionRequired}, authmw.SessionRequiredMessage},
		{"a wrapped capability refusal", fmt.Errorf("creating: %w", cell), "only staff can post internal notes"},
		{"a custom field validation", fmt.Errorf("%w: field X is required", customfield.ErrValidation), "field X is required"},
		{"a custom field refusal", customfield.Forbidden("custom fields are not available to this caller"), "custom fields are not available to this caller"},
		{"a refusal that carries its words (on behalf, no identity, filed incomplete)", words("the ticket GHD-1 was filed but its custom field values could not be saved; check it before filing again"),
			"the ticket GHD-1 was filed but its custom field values could not be saved; check it before filing again"},
		{"a second follow-up, in REST's words", fmt.Errorf("creating: %w", ticket.ErrFollowUpExists), "this ticket already has a follow-up"},
		{"a reply past the reopen window", ticket.ErrReopenWindowClosed, ticket.ErrReopenWindowClosed.Error()},
		{"a follow-up of a ticket that is not closed", ticket.ErrNotClosed, ticket.ErrNotClosed.Error()},
		{"a refused listing", &ticket.FilterError{Kind: ticket.FilterForbidden, Msg: "you are not a member of that group"}, "you are not a member of that group"},
		{"a listing outside the credential's scopes", &ticket.FilterError{Kind: ticket.FilterMissingScope, Msg: "this credential does not carry the requester_search:read scope"}, "this credential does not carry the requester_search:read scope"},
		{"a refused limit, in REST's words", shapeLike("limit must be a whole number from 1"), "limit must be a whole number from 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(prev) })

			res, err := storeErr(context.Background(), "create ticket", tc.err)
			require.NoError(t, err)
			require.True(t, res.IsError)
			require.Contains(t, resultText(t, res), tc.want)
			require.NotContains(t, resultText(t, res), "create ticket failed")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

type words string

func (w words) Error() string   { return string(w) }
func (w words) Refusal() string { return string(w) }

// shapeLike is a refusal that answers errors.Is(ErrValidation) with its bare text,
// as ticket's own does.
type shapeLike string

func (e shapeLike) Error() string        { return string(e) }
func (e shapeLike) Is(target error) bool { return target == ticket.ErrValidation }
