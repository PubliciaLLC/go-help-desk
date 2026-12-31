package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// pagingError is a refused limit or offset. It is a validation refusal, so a
// surface that reports those (MCP) reports it as the caller's mistake; REST
// writes the code refusePaging gives it.
type pagingError struct{ msg string }

func (e *pagingError) Error() string { return e.msg }

// Is makes a refused limit or offset an ErrValidation, as a FilterError is when
// it is invalid.
func (e *pagingError) Is(target error) bool { return target == ticket.ErrValidation }

// errInvalidLimit and errInvalidOffset are what pageValues refuses.
var (
	errInvalidLimit  = &pagingError{"limit must be a whole number from 1"}
	errInvalidOffset = &pagingError{"offset must be a whole number from 0"}
)

// The page a list defaults to and the most it gives, per surface. The same
// refusals on both (pageValues); the numbers differ on purpose: MCP's answers
// go into a model's context, so its page is smaller. A limit above the maximum is clamped, not refused, so one request
// cannot ask for the whole table.
const (
	restPageDefault, restPageMax = 100, 200
	mcpPageDefault, mcpPageMax   = 20, 100
)

// pageLimitsFor is the default and the maximum page for the surface the viewer
// came through.
func pageLimitsFor(v viewer.Viewer) (def, maxLimit int) {
	if v.Via == viewer.ViaMCP {
		return mcpPageDefault, mcpPageMax
	}
	return restPageDefault, restPageMax
}

// pageParams reads limit and offset from the request's query string, for the
// two lists that take them (GET /tickets and GET /admin/audit), with the REST
// default and maximum.
func pageParams(r *http.Request) (limit, offset int, err error) {
	return pageValues(r.URL.Query(), restPageDefault, restPageMax)
}

// pageValues reads limit and offset from a query, for the list door and the
// admin audit list, REST and MCP alike.
//
// A limit that is not a whole number or is below 1, and an offset that is not a
// whole number or is below 0, are refused (errInvalidLimit, errInvalidOffset):
// a quiet fall-back to the default hid a client's mistake behind a page that
// looked right. A value left out, or sent empty, is def. The refusal is written
// by refusePaging.
//
// Past def tickets the older ones used to simply stop appearing, with nothing to
// say a limit had been reached; REST's default stays 100 so a client that sends
// nothing sees what it always saw. A limit above maxLimit is clamped.
func pageValues(q url.Values, def, maxLimit int) (limit, offset int, err error) {
	limit = def
	if v := q.Get("limit"); v != "" {
		n, ok := wholeNumber(v)
		if !ok || n < 1 {
			return 0, 0, errInvalidLimit
		}
		// The clamps are comparisons before the conversion, not min: a static
		// checker sees the bound, and the conversion sits inside the guarded
		// branch. A limit above MaxInt32 is maxLimit.
		limit = maxLimit
		if n <= math.MaxInt32 {
			limit = min(int(n), maxLimit)
		}
	}
	if v := q.Get("offset"); v != "" {
		n, ok := wholeNumber(v)
		if !ok || n < 0 {
			return 0, 0, errInvalidOffset
		}
		// Clamped to what the store can carry. The generated queries take an
		// int32, so an offset above MaxInt32 wraps: 2147483648 became negative
		// and Postgres answered "OFFSET must not be negative" as a 500, and
		// 4294967296 wrapped to 0 and quietly returned page one.
		offset = math.MaxInt32
		if n < math.MaxInt32 {
			offset = int(n)
		}
	}
	return limit, offset, nil
}

// wholeNumber parses a decimal integer. One too large for an int64 is a whole
// number all the same, and is returned as the largest, or smallest, there is.
func wholeNumber(v string) (n int64, ok bool) {
	n, err := strconv.ParseInt(v, 10, 64)
	if errors.Is(err, strconv.ErrRange) {
		return n, true
	}
	return n, err == nil
}

// refusePaging answers a refusal from pageParams (400 invalid_limit or
// invalid_offset) and says whether it was one; any other error is left to the
// caller.
func refusePaging(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errInvalidLimit):
		Error(w, http.StatusBadRequest, "invalid_limit", err.Error())
	case errors.Is(err, errInvalidOffset):
		Error(w, http.StatusBadRequest, "invalid_offset", err.Error())
	default:
		return false
	}
	return true
}

// GET /api/v1/tickets
//
// Parse, call the list door, respond. Which filters the caller may use, which
// queue a scope names and whether they may open it, and the page are the door's
// (Server.ListTickets, which MCP's list_tickets shares); the store answers with
// ListFiltered. Filters are ANDed with each other and with visibility, so a
// filter can only narrow what the caller can already see. See docs/DESIGN.md,
// Ticket Search and List filters.
//
// The parameters the door reads besides the filters:
//   - scope=mine|assigned_to_me|my_groups|unassigned|all|visible. The queue,
//     resolved by ticket.ResolveQueue (#676). "mine" (the default when the
//     parameter is absent or empty) is tickets assigned to the caller or to one
//     of their groups; "assigned_to_me" is the first half of that and
//     "my_groups" the second; "unassigned" (the Available view) is tickets with
//     neither a group nor a person; "all" and "visible" are every ticket the
//     caller can see. "all" is administrators only, and "unassigned" is
//     administrators and staff while the available_queue_roles setting lists
//     staff (403 "only admins can use this scope" otherwise). A staff member
//     with scope enforcement on gets what the scope admits for "mine", which is
//     why it does not narrow them; the other queues are applied as named. A
//     requester always gets their own tickets. A value that is none of these is
//     400 "unknown scope": it used to be read as mine.
//   - limit and offset (pageValues).
//
// reporter_id, requester and assignee_group_id make mine, unassigned, all and
// visible yield: naming who or what you are looking for already says which
// tickets, so the queue is "any". That is what these parameters did when the
// first one present won; now they combine with each other and with every other
// filter. assigned_to_me and my_groups never yield: ResolveQueue always applies
// them, narrowed by the named set.
func (s *Server) handleListTickets(w http.ResponseWriter, r *http.Request) {
	list, err := s.ListTickets(r.Context(), authmw.GetViewer(r), r.URL.Query(), ticket.ScopeMine)
	if err != nil {
		writeListError(w, err)
		return
	}
	writeReplySearchHeaders(w, list.Filter, list.Replies)
	s.writeTickets(w, r, list.Tickets, list.Matches)
}

// writeListError answers a refusal from the list door: a limit or offset, then
// a refused request (writeFilterError), then anything else (handleError).
func writeListError(w http.ResponseWriter, err error) {
	if refusePaging(w, err) {
		return
	}
	writeFilterError(w, err)
}

// writeReplySearchHeaders tells the caller what a reply search did.
// The body is a bare array and stays one, so these are headers, and they are
// sent only when the request asked for reply search and the store had
// something to say:
//
//	X-Replies-Searched: true    the reply search ran to the end
//	X-Replies-Searched: false   replies were not fully searched (the time cap,
//	                            or the index is not ready); the result is the
//	                            ticket text only
//	X-Reply-Index: building     the reply index is not ready yet
//
// The app is same-origin, so a browser reads them without any CORS header.
func writeReplySearchHeaders(w http.ResponseWriter, f ticket.Filter, m ticket.ReplySearchMeta) {
	if !f.SearchReplies {
		return
	}
	if m.Searched != nil {
		w.Header().Set("X-Replies-Searched", strconv.FormatBool(*m.Searched))
	}
	if m.IndexBuilding {
		w.Header().Set("X-Reply-Index", "building")
	}
}

// writeFilterError answers a refused listing request with the status the
// domain says it deserves.
func writeFilterError(w http.ResponseWriter, err error) {
	var fe *ticket.FilterError
	if !errors.As(err, &fe) {
		handleError(w, err)
		return
	}
	switch fe.Kind {
	case ticket.FilterForbidden:
		Error(w, http.StatusForbidden, "forbidden", fe.Msg)
	case ticket.FilterMissingScope:
		Error(w, http.StatusForbidden, "insufficient_scope", fe.Msg)
	case ticket.FilterSessionRequired:
		Error(w, http.StatusForbidden, "session_required", fe.Msg)
	default:
		Error(w, http.StatusBadRequest, "bad_request", fe.Msg)
	}
}

// POST /api/v1/tickets
//
// Parse, call the create door, respond. What the caller may set, what is
// refused and what is said instead of dropped are ticket.ShapeCreate's; the
// order of everything after it is Server.CreateTicket's (doors.go). The route
// sits behind RequireRole, so a caller is always signed in: the guest form is
// POST /guest/tickets.
func (s *Server) handleCreateTicket(w http.ResponseWriter, r *http.Request) {
	// The key's form is checked before the body is read.
	key, ok := readIdempotencyKey(w, r)
	if !ok {
		return
	}
	var body struct {
		Subject     string `json:"subject"`
		Description string `json:"description"`
		// Optional: plain (the default) or markdown. See restTextFormat.
		Format json.RawMessage `json:"format"`
		// Never taken from the caller except "phone" from staff in a browser
		// session filing for someone else; see ticket.ChannelFor (#130).
		SourceChannel json.RawMessage `json:"source_channel"`
		CategoryID    uuid.UUID       `json:"category_id"`
		TypeID        *uuid.UUID      `json:"type_id"`
		ItemID        *uuid.UUID      `json:"item_id"`
		Priority      string          `json:"priority"`
		// Staff and administrators only (#444): who the ticket is for when it
		// is not the caller. At most one; neither means the caller.
		ReporterUserID *uuid.UUID `json:"reporter_user_id"`
		ReporterEmail  *string    `json:"reporter_email"`
		// guest_email was read only by the guest branch this route never reaches.
		// It is still declared so that a client that sends it is not refused as
		// unknown (strict bodies), and it is ignored, as it always was here.
		GuestEmail string `json:"guest_email"`
		GuestName  string `json:"guest_name"`
		GuestPhone string `json:"guest_phone"`
		// Custom fields: map of fieldDefId → value
		CustomFields map[string]string `json:"custom_fields"`
		// Copy recipients (WP-11): the addresses to copy, and staff's "Can
		// reply" box for them. The box is refused to anyone but staff.
		CC         []string `json:"cc"`
		CCCanReply *bool    `json:"cc_can_reply"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	descFormat, err := restTextFormat(body.Format)
	if err != nil {
		handleError(w, err)
		return
	}
	// Copies at creation are refused before anything else is read, as every
	// refusal of the create door is, while copy recipients are off (WP-11).
	if len(body.CC) > 0 {
		sw, err := s.adminSvc.ReadGuestSwitches(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		if !sw.TicketCC || requesterCopiesOff(authmw.GetViewer(r), sw) {
			refuseCCsOff(w)
			return
		}
	}

	rk, err := idempotencyRequestKey(ticket.ScopeCreate, key, uuid.Nil, body)
	if err != nil {
		handleError(w, err)
		return
	}
	out, err := s.CreateTicket(r.Context(), authmw.GetViewer(r), ticket.CreateRequest{
		Key:               rk,
		Subject:           body.Subject,
		Description:       body.Description,
		DescriptionFormat: descFormat,
		SourceChannel:     body.SourceChannel,
		CategoryID:        body.CategoryID,
		TypeID:            body.TypeID,
		ItemID:            body.ItemID,
		Priority:          body.Priority,
		ReporterUserID:    body.ReporterUserID,
		ReporterEmail:     body.ReporterEmail,
		GuestName:         body.GuestName,
		GuestPhone:        body.GuestPhone,
		CustomFields:      body.CustomFields,
		CCs:               body.CC,
		CCCanReply:        body.CCCanReply,
	})
	if err != nil {
		writeDoorError(w, err)
		return
	}
	if out.Replayed {
		w.Header().Set(idempotentReplayedHeader, "true")
	}
	JSON(w, http.StatusCreated, out)
}

// onBehalfMailPerHour is the most tickets one member of staff can file for
// addresses that have no account in an hour (#444).
const onBehalfMailPerHour = 40

// onBehalfGuestSubmissionOff is the refusal of a typed address with no account
// while email is on and guest submission is off (#424, #858). It names the setting.
const onBehalfGuestSubmissionOff = "reporter_email has no account, and guest_submission_enabled is off, so the link mailed to it would not open the ticket: turn guest submission on, or file the ticket for an account"

// OnBehalfError is a refusal to file a ticket for someone, with the answer REST
// gives it. MCP reads only the message (Refusal).
type OnBehalfError struct {
	Status  int
	Code    string
	Message string
	// RetryAfter is set on a 429.
	RetryAfter time.Duration
}

func (e *OnBehalfError) Error() string   { return e.Message }
func (e *OnBehalfError) Refusal() string { return e.Message }

// resolveRequester applies the requester picker's rule to a picked id or a typed
// address, and is the one rule for filing on someone's behalf and for changing a
// ticket's requester (#857). A picked id must be an account a ticket can be filed
// for. A typed address that belongs to such an account is that account; any
// other address is a guest, with the name and phone trimmed. A typed address
// that passes validation takes one of the actor's onBehalfMailPerHour units
// before it is looked up, and the unit is never given back. The name is required
// with an address, and free text is checked, for every typed address.
//
// It does not read the guest submission switch (ResolveOnBehalf does, at
// create), and it applies no self-exemption: each caller decides those, before
// or after, so that the create path keeps its order of refusals.
func (s *Server) resolveRequester(ctx context.Context, actorID uuid.UUID, id *uuid.UUID, email *string,
	guestName, guestPhone string) (ticket.Requester, error) {
	bad := func(msg string) error {
		return &OnBehalfError{Status: http.StatusBadRequest, Code: "bad_request", Message: msg}
	}
	if id != nil {
		if _, err := s.users.LookupRequesterByID(ctx, *id); err != nil {
			if errors.Is(err, user.ErrNotFound) {
				return ticket.Requester{}, bad("reporter_user_id is not an account a ticket can be filed for")
			}
			return ticket.Requester{}, err
		}
		return ticket.Requester{UserID: id}, nil
	}
	addr, err := user.ValidateEmail(*email)
	if err != nil {
		return ticket.Requester{}, bad("reporter_email: " + err.Error())
	}
	// The guest fields are validated for every address, though an account's
	// ignores them: otherwise a value only the no-account path would refuse
	// (Postgres refuses NUL) tells the two apart.
	if strings.TrimSpace(guestName) == "" {
		return ticket.Requester{}, bad("guest_name: name is required with reporter_email")
	}
	for _, f := range []struct{ name, v string }{{"guest_name", guestName}, {"guest_phone", guestPhone}} {
		if err := ticket.CheckFreeText(f.name, f.v); err != nil {
			return ticket.Requester{}, bad(err.Error())
		}
	}
	taken, err := s.onBehalfMailLimiter.Take(ctx, actorID.String())
	if err != nil {
		return ticket.Requester{}, err
	}
	if !taken.Allowed {
		return ticket.Requester{}, &OnBehalfError{
			Status: http.StatusTooManyRequests, Code: "rate_limited",
			Message:    "too many tickets filed with reporter_email; please wait and try again",
			RetryAfter: taken.RetryAfter,
		}
	}
	u, err := s.users.LookupRequesterByEmail(ctx, addr)
	switch {
	case err == nil:
		return ticket.Requester{UserID: &u.ID}, nil
	case errors.Is(err, user.ErrNotFound):
		return ticket.Requester{GuestEmail: &addr, GuestName: strings.TrimSpace(guestName),
			GuestPhone: strings.TrimSpace(guestPhone)}, nil
	default:
		return ticket.Requester{}, err
	}
}

// ResolveOnBehalf sets who a staff-filed ticket is for on in, from the picked
// user (reporter_user_id) or the typed address (reporter_email), and sets
// in.FiledBy to the actor, unless the reporter is the actor (by id, or by the
// actor's own address, a service account's included, which the picker's lookup
// does not return): filing for yourself is not filing on someone's behalf. It is the one implementation of the #290
// ruling for REST and MCP, so the two cannot drift: the server resolves an
// address to an account if one exists, otherwise the ticket is a guest ticket.
//
// The picker's rule is resolveRequester's; this function adds what only a
// create has: the two self-exemptions below, and the guest submission switch
// (#424, #858) for an address with no account.
//
// Everything Create would refuse that the address does not decide is refused
// BEFORE the address is looked at (ValidateCreate), so that a request which was
// going to fail anyway does not tell the caller which addresses have accounts.
// Every typed address that passes validation takes one of the caller's
// onBehalfMailPerHour units (see Server.onBehalfMailLimiter), and a unit is NEVER
// given back once taken: a refund after the address is known makes a miss free
// whenever a failure can be provoked for one kind of address only (a NUL in
// guest_name was one). Refusals before the unit is taken (validation) cost
// nothing and are the same for every address.
func (s *Server) ResolveOnBehalf(ctx context.Context, actorID uuid.UUID, in *ticket.CreateInput,
	id *uuid.UUID, email *string, guestName, guestPhone string) error {
	bad := func(msg string) error {
		return &OnBehalfError{Status: http.StatusBadRequest, Code: "bad_request", Message: msg}
	}
	if id != nil && email != nil {
		return bad("only one of reporter_user_id and reporter_email may be given")
	}
	// Everything Create would refuse that the address does not decide, BEFORE
	// the address is looked at. What follows answers differently for an
	// address with an account and one without (email on and guest submission
	// off), so
	// reaching it with a request that was going to fail anyway would let a
	// caller learn which addresses have accounts without spending anything.
	if err := s.tickets.ValidateCreate(ctx, *in); err != nil {
		if errors.Is(err, ticket.ErrValidation) {
			return bad(err.Error())
		}
		return err
	}
	in.FiledBy = &actorID
	if id != nil && *id == actorID {
		// Naming yourself is not filing for somebody else, so the picker's rule
		// does not apply: an OAuth client's service user is no account the picker
		// offers, and naming its own id files exactly as leaving the field out.
		in.ReporterUserID = id
		in.FiledBy = nil
		return nil
	}
	r, err := s.resolveRequester(ctx, actorID, id, email, guestName, guestPhone)
	if err != nil {
		return err
	}
	if r.UserID != nil {
		in.ReporterUserID = r.UserID
		if *r.UserID == actorID {
			in.FiledBy = nil
		}
		return nil
	}
	// A service account is no account the picker offers, so its own address
	// finds none: naming it is naming yourself, as naming your own id is.
	if self, err := s.users.GetByID(ctx, actorID); err == nil && strings.EqualFold(self.Email, *r.GuestEmail) {
		in.ReporterUserID = &actorID
		in.FiledBy = nil
		return nil
	}
	// The guest link is what a guest ticket needs guest submission for
	// (#424): it answers 404 while the switch is off. With email off no link
	// is mailed at all, whatever the switch says, so the switch decides
	// nothing and staff may file; the answer warns no_link_sent (#858).
	if s.cfg.EmailEnabled() {
		sw, err := s.adminSvc.ReadGuestSwitches(ctx)
		if err != nil {
			return fmt.Errorf("reading the guest switches for a filing on someone's behalf: %w", err)
		}
		if !sw.Submission {
			return &OnBehalfError{Status: http.StatusBadRequest, Code: "guest_submission_required",
				Message: onBehalfGuestSubmissionOff}
		}
	}
	in.GuestEmail = r.GuestEmail
	in.GuestName = r.GuestName
	in.GuestPhone = r.GuestPhone
	return nil
}

// GET /api/v1/tickets/{id}
//
// The ticket is the one requireTicketAccess resolved (by UUID or tracking
// number, in any case) and authorised: one place decides who may see a ticket,
// for every role, and this handler neither looks it up a second time nor asks
// again. What is read around it, and what the viewer may see of it, is the view
// door's (Server.TicketView).
func (s *Server) handleGetTicket(w http.ResponseWriter, r *http.Request) {
	out, err := s.TicketView(r.Context(), authmw.GetViewer(r), ticketFrom(r), false)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, out)
}

// PATCH /api/v1/tickets/{id}
//
// Parse, build the patch, ask ticket.Service.ValidatePatch whether the whole
// request may be applied, apply it. Who may change a priority, reclassify or
// assign is the capability table's, asked first for every part of the request,
// and the rest of the checks are the service's: a refused request changes
// nothing (#421, #468).
func (s *Server) handleUpdateTicket(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	id := ticketIDFrom(r)

	var body struct {
		StatusID        *uuid.UUID `json:"status_id"`
		AssigneeUserID  *uuid.UUID `json:"assignee_user_id"`
		AssigneeGroupID *uuid.UUID `json:"assignee_group_id"`
		// ClearAssignee unassigns the ticket. It is a separate flag because
		// both fields above decode into *uuid.UUID, where an explicit JSON
		// null and an omitted key both arrive as nil — so there is no way to
		// say "set this to nobody" with them alone. Same shape as
		// clear_category on SLA policies.
		ClearAssignee bool       `json:"clear_assignee"`
		CategoryID    *uuid.UUID `json:"category_id"`
		TypeID        *uuid.UUID `json:"type_id"`
		ItemID        *uuid.UUID `json:"item_id"`
		// Priority is staff and admin only, and re-matches the ticket's SLA
		// policy, keeping its clock (#443). A string, not ticket.Priority,
		// so a value that is not a priority reaches the service and answers
		// 400 there instead of being dropped.
		Priority *string `json:"priority"`
	}
	// No body at all is {}: nothing to change. Only here, not in decodeJSON,
	// which every other route relies on to refuse an empty body.
	if !decodeOptionalJSON(w, r, &body) {
		return
	}

	if !s.requireUserIdentity(w, r) {
		return
	}
	actor := ticket.Actor{UserID: &a.UserID, Role: a.Role}

	// The whole request is one change: one transaction, one event (#506).
	patch := ticket.Patch{StatusID: body.StatusID}
	if body.ClearAssignee {
		// Explicitly to nobody. Previously unreachable: the UI sent both
		// fields as undefined, which serialised to {} and skipped this branch
		// entirely, so "Clear assignment" returned 200 and changed nothing.
		patch.Assign = &ticket.Assignment{}
	} else if body.AssigneeUserID != nil || body.AssigneeGroupID != nil {
		patch.Assign = &ticket.Assignment{UserID: body.AssigneeUserID, GroupID: body.AssigneeGroupID}
	}
	if body.CategoryID != nil || body.TypeID != nil || body.ItemID != nil {
		patch.CTI = &ticket.Classification{TypeID: body.TypeID, ItemID: body.ItemID}
		// Left zero without one, which ValidatePatch refuses.
		if body.CategoryID != nil {
			patch.CTI.CategoryID = *body.CategoryID
		}
	}
	if body.Priority != nil {
		p := ticket.Priority(*body.Priority)
		patch.Priority = &p
	}
	if err := s.tickets.ValidatePatch(r.Context(), authmw.GetViewer(r), id, patch); err != nil {
		handleError(w, err)
		return
	}
	t, err := s.tickets.Update(r.Context(), id, patch, actor)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, viewerJSON(authmw.GetViewer(r), t))
}

// POST /api/v1/tickets/{id}/replies
//
// What a reply may say and whom it tells is ticket.ShapeReply's, and the rest is
// the reply door's (Server.AddReply): this reads the body, calls the door and
// answers.
func (s *Server) handleAddReply(w http.ResponseWriter, r *http.Request) {
	key, ok := readIdempotencyKey(w, r)
	if !ok {
		return
	}
	var body struct {
		Body           string `json:"body"`
		Internal       bool   `json:"internal"`
		NotifyCustomer *bool  `json:"notify_customer"` // nil → defaults to true
		// Optional: plain (the default) or markdown. See restTextFormat.
		Format json.RawMessage `json:"format"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	format, err := restTextFormat(body.Format)
	if err != nil {
		handleError(w, err)
		return
	}
	t := ticketFrom(r)
	rk, err := idempotencyRequestKey(ticket.ScopeReply, key, t.ID, body)
	if err != nil {
		handleError(w, err)
		return
	}
	res, err := s.AddReply(r.Context(), authmw.GetViewer(r), t, ticket.ReplyRequest{
		Body: body.Body, Format: format, Internal: body.Internal, NotifyCustomer: body.NotifyCustomer, Key: rk,
	})
	if err != nil {
		writeDoorError(w, err)
		return
	}
	if res.Replayed {
		w.Header().Set(idempotentReplayedHeader, "true")
	}
	JSON(w, http.StatusCreated, res)
}

// GET /api/v1/tickets/{id}/replies
func (s *Server) handleListReplies(w http.ResponseWriter, r *http.Request) {
	id := ticketIDFrom(r)
	replies, err := s.tickets.ListReplies(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	// Access to the ticket is not access to the internal notes on it: the
	// reporter may read their own thread and must still not see staff-only
	// notes, nor who on the staff wrote the rest (ticket.RepliesFor).
	JSON(w, http.StatusOK, ticket.RepliesFor(authmw.GetViewer(r), replies))
}

// POST /api/v1/tickets/{id}/resolve
func (s *Server) handleResolveTicket(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	id := ticketIDFrom(r)
	var body struct {
		Notes string `json:"notes"`
	}
	// An empty body is valid (resolve with no notes); anything else that does
	// not parse is the client's mistake, not a reason to drop its notes (#421).
	if !decodeOptionalJSON(w, r, &body) {
		return
	}

	if !s.requireUserIdentity(w, r) {
		return
	}
	actor := ticket.Actor{UserID: &a.UserID, Role: a.Role}
	t, err := s.tickets.Resolve(r.Context(), id, body.Notes, actor)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, viewerJSON(authmw.GetViewer(r), t))
}

// POST /api/v1/tickets/{id}/reopen
//
// Force-reopens a Closed ticket, for the roles closed_reopen_policy allows
// (#349). Off by default, in which case every caller gets 409 ticket_closed
// with the reason; a requester gets 403 whatever the setting. The rule is
// ticket.Service.Reopen's, not decided here, so this route, a status change and
// Resolve cannot disagree about it.
func (s *Server) handleReopenTicket(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	// The capability table's, and its words: "users cannot directly reopen
	// tickets" for a requester; whether staff may is the policy (the service).
	if err := capability.Require(authmw.GetViewer(r), capability.TicketReopenClosed); err != nil {
		handleError(w, err)
		return
	}
	id := ticketIDFrom(r)
	targetID, err := s.reopenTargetStatusID(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	if !s.requireUserIdentity(w, r) {
		return
	}
	actor := ticket.Actor{UserID: &a.UserID, Role: a.Role}
	t, err := s.tickets.Reopen(r.Context(), id, targetID, actor)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, viewerJSON(authmw.GetViewer(r), t))
}

// POST /api/v1/tickets/{id}/follow-up
//
// The way forward from a Closed ticket (#349): a NEW ticket that starts open
// and links back to the closed one, which is left untouched. Closed is
// terminal by default, so this is the way forward in every mode; the reopen
// endpoint above is an alternative only where closed_reopen_policy allows it.
// Staff and admin, or the ticket's own requester; the rule lives in
// ticket.Service.CreateFollowUp and CreateRequesterFollowUpKeeping (ErrForbidden for
// anyone else, ErrNotClosed for a ticket that is not closed, ErrFollowUpExists
// for a requester's second) and the plumbing in the follow-up door
// (Server.CreateFollowUp).
func (s *Server) handleCreateFollowUp(w http.ResponseWriter, r *http.Request) {
	out, err := s.CreateFollowUp(r.Context(), authmw.GetViewer(r), ticketFrom(r))
	if err != nil {
		writeDoorError(w, err)
		return
	}
	JSON(w, http.StatusCreated, out)
}

// POST /api/v1/tickets/{id}/close
//
// Authorised here and not by the service (a recorded decision: the auto-close
// scheduler has no actor), by the capability table, whose words for every caller
// it refuses are "only admins can close tickets".
func (s *Server) handleCloseTicket(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	if err := capability.Require(authmw.GetViewer(r), capability.TicketClose); err != nil {
		handleError(w, err)
		return
	}
	id := ticketIDFrom(r)
	// The admin who pressed the button, not SystemActor: the authorisation
	// check above is this handler's job, and the actor is for attribution.
	if !s.requireUserIdentity(w, r) {
		return
	}
	if err := s.tickets.CloseAs(r.Context(), id, ticket.Actor{UserID: &a.UserID, Role: a.Role}); err != nil {
		handleError(w, err)
		return
	}
	t, err := s.tickets.GetByID(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, viewerJSON(authmw.GetViewer(r), t))
}

// POST /api/v1/tickets/{id}/links
func (s *Server) handleAddLink(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	sourceID := ticketIDFrom(r)
	var body struct {
		TargetID           uuid.UUID `json:"target_id"`
		LinkType           string    `json:"link_type"`
		ResolveAsDuplicate bool      `json:"resolve_as_duplicate"`
		ResolutionNotes    string    `json:"resolution_notes"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// The path gate authorised {id}; this request names a second ticket. Both
	// ends need the check, because the link is written onto the TARGET's
	// thread too: a reporting user could otherwise mark a ticket it cannot
	// read as a duplicate of its own, and tell existing from nonexistent
	// target ids by the difference between 204 and a foreign-key failure.
	ok, err := s.canViewTicketID(r, body.TargetID)
	if err != nil {
		handleError(w, err)
		return
	}
	if !ok {
		ticketNotFound(w, body.TargetID.String())
		return
	}

	if !s.requireUserIdentity(w, r) {
		return
	}
	actor := ticket.Actor{UserID: &a.UserID, Role: a.Role}

	// If resolve_as_duplicate is true, validate that link_type is actually duplicate_of
	if body.ResolveAsDuplicate && ticket.LinkType(body.LinkType) != ticket.LinkDuplicateOf {
		Error(w, http.StatusBadRequest, "bad_request", "resolve_as_duplicate can only be used with duplicate_of link type")
		return
	}

	if body.ResolveAsDuplicate {
		// Resolve the source ticket as a duplicate of the target in one transaction.
		t, err := s.tickets.ResolveAsDuplicate(r.Context(), authmw.GetViewer(r), sourceID, body.TargetID, body.ResolutionNotes, actor)
		if err != nil {
			handleError(w, err)
			return
		}
		JSON(w, http.StatusOK, viewerJSON(authmw.GetViewer(r), t))
		return
	}

	// Original path: just create the link.
	if err := s.tickets.AddLink(r.Context(), authmw.GetViewer(r), sourceID, body.TargetID, ticket.LinkType(body.LinkType), actor); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/tickets/{id}/links/{targetId}/{linkType}
func (s *Server) handleRemoveLink(w http.ResponseWriter, r *http.Request) {
	sourceID := ticketIDFrom(r)
	targetID, err := uuid.Parse(chi.URLParam(r, "targetId"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid target ID")
		return
	}
	// The same check the other end of this pair makes, and for the same
	// reason: the link lives on the TARGET's thread too, so removing one
	// touches a ticket this request has not been authorised for. Without it a
	// reporting user could delete a link staff had put on their ticket —
	// "duplicate of GHD-2026-000123" is a staff judgement about the queue,
	// not something the reporter gets to overrule — and could tell a real
	// target id from an invented one by the difference between 204 and a
	// failure. See #211.
	ok, err := s.canViewTicketID(r, targetID)
	if err != nil {
		handleError(w, err)
		return
	}
	if !ok {
		ticketNotFound(w, targetID.String())
		return
	}

	// And it is a staff decision to make: the route is staff-and-administrators
	// and ticket.Service.RemoveLink refuses anybody else itself.
	a := authmw.GetActor(r)

	lt := ticket.LinkType(chi.URLParam(r, "linkType"))
	// An unrecognized link type would otherwise delete nothing and still
	// answer 204 — not incorrect (there is indeed no such link), but silently
	// misleading about why nothing happened. See #201.
	if !lt.Valid() {
		Error(w, http.StatusBadRequest, "bad_request", "invalid link type")
		return
	}
	// Unlike adding a link, removing one has never required a credential with a
	// person behind it, so that stays: such a caller is announced with no actor.
	actor := ticket.Actor{Role: a.Role}
	if a.UserID != uuid.Nil {
		actor.UserID = &a.UserID
	}
	if err := s.tickets.RemoveLink(r.Context(), authmw.GetViewer(r), sourceID, targetID, lt, actor); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/v1/tickets/{id}/history
func (s *Server) handleListStatusHistory(w http.ResponseWriter, r *http.Request) {
	id := ticketIDFrom(r)
	// Status history is ticket content: gate it on the same rule as the ticket.
	{
		t, err := s.tickets.GetByID(r.Context(), id)
		if err != nil {
			handleError(w, err)
			return
		}
		ok, err := s.canViewTicket(r, t)
		if err != nil {
			handleError(w, err)
			return
		}
		if !ok {
			ticketNotFound(w, id.String())
			return
		}
	}
	history, err := s.tickets.ListStatusHistory(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, s.maskStatusHistory(r.Context(), history))
}

// statusHistoryEntryView is a status timeline row as sent: the entry, with
// changed_by_masked when its name was withheld, so the label "Requester" is not
// mistaken for an account called that (the same flag as actor_masked).
type statusHistoryEntryView struct {
	ticket.StatusHistoryEntry
	ChangedByMasked bool `json:"changed_by_masked,omitempty"`
}

// maskStatusHistory applies the requester-name mask to the status timeline, by
// the rule the Activity feed beside it uses (auditActorName, the ticket log
// view): who changed a status is audit output, so it must not name a requester
// where the feed would not. changed_by_user_id stays, as actor_id does. One
// lookup for all the people on the timeline.
func (s *Server) maskStatusHistory(ctx context.Context, history []ticket.StatusHistoryEntry) []statusHistoryEntryView {
	out := make([]statusHistoryEntryView, len(history))
	for i, h := range history {
		out[i] = statusHistoryEntryView{StatusHistoryEntry: h}
	}
	// The lookup runs under every value of the setting: "a deleted account" is
	// not the requester mask's to decide, so it is withheld even where the
	// ticket log does not mask requesters (admin_log). Only the "Requester"
	// label is behind the setting.
	maskRequesters := s.masksRequestersIn(ctx, admin.MaskRequesterNamesTicketLog)
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, h := range history {
		if h.ChangedByUserID != nil && !seen[*h.ChangedByUserID] {
			seen[*h.ChangedByUserID] = true
			ids = append(ids, *h.ChangedByUserID)
		}
	}
	if len(ids) == 0 {
		return out
	}
	// Fails closed: a name stays only for an account positively found and known
	// to be staff or an administrator. The name on the row comes from a join, not
	// from this lookup, so an account the lookup does not return still has its
	// name in the row, and must not be shown. One that is not returned is a
	// deleted account, of any role, and is called that (owner, 2026-11-11); one
	// whose role is a requester's is masked, where the setting masks. When the
	// lookup itself fails nothing is known, so every name is withheld as the
	// requester mask, whatever the setting.
	roles := map[uuid.UUID]user.Role{}
	users, err := s.users.GetByIDs(ctx, ids)
	if err != nil {
		slog.ErrorContext(ctx, "resolving status history roles failed", "error", err)
	}
	for _, u := range users {
		roles[u.ID] = u.Role
	}
	for i := range out {
		id := out[i].ChangedByUserID
		if id == nil {
			continue
		}
		role, found := roles[*id]
		switch {
		case err != nil:
			out[i].ChangedByName, out[i].ChangedByMasked = "Requester", true
		case !found:
			out[i].ChangedByName = deletedAccountName
		case maskRequesters && role == user.RoleUser:
			out[i].ChangedByName, out[i].ChangedByMasked = "Requester", true
		}
	}
	return out
}

// ticketAuditEntryView is what handleListTicketAudit returns: enough to
// answer "who did what, and when" for every viewer, plus the field-level
// before/after diff for the viewers #129's own settled-later question
// allows it for. Before/After are omitted (not merely null) for anyone who
// does not clear that gate — see the role switch in handleListTicketAudit.
type ticketAuditEntryView struct {
	ID          uuid.UUID      `json:"id"`
	Action      string         `json:"action"`
	ActorID     *uuid.UUID     `json:"actor_id"`
	ActorName   string         `json:"actor_name,omitempty"`
	ActorMasked bool           `json:"actor_masked,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	Before      map[string]any `json:"before,omitempty"`
	After       map[string]any `json:"after,omitempty"`
	// Names: see adminAuditEntryView.Names.
	Names map[string]auditName `json:"names,omitempty"`

	// Via and CredentialKind say which door the entry came through and what
	// kind of credential opened it ("via MCP", "via API key"). There is no
	// credential id here: which key it was is the admin audit view's to say
	// (DESIGN, "Which door, which credential").
	Via            string `json:"via,omitempty"`
	CredentialKind string `json:"credential_kind,omitempty"`
}

// GET /api/v1/tickets/{id}/audit
//
// #129: a per-ticket activity feed next to the status timeline. Staff and
// admin only (the route sits behind RequireRole in routes.go, after the
// ticket-access check, so a ticket out of reach is a 404 first): since
// 2026-10-15 a requester sees the ticket's current state and its
// conversation, not its history or audit trail, and is refused with 403.
//
// The RoleUser branch below, which withholds the actor of assigned/unassigned
// entries, is therefore unreachable today. It is kept as a second safeguard
// (assignment is staff/admin-only, see the ticket.assign capability cell, and nothing else on a
// ticket discloses that actor's identity to a reporting user), so that loosening
// the route gate by mistake does not start naming staff to requesters; the
// same way VisibleReplies withholds internal-note authorship.
//
// The field-level before/after diff is a second, independent gate, settled
// by the admin-wide view's own design round: admin always sees it; staff
// sees it only when admin.KeyStaffCanViewTicketChangeHistory is on (off by
// default — #325 shipped without it, and turning on a wider disclosure
// silently during an upgrade is not this endpoint's call to make); a
// reporting user never sees it, full stop, independent of the setting. What
// is shown is redacted the same way the admin-wide view redacts it — see
// audit.Redact — because a sensitive field name would be exactly as
// sensitive here as there.
func (s *Server) handleListTicketAudit(w http.ResponseWriter, r *http.Request) {
	id := ticketIDFrom(r)
	role := authmw.GetActor(r).Role
	showDiff := role == user.RoleAdmin ||
		(role == user.RoleStaff && s.adminSvc.StaffCanViewTicketChangeHistory(r.Context()))

	// Follow and unfollow entries (#441): administrators always, staff only
	// when the administrator allows it, a requester never. Left out by the
	// query rather than dropped afterwards, so they never count toward the
	// feed's cap and cannot push the ticket's real history off it.
	showFollow := role == user.RoleAdmin ||
		(role == user.RoleStaff && s.adminSvc.StaffCanViewFollowAudit(r.Context()))
	entries, err := s.tickets.ListAuditFeed(r.Context(), id, showFollow)
	if err != nil {
		handleError(w, err)
		return
	}
	// Before the diff gate: with the diff off, the action alone would still say
	// the ticket is linked to one the links list hides from this viewer.
	entries, err = ticket.AuditEntriesFor(authmw.GetViewer(r), entries, s.canViewLinkEnd(r, ticketFrom(r)))
	if err != nil {
		handleError(w, err)
		return
	}

	views := make([]ticketAuditEntryView, len(entries))
	// Cached per request: the same actor (an assignee working a long
	// thread, say) can appear on many entries, and a lookup miss (the
	// account was later deleted) is cached too, so it costs one failed
	// GetByID rather than one per entry.
	maskRequesters := s.masksRequestersIn(r.Context(), admin.MaskRequesterNamesTicketLog)
	names := make(map[uuid.UUID]auditActor)
	diffs := make([]map[string]any, 0, 2*len(entries))
	for i, e := range entries {
		v := ticketAuditEntryView{
			ID: e.ID, Action: e.Action, ActorID: e.ActorID, CreatedAt: e.CreatedAt,
			Via: e.Via, CredentialKind: e.CredentialKind,
		}
		// A viewer who may see follow entries always gets their before and
		// after, redacted like any diff: an unfollowed entry written when a
		// ticket was reassigned has the reassigning actor as its actor, and
		// without the diff it would read as that person stopping, not as
		// whose follow it was.
		if showDiff || (showFollow && ticket.IsFollowAuditAction(e.Action)) {
			v.Before, v.After = audit.Redact(e.Before, e.After)
			diffs = append(diffs, v.Before, v.After)
		}
		if role == user.RoleUser && (e.Action == "assigned" || e.Action == "unassigned") {
			v.ActorID = nil
			// The door and the kind say how that member of staff worked (a key,
			// the MCP surface): not for a reporting user to read either.
			v.Via, v.CredentialKind = "", ""
			views[i] = v
			continue
		}
		if e.ActorID != nil {
			a, cached := names[*e.ActorID]
			if !cached {
				u, err := s.users.GetByID(r.Context(), *e.ActorID)
				switch {
				case err == nil:
					a = auditActorName(u, maskRequesters)
				case errors.Is(err, user.ErrNotFound):
					// Account since deleted; actor_id stays (it is a fact
					// about what happened). The view says "Deleted account",
					// of any role, and never the name (owner, 2026-11-11).
					a = auditActor{name: deletedAccountName}
				default:
					slog.ErrorContext(r.Context(), "resolving audit actor name failed", "actor_id", *e.ActorID, "error", err)
				}
				names[*e.ActorID] = a
			}
			v.ActorName = a.name
			v.ActorMasked = a.masked
		}
		views[i] = v
	}
	// See handleListAdminAudit: resolved from the diffs as sent, in one batch.
	if len(diffs) > 0 {
		resolved := s.resolveAuditNames(r.Context(), maskRequesters, mayReadGroups(authmw.GetActor(r)), diffs...)
		for i := range views {
			views[i].Names = resolved.forEntry(views[i].Before, views[i].After)
		}
	}
	JSON(w, http.StatusOK, views)
}

// GET /api/v1/tickets/{id}/links
//
// Links are staff data: the route is staff-and-administrators, and a staff
// member in scope (#391) is sent only the links whose other end they may open
// (ticket.LinksFor).
func (s *Server) handleListLinks(w http.ResponseWriter, r *http.Request) {
	t := ticketFrom(r)
	links, err := s.tickets.ListLinks(r.Context(), t.ID)
	if err != nil {
		handleError(w, err)
		return
	}
	links, err = ticket.LinksFor(authmw.GetViewer(r), links, s.canViewLinkEnd(r, t))
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, links)
}

// canViewLinkEnd says whether the caller may open the ticket at one end of a
// link of t's. The links list and the audit feed both ask it.
func (s *Server) canViewLinkEnd(r *http.Request, t ticket.Ticket) func(uuid.UUID) (bool, error) {
	return func(id uuid.UUID) (bool, error) {
		if id == t.ID {
			return true, nil // the gate already let the request in
		}
		other, err := s.tickets.GetByID(r.Context(), id)
		if errors.Is(err, ticket.ErrNotFound) {
			return false, nil // an end that is not there is not one they can open
		}
		if err != nil {
			return false, err
		}
		return s.canViewTicket(r, other)
	}
}

// Routing works out who a newly created ticket may be routed to, best first:
// the CTI-scoped group, else the global group, else the round-robin users, else
// nobody. Every door that creates a ticket calls it (REST create, the follow-ups,
// the guest form, and the MCP tools through mcp.Router), because a follow-up is a
// new ticket and goes through the same routing (#349). The ticket service assigns
// the first one the assignment accepts, inside the create's transaction (#506).
func (s *Server) Routing(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) ([]ticket.Assignment, error) {
	matched, err := s.groups.GetGroupsForTicket(ctx, categoryID, typeID)
	if err != nil {
		// A rule that cannot be read is not "no rule": the create is refused, and
		// no tracking number is taken, rather than filed on the fallback.
		return nil, fmt.Errorf("routing the ticket: %w", err)
	}
	if len(matched) > 0 {
		gid := matched[0].ID
		return []ticket.Assignment{{GroupID: &gid}}, nil
	}
	if gid := s.adminSvc.AutoAssignGroupID(ctx); gid != nil {
		return []ticket.Assignment{{GroupID: gid}}, nil
	}
	uids := s.adminSvc.AutoAssignUserIDs(ctx)
	if len(uids) == 0 {
		return nil, nil
	}
	return s.roundRobin(uids), nil
}

// roundRobin offers every user, rotated from the next slot. The turn is taken
// with one atomic add, so creates that overlap each get their own.
//
// Nothing removes a departed colleague from this setting, so the list
// outlives them. Assign refuses a deleted, disabled or non-staff account —
// but taking their slot and giving up would silently leave every Nth ticket
// unassigned, which is a queue that quietly loses a share of its work. The
// whole list is offered, rotated, so the next one is tried instead.
func (s *Server) roundRobin(uids []uuid.UUID) []ticket.Assignment {
	start := s.rrIdx.Add(1)
	out := make([]ticket.Assignment, len(uids))
	for i := range uids {
		uid := uids[(start+uint64(i))%uint64(len(uids))]
		out[i] = ticket.Assignment{UserID: &uid}
	}
	return out
}

// reopenTargetStatusID resolves the configured reopen target, falling back to
// the New system status when it does not resolve.
//
// It can fail to resolve: the setting takes any string, and a custom status can
// be deleted while still configured here. Passing uuid.Nil through hit the
// status_id foreign key mid-transaction and took the user's reply with it, so a
// customer replying to their own resolved ticket got a 500 because an
// administrator had mistyped a setting. The fallback keeps the customer
// working; the misconfiguration is an admin problem and is logged.
//
// Resolved and Closed are never a target: PATCH refuses them, and a value
// stored before that refusal falls back to New.
//
// Shared by the authenticated reply path and the guest reply path: both reopen
// a Resolved ticket inside the window, and need to land on the same status a
// misconfigured or absent setting should fall back to, and the force-reopen
// endpoint (#349), which lands there too.
func (s *Server) reopenTargetStatusID(ctx context.Context) (uuid.UUID, error) {
	statuses, err := s.tickets.ListStatuses(ctx)
	if err != nil {
		// Returned rather than swallowed. Extracting this from handleAddReply
		// briefly turned a database failure into uuid.Nil, which the domain
		// reads as a misconfigured setting and refuses with 400 "no valid
		// reopen target status is configured" — an outage reported as an
		// administrator's typo.
		return uuid.Nil, err
	}
	want := s.adminSvc.ReopenTargetStatusName(ctx)
	inactive := false
	for _, st := range statuses {
		if st.Name != want || st.Name == ticket.StatusNameResolved || st.Name == ticket.StatusNameClosed {
			continue
		}
		// A deactivated status is retired for everyone, so nothing is reopened
		// into it. The target is chosen by name from active statuses and can
		// be deactivated afterwards; reopening then goes to New, like an
		// unresolvable name, until an administrator picks another. The admin
		// security warnings say so.
		if !st.Active {
			inactive = true
			break
		}
		return st.ID, nil
	}
	for _, st := range statuses {
		if st.Name == ticket.StatusNameNew {
			// One message, for the one condition that applies.
			if inactive {
				slog.WarnContext(ctx, "configured reopen target status is inactive; falling back to New",
					"configured", want)
			} else {
				slog.WarnContext(ctx, "configured reopen target status does not exist; falling back to New",
					"configured", want)
			}
			return st.ID, nil
		}
	}
	return uuid.Nil, nil
}

// categoryIsOpen reports whether a category is one a reporter may file into.
//
// Active categories only. An archived category is one an administrator has
// deliberately taken out of circulation, and the list a reporter is offered
// does not contain it — so filing into one means the id came from somewhere
// else, which is not a thing to accept silently.
//
// Staff are held to the same rule by the ticket service (refuseArchivedPick,
// #421); this is the reporter's check, made ahead of it for the reporter's
// own wording and so the guest form can use it before anything is written.
func (s *Server) categoryIsOpen(ctx context.Context, id uuid.UUID) error {
	cats, err := s.categories.ListCategories(ctx, true)
	if err != nil {
		return classificationFault(err)
	}
	for _, c := range cats {
		if c.ID == id {
			return nil
		}
	}
	return errors.New("category_id is not an active category")
}

// classificationFault is a failure to look at the classification, which is not a
// refusal of it: ticket.ErrLookupFailed keeps the follow-up from answering it as
// the caller's mistake.
func classificationFault(err error) error {
	return fmt.Errorf("checking the classification: %w: %w", ticket.ErrLookupFailed, err)
}

// followUpKeep is which levels of a closed ticket's classification a
// requester's follow-up carries (#711): the levels the one policy lets that
// requester see (lv), less any level the original holds that has been archived
// since. It falls back to the deepest level still active, silently and not as a
// refusal: an archived item keeps the type, an archived type keeps the category
// alone. A level the original does not hold is simply not carried. With the
// settings off that is what it always was for the levels the requester sees.
// A lookup that fails is a fault, not an archived level.
func (s *Server) followUpKeep(ctx context.Context, orig ticket.Ticket, lv catalogue.Levels) (catalogue.Levels, error) {
	keep := lv
	if orig.TypeID == nil {
		keep.Types, keep.Items = false, false
		return keep, nil
	}
	ty, err := s.categories.GetType(ctx, *orig.TypeID)
	if err != nil && !errors.Is(err, category.ErrNotFound) {
		return catalogue.Levels{}, classificationFault(err)
	}
	if err != nil || !ty.Active {
		return catalogue.Levels{}, nil
	}
	if orig.ItemID != nil {
		it, err := s.categories.GetItem(ctx, *orig.ItemID)
		if err != nil && !errors.Is(err, category.ErrNotFound) {
			return catalogue.Levels{}, classificationFault(err)
		}
		if err != nil || !it.Active {
			keep.Items = false
		}
	}
	return keep, nil
}

// requesterClassificationOpen is the creation rule a requester is held to for a
// ticket's classification, as handleCreateTicket applies it: the category must
// be active, and the type and item, when there are any, active too. A
// requester's follow-up is a new ticket and is held to it (#349); a staff
// follow-up copies the closed ticket's classification and is not.
func (s *Server) requesterClassificationOpen(ctx context.Context, categoryID uuid.UUID, typeID, itemID *uuid.UUID) error {
	if err := s.categoryIsOpen(ctx, categoryID); err != nil {
		return err
	}
	if typeID != nil {
		ty, err := s.categories.GetType(ctx, *typeID)
		if err != nil && !errors.Is(err, category.ErrNotFound) {
			return classificationFault(err)
		}
		if err != nil || ty.CategoryID != categoryID {
			return errors.New("type_id does not belong to category_id")
		}
		if !ty.Active {
			return errors.New("type_id is not an active type")
		}
	}
	if itemID != nil {
		if typeID == nil {
			return errors.New("item_id needs a type_id")
		}
		it, err := s.categories.GetItem(ctx, *itemID)
		if err != nil && !errors.Is(err, category.ErrNotFound) {
			return classificationFault(err)
		}
		if err != nil || it.TypeID != *typeID {
			return errors.New("item_id does not belong to type_id")
		}
		if !it.Active {
			return errors.New("item_id is not an active item")
		}
	}
	return nil
}

// requireUserIdentity refuses a credential that has nobody behind it, and
// reports whether the caller may go on.
//
// An OAuth client actor carries no user id. Everything below records who
// acted — an audit entry, a status-history row, a reply's author, a ticket's
// reporter — and all of those are foreign keys to users, so uuid.Nil reached
// the insert and came back 500 with a constraint name in the log. Some of
// those writes had already taken a tracking number from the sequence.
//
// The scope catalogue advertises tickets:write to OAuth clients, so this is a
// capability the API offers and cannot deliver. Saying so is the honest
// answer: the request is not malformed and the server is not broken, the
// credential simply is not a person.
func (s *Server) requireUserIdentity(w http.ResponseWriter, r *http.Request) bool {
	a := authmw.GetActor(r)
	if a == nil || a.UserID == uuid.Nil {
		Error(w, http.StatusForbidden, "user_identity_required", noUserIdentityMessage)
		return false
	}
	return true
}
