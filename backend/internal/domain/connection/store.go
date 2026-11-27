package connection

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Errors the Store returns, and the Service passes on or turns into its own.
var (
	// ErrNotFound: the statement matched no row. Every "read one" and
	// "delete one" below says it this way, never with a zero value.
	ErrNotFound = errors.New("not found")
	// ErrClientExists: InsertPublicClientUnderCap hit the unique index on
	// metadata_hash, so an identical registration won a race.
	ErrClientExists = errors.New("client already registered")
	// ErrGrantGone: InsertToken violated the foreign key to oauth_grants
	// (SQLSTATE 23503): the connection was deleted under the transaction.
	ErrGrantGone = errors.New("connection no longer exists")
)

// Client is an app that registered itself (an oauth_public_clients row). It is
// public: it has an id and no secret.
type Client struct {
	ID              uuid.UUID
	ClientID        string // "ghd_pc_" + 32 hex, what the app knows
	Name            *string
	RedirectURIs    []string
	SoftwareID      *string
	SoftwareVersion *string
	CreatedAt       time.Time
	LastUsedAt      *time.Time
	RedeemedAt      *time.Time
}

// Redirect is where this client sends the browser, from its first registered
// URI. It is what an audit entry or a list shows; the address a particular
// request used is on the Request. A URI that no longer parses gives the zero
// Redirect.
func (c Client) Redirect() Redirect {
	if len(c.RedirectURIs) == 0 {
		return Redirect{}
	}
	r, err := ParseRedirect(c.RedirectURIs[0], "")
	if err != nil {
		return Redirect{}
	}
	return r
}

// Request is a pending or an error authorization request (an
// oauth_authorization_requests row with no user yet).
type Request struct {
	ID            uuid.UUID
	Client        Client // ID, ClientID, Name and RedirectURIs are filled
	RedirectURI   string
	State         *string
	RedirectSent  bool // the authorization request named redirect_uri
	CodeChallenge string
	Scopes        []string
	Resource      string
	ErrorCode     *string // set: an error request
	ExpiresAt     time.Time
}

// Grant is one connection: one person's approval of one app on one occasion.
type Grant struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	Client     Client
	Scopes     []string
	Resource   string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt *time.Time
}

// Owner is who a connection belongs to, for the administrator's list.
type Owner struct {
	ID          uuid.UUID
	DisplayName string
	Email       string
	Role        user.Role
}

// GrantWithOwner is a Grant and its owner (ListAll).
type GrantWithOwner struct {
	Grant
	Owner Owner
}

// TokenPair is what the token endpoint hands out. ExpiresIn is the access
// token's seconds remaining, at most an hour.
type TokenPair struct {
	Access, Refresh string
	Scopes          []string
	ExpiresIn       int
}

// Outcome is what a token-endpoint transaction decided. The store COMMITS for
// every outcome; only a store fault rolls back.
type Outcome int

const (
	Issued   Outcome = iota + 1
	Refused          // invalid_grant; nothing else changed except a code or refresh spend
	Replayed         // invalid_grant; the connection was deleted (code_replayed, refresh_reused)
	InGrace          // invalid_grant; nothing changed
)

// TokenKind is the kind column of oauth_tokens.
type TokenKind string

const (
	KindAccess  TokenKind = "access"
	KindRefresh TokenKind = "refresh"
)

// Values the Service writes. IDs are made by the Service, so a test can see
// them; every hash is the SHA-256 (hex) of the secret and no secret is ever
// passed to the store.

// NewClient is a client to insert.
type NewClient struct {
	ID              uuid.UUID
	ClientID        string
	MetadataHash    string
	Name            *string
	RedirectURIs    []string
	SoftwareID      *string
	SoftwareVersion *string
}

// NewRequest is a pending or an error request to insert. For an error request
// ErrorCode is set and CodeChallenge, Scopes and Resource are nil.
type NewRequest struct {
	ID            uuid.UUID
	HandleHash    string
	BindingHash   string
	ClientRowID   uuid.UUID
	RedirectURI   string
	RedirectSent  bool
	State         *string
	ErrorCode     *string
	CodeChallenge *string
	Scopes        []string
	Resource      *string
	ExpiresAt     time.Time
}

// NewGrant is a connection to insert.
type NewGrant struct {
	ID, UserID, ClientRowID uuid.UUID
	Scopes                  []string
	Resource                string
	ExpiresAt               time.Time
}

// NewToken is an access or refresh token to insert.
type NewToken struct {
	Hash      string
	GrantID   uuid.UUID
	Kind      TokenKind
	Scopes    []string
	ExpiresAt time.Time
}

// Approval is what ApproveAuthorizationRequest writes on the request row.
type Approval struct {
	HandleHash, BindingHash string
	UserID, GrantID         uuid.UUID
	Scopes                  []string
	CodeHash                string
	CodeExpiresAt           time.Time
}

// Values the Store returns.

// DeniedRequest is what DeleteConnectRequest returns: where the refusal goes.
type DeniedRequest struct {
	RedirectURI string
	State       *string
}

// DeletedGrant is a connection a DELETE removed. A statement fills only the
// columns its RETURNING lists; the rest stay zero.
type DeletedGrant struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	ClientRowID uuid.UUID
	Scopes      []string
}

// SpentCode is what SpendAuthorizationCode returns for the code it just spent.
type SpentCode struct {
	GrantID        uuid.UUID
	UserID         uuid.UUID
	RedirectURI    string
	RedirectSent   bool
	CodeChallenge  string
	Resource       string
	Scopes         []string
	PublicClientID string // the client's "ghd_pc_..." id
	ClientRowID    uuid.UUID
}

// SpentRefresh is what SpendRefreshToken returns for the token it just spent,
// with the connection's expiry and its owner's state.
type SpentRefresh struct {
	GrantID        uuid.UUID
	UserID         uuid.UUID
	Scopes         []string
	Resource       string
	ExpiresAt      time.Time // the connection's
	Disabled       bool
	DeletedAt      *time.Time
	ServiceAccount bool
}

// TokenInfo is what LookupConnectionToken returns for a live access token.
type TokenInfo struct {
	GrantID        uuid.UUID
	Scopes         []string
	Resource       string
	LastUsedAt     *time.Time
	UserID         uuid.UUID
	Role           user.Role
	Disabled       bool
	DeletedAt      *time.Time
	ServiceAccount bool
}

// Store is what the Service needs from storage: one method per statement of
// queries/oauth_connections.sql (the contract's 3.2), named for it. A method
// that reads or deletes one row returns ErrNotFound when there is none.
//
// "Now" in a statement is the database's. The Service computes only the
// instants it writes (expiries); whether a row is live is the statement's call.
type Store interface {
	// GetPublicClientByMetadataHash and GetPublicClientByClientID return
	// ErrNotFound for no row.
	GetPublicClientByMetadataHash(ctx context.Context, hash string) (Client, error)
	GetPublicClientByClientID(ctx context.Context, clientID string) (Client, error)
	// InsertPublicClientUnderCap reports whether a row was written: false when
	// maxUnused never-used clients exist. A unique violation on metadata_hash
	// is ErrClientExists (a concurrent identical registration won).
	InsertPublicClientUnderCap(ctx context.Context, c NewClient, maxUnused int) (bool, error)
	MarkClientUsed(ctx context.Context, clientRowID uuid.UUID) error
	MarkClientRedeemed(ctx context.Context, clientRowID uuid.UUID) error

	// InsertAuthorizationRequestUnderCaps reports whether a row was written:
	// false when the client holds maxPerClient live requests or maxTotal are
	// live in all. It is the one statement for pending and error requests.
	InsertAuthorizationRequestUnderCaps(ctx context.Context, r NewRequest, maxPerClient, maxTotal int) (bool, error)
	// GetConnectRequest returns a live request (pending or error) by handle
	// and binding hash, with its client's id, name and redirect URIs.
	GetConnectRequest(ctx context.Context, handleHash, bindingHash string) (Request, error)
	// RequestHandleExists: a live, unapproved request has this handle hash,
	// whatever its binding.
	RequestHandleExists(ctx context.Context, handleHash string) (bool, error)
	// ClientFirstSeen: no connection of any person holds this client.
	ClientFirstSeen(ctx context.Context, clientRowID uuid.UUID) (bool, error)
	CountGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) (int64, error)

	// LockUserForGrant is the first statement of the approval transaction. It
	// returns the person's role, or ErrNotFound when they are deleted,
	// disabled or a service account.
	LockUserForGrant(ctx context.Context, userID uuid.UUID) (user.Role, error)
	// DeleteGrantsForUserClient returns ID and Scopes of what it deleted.
	DeleteGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) ([]DeletedGrant, error)
	// InsertGrantUnderCap reports whether a row was written: false when the
	// person holds maxGrants connections.
	InsertGrantUnderCap(ctx context.Context, g NewGrant, maxGrants int) (bool, error)
	// ApproveAuthorizationRequest reports whether the request was live,
	// unapproved, not an error request and matched handle and binding.
	ApproveAuthorizationRequest(ctx context.Context, a Approval) (bool, error)
	// DeleteConnectRequest deletes an unapproved request (deny, dismissing an
	// error request) and returns what the redirect needs.
	DeleteConnectRequest(ctx context.Context, handleHash, bindingHash string) (DeniedRequest, error)

	// SpendAuthorizationCode marks an unused, unexpired code used and returns
	// what the exchange checks; ErrNotFound when it cannot.
	SpendAuthorizationCode(ctx context.Context, codeHash string) (SpentCode, error)
	// ReplayedCodeGrant returns the connection a spent code produced;
	// ErrNotFound when the code was never spent or its connection is gone.
	ReplayedCodeGrant(ctx context.Context, codeHash string) (uuid.UUID, error)
	// InsertToken returns ErrGrantGone for SQLSTATE 23503.
	InsertToken(ctx context.Context, t NewToken) error
	// SpendRefreshToken marks an unused, unexpired refresh token of a live
	// connection of this client used. ErrNotFound when it cannot.
	SpendRefreshToken(ctx context.Context, tokenHash, publicClientID string) (SpentRefresh, error)
	// SpentRefreshToken finds a refresh token that was already spent: its
	// connection and when. ErrNotFound for a token never spent or unknown.
	SpentRefreshToken(ctx context.Context, tokenHash string) (grantID uuid.UUID, usedAt time.Time, err error)
	// LookupConnectionToken returns a live access token of a live connection
	// with its owner's state; ErrNotFound otherwise.
	LookupConnectionToken(ctx context.Context, tokenHash string) (TokenInfo, error)
	TouchGrant(ctx context.Context, grantID uuid.UUID) error
	// GrantByTokenAndClient finds the connection a token of either kind
	// belongs to, when it is this client's; ErrNotFound otherwise.
	GrantByTokenAndClient(ctx context.Context, tokenHash, publicClientID string) (uuid.UUID, error)

	GetGrantWithClient(ctx context.Context, grantID uuid.UUID) (Grant, error)
	// DeleteGrant fills ID, UserID, ClientRowID and Scopes.
	DeleteGrant(ctx context.Context, grantID uuid.UUID) (DeletedGrant, error)
	// DeleteGrantForUser fills ID, ClientRowID and Scopes (the owner is the
	// argument). ErrNotFound for someone else's connection.
	DeleteGrantForUser(ctx context.Context, grantID, userID uuid.UUID) (DeletedGrant, error)
	// DeleteGrantsForUser fills ID, ClientRowID and Scopes.
	DeleteGrantsForUser(ctx context.Context, userID uuid.UUID) ([]DeletedGrant, error)
	// DeleteGrantsForClient fills ID, UserID and Scopes.
	DeleteGrantsForClient(ctx context.Context, clientRowID uuid.UUID) ([]DeletedGrant, error)
	DeleteAllGrants(ctx context.Context) (int64, error)
	ListGrantsForUser(ctx context.Context, userID uuid.UUID) ([]Grant, error)
	// ListGrants is the administrator's list: clientRowID nil lists all. It
	// returns the page and the total.
	ListGrants(ctx context.Context, clientRowID *uuid.UUID, limit, offset int) ([]GrantWithOwner, int, error)

	CleanupAuthorizationRequests(ctx context.Context) (int64, error)
	CleanupTokens(ctx context.Context) (int64, error)
	CleanupGrants(ctx context.Context) (int64, error)
	CleanupPublicClients(ctx context.Context) (int64, error)
}

// Atomic runs fn against a Store and an audit.Store bound to one transaction,
// committing when fn returns nil and rolling back otherwise. Both are handed
// out because an audit entry committed apart from the change it describes is
// not an audit trail. A token-endpoint operation returns nil from fn for every
// Outcome, so a spend commits; only an error rolls back.
type Atomic interface {
	InTx(ctx context.Context, fn func(Store, audit.Store) error) error
}

// scopeText is how an audit entry spells scopes: one string, because the audit
// view drops arrays.
func scopeText(scopes []string) string { return strings.Join(scopes, ",") }
