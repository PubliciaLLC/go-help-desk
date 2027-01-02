package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Copy recipients on a ticket (1.3.0, design §4 routes 1 to 3). The shape of an
// answer is the caller's persona: a staff member sees the tier, the flags and
// the account; a requester sees the addresses and what it may remove; a copy
// sees its own row and nothing of the others. The rules are the domain's; the
// handlers read the viewer, decide the switch, and write the answer.

// ccsOffWords is a signed-in caller's answer while copy recipients are off.
const ccsOffWords = "copy recipients are turned off on this help desk"

// ccDeps is what the ticket service reads and spends to add copies: the copy
// limits in the settings, the three budgets, the account behind an address, the
// guest position's rule for an address with no account, and whether a staff
// account can see a ticket. All of it runs inside the ticket's transaction, so
// all of it comes from ticketLookups.
func (s *Server) ccDeps() ticket.CCDeps {
	l := &s.ticketLookups
	return ticket.CCDeps{
		Limits: func(ctx context.Context) ticket.CCLimits {
			return ticket.CCLimits{
				MaxPerTicket:        l.Admin.TicketCCMaxPerTicket(ctx),
				AddsPerHour:         l.Admin.TicketCCAddsPerHour(ctx),
				NewPerAddressPerDay: l.Admin.TicketCCNewPerAddressPerDay(ctx),
				GuestAddsPerDay:     l.Admin.TicketCCGuestAddsPerDay(ctx),
			}
		},
		Hourly:   s.ccAddLimiter,
		Daily:    s.ccTargetLimiter,
		Staff:    s.ccStaffLimiter,
		GuestDay: s.ccGuestLimiter,
		LookupHolder: func(ctx context.Context, email string) (*user.User, error) {
			u, err := l.Users.GetByEmail(ctx, email)
			if errors.Is(err, user.ErrNotFound) || errors.Is(err, userstore.ErrNotFound) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			return &u, nil
		},
		EmailOnlyOK: func(ctx context.Context, t ticket.Ticket) (bool, error) {
			// The position that lets a copy link reach a ticket is the one that
			// lets an address with no account be copied on it.
			sw, err := l.Admin.ReadGuestSwitches(ctx)
			if err != nil {
				return false, err
			}
			return ccLinkMayReach(sw.TicketCC, sw.Position(), guestTicket(t)), nil
		},
		OutsideScope: func(ctx context.Context, t ticket.Ticket, id uuid.UUID) (bool, error) {
			u, err := l.Users.GetByID(ctx, id)
			if err != nil {
				return false, err
			}
			// All that viewerForUser reads. Not s, whose services are on the main pool.
			tv, err := (&Server{adminSvc: l.Admin, groups: l.Groups}).viewerForUser(ctx, u)
			if err != nil {
				return false, err
			}
			return !ticket.CanView(t, tv), nil
		},
		SenderAddress: func(ctx context.Context) (string, error) { return s.senderAddress(ctx, l) },
		// Conversion of a copy on proof checks the list again (design §2.3). It
		// is read at each conversion, as the limits are.
		AllowedDomains: func(ctx context.Context) ([]string, error) {
			return l.Admin.ReadAllowedEmailDomains(ctx)
		},
	}
}

// senderAddress is the help desk's own sending address, which may not be copied:
// the one in force, whether or not the Send email switch is on. It is read from
// l.Admin because it runs inside the ticket's transaction. Empty when none is
// set up; a read that fails is returned.
func (s *Server) senderAddress(ctx context.Context, l *TicketLookups) (string, error) {
	if s.cfg == nil {
		return "", nil
	}
	eff, err := l.Admin.EffectiveEmailSource(SMTPEnv(s.cfg))(ctx)
	if err != nil {
		return "", fmt.Errorf("reading the sending address: %w", err)
	}
	a, err := mail.ParseAddress(eff.Config.From)
	if err != nil {
		return "", nil
	}
	return a.Address, nil
}

// refuseCCsOff answers a signed-in caller that copy recipients are off.
func refuseCCsOff(w http.ResponseWriter) {
	Error(w, http.StatusForbidden, "forbidden", ccsOffWords)
}

// requesterCopiesOff says whether a requester (anyone but staff) may not copy at
// all because the guest position is Off (S6, the owner's ruling): with no guest
// submission and no guest copies, only staff copy. The refusal is the one copy
// recipients being off gets, so the answer cannot say whether an address has an
// account. Staff copy in every position. sw is the switches as the caller read
// them; the caller answers a read that failed.
func requesterCopiesOff(v viewer.Viewer, sw admin.GuestSwitches) bool {
	return !v.IsStaff() && sw.Position() == admin.GuestPositionOff
}

// GET /api/v1/tickets/{id}/ccs
//
// The copy list, in the caller's shape. A machine credential with tickets:read
// may read it, and gets no account state with it.
func (s *Server) handleListCCs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t := ticketFrom(r)
	v := authmw.GetViewer(r)
	if !v.IsStaff() && v.CC == nil {
		sw, err := s.adminSvc.ReadGuestSwitches(ctx)
		if err != nil {
			handleError(w, err)
			return
		}
		if !sw.TicketCC {
			refuseCCsOff(w)
			return
		}
	}
	rows, err := s.tickets.CopiesOf(ctx, t.ID)
	if err != nil {
		handleError(w, err)
		return
	}
	list, err := s.ccListFor(ctx, v, rows, !authmw.GetActor(r).Machine)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, ccsAnswer(list))
}

// POST /api/v1/tickets/{id}/ccs
//
// Adds addresses as copies and answers the list. A requester adds read-and-reply
// copies and may not send the "Can reply" box; staff may, and it applies to an
// address with no account. A copy never adds.
func (s *Server) handleAddCCs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t := ticketFrom(r)
	v := authmw.GetViewer(r)
	if err := capability.Require(v, capability.TicketCCsAdd); err != nil {
		handleError(w, err)
		return
	}
	sw, err := s.adminSvc.ReadGuestSwitches(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if !sw.TicketCC || requesterCopiesOff(v, sw) {
		refuseCCsOff(w)
		return
	}
	var body struct {
		Emails   []string `json:"emails"`
		CanReply *bool    `json:"can_reply"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.CanReply != nil && !v.IsStaff() {
		Error(w, http.StatusBadRequest, "bad_request", "can_reply is set by staff only")
		return
	}
	actor, ok := ticket.ActorOf(v)
	if !ok {
		Error(w, http.StatusForbidden, "forbidden", ticket.ErrForbidden.Error())
		return
	}
	canReply := body.CanReply != nil && *body.CanReply
	if _, err := s.tickets.AddCCs(ctx, t.ID, body.Emails, canReply, actor); err != nil {
		if ccAnswerErr(w, err) {
			return
		}
		handleError(w, err)
		return
	}
	rows, err := s.tickets.CopiesOf(ctx, t.ID)
	if err != nil {
		handleError(w, err)
		return
	}
	list, err := s.ccListFor(ctx, v, rows, !authmw.GetActor(r).Machine)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, ccsAnswer(list))
}

// DELETE /api/v1/tickets/{id}/ccs/{ccId}
//
// Removes one copy row, if the caller may: a requester the rows it added, a copy
// itself, and staff any row in reach. Another row for a requester or a copy is
// 403 forbidden.
func (s *Server) handleRemoveCC(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t := ticketFrom(r)
	v := authmw.GetViewer(r)
	ccID, err := uuid.Parse(chi.URLParam(r, "ccId"))
	if err != nil {
		Error(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	// Staff remove a copy whether or not the switch is on, so an administrator
	// can clear the list the switch has hidden; a copy or a requester may not.
	if !v.IsStaff() {
		sw, err := s.adminSvc.ReadGuestSwitches(ctx)
		if err != nil {
			handleError(w, err)
			return
		}
		if !sw.TicketCC {
			refuseCCsOff(w)
			return
		}
	}
	actor, ok := ticket.ActorOf(v)
	if !ok {
		Error(w, http.StatusForbidden, "forbidden", ticket.ErrForbidden.Error())
		return
	}
	if err := s.tickets.RemoveCC(ctx, t.ID, ccID, actor); err != nil {
		if errors.Is(err, ticket.ErrNotFound) {
			Error(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ccListFor is the copy list of a ticket in the shape the viewer may see. A
// copy's own row is the only one it is shown; a requester sees every row in the
// requester's shape; staff see the tier and the flags of every row, and the
// account behind a linked row when the caller is a session.
func (s *Server) ccListFor(ctx context.Context, v viewer.Viewer, rows []ticket.CCRecord, session bool) ([]map[string]any, error) {
	out := []map[string]any{}
	switch {
	case v.CC != nil:
		for _, r := range rows {
			if r.ID == v.CC.RowID {
				out = append(out, map[string]any{
					"id": r.ID, "email": r.Email, "self": true, "access": ticket.CopyTierName(v.CC.Access),
				})
			}
		}
	case v.IsStaff():
		for _, r := range rows {
			m, err := s.staffCCRow(ctx, r, session)
			if err != nil {
				return nil, err
			}
			out = append(out, m)
		}
	default:
		return requesterCCList(rows), nil
	}
	return out, nil
}

// requesterCCList is the copy list a guest's own link is answered with: the
// requester's shape, as the guest is the requester side of its ticket.
func requesterCCList(rows []ticket.CCRecord) []map[string]any {
	out := []map[string]any{}
	for _, r := range rows {
		out = append(out, map[string]any{
			"id": r.ID, "email": r.Email, "added_by": r.AddedBy, "removable": ticket.CopyRemovableByRequester(r),
		})
	}
	return out
}

// staffCCRow is one row as staff see it: the tier it gives on the ticket, its
// flags, and the account behind it. The account's state is read only in a
// session; a machine credential does not get it.
func (s *Server) staffCCRow(ctx context.Context, r ticket.CCRecord, session bool) (map[string]any, error) {
	m := map[string]any{
		"id":               r.ID,
		"email":            r.Email,
		"added_by":         r.AddedBy,
		"added_by_user_id": nullableUUID(r.AddedByUserID),
		"created_at":       r.CreatedAt,
		"can_reply":        r.CanReply,
		"staff_grant":      r.StaffGrant,
	}
	var holder *user.User
	if r.UserID.Valid {
		u, err := s.users.GetByID(ctx, r.UserID.UUID)
		switch {
		case errors.Is(err, user.ErrNotFound) || errors.Is(err, userstore.ErrNotFound):
			// The account is gone: the row shows no tier and no account.
		case err != nil:
			return nil, err
		default:
			holder = &u
			m["user_id"] = r.UserID.UUID
			if session {
				m["account"] = map[string]any{
					"display_name": u.DisplayName,
					"role":         u.Role,
					"state":        accountState(u),
				}
			}
		}
	}
	if name, ok := ticket.CopyAccessName(r, holder); ok {
		m["access"] = name
	}
	return m, nil
}

// accountState is what staff are told of an account behind a copy.
func accountState(u user.User) string {
	switch {
	case u.DeletedAt != nil:
		return "deleted"
	case u.Disabled:
		return "disabled"
	default:
		return "active"
	}
}

// nullableUUID is a nullable id as JSON: its value, or null.
func nullableUUID(n uuid.NullUUID) any {
	if !n.Valid {
		return nil
	}
	return n.UUID
}

// ccsAnswer is the body of a copy list: the rows and how many there are.
func ccsAnswer(list []map[string]any) map[string]any {
	return map[string]any{"ccs": list, "total": len(list)}
}

// ccAnswerErr writes the answer for a refused copy add or create and reports
// whether err was one. A refusal that names an address carries its field. A
// budget that ran out is 429 with its Retry-After; the neutral refusal of an
// address is 422 and says nothing of who else copies it.
func ccAnswerErr(w http.ResponseWriter, err error) bool {
	var rl *ticket.CCRateLimited
	if errors.As(err, &rl) {
		w.Header().Set("Retry-After", retryAfterSeconds(rl.RetryAfter))
		Error(w, http.StatusTooManyRequests, "rate_limited", "copies are being added too fast; try again later")
		return true
	}
	var field string
	var fe *ticket.CCFieldError
	if errors.As(err, &fe) {
		field = fe.Field
	}
	var (
		status int
		code   string
	)
	switch {
	case errors.Is(err, ticket.ErrCCInvalidAddress):
		status, code = http.StatusBadRequest, "bad_request"
	case errors.Is(err, ticket.ErrCCIsRequester):
		status, code = http.StatusConflict, "cc_is_requester"
	case errors.Is(err, ticket.ErrCCAddressUnavailable):
		status, code = http.StatusUnprocessableEntity, "cc_address_unavailable"
	case errors.Is(err, ticket.ErrCCNeedsAccount):
		status, code = http.StatusUnprocessableEntity, "cc_needs_account"
	case errors.Is(err, ticket.ErrCCLimit):
		status, code = http.StatusConflict, "cc_limit"
	default:
		return false
	}
	ccFieldAnswer(w, status, code, err.Error(), field)
	return true
}

// ccFieldAnswer is an error answer that names the field it refers to.
func ccFieldAnswer(w http.ResponseWriter, status int, code, message, field string) {
	if field == "" {
		Error(w, status, code, message)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{"code": code, "message": message, "field": field},
	})
}
