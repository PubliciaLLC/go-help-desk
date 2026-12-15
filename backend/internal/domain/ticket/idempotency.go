package ticket

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// The Idempotency-Key of a ticket create or a reply (1.3.0). A client that sent
// one and did not hear back (a timeout, a double click, a proxy that retried,
// 500 outcome_unknown) sends it again with the same key and gets what the first
// request made, not a second one.
//
// The surface reads the key and hashes the request; the door looks the key up
// and replays or refuses; the service writes the claim as the first statement of
// the change's own transaction, so the key exists exactly when the ticket or the
// reply does.

// The doors a key belongs to. REST and MCP hash different shapes of the same
// request, so a key is not shared between them.
const (
	ScopeCreate    = "tickets.create"
	ScopeReply     = "tickets.reply"
	ScopeMCPCreate = "mcp.create_ticket"
	ScopeMCPReply  = "mcp.add_reply"
)

// MaxIdempotencyKeyLength is the longest key, in characters.
const MaxIdempotencyKeyLength = 128

// IdempotencyKeyTTL is how long a key is remembered at least. The hourly
// housekeeping removes keys older than this. A constant, not a setting.
const IdempotencyKeyTTL = 24 * time.Hour

// ErrIdempotencyKeyTaken is what a change returns when its claim found a live
// row for the key: the change rolled back, and the door reads the row to replay
// it or to refuse the request as a different one.
var ErrIdempotencyKeyTaken = errors.New("idempotency key already used")

// keyRefusal is a refusal whose words are the whole message a client reads. It is
// comparable, so errors.Is matches it, and it carries Refusal for the surfaces
// that read the words (MCP).
type keyRefusal struct{ msg string }

func (e keyRefusal) Error() string   { return e.msg }
func (e keyRefusal) Refusal() string { return e.msg }

var (
	// ErrInvalidIdempotencyKey: the key is not 1 to 128 visible ASCII characters.
	ErrInvalidIdempotencyKey error = keyRefusal{"Idempotency-Key must be 1 to 128 visible ASCII characters"}
	// ErrIdempotencyKeyReused: the key was used for another request.
	ErrIdempotencyKeyReused error = keyRefusal{"this Idempotency-Key was already used for a different request"}
)

// ValidIdempotencyKey reports whether s is a key: 1 to 128 characters, each a
// visible ASCII character (0x21 to 0x7E). The value is opaque to the server.
func ValidIdempotencyKey(s string) bool {
	if s == "" || len(s) > MaxIdempotencyKeyLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// RequestKey is the key a surface read, with the scope of its door and the hash
// of the request it came with.
type RequestKey struct {
	Scope string
	Key   string
	Hash  [32]byte
}

// NewRequestKey makes the RequestKey of a request. The hash covers the door, the
// ticket in the path (uuid.Nil for a create) and the request as the surface
// decoded it, encoded as JSON (members of a map in key order, so the order a
// client wrote them in does not count), and not the key itself.
func NewRequestKey(scope, key string, ticketID uuid.UUID, request any) (RequestKey, error) {
	b, err := json.Marshal(request)
	if err != nil {
		return RequestKey{}, fmt.Errorf("hashing the request: %w", err)
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", scope, ticketID)
	h.Write(b)
	rk := RequestKey{Scope: scope, Key: key}
	h.Sum(rk.Hash[:0])
	return rk, nil
}

// IdempotencyClaim is a RequestKey bound to the account the request acts as.
type IdempotencyClaim struct {
	UserID uuid.UUID
	RequestKey
}

// IdempotencyRecord is a stored claim, read back to replay.
type IdempotencyRecord struct {
	Hash     [32]byte
	TicketID uuid.UUID
	// ReplyID is set for the reply doors and nil for a create.
	ReplyID *uuid.UUID
}

// claim writes c as the first statement of a change's transaction. A nil claim
// is a request with no key: nothing is written.
func claim(ctx context.Context, st Store, c *IdempotencyClaim, ticketID uuid.UUID, replyID *uuid.UUID) error {
	if c == nil {
		return nil
	}
	ok, err := st.ClaimIdempotencyKey(ctx, *c, ticketID, replyID)
	if err != nil {
		return fmt.Errorf("claiming the idempotency key: %w", err)
	}
	if !ok {
		return ErrIdempotencyKeyTaken
	}
	return nil
}

// GetIdempotencyKey reads the claim of a key, for a door that replays it.
func (s *Service) GetIdempotencyKey(ctx context.Context, userID uuid.UUID, scope, key string) (IdempotencyRecord, bool, error) {
	return s.store.GetIdempotencyKey(ctx, userID, scope, key)
}

// GetReplyByID reads one reply, for a door that replays it.
func (s *Service) GetReplyByID(ctx context.Context, id uuid.UUID) (Reply, error) {
	return s.store.GetReplyByID(ctx, id)
}

// SweepExpiredIdempotencyKeys deletes the keys older than IdempotencyKeyTTL and
// reports how many.
func (s *Service) SweepExpiredIdempotencyKeys(ctx context.Context) (int64, error) {
	return s.store.DeleteExpiredIdempotencyKeys(ctx, time.Now().Add(-IdempotencyKeyTTL))
}
