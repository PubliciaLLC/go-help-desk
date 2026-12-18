package server_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// unwrapUntrusted is an answer's text with every {"untrusted_text": s} put back as
// s, so a test can read an answer into the types it had before its text was
// marked. Members keep their order. A copy of it is in internal/mcp (package mcp): the two callers are in two packages, and the unwrapping is not production code. The tests that are about the marking read the raw text.
func unwrapUntrusted(t *testing.T, text string) string {
	t.Helper()
	out, err := unwrapRaw(json.RawMessage(text))
	require.NoError(t, err, text)
	return string(out)
}

func unwrapRaw(raw json.RawMessage) (json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return raw, nil
	}
	switch raw[0] {
	case '{':
		dec := json.NewDecoder(bytes.NewReader(raw))
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		var keys []string
		var vals []json.RawMessage
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			var v json.RawMessage
			if err := dec.Decode(&v); err != nil {
				return nil, err
			}
			keys = append(keys, k.(string))
			vals = append(vals, v)
		}
		if len(keys) == 1 && keys[0] == "untrusted_text" && len(vals[0]) > 0 && vals[0][0] == '"' {
			return vals[0], nil
		}
		var out bytes.Buffer
		out.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				out.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			out.Write(kb)
			out.WriteByte(':')
			v, err := unwrapRaw(vals[i])
			if err != nil {
				return nil, err
			}
			out.Write(v)
		}
		out.WriteByte('}')
		return out.Bytes(), nil
	case '[':
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err != nil {
			return nil, err
		}
		var out bytes.Buffer
		out.WriteByte('[')
		for i, e := range elems {
			if i > 0 {
				out.WriteByte(',')
			}
			v, err := unwrapRaw(e)
			if err != nil {
				return nil, err
			}
			out.Write(v)
		}
		out.WriteByte(']')
		return out.Bytes(), nil
	}
	return raw, nil
}

// isJSON is whether text is one JSON value (a tool's answer, as against a
// refusal's sentence).
func isJSON(text string) bool { return json.Valid([]byte(text)) }
