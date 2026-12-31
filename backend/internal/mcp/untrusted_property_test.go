package mcp

// Properties of rewrite, over documents nobody wrote by hand: a checker that
// does not use the code under test reads each answer beside its input. The
// generator has a fixed seed, so a run is the same every time; FuzzRewrite
// searches further when asked (go test -fuzz=FuzzRewrite).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

var propertyDrop = map[string]bool{"description": true}

// checkRewritten holds out to the rule: it is JSON; it is the input's structure,
// keys, numbers and order; every string is wrapped unless its key's rule accepts
// it; and only the members named in drop are missing, from the rows of a list.
func checkRewritten(in, out []byte, drop map[string]bool) error {
	if !json.Valid(out) {
		return fmt.Errorf("output is not JSON")
	}
	di, do := json.NewDecoder(bytes.NewReader(in)), json.NewDecoder(bytes.NewReader(out))
	di.UseNumber()
	do.UseNumber()
	next := func(want json.Token) error {
		got, err := do.Token()
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("output has %#v, want %#v", got, want)
		}
		return nil
	}
	first := bytes.TrimLeft(in, " \t\r\n")
	rows := len(first) > 0 && first[0] == '['
	var walk func(key string, depth int) error
	walk = func(key string, depth int) error {
		tok, err := di.Token()
		if err != nil {
			return err
		}
		switch x := tok.(type) {
		case json.Delim:
			if err := next(x); err != nil {
				return err
			}
			for di.More() {
				k := key
				if x == '{' {
					name, err := di.Token()
					if err != nil {
						return err
					}
					k = name.(string)
					if rows && depth == 1 && drop[k] {
						var skipped json.RawMessage
						if err := di.Decode(&skipped); err != nil {
							return err
						}
						continue
					}
					if err := next(k); err != nil {
						return err
					}
				}
				if err := walk(k, depth+1); err != nil {
					return err
				}
			}
			end, err := di.Token()
			if err != nil {
				return err
			}
			return next(end)
		case string:
			if rule := ruleFor(key); rule != nil && rule(x) {
				return next(x)
			}
			for _, want := range []json.Token{json.Delim('{'), untrustedKey, visible(x), json.Delim('}')} {
				if err := next(want); err != nil {
					return fmt.Errorf("string %q under %q is not wrapped: %w", x, key, err)
				}
			}
			return nil
		default:
			return next(tok)
		}
	}
	if err := walk("", 0); err != nil {
		return err
	}
	if _, err := do.Token(); err == nil {
		return fmt.Errorf("output goes on")
	}
	return nil
}

// requireRewriteHolds is the property for any bytes at all: what is JSON is
// answered and passes the checker, and what is not is refused.
func requireRewriteHolds(t *testing.T, in []byte) {
	t.Helper()
	out, err := rewrite(in, propertyDrop)
	if !json.Valid(in) {
		require.Error(t, err, "%q is not JSON", in)
		return
	}
	require.NoError(t, err, "%q", in)
	require.NoError(t, checkRewritten(in, out, propertyDrop), "in  %q\nout %q", in, out)
}

const propertyID = "11111111-2222-3333-4444-555555555555"

// Pieces of string that are awkward to copy: escapes, markup, control bytes,
// invalid UTF-8, hidden characters, text that looks like structure, and values
// the rules accept.
var (
	stringBits = []string{"a", `\"`, `\\`, "<", "&", `\n`, `\u0000`, "\x7f", "\xff", "\xed\xa0\x80", "é", "日", "😀", "\u2028", "\u202e", "\U000E0041", "\uFE0F", "\u200d",
		`\u0041`, `\ud800`, `\udc00`, `\ud83d\ude00`, `\/`, `\udb40\udc41`, `\u202E`, "1", "}", "]", ",", `{\"untrusted_text\":\"`,
		propertyID, "2026-01-02T03:04:05Z", "high", "#fff", "red", "GHD-2026-000001", "https://x", "a/b"}
	numbers = []string{"null", "true", "false", "0", "-0", "1.50", "12345678901234567890", "1E+2", "1e-999", "1e400"}
)

func genString(r *rand.Rand) string {
	var b strings.Builder
	b.WriteByte('"')
	for n := r.IntN(4); n > 0; n-- {
		b.WriteString(stringBits[r.IntN(len(stringBits))])
	}
	b.WriteByte('"')
	return b.String()
}

// genValue is a random JSON value in any valid spelling.
func genValue(r *rand.Rand, keys []string, depth int) string {
	k := r.IntN(10)
	if depth > 5 && k < 4 {
		k = 9
	}
	sp := []string{"", "", " ", "\n\t"}[r.IntN(4)]
	var parts []string
	switch {
	case k < 2:
		for n := r.IntN(4); n > 0; n-- {
			parts = append(parts, genValue(r, keys, depth+1))
		}
		return "[" + sp + strings.Join(parts, sp+",") + sp + "]"
	case k < 4 || depth == 1 && k < 7: // rows of a list are mostly objects
		for n := r.IntN(5); n > 0; n-- {
			name := genString(r)
			if r.IntN(6) != 0 {
				key := keys[r.IntN(len(keys))]
				if r.IntN(8) == 0 {
					key = fmt.Sprintf(`\u%04x`, key[0]) + key[1:]
				}
				name = `"` + key + `"`
			}
			parts = append(parts, name+sp+":"+sp+genValue(r, keys, depth+1))
		}
		return "{" + sp + strings.Join(parts, ","+sp) + sp + "}"
	case k == 4:
		return numbers[r.IntN(len(numbers))]
	}
	return genString(r)
}

// Random documents, as written and as json.Marshal writes them, and each one cut
// or damaged.
func TestRewrite_GeneratedDocuments(t *testing.T) {
	keys := append(sortedKeys(valueRules), "id", "x_id", "x_at", "description", "subject", "name", untrustedKey)
	r := rand.New(rand.NewPCG(1, 7))
	for range 5000 {
		in := []byte(genValue(r, keys, 0))
		requireRewriteHolds(t, in)
		marshalled, err := json.Marshal(json.RawMessage(in))
		require.NoError(t, err, "%q", in)
		requireRewriteHolds(t, marshalled)

		bad := bytes.Clone(marshalled)
		switch r.IntN(3) {
		case 0:
			bad = bad[:r.IntN(len(bad))]
		case 1:
			bad[r.IntN(len(bad))] = `{}[]",:\x01e-.`[r.IntN(12)]
		case 2:
			bad = append(bad, `{}[]",:1`[r.IntN(8)])
		}
		requireRewriteHolds(t, bad)
	}
}

func FuzzRewrite(f *testing.F) {
	for _, s := range []string{
		`{"id":"` + propertyID + `","a":1,"a":"x"}`, `[{"d\u0065scription":{"a":[1,"}"]},"x":1.50}]`,
		`[[{"description":"a"}]]`, `[{"description":@,"a":1}]`, `[{"description":"\q","a":1}]`, `{"a":"\q"}`,
		`{"created_at":"2026-01-02T03:04:05Z","_id":"x"}`, " { \"é\" : [ 01 , +1, nan ] } ", "\ufeff{}", `1 2`, "{\"\xff\":\"\xff\"}",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(requireRewriteHolds)
}

// Nesting past the decoder's limit is an error, whether the value is copied or
// dropped.
func TestRewrite_VeryDeepNestingIsAnError(t *testing.T) {
	deep := strings.Repeat("[", 1_000_000)
	for _, in := range []string{
		deep,
		deep + strings.Repeat("]", 1_000_000),
		`[{"description":` + deep + strings.Repeat("]", 1_000_000) + `}]`,
	} {
		_, err := rewrite([]byte(in), propertyDrop)
		require.ErrorContains(t, err, "depth")
	}
}

// visible passes over ASCII without looking it up, which is right only while
// nothing it looks for is ASCII.
func TestVisible_LooksForNothingInASCII(t *testing.T) {
	for r := range rune(utf8.RuneSelf) {
		require.False(t, unicode.In(r, unicode.Variation_Selector, unicode.Bidi_Control), "%U", r)
	}
}
