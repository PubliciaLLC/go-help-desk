package atrest

import "encoding/json"

// EnvelopeIn returns the envelope a stored JSON value holds. A sealed value is
// stored as a JSON string whose content is the envelope. Anything else, a legacy
// plaintext or an unset value, holds none.
func EnvelopeIn(raw []byte) (string, bool) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || !IsSealed(s) {
		return "", false
	}
	return s, true
}

// IsEmptyJSONString reports whether raw is the JSON empty string, the value an
// unset secret setting holds.
func IsEmptyJSONString(raw []byte) bool {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return false
	}
	s, ok := v.(string)
	return ok && s == ""
}
