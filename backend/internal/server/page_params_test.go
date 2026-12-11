package server

import (
	"encoding/json"
	"errors"
	"math"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// The HTTP test can only observe the cap indirectly — it would need more than
// 200 tickets to see it bite. This asserts it directly.
func TestPageParams(t *testing.T) {
	cases := []struct {
		name                 string
		query                string
		wantLimit, wantOffet int
	}{
		{name: "no parameters keeps the old behaviour", query: "", wantLimit: 100},
		{name: "limit is honoured", query: "?limit=25", wantLimit: 25},
		{name: "offset is honoured", query: "?limit=25&offset=50", wantLimit: 25, wantOffet: 50},
		{
			// One request must not be able to ask for the whole table.
			name: "limit is capped", query: "?limit=100000", wantLimit: 200,
		},
		{name: "limit exactly at the cap", query: "?limit=200", wantLimit: 200},
		{name: "an empty limit is an absent one", query: "?limit=", wantLimit: 100},
		{name: "an empty offset is an absent one", query: "?offset=", wantLimit: 100},
		{name: "offset zero", query: "?offset=0", wantLimit: 100},
		{name: "limit too big for an int is still just clamped", query: "?limit=99999999999999999999", wantLimit: 200},
		{name: "offset too big for an int is still just clamped", query: "?offset=99999999999999999999", wantLimit: 100, wantOffet: math.MaxInt32},
		{
			// This case asserted that 3000000000 passed through unchanged,
			// which is exactly the value that overflows the store's int32:
			// 2147483648 went negative and became a 500, and 4294967296
			// wrapped to 0 and silently returned page one. The test encoded
			// the bug instead of catching it.
			name: "offset above MaxInt32 is clamped", query: "?offset=3000000000",
			wantLimit: 100, wantOffet: math.MaxInt32,
		},
		{
			name: "the exact overflow boundary is clamped", query: "?offset=2147483648",
			wantLimit: 100, wantOffet: math.MaxInt32,
		},
		{
			name: "the value that wrapped to page one is clamped", query: "?offset=4294967296",
			wantLimit: 100, wantOffet: math.MaxInt32,
		},
		{
			name: "an offset that fits is untouched", query: "?offset=2147483647",
			wantLimit: 100, wantOffet: math.MaxInt32,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			limit, offset, err := pageParams(httptest.NewRequest("GET", "/tickets"+tc.query, nil))
			require.NoError(t, err)
			require.Equal(t, tc.wantLimit, limit)
			require.Equal(t, tc.wantOffet, offset)
			require.Positive(t, limit, "a non-positive limit returns nothing at all")
			require.GreaterOrEqual(t, offset, 0, "a negative offset is a database error")
			require.LessOrEqual(t, offset, math.MaxInt32,
				"the store casts to int32; anything larger wraps")
		})
	}
}

// GET /tickets and GET /admin/audit refuse a limit or offset that is not a whole
// number, a limit below 1 and an offset below 0. What used to be a quiet
// fall-back to the default hid a client's mistake (C-12). (MCP clamps most of
// these; that is not asserted here.)
func TestPageParams_RefusesABadLimitOrOffset(t *testing.T) {
	cases := []struct {
		query   string
		wantErr error
	}{
		{"?limit=abc", errInvalidLimit},
		{"?limit=0", errInvalidLimit},
		{"?limit=-5", errInvalidLimit},
		{"?limit=1.5", errInvalidLimit},
		{"?limit=%201", errInvalidLimit},
		{"?limit=1e2", errInvalidLimit},
		{"?limit=-99999999999999999999", errInvalidLimit},
		{"?offset=xyz", errInvalidOffset},
		{"?offset=-1", errInvalidOffset},
		{"?offset=1.5", errInvalidOffset},
		{"?offset=-99999999999999999999", errInvalidOffset},
		// The first mistake named is the limit's.
		{"?limit=abc&offset=xyz", errInvalidLimit},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			_, _, err := pageParams(httptest.NewRequest("GET", "/tickets"+tc.query, nil))
			require.ErrorIs(t, err, tc.wantErr)
		})
	}

	t.Run("the refusal is the 400 with its own code", func(t *testing.T) {
		for err, code := range map[error]string{errInvalidLimit: "invalid_limit", errInvalidOffset: "invalid_offset"} {
			rr := httptest.NewRecorder()
			require.True(t, refusePaging(rr, err))
			require.Equal(t, 400, rr.Code)
			var e errResponse
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &e))
			require.Equal(t, code, e.Error.Code)
			require.Equal(t, err.Error(), e.Error.Message)
		}
		require.Equal(t, "limit must be a whole number from 1", errInvalidLimit.Error())
		rr := httptest.NewRecorder()
		require.False(t, refusePaging(rr, nil))
		require.False(t, refusePaging(rr, errors.New("something else")))
		require.Zero(t, rr.Body.Len(), "an error that is not a paging one is left to the caller")
	})
}

// TestPageValues_IntegerBoundaries pins the limit and offset at the edges of
// int32 and int64, for both surfaces (REST: 100 and 200; MCP: 20 and 100). The
// clamps may be written in any shape, but these results must not move.
func TestPageValues_IntegerBoundaries(t *testing.T) {
	type bound struct {
		name                string
		query               string
		limitREST, limitMCP int
		wantOffset          int
	}
	cases := []bound{
		{name: "no parameters", query: "", limitREST: 100, limitMCP: 20},
		{name: "limit 200", query: "limit=200", limitREST: 200, limitMCP: 100},
		{name: "limit 101", query: "limit=101", limitREST: 101, limitMCP: 100},
		{name: "limit MaxInt32", query: "limit=2147483647", limitREST: 200, limitMCP: 100},
		{name: "limit 2^31", query: "limit=2147483648", limitREST: 200, limitMCP: 100},
		{name: "limit 2^32", query: "limit=4294967296", limitREST: 200, limitMCP: 100},
		{name: "limit MaxInt64", query: "limit=9223372036854775807", limitREST: 200, limitMCP: 100},
		{name: "limit 23 digits", query: "limit=12345678901234567890123", limitREST: 200, limitMCP: 100},
		{name: "offset below MaxInt32", query: "offset=2147483646", limitREST: 100, limitMCP: 20, wantOffset: 2147483646},
		{name: "offset MaxInt32", query: "offset=2147483647", limitREST: 100, limitMCP: 20, wantOffset: math.MaxInt32},
		{name: "offset 2^31", query: "offset=2147483648", limitREST: 100, limitMCP: 20, wantOffset: math.MaxInt32},
		{name: "offset 2^32", query: "offset=4294967296", limitREST: 100, limitMCP: 20, wantOffset: math.MaxInt32},
		{name: "offset MaxInt64", query: "offset=9223372036854775807", limitREST: 100, limitMCP: 20, wantOffset: math.MaxInt32},
		{name: "offset 23 digits", query: "offset=12345678901234567890123", limitREST: 100, limitMCP: 20, wantOffset: math.MaxInt32},
	}
	for _, surface := range []struct {
		name          string
		def, maxLimit int
		limit         func(bound) int
	}{
		{"REST", restPageDefault, restPageMax, func(b bound) int { return b.limitREST }},
		{"MCP", mcpPageDefault, mcpPageMax, func(b bound) int { return b.limitMCP }},
	} {
		for _, tc := range cases {
			t.Run(surface.name+"/"+tc.name, func(t *testing.T) {
				q, err := url.ParseQuery(tc.query)
				require.NoError(t, err)
				limit, offset, err := pageValues(q, surface.def, surface.maxLimit)
				require.NoError(t, err)
				require.Equal(t, surface.limit(tc), limit)
				require.Equal(t, tc.wantOffset, offset)
				require.Positive(t, limit)
				require.GreaterOrEqual(t, offset, 0)
				require.LessOrEqual(t, offset, math.MaxInt32)
			})
		}
	}
}
