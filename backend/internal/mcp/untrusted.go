package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// Text people wrote reaches a model through a tool's answer, and a model may
// follow what it reads. The marker below is how the model is told which strings
// are data: every string in an answer is wrapped as {"untrusted_text": "..."}
// where it stands, except the values of a short list of keys whose strings the
// server wrote or checked. Wrapping by default, rather than listing the keys that
// hold text people wrote, is the point: a key can be written by a person in one
// answer and by an administrator in another (description, name), so it cannot be
// classified by name, wrapping what an administrator wrote costs nothing, and
// missing what a person wrote is the failure.
//
// It is a marker, not a boundary: a model may still follow text it was told is
// data. What holds is that a tool can do no more than its credential.
//
// Applied to the marshalled bytes of an answer (wrapUntrusted), not to Go types,
// because what reaches jsonResult is any of a struct, a map, a slice, a
// self-marshalling reply and a map of raw messages. Object keys are server
// words, never wrapped; an empty string is wrapped too, so a key has one type.
// The bytes keep their order, and numbers their spelling.

// untrustedKey is the one member of the marker object.
const untrustedKey = "untrusted_text"

// structural reports whether the string s, the value of the member named key,
// is one the server wrote or checked, and so is left as it is.
//
//   - id and every *_id: the server's identifiers, which are UUIDs. A value that
//     is not one is wrapped, because some echo what the caller sent (a warning's
//     field_id is the key of the caller's custom_fields, whatever it spelt).
//   - every *_at: a time.
//   - the keys of valueRules: values the server chooses (an enum, a hash, a
//     MIME type it detected, a tracking number it numbered), each against the
//     set or the shape it chooses from.
//
// A key alone is never enough: a key can be reached by a path nobody foresaw,
// and a value outside its rule is wrapped.
func structural(key, s string) bool {
	switch {
	case key == "id" || strings.HasSuffix(key, "_id"):
		_, err := uuid.Parse(s)
		return err == nil
	case strings.HasSuffix(key, "_at"):
		_, err := time.Parse(time.RFC3339Nano, s)
		return err == nil
	}
	rule, ok := valueRules[key]
	return ok && rule(s)
}

// oneOf is the rule that a value is a member of a fixed set.
func oneOf(members ...string) func(string) bool {
	set := make(map[string]bool, len(members))
	for _, m := range members {
		set[m] = true
	}
	return func(s string) bool { return set[s] }
}

// matches is the rule that a value has a fixed shape.
func matches(pattern string) func(string) bool {
	return regexp.MustCompile(pattern).MatchString
}

// either is the rule that a value passes one of the rules.
func either(rules ...func(string) bool) func(string) bool {
	return func(s string) bool {
		for _, r := range rules {
			if r(s) {
				return true
			}
		}
		return false
	}
}

// The sets are the real ones: the CHECK constraints of the schema and the
// constants of the domain packages. A test holds each to the values the server
// writes and to values that are near and are not.
var (
	textFormats = oneOf(string(ticket.TextFormatPlain), string(ticket.TextFormatMarkdown))
	scopeTypes  = oneOf(string(customfield.CategoryScope), string(customfield.TypeScope), string(customfield.ItemScope))
	// A media type's two names as RFC 6838 allows them to start and go on, in
	// lower case, no longer than its 127 characters each.
	mediaType = matches(`^[a-z0-9][a-z0-9!#$&^_.+-]{0,126}/[a-z0-9][a-z0-9!#$&^_.+-]{0,126}$`)
)

// valueRules are the keys, besides the ones structural names, whose strings the
// server wrote or checked, each with the rule its value must pass.
var valueRules = map[string]func(string) bool{
	// PREFIX-YEAR-SEQUENCE (ticket.GenerateTrackingNumber).
	"tracking_number": matches(`^[A-Z0-9]{1,8}-[0-9]{4}-[0-9]{6,}$`),
	"priority": oneOf(string(ticket.PriorityCritical), string(ticket.PriorityHigh),
		string(ticket.PriorityMedium), string(ticket.PriorityLow)),
	"link_type": oneOf(string(ticket.LinkRelatedTo), string(ticket.LinkParentChild),
		string(ticket.LinkCausedBy), string(ticket.LinkDuplicateOf)),
	"kind":               oneOf(string(ticket.StatusKindSystem), string(ticket.StatusKindCustom)),
	"level":              scopeTypes,
	"scope_type":         scopeTypes,
	"field_type":         oneOf(string(customfield.FieldTypeText), string(customfield.FieldTypeTextarea), string(customfield.FieldTypeNumber), string(customfield.FieldTypeSelect)),
	"body_format":        textFormats,
	"description_format": textFormats,
	"source_channel": oneOf(string(ticket.ChannelWeb), string(ticket.ChannelAPI), string(ticket.ChannelMCP),
		string(ticket.ChannelGuest), string(ticket.ChannelPhone)),
	// The type the server chose from the file's name or its bytes, never the
	// client's Content-Type.
	"mime_type":     mediaType,
	"detected_mime": mediaType,
	"sha256":        matches(`^[a-f0-9]{64}$`),
	// A link to a reputation service; no space or markup in it.
	"reputation_url": matches(`^https://[^\s"<>]+$`),
	// How an earlier SLA policy ended (sla.earlier.outcome).
	"outcome": oneOf(string(sla.EarlierMet), string(sla.EarlierBreached)),
	// An SLA band is one of three words; a status's colour is an administrator's
	// to set and is not checked when it is saved, so only a hex colour is taken
	// for the server's.
	"color": either(oneOf("green", "amber", "red"), matches(`^#[0-9a-fA-F]{3,8}$`)),
	// The vocabularies of a warning (the ticket door's and the custom field
	// service's); a value outside them is wrapped.
	"reason": oneOf("not_offered",
		string(customfield.ReasonInvalidFieldID), string(customfield.ReasonDuplicateFieldID),
		string(customfield.ReasonNotOnTicket), string(customfield.ReasonInactive),
		string(customfield.ReasonRetiredOption), string(customfield.ReasonNotAnOption),
		string(customfield.ReasonNotANumber), string(customfield.ReasonTooLong),
		string(customfield.ReasonNotSaved)),
	"field": oneOf("priority", "type_id", "item_id", "custom_fields", "notify_customer"),
}

// wrapUntrusted is the answer b (one JSON value) with every string that is not
// structural wrapped as {"untrusted_text": s}.
func wrapUntrusted(b []byte) ([]byte, error) { return rewrite(b, nil) }

// rewrite is wrapUntrusted that also leaves out the named members of each
// object that is an element of the top-level array (the members of a list's
// rows), for an answer that is a summary unless asked for more.
func rewrite(b []byte, dropFromRows map[string]bool) ([]byte, error) {
	w := wrapper{dec: json.NewDecoder(bytes.NewReader(b)), drop: dropFromRows}
	w.dec.UseNumber()
	if err := w.value("", 0); err != nil {
		return nil, err
	}
	if _, err := w.dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("more than one JSON value in an answer")
	}
	return w.out.Bytes(), nil
}

type wrapper struct {
	dec  *json.Decoder
	out  bytes.Buffer
	drop map[string]bool
	rows bool // the top-level value is an array, so depth 1 objects are its rows
}

// value copies one value from the decoder to the output. key is the member the
// value is under ("" at the top level); an array's elements are under the key of
// the array. depth is how many containers deep the value is.
func (w *wrapper) value(key string, depth int) error {
	tok, err := w.dec.Token()
	if err != nil {
		return err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			w.out.WriteByte('{')
			wrote := false
			for w.dec.More() {
				k, err := w.dec.Token()
				if err != nil {
					return err
				}
				name := k.(string)
				if w.rows && depth == 1 && w.drop[name] {
					var skipped json.RawMessage
					if err := w.dec.Decode(&skipped); err != nil {
						return err
					}
					continue
				}
				if wrote {
					w.out.WriteByte(',')
				}
				wrote = true
				if err := w.str(name); err != nil {
					return err
				}
				w.out.WriteByte(':')
				if err := w.value(name, depth+1); err != nil {
					return err
				}
			}
			if _, err := w.dec.Token(); err != nil { // the closing brace
				return err
			}
			w.out.WriteByte('}')
		case '[':
			w.rows = w.rows || depth == 0
			w.out.WriteByte('[')
			for first := true; w.dec.More(); first = false {
				if !first {
					w.out.WriteByte(',')
				}
				if err := w.value(key, depth+1); err != nil {
					return err
				}
			}
			if _, err := w.dec.Token(); err != nil { // the closing bracket
				return err
			}
			w.out.WriteByte(']')
		}
	case string:
		if structural(key, t) {
			return w.str(t)
		}
		w.out.WriteString(`{"` + untrustedKey + `":`)
		if err := w.str(t); err != nil {
			return err
		}
		w.out.WriteByte('}')
	case json.Number:
		w.out.WriteString(t.String())
	case bool:
		fmt.Fprintf(&w.out, "%t", t)
	case nil:
		w.out.WriteString("null")
	}
	return nil
}

// str writes s as json.Marshal does, so a string is escaped as it always has been.
func (w *wrapper) str(s string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	w.out.Write(b)
	return nil
}
