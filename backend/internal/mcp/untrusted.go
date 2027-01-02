package mcp

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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

// A string in an answer is left as it is only when the server wrote or checked
// it, which is what a rule says (ruleFor):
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
// ruleFor is the rule a string at this key must pass to be left as it is, or
// nil when the key has none: every string there is text.
func ruleFor(key string) func(string) bool {
	switch {
	case key == "id" || strings.HasSuffix(key, "_id"):
		return isUUID
	case strings.HasSuffix(key, "_at"):
		return isTime
	}
	return valueRules[key]
}

// isUUID is the 36-character form, which is what the server writes; uuid.Parse
// takes others too.
func isUUID(s string) bool { return len(s) == 36 && uuid.Validate(s) == nil }

func isTime(s string) bool { _, err := time.Parse(time.RFC3339Nano, s); return err == nil }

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
	// to set, and one saved before colours were checked may be any text, so only
	// a hex colour is taken for the server's.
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
//
// b is what json.Marshal wrote, so it is a single valid value; anything else is
// an error all the same.
func rewrite(b []byte, dropFromRows map[string]bool) ([]byte, error) {
	s, err := rewriteText(b, dropFromRows)
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}

// rewriteText is rewrite, as the string a result carries: built once, and not
// copied again to become one.
func rewriteText(b []byte, dropFromRows map[string]bool) (string, error) {
	var out strings.Builder
	out.Grow(len(b) + len(b)/8)
	w := wrapper{
		// A *bytes.Buffer is read in place, not copied.
		in: jsontext.NewDecoder(bytes.NewBuffer(b), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)),
		out: jsontext.NewEncoder(&out, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true),
			jsontext.EscapeForHTML(true), jsontext.EscapeForJS(true)),
		drop: dropFromRows,
		rows: jsontext.Value(b).Kind() == '[',
		keys: map[string]string{},
	}
	if err := w.value(""); err != nil {
		return "", fmt.Errorf("marking an answer: %w", err)
	}
	if _, err := w.in.ReadToken(); err != io.EOF {
		return "", fmt.Errorf("more than one JSON value in an answer")
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

type wrapper struct {
	in   *jsontext.Decoder
	out  *jsontext.Encoder
	drop map[string]bool
	rows bool // the top-level value is an array, so the objects in it are its rows
	// keys are the member names seen, by their spelling, each allocated once
	// however many rows repeat it.
	keys map[string]string
}

// value copies one value, which is under the member key. The decoder refuses
// nesting past 10,000, which bounds the recursion.
func (w *wrapper) value(key string) error {
	tok, err := w.in.ReadToken()
	if err != nil {
		return err
	}
	switch tok.Kind() {
	case '"':
		s := tok.String()
		if rule := ruleFor(key); rule != nil && rule(s) {
			return w.out.WriteToken(jsontext.String(s))
		}
		if err := w.out.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := w.out.WriteToken(jsontext.String(untrustedKey)); err != nil {
			return err
		}
		if err := w.out.WriteToken(jsontext.String(visible(s))); err != nil {
			return err
		}
		return w.out.WriteToken(jsontext.EndObject)
	case '{', '[':
		object := tok.Kind() == '{'
		if err := w.out.WriteToken(tok); err != nil {
			return err
		}
		row := object && w.rows && w.in.StackDepth() == 2
		for k := w.in.PeekKind(); k != '}' && k != ']'; k = w.in.PeekKind() {
			if object {
				raw, err := w.in.ReadValue() // the decoder refuses a name that is not a string
				if err != nil {
					return err
				}
				if key = w.keys[string(raw)]; key == "" {
					name, _ := jsontext.AppendUnquote(nil, raw) // an error is invalid UTF-8, already replaced
					key = string(name)
					w.keys[string(raw)] = key
				}
				if row && w.drop[key] {
					if err := w.in.SkipValue(); err != nil {
						return err
					}
					continue
				}
				if err := w.out.WriteToken(jsontext.String(key)); err != nil {
					return err
				}
			}
			if err := w.value(key); err != nil {
				return err
			}
		}
		if tok, err = w.in.ReadToken(); err != nil {
			return err
		}
	}
	return w.out.WriteToken(tok)
}

// visible is text a person wrote with nothing in it that only a machine reads:
// the tag characters (U+E0000 to U+E007F), which spell ASCII no screen shows,
// and variation selectors after anything they do not modify (selects) are left
// out, and a
// bidirectional control, which reorders what a screen shows, is spelt out where
// it stands. The joiners stay: words and emoji need them.
// The flags of England, Scotland and Wales are spelt with tag characters, and
// become a plain black flag.
func visible(s string) string {
	var b strings.Builder
	last := 0
	var prev rune // as written, so what follows a left-out character goes too
	for i, r := range s {
		base := prev
		prev = r
		if r < utf8.RuneSelf {
			continue // nothing looked for here is ASCII
		}
		drop := r >= 0xE0000 && r <= 0xE007F ||
			unicode.Is(unicode.Variation_Selector, r) && !selects(base, r)
		if !drop && !unicode.Is(unicode.Bidi_Control, r) {
			continue
		}
		b.WriteString(s[last:i])
		if !drop {
			fmt.Fprintf(&b, "[%U]", r)
		}
		last = i + utf8.RuneLen(r)
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// selects reports whether the variation selector sel can modify base. It goes by
// kind of character, not by Unicode's lists of sequences, so it keeps some pairs
// that no list has: a character it accepts can still carry one selector nothing
// will draw. That narrows what selectors can hold and does not end it.
func selects(base, sel rune) bool {
	// These draw nothing, whatever their category says, and so does another
	// selector or a default-ignorable character.
	switch base {
	case 0x2800, 0x1D159, 0x16FE4, 0x1BC9D, 0x1BC9E:
		return false
	}
	if !unicode.In(base, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S) ||
		unicode.In(base, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) {
		return false
	}
	// Egyptian hieroglyphs, by block: Go's script table stops short of the
	// extension at U+13460.
	egyptian := base >= 0x13000 && base <= 0x143FF
	switch {
	case sel >= 0xE0100: // ideographic sequences; none is registered past U+E011F
		return sel <= 0xE011F && unicode.Is(unicode.Han, base)
	case sel < 0xFE00: // Mongolian
		return unicode.Is(unicode.Mongolian, base)
	case sel >= 0xFE0E: // text or emoji presentation: keycaps and symbols
		switch base {
		case '#', '*', '‼', '⁉', 'ℹ', '〰', '〽':
			return true
		}
		return unicode.IsDigit(base) && base < utf8.RuneSelf ||
			base >= utf8.RuneSelf && unicode.In(base, unicode.So, unicode.Sm)
	case sel > 0xFE06: // no standardized variant uses these
		return false
	case sel > 0xFE02:
		return egyptian
	}
	// U+FE00 to U+FE02: the kinds of base that have standardized variants.
	switch base {
	case '0':
		return sel == 0xFE00
	case '‘', '’', '“', '”', '、', '。', '！', '，', '．', '０', '：', '；', '？':
		return true
	}
	return egyptian ||
		unicode.In(base, unicode.Han, unicode.Myanmar, unicode.Phags_Pa, unicode.Manichaean) ||
		base >= utf8.RuneSelf && unicode.Is(unicode.Sm, base) ||
		unicode.IsLetter(base) && (base >= 0x2100 && base <= 0x214F || base >= 0x1D49C && base <= 0x1D4B5) // script capitals
}
