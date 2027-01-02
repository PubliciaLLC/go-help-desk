package customfield

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// FieldType is the input type for a custom field.
type FieldType string

const (
	FieldTypeText     FieldType = "text"
	FieldTypeTextarea FieldType = "textarea"
	FieldTypeNumber   FieldType = "number"
	FieldTypeSelect   FieldType = "select"
)

// The longest value a field takes, in characters (runes: a limit in bytes would
// treat a person writing in Chinese or with emoji as someone writing four times
// as much). Owner, 2026-11-11: single-line fields 255, long text 10,000.
const (
	MaxTextChars     = 255
	MaxLongTextChars = 10_000
)

// MaxChars is the longest value a field of the type takes: the long limit for
// textarea and the single-line limit for everything else. A number is a few
// dozen characters in any real use and a select value is one of the options,
// so neither needed a limit of its own.
func MaxChars(ft FieldType) int {
	if ft == FieldTypeTextarea {
		return MaxLongTextChars
	}
	return MaxTextChars
}

// ScopeType indicates which CTI level a field assignment is attached to.
type ScopeType string

const (
	CategoryScope ScopeType = "category"
	TypeScope     ScopeType = "type"
	ItemScope     ScopeType = "item"
)

// FieldDef is a globally-defined custom field that can be assigned to CTI nodes.
type FieldDef struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	FieldType FieldType `json:"field_type"`
	Options   []string  `json:"options,omitempty"` // populated only for select fields
	// RetiredOptions are options no longer offered that tickets may still hold.
	// A value is in Options or here, never both. Every route that returns a
	// definition or a value's field returns it (the ticket routes since 1.3.0).
	RetiredOptions []string  `json:"retired_options,omitempty"`
	SortOrder      int       `json:"sort_order"`
	Active         bool      `json:"active"`
	CreatedAt      time.Time `json:"created_at"`
	// PlaceCount is how many places the field is attached to. Only
	// ListFieldDefs sets it (a pointer, so a field on no form says 0 rather than
	// leaving the key out).
	PlaceCount *int `json:"place_count,omitempty"`
	// MaxLength is the administrator's own limit on a value, lower than the
	// type's (MaxChars); nil means the type's applies. It is enforced by the API
	// (checkValue) and the forms, and by nothing below them: the store and the
	// database know only the type's limit.
	MaxLength *int `json:"max_length,omitempty"`
	// StaffOnly keeps the field and every value it holds from everyone but staff
	// and administrators (#603): a requester, a CC and a guest are sent neither
	// its definition nor its name, id or values, on any route or tool. It is the
	// field's rule and not the place's, so it goes with every value, attached or
	// not. Sent only when true (omitempty), so a requester's rows, which never
	// include a staff-only field, keep exactly the keys they had.
	StaffOnly bool `json:"staff_only,omitempty"`
	// LockedOnceResolved is who may change a value after the ticket has first been
	// resolved (#603): staff until then, administrators only from then on, audited
	// as every edit is. It narrows who may change a value and hides nothing. The
	// field's rule, not the place's. Sent to staff and administrators only when
	// true, never to anyone else (formFieldOf strips it): it is the
	// administrator's business.
	LockedOnceResolved bool `json:"locked_once_resolved,omitempty"`
}

// EffectiveMaxLength is the longest value the API accepts for the field: the
// administrator's limit when there is one (it is always lower than the type's,
// which CreateFieldDefLimited and PatchFieldDef see to), else the type's.
func (d FieldDef) EffectiveMaxLength() int { return effectiveMax(d.FieldType, d.MaxLength) }

func effectiveMax(ft FieldType, own *int) int {
	if own != nil && *own > 0 && *own < MaxChars(ft) {
		return *own
	}
	return MaxChars(ft)
}

// MarshalJSON adds effective_max_length to every definition the API sends, so a
// form can set maxlength without knowing the type's limits: max_length is the
// administrator's own setting (absent when there is none), and this is what
// applies.
func (d FieldDef) MarshalJSON() ([]byte, error) {
	type plain FieldDef
	return json.Marshal(struct {
		plain
		EffectiveMaxLength int `json:"effective_max_length"`
	}{plain(d), d.EffectiveMaxLength()})
}

// MarshalJSON adds effective_max_length, for the edit box on the ticket page.
func (v TicketFieldValue) MarshalJSON() ([]byte, error) {
	type plain TicketFieldValue
	return json.Marshal(struct {
		plain
		EffectiveMaxLength int `json:"effective_max_length"`
	}{plain(v), effectiveMax(v.FieldType, v.MaxLength)})
}

// Assignment attaches a FieldDef to a specific CTI node.
type Assignment struct {
	ID            uuid.UUID `json:"id"`
	FieldDefID    uuid.UUID `json:"field_def_id"`
	FieldDef      *FieldDef `json:"field_def,omitempty"` // populated on list responses
	ScopeType     ScopeType `json:"scope_type"`
	ScopeID       uuid.UUID `json:"scope_id"`
	SortOrder     int       `json:"sort_order"`
	VisibleOnNew  bool      `json:"visible_on_new"`
	RequiredOnNew bool      `json:"required_on_new"`
	// VisibleToGuests offers the field on the guest form. See GuestFields.
	VisibleToGuests bool `json:"visible_to_guests"`
	// RequiredToResolve holds a ticket filed under this place back from being
	// resolved while the field holds no value (#603; see MissingToResolve). The
	// place's setting, as RequiredOnNew is, and independent of the form: a field not
	// shown on the new-ticket form can still be required to resolve. Sent on the
	// admin routes; a form row carries it for staff only (FormField).
	RequiredToResolve bool `json:"required_to_resolve"`
}

// PlaceNode is one level of a Placement's path.
type PlaceNode struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Active bool      `json:"active"`
}

// Placement is an Assignment with the names of the category, type and item it
// is attached at, for the page that shows where a field appears. Type and Item
// are nil above their level.
type Placement struct {
	Assignment
	Category PlaceNode  `json:"category"`
	Type     *PlaceNode `json:"type"`
	Item     *PlaceNode `json:"item"`
}

// path is where the placement is, as the page names it: "Hardware", "Hardware ›
// Laptop", "Hardware › Laptop › Dell".
func (p Placement) path() string {
	out := p.Category.Name
	if p.Type != nil {
		out += " › " + p.Type.Name
	}
	if p.Item != nil {
		out += " › " + p.Item.Name
	}
	return out
}

// ValueCount is how many tickets hold one value of a select field.
type ValueCount struct {
	Value   string `json:"value"`
	Tickets int    `json:"tickets"`
}

// Usage is how many tickets hold a value for a field, and for a select field how
// many hold each value.
type Usage struct {
	TicketsWithValue int          `json:"tickets_with_value"`
	Values           []ValueCount `json:"values"`
}

// Reason is why a value for a field was not written. The same words are the
// reason codes in POST /tickets' warnings.
type Reason string

const (
	ReasonInvalidFieldID   Reason = "invalid_field_id"   // the key is not a UUID
	ReasonDuplicateFieldID Reason = "duplicate_field_id" // two keys spell the same field id; neither is written
	ReasonNotOnTicket      Reason = "not_on_ticket"      // not on the ticket's category, type or item
	ReasonNotOffered       Reason = "not_offered"        // on the ticket, but not a field the new-ticket form offers this caller (1.3.0)
	ReasonInactive         Reason = "inactive"
	ReasonRetiredOption    Reason = "retired_option"
	ReasonNotAnOption      Reason = "not_an_option"
	ReasonNotANumber       Reason = "not_a_number"
	ReasonTooLong          Reason = "too_long"  // over the longest value the field's type takes (MaxChars)
	ReasonNotSaved         Reason = "not_saved" // anything else
)

// Warning is one value dropped when a ticket was created. FieldID is the key
// exactly as sent, which is why it is a string: for invalid_field_id it is not
// a UUID. Field names the request member the entry is about ("custom_fields");
// this package leaves it empty and the create door sets it, as the door is what
// knows which member of the request the entries came from.
type Warning struct {
	Field   string `json:"field,omitempty"`
	FieldID string `json:"field_id"`
	Reason  Reason `json:"reason"`
}

// TicketFieldValue holds the value of a custom field on a specific ticket.
type TicketFieldValue struct {
	TicketID   uuid.UUID `json:"ticket_id"`
	FieldDefID uuid.UUID `json:"field_def_id"`
	FieldName  string    `json:"field_name"`
	FieldType  FieldType `json:"field_type"`
	Options    []string  `json:"options,omitempty"`
	// RetiredOptions lets a client show a held value that is no longer offered
	// as retired rather than as unknown.
	RetiredOptions []string `json:"retired_options,omitempty"`
	// MaxLength is the field's own limit, when it has one (FieldDef.MaxLength),
	// so a form can set maxlength on the edit box. Sent as effective_max_length.
	MaxLength *int `json:"-"`
	// StaffOnly is the field's flag, so ValuesFor can judge a held value whose
	// field is no longer attached. Not sent as it is: ValueView carries it for staff.
	StaffOnly bool `json:"-"`
	// LockedOnceResolved is the field's flag, for the same reason. Not sent as it
	// is: ValueView carries it for staff.
	LockedOnceResolved bool      `json:"-"`
	Value              string    `json:"value"`
	UpdatedAt          time.Time `json:"updated_at"`
}

var (
	// ErrNotFound is returned when a custom field assignment is not found.
	ErrNotFound = errors.New("not found")
	// ErrValidation is the caller's input being wrong: 400.
	ErrValidation = errors.New("invalid custom field")
	// ErrConflict is a duplicate name or a field assigned twice to one place:
	// 409.
	ErrConflict = errors.New("custom field conflict")
	// ErrInvalidReference is an id that names nothing: 400 invalid_reference.
	ErrInvalidReference = errors.New("custom field reference")
	// ErrForbidden is a caller the field rules do not let do this: 403 forbidden.
	// The message is written for the caller (Forbidden).
	ErrForbidden = errors.New("custom field forbidden")
)

// kindError carries a message written for the caller and answers errors.Is for
// one of the sentinels above. The message is the whole text a client sees, so
// it can never be a database error: the store writes these from the SQLSTATE,
// not from the driver's text.
type kindError struct {
	kind error
	msg  string
}

func (e kindError) Error() string        { return e.msg }
func (e kindError) Is(target error) bool { return target == e.kind }

// Invalid, Conflict and InvalidReference build the three caller-fault errors.
func Invalid(msg string) error          { return kindError{ErrValidation, msg} }
func Conflict(msg string) error         { return kindError{ErrConflict, msg} }
func InvalidReference(msg string) error { return kindError{ErrInvalidReference, msg} }

// Forbidden builds the refusal of a caller; msg is the whole text a client sees.
func Forbidden(msg string) error { return kindError{ErrForbidden, msg} }
