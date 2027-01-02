package user

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

// ErrWouldOrphanInstance is the refusal to change an SSO setting that would
// leave every active administrator with no way to authenticate.
//
// The sibling of ErrLastAdmin, for the door that guard does not watch: this
// removes an administrator's ABILITY to authenticate rather than the
// administrator, so the count of administrators never changes and every
// *UnlessLastAdmin statement passes. See #300.
var ErrWouldOrphanInstance = fmt.Errorf(
	"%w: this change would leave no administrator able to sign in", ErrValidation)

// ErrOwnAccount is the refusal to change on your own account something only
// another administrator may change (the domain exemption). The caller says so
// in its own words.
var ErrOwnAccount = errors.New("another administrator must change this on your account")

// ErrExemptNeedsAdmin is the refusal to set or clear the domain exemption of an
// account that is not an administrator. Only an administrator can hold it.
var ErrExemptNeedsAdmin = fmt.Errorf("%w: only an administrator can be exempt from the allowed-domain list", ErrValidation)

// SSOProviders is the identity provider each protocol signs people in through:
// SAML's entity ID and OIDC's issuer, "" when that protocol does not answer.
//
// SAMLKept and OIDCKept are for a save that says a provider is only renamed: the
// name whose links move to the new one in the same write, "" for none.
type SSOProviders struct {
	SAML, OIDC         string
	SAMLKept, OIDCKept string
	// SAMLStays and OIDCStays are the accounts whose link at the kept name will
	// not move, because the new name already has their subject.
	SAMLStays, OIDCStays []uuid.UUID
}

// usable is whether a link (subject at provider) signs in through now. moves is
// false for a link that a rename leaves at the kept name.
func usable(subject, provider, now, kept string, moves bool) bool {
	return subject != "" && now != "" && (provider == now || (kept != "" && provider == kept && moves))
}

// StrandedAdmins reports which of the given active administrators would have
// no way to authenticate with p as the providers and domains as the
// allowed-domain list. See #300.
//
// The last-administrator guard (ErrLastAdmin, and the *UnlessLastAdmin
// statements) refuses to disable, demote or delete the sole administrator,
// because each of those removes an administrator while leaving the count
// wrong. Turning off the identity provider a passwordless administrator
// depends on is the same class of mistake reached through a door that guard
// does not watch: it removes their ABILITY TO AUTHENTICATE while leaving the
// row, the role and the count untouched, so every existing check passes.
//
// A password is always a viable channel regardless of either provider's
// reachability — local login is never gated by SSO settings. A federated
// subject is only a viable channel while its own provider is reachable: an
// account with an OIDCSubject and no password has no way in the moment OIDC
// stops answering, whatever SAML's state is, because that subject was never
// bound to SAML. The same holds when OIDC answers but is another provider: a
// link belongs to the provider it was made with.
//
// Deliberately does not consult MFA (TOTP, and passkeys where that lands): a
// second factor is never a way IN on its own — it gates a session that has
// already authenticated with a first factor (password, SAML or OIDC), so it
// cannot make an otherwise-stranded administrator un-stranded, and it cannot
// be what strands one either. See #300 for the reasoning this separates from.
//
// The allowed-domain list is asked of every SSO sign-in, so a subject is a way
// in only while the list admits the account (AdmitsDomain: an exempt
// administrator is always admitted, and an empty list admits everyone). A
// password is never judged by the list.
func StrandedAdmins(admins []User, p SSOProviders, domains []string) []User {
	var stranded []User
	for _, u := range admins {
		hasPassword := u.PasswordHash != ""
		admitted := AdmitsDomain(u, u.Email, domains)
		hasSAML := usable(u.SAMLSubject, u.SAMLProvider, p.SAML, p.SAMLKept, !slices.Contains(p.SAMLStays, u.ID)) && admitted
		hasOIDC := usable(u.OIDCSubject, u.OIDCProvider, p.OIDC, p.OIDCKept, !slices.Contains(p.OIDCStays, u.ID)) && admitted
		if !hasPassword && !hasSAML && !hasOIDC {
			stranded = append(stranded, u)
		}
	}
	return stranded
}

// DomainExcludedAdmins is the active administrators a non-empty allowed-domain
// list takes single sign-on from: they hold a SAML or OIDC subject, are not
// exempt from the list, and their address is not on it. Whether they keep a
// password is the caller's to say (PasswordHash). An administrator with no
// subject is not listed: they cannot sign in by SSO anyway (an administrator is
// never linked by address), so the list takes nothing from them.
func DomainExcludedAdmins(admins []User, domains []string) []User {
	var out []User
	for _, u := range admins {
		if u.Role != RoleAdmin || (u.SAMLSubject == "" && u.OIDCSubject == "") {
			continue
		}
		if !AdmitsDomain(u, u.Email, domains) {
			out = append(out, u)
		}
	}
	return out
}

// SSOReach reports which providers a person can sign in through now, and the
// allowed-domain list every single sign-on is asked.
type SSOReach func(ctx context.Context) (p SSOProviders, domains []string, err error)

// SetSSOReach wires it: the server holds the loaded providers. Called once at
// start-up, before the service takes requests. Without it the last-administrator
// guard counts every active administrator.
func (s *Service) SetSSOReach(f SSOReach) { s.ssoReach = f }

// adminsWhoCanSignIn is the active administrators who are not stranded now: the
// ones that count when administrator id is removed. A provider that is down is not
// a way in, by the same rule the SSO settings guard uses. Empty when id is not an
// active administrator: removing it takes no way in away, and disabling a person
// must not depend on reading the SSO settings.
func (s *Service) adminsWhoCanSignIn(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	if s.ssoReach == nil {
		return nil, nil
	}
	admins, err := s.store.ListActiveAdmins(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing active admins: %w", err)
	}
	if !slices.ContainsFunc(admins, func(u User) bool { return u.ID == id }) {
		return nil, nil
	}
	p, domains, err := s.ssoReach(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading what single sign-on admits: %w", err)
	}
	var ids []uuid.UUID
	for _, u := range admins {
		if len(StrandedAdmins([]User{u}, p, domains)) == 0 {
			ids = append(ids, u.ID)
		}
	}
	return ids, nil
}

// CheckNotLastAdmin answers ErrLastAdmin when disabling, demoting or deleting the
// active administrator id would be refused. A check ahead of a multi-field save,
// so that a refused one writes nothing; the guarded statements decide.
func (s *Service) CheckNotLastAdmin(ctx context.Context, id uuid.UUID) error {
	admins, err := s.store.ListActiveAdmins(ctx)
	if err != nil {
		return err
	}
	canSignIn, err := s.adminsWhoCanSignIn(ctx, id)
	if err != nil {
		return err
	}
	for _, u := range admins {
		if u.ID != id && (!slices.Contains(canSignIn, id) || slices.Contains(canSignIn, u.ID)) {
			return nil
		}
	}
	return ErrLastAdmin
}
