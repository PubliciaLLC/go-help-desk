package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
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

func isUUID(s string) bool { _, err := uuid.Parse(s); return err == nil }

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
// b is what json.Marshal wrote, so it is a single valid value; a byte that is
// not where it should be is an error all the same. The answer is built by
// copying: structure and numbers as they stand, a string either as it stands or
// inside the marker, so a page of 7 MB costs about what its answer weighs and no
// token is allocated for the text that is left out.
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
	w := wrapper{in: b, drop: dropFromRows, keys: map[string]string{}}
	// The answer is the input with a wrapper around some strings: about its size
	// and a little over, so the buffer is not grown by doubling.
	w.out.Grow(len(b) + len(b)/8)
	if err := w.value("", 0); err != nil {
		return "", err
	}
	if w.space(); w.i != len(w.in) {
		return "", fmt.Errorf("more than one JSON value in an answer")
	}
	return w.out.String(), nil
}

type wrapper struct {
	in   []byte
	i    int
	out  strings.Builder
	drop map[string]bool
	// keys are the member names seen, each allocated once however many rows
	// repeat it.
	keys map[string]string
	rows bool // the top-level value is an array, so depth 1 objects are its rows
}

var errMalformed = errors.New("malformed JSON in an answer")

// space skips white space.
func (w *wrapper) space() {
	for w.i < len(w.in) {
		switch w.in[w.i] {
		case ' ', '\t', '\n', '\r':
			w.i++
		default:
			return
		}
	}
}

// expect skips white space and takes the byte c.
func (w *wrapper) expect(c byte) error {
	if w.space(); w.i >= len(w.in) || w.in[w.i] != c {
		return errMalformed
	}
	w.i++
	return nil
}

// more skips white space and reports whether the container goes on (it takes a
// comma) or ends (c, which it takes).
func (w *wrapper) more(c byte, first bool) (bool, error) {
	w.space()
	if w.i >= len(w.in) {
		return false, errMalformed
	}
	switch {
	case w.in[w.i] == c:
		w.i++
		return false, nil
	case first:
		return true, nil
	case w.in[w.i] == ',':
		w.i++
		return true, nil
	}
	return false, errMalformed
}

// value copies one value from the input to the output. key is the member the
// value is under ("" at the top level); an array's elements are under the key of
// the array. depth is how many containers deep the value is.
func (w *wrapper) value(key string, depth int) error {
	w.space()
	if w.i >= len(w.in) {
		return errMalformed
	}
	switch c := w.in[w.i]; c {
	case '{':
		w.i++
		w.out.WriteByte('{')
		wrote := false
		for first := true; ; first = false {
			more, err := w.more('}', first)
			if err != nil {
				return err
			}
			if !more {
				break
			}
			raw, err := w.rawString()
			if err != nil {
				return err
			}
			if err := w.expect(':'); err != nil {
				return err
			}
			name, err := w.name(raw)
			if err != nil {
				return err
			}
			if w.rows && depth == 1 && w.drop[name] {
				if err := w.skip(); err != nil {
					return err
				}
				continue
			}
			if wrote {
				w.out.WriteByte(',')
			}
			wrote = true
			w.quoted(raw, name)
			w.out.WriteByte(':')
			if err := w.value(name, depth+1); err != nil {
				return err
			}
		}
		w.out.WriteByte('}')
	case '[':
		w.i++
		w.rows = w.rows || depth == 0
		w.out.WriteByte('[')
		for first := true; ; first = false {
			more, err := w.more(']', first)
			if err != nil {
				return err
			}
			if !more {
				break
			}
			if !first {
				w.out.WriteByte(',')
			}
			if err := w.value(key, depth+1); err != nil {
				return err
			}
		}
		w.out.WriteByte(']')
	case '"':
		raw, err := w.rawString()
		if err != nil {
			return err
		}
		// Text unless the key has a rule the string passes: and the string is only
		// read as one when there is a rule to ask.
		rule := ruleFor(key)
		if rule == nil {
			w.wrap(raw, nil)
			return nil
		}
		s, err := unquote(raw)
		if err != nil {
			return err
		}
		if rule(s) {
			w.quoted(raw, s)
			return nil
		}
		w.wrap(raw, &s)
	default:
		// A number, true, false or null, as it was spelt.
		start := w.i
		for w.i < len(w.in) && isLiteral(w.in[w.i]) {
			w.i++
		}
		lit := w.in[start:w.i]
		if len(lit) == 0 || !validLiteral(lit) {
			return errMalformed
		}
		w.out.Write(lit)
	}
	return nil
}

func isLiteral(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c == '-' || c == '+' || c == '.' || c == 'E'
}

// validLiteral is true for true, false, null and a number.
func validLiteral(lit []byte) bool {
	switch string(lit) {
	case "true", "false", "null":
		return true
	}
	var n json.Number = json.Number(lit)
	_, err := n.Float64()
	return err == nil
}

// rawString takes the string at the cursor, quotes included, as it is written.
func (w *wrapper) rawString() ([]byte, error) {
	w.space()
	if w.i >= len(w.in) || w.in[w.i] != '"' {
		return nil, errMalformed
	}
	start := w.i
	for w.i++; w.i < len(w.in); w.i++ {
		switch w.in[w.i] {
		case '\\':
			w.i++
		case '"':
			w.i++
			return w.in[start:w.i], nil
		}
	}
	return nil, errMalformed
}

// skip steps over one value, leaving it out of the answer.
func (w *wrapper) skip() error {
	w.space()
	if w.i >= len(w.in) {
		return errMalformed
	}
	switch w.in[w.i] {
	case '"':
		_, err := w.rawString()
		return err
	case '{', '[':
		open := 0
		for w.i < len(w.in) {
			switch w.in[w.i] {
			case '"':
				if _, err := w.rawString(); err != nil {
					return err
				}
				continue
			case '{', '[':
				open++
			case '}', ']':
				open--
			}
			w.i++
			if open == 0 {
				return nil
			}
		}
		return errMalformed
	}
	for w.i < len(w.in) && isLiteral(w.in[w.i]) {
		w.i++
	}
	return nil
}

// plain is whether a string's bytes, between its quotes, are printable ASCII
// that json.Marshal writes as they are: then raw is the string as Marshal writes
// it, and nothing is decoded or encoded again. Anything else (an escape, markup,
// a control byte, non-ASCII) goes through Marshal, so a string is escaped as it
// always has been.
func plain(raw []byte) bool {
	for _, c := range raw[1 : len(raw)-1] {
		if c < 0x20 || c > 0x7e || c == '\\' || c == '<' || c == '>' || c == '&' || c == '"' {
			return false
		}
	}
	return true
}

// unquote is the string a raw JSON string spells. The common string has no
// escape, and is its bytes between the quotes.
func unquote(raw []byte) (string, error) {
	if plain(raw) {
		return string(raw[1 : len(raw)-1]), nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", errMalformed
	}
	return s, nil
}

// quoted writes the string s, which raw spells, as json.Marshal writes it.
func (w *wrapper) quoted(raw []byte, s string) {
	if plain(raw) {
		w.out.Write(raw)
		return
	}
	b, err := json.Marshal(s) // a string always marshals
	if err != nil {
		b = []byte(`""`)
	}
	w.out.Write(b)
}

// wrap writes the string raw spells inside the marker. s is its text when it has
// been read, or nil when it was not needed.
func (w *wrapper) wrap(raw []byte, s *string) {
	w.out.WriteString(`{"` + untrustedKey + `":`)
	switch {
	case plain(raw):
		w.out.Write(raw)
	case s != nil:
		w.quoted(raw, visible(*s))
	default:
		text, err := unquote(raw)
		if err != nil {
			text = "" // raw was a string a moment ago
		}
		w.quoted(raw, visible(text))
	}
	w.out.WriteByte('}')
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

// name is the member name raw spells, allocated once per distinct name.
func (w *wrapper) name(raw []byte) (string, error) {
	if plain(raw) {
		if n, ok := w.keys[string(raw[1:len(raw)-1])]; ok {
			return n, nil
		}
	}
	n, err := unquote(raw)
	if err != nil {
		return "", err
	}
	w.keys[n] = n
	return n, nil
}
