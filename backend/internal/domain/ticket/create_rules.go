package ticket

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// What a create may set, decided once for every door that files a ticket (REST
// and MCP). A requester's rules used to live in the REST handler, which is why
// MCP's create_ticket could not be offered to a requester: it could not reach
// them.

// Reason is why a part of a request was not applied, or which notice a filing
// carries (no_link_sent, #858). The one new reason in 1.3.0 is not_offered; the
// custom field reasons are customfield.Reason's and travel as the same strings.
const ReasonNotOffered = "not_offered"

// Warning is something a create says about its request: a part that was not
// applied, said so rather than dropped, or a notice about the filing that drops
// nothing (no_link_sent). Field names the request member; FieldID is set for a custom field,
// as the key was sent, so that a client reading only field_id sees what it
// always saw.
type Warning struct {
	Field   string `json:"field"`
	FieldID string `json:"field_id,omitempty"`
	Reason  string `json:"reason"`
}

// CreateRequest is what a caller asks a create for, whichever door it came by.
// It is the request as made: ShapeCreate decides what of it may be applied.
type CreateRequest struct {
	Subject           string
	Description       string
	DescriptionFormat TextFormat
	// SourceChannel is the raw "source_channel" member, nil when the request did
	// not send one. A caller never chooses a channel; sending one is refused
	// except "phone" from staff in a browser (ChannelFor).
	SourceChannel json.RawMessage
	CategoryID    uuid.UUID
	TypeID        *uuid.UUID
	ItemID        *uuid.UUID
	Priority      string
	// Who the ticket is for when it is not the caller. Staff only; at most one is
	// meaningful (ResolveOnBehalf refuses both).
	ReporterUserID *uuid.UUID
	ReporterEmail  *string
	GuestName      string
	GuestPhone     string
	// CustomFields is field id to value, judged by the custom field rules after
	// ShapeCreate.
	CustomFields map[string]string
	// CCs are the addresses to copy on the ticket (cc). CCCanReply is staff's
	// "Can reply" box (cc_can_reply), nil when the request did not send it: a
	// requester who sends it is refused, whatever the value.
	CCs        []string
	CCCanReply *bool

	// Key is the Idempotency-Key the surface read, with the hash of this request,
	// nil when the request carried none. The door looks it up before it spends
	// anything and writes the claim in the create's transaction.
	Key *RequestKey
}

// ShapedCreate is a request after ShapeCreate: what may be applied (Request),
// how it arrived (Channel) and what was left out, said (Warnings).
type ShapedCreate struct {
	Request  CreateRequest
	Channel  SourceChannel
	Warnings []Warning
}

// CreatedTicket is a create's answer: the ticket as the caller may see it, and
// what was not applied. Ticket holds the viewer-shaped ticket (FilterForViewer),
// so the answer carries no key the caller may not have.
type CreatedTicket struct {
	Ticket   any
	Warnings []Warning
	// Replayed says the answer is the ticket an earlier request with the same
	// Idempotency-Key made, read now. A surface says so (REST in a header, MCP in
	// the result); it is not a member of the ticket's JSON.
	Replayed bool
}

// MarshalJSON writes the ticket's own keys with "warnings" among them, when
// there are any. The key is absent when nothing was left out, so a response with
// nothing to say is what it always was.
func (c CreatedTicket) MarshalJSON() ([]byte, error) {
	return withWarnings(c.Ticket, c.Warnings)
}

// withWarnings encodes x, which must encode as a JSON object, with a "warnings"
// member added when there are any. A door's answer is its object's own keys and
// no wrapper, so a client that reads only those sees what it always saw.
func withWarnings(x any, ws []Warning) ([]byte, error) {
	b, err := json.Marshal(x)
	if err != nil {
		return nil, err
	}
	if len(ws) == 0 {
		return b, nil
	}
	w, err := json.Marshal(ws)
	if err != nil {
		return nil, err
	}
	b = []byte(strings.TrimSpace(string(b)))
	if len(b) < 2 || b[0] != '{' || b[len(b)-1] != '}' {
		return nil, errors.New("a door's answer is encoded as an object")
	}
	// A ticket that has a "warnings" key of its own would be written twice, and
	// which one a client reads is up to its decoder. Refuse it: the day a ticket
	// field takes that name is the day this fails a test and not a client.
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return nil, err
	}
	if _, dup := keys["warnings"]; dup {
		return nil, errors.New(`a created ticket already has a "warnings" key`)
	}
	// append sizes the slice: no capacity is computed from the inputs.
	var out []byte
	out = append(out, b[:len(b)-1]...)
	if len(b) > 2 {
		out = append(out, ',')
	}
	out = append(out, `"warnings":`...)
	out = append(out, w...)
	return append(out, '}'), nil
}

// CreateDoor is the create door as a surface takes it: REST's handler calls it
// and the MCP layer can take one without importing the server.
type CreateDoor func(ctx context.Context, v viewer.Viewer, req CreateRequest) (CreatedTicket, error)

// shapeError is a refusal whose text is the whole message a client reads, and
// which answers errors.Is for one of the sentinels.
type shapeError struct {
	kind error
	msg  string
}

func (e shapeError) Error() string        { return e.msg }
func (e shapeError) Is(target error) bool { return target == e.kind }

func refusedInput(msg string) error { return shapeError{ErrValidation, msg} }

// ShapeCreate decides what of a create request the viewer may apply. It is pure.
// In order:
//
//  1. the capability to file a ticket at all;
//  2. filing for someone else, which is staff work (a refusal, never a quiet
//     filing under the caller's own name);
//  3. the channel, which is the entry point's to name and never the body's;
//  4. a subject and a category;
//  5. what the viewer may not set, cut and said: a requester's priority, and a
//     level of the classification their levels do not show.
//
// Authorisation comes before validation, so a caller who may not do this learns
// nothing from the shape of the request.
func ShapeCreate(v viewer.Viewer, req CreateRequest) (ShapedCreate, error) {
	if err := capability.Require(v, capability.TicketCreate); err != nil {
		return ShapedCreate{}, err
	}
	// Copies at creation are a session act (ticket.create.cc), for REST and MCP
	// alike: a machine credential is refused them here, before anything else is
	// read, so an agent cannot mail copies through a key.
	if len(req.CCs) > 0 || req.CCCanReply != nil {
		if err := capability.Require(v, capability.TicketCreateCC); err != nil {
			return ShapedCreate{}, err
		}
	}
	onBehalf := req.ReporterUserID != nil || req.ReporterEmail != nil
	if onBehalf {
		if err := capability.Require(v, capability.TicketCreateOnBehalf); err != nil {
			return ShapedCreate{}, err
		}
	}
	guest := v.Kind == viewer.Guest || v.Kind == viewer.Anonymous
	channel, err := ChannelFor(guest, v.Machine, v.Via, req.SourceChannel, onBehalf)
	if err != nil {
		return ShapedCreate{}, err
	}
	// Only staff choose whether a copy may reply. Anyone else who sends the box,
	// whatever its value, is refused, rather than given a copy that cannot reply.
	if req.CCCanReply != nil && !v.IsStaff() {
		return ShapedCreate{}, refusedInput("cc_can_reply is set by staff only")
	}
	if strings.TrimSpace(req.Subject) == "" {
		return ShapedCreate{}, refusedInput("subject is required")
	}
	if req.CategoryID == uuid.Nil {
		return ShapedCreate{}, refusedInput("category_id is required")
	}

	out := ShapedCreate{Request: req, Channel: channel}
	// Staff set anything. Everyone else is held to what their form offers; only a
	// requester is told, as a guest's form is ours and a guest is never warned.
	if v.IsStaff() {
		return out, nil
	}
	warn := func(field string) {
		if v.Kind == viewer.Requester {
			out.Warnings = append(out.Warnings, Warning{Field: field, Reason: ReasonNotOffered})
		}
	}
	// "medium" is what a requester's ticket gets, so asking for it is not a
	// request that goes unmet. Anything else sent, a value that is no priority
	// included, is.
	if p := strings.TrimSpace(req.Priority); p != "" && !strings.EqualFold(p, string(PriorityMedium)) {
		warn("priority")
	}
	out.Request.Priority = ""
	switch {
	case !v.Levels.Types:
		if req.TypeID != nil {
			warn("type_id")
		}
		if req.ItemID != nil {
			warn("item_id")
		}
		out.Request.TypeID, out.Request.ItemID = nil, nil
	case !v.Levels.Items:
		if req.ItemID != nil {
			warn("item_id")
		}
		out.Request.ItemID = nil
	}
	return out, nil
}

// ChannelFor works out how a create arrived (#130) from the credential, never
// from the body. guest is for the public form, machine for a key, an OAuth
// client or a token, and via names the door. sent is the raw "source_channel"
// member of the body, nil when the request did not send one.
//
// The one value a person chooses is "phone", and only a member of staff filing
// on someone's behalf from a browser session: that is the web form's picker. A
// machine credential is "api" and cannot name a channel at all, whatever it
// names: a caller-asserted channel is a column nobody can trust in a report.
// Anything sent that this does not accept is refused (400) rather than
// ignored, as a ticket quietly recorded under another channel is not what the
// caller asked for. A viewer that came through MCP is refused too, in MCP's
// words: no tool sends a channel (an undeclared argument is refused before a
// request is built), and this keeps "MCP never chooses a channel" from resting
// on a missing schema property.
func ChannelFor(guest, machine bool, via viewer.Via, sent json.RawMessage, onBehalf bool) (SourceChannel, error) {
	var ch SourceChannel
	switch {
	case via == viewer.ViaMCP:
		ch = ChannelMCP
	case guest:
		ch = ChannelGuest
	case machine:
		ch = ChannelAPI
	default:
		ch = ChannelWeb
	}
	if sent == nil {
		return ch, nil
	}
	if via == viewer.ViaMCP {
		return "", refusedInput("source_channel cannot be set: it is recorded from how the ticket arrived")
	}
	if !guest && machine {
		return "", refusedInput("source_channel cannot be set through the API: it is recorded from how the request arrives")
	}
	var s string
	if guest || json.Unmarshal(sent, &s) != nil || s != string(ChannelPhone) {
		return "", refusedInput(`source_channel can only be "phone", chosen by staff filing for someone else in the web app`)
	}
	if !onBehalf {
		return "", refusedInput(`source_channel "phone" is for filing a ticket on someone's behalf (reporter_user_id or reporter_email)`)
	}
	return ChannelPhone, nil
}
