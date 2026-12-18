// Package connectionstore implements the MCP connection store against
// PostgreSQL: one method per statement of queries/oauth_connections.sql.
//
// The rules (what a code or a refresh token is worth, when a connection is
// deleted, which outcome the token endpoint answers) are the domain package's;
// this package runs the statements and reports what they found.
package connectionstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// Store runs the connection statements on whatever its Queries are bound to: a
// *sql.DB for a single statement, a transaction from Runner.InTx for a change.
type Store struct{ q *dbgen.Queries }

// New returns a Store over the given Queries.
func New(q *dbgen.Queries) *Store { return &Store{q: q} }

const (
	pgForeignKeyViolation = "23503"
	pgUniqueViolation     = "23505"
	metadataHashKey       = "oauth_public_clients_metadata_hash_key"
	requestClientKey      = "oauth_authorization_requests_client_id_fkey"
)

func pgError(err error) *pgconn.PgError {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe
	}
	return nil
}

// one reads the result of a :one statement: found is false for no rows, which
// is an answer, not an error.
func one[T any](v T, err error, what string) (T, bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		var zero T
		return zero, false, nil
	}
	if err != nil {
		var zero T
		return zero, false, fmt.Errorf("%s: %w", what, err)
	}
	return v, true, nil
}

func wrap(err error, what string) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func i32(n int) int32 { return int32(n) } //nolint:gosec // limits are small constants

// ---- clients ----------------------------------------------------------

func toClient(r dbgen.OauthPublicClient) connection.Client {
	return connection.Client{
		ID: r.ID, ClientID: r.ClientID, Name: database.StringPtr(r.ClientName), RedirectURIs: r.RedirectUris,
		SoftwareID: database.StringPtr(r.SoftwareID), SoftwareVersion: database.StringPtr(r.SoftwareVersion),
		CreatedAt: r.CreatedAt, LastUsedAt: database.TimePtr(r.LastUsedAt),
	}
}

func (s *Store) ClientByMetadataHash(ctx context.Context, hash string) (connection.Client, bool, error) {
	r, err := s.q.GetPublicClientByMetadataHash(ctx, hash)
	c, ok, err := one(r, err, "reading client by metadata hash")
	if !ok || err != nil {
		return connection.Client{}, false, err
	}
	return toClient(c), true, nil
}

func (s *Store) ClientByClientID(ctx context.Context, clientID string) (connection.Client, bool, error) {
	r, err := s.q.GetPublicClientByClientID(ctx, clientID)
	c, ok, err := one(r, err, "reading client")
	if !ok || err != nil {
		return connection.Client{}, false, err
	}
	return toClient(c), true, nil
}

// InsertClient evicts the oldest never-used clients so that fewer than
// maxUnused remain, then adds the registration: the cap bounds rows and never
// refuses anybody (a growth bound, not a control; concurrent registrations can
// overshoot by a few). An identical registration that won a race is
// ErrClientExists.
func (s *Store) InsertClient(ctx context.Context, c connection.NewClient, maxUnused int) error {
	if _, err := s.q.EvictUnusedClients(ctx, i32(maxUnused)); err != nil {
		return fmt.Errorf("making room for a client: %w", err)
	}
	err := s.q.InsertPublicClient(ctx, dbgen.InsertPublicClientParams{
		ID: c.ID, ClientID: c.ClientID, MetadataHash: c.MetadataHash, ClientName: database.NullString(c.Name),
		RedirectUris: c.RedirectURIs, SoftwareID: database.NullString(c.SoftwareID),
		SoftwareVersion: database.NullString(c.SoftwareVersion),
	})
	if pe := pgError(err); pe != nil && pe.Code == pgUniqueViolation && pe.ConstraintName == metadataHashKey {
		return connection.ErrClientExists
	}
	return wrap(err, "inserting client")
}

func (s *Store) MarkClientUsed(ctx context.Context, clientRowID uuid.UUID) error {
	return wrap(s.q.MarkClientUsed(ctx, clientRowID), "marking client used")
}

// ClientFirstSeen reports that nobody holds a connection to the client yet.
func (s *Store) ClientFirstSeen(ctx context.Context, clientRowID uuid.UUID) (bool, error) {
	first, err := s.q.ClientFirstSeen(ctx, clientRowID)
	return first, wrap(err, "checking whether the client is new")
}

// ---- authorization requests ------------------------------------------

// InsertRequest stores a pending or error request unless a cap is reached
// (false, nil). A client deleted under it (SQLSTATE 23503) is ErrClientGone.
func (s *Store) InsertRequest(ctx context.Context, r connection.NewRequest, caps connection.RequestCaps) (bool, error) {
	n, err := s.q.InsertAuthorizationRequestUnderCaps(ctx, dbgen.InsertAuthorizationRequestUnderCapsParams{
		ID: r.ID, HandleHash: r.HandleHash, BindingHash: r.BindingHash, ClientID: r.ClientRowID, OriginKey: r.OriginKey,
		RedirectUri: r.RedirectURI, RedirectSent: r.RedirectSent, State: database.NullString(r.State),
		ErrorCode: database.NullString(r.ErrorCode), CodeChallenge: database.NullString(r.CodeChallenge),
		Scopes: r.Scopes, Resource: database.NullString(r.Resource), TtlSeconds: r.TTL.Seconds(),
		MaxPerOriginClient: i32(caps.PerOriginClient), MaxPerOrigin: i32(caps.PerOrigin), MaxTotal: i32(caps.Total),
	})
	if pe := pgError(err); pe != nil && pe.Code == pgForeignKeyViolation && pe.ConstraintName == requestClientKey {
		return false, connection.ErrClientGone
	}
	if err != nil {
		return false, fmt.Errorf("inserting authorization request: %w", err)
	}
	return n == 1, nil
}

// ConnectRequest reads a live request, pending or error, by handle and binding.
func (s *Store) ConnectRequest(ctx context.Context, handleHash, bindingHash string) (connection.ConnectRequest, bool, error) {
	r, err := s.q.GetConnectRequest(ctx, dbgen.GetConnectRequestParams{HandleHash: handleHash, BindingHash: bindingHash})
	r, ok, err := one(r, err, "reading authorization request")
	if !ok || err != nil {
		return connection.ConnectRequest{}, false, err
	}
	return connection.ConnectRequest{
		ID: r.ID, ClientRowID: r.ClientID, PublicClientID: r.PublicClientID,
		ClientName: database.StringPtr(r.ClientName), RedirectURIs: r.RedirectUris,
		RedirectURI: r.RedirectUri, RedirectSent: r.RedirectSent, State: database.StringPtr(r.State),
		ErrorCode: database.StringPtr(r.ErrorCode), CodeChallenge: database.StringPtr(r.CodeChallenge),
		Resource: database.StringPtr(r.Resource), Scopes: r.Scopes, ExpiresAt: r.ExpiresAt,
	}, true, nil
}

// RequestHandleExists tells a live handle with the wrong binding ("other
// browser") from one that is not found.
func (s *Store) RequestHandleExists(ctx context.Context, handleHash string) (bool, error) {
	ok, err := s.q.RequestHandleExists(ctx, handleHash)
	return ok, wrap(err, "checking authorization request handle")
}

// DeleteConnectRequest removes a not-yet-approved request (deny, or dismissing
// an error request) and returns where to send the person.
func (s *Store) DeleteConnectRequest(ctx context.Context, handleHash, bindingHash string) (connection.ReturnTarget, bool, error) {
	r, err := s.q.DeleteConnectRequest(ctx, dbgen.DeleteConnectRequestParams{HandleHash: handleHash, BindingHash: bindingHash})
	r, ok, err := one(r, err, "deleting authorization request")
	if !ok || err != nil {
		return connection.ReturnTarget{}, false, err
	}
	return connection.ReturnTarget{RedirectURI: r.RedirectUri, State: database.StringPtr(r.State)}, true, nil
}

// ApproveRequest attaches the person, the connection and the code to a pending
// request. False: no such pending request (wrong binding, expired, already
// approved, or an error request).
func (s *Store) ApproveRequest(ctx context.Context, a connection.Approval) (bool, error) {
	cs := a.CodeHash
	n, err := s.q.ApproveAuthorizationRequest(ctx, dbgen.ApproveAuthorizationRequestParams{
		HandleHash: a.HandleHash, BindingHash: a.BindingHash,
		UserID: uuid.NullUUID{UUID: a.UserID, Valid: true}, GrantID: uuid.NullUUID{UUID: a.GrantID, Valid: true},
		Scopes:   a.Scopes,
		CodeHash: sql.NullString{String: cs, Valid: true}, CodeTtlSeconds: a.CodeTTL.Seconds(),
	})
	if err != nil {
		return false, fmt.Errorf("approving authorization request: %w", err)
	}
	return n == 1, nil
}

// ---- approval transaction --------------------------------------------

// LockUser is the first statement of the approval transaction: it locks the
// person's row. False: no such person, or disabled, deleted or a service account.
func (s *Store) LockUser(ctx context.Context, userID uuid.UUID) (connection.LockedUser, bool, error) {
	r, err := s.q.LockUserForGrant(ctx, userID)
	r, ok, err := one(r, err, "locking user for approval")
	if !ok || err != nil {
		return connection.LockedUser{}, false, err
	}
	return connection.LockedUser{ID: r.ID, Role: r.Role}, true, nil
}

// SessionLive reports whether the approving session still exists and is the
// person's. The approval runs it after LockUser.
func (s *Store) SessionLive(ctx context.Context, sessionID string, userID uuid.UUID) (bool, error) {
	ok, err := s.q.ApprovingSessionLive(ctx, dbgen.ApprovingSessionLiveParams{SessionID: sessionID, UserID: uuid.NullUUID{UUID: userID, Valid: true}})
	return ok, wrap(err, "checking the approving session")
}

func (s *Store) CountGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) (int, error) {
	n, err := s.q.CountGrantsForUserClient(ctx, dbgen.CountGrantsForUserClientParams{UserID: userID, ClientID: clientRowID})
	return int(n), wrap(err, "counting connections to the app")
}

// DeleteGrantsForUserClient is "also disconnect my older connections to this app".
func (s *Store) DeleteGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) ([]connection.DeletedGrant, error) {
	rows, err := s.q.DeleteGrantsForUserClient(ctx, dbgen.DeleteGrantsForUserClientParams{UserID: userID, ClientID: clientRowID})
	if err != nil {
		return nil, fmt.Errorf("deleting older connections to the app: %w", err)
	}
	out := make([]connection.DeletedGrant, len(rows))
	for i, r := range rows {
		out[i] = connection.DeletedGrant{ID: r.ID, UserID: userID, ClientRowID: clientRowID, Scopes: r.Scopes, RedirectURI: r.RedirectUri}
	}
	return out, nil
}

// InsertGrant adds a connection unless the person already holds maxGrants
// (false, nil). Call it after LockUser in the same transaction.
func (s *Store) InsertGrant(ctx context.Context, g connection.NewGrant, maxGrants int) (bool, error) {
	n, err := s.q.InsertGrantUnderCap(ctx, dbgen.InsertGrantUnderCapParams{
		ID: g.ID, UserID: g.UserID, ClientID: g.ClientRowID, Scopes: g.Scopes, Resource: g.Resource,
		RedirectUri: g.RedirectURI, TtlSeconds: g.TTL.Seconds(), MaxGrants: i32(maxGrants),
	})
	if err != nil {
		return false, fmt.Errorf("inserting connection: %w", err)
	}
	return n == 1, nil
}

// ---- code and token --------------------------------------------------

// SpendCode marks an unspent, unexpired code used and returns what the token
// request is checked against. False: no such live code (see ReplayedCodeGrant).
func (s *Store) SpendCode(ctx context.Context, codeHash string) (connection.SpentCode, bool, error) {
	// The connection's lock first, so a spend and a delete of the connection
	// cannot deadlock. No row (unknown code, connection gone) is no lock to take.
	if _, err := s.q.LockGrantOfCode(ctx, sql.NullString{String: codeHash, Valid: true}); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return connection.SpentCode{}, false, fmt.Errorf("locking connection of code: %w", err)
	}
	r, err := s.q.SpendAuthorizationCode(ctx, sql.NullString{String: codeHash, Valid: true})
	r, ok, err := one(r, err, "spending authorization code")
	if !ok || err != nil {
		return connection.SpentCode{}, false, err
	}
	return connection.SpentCode{
		GrantID: r.GrantID.UUID, UserID: r.UserID.UUID, RedirectURI: r.RedirectUri, RedirectSent: r.RedirectSent,
		CodeChallenge: r.CodeChallenge.String, Resource: r.Resource.String, Scopes: r.Scopes,
		PublicClientID: r.PublicClientID, ClientRowID: r.ClientRowID,
		Disabled: r.Disabled, Deleted: r.DeletedAt.Valid, ServiceAccount: r.ServiceAccount,
	}, true, nil
}

// ReplayedCodeGrant finds the connection a code was already spent on. False:
// the code was never spent, or its connection is gone.
func (s *Store) ReplayedCodeGrant(ctx context.Context, codeHash string) (uuid.UUID, bool, error) {
	g, err := s.q.ReplayedCodeGrant(ctx, sql.NullString{String: codeHash, Valid: true})
	g, ok, err := one(g, err, "checking for a replayed code")
	if !ok || err != nil || !g.Valid {
		return uuid.Nil, false, err
	}
	return g.UUID, true, nil
}

// InsertToken stores a token hash and returns the seconds it has left. A
// connection deleted concurrently (SQLSTATE 23503) is ErrGrantGone.
func (s *Store) InsertToken(ctx context.Context, t connection.NewToken) (int, error) {
	left, err := s.q.InsertToken(ctx, dbgen.InsertTokenParams{
		TokenHash: t.TokenHash, GrantID: t.GrantID, Kind: t.Kind, Scopes: t.Scopes, TtlSeconds: t.TTL.Seconds(),
	})
	if pe := pgError(err); pe != nil && pe.Code == pgForeignKeyViolation {
		return 0, connection.ErrGrantGone
	}
	return int(left), wrap(err, "inserting token")
}

// SpendRefresh marks an unspent, unexpired refresh token of this app used.
// False: see SpentRefresh.
func (s *Store) SpendRefresh(ctx context.Context, tokenHash, publicClientID string) (connection.SpentRefresh, bool, error) {
	// The connection's lock first: see SpendCode.
	if _, err := s.q.LockGrantOfRefreshToken(ctx, tokenHash); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return connection.SpentRefresh{}, false, fmt.Errorf("locking connection of refresh token: %w", err)
	}
	r, err := s.q.SpendRefreshToken(ctx, dbgen.SpendRefreshTokenParams{TokenHash: tokenHash, PublicClientID: publicClientID})
	r, ok, err := one(r, err, "spending refresh token")
	if !ok || err != nil {
		return connection.SpentRefresh{}, false, err
	}
	return connection.SpentRefresh{
		GrantID: r.GrantID, UserID: r.UserID, Scopes: r.Scopes, Resource: r.Resource,
		Disabled: r.Disabled, Deleted: r.DeletedAt.Valid, ServiceAccount: r.ServiceAccount,
	}, true, nil
}

// SpentRefresh finds a refresh token that was already spent, after SpendRefresh
// found nothing, and reports whether the database's clock puts the spend within
// grace of now.
func (s *Store) SpentRefresh(ctx context.Context, tokenHash string, grace time.Duration) (connection.PriorRefresh, bool, error) {
	r, err := s.q.SpentRefreshToken(ctx, dbgen.SpentRefreshTokenParams{TokenHash: tokenHash, GraceSeconds: grace.Seconds()})
	r, ok, err := one(r, err, "reading spent refresh token")
	if !ok || err != nil {
		return connection.PriorRefresh{}, false, err
	}
	return connection.PriorRefresh{GrantID: r.GrantID, InGrace: r.InGrace}, true, nil
}

// LookupToken resolves an unexpired access token of an unexpired connection to
// its owner. The owner's state is reported, not filtered.
func (s *Store) LookupToken(ctx context.Context, tokenHash string) (connection.TokenOwner, bool, error) {
	r, err := s.q.LookupConnectionToken(ctx, tokenHash)
	r, ok, err := one(r, err, "looking up connection token")
	if !ok || err != nil {
		return connection.TokenOwner{}, false, err
	}
	return connection.TokenOwner{
		GrantID: r.GrantID, Scopes: r.Scopes, Resource: r.Resource, LastUsedAt: database.TimePtr(r.LastUsedAt),
		UserID: r.UserID, Role: r.Role, Disabled: r.Disabled, Deleted: r.DeletedAt.Valid, ServiceAccount: r.ServiceAccount,
	}, true, nil
}

func (s *Store) TouchGrant(ctx context.Context, grantID uuid.UUID) error {
	return wrap(s.q.TouchGrant(ctx, grantID), "touching connection")
}

// GrantByTokenAndClient finds the connection a token of this app belongs to
// (revocation), whatever the token's kind or state.
func (s *Store) GrantByTokenAndClient(ctx context.Context, tokenHash, publicClientID string) (uuid.UUID, bool, error) {
	id, err := s.q.GrantByTokenAndClient(ctx, dbgen.GrantByTokenAndClientParams{TokenHash: tokenHash, ClientID: publicClientID})
	id, ok, err := one(id, err, "finding connection by token")
	if !ok || err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

// ---- listing and deleting connections ---------------------------------

func (s *Store) GrantWithClient(ctx context.Context, grantID uuid.UUID) (connection.GrantRow, bool, error) {
	r, err := s.q.GetGrantWithClient(ctx, grantID)
	r, ok, err := one(r, err, "reading connection")
	if !ok || err != nil {
		return connection.GrantRow{}, false, err
	}
	return connection.GrantRow{
		ID: r.ID, UserID: r.UserID, ClientRowID: r.ClientID, Scopes: r.Scopes, Resource: r.Resource, RedirectURI: r.RedirectUri,
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastUsedAt: database.TimePtr(r.LastUsedAt),
		ClientName: database.StringPtr(r.ClientName), RedirectURIs: r.RedirectUris,
		SoftwareID: database.StringPtr(r.SoftwareID), SoftwareVersion: database.StringPtr(r.SoftwareVersion),
	}, true, nil
}

// ListGrantsForUser is a person's connections, newest first.
func (s *Store) ListGrantsForUser(ctx context.Context, userID uuid.UUID) ([]connection.GrantRow, error) {
	rows, err := s.q.ListGrantsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing connections: %w", err)
	}
	out := make([]connection.GrantRow, len(rows))
	for i, r := range rows {
		out[i] = connection.GrantRow{
			ID: r.ID, UserID: userID, ClientRowID: r.ClientRowID, Scopes: r.Scopes, RedirectURI: r.RedirectUri, CreatedAt: r.CreatedAt,
			ExpiresAt: r.ExpiresAt, LastUsedAt: database.TimePtr(r.LastUsedAt), ClientName: database.StringPtr(r.ClientName),
			RedirectURIs: r.RedirectUris, SoftwareID: database.StringPtr(r.SoftwareID),
			SoftwareVersion: database.StringPtr(r.SoftwareVersion),
		}
	}
	return out, nil
}

// ListGrants is the admin view: every person's connections, or one app's, a
// page at a time, with the count of the whole. A page past the end has no rows
// and so reports a total of 0.
func (s *Store) ListGrants(ctx context.Context, clientRowID *uuid.UUID, limit, offset int) ([]connection.GrantRow, int, error) {
	rows, err := s.q.ListGrants(ctx, dbgen.ListGrantsParams{
		Limit: i32(limit), Offset: i32(offset), ClientRowID: database.NullUUID(clientRowID),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("listing all connections: %w", err)
	}
	out := make([]connection.GrantRow, len(rows))
	total := 0
	for i, r := range rows {
		total = int(r.Total)
		out[i] = connection.GrantRow{
			ID: r.ID, UserID: r.OwnerUserID, ClientRowID: r.ClientRowID, Scopes: r.Scopes, RedirectURI: r.RedirectUri, CreatedAt: r.CreatedAt,
			ExpiresAt: r.ExpiresAt, LastUsedAt: database.TimePtr(r.LastUsedAt), ClientName: database.StringPtr(r.ClientName),
			RedirectURIs: r.RedirectUris, SoftwareID: database.StringPtr(r.SoftwareID),
			SoftwareVersion:  database.StringPtr(r.SoftwareVersion),
			OwnerDisplayName: r.DisplayName, OwnerEmail: r.Email, OwnerRole: r.Role,
		}
	}
	return out, total, nil
}

// DeleteGrant removes one connection; its tokens go with it.
func (s *Store) DeleteGrant(ctx context.Context, grantID uuid.UUID) (connection.DeletedGrant, bool, error) {
	r, err := s.q.DeleteGrant(ctx, grantID)
	r, ok, err := one(r, err, "deleting connection")
	if !ok || err != nil {
		return connection.DeletedGrant{}, false, err
	}
	return connection.DeletedGrant{ID: r.ID, UserID: r.UserID, ClientRowID: r.ClientID, Scopes: r.Scopes, RedirectURI: r.RedirectUri}, true, nil
}

// DeleteGrantForUser removes one of this person's connections; false for
// somebody else's.
func (s *Store) DeleteGrantForUser(ctx context.Context, grantID, userID uuid.UUID) (connection.DeletedGrant, bool, error) {
	r, err := s.q.DeleteGrantForUser(ctx, dbgen.DeleteGrantForUserParams{ID: grantID, UserID: userID})
	r, ok, err := one(r, err, "deleting connection")
	if !ok || err != nil {
		return connection.DeletedGrant{}, false, err
	}
	return connection.DeletedGrant{ID: r.ID, UserID: userID, ClientRowID: r.ClientID, Scopes: r.Scopes, RedirectURI: r.RedirectUri}, true, nil
}

// DeleteGrantsForUser takes the account's row (LockUserForConnectionEnd, the
// lock an approval holds) and then deletes the person's connections and their
// approvals, spent or not, as two statements: the delete's snapshot is taken after the lock
// is held, so it sees an approval that committed while this waited. Run it in
// Runner.InTx; on its own the lock ends with the first statement.
func (s *Store) DeleteGrantsForUser(ctx context.Context, userID uuid.UUID) ([]connection.DeletedGrant, error) {
	if err := s.q.LockUserForConnectionEnd(ctx, userID); err != nil {
		return nil, fmt.Errorf("locking the account: %w", err)
	}
	rows, err := s.q.DeleteGrantsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("deleting a person's connections: %w", err)
	}
	out := make([]connection.DeletedGrant, len(rows))
	for i, r := range rows {
		out[i] = connection.DeletedGrant{ID: r.ID, UserID: userID, ClientRowID: r.ClientID, Scopes: r.Scopes, RedirectURI: r.RedirectUri}
	}
	return out, nil
}

// EndSessions ends every session of the person by the account's security
// epoch and by delete (EndSessionsOfUser). See connection.Store.
func (s *Store) EndSessions(ctx context.Context, userID uuid.UUID, from *int64) (int64, bool, error) {
	p := dbgen.EndSessionsOfUserParams{UserID: userID}
	if from != nil {
		p.FromEpoch = sql.NullInt64{Int64: *from, Valid: true}
	}
	epoch, err := s.q.EndSessionsOfUser(ctx, p)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("ending a person's sessions: %w", err)
	}
	return epoch, true, nil
}

// LockAccountsForConnectionEnd takes every account's row (LockAllUsersForConnectionEnd),
// the lock an approval holds, so the org-wide deletes that follow in the same
// transaction wait for approvals in flight. Run it first, before any read that
// decides what to delete. See connection.Store.
func (s *Store) LockAccountsForConnectionEnd(ctx context.Context) error {
	if err := s.q.LockAllUsersForConnectionEnd(ctx); err != nil {
		return fmt.Errorf("locking the accounts: %w", err)
	}
	return nil
}

// DeleteGrantsForClient deletes every connection to one app. Only after
// LockAccountsForConnectionEnd in the same transaction.
func (s *Store) DeleteGrantsForClient(ctx context.Context, clientRowID uuid.UUID) ([]connection.DeletedGrant, error) {
	rows, err := s.q.DeleteGrantsForClient(ctx, clientRowID)
	if err != nil {
		return nil, fmt.Errorf("deleting an app's connections: %w", err)
	}
	out := make([]connection.DeletedGrant, len(rows))
	for i, r := range rows {
		out[i] = connection.DeletedGrant{ID: r.ID, UserID: r.UserID, ClientRowID: clientRowID, Scopes: r.Scopes, RedirectURI: r.RedirectUri}
	}
	return out, nil
}

// DeleteAllGrants deletes every connection of every person. Only after
// LockAccountsForConnectionEnd in the same transaction.
func (s *Store) DeleteAllGrants(ctx context.Context) (int64, error) {
	n, err := s.q.DeleteAllGrants(ctx)
	return n, wrap(err, "deleting all connections")
}

// ---- cleanup ----------------------------------------------------------

func (s *Store) CleanupRequests(ctx context.Context) (int64, error) {
	n, err := s.q.CleanupAuthorizationRequests(ctx)
	return n, wrap(err, "cleaning up authorization requests")
}

func (s *Store) CleanupTokens(ctx context.Context) (int64, error) {
	n, err := s.q.CleanupTokens(ctx)
	return n, wrap(err, "cleaning up tokens")
}

func (s *Store) CleanupGrants(ctx context.Context) (int64, error) {
	n, err := s.q.CleanupGrants(ctx)
	return n, wrap(err, "cleaning up connections")
}

func (s *Store) CleanupClients(ctx context.Context) (int64, error) {
	n, err := s.q.CleanupPublicClients(ctx)
	return n, wrap(err, "cleaning up clients")
}
