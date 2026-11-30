package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The doors: the plumbing every surface that files or answers a ticket shares,
// one method each, so that REST and MCP cannot drift. A door takes the viewer
// and the request and returns an answer already shaped for that viewer; the
// handler parses, calls the door and responds, and the MCP layer takes the same
// door as a function (ticket.CreateDoor).

// CreateTicket is the create door. In order:
//
//  1. ticket.ShapeCreate: may this caller file, what of the request may be
//     applied, how it arrived;
//  2. a user behind the credential (the answer says who filed the ticket);
//  3. the classification (category, type, item) and then the custom field
//     check, so a refusal spends no tracking number and no unit of an
//     on-behalf budget, and the first never depends on the second;
//  4. who the ticket is for, when it is not the caller (ResolveOnBehalf);
//  5. the tracking prefix and the routing;
//  6. the ticket;
//  7. the custom field values, best effort once the ticket exists;
//  8. the ticket shaped for the viewer (ticket.FilterForViewer).
//
// The ticket answered is the one tickets.Create returns, which already carries
// whoever routing assigned: there is no read back (TestCreate_ReadBackCarriesRoutedAssignee
// pins that outcome, not a statement).
//
// A request the caller may not make is refused before it is validated, so what
// the refusal says depends on who asks and not on what was sent.
func (s *Server) CreateTicket(ctx context.Context, v viewer.Viewer, req ticket.CreateRequest) (ticket.CreatedTicket, error) {
	shaped, err := ticket.ShapeCreate(v, req)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}
	if v.UserID == uuid.Nil {
		return ticket.CreatedTicket{}, ErrNoUserIdentity
	}
	r := shaped.Request

	in := ticket.CreateInput{
		Subject:           r.Subject,
		Description:       r.Description,
		DescriptionFormat: r.DescriptionFormat,
		SourceChannel:     shaped.Channel,
		CategoryID:        r.CategoryID,
		TypeID:            r.TypeID,
		ItemID:            r.ItemID,
		Priority:          ticket.Priority(r.Priority),
		Door:              true,
		Requester:         !v.IsStaff(),
	}
	if in.Priority == "" {
		in.Priority = ticket.PriorityMedium
	}

	// The classification before the custom fields, for every caller. A required
	// field is looked up by category, type and item, so asking after the fields
	// of a classification nobody may file under would tell a requester which
	// retired nodes exist and what they hold.
	if err := s.tickets.ValidateClassification(ctx, in); err != nil {
		return ticket.CreatedTicket{}, err
	}
	hasRequired, err := s.customFields.CheckCreation(ctx, v, r.CategoryID, r.TypeID, r.ItemID, r.CustomFields)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}

	if r.ReporterUserID != nil || r.ReporterEmail != nil {
		if err := s.ResolveOnBehalf(ctx, v.UserID, &in, r.ReporterUserID, r.ReporterEmail, r.GuestName, r.GuestPhone); err != nil {
			return ticket.CreatedTicket{}, err
		}
	} else {
		reporter := v.UserID
		in.ReporterUserID = &reporter
	}
	in.TrackingPrefix = s.adminSvc.TicketPrefix(ctx)
	in.AutoAssign = s.Routing(ctx, in.CategoryID, in.TypeID)

	t, err := s.tickets.Create(ctx, in)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}

	// Best-effort: the ticket exists and is not going to be refused over a field,
	// but only for fields this ticket actually has. What is not written is not
	// silent: each non-empty entry dropped comes back as a warning, with a reason.
	cfWarnings, err := s.customFields.SetCreationValues(ctx, v, t.ID, t.CategoryID, t.TypeID, t.ItemID, r.CustomFields)
	if err != nil {
		slog.ErrorContext(ctx, "saving custom field values on a new ticket failed; the ticket was created without them",
			"ticket_id", t.ID, "error", err)
		// The values are best-effort, except that a ticket which was to hold a
		// required one must not be answered as filed without it: that is what the
		// required rule is for. Values are bounded, so this is a database fault.
		if hasRequired {
			return ticket.CreatedTicket{}, &FiledIncompleteError{Tracking: t.TrackingNumber}
		}
	}

	shapedTicket, err := ticket.FilterForViewer(v, t)
	if err != nil {
		return ticket.CreatedTicket{}, fmt.Errorf("shaping the created ticket: %w", err)
	}
	return ticket.CreatedTicket{Ticket: shapedTicket, Warnings: append(shaped.Warnings, customFieldWarnings(cfWarnings)...)}, nil
}

// The door's guarantee as a surface takes it.
var _ ticket.CreateDoor = (*Server)(nil).CreateTicket

// customFieldWarnings turns the custom field package's warnings into the answer's
// (ticket does not import customfield). Field is the request member they came
// from; field_id and reason are what they always were.
func customFieldWarnings(ws []customfield.Warning) []ticket.Warning {
	out := make([]ticket.Warning, len(ws))
	for i, w := range ws {
		field := w.Field
		if field == "" {
			field = "custom_fields"
		}
		out[i] = ticket.Warning{Field: field, FieldID: w.FieldID, Reason: string(w.Reason)}
	}
	return out
}

// noUserIdentityMessage is what a credential with no person behind it is told.
const noUserIdentityMessage = "this credential has no user identity, so it cannot be recorded as having acted on a ticket"

// wordsError is an error that carries the words a surface says to its caller. The
// Refusal method is the contract MCP reads (interface{ Refusal() string }), so a
// door's refusals reach an MCP caller in their own words and not as "create
// ticket failed".
type wordsError string

func (r wordsError) Error() string   { return string(r) }
func (r wordsError) Refusal() string { return string(r) }

// ErrNoUserIdentity is a viewer with no account behind it: an OAuth client
// carries a credential and nobody to record. 403 user_identity_required.
var ErrNoUserIdentity error = wordsError(noUserIdentityMessage)

// FiledIncompleteError is a ticket that exists without a value it was to hold.
// The words name the ticket so that nobody files it twice.
type FiledIncompleteError struct{ Tracking ticket.TrackingNumber }

func (e *FiledIncompleteError) Error() string {
	return "the ticket " + string(e.Tracking) + " was filed but its custom field values could not be saved; check it before filing again"
}

// Refusal is the words, for the surfaces that read them (see wordsError).
func (e *FiledIncompleteError) Refusal() string { return e.Error() }

// writeDoorError answers a refusal from a door: the ones a door has that
// handleError does not know (no user identity, a refusal to file on someone's
// behalf, a ticket filed without its required values), then handleError.
func writeDoorError(w http.ResponseWriter, err error) {
	var onBehalf *OnBehalfError
	var incomplete *FiledIncompleteError
	switch {
	case errors.Is(err, ErrNoUserIdentity):
		Error(w, http.StatusForbidden, "user_identity_required", noUserIdentityMessage)
	case errors.As(err, &onBehalf) && onBehalf.Status == http.StatusTooManyRequests:
		tooManyAttempts(w, onBehalf.RetryAfter)
	case errors.As(err, &onBehalf):
		Error(w, onBehalf.Status, onBehalf.Code, onBehalf.Message)
	case errors.As(err, &incomplete):
		Error(w, http.StatusInternalServerError, "internal_error", incomplete.Error())
	default:
		handleError(w, err)
	}
}
