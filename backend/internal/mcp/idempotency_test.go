package mcp

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// create_ticket and add_reply take an optional idempotency_key. The tool reads
// it, checks its form and hashes the arguments; the door does the rest, as it
// does for REST.

const malformedKeyMessage = "Idempotency-Key must be 1 to 128 visible ASCII characters"

func TestTools_IdempotencyKeyIsAnOptionalStringArgument(t *testing.T) {
	tools := registered(t)
	for _, name := range []string{"create_ticket", "add_reply"} {
		tool := tools[name]
		prop, ok := tool.InputSchema.Properties["idempotency_key"].(map[string]any)
		require.True(t, ok, "%s has the argument", name)
		require.Equal(t, "string", prop["type"], name)
		require.Contains(t, prop["description"], "24 hours", name)
		require.NotContains(t, tool.InputSchema.Required, "idempotency_key", name)
	}
	for name, tool := range tools {
		if name != "create_ticket" && name != "add_reply" {
			require.NotContains(t, tool.InputSchema.Properties, "idempotency_key", "only the two take one: %s", name)
		}
	}
}

// Without a key a repeat still files or sends again, so the tools do not claim
// to be idempotent (TestToolAnnotations pins the table; this pins why).
func TestTools_StillNoIdempotentHint(t *testing.T) {
	for _, name := range []string{"create_ticket", "add_reply"} {
		an := registered(t)[name].Annotations
		require.NotNil(t, an.IdempotentHint, name)
		require.False(t, *an.IdempotentHint, name)
	}
}

func TestCreateTicketTool_HandsTheDoorTheKeyAndTheHashOfTheArguments(t *testing.T) {
	d := &doorSpy{}
	s := &Server{doors: d}
	cat := uuid.NewString()
	args := func(key, subject string) map[string]any {
		return map[string]any{"subject": subject, "description": "d", "category_id": cat, "idempotency_key": key}
	}

	msg, isErr := handleCreate(s, args("k-1", "Printer"))
	require.False(t, isErr, msg)
	first := d.createReq.Key
	require.NotNil(t, first)
	require.Equal(t, ticket.ScopeMCPCreate, first.Scope)
	require.Equal(t, "k-1", first.Key)

	// The key is not part of the request: another key, the same arguments, the same hash.
	handleCreate(s, args("k-2", "Printer"))
	require.Equal(t, "k-2", d.createReq.Key.Key)
	require.Equal(t, first.Hash, d.createReq.Key.Hash)
	// Other arguments, another hash.
	handleCreate(s, args("k-1", "Scanner"))
	require.NotEqual(t, first.Hash, d.createReq.Key.Hash)

	// And a call with no key hands the door none.
	handleCreate(s, map[string]any{"subject": "Printer", "description": "d", "category_id": cat})
	require.Nil(t, d.createReq.Key)
	handleCreate(s, map[string]any{"subject": "Printer", "description": "d", "category_id": cat, "idempotency_key": nil})
	require.Nil(t, d.createReq.Key, "null is not given")
}

// A key that is not 1 to 128 visible ASCII characters is refused before the
// ticket is looked up or a door is called (s.tickets is nil: a missed check
// panics), in the words REST answers with.
func TestTools_MalformedIdempotencyKeyIsRefusedBeforeAnything(t *testing.T) {
	cases := []struct {
		name string
		key  any
		want string
	}{
		{"empty", "", malformedKeyMessage},
		{"129 characters", strings.Repeat("k", 129), malformedKeyMessage},
		{"a space", "two words", malformedKeyMessage},
		{"a non-ASCII letter", "café", malformedKeyMessage},
		{"a number", float64(7), "invalid idempotency_key"},
		{"a list", []any{"a"}, "invalid idempotency_key"},
	}
	for _, tc := range cases {
		for name, call := range map[string]func(*Server, map[string]any) (string, bool){"create_ticket": handleCreate, "add_reply": handleReply} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				d := &doorSpy{}
				msg, isErr := call(&Server{doors: d}, map[string]any{"idempotency_key": tc.key})
				require.True(t, isErr, msg)
				require.Equal(t, tc.want, msg)
				require.Zero(t, d.created)
			})
		}
	}
}

// A replay is the same JSON with "replayed": true, and a first answer is what it
// always was.
func TestCreateTicketTool_ReplayedIsInTheAnswerOnlyOnAReplay(t *testing.T) {
	d := &doorSpy{}
	s := &Server{doors: d}

	msg, isErr := handleCreate(s, map[string]any{"idempotency_key": "k"})
	require.False(t, isErr, msg)
	require.NotContains(t, msg, "replayed")

	d.replayed = true
	msg, isErr = handleCreate(s, map[string]any{"idempotency_key": "k"})
	require.False(t, isErr, msg)
	require.Contains(t, msg, `"replayed":true`)
	require.Contains(t, msg, `"id":{"untrusted_text":"x"}`, "the ticket's own members are still there, marked as any ticket text is")
}

func TestCreateTicketTool_ReusedKeyIsRefusedInTheWordsOfREST(t *testing.T) {
	d := &doorSpy{err: ticket.ErrIdempotencyKeyReused}
	msg, isErr := handleCreate(&Server{doors: d}, map[string]any{"idempotency_key": "k"})
	require.True(t, isErr)
	require.Equal(t, "this Idempotency-Key was already used for a different request", msg)
}
