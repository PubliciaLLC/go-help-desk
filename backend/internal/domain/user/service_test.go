package user_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// errFakeNotFound is what the fake returns when a lookup finds no row.
//
// NOTE for whoever fixes the federated-login defects: the service layer needs a
// way to tell "no such row" apart from "the database blew up". The real stores
// already do this (userstore.ErrNotFound), but internal/domain must not import
// internal/database, so the fix is a domain-level sentinel (e.g. user.ErrNotFound)
// that the stores wrap. When that lands, point this var at it.
var errFakeNotFound = user.ErrNotFound

// fakeUserStore is an in-memory implementation of user.Store for unit tests.
// lifecycleCall is one recovery write the fake was asked for: which, by whom,
// and with what reason for ending the account's MCP connections.
type lifecycleCall struct {
	method string
	actor  *uuid.UUID
	reason string
}

type fakeUserStore struct {
	mfaFailures  map[uuid.UUID]int
	mfaLocks     map[uuid.UUID]*time.Time
	mfaLockCount map[uuid.UUID]int
	// lastStep is the TOTP step each account last accepted (S-21), nil for
	// none: the users.totp_last_step column.
	lastStep map[uuid.UUID]*int64
	// passkeys is how many each user holds; the fake has no passkey table, and
	// the only question asked of it is whether ClearFactors took them.
	passkeys map[uuid.UUID]int
	// What the lifecycle writes were told (they end the account's MCP
	// connections, and say who asked and why). The fake ends no connections.
	passwordDisconnects []bool
	lifecycleCalls      []lifecycleCall
	byID                map[uuid.UUID]user.User
	byEmail             map[string]user.User
	bySAML              map[string]user.User
	byOIDC              map[string]user.User

	// Call counters, so tests can assert that a rejected login neither
	// created nor mutated a user record.
	creates   int
	updates   int
	themeSets int

	// Injectable getter failures, to simulate a transient database error.
	errGetByOIDC  error
	errGetByEmail error
	errGetBySAML  error

	// What the guarded writes report as deleted keys, and the ceilings
	// SetRoleUnlessLastAdmin was handed, in order.
	keysRevoked int64
	keepScopes  [][]string
	actors      []*uuid.UUID // the actor each guarded write was handed

	exemptionCalls []exemptionCall // what SetDomainExemption was asked, in order

	// Rehash injection, for the sign-in upgrade tests.
	rehashCalls       int
	errRehash         error
	rehashCtxErr      error // ctx.Err() as the last RehashPassword saw it
	rehashHadDeadline bool
}

// seed inserts a user directly, without touching the call counters.
func (f *fakeUserStore) seed(u user.User) {
	f.byID[u.ID] = u
	f.byEmail[u.Email] = u
	if u.SAMLSubject != "" {
		f.bySAML[u.SAMLSubject] = u
	}
	if u.OIDCSubject != "" {
		f.byOIDC[u.OIDCSubject] = u
	}
}

func newFakeUserStore() *fakeUserStore {
	return &fakeUserStore{
		byID:         make(map[uuid.UUID]user.User),
		byEmail:      make(map[string]user.User),
		bySAML:       make(map[string]user.User),
		byOIDC:       make(map[string]user.User),
		mfaFailures:  make(map[uuid.UUID]int),
		lastStep:     make(map[uuid.UUID]*int64),
		mfaLocks:     make(map[uuid.UUID]*time.Time),
		mfaLockCount: make(map[uuid.UUID]int),
		passkeys:     make(map[uuid.UUID]int),
	}
}

func (f *fakeUserStore) Create(_ context.Context, u user.User) error {
	f.creates++
	f.byID[u.ID] = u
	f.byEmail[u.Email] = u
	if u.SAMLSubject != "" {
		f.bySAML[u.SAMLSubject] = u
	}
	if u.OIDCSubject != "" {
		f.byOIDC[u.OIDCSubject] = u
	}
	return nil
}

// The four below exist so the fake satisfies user.Store. How a SAML sign-in
// matches, relinks and retires accounts is tested against Postgres (see
// internal/database/userstore/saml_signin_test.go), not against this fake.
// ClearSSOBinding mirrors the statement.
func (f *fakeUserStore) ClearSSOBinding(_ context.Context, id uuid.UUID) (user.ClearedBinding, bool, error) {
	u, ok := f.byID[id]
	if !ok || u.DeletedAt != nil || (u.Role == user.RoleAdmin && u.PasswordHash == "") {
		return user.ClearedBinding{}, false, nil
	}
	cleared := user.ClearedBinding{SAML: u.SAMLSubject != "", OIDC: u.OIDCSubject != ""}
	delete(f.bySAML, u.SAMLSubject)
	delete(f.byOIDC, u.OIDCSubject)
	u.SAMLSubject, u.OIDCSubject = "", ""
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return cleared, true, nil
}

func (f *fakeUserStore) GetByEmailAnyState(ctx context.Context, email string) (user.User, error) {
	return f.GetByEmail(ctx, email)
}

func (f *fakeUserStore) RelinkSAMLSubject(context.Context, uuid.UUID, string, string, string) (user.User, bool, error) {
	return user.User{}, false, nil
}

func (f *fakeUserStore) RelinkSAMLSubjectFrom(context.Context, uuid.UUID, string, string, string, string) (user.User, bool, error) {
	return user.User{}, false, nil
}

func (f *fakeUserStore) LinkSAMLSubject(context.Context, uuid.UUID, string, string, string, string) (user.User, bool, error) {
	return user.User{}, false, nil
}

func (f *fakeUserStore) CreateReleasingDeleted(ctx context.Context, u user.User, _ user.ReleaseScope) ([]uuid.UUID, error) {
	return nil, f.Create(ctx, u)
}

func (f *fakeUserStore) GetByID(_ context.Context, id uuid.UUID) (user.User, error) {
	u, ok := f.byID[id]
	if !ok {
		return user.User{}, errors.New("not found")
	}
	return u, nil
}

func (f *fakeUserStore) GetByIDs(_ context.Context, ids []uuid.UUID) ([]user.User, error) {
	var out []user.User
	for _, id := range ids {
		if u, ok := f.byID[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakeUserStore) GetByEmail(_ context.Context, email string) (user.User, error) {
	if f.errGetByEmail != nil {
		return user.User{}, f.errGetByEmail
	}
	u, ok := f.byEmail[email]
	if !ok {
		return user.User{}, errFakeNotFound
	}
	return u, nil
}

func (f *fakeUserStore) GetBySAMLSubject(_ context.Context, provider, subject string) (user.User, error) {
	if f.errGetBySAML != nil {
		return user.User{}, f.errGetBySAML
	}
	u, ok := f.bySAML[subject]
	if !ok || u.SAMLProvider != provider {
		return user.User{}, errFakeNotFound
	}
	return u, nil
}

func (f *fakeUserStore) GetByOIDCSubject(_ context.Context, provider, subject string) (user.User, error) {
	if f.errGetByOIDC != nil {
		return user.User{}, f.errGetByOIDC
	}
	u, ok := f.byOIDC[subject]
	if !ok || u.OIDCProvider != provider {
		return user.User{}, errFakeNotFound
	}
	return u, nil
}

func (f *fakeUserStore) Update(_ context.Context, u user.User) error {
	f.updates++
	f.byID[u.ID] = u
	f.byEmail[u.Email] = u
	if u.SAMLSubject != "" {
		f.bySAML[u.SAMLSubject] = u
	}
	if u.OIDCSubject != "" {
		f.byOIDC[u.OIDCSubject] = u
	}
	return nil
}

func (f *fakeUserStore) SoftDelete(_ context.Context, id uuid.UUID) error {
	u, ok := f.byID[id]
	if !ok {
		return errors.New("not found")
	}
	now := time.Now()
	u.DeletedAt = &now
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

func (f *fakeUserStore) List(_ context.Context, _, _ int) ([]user.User, error) {
	out := make([]user.User, 0, len(f.byID))
	for _, u := range f.byID {
		out = append(out, u)
	}
	return out, nil
}

func (f *fakeUserStore) GetByIDAdmin(_ context.Context, id uuid.UUID) (user.User, error) {
	u, ok := f.byID[id]
	if !ok {
		return user.User{}, errors.New("not found")
	}
	return u, nil
}

func (f *fakeUserStore) Restore(_ context.Context, id uuid.UUID) error {
	u, ok := f.byID[id]
	if !ok {
		return errors.New("not found")
	}
	u.DeletedAt = nil
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

func (f *fakeUserStore) Disable(_ context.Context, id uuid.UUID) error {
	u, ok := f.byID[id]
	if !ok {
		return errors.New("not found")
	}
	u.Disabled = true
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

func (f *fakeUserStore) Enable(_ context.Context, id uuid.UUID) error {
	u, ok := f.byID[id]
	if !ok {
		return errors.New("not found")
	}
	u.Disabled = false
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

func (f *fakeUserStore) SearchAdmin(_ context.Context, _, _ string, _, _ *bool, _, _ int) ([]user.User, int64, error) {
	return nil, 0, nil
}

func (f *fakeUserStore) LookupRequesters(_ context.Context, _ string) ([]user.User, error) {
	return nil, nil
}

func (f *fakeUserStore) LookupRequesterByID(_ context.Context, _ uuid.UUID) (user.User, error) {
	return user.User{}, user.ErrNotFound
}

func (f *fakeUserStore) LookupRequesterByEmail(_ context.Context, _ string) (user.User, error) {
	return user.User{}, user.ErrNotFound
}

func (f *fakeUserStore) ListActiveAdmins(_ context.Context) ([]user.User, error) {
	out := make([]user.User, 0, len(f.byID))
	for _, u := range f.byID {
		if u.Role == user.RoleAdmin && u.IsActive() {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakeUserStore) Count(_ context.Context) (int64, error) {
	return int64(len(f.byID)), nil
}

// EmailIsTaken covers deleted rows, because the real unique constraint does.
func (f *fakeUserStore) EmailIsTaken(_ context.Context, email string) (bool, error) {
	_, ok := f.byEmail[email]
	return ok, nil
}

// UpdateProfile writes only the address and the name, leaving everything else
// on the row alone — which is the whole point of it existing.
func (f *fakeUserStore) UpdateProfile(_ context.Context, id uuid.UUID, email, displayName string) error {
	u, ok := f.byID[id]
	if !ok {
		return errFakeNotFound
	}
	delete(f.byEmail, u.Email)
	u.Email = email
	u.DisplayName = displayName
	u.UpdatedAt = time.Now()
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

// SetEmailPreferences writes only the switches named in the patch.
func (f *fakeUserStore) SetEmailPreferences(_ context.Context, id uuid.UUID, p user.EmailPreferencesPatch) error {
	u, ok := f.byID[id]
	if !ok {
		return errFakeNotFound
	}
	if p.Assigned != nil {
		u.EmailNotifyAssigned = *p.Assigned
	}
	if p.Activity != nil {
		u.EmailNotifyActivity = *p.Activity
	}
	if p.Group != nil {
		u.EmailNotifyGroup = *p.Group
	}
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

// SetTheme writes only the theme, and counts the calls so a test can show that a
// refused value never reached the store (#709).
func (f *fakeUserStore) SetTheme(_ context.Context, id uuid.UUID, t user.Theme) error {
	f.themeSets++
	u, ok := f.byID[id]
	if !ok {
		return errFakeNotFound
	}
	u.Theme = t
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

func (f *fakeUserStore) CountBelowCost(context.Context, int) (int, error) { return 0, nil }

func (f *fakeUserStore) FactorHoldersByRole(context.Context) (map[user.Role]int, error) {
	return map[user.Role]int{user.RoleAdmin: 0, user.RoleStaff: 0, user.RoleUser: 0}, nil
}

// RehashPassword mirrors the real statement: it applies only while the stored
// hash is still the one the caller read.
func (f *fakeUserStore) RehashPassword(ctx context.Context, id uuid.UUID, oldHash, newHash string) (bool, error) {
	f.rehashCalls++
	f.rehashCtxErr = ctx.Err()
	_, f.rehashHadDeadline = ctx.Deadline()
	if f.errRehash != nil {
		return false, f.errRehash
	}
	u, ok := f.byID[id]
	if !ok || u.PasswordHash != oldHash {
		return false, nil
	}
	u.PasswordHash = newHash
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return true, nil
}

// The narrow writes. Each touches the one thing it names and leaves the rest
// of the row alone — which is the property the whole-row Update did not have.
func (f *fakeUserStore) SetPasswordHash(_ context.Context, id uuid.UUID, hash string, from user.PasswordProof, disconnectApps bool) (int64, error) {
	f.passwordDisconnects = append(f.passwordDisconnects, disconnectApps)
	u, ok := f.byID[id]
	if !ok {
		return 0, errFakeNotFound
	}
	if u.PasswordHash != from.VerifiedHash {
		return 0, user.ErrCurrentPasswordChanged
	}
	if u.SessionEpoch != from.SessionEpoch {
		return 0, user.ErrSessionStale
	}
	u.PasswordHash = hash
	u.SessionEpoch++
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return u.SessionEpoch, nil
}

// proofOf is what a caller who just checked u's current password holds.
func proofOf(u user.User) user.PasswordProof {
	return user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch}
}

func (f *fakeUserStore) SetMFA(_ context.Context, id uuid.UUID, secret string, enabled bool) error {
	u, ok := f.byID[id]
	if !ok {
		return errFakeNotFound
	}
	u.MFASecret, u.MFAEnabled = secret, enabled
	f.byID[id] = u
	f.byEmail[u.Email] = u
	delete(f.lastStep, id)
	return nil
}

// AcceptTOTPStep has the query's conditions: the account is enabled and still
// holds secret, and step is after the last one recorded. It clears the
// attempt count as the query does.
func (f *fakeUserStore) AcceptTOTPStep(_ context.Context, id uuid.UUID, secret string, step int64) (bool, error) {
	u, ok := f.byID[id]
	if !ok {
		return false, errFakeNotFound
	}
	if !u.MFAEnabled || u.MFASecret != secret {
		return false, nil
	}
	if last := f.lastStep[id]; last != nil && *last >= step {
		return false, nil
	}
	f.lastStep[id] = &step
	delete(f.mfaFailures, id)
	delete(f.mfaLocks, id)
	delete(f.mfaLockCount, id)
	return true, nil
}

func (f *fakeUserStore) SetSessionMFA(_ context.Context, id uuid.UUID, secret string, step int64, epoch int64, replace bool, _ string, _ user.FactorChangeEnds) (bool, user.FactorChangeResult, error) {
	u, ok := f.byID[id]
	if !ok {
		return false, user.FactorChangeResult{}, errFakeNotFound
	}
	if u.SessionEpoch != epoch {
		return false, user.FactorChangeResult{}, user.ErrSessionStale
	}
	if u.MFAEnabled && !replace {
		return false, user.FactorChangeResult{}, nil
	}
	u.MFASecret, u.MFAEnabled = secret, true
	f.byID[id] = u
	f.byEmail[u.Email] = u
	f.lastStep[id] = &step
	return true, user.FactorChangeResult{Epoch: epoch}, nil
}

// SyncFederated counts as an update, because that is what the OIDC and SAML
// tests are asking about: whether the sign-in wrote the profile back. It goes
// through the narrow statement now rather than the whole-row one, which is
// the point of it existing — a sign-in must not carry a role or a password
// hash along with the name.
func (f *fakeUserStore) SyncFederated(ctx context.Context, id uuid.UUID, email, displayName string) error {
	f.updates++
	return f.UpdateProfile(ctx, id, email, displayName)
}

// EnableMFAIfStillEnrolled mirrors the statement: the flag only, and only
// while a secret is still there. A fake that wrote the secret back would hide
// the very thing this exists to stop.
func (f *fakeUserStore) EnableMFAIfStillEnrolled(_ context.Context, id uuid.UUID) (bool, error) {
	u, ok := f.byID[id]
	if !ok || u.MFASecret == "" || u.DeletedAt != nil {
		return false, nil
	}
	u.MFAEnabled = true
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return true, nil
}

// AdoptOIDCSubject applies the same conditions the statement does, from the
// stored row rather than from whatever the caller read earlier — which is the
// whole reason the real one is a single statement.
func (f *fakeUserStore) AdoptOIDCSubject(_ context.Context, id uuid.UUID, email, provider, subject, displayName string) (bool, []uuid.UUID, error) {
	u, ok := f.byID[id]
	if !ok {
		return false, nil, nil
	}
	if !strings.EqualFold(u.Email, email) || u.Disabled || u.DeletedAt != nil || u.Role == user.RoleAdmin ||
		u.ServiceAccount || u.SAMLSubject != "" || u.OIDCSubject != "" {
		return false, nil, nil
	}
	f.updates++
	u.OIDCProvider, u.OIDCSubject = provider, subject
	if displayName != "" {
		u.DisplayName = displayName
	}
	f.byID[u.ID] = u
	f.byEmail[u.Email] = u
	f.byOIDC[subject] = u
	return true, nil, nil
}

// The three guarded writes. This fake applies the same rule the SQL does:
// refuse when the change would leave no active administrator.
func (f *fakeUserStore) lastActiveAdmin(id uuid.UUID, canSignIn []uuid.UUID) bool {
	for otherID, u := range f.byID {
		if otherID == id || u.Role != user.RoleAdmin || u.Disabled || u.DeletedAt != nil {
			continue
		}
		if slices.Contains(canSignIn, id) && !slices.Contains(canSignIn, otherID) {
			continue
		}
		return false
	}
	return true
}

// The three guarded writes answer keysRevoked (set by a test) as the number of
// keys the statement deleted, and SetRoleUnlessLastAdmin remembers the ceiling
// it was handed. Which keys a statement deletes is SQL, and is tested against
// Postgres in internal/database/userstore; here the question is only what the
// service passes and what it does with the count.
func (f *fakeUserStore) DisableUnlessLastAdmin(ctx context.Context, id uuid.UUID, canSignIn []uuid.UUID, actorID *uuid.UUID) (bool, int64, error) {
	f.actors = append(f.actors, actorID)
	if f.byID[id].Role == user.RoleAdmin && f.lastActiveAdmin(id, canSignIn) {
		return false, 0, nil
	}
	return true, f.keysRevoked, f.Disable(ctx, id)
}

func (f *fakeUserStore) SoftDeleteUnlessLastAdmin(ctx context.Context, id uuid.UUID, canSignIn []uuid.UUID, actorID *uuid.UUID) (bool, int64, error) {
	f.actors = append(f.actors, actorID)
	if f.byID[id].Role == user.RoleAdmin && f.lastActiveAdmin(id, canSignIn) {
		return false, 0, nil
	}
	return true, f.keysRevoked, f.SoftDelete(ctx, id)
}

func (f *fakeUserStore) SetRoleUnlessLastAdmin(_ context.Context, id uuid.UUID, role string, keepScopes []string, canSignIn []uuid.UUID, actorID *uuid.UUID) (bool, int64, error) {
	f.actors = append(f.actors, actorID)
	f.keepScopes = append(f.keepScopes, keepScopes)
	if role != string(user.RoleAdmin) && f.byID[id].Role == user.RoleAdmin && f.lastActiveAdmin(id, canSignIn) {
		return false, 0, nil
	}
	u := f.byID[id]
	u.Role = user.Role(role)
	u.DomainExempt = false // the statement clears it, as the CHECK requires
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return true, f.keysRevoked, nil
}

// SetDomainExemption applies to a live administrator that does not hold the
// value, as the statement does, and records the calls (the entry is the real
// store's, written in its transaction).
func (f *fakeUserStore) SetDomainExemption(_ context.Context, id uuid.UUID, exempt bool, actorID *uuid.UUID) (bool, error) {
	f.actors = append(f.actors, actorID)
	f.exemptionCalls = append(f.exemptionCalls, exemptionCall{id: id, exempt: exempt})
	u, ok := f.byID[id]
	if !ok || u.DeletedAt != nil || u.Role != user.RoleAdmin || u.DomainExempt == exempt {
		return false, nil
	}
	u.DomainExempt = exempt
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return true, nil
}

type exemptionCall struct {
	id     uuid.UUID
	exempt bool
}

// ListAssignableStaff returns the active staff and admins in this fake.
func (f *fakeUserStore) ListAssignableStaff(_ context.Context) ([]user.AssignableStaff, error) {
	var out []user.AssignableStaff
	for _, u := range f.byID {
		if u.DeletedAt != nil {
			continue
		}
		out = append(out, user.AssignableStaff{
			ID: u.ID, DisplayName: u.DisplayName,
			Assignable: u.Role == user.RoleStaff || u.Role == user.RoleAdmin,
		})
	}
	return out, nil
}

// CountOtherActiveAdmins counts the administrators left if this one stopped
// being one.
func (f *fakeUserStore) CountOtherActiveAdmins(_ context.Context, excluding uuid.UUID) (int64, error) {
	var n int64
	for id, u := range f.byID {
		if id == excluding || u.Role != user.RoleAdmin || u.Disabled || u.DeletedAt != nil {
			continue
		}
		n++
	}
	return n, nil
}

// CountAll counts every row. This fake never removes one, so it is the same
// number — which is the point: the real store's two counts differ, and that
// difference is what reopened the setup route.
func (f *fakeUserStore) CountAll(_ context.Context) (int64, error) {
	return int64(len(f.byID)), nil
}

// ClearFactors mirrors the statement: authenticator and passkeys together.
func (f *fakeUserStore) ClearFactors(_ context.Context, id uuid.UUID, actorID *uuid.UUID, reason string) (int, error) {
	f.lifecycleCalls = append(f.lifecycleCalls, lifecycleCall{"ClearFactors", actorID, reason})
	u, ok := f.byID[id]
	if !ok {
		return 0, errFakeNotFound
	}
	u.MFAEnabled = false
	u.MFASecret = ""
	delete(f.lastStep, id)
	f.byID[id] = u
	f.byEmail[u.Email] = u
	n := f.passkeys[id]
	delete(f.passkeys, id)
	return n, nil
}

// RemovePasskey mirrors the statement's count: one credential goes if the user
// holds any. The fake has no table to tell whose id it is, and no sessions.
func (f *fakeUserStore) RemovePasskey(_ context.Context, userID, _ uuid.UUID, actorID *uuid.UUID) error {
	// The admin path ends the person's connections: the record says so.
	f.lifecycleCalls = append(f.lifecycleCalls, lifecycleCall{`RemovePasskey keep="" end=true`, actorID, ""})
	if f.passkeys[userID] == 0 {
		return webauthn.ErrNotFound
	}
	f.passkeys[userID]--
	return nil
}

// RemoveOwnPasskey counts the same as RemovePasskey; the rules are the store's
// (userstore), tested there, not the fake's.
func (f *fakeUserStore) RemoveOwnPasskey(_ context.Context, userID, _ uuid.UUID, callerSession string, _ int64, _, _ bool, _ user.FactorChangeEnds) (user.FactorChangeResult, error) {
	// The owner's path ends no connections: the record says so.
	f.lifecycleCalls = append(f.lifecycleCalls, lifecycleCall{fmt.Sprintf("RemovePasskey keep=%q end=%v", callerSession, false), nil, ""})
	if f.passkeys[userID] == 0 {
		return user.FactorChangeResult{}, webauthn.ErrNotFound
	}
	f.passkeys[userID]--
	return user.FactorChangeResult{}, nil
}

func (f *fakeUserStore) ClearMFA(_ context.Context, id uuid.UUID) error {
	u, ok := f.byID[id]
	if !ok {
		return errors.New("not found")
	}
	u.MFAEnabled = false
	u.MFASecret = ""
	delete(f.lastStep, id)
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

func (f *fakeUserStore) AdminSetPassword(_ context.Context, id uuid.UUID, hash string, actorID *uuid.UUID, _ bool) error {
	f.lifecycleCalls = append(f.lifecycleCalls, lifecycleCall{"AdminSetPassword", actorID, ""})
	u, ok := f.byID[id]
	if !ok {
		return errors.New("not found")
	}
	u.PasswordHash = hash
	f.byID[id] = u
	f.byEmail[u.Email] = u
	return nil
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestUserService_Create_Valid(t *testing.T) {
	svc := user.NewService(newFakeUserStore(), testCeiling)
	u, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "Alice@Example.COM",
		DisplayName: "Alice",
		Role:        user.RoleUser,
		Password:    "secret123",
	})
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, u.ID)
	require.Equal(t, "alice@example.com", u.Email) // normalized to lowercase
	require.NotEmpty(t, u.PasswordHash)
	require.NotEqual(t, "secret123", u.PasswordHash) // must be hashed
}

func TestUserService_Create_MissingEmail(t *testing.T) {
	svc := user.NewService(newFakeUserStore(), testCeiling)
	_, err := svc.Create(context.Background(), user.CreateUserInput{
		DisplayName: "Alice",
		Role:        user.RoleUser,
	})
	require.Error(t, err)
}

func TestUserService_VerifyPassword_Valid(t *testing.T) {
	svc := user.NewService(newFakeUserStore(), testCeiling)
	_, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "bob@example.com",
		DisplayName: "Bob",
		Role:        user.RoleStaff,
		Password:    "correcthorse",
	})
	require.NoError(t, err)

	got, err := svc.VerifyPassword(context.Background(), "bob@example.com", "correcthorse")
	require.NoError(t, err)
	require.Equal(t, "bob@example.com", got.Email)
}

func TestUserService_VerifyPassword_WrongPassword(t *testing.T) {
	svc := user.NewService(newFakeUserStore(), testCeiling)
	_, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "carol@example.com",
		DisplayName: "Carol",
		Role:        user.RoleUser,
		Password:    "rightpass",
	})
	require.NoError(t, err)

	_, err = svc.VerifyPassword(context.Background(), "carol@example.com", "wrongpass")
	require.Error(t, err)
}

func TestUserService_VerifyPassword_InactiveUser(t *testing.T) {
	svc := user.NewService(newFakeUserStore(), testCeiling)
	u, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "dave@example.com",
		DisplayName: "Dave",
		Role:        user.RoleUser,
		Password:    "a-passphrase",
	})
	require.NoError(t, err)
	require.NoError(t, svc.SoftDelete(context.Background(), u.ID, nil))

	_, err = svc.VerifyPassword(context.Background(), "dave@example.com", "a-passphrase")
	require.Error(t, err)
}

func TestUserService_SetPassword(t *testing.T) {
	svc := user.NewService(newFakeUserStore(), testCeiling)
	u, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "eve@example.com",
		DisplayName: "Eve",
		Role:        user.RoleUser,
		Password:    "old-passphrase",
	})
	require.NoError(t, err)

	_, err = svc.SetPassword(context.Background(), u.ID, "new-passphrase", proofOf(u), false)
	require.NoError(t, err)

	_, err = svc.VerifyPassword(context.Background(), "eve@example.com", "old-passphrase")
	require.Error(t, err, "old password should no longer work")

	_, err = svc.VerifyPassword(context.Background(), "eve@example.com", "new-passphrase")
	require.NoError(t, err, "new password should work")
}

// TestNewService_DefaultsToCost12 is the guard on WithBcryptCost.
//
// The option exists so the test suite can hash cheaply; the danger is that it
// leaks into production wiring, or that someone "simplifies" the default. Both
// would silently weaken every password in the database — nothing else in the
// system would notice, and no test would fail. This one does.
func TestNewService_DefaultsToCost12(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling) // no options: exactly how cmd/server builds it

	created, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "cost@example.com",
		DisplayName: "Cost Check",
		Role:        user.RoleUser,
		Password:    "a-real-password",
	})
	require.NoError(t, err)

	stored := store.byID[created.ID]
	require.NotEmpty(t, stored.PasswordHash, "a password user must have a hash")

	cost, err := bcrypt.Cost([]byte(stored.PasswordHash))
	require.NoError(t, err)
	require.Equal(t, 12, cost,
		"the default construction must hash at cost 12 (#453); lowering it weakens every stored password")
}

// TestWithBcryptCost_FloorsAtMinCost keeps the option from producing hashes
// bcrypt itself rejects.
func TestWithBcryptCost_FloorsAtMinCost(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(1)) // below bcrypt.MinCost

	created, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "floor@example.com",
		DisplayName: "Floor Check",
		Role:        user.RoleUser,
		Password:    "a-real-password",
	})
	require.NoError(t, err)

	cost, err := bcrypt.Cost([]byte(store.byID[created.ID].PasswordHash))
	require.NoError(t, err)
	require.Equal(t, bcrypt.MinCost, cost)
}

// GenerateMFASecret is the guard on a full MFA bypass. Re-enrolment overwrites
// the TOTP secret the account signs in with, so an attacker holding only the
// victim's password must not be able to mint a replacement without proof.
// See internal/server/mfa_bypass_exploit_test.go for the HTTP half.
func TestGenerateMFASecret_RefusesReEnrolmentWithoutProof(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling)
	u, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "heidi@example.com",
		DisplayName: "Heidi",
		Role:        user.RoleUser,
		Password:    "a-passphrase",
	})
	require.NoError(t, err)

	const stored = "JBSWY3DPEHPK3PXP"
	enrolled := store.byID[u.ID]
	enrolled.MFAEnabled = true
	enrolled.MFASecret = stored
	store.byID[u.ID] = enrolled

	t.Run("without proof it is refused and the secret is unchanged", func(t *testing.T) {
		_, _, err := svc.GenerateMFASecret(context.Background(), u.ID, "http://localhost", false)
		require.ErrorIs(t, err, user.ErrMFAAlreadyEnrolled)
		after, err := svc.GetByID(context.Background(), u.ID)
		require.NoError(t, err)
		require.Equal(t, stored, after.MFASecret)
	})

	t.Run("with proof a new secret is minted, and nothing is stored", func(t *testing.T) {
		secret, _, err := svc.GenerateMFASecret(context.Background(), u.ID, "http://localhost", true)
		require.NoError(t, err)
		require.NotEmpty(t, secret)
		require.NotEqual(t, stored, secret)
		after, err := svc.GetByID(context.Background(), u.ID)
		require.NoError(t, err)
		require.Equal(t, stored, after.MFASecret, "staging a secret must not write it")
	})
}

// VerifyPassword used to return the moment the email lookup missed, without
// hashing anything. A nonexistent address therefore answered in microseconds
// while a real one paid the full bcrypt cost — a reliable account-enumeration
// oracle no matter how identical the status code and body are kept.
//
// Asserted as a ratio rather than an absolute, because absolute timings are
// machine- and load-dependent. The bound is deliberately loose: before the fix
// the miss path was orders of magnitude faster, so anything near parity proves
// the work is being spent.
func TestVerifyPassword_MissCostsTheSameAsAHit(t *testing.T) {
	svc := user.NewService(newFakeUserStore(), testCeiling, user.WithBcryptCost(bcrypt.DefaultCost))
	u, err := svc.Create(context.Background(), user.CreateUserInput{
		Email: "real@example.com", DisplayName: "Real", Role: user.RoleUser, Password: "correct horse",
	})
	require.NoError(t, err)
	require.NotEmpty(t, u.ID)

	measure := func(email string) time.Duration {
		start := time.Now()
		_, _ = svc.VerifyPassword(context.Background(), email, "some guess")
		return time.Since(start)
	}

	// Warm up, so the first bcrypt call's setup does not skew the comparison.
	measure("real@example.com")

	hit := measure("real@example.com")
	miss := measure("does-not-exist@example.com")

	require.Greater(t, miss*4, hit,
		"a miss (%v) must not be dramatically faster than a hit (%v) — that is an enumeration oracle", miss, hit)
}

// MFA attempt tracking. The fake keeps it in the struct so a test can assert
// that failures are counted and cleared.
// ClaimMFAAttempt mirrors the real statement: an expired lock resets the
// window, a live one holds its deadline while the count keeps rising, and
// otherwise the attempt is counted and the lock set once the budget is spent.
func (f *fakeUserStore) ClaimMFAAttempt(_ context.Context, id uuid.UUID, maxAttempts int, lockFor, maxLock time.Duration) (int, *time.Time, error) {
	if until := f.mfaLocks[id]; until != nil {
		if time.Now().After(*until) {
			f.mfaFailures[id] = 1
			f.mfaLocks[id] = nil
			return 1, nil, nil
		}
		f.mfaFailures[id]++
		return f.mfaFailures[id], until, nil
	}
	f.mfaFailures[id]++
	if f.mfaFailures[id] >= maxAttempts {
		lockedUntil := time.Now().Add(min(lockFor<<min(f.mfaLockCount[id], 10), maxLock))
		f.mfaLockCount[id]++
		f.mfaLocks[id] = &lockedUntil
	}
	return f.mfaFailures[id], f.mfaLocks[id], nil
}

func (f *fakeUserStore) RecordMFAFailure(_ context.Context, id uuid.UUID, maxAttempts int, lockFor time.Duration) (int, *time.Time, error) {
	f.mfaFailures[id]++
	if f.mfaFailures[id] >= maxAttempts {
		until := time.Now().Add(lockFor)
		f.mfaLocks[id] = &until
	}
	return f.mfaFailures[id], f.mfaLocks[id], nil
}

func (f *fakeUserStore) ClearMFAFailures(_ context.Context, id uuid.UUID) error {
	delete(f.mfaFailures, id)
	delete(f.mfaLocks, id)
	delete(f.mfaLockCount, id)
	return nil
}

func (f *fakeUserStore) GetMFALock(_ context.Context, id uuid.UUID) (int, *time.Time, error) {
	return f.mfaFailures[id], f.mfaLocks[id], nil
}

// TestValidatePassword checks the password length rule that every path that
// sets a password applies.
func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "empty", input: "", wantErr: user.ErrPasswordTooShort},
		{name: "one short of the minimum", input: "passwor", wantErr: user.ErrPasswordTooShort},
		{name: "exactly the minimum", input: "password", wantErr: nil},
		{name: "exactly the maximum", input: strings.Repeat("a", 72), wantErr: nil},
		{name: "one over the maximum", input: strings.Repeat("a", 73), wantErr: user.ErrPasswordTooLong},
		{name: "far over", input: strings.Repeat("a", 1000), wantErr: user.ErrPasswordTooLong},
		{name: "36 two-byte characters are exactly 72 bytes", input: strings.Repeat("é", 36), wantErr: nil},
		{name: "25 three-byte characters are 75 bytes", input: strings.Repeat("密", 25), wantErr: user.ErrPasswordTooLong},
		{name: "18 four-byte characters are exactly 72 bytes", input: strings.Repeat("🔑", 18), wantErr: nil},
		{name: "19 four-byte characters are 76 bytes", input: strings.Repeat("🔑", 19), wantErr: user.ErrPasswordTooLong},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := user.ValidatePassword(tc.input)
			if tc.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
			}
		})
	}

	// Guards: the constant is 72, bcrypt accepts exactly 72 bytes and refuses 73
	// (so the constant matches what bcrypt enforces).
	require.Equal(t, 72, user.MaxPasswordLength)
	_, err := bcrypt.GenerateFromPassword([]byte(strings.Repeat("a", user.MaxPasswordLength)), bcrypt.MinCost)
	require.NoError(t, err, "bcrypt accepts exactly MaxPasswordLength bytes")
	_, err = bcrypt.GenerateFromPassword([]byte(strings.Repeat("a", user.MaxPasswordLength+1)), bcrypt.MinCost)
	require.ErrorIs(t, err, bcrypt.ErrPasswordTooLong,
		"bcrypt refuses to hash anything longer than MaxPasswordLength")
}

// TestPassword_TheMaximumAppliesOnEveryDomainPath checks that Create,
// SetPassword, and AdminSetPassword all enforce the maximum and refuse before
// hashing or writing.
func TestPassword_TheMaximumAppliesOnEveryDomainPath(t *testing.T) {
	validPass := strings.Repeat("a", 72)
	tooLongPass := strings.Repeat("密", 25) // 75 bytes
	tooShortPass := "short"                // 5 bytes, below minimum 8

	cases := []struct {
		name   string
		method func(svc *user.Service, password string) (email string, err error)
	}{
		{
			name: "Create",
			method: func(svc *user.Service, pwd string) (string, error) {
				_, err := svc.Create(context.Background(), user.CreateUserInput{
					Email:       "x@example.com",
					DisplayName: "X",
					Role:        user.RoleUser,
					Password:    pwd,
				})
				return "", err
			},
		},
		{
			name: "SetPassword",
			method: func(svc *user.Service, pwd string) (string, error) {
				u, err := svc.Create(context.Background(), user.CreateUserInput{
					Email:       "y@example.com",
					DisplayName: "Y",
					Role:        user.RoleUser,
					Password:    "a-passphrase",
				})
				require.NoError(t, err, "seed account creation must succeed")
				_, err = svc.SetPassword(context.Background(), u.ID, pwd, proofOf(u), false)
				return u.Email, err
			},
		},
		{
			name: "AdminSetPassword",
			method: func(svc *user.Service, pwd string) (string, error) {
				u, err := svc.Create(context.Background(), user.CreateUserInput{
					Email:       "z@example.com",
					DisplayName: "Z",
					Role:        user.RoleUser,
					Password:    "a-passphrase",
				})
				require.NoError(t, err, "seed account creation must succeed")
				return u.Email, svc.AdminSetPassword(context.Background(), u.ID, pwd, nil)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Subcase: 72-byte password succeeds
			store := newFakeUserStore()
			svc := user.NewService(store, testCeiling, user.WithBcryptCost(bcrypt.MinCost))
			_, err := tc.method(svc, validPass)
			require.NoError(t, err, "a 72-byte password must be accepted")

			// Subcase: too-long password (75 bytes) fails with the right error
			store = newFakeUserStore()
			svc = user.NewService(store, testCeiling, user.WithBcryptCost(bcrypt.MinCost))
			email, err := tc.method(svc, tooLongPass)
			require.Error(t, err)
			require.ErrorIs(t, err, user.ErrPasswordTooLong,
				"a too-long password must be refused with ErrPasswordTooLong")
			require.ErrorIs(t, err, user.ErrValidation,
				"a validation error must wrap ErrValidation so the handler knows it is a 400")
			require.NotErrorIs(t, err, bcrypt.ErrPasswordTooLong,
				"the refusal must happen before bcrypt, not after")

			// For SetPassword and AdminSetPassword, verify old password still works
			if tc.name != "Create" {
				_, verifyErr := svc.VerifyPassword(context.Background(), email, "a-passphrase")
				require.NoError(t, verifyErr, "the old password must still work; the failed change did not write")
			}

			// Subcase: too-short password fails with the right error
			store = newFakeUserStore()
			svc = user.NewService(store, testCeiling, user.WithBcryptCost(bcrypt.MinCost))
			email, err = tc.method(svc, tooShortPass)
			require.Error(t, err)
			require.ErrorIs(t, err, user.ErrPasswordTooShort,
				"a too-short password must be refused with ErrPasswordTooShort")
			require.ErrorIs(t, err, user.ErrValidation,
				"a validation error must wrap ErrValidation so the handler knows it is a 400")

			// For SetPassword and AdminSetPassword, verify old password still works after short password failure too
			if tc.name != "Create" {
				_, verifyErr := svc.VerifyPassword(context.Background(), email, "a-passphrase")
				require.NoError(t, verifyErr, "the old password must still work; the failed change did not write")
			}
		})
	}

	// Guard: the minimum message must stay unchanged (caught by string comparison)
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(bcrypt.MinCost))
	_, err := svc.Create(context.Background(), user.CreateUserInput{
		Email:       "msg@example.com",
		DisplayName: "M",
		Role:        user.RoleUser,
		Password:    "short",
	})
	require.EqualError(t, err, "invalid input: password must be at least 8 characters")
}

// TestVerifyPassword_DoesNotApplyTheMaximum checks that login does not refuse
// long passwords, so a hash made by truncating bcrypt still accepts its owner's
// full password.
func TestVerifyPassword_DoesNotApplyTheMaximum(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(bcrypt.MinCost))

	// Seed a user with a hash of 72 bytes (what a truncating bcrypt would make).
	h, _ := bcrypt.GenerateFromPassword([]byte(strings.Repeat("a", 72)), bcrypt.MinCost)
	u := user.User{
		ID:           uuid.New(),
		Email:        "legacy@example.com",
		DisplayName:  "Legacy",
		Role:         user.RoleUser,
		PasswordHash: string(h),
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	store.seed(u)

	// A 100-byte password whose first 72 bytes match must succeed (login truncates)
	_, err := svc.VerifyPassword(context.Background(), "legacy@example.com", strings.Repeat("a", 100))
	require.NoError(t, err, "login must accept a long password if its first 72 bytes match the hash")

	// A 100-byte wrong password must fail like any wrong password
	_, err = svc.VerifyPassword(context.Background(), "legacy@example.com", strings.Repeat("b", 100))
	require.Error(t, err)
	require.NotErrorIs(t, err, user.ErrPasswordTooLong,
		"a wrong long password must not be refused with ErrPasswordTooLong")
	require.NotErrorIs(t, err, user.ErrValidation,
		"a wrong long password is not a validation error; it is an authentication failure")
}

// GetByIDs returns the accounts that exist and leaves out the rest, and an
// empty request does not reach the store.
func TestService_GetByIDs(t *testing.T) {
	store := newFakeUserStore()
	a := user.User{ID: uuid.New(), DisplayName: "A"}
	store.byID[a.ID] = a
	svc := user.NewService(store, testCeiling)

	got, err := svc.GetByIDs(context.Background(), []uuid.UUID{a.ID, uuid.New()})
	require.NoError(t, err)
	require.Equal(t, []user.User{a}, got)

	got, err = svc.GetByIDs(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, got)
}

func (f *fakeUserStore) NameSAMLProvider(context.Context, string, string) error { return nil }

func (f *fakeUserStore) ListSSOLinksNotKept(context.Context, string, string, string) ([]uuid.UUID, error) {
	return nil, nil
}

func (f *fakeUserStore) ClearSSOLinks(context.Context, string, string, *uuid.UUID) (user.ClearedLinks, error) {
	return user.ClearedLinks{}, nil
}

func (f *fakeUserStore) ListSSOLinks(context.Context) ([]user.SSOLinks, error) { return nil, nil }

// testIDP is the identity provider the tests' links belong to.
const testIDP = "https://idp.test"
