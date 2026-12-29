// Package authstore implements auth.APIKeyStore and auth.OAuthClientStore.
package authstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/dbretry"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Store implements both auth.APIKeyStore and auth.OAuthClientStore.
type Store struct {
	q *dbgen.Queries
	// db is what the audited writes open their transactions on. nil: they join
	// the transaction q is already bound to, or run unwrapped if there is none.
	db *sql.DB
	// now is the application clock, the one APIKeyAuth judges expiry by.
	now func() time.Time
	// key seals the webhook signing secrets. nil: a secret cannot be written,
	// and a sealed one reads as unreadable.
	key *atrest.Key
}

// WithKey returns a Store that seals webhook signing secrets under k and opens
// them. The key is never stored.
func (s *Store) WithKey(k *atrest.Key) *Store {
	c := *s
	c.key = k
	return &c
}

// New returns a Store backed by the given Queries. Its audited writes
// (CreateOAuthClientAudited and the others) join whatever transaction q is
// bound to and open none of their own, which is what the integration harness
// needs (it wraps each test in a transaction it rolls back, the trade
// customfieldstore.New and testutil.JoiningTxRunner document). Production uses
// NewWithDB, so that a change and its audit entry really commit together.
func New(q *dbgen.Queries) *Store { return &Store{q: q, now: time.Now} }

// NewWithDB is New with db for the audited writes to begin their transactions on.
func NewWithDB(q *dbgen.Queries, db *sql.DB) *Store { return &Store{q: q, db: db, now: time.Now} }

// inTx runs fn in one transaction: its statements and the audit entry it
// writes commit together or not at all. Run again when Postgres aborts the
// transaction to break a lock cycle (dbretry has the rules); every attempt
// starts clean, so fn must not keep state between calls.
func (s *Store) inTx(ctx context.Context, what string, fn func(q *dbgen.Queries) error) error {
	if s.db == nil {
		return fn(s.q)
	}
	return dbretry.Do(ctx, nil, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("beginning transaction: %w", err)
		}
		defer func() { _ = tx.Rollback() }() // a no-op once committed
		if err := fn(s.q.WithTx(tx)); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing %s: %w", what, err)
		}
		return nil
	})
}

// with is s on q, a transaction's Queries.
func (s *Store) with(q *dbgen.Queries) *Store {
	c := *s
	c.q = q
	return &c
}

// writeEntry puts the audit entry in the caller's transaction. A failure is
// returned, and rolls the change back with it: an administrator's change to a
// credential is not allowed to land unrecorded.
func writeEntry(ctx context.Context, q *dbgen.Queries, e audit.Entry) error {
	if err := auditstore.New(q).Create(ctx, e); err != nil {
		return fmt.Errorf("writing audit entry: %w", err)
	}
	return nil
}

// ── APIKeyStore ──────────────────────────────────────────────────────────────

// CreateAPIKey stores k, unless its owner may not hold one, is not the role the
// caller checked the key's scopes against (ownerRole), or already holds the most
// an account may (queries/auth.sql, CreateAPIKey: the insert reads the owner
// FOR SHARE, so a create that meets a concurrent disable, delete or role change
// waits for it and then sees the result).
//
// A refused insert writes no row and is not an error to Postgres, so the owner
// is read again to say why, with the errors the handlers answer:
// user.ErrNotFound (deleted, or no such account), user.ErrUserDisabled,
// user.ErrServiceAccount, auth.ErrRequesterCannotOwnKey, user.ErrRoleChanged
// and auth.ErrTooManyKeys. The re-read is a choice of message on the failure
// path, not a decision: the insert has already been refused. See refusal.
//
// No session made it: a seed, a test. A key a signed-in person asks for is
// CreateAPIKeyFromSession.
func (s *Store) CreateAPIKey(ctx context.Context, k auth.APIKey, ownerRole user.Role) error {
	return s.createAPIKey(ctx, k, ownerRole, sql.NullInt64{})
}

// CreateAPIKeyFromSession is CreateAPIKey for a key made from a session of
// the security epoch given, by k.CreatedBy: written only while that account
// still has the epoch, read FOR SHARE in the insert, and user.ErrSessionStale
// (nothing written) when a recovery of the creator's account landed while the
// request was in flight.
func (s *Store) CreateAPIKeyFromSession(ctx context.Context, k auth.APIKey, ownerRole user.Role, epoch int64) error {
	if k.CreatedBy == nil {
		return fmt.Errorf("creating API key: a key made from a session names its creator")
	}
	return s.createAPIKey(ctx, k, ownerRole, sql.NullInt64{Int64: epoch, Valid: true})
}

func (s *Store) createAPIKey(ctx context.Context, k auth.APIKey, ownerRole user.Role, creatorEpoch sql.NullInt64) error {
	params := dbgen.CreateAPIKeyParams{
		ID:           k.ID,
		Name:         k.Name,
		HashedToken:  k.HashedToken,
		UserID:       k.UserID,
		Scopes:       k.Scopes,
		ExpiresAt:    database.NullTime(k.ExpiresAt),
		CreatedAt:    k.CreatedAt,
		CreatedBy:    database.NullUUID(k.CreatedBy),
		Role:         string(ownerRole),
		CreatorEpoch: creatorEpoch,
	}
	// One statement, run again when Postgres kills it to break a lock cycle
	// (dbretry has the rules). The lock order is at CreateAPIKey in
	// queries/auth.sql: no route is known to close a cycle with it, so this is
	// insurance, and TestCreateAPIKeyFromSession_SurvivesADeadlock stages the
	// cycle it insures against. A killed statement wrote nothing, so the next
	// attempt starts clean. On a q bound to the caller's transaction, a kill has
	// aborted that transaction and the next attempt fails with it, as it would
	// have without the retry.
	var n int64
	err := dbretry.Do(ctx, nil, func() error {
		var err error
		n, err = s.q.CreateAPIKey(ctx, params)
		return err
	})
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	// The creator first: a session that has ended is told so, whatever else
	// is true of the owner.
	if creatorEpoch.Valid {
		creator, err := s.q.GetUserByIDAdmin(ctx, *k.CreatedBy)
		if errors.Is(err, sql.ErrNoRows) || err == nil && creator.SessionEpoch != creatorEpoch.Int64 {
			return fmt.Errorf("creating API key: %w", user.ErrSessionStale)
		}
		if err != nil {
			return fmt.Errorf("creating API key: reading its creator: %w", err)
		}
	}
	owner, err := s.q.GetUserByIDAdmin(ctx, k.UserID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("creating API key for %s: %w", k.UserID, user.ErrNotFound)
	case err != nil:
		return fmt.Errorf("creating API key: reading its owner: %w", err)
	}
	held, err := s.q.CountAPIKeysByUser(ctx, k.UserID)
	if err != nil {
		return fmt.Errorf("creating API key: counting the owner's keys: %w", err)
	}
	return fmt.Errorf("creating API key for %s: %w", k.UserID, refusal(owner, held, ownerRole))
}

// refusal says why an insert that wrote no row was refused, from the owner as
// the re-read found it and how many keys the account holds. The owner is judged
// before the count, in the order of the statement's own conditions; a refusal
// whose cause has gone by the time of the re-read (the owner was disabled for
// the insert and enabled again before the read) is NOT "too many keys" unless
// the count says so: it is the account having changed under the request, and the
// caller is told to ask again.
func refusal(owner dbgen.User, held int64, checkedAgainst user.Role) error {
	switch {
	case owner.DeletedAt.Valid:
		return user.ErrNotFound
	case owner.Disabled:
		return user.ErrUserDisabled
	case owner.ServiceAccount:
		return user.ErrServiceAccount
	case owner.Role == string(user.RoleUser):
		return auth.ErrRequesterCannotOwnKey
	case owner.Role != string(checkedAgainst):
		return user.ErrRoleChanged
	case held >= auth.MaxKeysPerAccount:
		return auth.ErrTooManyKeys
	}
	return user.ErrRoleChanged
}

func (s *Store) GetByHash(ctx context.Context, hashed string) (auth.APIKey, error) {
	r, err := s.q.GetAPIKeyByHash(ctx, hashed)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.APIKey{}, fmt.Errorf("API key: %w", auth.ErrNotFound)
	}
	if err != nil {
		return auth.APIKey{}, fmt.Errorf("getting API key: %w", err)
	}
	return auth.APIKey{
		ID:          r.ID,
		Name:        r.Name,
		HashedToken: r.HashedToken,
		UserID:      r.UserID,
		Scopes:      r.Scopes,
		LastUsedAt:  database.TimePtr(r.LastUsedAt),
		ExpiresAt:   database.TimePtr(r.ExpiresAt),
		CreatedAt:   r.CreatedAt,
		CreatedBy:   database.UUIDPtr(r.CreatedBy),
	}, nil
}

func (s *Store) UpdateLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q.UpdateAPIKeyLastUsed(ctx, dbgen.UpdateAPIKeyLastUsedParams{
		ID:         id,
		LastUsedAt: database.NullTime(&at),
	})
}

func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.DeleteAPIKey(ctx, id)
	if err != nil {
		return fmt.Errorf("deleting API key %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("API key %s: %w", id, auth.ErrNotFound)
	}
	return nil
}

func (s *Store) DeleteForUser(ctx context.Context, id, userID uuid.UUID) error {
	n, err := s.q.DeleteAPIKeyForUser(ctx, dbgen.DeleteAPIKeyForUserParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("deleting API key %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("API key %s: %w", id, auth.ErrNotFound)
	}
	return nil
}

// DeleteAllForUser removes every key the user owns and says how many there were.
func (s *Store) DeleteAllForUser(ctx context.Context, userID uuid.UUID) (int64, error) {
	n, err := s.q.DeleteAllAPIKeysForUser(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("deleting all API keys of %s: %w", userID, err)
	}
	return n, nil
}

func (s *Store) ListByUser(ctx context.Context, userID uuid.UUID) ([]auth.APIKey, error) {
	rows, err := s.q.ListAPIKeysByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing API keys: %w", err)
	}
	out := make([]auth.APIKey, len(rows))
	for i, r := range rows {
		out[i] = auth.APIKey{
			ID:          r.ID,
			Name:        r.Name,
			HashedToken: r.HashedToken,
			UserID:      r.UserID,
			Scopes:      r.Scopes,
			LastUsedAt:  database.TimePtr(r.LastUsedAt),
			ExpiresAt:   database.TimePtr(r.ExpiresAt),
			CreatedAt:   r.CreatedAt,
			CreatedBy:   database.UUIDPtr(r.CreatedBy),
		}
	}
	return out, nil
}

// ListWithOwner lists every key when keyID is nil, or just that key, newest
// first, each with its owner's address and name.
func (s *Store) ListWithOwner(ctx context.Context, keyID *uuid.UUID) ([]auth.APIKeyWithOwner, error) {
	rows, err := s.q.ListAPIKeysWithOwner(ctx, database.NullUUID(keyID))
	if err != nil {
		return nil, fmt.Errorf("listing API keys with owners: %w", err)
	}
	out := make([]auth.APIKeyWithOwner, len(rows))
	for i, r := range rows {
		out[i] = auth.APIKeyWithOwner{
			APIKey: auth.APIKey{
				ID:          r.ID,
				Name:        r.Name,
				HashedToken: r.HashedToken,
				UserID:      r.UserID,
				Scopes:      r.Scopes,
				LastUsedAt:  database.TimePtr(r.LastUsedAt),
				ExpiresAt:   database.TimePtr(r.ExpiresAt),
				CreatedAt:   r.CreatedAt,
				CreatedBy:   database.UUIDPtr(r.CreatedBy),
			},
			OwnerEmail: r.OwnerEmail,
			OwnerName:  r.OwnerName,
		}
	}
	return out, nil
}

// ── OAuthClientStore ─────────────────────────────────────────────────────────

func (s *Store) CreateOAuthClient(ctx context.Context, c auth.OAuthClient) error {
	return s.q.CreateOAuthClient(ctx, dbgen.CreateOAuthClientParams{
		ID:           c.ID,
		ClientID:     c.ClientID,
		HashedSecret: c.HashedSecret,
		Name:         c.Name,
		Scopes:       c.Scopes,
		CreatedAt:    c.CreatedAt,
		UserID:       c.UserID,
	})
}

// TouchOAuthClient stamps the client's last use: a token was issued to it.
func (s *Store) TouchOAuthClient(ctx context.Context, id uuid.UUID) error {
	if err := s.q.TouchOAuthClient(ctx, id); err != nil {
		return fmt.Errorf("recording OAuth client use: %w", err)
	}
	return nil
}

// OAuthClientNameForUser returns the name of the client a service user belongs
// to, or auth.ErrNotFound when no client holds it.
func (s *Store) OAuthClientNameForUser(ctx context.Context, userID uuid.UUID) (string, error) {
	name, err := s.q.GetOAuthClientNameByUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("no OAuth client for user %s: %w", userID, auth.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("getting OAuth client for user %s: %w", userID, err)
	}
	return name, nil
}

// ListOAuthClientGroups returns the groups of every client's service user,
// keyed by the client row's id, each list ordered by group name.
func (s *Store) ListOAuthClientGroups(ctx context.Context) (map[uuid.UUID][]auth.ClientGroup, error) {
	rows, err := s.q.ListOAuthClientGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing OAuth client groups: %w", err)
	}
	out := make(map[uuid.UUID][]auth.ClientGroup)
	for _, r := range rows {
		out[r.ClientRowID] = append(out[r.ClientRowID], auth.ClientGroup{ID: r.GroupID, Name: r.GroupName})
	}
	return out, nil
}

// ListOAuthClientsWithoutGroups names the clients that are switched on and
// whose service user is in no group.
func (s *Store) ListOAuthClientsWithoutGroups(ctx context.Context) ([]string, error) {
	names, err := s.q.ListOAuthClientsWithoutGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing OAuth clients without groups: %w", err)
	}
	return names, nil
}

// GetWithUser returns the client and the service user it acts as, in one query:
// it runs on every OAuth-authenticated request. A deleted client has no row, so
// its outstanding tokens stop working; the user's own state (disabled, deleted)
// is returned for the caller to judge.
func (s *Store) GetWithUser(ctx context.Context, clientID string) (auth.OAuthClient, user.User, error) {
	if !database.StorableText(clientID) {
		return auth.OAuthClient{}, user.User{}, fmt.Errorf("OAuth client %q: %w", clientID, auth.ErrNotFound)
	}
	r, err := s.q.GetOAuthClientWithUser(ctx, clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.OAuthClient{}, user.User{}, fmt.Errorf("OAuth client %q: %w", clientID, auth.ErrNotFound)
	}
	if err != nil {
		return auth.OAuthClient{}, user.User{}, fmt.Errorf("getting OAuth client %q: %w", clientID, err)
	}
	c := r.OauthClient
	return auth.OAuthClient{
		ID:           c.ID,
		ClientID:     c.ClientID,
		HashedSecret: c.HashedSecret,
		Name:         c.Name,
		Scopes:       c.Scopes,
		CreatedAt:    c.CreatedAt,
		UserID:       c.UserID,
		LastUsedAt:   database.TimePtr(c.LastUsedAt),
	}, userstore.FromRow(s.key, r.User), nil
}

func (s *Store) DeleteOAuthClient(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.DeleteOAuthClient(ctx, id)
	if err != nil {
		return fmt.Errorf("deleting OAuth client %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("OAuth client %s: %w", id, auth.ErrNotFound)
	}
	return nil
}

// asker is the session a write is made from: its account and the security
// epoch the session was minted under. nil: no session made it (a fixture).
type asker struct {
	id    uuid.UUID
	epoch int64
}

// stillCurrent takes the asking account's row, first in the transaction, and
// refuses with user.ErrSessionStale when a recovery of the account moved its
// epoch, or deleted it, after the request was authenticated. nil asks nothing.
func (a *asker) stillCurrent(ctx context.Context, q *dbgen.Queries) error {
	if a == nil {
		return nil
	}
	current, err := database.LockForCredentialWrite(ctx, q, a.id, a.epoch)
	if err != nil {
		return err
	}
	if !current {
		return fmt.Errorf("account %s: %w", a.id, user.ErrSessionStale)
	}
	return nil
}

// CreateOAuthClientAudited is CreateOAuthClient with its audit entry, in one
// transaction: the client, its service user and the entry exist together or
// not at all. The entry is built by the caller and must not carry the secret.
// No session made it: a fixture. A client a signed-in administrator asks for is
// CreateOAuthClientFromSession.
func (s *Store) CreateOAuthClientAudited(ctx context.Context, c auth.OAuthClient, entry audit.Entry) error {
	return s.createOAuthClientAudited(ctx, c, entry, nil)
}

// CreateOAuthClientFromSession is CreateOAuthClientAudited for a client made
// from a session of the security epoch given, by actor: written only while the
// actor's account still has that epoch (its row read FOR SHARE first, in the
// same transaction), and user.ErrSessionStale, nothing written, when a
// recovery of that account landed while the request was in flight. The epoch
// is the actor's, never the service user's: the client is made by the one and
// acts as the other.
func (s *Store) CreateOAuthClientFromSession(ctx context.Context, c auth.OAuthClient, entry audit.Entry, actor uuid.UUID, epoch int64) error {
	return s.createOAuthClientAudited(ctx, c, entry, &asker{id: actor, epoch: epoch})
}

func (s *Store) createOAuthClientAudited(ctx context.Context, c auth.OAuthClient, entry audit.Entry, from *asker) error {
	return s.inTx(ctx, "OAuth client", func(q *dbgen.Queries) error {
		if err := from.stillCurrent(ctx, q); err != nil {
			return err
		}
		if err := s.with(q).CreateOAuthClient(ctx, c); err != nil {
			return err
		}
		return writeEntry(ctx, q, entry)
	})
}

// DeleteOAuthClientAudited is DeleteOAuthClient with its audit entry, in one
// transaction. entry gets the client as it is when the delete is written, so
// the entry says what was removed; a client that is not there is auth.ErrNotFound
// and writes no entry.
func (s *Store) DeleteOAuthClientAudited(ctx context.Context, id uuid.UUID, entry func(before auth.OAuthClient) audit.Entry) error {
	return s.inTx(ctx, "OAuth client delete", func(q *dbgen.Queries) error {
		r, err := q.GetOAuthClientForUpdate(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("OAuth client %s: %w", id, auth.ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("getting OAuth client %s: %w", id, err)
		}
		if err := s.with(q).DeleteOAuthClient(ctx, id); err != nil {
			return err
		}
		return writeEntry(ctx, q, entry(auth.OAuthClient{
			ID: r.ID, ClientID: r.ClientID, HashedSecret: r.HashedSecret, Name: r.Name,
			Scopes: r.Scopes, CreatedAt: r.CreatedAt, UserID: r.UserID,
		}))
	})
}

// RotateOAuthClientSecretAudited replaces the client's secret hash with its
// audit entry, in one transaction: a rotation whose entry fails leaves the old
// secret working. entry gets the client as it was before the write, and a
// client that is not there is auth.ErrNotFound and writes no entry. The new
// secret is replaced at once, with no overlap (#622, D15).
func (s *Store) RotateOAuthClientSecretAudited(ctx context.Context, id uuid.UUID, newHash string, entry func(before auth.OAuthClient) audit.Entry) error {
	return s.rotateOAuthClientSecretAudited(ctx, id, newHash, entry, nil)
}

// RotateOAuthClientSecretFromSession is RotateOAuthClientSecretAudited from a
// session of the security epoch given, by actor, refused as
// CreateOAuthClientFromSession is. The epoch is checked before the client is
// read: a stale session is told so whether or not the client exists.
func (s *Store) RotateOAuthClientSecretFromSession(ctx context.Context, id uuid.UUID, newHash string, actor uuid.UUID, epoch int64, entry func(before auth.OAuthClient) audit.Entry) error {
	return s.rotateOAuthClientSecretAudited(ctx, id, newHash, entry, &asker{id: actor, epoch: epoch})
}

func (s *Store) rotateOAuthClientSecretAudited(ctx context.Context, id uuid.UUID, newHash string, entry func(before auth.OAuthClient) audit.Entry, from *asker) error {
	return s.inTx(ctx, "OAuth client secret rotation", func(q *dbgen.Queries) error {
		if err := from.stillCurrent(ctx, q); err != nil {
			return err
		}
		r, err := q.GetOAuthClientForUpdate(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("OAuth client %s: %w", id, auth.ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("getting OAuth client %s: %w", id, err)
		}
		if _, err := q.SetOAuthClientSecret(ctx, dbgen.SetOAuthClientSecretParams{ID: id, HashedSecret: newHash}); err != nil {
			return fmt.Errorf("rotating secret of OAuth client %s: %w", id, err)
		}
		return writeEntry(ctx, q, entry(auth.OAuthClient{
			ID: r.ID, ClientID: r.ClientID, HashedSecret: r.HashedSecret, Name: r.Name,
			Scopes: r.Scopes, CreatedAt: r.CreatedAt, UserID: r.UserID,
		}))
	})
}

func (s *Store) ListOAuthClients(ctx context.Context) ([]auth.OAuthClient, error) {
	rows, err := s.q.ListOAuthClients(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing OAuth clients: %w", err)
	}
	out := make([]auth.OAuthClient, len(rows))
	for i, r := range rows {
		out[i] = auth.OAuthClient{
			ID:           r.ID,
			ClientID:     r.ClientID,
			HashedSecret: r.HashedSecret,
			Name:         r.Name,
			Scopes:       r.Scopes,
			CreatedAt:    r.CreatedAt,
			UserID:       r.UserID,
			LastUsedAt:   database.TimePtr(r.LastUsedAt),
		}
	}
	return out, nil
}

// ── WebhookConfigStore ───────────────────────────────────────────────────────

// WebhookDelivery is the result of the latest delivery attempt to a hook.
// Deliberately no message field: see migration 000034.
type WebhookDelivery struct {
	At     time.Time `json:"at"`     // when the attempt started
	Status int       `json:"status"` // HTTP status; 0 when no response came back, or one outside 100..999 did (Error tells which)
	Error  string    `json:"error"`  // "" on success, else one of notify.DeliveryErrors
}

// WebhookConfig is the persisted record for an outbound webhook.
type WebhookConfig struct {
	ID     uuid.UUID `json:"id"`
	URL    string    `json:"url"`
	Events []string  `json:"events"`
	Secret string    `json:"-"`
	// SecretUnreadable is set when the stored secret is sealed and does not open
	// under this store's key. Secret is then "" and the hook is Paused.
	SecretUnreadable bool      `json:"secret_unreadable,omitempty"`
	Enabled          bool      `json:"enabled"`
	CreatedAt        time.Time `json:"created_at"`

	// PayloadFormat is one of notify.Formats: "raw" (default; today's full
	// event payload) or a chat/ITSM shape ("slack", "teams", "discord",
	// "jira"). Not typed as notify.Format here — that would make this package
	// import notify, and the dependency runs the other way (notify's
	// WebhookDispatcher reads this store).
	PayloadFormat string `json:"payload_format"`

	// LastDelivery is nil until a delivery has been attempted since the hook
	// was created or its URL last changed.
	LastDelivery *WebhookDelivery `json:"last_delivery"`

	// APIKeyID is the API key that created the hook or last re-pointed its URL
	// (#450); nil for a hook made or last re-pointed in a session. A hook tied
	// to a key that has been deleted or has expired is Paused.
	APIKeyID *uuid.UUID `json:"-"`

	// Paused and PausedReason are worked out when the hook is read, never
	// stored: a hook whose key died is paused without any job having run.
	Paused       bool   `json:"paused"`
	PausedReason string `json:"paused_reason,omitempty"`

	// Filter narrows which tickets the hook fires for (#413). The zero value
	// is no filter, which is what every hook created before #413 has.
	Filter notification.WebhookFilter `json:"filter"`

	// MessageLayouts is what each chat event's message carries, per event
	// (#697). Nil is no layouts, which is what every hook created before #697
	// has: every event is sent as its format's default. It marshals as {}.
	// Only Slack, Teams and Discord read it; it is kept whatever the format.
	MessageLayouts notification.MessageLayouts `json:"message_layouts"`
	// LayoutsUnreadable is set when the stored layouts do not decode (written
	// outside this application). MessageLayouts is then nil, so the hook sends
	// its default messages; the dispatcher logs it.
	LayoutsUnreadable bool `json:"-"`
}

// SecretUnreadableReason is what the admin page and the API say about a hook
// whose stored signing secret cannot be read.
const SecretUnreadableReason = "Its signing secret cannot be read; set a new one"

// defaultPayloadFormat is "raw": the column is NOT NULL with no useful
// zero value, and the Go zero value for WebhookConfig.PayloadFormat is "" —
// which the CHECK constraint rejects outright. Defaulting it here, not only
// in the admin handler, means any caller that predates this field (existing
// tests included) keeps working without having to learn about it.
const defaultPayloadFormat = "raw"

// webhookSecretLocation is the associated data a signing secret is sealed
// with: the row it lives in, so a value moved to another hook does not open.
// atreststore seals plaintext under the same location.
func webhookSecretLocation(id uuid.UUID) string {
	return "webhook_configs.secret/" + id.String()
}

// sealSecret returns the stored form of a signing secret. The empty string
// stays empty: an unsigned hook has no secret to seal. A secret with no key is
// refused, never stored in clear.
func (s *Store) sealSecret(id uuid.UUID, secret string) (string, error) {
	if secret == "" {
		return "", nil
	}
	if s.key == nil {
		return "", fmt.Errorf("webhook %s: %w", id, admin.ErrSecretKeyMissing)
	}
	sealed, err := s.key.Seal(webhookSecretLocation(id), secret)
	if err != nil {
		return "", fmt.Errorf("sealing secret of webhook %s: %w", id, err)
	}
	return sealed, nil
}

// webhookFromRow decodes a row. The filter column is a CHECK-constrained
// object, so an error here means a row written outside this application. A
// secret that does not open reads as unset, and the hook is paused: it is never
// sent unsigned, nor signed with a key the server does not have.
func (s *Store) webhookFromRow(r dbgen.WebhookConfig) (WebhookConfig, error) {
	var filter notification.WebhookFilter
	if err := json.Unmarshal(r.TicketFilter, &filter); err != nil {
		return WebhookConfig{}, fmt.Errorf("decoding filter of webhook %s: %w", r.ID, err)
	}
	wh := WebhookConfig{ID: r.ID, URL: r.Url, Events: r.Events, Secret: r.Secret,
		Enabled: r.Enabled, CreatedAt: r.CreatedAt, PayloadFormat: r.PayloadFormat,
		Filter: filter, APIKeyID: database.UUIDPtr(r.ApiKeyID)}
	// Unlike the filter, layouts that do not decode are not an error: the hook
	// falls back to its default messages rather than being unreadable.
	var layouts notification.MessageLayouts
	if err := json.Unmarshal(r.MessageLayouts, &layouts); err != nil {
		wh.LayoutsUnreadable = true
	} else if len(layouts) > 0 {
		wh.MessageLayouts = layouts
	}
	plain, err := atrest.Reveal(s.key, webhookSecretLocation(r.ID), r.Secret)
	if err != nil {
		wh.Secret, wh.SecretUnreadable = "", true
		wh.Paused, wh.PausedReason = true, SecretUnreadableReason
	} else {
		wh.Secret = plain
	}
	if r.LastDeliveryAt.Valid {
		wh.LastDelivery = &WebhookDelivery{At: r.LastDeliveryAt.Time.UTC(),
			Status: int(r.LastDeliveryStatus), Error: r.LastDeliveryError}
	}
	return wh, nil
}

// encodeFilter is the stored form of a filter: a JSON object, never null.
func encodeFilter(f notification.WebhookFilter) ([]byte, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("encoding ticket filter: %w", err)
	}
	return b, nil
}

func (s *Store) CreateWebhook(ctx context.Context, wh WebhookConfig) error {
	format := wh.PayloadFormat
	if format == "" {
		format = defaultPayloadFormat
	}
	filter, err := encodeFilter(wh.Filter)
	if err != nil {
		return err
	}
	layouts, err := json.Marshal(wh.MessageLayouts)
	if err != nil {
		return fmt.Errorf("encoding message layouts: %w", err)
	}
	secret, err := s.sealSecret(wh.ID, wh.Secret)
	if err != nil {
		return err
	}
	return s.q.CreateWebhookConfig(ctx, dbgen.CreateWebhookConfigParams{
		ID:             wh.ID,
		Url:            wh.URL,
		Events:         wh.Events,
		Secret:         secret,
		Enabled:        wh.Enabled,
		CreatedAt:      wh.CreatedAt,
		PayloadFormat:  format,
		TicketFilter:   filter,
		ApiKeyID:       database.NullUUID(wh.APIKeyID),
		MessageLayouts: layouts,
	})
}

func (s *Store) GetWebhook(ctx context.Context, id uuid.UUID) (WebhookConfig, error) {
	r, err := s.q.GetWebhookConfig(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WebhookConfig{}, fmt.Errorf("webhook %s: %w", id, auth.ErrNotFound)
		}
		return WebhookConfig{}, fmt.Errorf("getting webhook %s: %w", id, err)
	}
	wh, err := s.webhookFromRow(r)
	if err != nil {
		return WebhookConfig{}, err
	}
	paused, err := s.pausedSet(ctx)
	if err != nil {
		return WebhookConfig{}, err
	}
	markPaused(&wh, paused)
	return wh, nil
}

// PausedReason is what the admin page and the API say about a hook whose key
// stopped working. It covers every way that happens: the key was revoked or
// expired, or its owner was disabled or deleted. Keep it in step with the
// "paused" drop label in WebhooksPage.tsx.
const PausedReason = "Its API key, or that key's owner, is no longer active"

// markPaused adds the key pause. An unreadable secret keeps its own reason,
// which is the one the administrator has to act on.
func markPaused(wh *WebhookConfig, paused map[uuid.UUID]bool) {
	if !paused[wh.ID] {
		return
	}
	wh.Paused = true
	if !wh.SecretUnreadable {
		wh.PausedReason = PausedReason
	}
}

// pausedSet is the ids of hooks tied to a key that is gone or expired.
func (s *Store) pausedSet(ctx context.Context) (map[uuid.UUID]bool, error) {
	ids, err := s.q.ListPausedWebhookIDs(ctx, s.now())
	if err != nil {
		return nil, fmt.Errorf("finding paused webhooks: %w", err)
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// ReapproveWebhook clears a hook's link to the API key that made it, so it no
// longer depends on that key. Only a signed-in administrator reaches it.
func (s *Store) ReapproveWebhook(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.ReapproveWebhookConfig(ctx, id)
	if err != nil {
		return fmt.Errorf("re-approving webhook %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("webhook %s: %w", id, auth.ErrNotFound)
	}
	return nil
}

func (s *Store) UpdateWebhook(ctx context.Context, wh WebhookConfig) error {
	format := wh.PayloadFormat
	if format == "" {
		format = defaultPayloadFormat
	}
	filter, err := encodeFilter(wh.Filter)
	if err != nil {
		return err
	}
	layouts, err := json.Marshal(wh.MessageLayouts)
	if err != nil {
		return fmt.Errorf("encoding message layouts: %w", err)
	}
	secret, err := s.sealSecret(wh.ID, wh.Secret)
	if err != nil {
		return err
	}
	// Delivery history describes a target, like the latest result the update
	// query already clears when the URL changes (#448).
	before, err := s.q.GetWebhookConfig(ctx, wh.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("webhook %s: %w", wh.ID, auth.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("getting webhook %s: %w", wh.ID, err)
	}
	if err := s.q.UpdateWebhookConfig(ctx, dbgen.UpdateWebhookConfigParams{
		ID:             wh.ID,
		Url:            wh.URL,
		Events:         wh.Events,
		Secret:         secret,
		Enabled:        wh.Enabled,
		PayloadFormat:  format,
		TicketFilter:   filter,
		ApiKeyID:       database.NullUUID(wh.APIKeyID),
		MessageLayouts: layouts,
	}); err != nil {
		return err
	}
	if before.Url != wh.URL {
		if err := s.q.DeleteWebhookDeliveries(ctx, wh.ID); err != nil {
			return fmt.Errorf("clearing webhook %s history: %w", wh.ID, err)
		}
	}
	return nil
}

func (s *Store) DeleteWebhook(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.DeleteWebhookConfig(ctx, id)
	if err != nil {
		return fmt.Errorf("deleting webhook %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("webhook %s: %w", id, auth.ErrNotFound)
	}
	return nil
}

// CreateWebhookAudited is CreateWebhook with its audit entry, in one
// transaction. The entry is built by the caller and must carry neither the
// URL (its path and query are where the token lives) nor the signing secret.
func (s *Store) CreateWebhookAudited(ctx context.Context, wh WebhookConfig, entry audit.Entry) error {
	return s.inTx(ctx, "webhook", func(q *dbgen.Queries) error {
		if err := s.with(q).CreateWebhook(ctx, wh); err != nil {
			return err
		}
		return writeEntry(ctx, q, entry)
	})
}

// UpdateWebhookAudited changes one hook and writes its audit entry in one
// transaction, deciding what to write on the hook as it is at that moment.
//
// The row is locked first and mutate is handed it, so an edit is made on the
// real before, never on a copy read earlier: an edit that raced with another
// runs after it and sees what it wrote. mutate returns the hook to store (its
// ID is kept) and the entry, nil when nothing worth recording changed. An
// error from mutate rolls the transaction back and is returned as it is, so a
// caller can refuse on what it finds in the locked row. mutate runs inside the
// transaction and may run again if the transaction is retried: it must not
// write anywhere, and must not wait on anything slow. A hook that is not there
// is auth.ErrNotFound, and mutate is not called.
func (s *Store) UpdateWebhookAudited(ctx context.Context, id uuid.UUID, mutate func(before WebhookConfig) (WebhookConfig, *audit.Entry, error)) error {
	return s.inTx(ctx, "webhook change", func(q *dbgen.Queries) error {
		before, err := s.with(q).lockWebhook(ctx, id)
		if err != nil {
			return err
		}
		after, entry, err := mutate(before)
		if err != nil {
			return err
		}
		after.ID = id
		if err := s.with(q).UpdateWebhook(ctx, after); err != nil {
			return err
		}
		if entry != nil {
			return writeEntry(ctx, q, *entry)
		}
		return nil
	})
}

// DeleteWebhookAudited is DeleteWebhook with its audit entry, in one
// transaction. entry gets the hook as it was, so the entry says what was
// removed; a hook that is not there is auth.ErrNotFound and writes no entry.
func (s *Store) DeleteWebhookAudited(ctx context.Context, id uuid.UUID, entry func(before WebhookConfig) audit.Entry) error {
	return s.inTx(ctx, "webhook delete", func(q *dbgen.Queries) error {
		before, err := s.with(q).lockWebhook(ctx, id)
		if err != nil {
			return err
		}
		if err := s.with(q).DeleteWebhook(ctx, id); err != nil {
			return err
		}
		return writeEntry(ctx, q, entry(before))
	})
}

// ReapproveWebhookAudited is ReapproveWebhook with its audit entry, in one
// transaction. entry gets the hook as it was, so the entry can say whether it
// was tied to a key. A hook that is not there is auth.ErrNotFound.
func (s *Store) ReapproveWebhookAudited(ctx context.Context, id uuid.UUID, entry func(before WebhookConfig) audit.Entry) error {
	return s.inTx(ctx, "webhook re-approval", func(q *dbgen.Queries) error {
		before, err := s.with(q).lockWebhook(ctx, id)
		if err != nil {
			return err
		}
		if err := s.with(q).ReapproveWebhook(ctx, id); err != nil {
			return err
		}
		return writeEntry(ctx, q, entry(before))
	})
}

// lockWebhook reads a hook FOR UPDATE, for the audited writes that need its
// state as the change finds it.
func (s *Store) lockWebhook(ctx context.Context, id uuid.UUID) (WebhookConfig, error) {
	r, err := s.q.GetWebhookConfigForUpdate(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return WebhookConfig{}, fmt.Errorf("webhook %s: %w", id, auth.ErrNotFound)
	}
	if err != nil {
		return WebhookConfig{}, fmt.Errorf("getting webhook %s: %w", id, err)
	}
	return s.webhookFromRow(r)
}

func (s *Store) ListEnabledWebhooks(ctx context.Context) ([]WebhookConfig, error) {
	rows, err := s.q.ListEnabledWebhookConfigs(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing enabled webhooks: %w", err)
	}
	paused, err := s.pausedSet(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WebhookConfig, len(rows))
	for i, r := range rows {
		wh, err := s.webhookFromRow(r)
		if err != nil {
			return nil, fmt.Errorf("listing enabled webhooks: %w", err)
		}
		// Returned, not filtered out: the dispatcher is the one place that
		// decides not to send, so there is a single decision to read.
		markPaused(&wh, paused)
		out[i] = wh
	}
	return out, nil
}

// ListWebhooks returns every webhook, enabled or not, for the admin view. A
// disabled hook has to stay visible there or it can never be switched back
// on; delivery keeps using ListEnabledWebhooks.
func (s *Store) ListWebhooks(ctx context.Context) ([]WebhookConfig, error) {
	rows, err := s.q.ListWebhookConfigs(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing webhooks: %w", err)
	}
	paused, err := s.pausedSet(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WebhookConfig, len(rows))
	for i, r := range rows {
		wh, err := s.webhookFromRow(r)
		if err != nil {
			return nil, fmt.Errorf("listing webhooks: %w", err)
		}
		markPaused(&wh, paused)
		out[i] = wh
	}
	return out, nil
}

// RecordWebhookDelivery stores d as the hook's latest result, unless a newer
// attempt has already been recorded or the hook's URL is no longer url.
func (s *Store) RecordWebhookDelivery(ctx context.Context, id uuid.UUID, url string, d WebhookDelivery) error {
	if err := s.q.RecordWebhookDelivery(ctx, dbgen.RecordWebhookDeliveryParams{
		ID: id, Url: url, At: d.At, Status: int32(d.Status), ErrorClass: d.Error,
	}); err != nil {
		return fmt.Errorf("recording webhook delivery %s: %w", id, err)
	}
	return nil
}

// ── Delivery history (#448) ──────────────────────────────────────────────────

// WebhookHistoryLimit is how many deliveries are kept per hook.
const WebhookHistoryLimit = 25

// WebhookAttempt is one try at a delivery. The delivery is identified by
// DeliveryID, which is the X-GHD-Delivery the receiver saw; a retry is the
// same DeliveryID again.
type WebhookAttempt struct {
	DeliveryID uuid.UUID
	HookID     uuid.UUID
	EventType  string
	Event      []byte // the queued event, kept only so Redeliver can send it again
	Result     WebhookDelivery
	Retrying   bool // a failure the worker will try again
}

// WebhookDeliveryRecord is one row of a hook's history. There is no event and
// no error text: see migration 000037.
type WebhookDeliveryRecord struct {
	ID            uuid.UUID `json:"id"`
	Event         string    `json:"event"`
	StartedAt     time.Time `json:"started_at"`      // the first attempt
	LastAttemptAt time.Time `json:"last_attempt_at"` // the latest
	Status        int       `json:"status"`          // HTTP status; 0 when no response came back
	Result        string    `json:"result"`          // "ok", or one of notify.DeliveryErrors
	Attempts      int       `json:"attempts"`
	Retrying      bool      `json:"retrying"`
	// DropReason is set only when Result is "dropped" (#499): one of
	// notify.DropReasons. Absent from the JSON otherwise.
	DropReason string `json:"drop_reason,omitempty"`
}

// RecordWebhookAttempt stores an attempt on its delivery's row and trims the
// hook's history to WebhookHistoryLimit.
func (s *Store) RecordWebhookAttempt(ctx context.Context, a WebhookAttempt) error {
	result := a.Result.Error
	if result == "" {
		result = "ok"
	}
	if err := s.q.UpsertWebhookDelivery(ctx, dbgen.UpsertWebhookDeliveryParams{
		ID: a.DeliveryID, WebhookID: a.HookID, EventType: a.EventType, Event: a.Event,
		At: a.Result.At, Status: int32(a.Result.Status), Result: result, Retrying: a.Retrying,
	}); err != nil {
		return fmt.Errorf("recording webhook delivery attempt %s: %w", a.DeliveryID, err)
	}
	if err := s.q.PruneWebhookDeliveries(ctx, dbgen.PruneWebhookDeliveriesParams{
		HookID: a.HookID, KeepN: WebhookHistoryLimit,
	}); err != nil {
		return fmt.Errorf("trimming webhook %s history: %w", a.HookID, err)
	}
	return nil
}

// MarkWebhookDeliveryDropped turns a delivery's "retrying" entry into
// "dropped" with the reason (#499). Any other entry, or none, is left as it is.
func (s *Store) MarkWebhookDeliveryDropped(ctx context.Context, hookID, deliveryID uuid.UUID, reason string) error {
	if err := s.q.MarkWebhookDeliveryDropped(ctx, dbgen.MarkWebhookDeliveryDroppedParams{
		ID: deliveryID, WebhookID: hookID, Reason: reason,
	}); err != nil {
		return fmt.Errorf("marking webhook delivery %s dropped: %w", deliveryID, err)
	}
	return nil
}

// ListWebhookDeliveries returns a hook's history, newest first.
func (s *Store) ListWebhookDeliveries(ctx context.Context, hookID uuid.UUID) ([]WebhookDeliveryRecord, error) {
	rows, err := s.q.ListWebhookDeliveries(ctx, hookID)
	if err != nil {
		return nil, fmt.Errorf("listing webhook %s deliveries: %w", hookID, err)
	}
	out := make([]WebhookDeliveryRecord, len(rows))
	for i, r := range rows {
		out[i] = WebhookDeliveryRecord{ID: r.ID, Event: r.EventType,
			StartedAt: r.CreatedAt.UTC(), LastAttemptAt: r.LastAttemptAt.UTC(),
			Status: int(r.Status), Result: r.Result, Attempts: int(r.Attempts), Retrying: r.Retrying, DropReason: r.DropReason}
	}
	return out, nil
}

// GetWebhookDeliveryEvent returns the stored event of one delivery of one
// hook. The error wraps sql.ErrNoRows when there is no such delivery.
func (s *Store) GetWebhookDeliveryEvent(ctx context.Context, hookID, deliveryID uuid.UUID) ([]byte, error) {
	ev, err := s.q.GetWebhookDeliveryEvent(ctx, dbgen.GetWebhookDeliveryEventParams{ID: deliveryID, WebhookID: hookID})
	if err != nil {
		return nil, fmt.Errorf("getting webhook delivery %s: %w", deliveryID, err)
	}
	return ev, nil
}
