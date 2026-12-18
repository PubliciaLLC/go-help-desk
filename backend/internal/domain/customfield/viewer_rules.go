package customfield

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The viewer's rules for custom fields (DESIGN, "Custom fields: who sees what";
// 1.3.0, H3, and #603). One owner decision, no flag: a requester (and a CC) sees
// the definitions of the fields the new-ticket form shows them that are not
// staff only, and the values a ticket holds on every field that is not staff
// only, read-only, and never writes a value after creation. Staff and
// administrators see and edit all of it, except that a field locked once
// resolved is an administrator's to change from the first resolve on. A guest is
// offered the fields an administrator chose for guests and sees no value after.
//
// These functions are the one place those rules are; the handlers and MCP call
// them.

// onlyStaffEdit is what CanEditValue says. The same words are on the capability
// table's requester and CC cells for fields.values.write, where a door that asks
// the table gets them.
const onlyStaffEdit = "only staff can edit custom fields"

// Facts is what the rules need to know of a ticket: which it is and where it is
// filed. The caller has the ticket and is the one that knows.
type Facts struct {
	TicketID   uuid.UUID
	CategoryID uuid.UUID
	TypeID     *uuid.UUID
	ItemID     *uuid.UUID
	// Resolved is whether the ticket has been resolved at least once (#603): it is
	// resolved or closed now, or was and has been reopened since. Only
	// CanEditValue reads it, for a field locked once resolved. The caller has the
	// ticket and is the one that knows (ticket.Ticket.EverResolved).
	Resolved bool
}

// CutLevels is the type and item a viewer may resolve fields for (#711): a level
// they may not see does not contribute fields, and the answer must not say which
// item a ticket carries.
func CutLevels(v viewer.Viewer, typeID, itemID *uuid.UUID) (*uuid.UUID, *uuid.UUID) {
	switch {
	case !v.Levels.Types:
		return nil, nil
	case !v.Levels.Items:
		return typeID, nil
	}
	return typeID, itemID
}

// FormField is one row of GET /tickets/fields as a viewer is given it: the
// assignment, and for a requester or a guest without the two members that are the
// administrator's own business (sort_order, the attachment's number, and
// visible_to_guests, which fields guests are offered). FieldDef is as it is in
// the admin routes: what a form needs to draw the field.
type FormField struct {
	ID            uuid.UUID `json:"id"`
	FieldDefID    uuid.UUID `json:"field_def_id"`
	FieldDef      *FieldDef `json:"field_def,omitempty"`
	ScopeType     ScopeType `json:"scope_type"`
	ScopeID       uuid.UUID `json:"scope_id"`
	SortOrder     *int      `json:"sort_order,omitempty"`
	VisibleOnNew  bool      `json:"visible_on_new"`
	RequiredOnNew bool      `json:"required_on_new"`
	// VisibleToGuests is nil (absent) for everyone but staff.
	VisibleToGuests *bool `json:"visible_to_guests,omitempty"`
	// RequiredToResolve is nil (absent) for everyone but staff (#603): what a
	// ticket needs before it is resolved is the staff's business, and a requester
	// never moves a ticket there.
	RequiredToResolve *bool `json:"required_to_resolve,omitempty"`
}

func formFieldOf(a Assignment, staff bool) FormField {
	f := FormField{
		ID: a.ID, FieldDefID: a.FieldDefID, FieldDef: a.FieldDef, ScopeType: a.ScopeType, ScopeID: a.ScopeID,
		VisibleOnNew: a.VisibleOnNew, RequiredOnNew: a.RequiredOnNew,
	}
	if staff {
		f.SortOrder, f.VisibleToGuests, f.RequiredToResolve = &a.SortOrder, &a.VisibleToGuests, &a.RequiredToResolve
	} else if a.FieldDef != nil && a.FieldDef.LockedOnceResolved {
		// Who may change a value after the ticket is resolved is the administrator's
		// business (#603): a copy of the definition without it, so the stored one,
		// which other callers hold, is not changed.
		def := *a.FieldDef
		def.LockedOnceResolved = false
		f.FieldDef = &def
	}
	return f
}

// Readable is whether the viewer may know the field exists: its definition, its
// name, its id and any value it holds (#603). Staff and administrators read every
// field; anyone else, a CC included (whose viewer is a requester whatever their
// account's role), reads no staff-only field. It is asked before every other
// rule, so a field that is not readable is not shown whatever the form, the
// levels or the guest switch say.
func Readable(v viewer.Viewer, staffOnly bool) bool { return v.IsStaff() || !staffOnly }

// shownOnForm is the fields a person who is not staff filling in the form is
// offered: shown on the new-ticket form, active, and not staff only.
func shownOnForm(all []Assignment) []Assignment {
	out := make([]Assignment, 0, len(all))
	for _, a := range all {
		if a.VisibleOnNew && a.FieldDef != nil && a.FieldDef.Active && !a.FieldDef.StaffOnly {
			out = append(out, a)
		}
	}
	return out
}

// FormFieldsFor is the fields the new-ticket form offers the viewer under a
// classification (GET /tickets/fields, MCP list_ticket_fields, and the public
// form's own endpoint).
//
//	Staff, admin  every resolved assignment: the editor and the staff form read
//	              the hidden and the deactivated too.
//	Requester     the rows with visible_on_new on an active field that is not
//	              staff only, at the levels they see (v.Levels), and nothing
//	              when archived, with no visible_to_guests and no sort_order.
//	Guest         the fields offered to guests, the category's own (GuestFields),
//	              and nothing when archived.
//	Anonymous     ErrForbidden.
//
// archived is the caller's answer to "is the category, type or item archived":
// this package cannot reach the catalogue (ticket.Service.ArchivedLevel can). A
// requester has no business with an archived node's fields; staff keep them,
// because they edit tickets that sit in one.
func (s *Service) FormFieldsFor(ctx context.Context, v viewer.Viewer, categoryID uuid.UUID, typeID, itemID *uuid.UUID, archived bool) ([]FormField, error) {
	var (
		all   []Assignment
		err   error
		staff bool
	)
	switch v.Kind {
	case viewer.Staff, viewer.Admin:
		staff = true
		typeID, itemID = CutLevels(v, typeID, itemID)
		all, err = s.ResolveFieldsForCTI(ctx, categoryID, typeID, itemID)
	case viewer.Requester:
		if !archived {
			typeID, itemID = CutLevels(v, typeID, itemID)
			if all, err = s.ResolveFieldsForCTI(ctx, categoryID, typeID, itemID); err == nil {
				all = shownOnForm(all)
			}
		}
	case viewer.Guest:
		if !archived {
			all, err = s.GuestFields(ctx, categoryID)
		}
	default:
		return nil, Forbidden("custom fields are not available to this caller")
	}
	if err != nil {
		return nil, err
	}
	out := make([]FormField, 0, len(all))
	for _, a := range all {
		out = append(out, formFieldOf(a, staff))
	}
	return out, nil
}

// ValueView is one held value as a viewer is given it. Staff get everything the
// store has; a requester gets field_def_id, field_name, field_type and value and
// no more (no ticket_id, no options, no limits, no timestamp).
type ValueView struct {
	TicketID           *uuid.UUID `json:"ticket_id,omitempty"`
	FieldDefID         uuid.UUID  `json:"field_def_id"`
	FieldName          string     `json:"field_name"`
	FieldType          FieldType  `json:"field_type"`
	Options            []string   `json:"options,omitempty"`
	RetiredOptions     []string   `json:"retired_options,omitempty"`
	EffectiveMaxLength *int       `json:"effective_max_length,omitempty"`
	// StaffOnly is sent to staff only, and only when true: a requester is never
	// given a staff-only value (ValuesFor).
	StaffOnly bool `json:"staff_only,omitempty"`
	// LockedOnceResolved is sent to staff only, and only when true (#603).
	LockedOnceResolved bool       `json:"locked_once_resolved,omitempty"`
	Value              string     `json:"value"`
	UpdatedAt          *time.Time `json:"updated_at,omitempty"`
}

func valueViewOf(v TicketFieldValue, staff bool) ValueView {
	out := ValueView{FieldDefID: v.FieldDefID, FieldName: v.FieldName, FieldType: v.FieldType, Value: v.Value}
	if staff {
		max := effectiveMax(v.FieldType, v.MaxLength)
		out.TicketID, out.Options, out.RetiredOptions = &v.TicketID, v.Options, v.RetiredOptions
		out.EffectiveMaxLength, out.UpdatedAt = &max, &v.UpdatedAt
		out.StaffOnly, out.LockedOnceResolved = v.StaffOnly, v.LockedOnceResolved
	}
	return out
}

// ValuesFor is the values a ticket holds, as the viewer reads them
// (GET /tickets/{id}/custom-fields, MCP get_ticket).
//
// Staff get the rows as the store has them. A requester, and a CC (who reads
// what the requester reads), get the values that hold something, minus a value
// on a field only a level they do not see supplies (#711: the field's name and
// its value would say what the item is), with the four keys, in the page's
// display order: the category's fields, the type's, the item's, then a field the
// ticket holds but is no longer attached to. A field kept off the new-ticket
// form is still shown when it holds a value (owner, 1.3.0, declining DE-1b): not
// being on the form has never meant "internal", and the editor says so. What
// does is Staff only (#603): a value on a staff-only field is not shown to a
// requester or a CC, whether the field is attached, detached or deactivated. A guest
// and an anonymous caller see none, and are refused.
//
// The caller has checked that the viewer may see the ticket at all.
func (s *Service) ValuesFor(ctx context.Context, v viewer.Viewer, t Facts) ([]ValueView, error) {
	var staff bool
	switch v.Kind {
	case viewer.Staff, viewer.Admin:
		staff = true
	case viewer.Requester:
	default:
		return nil, Forbidden("custom fields are not available to this caller")
	}
	held, err := s.store.ListValuesForTicket(ctx, t.TicketID)
	if err != nil {
		return nil, fmt.Errorf("listing the ticket's field values: %w", err)
	}
	// What this viewer's levels resolve, for the order and for what they may not
	// read. Staff who see every level read the rows as stored, and nothing is
	// resolved for them. The ticket's attachments are read once, at every level,
	// and the viewer's own list is cut from them in memory: before the
	// de-duplication, or a field that is also attached at a level they see would
	// be taken for one they do not.
	var seen []Assignment
	hidden := map[uuid.UUID]bool{}
	cut := !(v.Levels.Types && v.Levels.Items)
	if !staff || cut {
		attached, err := s.attachedAt(ctx, t.CategoryID, t.TypeID, t.ItemID)
		if err != nil {
			return nil, err
		}
		if cut {
			visibleHere := make([]Assignment, 0, len(attached))
			for _, a := range attached {
				if levelVisible(v, a.ScopeType) {
					visibleHere = append(visibleHere, a)
				}
			}
			seen = mostSpecific(visibleHere)
			inSeen := make(map[uuid.UUID]bool, len(seen))
			for _, a := range seen {
				inSeen[a.FieldDefID] = true
			}
			onTicket := make(map[uuid.UUID]bool, len(attached))
			for _, a := range attached {
				onTicket[a.FieldDefID] = true
				if !inSeen[a.FieldDefID] {
					hidden[a.FieldDefID] = true
				}
			}
			// A value is the ticket's, not the classification's, so it outlives a
			// reclassification: a held field the ticket no longer carries is hidden
			// too if it is still attached at a level this viewer cannot see.
			for _, h := range held {
				if inSeen[h.FieldDefID] || onTicket[h.FieldDefID] || hidden[h.FieldDefID] || (!staff && h.Value == "") {
					continue
				}
				placements, err := s.store.ListPlacements(ctx, h.FieldDefID)
				if err != nil {
					return nil, fmt.Errorf("listing where field %s is attached: %w", h.FieldDefID, err)
				}
				for _, p := range placements {
					if !levelVisible(v, p.ScopeType) {
						hidden[h.FieldDefID] = true
						break
					}
				}
			}
		} else {
			seen = mostSpecific(attached)
		}
	}

	rows := make([]TicketFieldValue, 0, len(held))
	for _, h := range held {
		// Readable first (#603): a staff-only value is not shown to a requester or a
		// CC whether its field is attached, detached or deactivated.
		if !Readable(v, h.StaffOnly) || hidden[h.FieldDefID] || (!staff && h.Value == "") {
			continue
		}
		rows = append(rows, h)
	}
	if !staff {
		rank := map[uuid.UUID]int{}
		for _, a := range seen {
			rank[a.FieldDefID] = levelRank(a.ScopeType)
		}
		unattached := levelRank("")
		sort.SliceStable(rows, func(i, j int) bool {
			ri, ok := rank[rows[i].FieldDefID]
			if !ok {
				ri = unattached
			}
			rj, ok := rank[rows[j].FieldDefID]
			if !ok {
				rj = unattached
			}
			return ri < rj
		})
	}
	out := make([]ValueView, 0, len(rows))
	for _, r := range rows {
		out = append(out, valueViewOf(r, staff))
	}
	return out, nil
}

// levelVisible is whether the viewer may see fields attached at a level.
func levelVisible(v viewer.Viewer, st ScopeType) bool {
	switch st {
	case TypeScope:
		return v.Levels.Types
	case ItemScope:
		return v.Levels.Types && v.Levels.Items
	}
	return true
}

// levelRank orders the levels of the page: the category's fields, the type's, the
// item's, then what is no longer attached.
func levelRank(st ScopeType) int {
	switch st {
	case CategoryScope:
		return 0
	case TypeScope:
		return 1
	case ItemScope:
		return 2
	}
	return 3
}

// CanEditValue is nil only for staff and administrators on an active field. Any
// other caller is ErrForbidden ("only staff can edit custom fields"): a
// requester reads their ticket's fields and never writes one after creation,
// through any surface. A deactivated field takes no write from anybody, and is
// refused as it always was (a 400: the request is what is wrong, not the caller).
//
// A field locked once resolved (#603) is staff's until the ticket has been
// resolved, and an administrator's alone from then on: staff are ErrForbidden,
// naming the field. t says whether it has (Facts.Resolved).
func CanEditValue(v viewer.Viewer, def FieldDef, t Facts) error {
	if !v.IsStaff() {
		return Forbidden(onlyStaffEdit)
	}
	if !def.Active {
		return refusal(def, "", ReasonInactive)
	}
	if def.LockedOnceResolved && t.Resolved && v.Kind != viewer.Admin {
		return Forbidden(fmt.Sprintf("field %q is locked: its ticket has been resolved, and only an administrator can change it now", def.Name))
	}
	return nil
}

// RequireWrite is the first thing a door that writes values asks, before it looks
// at the body: the capability table's answer for fields.values.write, returned
// untouched. The words of the 403 are the cell's own (a requester is told "only
// staff can edit custom fields"), and the handler maps a capability refusal as
// it maps every one.
func RequireWrite(v viewer.Viewer) error {
	return capability.Require(v, capability.FieldsValuesWrite)
}

// SetValues is PUT /tickets/{id}/custom-fields: a person editing the values of
// a ticket. In this order, so that a refusal never depends on what the body says:
//
//  1. the capability (RequireWrite): a requester is refused before the body is read;
//  2. every key is a field id;
//  3. no two keys spell one id;
//  4. every field is one the ticket has, at the levels the viewer sees;
//  5. CanEditValue for each (an inactive field takes no write, and a field locked
//     once resolved takes none from staff once its ticket has been);
//  6. every value is one its field accepts;
//  7. one transaction writes the values and one audit entry for each field whose
//     value changed (ActionValueChanged), or writes nothing.
//
// All or nothing: one refused entry leaves the ticket and its history as they
// were. An entry that sets a field to what it already holds is not a change and
// leaves no entry.
func (s *Service) SetValues(ctx context.Context, v viewer.Viewer, t Facts, raw map[string]string) error {
	if err := RequireWrite(v); err != nil {
		return err
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys) // the same bad key every time

	values := make(map[uuid.UUID]string, len(raw))
	for _, k := range keys {
		id, err := uuid.Parse(k)
		if err != nil {
			return Invalid("invalid field_def_id: " + k)
		}
		// Two keys can spell one UUID (case, braces); ranging over the map would
		// keep whichever came last, a different one each time.
		if _, dup := values[id]; dup {
			return Invalid("field_def_id is listed twice: " + k)
		}
		values[id] = raw[k]
	}
	if len(values) == 0 {
		return nil
	}

	// The fields the ticket has, from its own classification and with the levels
	// the viewer may see (#711): a field only the item supplies is, to a caller
	// who cannot see items, a field the ticket does not have, which keeps the
	// answer from saying which item the ticket carries.
	typeID, itemID := CutLevels(v, t.TypeID, t.ItemID)
	resolved, err := s.ResolveFieldsForCTI(ctx, t.CategoryID, typeID, itemID)
	if err != nil {
		return err
	}
	onTicket := make(map[uuid.UUID]FieldDef, len(resolved))
	for _, a := range resolved {
		if a.FieldDef != nil {
			onTicket[a.FieldDefID] = *a.FieldDef
		}
	}
	for _, id := range sortedIDs(values) {
		if _, ok := onTicket[id]; !ok {
			return Invalid("field_def_id is not a field on this ticket: " + id.String())
		}
	}
	for _, id := range sortedIDs(values) {
		if err := CanEditValue(v, onTicket[id], t); err != nil {
			return err
		}
	}

	var actor *uuid.UUID
	if v.UserID != uuid.Nil {
		actor = &v.UserID
	}
	return s.store.SetValuesAudited(ctx, t.TicketID, values, func(defs map[uuid.UUID]FieldDef, held map[uuid.UUID]string) (map[uuid.UUID]string, []audit.Entry, error) {
		write, err := decideWrite(values, defs, held)
		if err != nil {
			return nil, nil, err
		}
		return write, entriesForValueChange(actor, t.TicketID, defs, held, write), nil
	})
}

// creationFields is the fields a viewer filing a ticket is judged over: resolved
// is everything the ticket has at the levels they see, offered what their form
// shows. For staff and administrators they are the same. For a requester offered
// is the rows shown on the form (visible_on_new), whether or not the field is
// active: a value for a deactivated field the form once showed is refused as it
// always was (inactive), where one for a field the form never shows them is not
// offered (not_offered). Required is judged over what they were offered.
func (s *Service) creationFields(ctx context.Context, v viewer.Viewer, categoryID uuid.UUID, typeID, itemID *uuid.UUID) (resolved, offered []Assignment, err error) {
	typeID, itemID = CutLevels(v, typeID, itemID)
	resolved, err = s.ResolveFieldsForCTI(ctx, categoryID, typeID, itemID)
	if err != nil {
		return nil, nil, err
	}
	if v.IsStaff() {
		return resolved, resolved, nil
	}
	// A staff-only field is not one this viewer's ticket has, as far as they can tell
	// (#603): a value they send for it is not_on_ticket, the answer for an id that
	// names no field, so the reason does not say the id is one.
	readable := make([]Assignment, 0, len(resolved))
	offered = make([]Assignment, 0, len(resolved))
	for _, a := range resolved {
		if a.FieldDef != nil && !Readable(v, a.FieldDef.StaffOnly) {
			continue
		}
		readable = append(readable, a)
		if a.VisibleOnNew {
			offered = append(offered, a)
		}
	}
	return readable, offered, nil
}
