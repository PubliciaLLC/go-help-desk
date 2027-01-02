package ticket_test

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// "No single letter word searches unless part of a phrase" (owner, #1163). The
// parser is what REST's GET /tickets and MCP's list_tickets both read q with.
func TestParseListFilter_ALoneLetterIsRefused(t *testing.T) {
	for _, q := range []string{"a", "Z", " e ", "é", "ж", "a?", "-b-", "\"x\""} {
		_, err := ticket.ParseListFilter(url.Values{"q": {q}})
		var fe *ticket.FilterError
		require.ErrorAs(t, err, &fe, "q=%q", q)
		require.Equal(t, ticket.FilterInvalid, fe.Kind)
		require.Equal(t, "q must be more than a single letter", fe.Msg)
	}
	// A digit is part of a ticket number, and a letter beside anything else is
	// part of a phrase.
	for _, q := range []string{"", "7", "42", "ab", "plan b", "a b", "c 1", "e-7", "???", "का"} {
		f, err := ticket.ParseListFilter(url.Values{"q": {q}})
		require.NoError(t, err, "q=%q", q)
		require.Equal(t, q, f.Query)
	}
}
