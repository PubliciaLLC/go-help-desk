package server

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// ticketIDKey is the request-context key under which requireTicketAccess
// leaves the UUID of the ticket it resolved, and ticketKey the ticket itself.
type (
	ticketIDKey struct{}
	ticketKey   struct{}
)

// ticketFrom is the ticket a /tickets/{id} request is about, as requireTicketAccess
// resolved and authorised it: the row as read at the start of the request.
// Like ticketIDFrom it is only valid behind requireTicketAccess and panics
// anywhere else. A handler that changes the ticket reads it again.
func ticketFrom(r *http.Request) ticket.Ticket {
	t, ok := r.Context().Value(ticketKey{}).(ticket.Ticket)
	if !ok {
		panic("ticketFrom: route is not behind requireTicketAccess")
	}
	return t
}

// ticketIDFrom is the ticket a /tickets/{id} request is about, as resolved by
// requireTicketAccess from either spelling of {id}.
//
// Handlers read it instead of parsing the path themselves: parsing {id} as a
// UUID is what made every route but GET answer 400 to a tracking number. It is
// only valid behind requireTicketAccess, so a handler registered anywhere else
// would get nothing; that is a programming error, so it panics (the recover
// middleware answers 500) rather than quietly acting on uuid.Nil.
// TestTicketRoutes_AreAllBehindTheAccessGate keeps the routes honest.
func ticketIDFrom(r *http.Request) uuid.UUID {
	id, ok := r.Context().Value(ticketIDKey{}).(uuid.UUID)
	if !ok {
		panic("ticketIDFrom: route is not behind requireTicketAccess")
	}
	return id
}

// requireTicketAccess resolves the {id} path parameter and refuses the request
// unless the caller may see that ticket. For a request it lets through, the
// resolved ticket's UUID is available from ticketIDFrom.
//
// It is middleware on the whole /tickets/{id} subtree rather than a call inside
// each handler, because the per-handler version is what failed: at 1.1.1 the
// rule was written inline in GET /{id} and GET /{id}/history and nowhere else,
// so PATCH and the fifteen routes beneath them were open. GET /{id}/replies
// returned the entire thread — staff-only internal notes included — to any
// signed-in user holding a ticket UUID, while GET /{id} on the same ticket
// correctly answered 403.
//
// As middleware the check cannot be forgotten by a new route, which is the
// property that matters more than the check itself.
func (s *Server) requireTicketAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := chi.URLParam(r, "id")

		// Both forms, in any case: ByIdentifier is the one place that knows how
		// a ticket is named (the same as MCP's tools). Resolving here rather than
		// per handler also means the tracking-number path is access-checked,
		// which it was not everywhere before.
		t, err := s.tickets.ByIdentifier(r.Context(), raw)
		if err != nil {
			handleError(w, err)
			return
		}

		ctx := r.Context()
		acc, err := s.tickets.Access(ctx, authmw.GetViewer(r), t)
		if err != nil {
			handleError(w, err)
			return
		}
		if !acc.Open {
			ticketNotFound(w, ticket.CanonicalIdentifier(raw))
			return
		}
		if acc.Persona == capability.CC {
			// A copy recipient reaches the ticket as a requester (P1): the viewer
			// and the actor for the rest of the request say so, and every
			// staff-only rule below reads them.
			ctx = authmw.WithViewer(ctx, s.tickets.CopyViewer(ctx, authmw.GetViewer(r), acc))
			if a := authmw.GetActor(r); a != nil {
				asRequester := *a
				asRequester.Role = user.RoleUser
				ctx = authmw.WithActor(ctx, &asRequester)
			}
		}

		ctx = context.WithValue(ctx, ticketIDKey{}, t.ID)
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, ticketKey{}, t)))
	})
}

// canViewTicketID fetches a ticket by id and reports whether the caller may see
// it.
//
// For the cases the path gate cannot cover: a request that names a SECOND
// ticket in its body. requireTicketAccess authorises {id} and nothing else, so
// a handler taking another ticket id has to ask separately.
func (s *Server) canViewTicketID(r *http.Request, id uuid.UUID) (bool, error) {
	t, err := s.tickets.GetByID(r.Context(), id)
	if err != nil {
		return false, err
	}
	return s.canViewTicket(r, t), nil
}

// ticketNotFound answers exactly as GetByID's own not-found error does — same
// status, same code, and (via ticketstore.TicketNotFoundError) the same
// message for the same identifier — for a ticket that exists but the caller
// may not see.
//
// id is whatever the caller used to address the ticket (a UUID's canonical
// string form, or the uppercased tracking number) — the same value a real
// GetByID/GetByTrackingNumber miss would have embedded. Echoing it back
// reveals nothing the caller did not already supply in the request; an early
// version of this helper used a bare "not found" with no identifier, which
// LOOKED identical to a missing-ticket response but was not — wrapNotFound
// embeds "ticket <id>", so a reporter could still tell the two apart by the
// message even once the status code and code string matched.
//
// Used to be 403: a ticket that exists and the caller cannot see answered
// "forbidden", and only a ticket that genuinely does not exist answered
// "not found". Tracking numbers are sequential (GHD-2026-000001,
// ...000002), so any signed-in reporting user could walk them upward and
// learn which numbers exist and roughly how many tickets the instance has —
// an oracle that revealed no content but did reveal existence. MCP already
// answered "not found" for the same case. See #174.
//
// This is a breaking change to the REST API's published contract,
// deliberately made in a beta's bug-fix branch rather than deferred to a
// major version — the probe this closes was judged worse than the break.
func ticketNotFound(w http.ResponseWriter, id string) {
	handleError(w, ticketstore.TicketNotFoundError(id))
}
