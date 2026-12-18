package server_test

import (
	goflag "flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The parts of the parity harness that need no database: the response
// classifier, the key extractor and the golden's reader and writer. They are
// held here, beside the harness (parity_harness_test.go), so that a change to
// what a golden row says is caught by a test that names it, before any matrix
// runs.

func TestParityClassify(t *testing.T) {
	envelope := func(code string) []byte {
		return []byte(`{"error":{"code":"` + code + `","message":"words"}}` + "\n")
	}
	cases := []struct {
		name   string
		status int
		body   []byte
		want   string
		wantOK bool
	}{
		{"ok", 200, []byte(`{}`), "2xx", true},
		{"created", 201, nil, "2xx", true},
		{"no content", 204, nil, "2xx", true},
		{"redirect", 302, nil, "3xx", true},
		{"bad request carries its code", 400, envelope("bad_request"), "400:bad_request", true},
		{"unknown field", 400, envelope("unknown_field"), "400:unknown_field", true},
		{"401 carries its code (R.16: the router's unauthorized and a sign-in route's own answer differ)", 401, envelope("unauthorized"), "401:unauthorized", true},
		{"401 invalid_credentials is not unauthorized", 401, envelope("invalid_credentials"), "401:invalid_credentials", true},
		{"a 401 with no envelope cannot be classified", 401, []byte("nope"), "401:?", false},
		{"403 carries its code", 403, envelope("forbidden"), "403:forbidden", true},
		{"403 session_required", 403, envelope("session_required"), "403:session_required", true},
		{"404 not_found", 404, envelope("not_found"), "404:not_found", true},
		{"404 no_such_route is another thing", 404, envelope("no_such_route"), "404:no_such_route", true},
		{"405", 405, envelope("method_not_allowed"), "405:method_not_allowed", true},
		{"409 carries its code", 409, envelope("ticket_closed"), "409:ticket_closed", true},
		{"413 has no code in the class", 413, envelope("request_too_large"), "413", true},
		{"415 has no code in the class", 415, envelope("unsupported_media_type"), "415", true},
		{"422 carries its code", 422, envelope("unprocessable"), "422:unprocessable", true},
		{"429 has no code in the class", 429, envelope("rate_limited"), "429", true},
		{"500 is 5xx", 500, envelope("internal"), "5xx", true},
		{"503 is 5xx", 503, nil, "5xx", true},
		{"a 400 with no envelope cannot be classified", 400, []byte("nope"), "400:?", false},
		{"a 403 with an empty body cannot be classified", 403, nil, "403:?", false},
		{"a 404 whose code is empty cannot be classified", 404, envelope(""), "404:?", false},
		{"a status the contract has no class for", 418, envelope("teapot"), "418:?", false},
		{"1xx", 100, nil, "100:?", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parityClassify(tc.status, tc.body)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.wantOK, ok)
		})
	}
}

func TestParityStatusClass(t *testing.T) {
	for in, want := range map[string]string{
		"401:unauthorized": "401", "401:invalid_client": "401", "401:?": "401:?", "401": "401",
		"403:forbidden": "403:forbidden", "2xx": "2xx", "404:not_found": "404:not_found",
	} {
		require.Equal(t, want, parityStatusClass(in), in)
	}
}

func TestParityKeys(t *testing.T) {
	const id = "3f2c1b4e-5a6d-4e7f-8a9b-0c1d2e3f4a5b"
	cases := []struct {
		name        string
		contentType string
		body        string
		want        string
	}{
		{"no body", "", "", "-"},
		{"no body with a type", "application/json", "", "-"},
		{"not json", "text/plain", "hello", "bytes"},
		{"json type, not json", "application/json", "<html>", "bytes"},
		{"flat object", "application/json", `{"b":1,"a":"x"}`, "a,b"},
		{"depth two", "application/json", `{"a":{"x":1,"y":{"deep":1}},"b":2}`, "a,a.x,a.y,b"},
		{"array of objects takes the union of the elements", "application/json",
			`[{"id":1,"x":2},{"id":3,"y":4}]`, "[].id,[].x,[].y"},
		{"empty array", "application/json", `[]`, "[]"},
		{"array of scalars", "application/json", `[1,2]`, "[]"},
		{"array member of an object", "application/json", `{"rows":[{"id":1},{"name":"n"}],"n":1}`, "n,rows,rows[].id,rows[].name"},
		{"the untrusted_text wrapper is a leaf, spelt with a tilde", "application/json", `{"subject":{"untrusted_text":"x"},"id":1}`, "id,subject~"},
		{"the wrapper is a leaf in a list too", "application/json", `[{"subject":{"untrusted_text":"x"}}]`, "[].subject~"},
		{"a string that is not wrapped is the plain key: losing the wrapper is a different row", "application/json", `[{"subject":"x"}]`, "[].subject"},
		{"a list of wrapped strings", "application/json", `{"tags":[{"untrusted_text":"x"}]}`, "tags,tags[]~"},
		{"a wrapped leaf nested", "application/json", `{"reply_match":{"snippet":{"untrusted_text":"x"}}}`, "reply_match,reply_match.snippet~"},
		{"an object that only looks like the wrapper is not one", "application/json", `{"s":{"untrusted_text":"x","other":1}}`, "s,s.other,s.untrusted_text"},
		{"a key that is an id is one key whatever the id", "application/json", `{"` + id + `":{"v":1}}`, "<id>,<id>.v"},
		{"null", "application/json", `null`, "-"},
		{"a scalar", "application/json", `7`, "-"},
		{"charset is part of the type", "application/json; charset=utf-8", `{"a":1}`, "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, parityKeys(tc.contentType, []byte(tc.body)))
		})
	}
}

func TestParityGolden_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.golden")
	rows := []parityRow{
		{"POST /api/v1/tickets", "staff", "base", "2xx", "id,status"},
		{"GET /api/v1/me", "staff", "base", "2xx", "id,role"},
		{"GET /api/v1/me", "admin", "base", "2xx", "id,role"},
		{"GET /api/v1/me", "admin", "scope_on", "2xx", "id,role"},
		{"GET /api/v1/tickets#?scope=all", "req", "base", "403:forbidden", "error,error.code,error.message"},
	}
	require.NoError(t, writeParityGolden(path, rows))

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	require.Equal(t, []string{
		"GET /api/v1/me\tadmin\tbase\t2xx\tid,role",
		"GET /api/v1/me\tadmin\tscope_on\t2xx\tid,role",
		"GET /api/v1/me\tstaff\tbase\t2xx\tid,role",
		"GET /api/v1/tickets#?scope=all\treq\tbase\t403:forbidden\terror,error.code,error.message",
		"POST /api/v1/tickets\tstaff\tbase\t2xx\tid,status",
	}, lines, "sorted by route, then caller, then profile, tab-separated, one row a line")

	back, err := readParityGolden(path)
	require.NoError(t, err)
	require.Len(t, back, len(rows))
	require.Equal(t, "GET /api/v1/me", back[0].Route)
	require.Equal(t, "admin", back[0].Caller)
	require.Equal(t, "id,role", back[0].Keys)

	// The order the rows arrive in changes nothing in the file.
	rev := append([]parityRow(nil), rows...)
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	path2 := filepath.Join(dir, "y.golden")
	require.NoError(t, writeParityGolden(path2, rev))
	raw2, err := os.ReadFile(path2)
	require.NoError(t, err)
	require.Equal(t, string(raw), string(raw2))
}

func TestParityGolden_WriteIsAtomicAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.golden")
	require.NoError(t, os.WriteFile(path, []byte("OLD\n"), 0o644))

	// A row that cannot be written (a tab in a field would shift the columns)
	// is refused before the file is touched.
	err := writeParityGolden(path, []parityRow{{"GET /x", "a\tb", "base", "2xx", "-"}})
	require.Error(t, err)
	raw, rerr := os.ReadFile(path)
	require.NoError(t, rerr)
	require.Equal(t, "OLD\n", string(raw), "a refused write leaves the file as it was")

	require.NoError(t, writeParityGolden(path, []parityRow{{"GET /x", "a", "base", "2xx", "-"}}))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temp file is left beside the golden: %v", entries)
}

func TestParityGolden_ReadRefusesWhatItCannotTrust(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"too few columns": "GET /x\ta\tbase\t2xx\n",
		"too many":        "GET /x\ta\tbase\t2xx\t-\textra\n",
		"duplicate row":   "GET /x\ta\tbase\t2xx\t-\nGET /x\ta\tbase\t404:not_found\t-\n",
		"unsorted":        "POST /x\ta\tbase\t2xx\t-\nGET /x\ta\tbase\t2xx\t-\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(dir, strings.ReplaceAll(name, " ", "_"))
			require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
			_, err := readParityGolden(p)
			require.Error(t, err)
		})
	}
	_, err := readParityGolden(filepath.Join(dir, "missing"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestParityDiff(t *testing.T) {
	a := parityRow{"GET /a", "staff", "base", "2xx", "id"}
	b := parityRow{"GET /b", "staff", "base", "2xx", "id"}
	b2 := parityRow{"GET /b", "staff", "base", "404:not_found", "-"}
	c := parityRow{"GET /c", "staff", "base", "2xx", "id"}

	require.Empty(t, diffParityRows([]parityRow{a, b}, []parityRow{a, b}))

	got := diffParityRows([]parityRow{a, b}, []parityRow{a, b2, c})
	require.Len(t, got, 2, "one changed row and one new row: %v", got)
	joined := strings.Join(got, "\n")
	require.Contains(t, joined, "GET /b")
	require.Contains(t, joined, "404:not_found")
	require.Contains(t, joined, "GET /c")

	gone := diffParityRows([]parityRow{a, b}, []parityRow{a})
	require.Len(t, gone, 1)
	require.Contains(t, gone[0], "GET /b")
}

func TestParityUpdateFlagIsRegistered(t *testing.T) {
	// The procedure in CONTRIBUTING.md names this spelling. There is no
	// -parity.full: the whole cross product is what runs (R.15, the spike).
	require.NotNil(t, goflag.Lookup("update-parity"))
	require.Nil(t, goflag.Lookup("parity.full"))
}

func TestParityGolden_AFailedWriteLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	// A directory where the golden should be: the rename cannot succeed, after
	// the temporary file has been written.
	target := filepath.Join(dir, "x.golden")
	require.NoError(t, os.Mkdir(target, 0o755))
	require.Error(t, writeParityGolden(target, []parityRow{{"GET /x", "a", "base", "2xx", "-"}}))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "only the directory is there: %v", entries)
}
