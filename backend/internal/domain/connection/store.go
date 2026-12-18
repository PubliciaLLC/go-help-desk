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

// Errors of the Store and the Service. A "no such row" is a false result of a
// Store method, never an error; ErrNotFound is the Service's own.
var (
	// ErrNotFound: the connection or token the Service was asked about is not
	// there, or is not the caller's to see.
	ErrNotFound = errors.New("not found")
	// ErrClientExists: InsertClient hit the unique index on metadata_hash, so an
	// identical registration won a race.
	ErrClientExists = errors.New("client already registered")
	// ErrGrantGone: InsertToken violated the foreign key to oauth_grants
	// (SQLSTATE 23503): the connection was deleted under the transaction. The
	// failed statement aborts it, so it is returned out of the InTx function.
	ErrGrantGone = errors.New("connection no longer exists")
	// ErrClientGone: InsertRequest violated the foreign key to
	// oauth_public_clients (SQLSTATE 23503): the client was deleted by the cleanup
	// or evicted for room between the Service reading it and the insert.
	ErrClientGone = errors.New("client no longer exists")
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
	ID       uuid.UUID
	UserID   uuid.UUID
	Client   Client
	Scopes   []string
	Resource string
	// RedirectURI is where this connection's code was sent: the address it
	// was approved for, which need not be the app's first registered one.
	RedirectURI string
	CreatedAt   time.Time
	ExpiresAt   time.Time
	LastUsedAt  *time.Time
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

// The row types below are what the Store reads and writes, one set per
// statement of queries/oauth_connections.sql. Every hash is the SHA-256 (hex) of a secret;
// no secret is ever passed to the store. Roles are strings, as the column is.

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
// three and no ErrorCode. TTL is how long it lives, counted by the database's
// clock: no expiry is ever an instant the Service computed.
type NewRequest struct {
	ID                      uuid.UUID
	HandleHash, BindingHash string
	ClientRowID             uuid.UUID
	OriginKey               string // who asked: the limiter's key; what the pending caps count by
	RedirectURI             string
	RedirectSent            bool
	State, ErrorCode        *string
	CodeChallenge, Resource *string
	Scopes                  []string
	TTL                     time.Duration
}

// RequestCaps bound the live authorization requests (error requests too): per
// origin and client, per origin, and in all.
type RequestCaps struct {
	PerOriginClient, PerOrigin, Total int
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
	CodeTTL                 time.Duration
}

// LockedUser is the person an approval is for, read FOR UPDATE.
type LockedUser struct {
	ID   uuid.UUID
	Role string
}

// NewGrant is a connection to insert. RedirectURI is the request's, the one
// the code is sent to.
type NewGrant struct {
	ID, UserID, ClientRowID uuid.UUID
	Scopes                  []string
	Resource                string
	RedirectURI             string
	TTL                     time.Duration
}

// DeletedGrant is what a delete of connections returns, for the audit entries.
// Every field is filled.
type DeletedGrant struct {
	ID, UserID, ClientRowID uuid.UUID
	Scopes                  []string
	RedirectURI             string
}

// SpentCode is what spending an authorization code returns: the connection it
// belongs to and what the token request is checked against. Disabled, Deleted
// and ServiceAccount are the owner's state, reported and not filtered: the
// Service refuses.
type SpentCode struct {
	GrantID, UserID uuid.UUID
	RedirectURI     string
	RedirectSent    bool
	CodeChallenge   string
	Resource        string
	Scopes          []string
	PublicClientID  string
	ClientRowID     uuid.UUID
	Disabled        bool
	Deleted         bool
	ServiceAccount  bool
}

// NewToken is an access or refresh token to insert; TokenHash is the SHA-256
// of the token, hex. It lives TTL, or until its connection ends if that is
// sooner: the statement caps it, by the database's clock.
type NewToken struct {
	TokenHash string
	GrantID   uuid.UUID
	Kind      string // "access" | "refresh"
	Scopes    []string
	TTL       time.Duration
}

// SpentRefresh is a refresh token just spent, with the connection and owner
// facts the refresh checks need. Disabled, Deleted and ServiceAccount are
// reported, not filtered: the Service refuses.
type SpentRefresh struct {
	GrantID, UserID uuid.UUID
	Scopes          []string // the connection's
	Resource        string
	Disabled        bool
	Deleted         bool
	ServiceAccount  bool
}

// PriorRefresh is a refresh token that was already spent. InGrace is the
// database's answer to "was it spent within the grace window": the spend and the
// comparison use the one clock, so a Service whose own clock is wrong cannot
// widen the window or revoke a legitimate parallel refresh.
type PriorRefresh struct {
	GrantID uuid.UUID
	InGrace bool
}

// TokenOwner is what an access token resolves to: the connection, the token's
// scopes and the owner's current state, unfiltered.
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
// ListGrants only (the admin view); Resource by GrantWithClient only.
type GrantRow struct {
	ID, UserID, ClientRowID     uuid.UUID
	Scopes                      []string
	Resource                    string
	RedirectURI                 string
	CreatedAt, ExpiresAt        time.Time
	LastUsedAt                  *time.Time
	ClientName                  *string
	RedirectURIs                []string
	SoftwareID, SoftwareVersion *string
	OwnerDisplayName            string
	OwnerEmail                  string
	OwnerRole                   string
}

// Store is what the Service needs from storage: one method per statement of
// queries/oauth_connections.sql. A bool result false means
// "no such row" (or, for the Insert methods, "a cap was reached"); it is never
// an error. "Now" in a statement is the database's: the Service passes
// lifetimes, never instants, and whether a row is live, or a spent refresh token
// is still in its grace, is the statement's call. The Service's own clock only
// stamps audit entries.
type Store interface {
	// Clients.
	ClientByMetadataHash(ctx context.Context, hash string) (Client, bool, error)
	ClientByClientID(ctx context.Context, clientID string) (Client, bool, error)
	// InsertClient makes room first: it deletes the oldest never-used clients
	// (never approved, no connection, no live request) until fewer than maxUnused
	// remain, so the cap bounds rows and never refuses a registration. A unique
	// violation on metadata_hash is ErrClientExists. It aborts a transaction, so
	// the Service calls it outside one.
	InsertClient(ctx context.Context, c NewClient, maxUnused int) error
	MarkClientUsed(ctx context.Context, clientRowID uuid.UUID) error
	ClientFirstSeen(ctx context.Context, clientRowID uuid.UUID) (bool, error)

	// Authorization requests.
	// InsertRequest reports false when a cap is reached. It is the one statement
	// for pending and error requests. A client deleted under it (cleanup, or an
	// eviction) is ErrClientGone.
	InsertRequest(ctx context.Context, r NewRequest, caps RequestCaps) (bool, error)
	// ConnectRequest returns a live, unapproved request (pending or error) by
	// handle and binding hash.
	ConnectRequest(ctx context.Context, handleHash, bindingHash string) (ConnectRequest, bool, error)
	// RequestHandleExists: a live, unapproved request has this handle hash,
	// whatever its binding.
	RequestHandleExists(ctx context.Context, handleHash string) (bool, error)
	// DeleteConnectRequest deletes an unapproved pending request (deny; never
	// an error request) and returns what the redirect needs.
	DeleteConnectRequest(ctx context.Context, handleHash, bindingHash string) (ReturnTarget, bool, error)
	// ApproveRequest reports whether the request was live, unapproved, not an
	// error request and matched handle and binding.
	ApproveRequest(ctx context.Context, a Approval) (bool, error)

	// The approval transaction.
	// LockUser is its first statement. False: no such person, or disabled,
	// deleted or a service account.
	LockUser(ctx context.Context, userID uuid.UUID) (LockedUser, bool, error)
	// SessionLive: the session sessionID exists, is unexpired and is userID's.
	SessionLive(ctx context.Context, sessionID string, userID uuid.UUID) (bool, error)
	CountGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) (int, error)
	DeleteGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) ([]DeletedGrant, error)
	// InsertGrant reports false when the person holds maxGrants connections.
	InsertGrant(ctx context.Context, g NewGrant, maxGrants int) (bool, error)

	// Tokens.
	// SpendCode marks an unused, unexpired code of a live connection used.
	SpendCode(ctx context.Context, codeHash string) (SpentCode, bool, error)
	// ReplayedCodeGrant returns the connection a spent code produced; false
	// when the code was never spent or its connection is gone.
	ReplayedCodeGrant(ctx context.Context, codeHash string) (uuid.UUID, bool, error)
	// InsertToken returns the seconds the token has left (the response's
	// expires_in), and ErrGrantGone for SQLSTATE 23503. That aborts the
	// transaction, so the Service returns it out of the InTx function.
	InsertToken(ctx context.Context, t NewToken) (expiresIn int, err error)
	// SpendRefresh marks an unused, unexpired refresh token of a live
	// connection of this client used. The owner's state comes back unfiltered.
	SpendRefresh(ctx context.Context, tokenHash, publicClientID string) (SpentRefresh, bool, error)
	// SpentRefresh finds a refresh token that was already spent and says whether
	// that was within grace of now.
	SpentRefresh(ctx context.Context, tokenHash string, grace time.Duration) (PriorRefresh, bool, error)
	// LookupToken returns a live access token of a live connection with its
	// owner's state, unfiltered.
	LookupToken(ctx context.Context, tokenHash string) (TokenOwner, bool, error)
	TouchGrant(ctx context.Context, grantID uuid.UUID) error
	// GrantByTokenAndClient finds the connection a token of either kind
	// belongs to, when it is this client's.
	GrantByTokenAndClient(ctx context.Context, tokenHash, publicClientID string) (uuid.UUID, bool, error)

	// Connections.
	GrantWithClient(ctx context.Context, grantID uuid.UUID) (GrantRow, bool, error)
	ListGrantsForUser(ctx context.Context, userID uuid.UUID) ([]GrantRow, error)
	// ListGrants is the administrator's list: clientRowID nil lists all. It
	// returns the page and the total (0 for a page past the end).
	ListGrants(ctx context.Context, clientRowID *uuid.UUID, limit, offset int) ([]GrantRow, int, error)
	DeleteGrant(ctx context.Context, grantID uuid.UUID) (DeletedGrant, bool, error)
	// DeleteGrantForUser is false for somebody else's connection.
	DeleteGrantForUser(ctx context.Context, grantID, userID uuid.UUID) (DeletedGrant, bool, error)
	// DeleteGrantsForUser deletes every connection of the person and their
	// approvals, spent or not. It takes the account's row first (the lock an approval
	// takes), so it must run inside Atomic.InTx: an approval in flight is then
	// either waited for and deleted, or comes after and is the person's own.
	DeleteGrantsForUser(ctx context.Context, userID uuid.UUID) ([]DeletedGrant, error)
	// EndSessions ends every session of the person: it adds one to the
	// account's security epoch (so a session minted afterwards from an older
	// one is dead too) and deletes the rows. With from set, only while the
	// account's epoch is still *from; ok false when it is not (or there is no
	// such account), and nothing changes. Returns the new epoch.
	EndSessions(ctx context.Context, userID uuid.UUID, from *int64) (epoch int64, ok bool, err error)
	// LockAccountsForConnectionEnd takes every account's row, the lock an
	// approval takes, and must run first in the transaction of an org-wide
	// delete (DeleteGrantsForClient, DeleteAllGrants), before any read that
	// decides what to delete: an approval in flight on any account is then
	// waited for, and its connection is deleted with the rest.
	LockAccountsForConnectionEnd(ctx context.Context) error
	DeleteGrantsForClient(ctx context.Context, clientRowID uuid.UUID) ([]DeletedGrant, error)
	DeleteAllGrants(ctx context.Context) (int64, error)

	// Cleanup.
	CleanupRequests(ctx context.Context) (int64, error)
	CleanupTokens(ctx context.Context) (int64, error)
	CleanupGrants(ctx context.Context) (int64, error)
	CleanupClients(ctx context.Context) (int64, error)
}

// Atomic runs fn against a Store and an audit.Store bound to one transaction,
// committing when fn returns nil and rolling back otherwise. Both are handed
// out because an audit entry committed apart from the change it describes is
// not an audit trail. A token-endpoint operation returns nil from fn for every
// Outcome, so a spend commits; only an error rolls back. fn may run again after
// a rolled-back attempt (a deadlock), so it keeps nothing from one.
type Atomic interface {
	InTx(ctx context.Context, fn func(Store, audit.Store) error) error
}

// scopeText is how an audit entry spells scopes: one string, because the audit
// view drops arrays.
func scopeText(scopes []string) string { return strings.Join(scopes, ",") }

// redirectOf is a stored redirect URI as the lists and the audit entries show
// it. A URI that no longer parses gives the zero Redirect.
func redirectOf(raw string) Redirect {
	r, err := ParseRedirect(raw, "")
	if err != nil {
		return Redirect{}
	}
	return r
}

// Redirect is where this connection returns: its own address, the one it was
// approved for.
func (g Grant) Redirect() Redirect { return redirectOf(g.RedirectURI) }

func clientOf(row GrantRow) Client {
	return Client{ID: row.ClientRowID, Name: row.ClientName, RedirectURIs: row.RedirectURIs, SoftwareID: row.SoftwareID, SoftwareVersion: row.SoftwareVersion}
}

func grantOf(r GrantRow) Grant {
	return Grant{
		ID: r.ID, UserID: r.UserID, Client: clientOf(r), Scopes: r.Scopes, Resource: r.Resource,
		RedirectURI: r.RedirectURI, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt,
	}
}

func requestOf(r ConnectRequest) Request {
	out := Request{
		ID:          r.ID,
		Client:      Client{ID: r.ClientRowID, ClientID: r.PublicClientID, Name: r.ClientName, RedirectURIs: r.RedirectURIs},
		RedirectURI: r.RedirectURI, State: r.State, RedirectSent: r.RedirectSent,
		Scopes: r.Scopes, ErrorCode: r.ErrorCode, ExpiresAt: r.ExpiresAt,
	}
	if r.CodeChallenge != nil {
		out.CodeChallenge = *r.CodeChallenge
	}
	if r.Resource != nil {
		out.Resource = *r.Resource
	}
	return out
}
