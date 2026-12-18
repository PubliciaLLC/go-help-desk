package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// ── Admin: field definitions ──────────────────────────────────────────────────

func (s *Server) handleListFieldDefs(w http.ResponseWriter, r *http.Request) {
	defs, err := s.customFields.ListFieldDefs(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	if defs == nil {
		defs = []customfield.FieldDef{}
	}
	JSON(w, http.StatusOK, defs)
}

// actorIDOf is who is making the request, as the actor the audit entries record.
// A credential with no person behind it is the system (nil): actor_id is a
// foreign key to users, and the nil UUID names nobody.
func actorIDOf(r *http.Request) *uuid.UUID {
	if a := authmw.GetActor(r); a != nil && a.UserID != uuid.Nil {
		return &a.UserID
	}
	return nil
}

func (s *Server) handleCreateFieldDef(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string                `json:"name"`
		FieldType customfield.FieldType `json:"field_type"`
		Options   []string              `json:"options"`
		SortOrder int                   `json:"sort_order"`
		// The administrator's own limit on a value, lower than the type's.
		// Absent or null is none.
		MaxLength json.RawMessage `json:"max_length"`
		// Keeps the field and its values from everyone but staff (#603). Off
		// unless sent: a new field is for the requester and staff.
		StaffOnly bool `json:"staff_only"`
		// Staff edit it until the ticket is first resolved, administrators only
		// from then on (#603). Off unless sent.
		LockedOnceResolved bool `json:"locked_once_resolved"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	maxLength, _, err := parseMaxLength(body.MaxLength)
	if err != nil {
		handleError(w, err)
		return
	}
	def, err := s.customFields.CreateFieldDefWith(r.Context(), customfield.NewFieldDef{
		Name: body.Name, FieldType: body.FieldType, Options: body.Options, SortOrder: body.SortOrder,
		MaxLength: maxLength, StaffOnly: body.StaffOnly, LockedOnceResolved: body.LockedOnceResolved,
	}, actorIDOf(r))
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusCreated, def)
}

func (s *Server) handleUpdateFieldDef(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid field def id")
		return
	}
	var body struct {
		Name      *string                `json:"name"`
		FieldType *customfield.FieldType `json:"field_type"`
		Options   []string               `json:"options"`
		// Retired options are moved here from options, never added: a value
		// that was not an option cannot be retired. Omitted means no change;
		// an empty list clears them (deleting the ones nobody holds).
		RetiredOptions []string `json:"retired_options"`
		SortOrder      *int     `json:"sort_order"`
		Active         *bool    `json:"active"`
		// Absent leaves the limit as it is, null removes it, a number sets it.
		MaxLength json.RawMessage `json:"max_length"`
		// Who sees the field (#603). Absent leaves it as it is.
		StaffOnly *bool `json:"staff_only"`
		// Who may change a value once the ticket is resolved (#603). Absent leaves it as it is.
		LockedOnceResolved *bool `json:"locked_once_resolved"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	maxLength, clearMaxLength, err := parseMaxLength(body.MaxLength)
	if err != nil {
		handleError(w, err)
		return
	}
	// Applied to the row as it is under the lock the service takes, not to a
	// copy read here: an option delete or a type change is decided against what
	// tickets hold at that moment.
	saved, err := s.customFields.PatchFieldDef(r.Context(), id, customfield.FieldDefPatch{
		Name: body.Name, FieldType: body.FieldType, Options: body.Options, RetiredOptions: body.RetiredOptions,
		SortOrder: body.SortOrder, Active: body.Active, MaxLength: maxLength, ClearMaxLength: clearMaxLength,
		StaffOnly: body.StaffOnly, LockedOnceResolved: body.LockedOnceResolved,
	}, actorIDOf(r))
	if err != nil {
		handleFieldDefNotFound(w, err)
		return
	}
	JSON(w, http.StatusOK, saved)
}

// handleReorderFieldDefs sets every field's number from the order of the list.
// parseMaxLength reads max_length as the three things it can be: absent (leave
// it), null (remove it) and a whole number (set it, for the service to judge).
// Anything else is a 400, so "100" and 100.5 are not read as a number.
func parseMaxLength(raw json.RawMessage) (set *int, clear bool, err error) {
	if len(raw) == 0 {
		return nil, false, nil
	}
	if string(raw) == "null" {
		return nil, true, nil
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, false, customfield.Invalid("max_length must be a whole number, or null for none")
	}
	return &n, false, nil
}

func (s *Server) handleReorderFieldDefs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// A pointer: a missing key and null are 400, an empty list is not.
		FieldDefIDs *[]uuid.UUID `json:"field_def_ids"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.FieldDefIDs == nil {
		Error(w, http.StatusBadRequest, "bad_request", "field_def_ids is required: a list of field ids")
		return
	}
	if err := s.customFields.ReorderFieldDefs(r.Context(), *body.FieldDefIDs, actorIDOf(r)); err != nil {
		handleError(w, err)
		return
	}
	s.handleListFieldDefs(w, r)
}

// handleFieldDefUsage is how many tickets hold a value for the field, and each
// of its values.
func (s *Server) handleFieldDefUsage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid field def id")
		return
	}
	usage, err := s.customFields.Usage(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, usage)
}

// handleListFieldPlacements is where the field is attached, with the names.
func (s *Server) handleListFieldPlacements(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid field def id")
		return
	}
	places, err := s.customFields.ListPlacements(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	if places == nil {
		places = []customfield.Placement{}
	}
	JSON(w, http.StatusOK, places)
}

// ── Admin: CTI field assignments ──────────────────────────────────────────────

func (s *Server) handleListAssignments(w http.ResponseWriter, r *http.Request) {
	p, ok := s.resolveCTIPath(w, r)
	if !ok {
		return
	}
	scopeType, scopeID := p.scope()
	assignments, err := s.customFields.ListAssignments(r.Context(), scopeType, scopeID)
	if err != nil {
		handleError(w, err)
		return
	}
	if assignments == nil {
		assignments = []customfield.Assignment{}
	}
	JSON(w, http.StatusOK, assignments)
}

func (s *Server) handleCreateAssignment(w http.ResponseWriter, r *http.Request) {
	p, ok := s.resolveCTIPath(w, r)
	if !ok {
		return
	}
	scopeType, scopeID := p.scope()
	var body struct {
		FieldDefID    uuid.UUID `json:"field_def_id"`
		SortOrder     int       `json:"sort_order"`
		VisibleOnNew  *bool     `json:"visible_on_new"`
		RequiredOnNew bool      `json:"required_on_new"`
		// Offers the field on the public guest form. Off unless sent, and
		// refused on anything but a category (#627).
		VisibleToGuests bool `json:"visible_to_guests"`
		// Holds back the resolving of a ticket filed here until the field has a
		// value (#603). Off unless sent.
		RequiredToResolve bool `json:"required_to_resolve"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// Omitted means false, which is what this API always did. A pointer so the
	// default is written here rather than being whatever the zero value of the
	// field type happens to be; the column default (migration 000040) says the
	// same thing to anything that inserts without going through here.
	visibleOnNew := false
	if body.VisibleOnNew != nil {
		visibleOnNew = *body.VisibleOnNew
	}
	a, err := s.customFields.Attach(r.Context(), customfield.Assignment{
		FieldDefID: body.FieldDefID, ScopeType: scopeType, ScopeID: scopeID, SortOrder: body.SortOrder,
		VisibleOnNew: visibleOnNew, RequiredOnNew: body.RequiredOnNew, VisibleToGuests: body.VisibleToGuests,
		RequiredToResolve: body.RequiredToResolve,
	}, actorIDOf(r))
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusCreated, a)
}

func (s *Server) handleUpdateAssignment(w http.ResponseWriter, r *http.Request) {
	existing, ok := s.assignmentInURL(w, r)
	if !ok {
		return
	}
	var body struct {
		SortOrder         *int  `json:"sort_order"`
		VisibleOnNew      *bool `json:"visible_on_new"`
		RequiredOnNew     *bool `json:"required_on_new"`
		VisibleToGuests   *bool `json:"visible_to_guests"`
		RequiredToResolve *bool `json:"required_to_resolve"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.SortOrder != nil {
		existing.SortOrder = *body.SortOrder
	}
	if body.VisibleOnNew != nil {
		existing.VisibleOnNew = *body.VisibleOnNew
	}
	if body.RequiredOnNew != nil {
		existing.RequiredOnNew = *body.RequiredOnNew
	}
	if body.VisibleToGuests != nil {
		existing.VisibleToGuests = *body.VisibleToGuests
	}
	if body.RequiredToResolve != nil {
		existing.RequiredToResolve = *body.RequiredToResolve
	}
	if err := s.customFields.UpdateAssignment(r.Context(), existing, actorIDOf(r)); err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteAssignment(w http.ResponseWriter, r *http.Request) {
	existing, ok := s.assignmentInURL(w, r)
	if !ok {
		return
	}
	if err := s.customFields.DeleteAssignment(r.Context(), existing.ID, actorIDOf(r)); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Ticket: resolve fields for CTI (used on new-ticket form) ─────────────────

// GET /api/v1/tickets/fields: the fields the new-ticket form offers the caller
// under a classification (customfield.Service.FormFieldsFor). The handler parses
// the ids and asks the catalogue whether a level is archived; the rest is the
// service's.
func (s *Server) handleResolveFieldsForCTI(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	categoryID, err := uuid.Parse(q.Get("category_id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "category_id is required")
		return
	}
	var typeID *uuid.UUID
	if raw := q.Get("type_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			Error(w, http.StatusBadRequest, "bad_request", "invalid type_id")
			return
		}
		typeID = &parsed
	}
	var itemID *uuid.UUID
	if raw := q.Get("item_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			Error(w, http.StatusBadRequest, "bad_request", "invalid item_id")
			return
		}
		itemID = &parsed
	}
	s.writeFormFields(w, r, categoryID, typeID, itemID)
}

// writeFormFields answers with FormFieldsFor for the request's viewer. A level
// the viewer may not see is not looked at (#711), so an archived node they cannot
// see does not decide their answer.
func (s *Server) writeFormFields(w http.ResponseWriter, r *http.Request, categoryID uuid.UUID, typeID, itemID *uuid.UUID) {
	v := authmw.GetViewer(r)
	typeID, itemID = customfield.CutLevels(v, typeID, itemID)
	level, err := s.tickets.ArchivedLevel(r.Context(), categoryID, typeID, itemID)
	if err != nil {
		handleError(w, err)
		return
	}
	fields, err := s.customFields.FormFieldsFor(r.Context(), v, categoryID, typeID, itemID, level != "")
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, fields)
}

// ── Ticket: custom field values ───────────────────────────────────────────────

// guestFormViewer is the viewer of GET /guest/fields: the Guest the catalogue
// already uses for the public form (buildCatalogueViewer with no actor), whoever
// the request is signed in as. The route answers the public form's question, and
// a staff member browsing the form must be shown the form, not their own fields.
func (s *Server) guestFormViewer(ctx context.Context, _ *authmw.Actor) (viewer.Viewer, error) {
	return s.buildCatalogueViewer(ctx, nil)
}

// factsOf is the ticket the field rules judge, from the ticket the route has.
func factsOf(t ticket.Ticket) customfield.Facts {
	return customfield.Facts{TicketID: t.ID, CategoryID: t.CategoryID, TypeID: t.TypeID, ItemID: t.ItemID, Resolved: t.EverResolved()}
}

// handleListTicketCustomFields reads the ticket the route's gate already
// resolved (ticketFrom): a read changes nothing, so the row as read at the start
// of the request is the one to judge.
func (s *Server) handleListTicketCustomFields(w http.ResponseWriter, r *http.Request) {
	values, err := s.customFields.ValuesFor(r.Context(), authmw.GetViewer(r), factsOf(ticketFrom(r)))
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, values)
}

func (s *Server) handlePutTicketCustomFields(w http.ResponseWriter, r *http.Request) {
	v := authmw.GetViewer(r)
	// A requester is refused before the body is read (D13: authorisation before
	// validation): parsing it would say which ids are fields.
	if err := customfield.RequireWrite(v); err != nil {
		handleError(w, err)
		return
	}
	// Body: map of fieldDefId (string) → value (string)
	var body map[string]string
	if !decodeJSON(w, r, &body) {
		return
	}
	// The write reads the ticket again: it changes values the first read judged.
	t, err := s.tickets.GetByID(r.Context(), ticketIDFrom(r))
	if err != nil {
		handleError(w, err)
		return
	}
	if err := s.customFields.SetValues(r.Context(), v, factsOf(t), body); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── helpers ───────────────────────────────────────────────────────────────────

// assignmentInURL loads the assignment a PATCH or DELETE names, and answers
// 404 unless the path's chain is real and the assignment belongs to the scope it
// ends at (#419). Before, only {assignmentId} was read, so
// /categories/X/fields/Z acted on Z whatever scope Z was attached to.
func (s *Server) assignmentInURL(w http.ResponseWriter, r *http.Request) (customfield.Assignment, bool) {
	p, ok := s.resolveCTIPath(w, r)
	if !ok {
		return customfield.Assignment{}, false
	}
	assignmentID, err := uuid.Parse(chi.URLParam(r, "assignmentId"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid assignment id")
		return customfield.Assignment{}, false
	}
	a, err := s.customFields.GetAssignment(r.Context(), assignmentID)
	if err != nil {
		handleFieldDefNotFound(w, err)
		return customfield.Assignment{}, false
	}
	scopeType, scopeID := p.scope()
	if a.ScopeType != scopeType || a.ScopeID != scopeID {
		handleError(w, fmt.Errorf("assignment %s is not on this %s: %w", a.ID, scopeType, customfield.ErrNotFound))
		return customfield.Assignment{}, false
	}
	return a, true
}

func handleFieldDefNotFound(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		Error(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	handleError(w, err)
}
