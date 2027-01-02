package user

import (
	"context"
	"crypto/md5" // a name, not a protection
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// What an OIDC sign-in and a SAML sign-in must decide the same way is decided
// here, once: who may be bound to a new subject (linkRefusal), what a known
// subject's sign-in updates (syncKnownIdentity) and what a link leaves in the
// audit trail (writeLinkAudit), and whether a deleted account's person may sign
// in as a new one (recreatesAfterDelete). The protocols stay apart where they
// differ (SAML relinks a changed NameID; an OIDC subject is stable): those flows
// are UpsertOIDCUser and UpsertSAMLUser.
// A rule added to one provider and not the other is how the two drifted before
// this file existed.

// idp names the identity provider a subject belongs to.
type idp int

const (
	idpOIDC idp = iota
	idpSAML
)

func (p idp) String() string {
	if p == idpSAML {
		return "saml"
	}
	return "oidc"
}

// other is the provider that is not p.
func (p idp) other() idp {
	if p == idpSAML {
		return idpOIDC
	}
	return idpSAML
}

// subjectOf is the subject p has bound to u, and otherSubjectOf the one the
// other provider has.
func (p idp) subjectOf(u User) string {
	if p == idpSAML {
		return u.SAMLSubject
	}
	return u.OIDCSubject
}

// providerOf is which identity provider p's subject on u belongs to.
func (p idp) providerOf(u User) string {
	if p == idpSAML {
		return u.SAMLProvider
	}
	return u.OIDCProvider
}

func (p idp) otherSubjectOf(u User) string {
	if p == idpSAML {
		return u.OIDCSubject
	}
	return u.SAMLSubject
}

// linkRefusal says why holder, the account that holds the address a new subject
// of p arrived with, may not be bound to that subject, or nil when it may. It is
// the one place the takeover rule lives (DESIGN: SSO, who may be linked).
//
// Binding hands an account to whoever the identity provider says owns the
// address, so it is allowed only for an account that is a live, enabled person
// who is not an administrator and has no subject of either provider yet:
//
//   - a service account is not a person, and a deleted account keeps its
//     address: ErrEmailTaken, because the address is simply not available;
//   - a disabled account: ErrUserDisabled;
//   - an administrator, an account already bound to the other provider, and an
//     account already bound to this one (to another subject, or to this one):
//     ErrAccountLinkRefused, "this account cannot be linked", the one answer
//     for both providers. Clearing the binding is an administrator's action
//     (Service.ClearSSOBinding), never an identity provider's.
//
// A link of p made with another identity provider counts: after a change of
// provider an administrator clears it (ClearSSOBinding, ClearSSOLinks) before the
// new one may link the account.
//
// The guarded writes ask the same things again at the write
// (AdoptUserByOIDCSubject, LinkLocalUserToSAMLSubject); a test runs one table of
// rows against both so the statements and this function mean the same.
//
// A SAML sign-in whose NameID is new but whose address belongs to an account
// SAML created is not a link but a relink, and does not come here.
func linkRefusal(holder User, p idp, subject string) error {
	switch {
	case holder.ServiceAccount, holder.DeletedAt != nil:
		return ErrEmailTaken
	case holder.Disabled:
		return ErrUserDisabled
	case holder.Role == RoleAdmin:
		return fmt.Errorf("%w: the account is an administrator", ErrAccountLinkRefused)
	case p.otherSubjectOf(holder) != "":
		return fmt.Errorf("%w: the account is bound to another identity provider", ErrAccountLinkRefused)
	case p.subjectOf(holder) != "":
		return fmt.Errorf("%w: the account is bound to another %s subject", ErrAccountLinkRefused, p)
	}
	return nil
}

// recreatesAfterDelete says whether a sign-in of p that arrives with the
// address a deleted account holds may make a new account in its place: holder
// is a person p itself created (a subject of p is bound to it), and not a
// service account. It is the one place the recreate rule lives (DESIGN: SSO, a
// deleted account), for both providers.
//
// Deleting someone means they are gone, so their next sign-in is a new person:
// the caller creates the account with CreateReleasingDeleted scoped to p, which
// retires the old row's address and subjects in the same transaction and leaves
// the row, and what points at it, where it was. A deleted local account, a
// deleted account only the other provider created, and a service account keep
// their address: linkRefusal's ErrEmailTaken. Whether the new account may be
// made at all (the allowed-domain list, a verified address) is asked of it as of
// any first sign-in, not here.
func recreatesAfterDelete(holder User, p idp) bool {
	return holder.DeletedAt != nil && !holder.ServiceAccount && p.subjectOf(holder) != ""
}

// releaseScope is what a create by a sign-in of p may free of the deleted rows
// that hold its address: the ones p created.
func (p idp) releaseScope() ReleaseScope {
	if p == idpSAML {
		return ReleaseSAMLCreated
	}
	return ReleaseOIDCCreated
}

// errLostRace is what one pass of a sign-in returns when something changed under
// it (another request created or retired the row it was about to write), so the
// sign-in is decided again from the start. Never leaves the package.
var errLostRace = errors.New("the account changed during the sign-in")

// signInAttempts bounds those passes. One lost race is the normal case (two
// first sign-ins of one person); a third pass only happens when a second
// concurrent change landed in between.
const signInAttempts = 3

// retryLostRace runs one pass until it stops losing, at most signInAttempts
// times, and answers exhausted when it never did.
func retryLostRace(exhausted error, pass func() (User, error)) (User, error) {
	for range signInAttempts {
		u, err := pass()
		if !errors.Is(err, errLostRace) {
			return u, err
		}
	}
	return User{}, exhausted
}

// ExemptFromDomainList is an administrator that an administrator has exempted
// from the allowed-domain list (SetDomainExemption). The role test repeats the
// database CHECK, so a stale row or an in-memory fake cannot disagree with it.
func (u User) ExemptFromDomainList() bool { return u.DomainExempt && u.Role == RoleAdmin }

// AdmitsDomain is the allowed-domain decision for an SSO sign-in of account u
// (the zero User for a subject nobody holds) arriving with address addr: the
// list admits the address, or u is exempt from the list. It skips the domain
// comparison and nothing else. Signup and copy conversion keep asking
// IsEmailDomainAllowed: the exemption does not widen them.
func AdmitsDomain(u User, addr string, allowed []string) bool {
	return u.ExemptFromDomainList() || IsEmailDomainAllowed(addr, allowed)
}

// syncKnownIdentity is what a sign-in of a subject the account already holds
// updates, the same for both providers: refuse an inactive account; take the
// address the provider now sends when it parses and is more than a change of
// case; refuse an address the allowed-domain list does not admit; take the name
// when one was sent; write the address and the name and nothing else.
//
// An address that does not parse leaves the stored one alone: an IdP now
// sending one that cannot be mailed must not lock out or overwrite an existing
// account (#389). The parsed form is stored, not the input: ValidateEmail strips
// brackets and needless quotes, and storing "<a@b>" verbatim made an account
// that could only be signed into by typing the brackets. An IdP that stops
// releasing an attribute must not blank what is stored either: the email column
// is unique, so the second user that happened to could not log in at all.
//
// allowedDomains is judged against the address the account will have, on every
// sign-in. The OIDC callback judges the address it was sent before it gets here
// (and so passes nil); SAML hands the list in, because the assertion's address is
// only read here.
//
// The address and the name, and nothing else. This used to write the whole row on
// every sign-in, carrying role, password hash and MFA state from the read a few
// statements up, so a demotion or an administrator's password reset landing in
// that window was written back by the next sign-in. ErrEmailTaken comes from the
// store when the address the provider now sends belongs to another account.
func (s *Service) syncKnownIdentity(ctx context.Context, u User, email, displayName string, allowedDomains []string) (User, error) {
	if !u.IsActive() {
		return User{}, ErrUserDisabled
	}
	moved := false
	if email != "" {
		if addr, err := ValidateEmail(email); err == nil && addr != u.Email {
			u.Email, moved = addr, true
		}
	}
	if !AdmitsDomain(u, u.Email, allowedDomains) {
		return User{}, ErrDomainNotAllowed
	}
	if displayName != "" {
		u.DisplayName = displayName
	}
	u.UpdatedAt = time.Now()
	if err := s.store.SyncFederated(ctx, u.ID, u.Email, u.DisplayName); err != nil {
		return User{}, err
	}
	// A new address can revoke a temporary password, which moves the epoch the
	// session about to start must carry.
	if moved {
		return s.store.GetByID(ctx, u.ID)
	}
	return u, nil
}

// writeLinkAudit records that account u was bound (relinked: its subject was
// replaced) to a subject of p, as <p>_linked or <p>_relinked: actor the account,
// since its owner signing in is the one thing that happened, and a flag. Neither
// the subject nor the address is written. Detached and best effort (ADR-0005),
// as every entry this service writes is.
func (s *Service) writeLinkAudit(ctx context.Context, p idp, u User, relinked bool) {
	action := p.String() + "_linked"
	if relinked {
		action = p.String() + "_relinked"
	}
	s.writeAuditEntry(context.WithoutCancel(ctx), audit.Entry{
		ActorID: &u.ID, EntityType: "user", EntityID: u.ID, Action: action,
		After: map[string]any{p.String() + "_subject_changed": true},
	})
}

// PendingSAMLRelink is a new NameID for a SAML-bound administrator who has a
// password, waiting for that administrator to sign in locally once. It lives in
// the browser's session and nowhere else; nothing is written to the account
// until ConfirmSAMLRelink. The server stores it opaquely, as it does a staged
// passkey ceremony.
type PendingSAMLRelink struct {
	UserID      uuid.UUID `json:"user_id"`      // the administrator the address matched
	OldSubject  string    `json:"old_subject"`  // the subject the account held when the prompt was made
	NewSubject  string    `json:"new_subject"`  // the NameID that arrived
	Provider    string    `json:"provider"`     // who issued both
	DisplayName string    `json:"display_name"` // from the assertion, as RelinkSAMLSubject writes it
	Until       time.Time `json:"until"`        // the prompt dies here
}

// Expired is whether the prompt has run out of time at now.
func (p PendingSAMLRelink) Expired(now time.Time) bool { return !now.Before(p.Until) }

var (
	// ErrSAMLRelinkNeedsProof is what UpsertSAMLUser answers, with the account
	// it matched, when the NameID is new and the account is an administrator
	// with a password: nothing was written, and nobody is signed in.
	ErrSAMLRelinkNeedsProof = errors.New("the administrator must confirm the new SAML identity with their password")
	// ErrSAMLRelinkStale is the one refusal for a prompt that is expired, or
	// whose account changed under it (another subject, disabled, deleted, the
	// NameID taken).
	ErrSAMLRelinkStale = errors.New("the SAML identity to link has expired or changed")
	// ErrSAMLRelinkWrongAccount is a confirmation by a session signed in as an
	// account other than the one the address matched.
	ErrSAMLRelinkWrongAccount = errors.New("signed in as a different account from the one the SAML identity matched")
)

// relinkNeedsLocalProof: an administrator with a password must prove it before
// an identity provider may move their account to a new NameID. A SAML-only
// administrator (no password) has no local proof to give and keeps the
// documented trust (DESIGN: SAML, step 2).
func relinkNeedsLocalProof(u User) bool { return u.Role == RoleAdmin && u.PasswordHash != "" }

// ConfirmSAMLRelink binds p.NewSubject to the account, for a session that has
// just signed in locally as that account: signedIn is the session's user. It is
// the only door that completes a relink UpsertSAMLUser stopped at
// ErrSAMLRelinkNeedsProof.
//
// ErrSAMLRelinkStale for an expired prompt, and for an account that is no
// longer live, enabled and bound to the subject it held when the prompt was
// made, or whose new subject another account holds now.
// ErrSAMLRelinkWrongAccount when signedIn is not the account the prompt names.
// ErrDomainNotAllowed when the allowed-domain list, asked again because the
// setting can change inside the window, no longer admits the address. The role
// is not asked again: an account demoted meanwhile would have relinked without
// proof, so requiring it only makes this stricter.
//
// Audited as saml_relinked with local_proof; no session ends and the security
// epoch does not move, as for every link.
func (s *Service) ConfirmSAMLRelink(ctx context.Context, p PendingSAMLRelink, signedIn uuid.UUID, now time.Time, allowedDomains []string) (User, error) {
	switch {
	case p.Expired(now):
		return User{}, ErrSAMLRelinkStale
	case signedIn != p.UserID:
		return User{}, ErrSAMLRelinkWrongAccount
	}
	u, err := s.store.GetByIDAdmin(ctx, p.UserID)
	switch {
	case errors.Is(err, ErrNotFound):
		return User{}, ErrSAMLRelinkStale
	case err != nil:
		return User{}, fmt.Errorf("reading the account to relink: %w", err)
	case u.DeletedAt != nil, u.Disabled, u.ServiceAccount:
		return User{}, ErrSAMLRelinkStale
	case !AdmitsDomain(u, u.Email, allowedDomains):
		return User{}, ErrDomainNotAllowed
	}
	relinked, ok, err := s.store.RelinkSAMLSubjectFrom(ctx, p.UserID, p.Provider, p.OldSubject, p.NewSubject, p.DisplayName)
	if err != nil {
		return User{}, err
	}
	if !ok {
		return User{}, ErrSAMLRelinkStale
	}
	s.writeAuditEntry(context.WithoutCancel(ctx), audit.Entry{
		ActorID: &relinked.ID, EntityType: "user", EntityID: relinked.ID, Action: "saml_relinked",
		After: map[string]any{"saml_subject_changed": true, "local_proof": true},
	})
	return relinked, nil
}

// writeRelinkPromptAudit records that an administrator with a password was
// asked to confirm a new NameID: someone at the identity provider asserted
// their address. No actor (nobody here is signed in), no flags, and neither the
// NameID nor the address. Detached and best effort (ADR-0005).
func (s *Service) writeRelinkPromptAudit(ctx context.Context, u User) {
	s.writeAuditEntry(context.WithoutCancel(ctx), audit.Entry{
		EntityType: "user", EntityID: u.ID, Action: "saml_relink_prompted", After: map[string]any{},
	})
}

// SetDomainExemption exempts an administrator from the allowed-domain list, or
// ends the exemption (SSO, Domain exemption). actorID is the administrator who
// asked: never the account itself (ErrOwnAccount), and the store writes the
// user.domain_exemption_changed entry in the same transaction as the flag.
//
// ErrNotFound for an account that does not exist or is deleted. A validation
// error for an account that is not an administrator, in either direction: the
// database would refuse the flag on any other role. A value the account already
// holds changes nothing and writes no entry. A disabled administrator may be
// changed (a re-enabled one comes back as it was). No session ends: the list is
// asked at sign-in.
//
// The stranding guard on clearing is the caller's (it knows what is reachable).
func (s *Service) SetDomainExemption(ctx context.Context, id uuid.UUID, exempt bool, actorID uuid.UUID) error {
	if id == actorID {
		return ErrOwnAccount
	}
	ctx = context.WithoutCancel(ctx)
	applied, err := s.store.SetDomainExemption(ctx, id, exempt, &actorID)
	if err != nil {
		return err
	}
	if applied {
		return nil
	}
	u, err := s.store.GetByIDAdmin(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case u.DeletedAt != nil:
		return fmt.Errorf("setting the domain exemption of user %s: %w", id, ErrNotFound)
	case u.Role != RoleAdmin:
		return ErrExemptNeedsAdmin
	}
	return nil // already the value asked for
}

// ClearedBinding is which providers' subjects ClearSSOBinding took off an account.
type ClearedBinding struct{ SAML, OIDC bool }

// ClearSSOBinding clears an account's SAML and OIDC subjects, so that its next
// sign-in through either provider links it by address again. It is the way out
// for an account bound to the wrong identity, or to the provider it no longer
// uses: the sign-in itself never takes a bound account from one provider to the
// other (owner decision 7).
//
// Audited as sso_binding_cleared, actor the administrator, flags only for the
// providers that were bound; nothing is written when nothing was. Nothing else
// about the account changes, and no session ends: a link does neither, and this
// is the same kind of change.
//
// ErrNotFound for an account that does not exist or is deleted. A refused
// administrator (no password, so the binding is their only way in) is a
// validation error: signing in could not put the binding back, because an
// administrator is never linked.
func (s *Service) ClearSSOBinding(ctx context.Context, id uuid.UUID, actorID *uuid.UUID) (ClearedBinding, error) {
	ctx = context.WithoutCancel(ctx)
	cleared, applied, err := s.store.ClearSSOBinding(ctx, id)
	if err != nil {
		return ClearedBinding{}, err
	}
	if !applied {
		u, err := s.store.GetByIDAdmin(ctx, id)
		if err != nil {
			return ClearedBinding{}, err
		}
		if u.DeletedAt != nil {
			return ClearedBinding{}, fmt.Errorf("clearing the binding of user %s: %w", id, ErrNotFound)
		}
		return ClearedBinding{}, fmt.Errorf("%w: this administrator has no password, so the binding is their only way in", ErrValidation)
	}
	after := map[string]any{}
	if cleared.SAML {
		after["saml_subject_changed"] = true
	}
	if cleared.OIDC {
		after["oidc_subject_changed"] = true
	}
	if len(after) > 0 {
		s.writeAuditEntry(ctx, audit.Entry{
			ActorID: actorID, EntityType: "user", EntityID: id, Action: "sso_binding_cleared", After: after,
		})
	}
	return cleared, nil
}

// ClearedLinks is what ClearSSOLinks did: how many accounts it unlinked, and the
// administrators it left linked because they have no password.
type ClearedLinks struct {
	Cleared int
	Kept    []User
}

// ClearSSOLinks unlinks every account linked at one identity provider of protocol
// ("saml" or "oidc"), so that each next sign-in is a first one. The caller has
// checked that it is not the provider in use.
//
// Only that link goes: a link of the other protocol, and everything else about the
// account, stays, and no session ends (as ClearSSOBinding). An administrator with
// no password keeps theirs, for ClearSSOBinding's reason: an administrator is never
// linked, so they could not come back. Give them a password first.
//
// Audited in the same transaction: sso_binding_cleared on each account, and one
// sso_links_cleared with the number.
func (s *Service) ClearSSOLinks(ctx context.Context, protocol, provider string, actorID *uuid.UUID) (ClearedLinks, error) {
	if protocol != "saml" && protocol != "oidc" {
		return ClearedLinks{}, fmt.Errorf("%w: unknown protocol %q", ErrValidation, protocol)
	}
	if provider == "" {
		return ClearedLinks{}, fmt.Errorf("%w: name the provider whose links to clear", ErrValidation)
	}
	return s.store.ClearSSOLinks(context.WithoutCancel(ctx), protocol, provider, actorID)
}

// SSOLinks is how many people are linked at one identity provider.
type SSOLinks struct {
	Protocol string `json:"-"` // "saml" or "oidc"
	Provider string `json:"provider"`
	Accounts int    `json:"accounts"`
}

// ListSSOLinksNotKept: see Store.
func (s *Service) ListSSOLinksNotKept(ctx context.Context, protocol, from, to string) ([]uuid.UUID, error) {
	return s.store.ListSSOLinksNotKept(ctx, protocol, from, to)
}

// ListSSOLinks counts the linked people by protocol and provider.
func (s *Service) ListSSOLinks(ctx context.Context) ([]SSOLinks, error) {
	return s.store.ListSSOLinks(ctx)
}

// SAMLMetadataSource is the name migration 000095 gave the SAML links that existed
// before a link recorded its provider: where the metadata came from, because the
// entity ID is inside it. The migration builds the same strings; pasted XML wins
// over a URL, as it does when SAML loads.
func SAMLMetadataSource(metadataURL, metadataXML string) string {
	if metadataXML != "" {
		return fmt.Sprintf("metadata-xml:%x", md5.Sum([]byte(metadataXML)))
	}
	return "metadata-url:" + metadataURL
}

// NameSAMLProvider replaces that name with the entity ID, once the metadata from
// source has been loaded and says what it is.
func (s *Service) NameSAMLProvider(ctx context.Context, source, entityID string) error {
	return s.store.NameSAMLProvider(ctx, source, entityID)
}
