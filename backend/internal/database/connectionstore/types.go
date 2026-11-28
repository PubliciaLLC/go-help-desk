package connectionstore

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// The types in this file are the store's rows, named and shaped to move into
// internal/domain/connection unchanged (contract 2.1 fixes Client; the rest are
// one per statement of section 3.2). They live here until WP-1b's package
// exists, because the store cannot import a package that is being written
// beside it. Once both are in, the domain package owns them and this file
// shrinks to aliases or goes.

// ErrClientExists: a client with the same metadata hash is already registered
// (a concurrent identical registration won). The caller reads it by hash.
var ErrClientExists = errors.New("client already registered")

// ErrGrantGone: a token was inserted for a connection that no longer exists
// (SQLSTATE 23503, a concurrent delete). The token endpoint answers
// invalid_grant. The failed statement aborts the transaction, so this is
// returned out of the transaction function and the transaction rolls back.
var ErrGrantGone = errors.New("connection no longer exists")

// Client is a registered app (oauth_public_clients).
type Client struct {
	ID                          uuid.UUID
	ClientID                    string
	Name                        *string
	RedirectURIs                []string
	SoftwareID, SoftwareVersion *string
	CreatedAt                   time.Time
	LastUsedAt, RedeemedAt      *time.Time
}

// NewClient is a registration to insert. MetadataHash is the deduplication key.
type NewClient struct {
	ID                          uuid.UUID
	ClientID                    string
	MetadataHash                string
	Name                        *string
	RedirectURIs                []string
	SoftwareID, SoftwareVersion *string
}

// NewRequest is a pending or error authorization request. An error request has
// ErrorCode and no CodeChallenge, Scopes or Resource; a pending one has all
// three and no ErrorCode.
type NewRequest struct {
	ID                      uuid.UUID
	HandleHash, BindingHash string
	ClientRowID             uuid.UUID
	RedirectURI             string
	RedirectSent            bool
	State, ErrorCode        *string
	CodeChallenge, Resource *string
	Scopes                  []string
	ExpiresAt               time.Time
}

// ConnectRequest is the consent page's read: a live request with the facts
// about its client the page shows.
type ConnectRequest struct {
	ID                      uuid.UUID
	ClientRowID             uuid.UUID
	PublicClientID          string
	ClientName              *string
	RedirectURIs            []string
	RedirectURI             string
	RedirectSent            bool
	State, ErrorCode        *string
	CodeChallenge, Resource *string
	Scopes                  []string
	ExpiresAt               time.Time
}

// ReturnTarget is where a denied or dismissed request sends the person back.
type ReturnTarget struct {
	RedirectURI string
	State       *string
}

// Approval turns a pending request into one holding a code.
type Approval struct {
	HandleHash, BindingHash string
	UserID, GrantID         uuid.UUID
	Scopes                  []string
	CodeHash                string
	CodeExpiresAt           time.Time
}

// LockedUser is the person an approval is for, read FOR UPDATE.
type LockedUser struct {
	ID   uuid.UUID
	Role string
}

// NewGrant is a connection to insert.
type NewGrant struct {
	ID, UserID, ClientRowID uuid.UUID
	Scopes                  []string
	Resource                string
	ExpiresAt               time.Time
}

// DeletedGrant is what a delete of connections returns, for the audit entries.
// Every field is filled: the ones a statement does not return it takes from its
// arguments.
type DeletedGrant struct {
	ID, UserID, ClientRowID uuid.UUID
	Scopes                  []string
}

// SpentCode is what spending an authorization code returns: the connection it
// belongs to and what the token request is checked against.
type SpentCode struct {
	GrantID, UserID uuid.UUID
	RedirectURI     string
	RedirectSent    bool
	CodeChallenge   string
	Resource        string
	Scopes          []string
	PublicClientID  string
	ClientRowID     uuid.UUID
}

// NewToken is an access or refresh token to insert; TokenHash is the SHA-256
// of the token, hex.
type NewToken struct {
	TokenHash string
	GrantID   uuid.UUID
	Kind      string // "access" | "refresh"
	Scopes    []string
	ExpiresAt time.Time
}

// SpentRefresh is a refresh token just spent, with the connection and owner
// facts the refresh checks need. Disabled, Deleted and ServiceAccount are
// reported, not filtered: the caller refuses.
type SpentRefresh struct {
	GrantID, UserID uuid.UUID
	Scopes          []string // the connection's
	Resource        string
	ExpiresAt       time.Time // the connection's
	Disabled        bool
	Deleted         bool
	ServiceAccount  bool
}

// PriorRefresh is a refresh token that was already spent. UsedAt decides
// between the grace window and reuse.
type PriorRefresh struct {
	GrantID uuid.UUID
	UsedAt  time.Time
}

// TokenOwner is what an access token resolves to: the connection, the token's
// scopes and the owner's current state.
type TokenOwner struct {
	GrantID        uuid.UUID
	Scopes         []string // the token's
	Resource       string
	LastUsedAt     *time.Time // the connection's
	UserID         uuid.UUID
	Role           string
	Disabled       bool
	Deleted        bool
	ServiceAccount bool
}

// GrantRow is a connection with its app. The Owner fields are filled by
// ListGrants only (the admin view).
type GrantRow struct {
	ID, UserID, ClientRowID     uuid.UUID
	Scopes                      []string
	Resource                    string // GrantWithClient only
	CreatedAt, ExpiresAt        time.Time
	LastUsedAt                  *time.Time
	ClientName                  *string
	RedirectURIs                []string
	SoftwareID, SoftwareVersion *string
	OwnerDisplayName            string
	OwnerEmail                  string
	OwnerRole                   string
}
