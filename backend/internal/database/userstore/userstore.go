// Package userstore implements domain/user.Store against PostgreSQL via sqlc.
package userstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/dbretry"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"

	"github.com/jackc/pgx/v5/pgconn"
)

// Store implements user.Store.
type Store struct {
	q  *dbgen.Queries
	db *sql.DB // nil: SetSessionMFA runs on q as it is; see database.InTx

	// key seals TOTP secrets and opens them. nil: a secret cannot be written,
	// and a sealed one reads as unset (see sealMFA and revealMFA).
	key *atrest.Key

	// retryPause replaces the wait between lifecycleWrite attempts. Nil in
	// production, which waits a jittered 10-50 ms; a test sets it to hold the
	// next attempt until the transaction that killed the last one has
	// finished, because a fixed delay cannot promise that on a loaded runner.
	retryPause func(ctx context.Context) error
}

// WithKey returns a Store that seals TOTP secrets under k and opens them. The
// key is never stored.
func (s *Store) WithKey(k *atrest.Key) *Store {
	c := *s
	c.key = k
	return &c
}

// New returns a Store backed by the given Queries.
func New(q *dbgen.Queries) *Store { return &Store{q: q} }

// NewWithDB is New with db for SetSessionMFA to begin its transaction on.
// Production uses it; the integration harness uses New, and see database.InTx
// for what that does not exercise.
func NewWithDB(q *dbgen.Queries, db *sql.DB) *Store { return &Store{q: q, db: db} }

func (s *Store) Create(ctx context.Context, u user.User) error {
	return create(ctx, s.q, s.key, u)
}

// CreateReleasingDeleted frees the address and creates the account in one
// transaction, so a create that fails puts the old row back as it was. When
// two callers want the same deleted address, the second one's release waits
// for the first to commit, then matches nothing (the row's address has
// changed), and its insert meets the first one's account: ErrEmailTaken, which
// rolls this transaction back.
func (s *Store) CreateReleasingDeleted(ctx context.Context, u user.User, scope user.ReleaseScope) ([]uuid.UUID, error) {
	var released []uuid.UUID
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		ids, err := q.ReleaseDeletedUserEmail(ctx, dbgen.ReleaseDeletedUserEmailParams{
			Email: u.Email, CreatedBy: string(scope), OidcProvider: u.OIDCProvider, OidcSubject: u.OIDCSubject,
		})
		if err != nil {
			return fmt.Errorf("releasing deleted address: %w", err)
		}
		released = ids // none: nothing deleted held it
		// A live holder, in any capitals, is refused by the unique index: every
		// address is stored in lower case (migration 000090).
		return create(ctx, q, s.key, u)
	})
	if err != nil {
		return nil, err
	}
	return released, nil
}

// GetByEmailAnyState: see the GetUserByEmailAnyState query.
func (s *Store) GetByEmailAnyState(ctx context.Context, email string) (user.User, error) {
	row, err := s.q.GetUserByEmailAnyState(ctx, email)
	if err != nil {
		return user.User{}, wrapNotFound(err, "user by email", email)
	}
	return s.fromRow(row), nil
}

// RelinkSAMLSubject: see the RelinkSAMLSubject query.
func (s *Store) RelinkSAMLSubject(ctx context.Context, id uuid.UUID, provider, subject, displayName string) (user.User, bool, error) {
	row, err := s.q.RelinkSAMLSubject(ctx, dbgen.RelinkSAMLSubjectParams{
		ID: id, SamlProvider: provider, SamlSubject: subject,
		DisplayName: sql.NullString{String: displayName, Valid: displayName != ""},
	})
	switch {
	case err == nil:
		return s.fromRow(row), true, nil
	case errors.Is(err, sql.ErrNoRows), samlSubjectTaken(err):
		return user.User{}, false, nil
	}
	return user.User{}, false, fmt.Errorf("relinking SAML subject: %w", err)
}

// RelinkSAMLSubjectFrom: see the RelinkSAMLSubjectFrom query.
func (s *Store) RelinkSAMLSubjectFrom(ctx context.Context, id uuid.UUID, provider, oldSubject, subject, displayName string) (user.User, bool, error) {
	row, err := s.q.RelinkSAMLSubjectFrom(ctx, dbgen.RelinkSAMLSubjectFromParams{
		ID: id, SamlProvider: provider, OldSubject: oldSubject, SamlSubject: subject,
		DisplayName: sql.NullString{String: displayName, Valid: displayName != ""},
	})
	switch {
	case err == nil:
		return s.fromRow(row), true, nil
	case errors.Is(err, sql.ErrNoRows), samlSubjectTaken(err):
		return user.User{}, false, nil
	}
	return user.User{}, false, fmt.Errorf("relinking SAML subject from the one the prompt saw: %w", err)
}

// LinkSAMLSubject: see the LinkLocalUserToSAMLSubject query.
func (s *Store) LinkSAMLSubject(ctx context.Context, id uuid.UUID, email, provider, subject, displayName string) (user.User, bool, error) {
	row, err := s.q.LinkLocalUserToSAMLSubject(ctx, dbgen.LinkLocalUserToSAMLSubjectParams{
		ID: id, Email: email, SamlProvider: provider, SamlSubject: subject,
		DisplayName: sql.NullString{String: displayName, Valid: displayName != ""},
	})
	switch {
	case err == nil:
		return s.fromRow(row), true, nil
	case errors.Is(err, sql.ErrNoRows), samlSubjectTaken(err):
		return user.User{}, false, nil
	}
	return user.User{}, false, fmt.Errorf("linking SAML subject: %w", err)
}

func create(ctx context.Context, q *dbgen.Queries, k *atrest.Key, u user.User) error {
	sealed, fp, err := sealMFA(ctx, q, k, u.ID, u.MFASecret)
	if err != nil {
		return err
	}
	n, err := q.CreateUser(ctx, dbgen.CreateUserParams{
		ID:           u.ID,
		Email:        u.Email,
		DisplayName:  u.DisplayName,
		Role:         string(u.Role),
		PasswordHash: u.PasswordHash,
		MfaSecret:    sealed,
		MfaEnabled:   u.MFAEnabled,
		SamlSubject:  u.SAMLSubject,
		OidcSubject:  u.OIDCSubject,
		SamlProvider: u.SAMLProvider,
		OidcProvider: u.OIDCProvider,
		CreatedAt:    u.CreatedAt,
		UpdatedAt:    u.UpdatedAt,
		MfaFp:        fp,

		FirstPasswordAllowed: u.FirstPasswordAllowed,
	})
	if err != nil {
		return err
	}
	// Any unique index, as UpdateProfile reads it: the address is the one a
	// caller can hit (see the CreateUser query).
	if n == 0 {
		return user.ErrEmailTaken
	}
	return nil
}

func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (user.User, error) {
	row, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		return user.User{}, wrapNotFound(err, "user", id.String())
	}
	return s.fromRow(row), nil
}

func (s *Store) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]user.User, error) {
	rows, err := s.q.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("getting users by id: %w", err)
	}
	out := make([]user.User, len(rows))
	for i, r := range rows {
		out[i] = s.fromRow(r)
	}
	return out, nil
}

func (s *Store) GetByEmail(ctx context.Context, email string) (user.User, error) {
	row, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		return user.User{}, wrapNotFound(err, "user by email", email)
	}
	return s.fromRow(row), nil
}

// ServiceAccountName returns the display name (the OAuth client's name) of the
// service account with this address, or ErrNotFound. GetByEmail never finds one;
// this exists so go-help-desk unlock can refuse it by name (#497).
func (s *Store) ServiceAccountName(ctx context.Context, email string) (string, error) {
	name, err := s.q.GetServiceAccountNameByEmail(ctx, email)
	if err != nil {
		return "", wrapNotFound(err, "service account by email", email)
	}
	return name, nil
}

func (s *Store) GetBySAMLSubject(ctx context.Context, provider, subject string) (user.User, error) {
	row, err := s.q.GetUserBySAMLSubject(ctx, dbgen.GetUserBySAMLSubjectParams{SamlProvider: provider, SamlSubject: subject})
	if err != nil {
		return user.User{}, wrapNotFound(err, "user by SAML subject", subject)
	}
	return s.fromRow(row), nil
}

func (s *Store) GetByOIDCSubject(ctx context.Context, provider, subject string) (user.User, error) {

	row, err := s.q.GetUserByOIDCSubject(ctx, dbgen.GetUserByOIDCSubjectParams{OidcProvider: provider, OidcSubject: subject})

	if err != nil {
		return user.User{}, wrapNotFound(err, "user by OIDC subject", subject)
	}

	return s.fromRow(row), nil
}

// NameSAMLProvider: see the NameSAMLProvider query.
func (s *Store) NameSAMLProvider(ctx context.Context, source, entityID string) error {
	if _, err := s.q.NameSAMLProvider(ctx, dbgen.NameSAMLProviderParams{Source: source, EntityID: entityID}); err != nil {
		return fmt.Errorf("naming the SAML provider of existing links: %w", err)
	}
	return nil
}

// ClearSSOLinks: see the ClearSAMLLinks query. Accounts linked at a retired
// provider are few enough, and this rare enough, for one entry each.
func (s *Store) ClearSSOLinks(ctx context.Context, protocol, provider string, actorID *uuid.UUID) (user.ClearedLinks, error) {
	var out user.ClearedLinks
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		clear, kept, flag := q.ClearSAMLLinks, q.ListSAMLLinkedWithoutPassword, "saml_subject_changed"
		if protocol == "oidc" {
			clear, kept, flag = q.ClearOIDCLinks, q.ListOIDCLinkedWithoutPassword, "oidc_subject_changed"
		}
		ids, err := clear(ctx, provider)
		if err != nil {
			return fmt.Errorf("clearing single sign-on links: %w", err)
		}
		rows, err := kept(ctx, provider)
		if err != nil {
			return fmt.Errorf("listing the links kept: %w", err)
		}
		out = user.ClearedLinks{Cleared: len(ids)}
		for _, r := range rows {
			out.Kept = append(out.Kept, s.fromRow(r))
		}
		if len(ids) == 0 {
			return nil
		}
		entries := auditstore.New(q)
		for _, id := range ids {
			if err := entries.Create(ctx, audit.Entry{
				ID: uuid.New(), ActorID: actorID, EntityType: "user", EntityID: id, Action: "sso_binding_cleared",
				After: map[string]any{flag: true}, CreatedAt: time.Now(),
			}); err != nil {
				return fmt.Errorf("auditing a cleared link: %w", err)
			}
		}
		return entries.Create(ctx, audit.Entry{
			ID: uuid.New(), ActorID: actorID, EntityType: "setting", EntityID: admin.SecuritySettingsEntityID,
			Action: "sso_links_cleared", After: map[string]any{"auth": protocol, "count": len(ids)}, CreatedAt: time.Now(),
		})
	})
	if err != nil {
		return user.ClearedLinks{}, err
	}
	return out, nil
}

// ListSSOLinksNotKept: see the ListSAMLLinksNotKept query.
func (s *Store) ListSSOLinksNotKept(ctx context.Context, protocol, from, to string) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	var err error
	if protocol == "oidc" {
		ids, err = s.q.ListOIDCLinksNotKept(ctx, dbgen.ListOIDCLinksNotKeptParams{OldProvider: from, NewProvider: to})
	} else {
		ids, err = s.q.ListSAMLLinksNotKept(ctx, dbgen.ListSAMLLinksNotKeptParams{OldProvider: from, NewProvider: to})
	}
	if err != nil {
		return nil, fmt.Errorf("listing the links a rename leaves: %w", err)
	}
	return ids, nil
}

func (s *Store) ListSSOLinks(ctx context.Context) ([]user.SSOLinks, error) {
	rows, err := s.q.ListSSOLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("counting single sign-on links: %w", err)
	}
	out := make([]user.SSOLinks, len(rows))
	for i, r := range rows {
		out[i] = user.SSOLinks{Protocol: r.Protocol, Provider: r.Provider, Accounts: int(r.Accounts)}
	}
	return out, nil
}

// samlSubjectTaken is the database's refusal to give a second live account a
// NameID: two links raced. It reads as "not applied", so the caller looks again
// and finds the account that holds it.
func samlSubjectTaken(err error) bool {
	return database.IsConstraint(err, "23505", "users_saml_subject_idx")
}

// inertViolation turns the database's refusal to give a service account a way
// to sign in (users_service_account_inert) into user.ErrServiceAccount, so a
// caller can answer it. Any other error, and nil, come back unchanged.
func inertViolation(err error) error {
	if database.IsConstraint(err, "23514", "users_service_account_inert") {
		return user.ErrServiceAccount
	}
	return err
}

func (s *Store) GetByIDAdmin(ctx context.Context, id uuid.UUID) (user.User, error) {
	row, err := s.q.GetUserByIDAdmin(ctx, id)
	if err != nil {
		return user.User{}, wrapNotFound(err, "user", id.String())
	}
	return s.fromRow(row), nil
}

func (s *Store) Enable(ctx context.Context, id uuid.UUID) error {
	return s.q.EnableUser(ctx, id)
}

// ClearFactors removes the account's authenticator and every passkey and ends
// every session in one statement (see the ClearFactors query), and returns how
// many passkeys went (TestClearFactors). Its MCP connections end in the same
// transaction, with a sweep and the connections_revoked entry. actorID is nil
// for the server console; reason is user.ConnReasonMFAReset or
// user.ConnReasonUnlocked.
func (s *Store) ClearFactors(ctx context.Context, id uuid.UUID, actorID *uuid.UUID, reason string) (int, error) {
	var passkeys int
	applied, _, err := s.lifecycleWrite(ctx, id, actorID, reason,
		func(q *dbgen.Queries) (int64, int64, error) {
			row, err := q.ClearFactors(ctx, id)
			if err == nil && row.UsersCleared == 0 {
				err = sql.ErrNoRows
			}
			passkeys = int(row.PasskeysRemoved)
			return 0, row.ConnectionsRevoked, err
		}, nil, s.sweepConnections(ctx, id))
	if err != nil {
		return 0, fmt.Errorf("clearing factors for user %s: %w", id, err)
	}
	if !applied {
		return 0, fmt.Errorf("%w: user %s", ErrNotFound, id)
	}
	return passkeys, nil
}

// ClaimMFAAttempt takes one attempt off the account's TOTP budget before the
// code is checked, and reports the count and the lock afterwards.
func (s *Store) ClaimMFAAttempt(ctx context.Context, id uuid.UUID, maxAttempts int, lockFor, maxLock time.Duration) (int, *time.Time, error) {
	row, err := s.q.ClaimMFAAttempt(ctx, dbgen.ClaimMFAAttemptParams{
		ID:             id,
		MaxAttempts:    int32(maxAttempts),
		LockSeconds:    int32(lockFor / time.Second),
		MaxLockSeconds: int32(maxLock / time.Second),
	})
	if err != nil {
		return 0, nil, fmt.Errorf("claiming MFA attempt: %w", err)
	}
	return int(row.MfaFailedAttempts), database.TimePtr(row.MfaLockedUntil), nil
}

func (s *Store) ClearMFAFailures(ctx context.Context, id uuid.UUID) error {
	return s.q.ClearMFAFailures(ctx, id)
}

// AcceptTOTPStep records step as the account's last accepted TOTP step and
// clears the attempt count, in one statement (S-21). It reports whether it
// did: false when the step is not after the last one, or the secret is no
// longer the account's (compared by fingerprint, since the stored value is
// sealed).
func (s *Store) AcceptTOTPStep(ctx context.Context, id uuid.UUID, secret string, step int64) (bool, error) {
	n, err := s.q.AcceptTOTPStep(ctx, dbgen.AcceptTOTPStepParams{ID: id, Fp: auth.TOTPFingerprint(secret), Step: step})
	if err != nil {
		return false, fmt.Errorf("accepting TOTP step: %w", err)
	}
	return n == 1, nil
}

// SetTemporaryPassword stores an emailed password and its audit entry together:
// see user.Store. A write that fails leaves the password unusable, and the
// caller mails another, so nothing is in force without its entry.
func (s *Store) SetTemporaryPassword(ctx context.Context, id uuid.UUID, sentTo, hash string, expiresAt time.Time, entry audit.Entry) (bool, error) {
	var stored bool
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		n, err := q.SetTemporaryPassword(ctx, dbgen.SetTemporaryPasswordParams{
			ID: id, SentTo: sentTo, PasswordHash: hash, ExpiresAt: expiresAt,
		})
		if err != nil {
			return err
		}
		if stored = n == 1; !stored {
			return nil
		}
		if err := auditstore.New(q).Create(ctx, entry); err != nil {
			return fmt.Errorf("writing the audit entry: %w", err)
		}
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("setting a temporary password for user %s: %w", id, inertViolation(err))
	}
	return stored, nil
}

// AdminSetPassword stores hash and, in the same transaction, ends the account's
// MCP connections with their connections_revoked entry. With revokeKeys every
// API key the account owns goes too, after the statement holds the account's
// row, so a key insert that was waiting on the row is deleted as well. Keep it
// in this transaction: as a separate step a failure could skip it
// (TestAdminPasswordReset_AKeyRevocationThatFailsChangesNothing).
func (s *Store) AdminSetPassword(ctx context.Context, id uuid.UUID, hash string, actorID *uuid.UUID, revokeKeys bool) error {
	var sweepKeys func(q *dbgen.Queries) (int64, error)
	if revokeKeys {
		sweepKeys = func(q *dbgen.Queries) (int64, error) { return q.DeleteAllAPIKeysForUser(ctx, id) }
	}
	applied, _, err := s.lifecycleWrite(ctx, id, actorID, user.ConnReasonPasswordReset,
		func(q *dbgen.Queries) (int64, int64, error) {
			row, err := q.AdminSetPassword(ctx, dbgen.AdminSetPasswordParams{ID: id, PasswordHash: hash})
			return 0, row.ConnectionsRevoked, err
		}, sweepKeys, s.sweepConnections(ctx, id))
	if err != nil {
		return fmt.Errorf("setting password for user %s: %w", id, inertViolation(err))
	}
	if !applied {
		return fmt.Errorf("%w: user %s", ErrNotFound, id)
	}
	return nil
}

func (s *Store) List(ctx context.Context, limit, offset int) ([]user.User, error) {
	rows, err := s.q.ListUsers(ctx, dbgen.ListUsersParams{
		Limit:  database.PageInt32(limit),
		Offset: database.PageInt32(offset),
	})
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	out := make([]user.User, len(rows))
	for i, r := range rows {
		out[i] = s.fromRow(r)
	}
	return out, nil
}

func (s *Store) SearchAdmin(ctx context.Context, role, q string, serviceAccount, disabled *bool, limit, offset int) ([]user.User, int64, error) {
	pattern := database.EscapeLike(q)
	svc := nullBool(serviceAccount)
	dis := nullBool(disabled)
	rows, err := s.q.SearchUsersAdmin(ctx, dbgen.SearchUsersAdminParams{
		Role:           role,
		ServiceAccount: svc,
		Disabled:       dis,
		Q:              pattern,
		PageLimit:      database.PageInt32(limit),
		PageOffset:     database.PageInt32(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("searching users (admin): %w", err)
	}
	total, err := s.q.CountSearchUsersAdmin(ctx, dbgen.CountSearchUsersAdminParams{Role: role, Q: pattern, ServiceAccount: svc, Disabled: dis})
	if err != nil {
		return nil, 0, fmt.Errorf("counting users (admin): %w", err)
	}
	out := make([]user.User, len(rows))
	for i, r := range rows {
		out[i] = s.fromRow(r)
	}
	return out, total, nil
}

// LookupRequesters is the requester picker's search: up to ten accounts a
// ticket can be filed for (not disabled, deleted or a service identity) whose
// name or address contains q, by display name. One query.
func (s *Store) LookupRequesters(ctx context.Context, q string) ([]user.User, error) {
	rows, err := s.q.LookupRequesters(ctx, database.EscapeLike(q))
	if err != nil {
		return nil, fmt.Errorf("looking up requesters: %w", err)
	}
	out := make([]user.User, len(rows))
	for i, r := range rows {
		out[i] = s.fromRow(r)
	}
	return out, nil
}

// LookupRequesterByID is LookupRequesters for one id: user.ErrNotFound for an
// account that does not exist and for one the search would not have found.
func (s *Store) LookupRequesterByID(ctx context.Context, id uuid.UUID) (user.User, error) {
	row, err := s.q.LookupRequesterByID(ctx, id)
	if err != nil {
		return user.User{}, wrapNotFound(err, "requester", id.String())
	}
	return s.fromRow(row), nil
}

// LookupRequesterByEmail is LookupRequesterByID for a typed address, compared
// ignoring case.
func (s *Store) LookupRequesterByEmail(ctx context.Context, email string) (user.User, error) {
	row, err := s.q.LookupRequesterByEmail(ctx, email)
	if err != nil {
		return user.User{}, wrapNotFound(err, "requester by email", email)
	}
	return s.fromRow(row), nil
}

// DisableUnlessLastAdmin, SoftDeleteUnlessLastAdmin and SetRoleUnlessLastAdmin
// check and write in one statement, so two racing cannot both be allowed
// (TestLastAdminGuard_SerialisesTwoRemovals). Each reports whether it applied
// and how many API keys went (C-03); keepScopes is the NEW role's ceiling
// (empty: every key goes). canSignIn is the administrators with a way in
// (user.StrandedAdmins): removing one needs another. Keys and audit entry commit
// with the change, or nothing does.
func (s *Store) DisableUnlessLastAdmin(ctx context.Context, id uuid.UUID, canSignIn []uuid.UUID, actorID *uuid.UUID) (bool, int64, error) {
	return s.lifecycleWrite(ctx, id, actorID, user.ConnReasonDisabled,
		func(q *dbgen.Queries) (int64, int64, error) {
			row, err := q.DisableUserUnlessLastAdmin(ctx, dbgen.DisableUserUnlessLastAdminParams{ID: id, CanSignIn: idArray(canSignIn)})
			return row.KeysRevoked, row.ConnectionsRevoked, err
		},
		func(q *dbgen.Queries) (int64, error) { return q.DeleteAllAPIKeysForUser(ctx, id) },
		s.sweepConnections(ctx, id))
}

func (s *Store) SoftDeleteUnlessLastAdmin(ctx context.Context, id uuid.UUID, canSignIn []uuid.UUID, actorID *uuid.UUID) (bool, int64, error) {
	return s.lifecycleWrite(ctx, id, actorID, user.ConnReasonDeleted,
		func(q *dbgen.Queries) (int64, int64, error) {
			row, err := q.SoftDeleteUserUnlessLastAdmin(ctx, dbgen.SoftDeleteUserUnlessLastAdminParams{ID: id, CanSignIn: idArray(canSignIn)})
			return row.KeysRevoked, row.ConnectionsRevoked, err
		},
		func(q *dbgen.Queries) (int64, error) { return q.DeleteAllAPIKeysForUser(ctx, id) },
		s.sweepConnections(ctx, id))
}

func (s *Store) SetRoleUnlessLastAdmin(ctx context.Context, id uuid.UUID, role string, keepScopes []string, canSignIn []uuid.UUID, actorID *uuid.UUID) (bool, int64, error) {
	if keepScopes == nil {
		// A NULL array makes cardinality() NULL, which is neither "empty" nor
		// "not empty": the statement would delete nothing for a requester.
		keepScopes = []string{}
	}
	// The role the account already holds changes nothing: the statement says so
	// (role_changed), and then nothing of the connections is swept either.
	var changed bool
	// An administrator changing their own role acted as the role they held before
	// the change. The entries of this change carry that role, set below from the
	// row the statement returned; every other change leaves the stamp to the
	// database (owner decision Q3).
	var selfRole *string
	if actorID != nil && *actorID == id {
		selfRole = new(string)
	}
	return s.lifecycleWriteAs(ctx, id, actorID, selfRole, user.ConnReasonRoleChange,
		func(q *dbgen.Queries) (int64, int64, error) {
			row, err := q.SetUserRoleUnlessLastAdmin(ctx, dbgen.SetUserRoleUnlessLastAdminParams{
				ID: id, Role: role, KeepScopes: keepScopes, CanSignIn: idArray(canSignIn),
			})
			if err != nil {
				return 0, 0, err
			}
			if selfRole != nil {
				*selfRole = row.RoleBefore
			}
			changed = row.RoleChanged
			if changed {
				// Written after the statement, in its transaction. It takes no lock
				// of its own: the role before and the copy-row count are read by the
				// statement itself, from the snapshot it began with (see
				// queries/users.sql), so the lock order is the one it always was.
				if err := s.writeRoleChanged(ctx, q, id, actorID, stampedAs(selfRole), row.RoleBefore, role, row.GrantedRows, row.ExemptBefore); err != nil {
					return 0, 0, err
				}
			}
			return row.KeysRevoked, row.ConnectionsRevoked, nil
		},
		func(q *dbgen.Queries) (int64, error) {
			return q.RevokeAPIKeysOutsideScopes(ctx, dbgen.RevokeAPIKeysOutsideScopesParams{
				UserID: id, KeepScopes: keepScopes,
			})
		},
		func(q *dbgen.Queries) (int64, error) {
			if !changed {
				return 0, nil
			}
			return q.DeleteUserConnections(ctx, id)
		})
}

// stampedAs is the actor role an entry is written with: the value of role, or ""
// (left to the database) when role is nil.
func stampedAs(role *string) string {
	if role == nil {
		return ""
	}
	return *role
}

// idArray is ids, never NULL: `x <> ALL(NULL)` is NULL, and the guarded
// statements would refuse every change.
func idArray(ids []uuid.UUID) []uuid.UUID {
	return append([]uuid.UUID{}, ids...)
}

// SetDomainExemption sets the allowed-domain exemption of a live administrator
// and writes its user.domain_exemption_changed entry in the same transaction: an
// entry committed apart from the change it describes is not an audit trail, so
// an entry the database refuses undoes the flag. False means nothing applied
// (not a live administrator, or the value it already holds); the service reads
// the account to say which, and nothing is audited. No session ends.
func (s *Store) SetDomainExemption(ctx context.Context, id uuid.UUID, exempt bool, actorID *uuid.UUID) (bool, error) {
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		if _, err := q.SetDomainExemption(ctx, dbgen.SetDomainExemptionParams{ID: id, Exempt: exempt}); err != nil {
			return err
		}
		if err := auditstore.New(q).Create(ctx, audit.Entry{
			ID: uuid.New(), ActorID: actorID, EntityType: "user", EntityID: id,
			Action: "user.domain_exemption_changed",
			Before: map[string]any{"domain_exempt": !exempt},
			After:  map[string]any{"domain_exempt": exempt},
		}); err != nil {
			return fmt.Errorf("writing the domain exemption entry: %w", err)
		}
		return nil
	})
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	}
	return false, fmt.Errorf("setting the domain exemption: %w", err)
}

// writeRoleChanged writes the user.role_changed entry for a change that applied,
// in the change's own transaction: the actor, the account, the role before and
// after, and how many of the account's copy rows with a staff grant changed
// their tier with it (T4). Counts only: no address is written. A crossing of the
// staff line moves every such row (their base tier is never reply_notes); a
// move between staff and administrator moves none.
func (s *Store) writeRoleChanged(ctx context.Context, q *dbgen.Queries, id uuid.UUID, actorID *uuid.UUID, actorRole string, before, after string, granted int64, exemptBefore bool) error {
	var widened, narrowed int64
	switch fromStaffLine, toStaffLine := staffLine(before), staffLine(after); {
	case !fromStaffLine && toStaffLine:
		widened = granted
	case fromStaffLine && !toStaffLine:
		narrowed = granted
	}
	beforeKeys := map[string]any{"role": before}
	afterKeys := map[string]any{"role": after, "cc_grants_widened": widened, "cc_grants_narrowed": narrowed}
	if exemptBefore {
		// The change dropped the exemption (the statement clears it): say so
		// here, so the demotion needs no second entry.
		beforeKeys["domain_exempt"] = true
		afterKeys["domain_exempt"] = false
	}
	if err := auditstore.New(q).Create(ctx, audit.Entry{
		ID: uuid.New(), ActorID: actorID, ActorRole: actorRole, EntityType: "user", EntityID: id,
		Action: "user.role_changed",
		Before: beforeKeys,
		After:  afterKeys,
	}); err != nil {
		return fmt.Errorf("writing the role change entry: %w", err)
	}
	return nil
}

// staffLine reports whether a role sees what staff see on a ticket (staff and
// administrators), the line a copy's tier changes across (T4).
func staffLine(role string) bool {
	return role == string(user.RoleStaff) || role == string(user.RoleAdmin)
}

// sweepConnections is lifecycleWrite's step 3 for id's account.
func (s *Store) sweepConnections(ctx context.Context, id uuid.UUID) func(q *dbgen.Queries) (int64, error) {
	return func(q *dbgen.Queries) (int64, error) { return q.DeleteUserConnections(ctx, id) }
}

// lifecycleWrite runs one account change that ends the account's API keys and MCP
// connections, in one transaction: the statement; a second DELETE of keys and of
// connections (their own snapshot catches a create that was in flight); then the
// audit entries. "No row" means refused: nothing was written. An entry that cannot
// be written undoes the whole change (TestLifecycle_AuditFailureUndoesTheChange,
// TestLifecycle_SweepsAnApprovalThatWasInFlight).
//
// Keep the retry (dbretry, as txrunner.InTx, more than one attempt: #508). These
// statements lock every administrator row first and can deadlock with an
// assignment writing its audit row; without it a disable fails with a 500 and
// does nothing (TestLifecycleWrite_Attempts). Without a database handle (server
// unlock, and the tests) the steps run on the Queries given, in the caller's
// transaction.
func (s *Store) lifecycleWrite(ctx context.Context, id uuid.UUID, actorID *uuid.UUID, reason string,
	first func(q *dbgen.Queries) (keys, connections int64, err error),
	sweepKeys, sweepConnections func(q *dbgen.Queries) (int64, error)) (bool, int64, error) {
	return s.lifecycleWriteAs(ctx, id, actorID, nil, reason, first, sweepKeys, sweepConnections)
}

// lifecycleWriteAs is lifecycleWrite with the actor's role for its entries. A
// non-nil actorRole is read when the entries are written, after first has run,
// so first may set it (the self role change does). The nil value, and "", leave
// the stamp to the database.
func (s *Store) lifecycleWriteAs(ctx context.Context, id uuid.UUID, actorID *uuid.UUID, actorRole *string, reason string,
	first func(q *dbgen.Queries) (keys, connections int64, err error),
	sweepKeys, sweepConnections func(q *dbgen.Queries) (int64, error)) (bool, int64, error) {
	var revoked int64
	err := dbretry.Do(ctx, s.retryPause, func() error {
		revoked = 0
		return database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
			keys, conns, err := first(q)
			if err != nil {
				return err
			}
			if sweepKeys != nil {
				m, err := sweepKeys(q)
				if err != nil {
					return fmt.Errorf("deleting the keys the statement could not see: %w", err)
				}
				keys += m
			}
			m, err := sweepConnections(q)
			if err != nil {
				return fmt.Errorf("deleting the connections the statement could not see: %w", err)
			}
			conns += m
			if keys > 0 {
				if err := auditstore.New(q).Create(ctx, audit.Entry{
					ID: uuid.New(), ActorID: actorID, ActorRole: stampedAs(actorRole), EntityType: "user", EntityID: id,
					Action: "api_keys_revoked",
					After:  map[string]any{"keys_revoked": keys, "key_revocation_reason": reason},
				}); err != nil {
					return fmt.Errorf("writing the key revocation entry: %w", err)
				}
			}
			if conns > 0 {
				e := connection.UserRevokedEntry(time.Now(), actorID, id, conns, reason)
				e.ActorRole = stampedAs(actorRole)
				if err := auditstore.New(q).Create(ctx, e); err != nil {
					return fmt.Errorf("writing the connection revocation entry: %w", err)
				}
			}
			revoked = keys // read only after a nil error: a killed attempt changed nothing
			return nil
		})
	})
	switch {
	case err == nil:
		return true, revoked, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, 0, nil
	}
	return false, 0, fmt.Errorf("account change: %w", inertViolation(err))
}

// CountOtherActiveAdmins counts the administrators this instance would still
// have if the given user stopped being one.
func (s *Store) CountOtherActiveAdmins(ctx context.Context, excluding uuid.UUID) (int64, error) {
	return s.q.CountOtherActiveAdmins(ctx, excluding)
}

// ListActiveAdmins returns every administrator who is neither disabled nor
// soft-deleted.
func (s *Store) ListActiveAdmins(ctx context.Context) ([]user.User, error) {
	rows, err := s.q.ListActiveAdmins(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing active admins: %w", err)
	}
	out := make([]user.User, len(rows))
	for i, r := range rows {
		out[i] = s.fromRow(r)
	}
	return out, nil
}

// EmailIsTaken reports whether any row holds this address, deleted rows
// included — which is what the unique constraint covers.
func (s *Store) EmailIsTaken(ctx context.Context, email string) (bool, error) {
	taken, err := s.q.EmailIsTaken(ctx, email)
	if err != nil {
		return false, fmt.Errorf("checking address: %w", err)
	}
	return taken, nil
}

// SetPasswordHash, SetMFA and SyncFederated each write the one thing they
// name, so a slow caller cannot write a stale copy of everything else back.
//
// disconnectApps is the owner's "Also disconnect connected apps" box: when
// true the account's MCP connections go in the same statement, with the
// connections_revoked entry in the same transaction (the owner is the actor);
// when false nothing of them is touched.
func (s *Store) SetPasswordHash(ctx context.Context, id uuid.UUID, hash string, from user.PasswordProof, disconnectApps bool) (int64, error) {
	sweep := s.sweepConnections(ctx, id)
	if !disconnectApps {
		sweep = func(*dbgen.Queries) (int64, error) { return 0, nil } // the box was not ticked: leave them
	}
	var epoch int64
	applied, _, err := s.lifecycleWrite(ctx, id, &id, user.ConnReasonOwnerPassword,
		func(q *dbgen.Queries) (int64, int64, error) {
			if err := passwordChangeMayWrite(ctx, q, id, from); err != nil {
				return 0, 0, err
			}
			row, err := q.SetUserPasswordHash(ctx, dbgen.SetUserPasswordHashParams{
				ID: id, PasswordHash: hash, DisconnectApps: disconnectApps,
				VerifiedHash: from.VerifiedHash, SessionEpoch: from.SessionEpoch,
			})
			epoch = row.SessionEpoch
			return 0, row.ConnectionsRevoked, err
		}, nil, sweep)
	if err != nil {
		return 0, fmt.Errorf("setting password: %w", inertViolation(err))
	}
	if applied {
		return epoch, nil
	}
	// No row: say which of the three it was. Only the answer depends on this
	// read; the statement's own WHERE is what refused.
	u, err := s.GetByID(ctx, id)
	if err != nil {
		return 0, err
	}
	if u.PasswordHash != from.VerifiedHash {
		return 0, user.ErrCurrentPasswordChanged
	}
	return 0, user.ErrSessionStale
}

// passwordChangeMayWrite is an own password change's check under the account's
// row lock: the proved hash and epoch first (user.ErrCurrentPasswordChanged,
// then user.ErrSessionStale), then that the caller's session is still a live
// row. The session check is needed because the first factor moves no epoch, so a
// session ended by id mid-request would pass
// (TestChangePassword_FromSessionEndedInFlightWritesNothing). A deleted account
// answers sql.ErrNoRows.
func passwordChangeMayWrite(ctx context.Context, q *dbgen.Queries, id uuid.UUID, from user.PasswordProof) error {
	if err := q.LockUserForConnectionEnd(ctx, id); err != nil {
		return fmt.Errorf("locking the account: %w", err)
	}
	u, err := q.GetUserByID(ctx, id)
	if err != nil {
		return err
	}
	if u.PasswordHash != from.VerifiedHash {
		return user.ErrCurrentPasswordChanged
	}
	if u.SessionEpoch != from.SessionEpoch {
		return user.ErrSessionStale
	}
	if u.ServiceAccount {
		// A service account holds no session, and its own guard in the statement
		// refuses the change (user.ErrServiceAccount): that answer is left to it.
		return nil
	}
	return CallerMayAddPasskey(ctx, q, id, from.CallerSession)
}

// RehashPassword swaps oldHash for newHash only while oldHash is still stored,
// and reports whether it did. See the RehashUserPassword query.
func (s *Store) RehashPassword(ctx context.Context, id uuid.UUID, oldHash, newHash string) (bool, error) {
	n, err := s.q.RehashUserPassword(ctx, dbgen.RehashUserPasswordParams{ID: id, PasswordHash: oldHash, PasswordHash_2: newHash})
	if err != nil {
		return false, fmt.Errorf("rehashing password: %w", err)
	}
	return n == 1, nil
}

// CountBelowCost: see the CountUsersWithOldPasswordHash query.
func (s *Store) CountBelowCost(ctx context.Context, cost int) (int, error) {
	n, err := s.q.CountUsersWithOldPasswordHash(ctx, int32(cost))
	if err != nil {
		return 0, fmt.Errorf("counting old password hashes: %w", err)
	}
	return int(n), nil
}

// FactorHoldersByRole: see the CountFactorHoldersByRole query. Every role is in
// the map, zero included.
func (s *Store) FactorHoldersByRole(ctx context.Context) (map[user.Role]int, error) {
	rows, err := s.q.CountFactorHoldersByRole(ctx)
	if err != nil {
		return nil, fmt.Errorf("counting factor holders: %w", err)
	}
	out := map[user.Role]int{user.RoleAdmin: 0, user.RoleStaff: 0, user.RoleUser: 0}
	for _, r := range rows {
		out[user.Role(r.Role)] = int(r.Holders)
	}
	return out, nil
}

func (s *Store) SyncFederated(ctx context.Context, id uuid.UUID, email, displayName string) error {
	err := s.writeAddress(ctx, id, email, func(q *dbgen.Queries) error {
		return q.SyncFederatedUser(ctx, dbgen.SyncFederatedUserParams{
			ID: id, Email: email, DisplayName: displayName,
		})
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return user.ErrEmailTaken
		}
		return fmt.Errorf("syncing federated user: %w", err)
	}
	return nil
}

// AdoptOIDCSubject binds an OIDC subject to an existing account that still holds
// email (ignoring case); an empty displayName keeps the stored name. A deleted
// account holding the subject is retired first, in the same transaction, and its id
// returned for the audit (the subject is unique across deleted rows too). If the
// account is not adopted, the retirement rolls back
// (TestOIDCSignIn_AdoptingRetiresADeletedHoldersSubject).
func (s *Store) AdoptOIDCSubject(ctx context.Context, id uuid.UUID, email, provider, subject, displayName string) (bool, []uuid.UUID, error) {
	name := sql.NullString{String: displayName, Valid: displayName != ""}
	var released []uuid.UUID
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		ids, err := q.ReleaseDeletedOIDCSubject(ctx, dbgen.ReleaseDeletedOIDCSubjectParams{OidcProvider: provider, OidcSubject: subject})
		if err != nil {
			return fmt.Errorf("releasing deleted subject: %w", err)
		}
		released = ids
		_, err = q.AdoptUserByOIDCSubject(ctx, dbgen.AdoptUserByOIDCSubjectParams{
			ID: id, Email: email, OidcProvider: provider, OidcSubject: subject, DisplayName: name,
		})
		return err
	})
	switch {
	case err == nil:
		return true, released, nil
	case errors.Is(err, sql.ErrNoRows):
		// The row no longer meets the adoption rules. Refused, not broken.
		return false, nil, nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		// A live account already carries this subject. Same shape as the
		// address collision: tell the caller which rule it hit.
		return false, nil, user.ErrAccountLinkRefused
	}
	return false, nil, fmt.Errorf("adopting OIDC subject: %w", err)
}

// ClearSSOBinding: see the ClearSSOBinding query.
func (s *Store) ClearSSOBinding(ctx context.Context, id uuid.UUID) (user.ClearedBinding, bool, error) {
	row, err := s.q.ClearSSOBinding(ctx, id)
	switch {
	case err == nil:
		return user.ClearedBinding{SAML: row.HadSaml, OIDC: row.HadOidc}, true, nil
	case errors.Is(err, sql.ErrNoRows):
		return user.ClearedBinding{}, false, nil
	}
	return user.ClearedBinding{}, false, fmt.Errorf("clearing SSO binding: %w", err)
}

// nullBool is NULL for an unset switch, which the statement reads as "leave it".
func nullBool(b *bool) sql.NullBool {
	if b == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *b, Valid: true}
}

// SetEmailPreferences writes only the switches the patch names.
func (s *Store) SetEmailPreferences(ctx context.Context, id uuid.UUID, p user.EmailPreferencesPatch) error {
	if err := s.q.SetUserEmailPreferences(ctx, dbgen.SetUserEmailPreferencesParams{
		ID: id, Assigned: nullBool(p.Assigned), Activity: nullBool(p.Activity), Grp: nullBool(p.Group),
		Sla: nullBool(p.SLA),
	}); err != nil {
		return fmt.Errorf("setting email preferences: %w", err)
	}
	return nil
}

// SetTheme writes only the person's appearance choice (#709). It leaves
// updated_at alone: the account did not change.
func (s *Store) SetTheme(ctx context.Context, id uuid.UUID, t user.Theme) error {
	n, err := s.q.SetUserTheme(ctx, dbgen.SetUserThemeParams{ID: id, Theme: string(t)})
	if err != nil {
		return fmt.Errorf("setting theme: %w", err)
	}
	// The statement skips deleted accounts, so no row means the account is
	// gone or never existed, not that the write succeeded.
	if n == 0 {
		return fmt.Errorf("%w: user %s", ErrNotFound, id)
	}
	return nil
}

// writeAddress runs a write of users.email. Every one goes through it: a
// temporary password mailed to the old address is revoked in the same
// transaction, and a new account mail is queued for the new address. The worker
// keeps that mail if it cannot send it.
func (s *Store) writeAddress(ctx context.Context, id uuid.UUID, email string, write func(*dbgen.Queries) error) error {
	return database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		if err := q.LockUserForConnectionEnd(ctx, id); err != nil {
			return fmt.Errorf("locking the account: %w", err)
		}
		localAccount, err := q.RevokeTemporaryPassword(ctx, dbgen.RevokeTemporaryPasswordParams{ID: id, NewEmail: email})
		revoked := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("revoking the temporary password: %w", err)
		}
		if err := write(q); err != nil {
			return err
		}
		if !revoked {
			return nil
		}
		row, err := user.AddressChangedRow(id, !localAccount)
		if err != nil {
			return err
		}
		return enqueueAll(ctx, q, []notification.NewRow{row})
	})
}

// UpdateProfile writes only the address and the name.
func (s *Store) UpdateProfile(ctx context.Context, id uuid.UUID, email, displayName string) error {
	var n int64
	err := s.writeAddress(ctx, id, email, func(q *dbgen.Queries) error {
		var err error
		n, err = q.UpdateUserProfile(ctx, dbgen.UpdateUserProfileParams{
			ID: id, Email: email, DisplayName: displayName,
		})
		return err
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return user.ErrEmailTaken
		}
		return fmt.Errorf("updating profile: %w", err)
	}
	// The statement skips deleted accounts, so no row means the account is
	// gone or never existed, not that the write succeeded (#419).
	if n == 0 {
		return fmt.Errorf("%w: user %s", ErrNotFound, id)
	}
	return nil
}

// ListAssignableStaff is the staff directory (user.Service.ListStaffNames):
// staff and administrators, disabled ones flagged not assignable, and anyone
// who currently holds a ticket. Id and name only.
func (s *Store) ListAssignableStaff(ctx context.Context) ([]user.AssignableStaff, error) {
	rows, err := s.q.ListAssignableStaff(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing assignable staff: %w", err)
	}
	out := make([]user.AssignableStaff, len(rows))
	for i, r := range rows {
		out[i] = user.AssignableStaff{ID: r.ID, DisplayName: r.DisplayName, Assignable: r.Assignable.Bool}
	}
	return out, nil
}

// CountAll counts every user row, disabled and soft-deleted included.
func (s *Store) CountAll(ctx context.Context) (int64, error) {
	return s.q.CountAllUsers(ctx)
}

// FromRow is fromRow for a store that reads a user row as part of a larger
// query (authstore's client-with-user lookup) and must not copy the mapping.
func FromRow(k *atrest.Key, r dbgen.User) user.User { return convertRow(k, r) }

// fromRow is FromRow with the store's key.
func (s *Store) fromRow(r dbgen.User) user.User { return convertRow(s.key, r) }

// Unlock re-enables the account, clears its MFA lockout and installs hash as
// its password, marked to be changed at the next sign-in. It is the account
// half of /app/server unlock (#497); factors and sessions are ClearFactors'.
// Deliberately not on user.Store: only the console command calls it.
func (s *Store) Unlock(ctx context.Context, id uuid.UUID, hash string) error {
	applied, _, err := s.lifecycleWrite(ctx, id, nil, user.ConnReasonUnlocked,
		func(q *dbgen.Queries) (int64, int64, error) {
			row, err := q.UnlockUser(ctx, dbgen.UnlockUserParams{ID: id, PasswordHash: hash})
			return 0, row.ConnectionsRevoked, err
		}, nil, s.sweepConnections(ctx, id))
	if err != nil {
		return fmt.Errorf("unlocking user %s: %w", id, err)
	}
	if !applied {
		return fmt.Errorf("%w: user %s", ErrNotFound, id)
	}
	return nil
}

// convertRow converts a dbgen.User to domain user.User. The TOTP secret is
// revealed with k; one that does not open reads as unset (see revealMFA).
func convertRow(k *atrest.Key, r dbgen.User) user.User {
	return user.User{
		ID:                 r.ID,
		Email:              r.Email,
		DisplayName:        r.DisplayName,
		Role:               user.Role(r.Role),
		PasswordHash:       r.PasswordHash,
		MFASecret:          revealMFA(k, r.ID, r.MfaSecret),
		MFAEnabled:         r.MfaEnabled,
		SAMLSubject:        r.SamlSubject,
		OIDCSubject:        r.OidcSubject,
		SAMLProvider:       r.SamlProvider,
		OIDCProvider:       r.OidcProvider,
		Disabled:           r.Disabled,
		ServiceAccount:     r.ServiceAccount,
		MustChangePassword: r.MustChangePassword,
		CreatedAt:          r.CreatedAt,
		UpdatedAt:          r.UpdatedAt,
		DeletedAt:          database.TimePtr(r.DeletedAt),

		EmailNotifyAssigned: r.EmailNotifyAssigned,
		EmailNotifyActivity: r.EmailNotifyActivity,
		EmailNotifyGroup:    r.EmailNotifyGroup,
		EmailNotifySLA:      r.EmailNotifySla,

		Theme: user.Theme(r.Theme),

		SessionEpoch: r.SessionEpoch,

		DomainExempt: r.DomainExempt,

		FirstPasswordAllowed: r.FirstPasswordAllowed,

		TemporaryPasswordExpiresAt: database.TimePtr(r.TemporaryPasswordExpiresAt),
	}
}

// ErrNotFound is returned by Get* methods when the record does not exist.
// It wraps user.ErrNotFound so that domain code — which cannot import this
// package — can distinguish a missing row from a store failure.
var ErrNotFound = fmt.Errorf("user store: %w", user.ErrNotFound)

func wrapNotFound(err error, kind, id string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s %s", ErrNotFound, kind, id)
	}
	return fmt.Errorf("getting %s %s: %w", kind, id, err)
}
