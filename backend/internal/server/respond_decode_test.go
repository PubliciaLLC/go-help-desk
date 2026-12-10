package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// decodeTarget is what the tests decode into: a flat field, a nested struct (the
// unknown-field rule is recursive) and a declared accepted-and-ignored field.
type decodeTarget struct {
	Name  string `json:"name"`
	Inner struct {
		N int `json:"n"`
	} `json:"inner"`
	// accepted and ignored since 1.3.0: the shape a compatibility field takes.
	Legacy json.RawMessage `json:"legacy"`
}

// runDecode sends body (with contentType, unless it is "-" for none) through
// decodeJSON, or decodeOptionalJSON, and reports what the handler saw.
func runDecode(t *testing.T, optional bool, contentType, body string) (*httptest.ResponseRecorder, decodeTarget, bool) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
	if contentType != "-" {
		req.Header.Set("Content-Type", contentType)
	}
	rr := httptest.NewRecorder()
	var dst decodeTarget
	var ok bool
	if optional {
		ok = decodeOptionalJSON(rr, req, &dst)
	} else {
		ok = decodeJSON(rr, req, &dst)
	}
	return rr, dst, ok
}

// envelope reads the code and message back out of a refusal.
func envelope(t *testing.T, rr *httptest.ResponseRecorder) (code, message string) {
	t.Helper()
	require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
	var e errResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &e), rr.Body.String())
	return e.Error.Code, e.Error.Message
}

func TestDecodeJSON_Refusals(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string // "" = not checked
	}{
		{"text/plain", "text/plain", `{"name":"a"}`, 415, "unsupported_media_type", "send the body as application/json"},
		{"no Content-Type with a body", "-", `{"name":"a"}`, 415, "unsupported_media_type", ""},
		{"a form", "application/x-www-form-urlencoded", `name=a`, 415, "unsupported_media_type", ""},
		{"multipart", "multipart/form-data; boundary=x", `{"name":"a"}`, 415, "unsupported_media_type", ""},
		{"a Content-Type that is not a media type", "json", `{"name":"a"}`, 415, "unsupported_media_type", ""},
		{"a vendor +json type is not application/json", "application/vnd.x+json", `{"name":"a"}`, 415, "unsupported_media_type", ""},
		{"an unknown field", "application/json", `{"name":"a","nmae":"b"}`, 400, "unknown_field", `unknown field "nmae"`},
		{"an unknown field in a nested object", "application/json", `{"inner":{"n":1,"m":2}}`, 400, "unknown_field", `unknown field "m"`},
		{"an unknown field named with a quote", "application/json", `{"a\"b":1}`, 400, "unknown_field", `unknown field "a\"b"`},
		{"bytes after the value", "application/json", `{"name":"a"} {"name":"b"}`, 400, "bad_request", "unexpected data after the JSON body"},
		{"garbage after the value", "application/json", `{"name":"a"}x`, 400, "bad_request", "unexpected data after the JSON body"},
		{"a second value on its own line", "application/json", "{\"name\":\"a\"}\n[]", 400, "bad_request", "unexpected data after the JSON body"},
		{"malformed", "application/json", `{"name":`, 400, "bad_request", "invalid JSON"},
		{"not JSON", "application/json", `garbage`, 400, "bad_request", "invalid JSON"},
		{"the wrong type names the field", "application/json", `{"name":5}`, 400, "bad_request", `"name" must be a string`},
		{"the wrong type in a nested object names the path", "application/json", `{"inner":{"n":"x"}}`, 400, "bad_request", `"inner.n" must be a number`},
		{"an object where a string goes", "application/json", `{"name":{}}`, 400, "bad_request", `"name" must be a string`},
		{"a name too long to echo is cut at 100 characters", "application/json", `{"` + strings.Repeat("n", 300) + `":1}`, 400, "unknown_field", `unknown field "` + strings.Repeat("n", 100) + `..."`},
		{"an array for an object", "application/json", `[1]`, 400, "bad_request", "invalid JSON"},
		{"nothing at all", "application/json", ``, 400, "bad_request", "a JSON body is required"},
		{"nothing at all, no Content-Type", "-", ``, 400, "bad_request", "a JSON body is required"},
		{"only white space", "application/json", " \n\t", 400, "bad_request", "a JSON body is required"},
		// White space alone is empty, so there is nothing to name a media type for.
		{"only white space, no Content-Type", "-", "\n", 400, "bad_request", "a JSON body is required"},
		{"only white space, text/plain", "text/plain", " \r\n\t ", 400, "bad_request", "a JSON body is required"},
		{"white space and then a body, no Content-Type", "-", "\n {\"name\":\"a\"}", 415, "unsupported_media_type", ""},
		{"over 1 MiB", "application/json", `{"name":"` + strings.Repeat("a", maxJSONBody) + `"}`, 413, "request_too_large", ""},
		// The first value fits and the bytes after it are what push it over.
		{"over 1 MiB, in the part after the value", "application/json", `{}` + strings.Repeat(" ", maxJSONBody), 413, "request_too_large", ""},
		// 200,000 deep is under the cap and over what encoding/json will nest: a
		// refusal, not a stack overflow and not a 500.
		{"nested far too deep", "application/json", strings.Repeat("[", 200000) + strings.Repeat("]", 200000), 400, "bad_request", "invalid JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr, _, ok := runDecode(t, false, tc.contentType, tc.body)
			require.False(t, ok, "a refused body must stop the handler")
			require.Equal(t, tc.wantStatus, rr.Code, rr.Body.String())
			code, msg := envelope(t, rr)
			require.Equal(t, tc.wantCode, code)
			if tc.wantMessage != "" {
				require.Equal(t, tc.wantMessage, msg)
			}
		})
	}
}

func TestDecodeJSON_Accepts(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		want        string
	}{
		{"application/json", "application/json", `{"name":"a"}`, "a"},
		{"with a charset", "application/json; charset=utf-8", `{"name":"a"}`, "a"},
		{"in any case", "Application/JSON", `{"name":"a"}`, "a"},
		{"white space after the value", "application/json", "{\"name\":\"a\"}\n \n", "a"},
		{"an empty object", "application/json", `{}`, ""},
		{"a declared accepted-and-ignored field", "application/json", `{"name":"a","legacy":{"x":[1,2]}}`, "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr, dst, ok := runDecode(t, false, tc.contentType, tc.body)
			require.True(t, ok, rr.Body.String())
			require.Equal(t, http.StatusOK, rr.Code, "nothing is written on success")
			require.Empty(t, rr.Body.String())
			require.Equal(t, tc.want, dst.Name)
		})
	}
}

// The three routes that take an empty body (PATCH /tickets/{id}, POST
// /tickets/{id}/resolve, POST /guest/resend) read it as {}, and everything else
// about the body is as strict as ever.
func TestDecodeOptionalJSON(t *testing.T) {
	t.Run("an empty body is accepted and dst is untouched", func(t *testing.T) {
		for _, ct := range []string{"-", "application/json", "text/plain"} {
			rr, dst, ok := runDecode(t, true, ct, "")
			require.True(t, ok, ct)
			require.Equal(t, http.StatusOK, rr.Code)
			require.Empty(t, rr.Body.String())
			require.Equal(t, decodeTarget{}, dst)
		}
	})
	t.Run("white space alone is empty, whatever the Content-Type", func(t *testing.T) {
		for _, ct := range []string{"-", "application/json", "text/plain"} {
			rr, dst, ok := runDecode(t, true, ct, " \n\t\r")
			require.True(t, ok, ct)
			require.Empty(t, rr.Body.String())
			require.Equal(t, decodeTarget{}, dst)
		}
	})
	t.Run("a body is read", func(t *testing.T) {
		_, dst, ok := runDecode(t, true, "application/json", `{"name":"a"}`)
		require.True(t, ok)
		require.Equal(t, "a", dst.Name)
	})
	for name, tc := range map[string]struct {
		contentType, body string
		status            int
		code              string
	}{
		"text/plain with a body":  {"text/plain", `{"name":"a"}`, 415, "unsupported_media_type"},
		"no Content-Type, a body": {"-", `{"name":"a"}`, 415, "unsupported_media_type"},
		"an unknown field":        {"application/json", `{"nmae":"a"}`, 400, "unknown_field"},
		"trailing bytes":          {"application/json", `{} {}`, 400, "bad_request"},
		"malformed":               {"application/json", `{`, 400, "bad_request"},
		"over 1 MiB":              {"application/json", `{"name":"` + strings.Repeat("a", maxJSONBody) + `"}`, 413, "request_too_large"},
	} {
		t.Run(name, func(t *testing.T) {
			rr, _, ok := runDecode(t, true, tc.contentType, tc.body)
			require.False(t, ok)
			require.Equal(t, tc.status, rr.Code)
			code, _ := envelope(t, rr)
			require.Equal(t, tc.code, code)
		})
	}
}

// A route may keep its own words for a value of the wrong type (the email
// switches), and only for that: every other refusal is the decoder's.
func TestDecodeJSONOr_KeepsARoutesWordsForATypeError(t *testing.T) {
	run := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		var dst decodeTarget
		require.False(t, decodeJSONOr(rr, req, &dst, "the name must be a string"))
		return rr
	}
	code, msg := envelope(t, run(`{"name":5}`))
	require.Equal(t, "bad_request", code)
	require.Equal(t, "the name must be a string", msg)
	code, msg = envelope(t, run(`{"nmae":"a"}`))
	require.Equal(t, "unknown_field", code)
	require.Equal(t, `unknown field "nmae"`, msg)
}

// A map target takes any key, so rule 3 does not apply to it by construction
// (the settings PATCH and the custom-field values PUT decode into one).
func TestDecodeJSON_AMapTargetTakesAnyKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/x", strings.NewReader(`{"a":1,"b":{"c":2}}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	var dst map[string]json.RawMessage
	require.True(t, decodeJSON(rr, req, &dst))
	require.Len(t, dst, 2)
}
