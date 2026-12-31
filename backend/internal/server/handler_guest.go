package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"

	"github.com/go-chi/chi/v5"
)

// The guest surface, mounted outside the ticket router.
//
// Deliberately not achieved by relaxing RequireRole on /tickets. Doing that
// would put all nineteen routes under /tickets/{id} in the position of each
// re-deriving whether the caller is a guest and what that permits — which is
// the shape of the BFLA fixed in 1.2.0, where the check lived in two handlers
// and not in the seventeen beneath them. Here /tickets keeps one total rule:
// you are signed in, or you are not there.

// guestTicketFromRequest returns the ticket the request's token named. A request
// that names no ticket is ticket.ErrNotFound; any other error is a fault reading
// it.
//
// The id comes from the middleware, never from the URL or the body, so there
// is no parameter for a guest to change.
func (s *Server) guestTicketFromRequest(r *http.Request) (ticket.Ticket, error) {
	id, ok := authmw.GuestTicketID(r)
	if !ok {
		return ticket.Ticket{}, ticket.ErrNotFound
	}
	t, err := s.tickets.GetByID(r.Context(), id)
	if err != nil {
		return ticket.Ticket{}, fmt.Errorf("reading the guest's ticket: %w", err)
	}
	return t, nil
}

// POST /api/v1/guest/tickets
//
// 404 when guest submission is off, not 403: an instance that does not offer
// this should not advertise that it could.
func (s *Server) handleGuestCreateTicket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	submission, err := s.adminSvc.ReadGuestSubmission(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if !submission {
		Error(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	// Keyed on the source address, like signup, which is the only key there is
	// when there is no account to key on.
	if !allowOrRefuse(ctx, w, s.loginLimiter, "guest-submit:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}

	// No type_id unless guests_show_types is on, and no item_id unless
	// guests_show_items is too (#711: the levels guests are shown).
	// DESIGN.md gives a guest the category only by default, and accepting them
	// unchecked cost more than a mismatched form: they went to the database
	// unvalidated, so a random uuid hit a foreign key AFTER NextSeq had
	// consumed a tracking number — an unauthenticated 500 that burns a number
	// from the sequence on every call. They are raw here so that, while the
	// level is not shown, whatever a client sends under its name is ignored as
	// it always was, a malformed value included; once it is shown it is
	// parsed and checked before anything is written (see guestPick).
	//
	// custom_fields takes only the fields an administrator offered to guests on
	// this category (customfield.Service.GuestFields), and anything else is a
	// 400: see CheckGuestValues.
	var body struct {
		Subject     string          `json:"subject"`
		Description string          `json:"description"`
		Format      json.RawMessage `json:"format"` // optional; see restTextFormat
		CategoryID  uuid.UUID       `json:"category_id"`
		TypeID      json.RawMessage `json:"type_id"`
		ItemID      json.RawMessage `json:"item_id"`
		GuestEmail  string          `json:"guest_email"`
		GuestName   string          `json:"guest_name"`
		GuestPhone  string          `json:"guest_phone"`
		// Refused when present: the visitor does not choose a channel (#130).
		SourceChannel json.RawMessage   `json:"source_channel"`
		CustomFields  map[string]string `json:"custom_fields"`
		// accepted and ignored since 1.3.0: a guest does not choose a priority
		// (the ticket takes the default, and TestCTIChoice_GuestOn_StillCannotSetPriority pins
		// it), and a form built for signed-in users sends one.
		Priority json.RawMessage `json:"priority"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if _, refusal := restCreateChannel(nil, body.SourceChannel, false); refusal != "" {
		Error(w, http.StatusBadRequest, "bad_request", refusal)
		return
	}
	descFormat, err := restTextFormat(body.Format)
	if err != nil {
		handleError(w, err)
		return
	}

	email := strings.TrimSpace(body.GuestEmail)
	if email == "" {
		Error(w, http.StatusBadRequest, "bad_request", "guest_email is required")
		return
	}
	// Required, as DESIGN.md says. Staff answering a ticket from a stranger
	// need something to address.
	name := strings.TrimSpace(body.GuestName)
	if name == "" {
		Error(w, http.StatusBadRequest, "bad_request", "guest_name is required")
		return
	}
	// Checked before anything is written. The category is the one id a guest
	// supplies, and an unknown one would otherwise reach the foreign key after
	// the tracking number had already been taken.
	//
	// Active categories only, and the same list the public form is offered, so
	// an archived category cannot be selected by anyone who kept the id.
	cats, err := s.categories.ListCategories(ctx, true)
	if err != nil {
		handleError(w, err)
		return
	}
	known := false
	for _, c := range cats {
		if c.ID == body.CategoryID {
			known = true
			break
		}
	}
	if !known {
		Error(w, http.StatusBadRequest, "bad_request", "category_id is not a category open to guests")
		return
	}
	// The Type and Item, only for a level guests are shown (#711: the one
	// policy). Refused before anything is written, like every other check here.
	// The chain (the type belongs to the category, the item to the type, nothing
	// archived) is the ticket service's, the same code staff go through.
	levels, err := s.guestLevels(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	typeID, itemID, err := guestPick(levels, body.TypeID, body.ItemID)
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	// Refused before anything is written, so a bad value spends no tracking
	// number (#627).
	if err := s.customFields.CheckGuestValues(ctx, body.CategoryID, body.CustomFields); err != nil {
		handleError(w, err)
		return
	}
	// Priority is not taken from the request. A guest setting their own ticket
	// to critical is a queue anyone on the internet can jump.
	route, err := s.Routing(ctx, body.CategoryID, typeID) // nil unless they were let choose one (#711)
	if err != nil {
		handleError(w, err)
		return
	}
	in := ticket.CreateInput{
		Subject:           body.Subject,
		Description:       body.Description,
		DescriptionFormat: descFormat,
		SourceChannel:     ticket.ChannelGuest,
		CategoryID:        body.CategoryID,
		TypeID:            typeID,
		ItemID:            itemID,
		Priority:          ticket.PriorityMedium,
		GuestEmail:        &email,
		GuestName:         name,
		GuestPhone:        strings.TrimSpace(body.GuestPhone),
		TrackingPrefix:    s.adminSvc.TicketPrefix(ctx),
		AutoAssign:        route,
	}
	t, err := s.tickets.Create(ctx, in)
	if err != nil {
		if errors.Is(err, ticket.ErrValidation) {
			Error(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		handleError(w, err)
		return
	}

	// Best-effort once the ticket exists, as for every other door. The write is
	// held to the offered fields again (SetGuestCreationValues), so a field
	// withdrawn since the check above is dropped rather than stored. What was
	// dropped is not reported: the guest is told only the tracking number. As in
	// that door, a client that hangs up now does not lose them.
	fieldsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backgroundWriteTimeout)
	defer cancel()
	if _, err := s.customFields.SetGuestCreationValues(fieldsCtx, t.ID, t.CategoryID, body.CustomFields); err != nil {
		slog.ErrorContext(ctx, "saving custom field values on a guest ticket failed; the ticket was created without them",
			"ticket_id", t.ID, "error", err)
		// The ticket exists and the guest has no warnings channel, so they are
		// told what happened in a success-like answer (owner, 2026-11-11: "Say it
		// was filed, check email"): received, some details not saved, and the
		// emailed link is where to add them. Not a 500, which invites a retry
		// that files the ticket twice. The tracking number is given, as on
		// success. Values are bounded, so this is a database fault.
		if len(body.CustomFields) > 0 {
			JSON(w, http.StatusCreated, guestValuesNotSaved{
				TrackingNumber:    string(t.TrackingNumber),
				CustomFieldsSaved: false,
				Notice:            guestValuesNotSavedNotice,
			})
			return
		}
	}

	// The tracking number and nothing else. Not the ticket id, not the token:
	// the token goes by email, so possession of the mailbox is the credential.
	// Answering with it here would hand access to whoever sent the request,
	// which is not necessarily whoever owns the address.
	JSON(w, http.StatusCreated, guestJSON(map[string]string{
		"tracking_number": string(t.TrackingNumber),
	}))
}

// guestPick reads the Type and Item a guest chose, for the levels guests are
// shown (#711). Both are optional. A level that is not shown is not read at all,
// so an id sent for it, a malformed one included, is ignored as it always was.
// A malformed id for a shown level is an error the guest is told. Everything
// else is ticket.Service.Create's, which every ticket goes through and which
// answers a 400 before a tracking number is taken: the type must be one of the
// category and the item one of the type (an item needs its type), and nothing
// archived is accepted.
func guestPick(lv catalogue.Levels, rawType, rawItem json.RawMessage) (typeID, itemID *uuid.UUID, err error) {
	if lv.Types {
		if typeID, err = optionalID("type_id", rawType); err != nil {
			return nil, nil, err
		}
	}
	if lv.Types && lv.Items {
		if itemID, err = optionalID("item_id", rawItem); err != nil {
			return nil, nil, err
		}
	}
	return typeID, itemID, nil
}

// optionalID parses a JSON string that is a UUID, or nothing: an absent key,
// null and "" all read as no choice.
func optionalID(name string, raw json.RawMessage) (*uuid.UUID, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var s *string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%s is not a valid id", name)
	}
	if s == nil || *s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(*s)
	if err != nil {
		return nil, fmt.Errorf("%s is not a valid id", name)
	}
	return &id, nil
}

// guestValuesNotSaved is the answer to a guest whose ticket was filed but whose
// custom field values could not be saved. Its own struct, so what a guest is told
// is exactly this.
type guestValuesNotSaved struct {
	TrackingNumber    string `json:"tracking_number"`
	CustomFieldsSaved bool   `json:"custom_fields_saved"`
	Notice            string `json:"notice"`
}

const guestValuesNotSavedNotice = "We received your request, but some of the details you entered could not be saved. " +
	"Check your email for the link to your ticket, and add the details there."

// guestField is one custom field as the public form is told about it, and the
// whole of what an anonymous visitor learns of the operator's fields. It is a
// struct of its own, never a customfield type, so that a key added to those
// later (where a field is attached, whether it is active, the options retired)
// reaches a guest only by being added here on purpose.
type guestField struct {
	ID        uuid.UUID             `json:"id"`
	Name      string                `json:"name"`
	FieldType customfield.FieldType `json:"field_type"`
	Options   []string              `json:"options,omitempty"`
	Required  bool                  `json:"required"`
	// The longest value the form may send, in characters: what the API will
	// accept, so the form can set maxlength (the field's own limit, else the type's).
	MaxLength int `json:"max_length"`
}

// GET /api/v1/guest/fields?category_id=
//
// The fields the public form offers under a category: the ones an administrator
// switched on for guests, and nothing else (customfield.Service.FormFieldsFor for
// the guest form's viewer, which asks GuestFields).
// 404 when guest submission is off, like every guest route; throttled on the
// source address, because it is an unauthenticated read of the operator's data.
// A category that is not open to guests is a 400, the same answer and the same
// test as POST /guest/tickets gives, so the two cannot disagree about it.
//
// The viewer is built last of the refusals that need none: a 404 and a 429 cost
// the server no settings read, so an anonymous caller cannot make it do that work
// for nothing.
func (s *Server) handleGuestFields(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	submission, err := s.adminSvc.ReadGuestSubmission(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if !submission {
		Error(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	// Its own key, apart from guest-submit, and the same per-address budget.
	if !allowOrRefuse(ctx, w, s.loginLimiter, "guest-fields:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}
	authmw.BuildViewer(s.guestFormViewer)(http.HandlerFunc(s.serveGuestFields)).ServeHTTP(w, r)
}

// serveGuestFields answers once handleGuestFields has let the request through and
// the guest form's viewer is in its context.
func (s *Server) serveGuestFields(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	categoryID, err := uuid.Parse(r.URL.Query().Get("category_id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "category_id is required")
		return
	}
	cats, err := s.categories.ListCategories(ctx, true)
	if err != nil {
		handleError(w, err)
		return
	}
	open := false
	for _, c := range cats {
		open = open || c.ID == categoryID
	}
	if !open {
		Error(w, http.StatusBadRequest, "bad_request", "category_id is not a category open to guests")
		return
	}
	// The viewer is the guest form's (guestFormViewer), so what a signed-in caller
	// sees here is the guest form's answer, not their own.
	offered, err := s.customFields.FormFieldsFor(ctx, authmw.GetViewer(r), categoryID, nil, nil, false)
	if err != nil {
		handleError(w, err)
		return
	}
	out := make([]guestField, 0, len(offered))
	for _, a := range offered {
		out = append(out, guestField{
			ID: a.FieldDefID, Name: a.FieldDef.Name, FieldType: a.FieldDef.FieldType,
			Options: a.FieldDef.Options, Required: a.RequiredOnNew, MaxLength: a.FieldDef.EffectiveMaxLength(),
		})
	}
	JSON(w, http.StatusOK, out)
}

// GET /api/v1/guest/ticket
func (s *Server) handleGuestGetTicket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, ok := s.admitGuest(w, r, guestLinkMayReach)
	if !ok {
		return
	}
	replies, err := s.tickets.ListReplies(r.Context(), t.ID)
	if err != nil {
		handleError(w, err)
		return
	}
	statuses, err := s.tickets.ListStatuses(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	statusName := ""
	for _, st := range statuses {
		if st.ID == t.StatusID {
			statusName = st.Name
			break
		}
	}

	// Only whether one exists (#625), so the page stops offering a follow-up
	// the route would refuse. Not which ticket: its link goes by mail.
	var followUp *ticket.FollowUpRef
	if s.tickets.IsClosed(t) {
		if followUp, err = s.tickets.FollowUpOf(ctx, t.ID,
			func(target ticket.Ticket) (bool, error) { return sameGuest(t, target), nil }); err != nil {
			handleError(w, err)
			return
		}
	}

	// A deliberately narrow view, built here rather than returning the ticket.
	// Marshalling ticket.Ticket would ship assignee ids, group ids, the
	// reporter id and the resolution notes to someone with no account, and
	// would keep doing so as fields are added.
	JSON(w, http.StatusOK, guestJSON(map[string]any{
		"tracking_number":    t.TrackingNumber,
		"subject":            t.Subject,
		"description":        t.Description,
		"description_format": t.DescriptionFormat,
		"status":             statusName,
		"created_at":         t.CreatedAt,
		"replies":            ticket.RepliesFor(authmw.GetViewer(r), replies),
		"has_follow_up":      followUp != nil,
	}))
}

// sameGuest is whether target is a ticket of the same guest as t: no account,
// and the same address. A guest holds no session, so this is the whole of
// "could they open it" for a ticket other than the one their link names.
//
// The address is compared by ASCII case alone. strings.EqualFold also folds the
// Kelvin sign (U+212A) to k and the long s (U+017F) to s, which would make a
// stored look-alike address the same person; addresses here are ASCII.
func sameGuest(t, target ticket.Ticket) bool {
	return target.ReporterUserID == nil && t.GuestEmail != nil && target.GuestEmail != nil &&
		equalASCIIFold(*t.GuestEmail, *target.GuestEmail)
}

// equalASCIIFold is a == b with A-Z and a-z equal, and every other byte exact.
func equalASCIIFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	lower := func(c byte) byte {
		if c >= 'A' && c <= 'Z' {
			return c + 'a' - 'A'
		}
		return c
	}
	for i := 0; i < len(a); i++ {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

// guestJSON runs a guest's ticket response through the guest allowed list, the
// subset of the requester's (ticket.FilterForGuest): there is one definition of
// what a requester or guest may see of a ticket, and a key added to a map above
// is hidden until it is added there on purpose.
func guestJSON(v any) any {
	out, err := ticket.FilterForGuest(v)
	if err != nil {
		return map[string]string{} // never the unfiltered value
	}
	return out
}

// guestWriteError answers a failed guest write. A ticket that closed after the
// middleware let the request through (the lookup and the write are not one
// transaction) is refused with the same 404 as the middleware's, not the 409
// "this ticket is closed" a signed-in reporter gets: a guest write is never
// told the ticket exists in a state that refuses it (#349).
func guestWriteError(w http.ResponseWriter, err error) {
	if errors.Is(err, ticket.ErrClosed) {
		Error(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	handleError(w, err)
}

// POST /api/v1/guest/replies
func (s *Server) handleGuestAddReply(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// The guest's own link replies in guest submission; a copy's link replies
	// while its position admits it on this kind of ticket, and a read-only copy
	// is refused below (WP-11b 2).
	t, ok := s.admitGuest(w, r, guestLinkMayReach)
	if !ok {
		return
	}
	var body struct {
		Body   string          `json:"body"`
		Format json.RawMessage `json:"format"` // optional; see restTextFormat
		// accepted and ignored since 1.3.0: a guest's reply is never an
		// internal note, and the staff reply form's body carries the flag.
		Internal json.RawMessage `json:"internal"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	format, err := restTextFormat(body.Format)
	if err != nil {
		handleError(w, err)
		return
	}

	reopenStatusID, err := s.reopenTargetStatusID(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	window, err := s.adminSvc.ReopenWindowDays(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	var reply ticket.Reply
	if ownGuestLink(r) {
		// Checked first, then charged, so a refused body does not spend the
		// ticket's hour; the same order as a copy's reply.
		if err = ticket.CheckReplyText(body.Body, format); err == nil {
			if !allowOrRefuse(ctx, w, s.guestReplyLimiter, t.ID.String()) {
				return
			}
			reply, err = s.tickets.AddGuestReply(ctx, ticket.ReplyInput{
				TicketID:             t.ID,
				Body:                 body.Body,
				Format:               format,
				ReopenWindowDays:     window,
				ReopenTargetStatusID: reopenStatusID,
			})
		}
	} else {
		// A copy's replies are budgeted per copy row (S1), before anything is
		// written: an over-budget reply is refused and not stored. The reply is
		// checked first (nit 2), so a refused one does not spend the copy's hour.
		ccID := authmw.GetViewer(r).GuestCCID
		if err = s.tickets.CheckCopyReplyByLink(ctx, t.ID, ccID, body.Body, format); err == nil {
			if !allowOrRefuse(ctx, w, s.ccReplyLimiter, ccID.String()) {
				return
			}
			reply, err = s.tickets.AddCopyReplyByLink(ctx, ccID, ticket.ReplyInput{
				TicketID:             t.ID,
				Body:                 body.Body,
				Format:               format,
				ReopenWindowDays:     window,
				ReopenTargetStatusID: reopenStatusID,
			})
		}
	}
	if err != nil {
		// A read-only copy's link reads the ticket but writes nothing: its refusal is
		// the generic 404, as a guest's refusal of what is not theirs is.
		if !ownGuestLink(r) && errors.Is(err, ticket.ErrForbidden) {
			Error(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		guestWriteError(w, err)
		return
	}
	// The reply a guest is answered with is the one they read on the page (the
	// Guest viewer's ticket.ReplyFor): the service writes it with no author, which
	// is what from_you says.
	JSON(w, http.StatusCreated, ticket.ReplyFor(authmw.GetViewer(r), reply))
}

// POST /api/v1/guest/attachments
//
// Same multipart pipeline as handleUploadAttachment (storeUploadedAttachment
// — size cap, filename rules, the operator's allowlist, image recompression,
// virus scanning), reached with a token instead of a ticket id in the path.
//
// Deliberately not `/tickets/{id}/attachments/{token}`: the token is a bearer
// credential for the whole ticket, and a token in the URL is a token in
// Referer headers, browser history, proxy logs and error reports — everywhere
// else in this codebase it travels in the Authorization header instead. A
// path id alongside it would also give a guest something to tamper with; see
// guestRouter's own comment for why every route here takes its ticket from
// the token and nothing else.
//
// Gated on guest_submission_enabled. When the setting is off, existing guest
// links are revoked and cannot upload until the setting is turned back on (#424).
//
// And on guest_attachments_enabled (#445), off by default. It refuses with the
// same 404 body as a bad link and as guest submission being off, like every
// other guest refusal: a different answer would tell an anonymous caller which
// setting is in force. The per-file limit is the lower of the guest setting and
// the instance-wide maximum.
func (s *Server) handleGuestUploadAttachment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// The principal decides who may upload (WP-21, design §2.4). The guest's own
	// link uploads in guest submission. A copy's link uploads where its position
	// admits it on this kind of ticket, and only at a tier that may attach: a
	// read-only copy is refused here, before any budget is spent or byte read.
	t, ok := s.admitGuest(w, r, guestUploadsMayReach)
	if !ok {
		return
	}
	actor := ticket.Actor{Role: user.RoleUser}
	if !ownGuestLink(r) {
		var err error
		actor, err = s.tickets.CopyUploadActor(ctx, t.ID, authmw.GetViewer(r).GuestCCID)
		if errors.Is(err, ticket.ErrNotFound) || errors.Is(err, ticket.ErrForbidden) {
			guestNotFound(w)
			return
		}
		if err != nil {
			handleError(w, err)
			return
		}
	}

	// The lifecycle half (lifecycleAllowsReply, through CanGuestUpdate) — see AddGuestReply and
	// CanGuestUploadAttachment for why there is no ownership check here: the
	// token already settled which ticket this is.
	reopenDays, err := s.adminSvc.ReopenWindowDays(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if err := s.tickets.CanGuestUploadAttachment(r.Context(), t.ID, reopenDays); err != nil {
		guestWriteError(w, err)
		return
	}

	// The per-ticket cap, then the hourly rate. The cap first, so a refusal
	// for a full ticket does not also spend the guest's hour. Neither is a
	// transaction with the insert: two uploads racing can both pass the cap by
	// the number in flight, which the rate bounds (at most the hourly figure).
	maxFiles := s.adminSvc.GuestAttachmentMaxPerTicket(ctx)
	have, err := s.tickets.CountGuestAttachments(ctx, t.ID)
	if err != nil {
		handleError(w, err)
		return
	}
	if have >= maxFiles {
		Error(w, http.StatusConflict, "guest_attachment_limit", guestLimitMessage(maxFiles))
		return
	}
	// Refused attempts have a budget of their own, charged up front in one
	// locked step (Take) so parallel refusals cannot all slip under it, and given
	// back below when the upload is accepted. Charged BEFORE the hourly budget:
	// an attempt turned away here has done nothing and must not cost an hourly
	// upload (#559), and the two windows drift, so it could lock a guest out for
	// up to an extra hour.
	refusalKey := t.ID.String()
	refusal, err := s.guestRefusalLimiter.Take(ctx, refusalKey)
	if err != nil {
		handleError(w, err)
		return
	}
	if !refusal.Allowed {
		w.Header().Set("Retry-After", retryAfterSeconds(refusal.RetryAfter))
		Error(w, http.StatusTooManyRequests, "rate_limited",
			"Too many of this ticket's uploads were refused. Please try again later.")
		return
	}

	perHour := s.adminSvc.GuestAttachmentUploadsPerHour(ctx)
	upload, err := s.guestUploadLimiter.TakeWithLimit(ctx, t.ID.String(), perHour)
	if err != nil {
		s.refundGuestUnit(ctx, s.guestRefusalLimiter, refusalKey, refusal.Window)
		handleError(w, err)
		return
	}
	if !upload.Allowed {
		// Not a refusal of a file: nothing was read or scanned.
		s.refundGuestUnit(ctx, s.guestRefusalLimiter, refusalKey, refusal.Window)
		w.Header().Set("Retry-After", retryAfterSeconds(upload.RetryAfter))
		Error(w, http.StatusTooManyRequests, "rate_limited",
			fmt.Sprintf("You can attach at most %d files an hour to this ticket. Please try again later.", perHour))
		return
	}

	// The hourly unit is spent before the work, so parallel uploads cannot all
	// pass a budget with one slot left; it is given back when the guest's own
	// file was refused before the scan (see refundable). A malware verdict and a
	// server fault are not refunded: the first is the abuse this limit exists
	// for, the second is not the guest's mistake but also not a reason to let a
	// retry storm through.
	rec := &refusalRecorder{ResponseWriter: w}
	s.storeUploadedAttachment(rec, r, t.ID, actor, s.guestAttachmentMaxBytes(ctx), maxFiles, reopenDays)
	// Detached: the upload has already been answered, and a client that hung up
	// must not leave the guest charged for a file that was never kept.
	refundCtx := context.WithoutCancel(ctx)
	if rec.status < 400 {
		s.refundGuestUnit(refundCtx, s.guestRefusalLimiter, refusalKey, refusal.Window) // accepted: not a refusal
	}
	if refundable(rec.status, rec.code()) {
		s.refundGuestUnit(refundCtx, s.guestUploadLimiter, t.ID.String(), upload.Window)
	}
}

// refundGuestUnit gives a unit back. A failure is logged and swallowed: the
// answer to the guest is already decided, and a unit not returned costs them
// at most a wait for the window to end.
func (s *Server) refundGuestUnit(ctx context.Context, l *ratelimit.Limiter, key string, window time.Time) {
	if err := l.Refund(ctx, key, window); err != nil {
		slog.ErrorContext(ctx, "guest upload unit could not be refunded", "error", err)
	}
}

// retryAfterSeconds is a Retry-After value: whole seconds, rounded up so that
// waiting that long is enough, and never 0, which a client reads as "retry now".
func retryAfterSeconds(d time.Duration) string {
	return strconv.Itoa(max(1, int(math.Ceil(d.Seconds()))))
}

// POST /api/v1/guest/follow-up
//
// A guest opens a follow-up of the CLOSED ticket their link names (#349). A
// deliberate exception to "every guest write route refuses a closed ticket":
// it resolves the link for a read, because only a closed ticket is wanted, and
// every outcome that would say something about a LINK or a TICKET'S STATE is the
// same generic 404 a bad link gets — an open ticket, a bad link, guest
// submission switched off, a follow-up already opened — so the route is not an
// oracle for which links are real or what state a ticket is in. The one
// exception is deliberate: an archived category or type is a 400 naming the
// reason, as a direct submission of that category is. By then the caller holds a
// good link to a closed ticket and already knows the category it was filed
// under, so the refusal tells them nothing they could not see; a generic 404
// there would only leave them unable to tell why they cannot continue. The order
// matters for the same reason: Closed is checked first, then the
// instance setting, and only then the per-address budget (a 429 would say the
// link was good and the ticket closed).
//
// It is a guest ticket creation, so it is held to what POST /guest/tickets is:
// the same switch, the same per-address budget (shared, not a second one), and
// the category (plus the original's type while guests may choose one, #711); the
// body is ignored, so there is no field to set. The new
// ticket is for the same guest (address, name, phone from the original). Its
// link goes by the ordinary guest-ticket-created mail, as a normal guest
// ticket's does, and is NOT in the response: the answer is the new tracking
// number and nothing else, as for a normal submission.
func (s *Server) handleGuestFollowUp(w http.ResponseWriter, r *http.Request) {
	// A CC's link never follows up: a follow-up is the guest's, and a copy must
	// not open a ticket of its own (§2.2).
	t, ok := s.admitGuest(w, r, func(own bool, sw admin.GuestSwitches, t ticket.Ticket) bool {
		return own && sw.Submission && s.tickets.IsClosed(t)
	})
	if !ok {
		return
	}
	ctx := r.Context()
	if !allowOrRefuse(ctx, w, s.loginLimiter, "guest-submit:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}
	// What the guest chose is kept while guests are shown it (#711), and the
	// type routes the follow-up to the queue the original went to; a level
	// archived since falls back, silently. Otherwise it carries none, as before.
	// The levels are the ones GuestAuth read for this request: one read, a fault
	// already answered.
	keep, err := s.followUpKeep(ctx, t, authmw.GetViewer(r).Levels)
	if err != nil {
		handleError(w, err)
		return
	}
	var routedType *uuid.UUID
	if keep.Types {
		routedType = t.TypeID
	}
	route, err := s.Routing(ctx, t.CategoryID, routedType)
	if err != nil {
		handleError(w, err)
		return
	}
	created, err := s.tickets.CreateRequesterFollowUpKeeping(ctx, t.ID, s.adminSvc.TicketPrefix(ctx), ticket.ChannelGuest,
		ticket.Actor{Role: user.RoleUser}, keep, s.requesterClassificationOpen, route...)
	if err != nil {
		switch {
		case errors.Is(err, ticket.ErrNotClosed), errors.Is(err, ticket.ErrFollowUpExists),
			errors.Is(err, ticket.ErrForbidden):
			// Not a state the guest is told about.
			Error(w, http.StatusNotFound, "not_found", "not found")
		case errors.Is(err, ticket.ErrValidation):
			Error(w, http.StatusBadRequest, "bad_request", err.Error())
		default:
			handleError(w, err)
		}
		return
	}
	JSON(w, http.StatusCreated, guestJSON(map[string]string{
		"tracking_number": string(created.TrackingNumber),
	}))
}

// POST /api/v1/guest/resend
//
// 202 whether or not anything matched. A response that varied would turn this
// into a way to test whether a tracking number or an address exists. The
// body's own faults (not JSON, a field this route does not take, a media type
// that is not application/json) are still refused, with the decoder's 4xx:
// they depend on what was sent and on nothing stored, so they tell a caller
// nothing about what exists.
func (s *Server) handleGuestResend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// Off is the only position with no link at all. In copy recipients only a
	// resend may still send a CC their own link; PrepareGuestLink decides what
	// it sends, at send time, so this answer does not depend on a match.
	sw, err := s.adminSvc.ReadGuestSwitches(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if sw.Position() == admin.GuestPositionOff {
		Error(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if !allowOrRefuse(ctx, w, s.loginLimiter, "guest-resend:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}
	var body struct {
		TrackingNumber string `json:"tracking_number"`
		Email          string `json:"email"`
	}
	// No body is the same as {}: whether anything matched never changes the
	// answer, so an empty request is not a malformed one (#421).
	if !decodeOptionalJSON(w, r, &body) {
		return
	}

	// The same work whether or not the two halves match: one queued event,
	// no lookup (#164). Matching, the per-ticket budget and the rotation all
	// happen at send time, in PrepareGuestLink, off the request — so this
	// handler's timing no longer says whether a tracking number and an
	// address go together. The response says nothing either way.
	tn, email := strings.TrimSpace(body.TrackingNumber), strings.TrimSpace(body.Email)
	if tn != "" && email != "" {
		if err := s.tickets.RequestGuestLink(ctx, tn, email); err != nil {
			slog.ErrorContext(ctx, "guest link request could not be queued", "error", err)
		}
	}

	w.WriteHeader(http.StatusAccepted)
}

// recipientMailPerHour is how many mails each public form may send to one
// address in an hour.
const recipientMailPerHour = 10

// recipientMailKey counts each purpose (signup, filing, resend) apart, so mail
// from one form cannot use up what another owes the same person.
func recipientMailKey(purpose, email string) string {
	return purpose + ":" + loginRateKey(email)
}

// PrepareGuestLink is the send-time step for a guest link (#164), run by the
// email channel just before it sends. A resend request arrives naming only
// what the guest typed: it is matched here against a ticket — closed or not
// (#349) — and charged to that ticket's budget. Every guest link then gets a
// token from the ticket service: on an open ticket it replaces the previous
// one, on a closed ticket it is added beside the existing ones and can only
// read. ok is false when there is nobody to send to; the request that asked
// learns nothing either way.
func (s *Server) PrepareGuestLink(ctx context.Context, ev notification.Event) (notification.Event, bool, error) {
	if ev.Type == notification.EventGuestLinkResent && ev.TicketID == uuid.Nil {
		id, err := s.tickets.GuestTicketIDFor(ctx, ticket.TrackingNumber(ev.TrackingNumber), ev.Recipient)
		if errors.Is(err, ticket.ErrGuestTokenNotFound) {
			return s.prepareCCResend(ctx, ev)
		}
		if err != nil {
			return ev, false, err
		}
		// The guest's own link is sent in guest submission only: copy recipients
		// only sends nothing for a guest's ticket, whatever the address matched.
		sw, err := s.adminSvc.ReadGuestSwitches(ctx)
		if err != nil {
			return ev, false, fmt.Errorf("reading the guest switches for a resend: %w", err)
		}
		if !sw.Submission {
			return ev, false, nil
		}
		// A second budget, keyed on the ticket rather than the caller, and far
		// tighter than the per-address one.
		//
		// The address budget bounds nothing useful here: on an open ticket a
		// resend rotates (on a closed one it only adds a read-only link, so
		// there is no lockout to cause, but the same budget bounds the mail),
		// so anyone who can guess a tracking number — they are sequential — and
		// knows the address could replace the link the customer is holding ten
		// times a minute, from as many addresses as they like. That is a
		// sustained lockout, not merely an inbox flood.
		//
		// Checked after the match, so a miss consumes nothing and the budget
		// cannot be probed to learn which tickets exist. Charged once per
		// request: charging every attempt refused the retry of a send that had
		// failed, and the request was dropped with the guest's old link
		// already rotated away (#164 round 1). A retry skips the charge only if
		// an earlier attempt of the row made it; one that never was charged is
		// counted here, and refused with no link made if the budget is spent.
		ok, err := allowOncePerRow(ctx, s.guestResendLimiter, id.String())
		if err != nil {
			// Not "no": the outbox retries an error, and a request dropped
			// here would have no mail and an old link already rotated away.
			return ev, false, err
		}
		if !ok {
			return ev, false, nil
		}
		// And per address, over all its tickets.
		ok, err = allowOncePerRow(ctx, s.recipientMailLimiter, recipientMailKey("resend", ev.Recipient))
		if err != nil || !ok {
			return ev, false, err
		}
		ev.TicketID = id
	}
	if ev.Type == notification.EventTicketCreated {
		ok, err := s.guestFilingMailAllowed(ctx, ev.TicketID)
		if err != nil || !ok {
			return ev, false, err
		}
	}
	return s.tickets.IssueGuestLink(ctx, ev)
}

// guestFilingMailAllowed charges the recipient's budget for the first mail of a
// ticket filed on the public form, where nobody has shown the address is
// theirs. A ticket staff filed for a guest is not charged. Over the budget the
// ticket stands and only the mail is not sent; "send me a new link" has its own
// count and still works.
func (s *Server) guestFilingMailAllowed(ctx context.Context, id uuid.UUID) (bool, error) {
	t, err := s.tickets.GetByID(ctx, id)
	if errors.Is(err, ticket.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if t.SourceChannel != ticket.ChannelGuest || t.GuestEmail == nil {
		return true, nil
	}
	return allowOncePerRow(ctx, s.recipientMailLimiter, recipientMailKey("filing", *t.GuestEmail))
}

// prepareCCResend is the resend for a CC's own link: the address is a copy
// row's on a ticket with that tracking number. It is sent when copy recipients
// are on and the position admits a link on that kind of ticket (an account's,
// or a guest's, which needs guest submission). It is charged to that row's
// budget, once a match exists, as the guest's is.
func (s *Server) prepareCCResend(ctx context.Context, ev notification.Event) (notification.Event, bool, error) {
	tid, ccID, guest, ok, err := s.tickets.CCLinkTargetFor(ctx, ticket.TrackingNumber(ev.TrackingNumber), ev.Recipient)
	if err != nil {
		return ev, false, err
	}
	if !ok {
		return ev, false, nil
	}
	sw, err := s.adminSvc.ReadGuestSwitches(ctx)
	if err != nil {
		return ev, false, fmt.Errorf("reading the copy switches for a resend: %w", err)
	}
	if !ccLinkMayReach(sw.TicketCC, sw.Position(), guest) {
		return ev, false, nil
	}
	allowed, err := allowOncePerRow(ctx, s.guestResendLimiter, tid.String()+":"+ccID.String())
	if err != nil {
		return ev, false, err
	}
	if !allowed {
		return ev, false, nil
	}
	allowed, err = allowOncePerRow(ctx, s.recipientMailLimiter, recipientMailKey("resend", ev.Recipient))
	if err != nil || !allowed {
		return ev, false, err
	}
	ev.TicketID = tid
	return s.tickets.IssueCCLink(ctx, ev, ccID)
}

// guestAttachmentMaxBytes is what a guest may upload per file: the
// administrator's figure, never above the instance-wide maximum (#445, #673).
func (s *Server) guestAttachmentMaxBytes(ctx context.Context) int64 {
	return min(int64(s.adminSvc.GuestAttachmentMaxMB(ctx))<<20, s.attachmentMaxBytes(ctx))
}

func guestLimitMessage(maxFiles int) string {
	return fmt.Sprintf("This ticket already has the most files a guest can attach (%d).", maxFiles)
}

// refusalRecorder remembers the status and error code of what the upload
// pipeline answered, so the handler can tell a validation refusal from a fault.
// It passes everything through untouched.
type refusalRecorder struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (r *refusalRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *refusalRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if len(r.body) < 1024 { // an error body is tiny; a success body is not read
		r.body = append(r.body, b...)
	}
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.NewResponseController reach the real writer.
func (r *refusalRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *refusalRecorder) code() string {
	var e errResponse
	if json.Unmarshal(r.body, &e) != nil {
		return ""
	}
	return e.Error.Code
}

// guestRefusalsPerHour is the fixed budget of refused guest uploads per ticket
// per hour. Not a setting: it exists to bound abuse of the refund, not to tune.
const guestRefusalsPerHour = 20

// refundable: refusals decided BEFORE the scanner, which cost the server
// nothing but reading a body. Refusals after the scan (invalid_image,
// invalid_file) are not refundable: the scan is the expensive part, and
// refunding them lets a guest make the server scan without limit. A malware
// verdict, a 5xx and the in-transaction cap keep their unit too.
func refundable(status int, code string) bool {
	if status < 400 || status >= 500 {
		return false
	}
	switch code {
	case "too_large", "bad_request", "invalid_filename", "unsupported_type":
		return true
	}
	return false
}

// The guest's copy routes (WP-11, design §4 routes 4 to 6). The guest's own
// link is the requester side of its ticket: it lists the copies, adds, and
// removes the rows it added. A copy's own link lists only its own row and
// removes only that row. Every refusal is the guest's generic 404, which is also
// what a row that belongs to another ticket is answered with (M2).

// guestNotFound is the generic answer of every guest refusal.
func guestNotFound(w http.ResponseWriter) {
	Error(w, http.StatusNotFound, "not_found", "not found")
}

// GET /api/v1/guest/ccs
//
// The guest's own link sees the copies in the requester's shape. A copy's link
// sees its own row only, in the copy's shape.
func (s *Server) handleGuestListCCs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, ok := s.admitGuest(w, r, guestCCsMayReach)
	if !ok {
		return
	}
	rows, err := s.tickets.CopiesOf(ctx, t.ID)
	if err != nil {
		handleError(w, err)
		return
	}
	v := authmw.GetViewer(r)
	if v.GuestCCID == uuid.Nil {
		JSON(w, http.StatusOK, ccsAnswer(requesterCCList(rows)))
		return
	}
	own := []map[string]any{}
	for _, row := range rows {
		if row.ID == v.GuestCCID {
			m := map[string]any{"id": row.ID, "email": row.Email, "self": true}
			if name, ok := ticket.CopyAccessName(row, nil); ok {
				m["access"] = name
			}
			own = append(own, m)
		}
	}
	JSON(w, http.StatusOK, ccsAnswer(own))
}

// POST /api/v1/guest/ccs
//
// Only the guest's own link adds. The answer is the copies in the requester's
// shape, as the requester side of the ticket.
func (s *Server) handleGuestAddCC(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, ok := s.admitGuest(w, r, func(own bool, sw admin.GuestSwitches, t ticket.Ticket) bool {
		return own && guestCCsMayReach(own, sw, t)
	})
	if !ok {
		return
	}
	var body struct {
		Emails []string `json:"emails"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	actor := ticket.GuestActor(uuid.Nil).WithClientAddress(authmw.ClientAddr(r))
	if _, err := s.tickets.AddCCs(ctx, t.ID, body.Emails, false, actor); err != nil {
		if ccAnswerErr(w, err) {
			return
		}
		guestWriteError(w, err)
		return
	}
	rows, err := s.tickets.CopiesOf(ctx, t.ID)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, ccsAnswer(requesterCCList(rows)))
}

// DELETE /api/v1/guest/ccs/{ccId}
//
// The guest's own link removes the rows it added. A copy's link removes its own
// row. A row of another ticket, or a row the link may not reach, is the generic
// 404. A row of this ticket the link may not remove (one staff added) is the
// same generic 404: a 403 would say the row is there.
func (s *Server) handleGuestRemoveCC(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ccID, err := uuid.Parse(chi.URLParam(r, "ccId"))
	if err != nil {
		guestNotFound(w)
		return
	}
	t, ok := s.admitGuest(w, r, guestCCsMayReach)
	if !ok {
		return
	}
	v := authmw.GetViewer(r)
	if v.GuestCCID != uuid.Nil && v.GuestCCID != ccID {
		guestNotFound(w)
		return
	}
	if err := s.tickets.RemoveCC(ctx, t.ID, ccID, ticket.GuestActor(v.GuestCCID)); err != nil {
		if errors.Is(err, ticket.ErrNotFound) || errors.Is(err, ticket.ErrForbidden) {
			guestNotFound(w)
			return
		}
		guestWriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
