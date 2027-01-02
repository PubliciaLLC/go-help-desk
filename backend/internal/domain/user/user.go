package user

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrValidation marks a refusal caused by the caller's input rather than by
// anything going wrong. Without it these came back as plain errors, which
// handleError cannot tell from a database outage — so a mistyped email address
// was answered with 500 "an internal error occurred" and logged as one.
var ErrValidation = errors.New("invalid input")

// ErrServiceAccount marks a refusal to give a service account a way to sign
// in: a password, a second factor, an SSO identity, or the admin role. The
// database refuses the same writes (users_service_account_inert); this is the
// answer a caller can act on.
var ErrServiceAccount = errors.New("a service account cannot sign in, hold a password or second factor, or be an administrator")

// Role names the three access tiers. Order matters: do not change values.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleStaff Role = "staff"
	RoleUser  Role = "user"
)

// Valid reports whether r is one of the three roles.
func (r Role) Valid() bool {
	return r == RoleAdmin || r == RoleStaff || r == RoleUser
}

// User is the canonical representation of an identity in the system.
// It is auth-method-agnostic: PasswordHash is empty for SAML-only accounts;
// SAMLSubject is empty for local-only accounts.
type User struct {
	ID           uuid.UUID `json:"id"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"display_name"`
	Role         Role      `json:"role"`
	PasswordHash string    `json:"-"`
	MFASecret    string    `json:"-"`
	MFAEnabled   bool      `json:"mfa_enabled"`
	SAMLSubject  string    `json:"-"`
	OIDCSubject  string    `json:"-"`
	// SAMLProvider (an entity ID) and OIDCProvider (an issuer) say whose subject
	// that is. A link is used only for a sign-in from that provider.
	SAMLProvider string `json:"-"`
	OIDCProvider string `json:"-"`
	Disabled     bool   `json:"disabled"`
	// FirstPasswordAllowed: the account has no password and may set its first
	// one through Forgot password. Only the CSV import sets it (#876); without
	// it an empty PasswordHash is never mailed a link, because such an account
	// signs in through single sign-on. The database allows it only on an account
	// with no password, no SSO link and no service account
	// (users_first_password_allowed_check), so every write of a password or a
	// link clears it.
	FirstPasswordAllowed bool `json:"-"`
	// ServiceAccount marks the identity an OAuth client acts as. It can never
	// sign in: the database refuses a password, a second factor, an SSO
	// identity or the admin role on such a row.
	ServiceAccount bool `json:"service_account"`
	// MustChangePassword is set by the server console's unlock command and by
	// an administrator's password reset, and cleared when the account holder
	// changes the password (#497).
	MustChangePassword bool `json:"must_change_password"`
	// TemporaryPasswordExpiresAt is set while the password is one the server
	// generated and mailed (#876): sign-in refuses it from then. The database
	// allows it only beside a password that must be changed
	// (users_temporary_password_check), so every statement that replaces or
	// removes that password clears it.
	TemporaryPasswordExpiresAt *time.Time `json:"-"`
	CreatedAt                  time.Time  `json:"created_at"`
	UpdatedAt                  time.Time  `json:"updated_at"`
	DeletedAt                  *time.Time `json:"-"`

	// The person's own staff-email switches (#441, and SLA alerts from #670);
	// see notification.StaffPrefs for what each means and how an administrator's
	// override applies. All on for a new account and for every account that
	// existed before the columns did.
	EmailNotifyAssigned bool `json:"email_notify_assigned"`
	EmailNotifyActivity bool `json:"email_notify_activity"`
	EmailNotifyGroup    bool `json:"email_notify_group"`
	EmailNotifySLA      bool `json:"email_notify_sla"`

	// Theme is how this person wants the web UI to look (#709). Only they
	// change it (PATCH /me/appearance); the whole-row Update does not write it.
	// Read-only in the administrator's views. A service account has the column
	// and never uses it.
	Theme Theme `json:"theme"`

	// SessionEpoch is the account's security epoch: a recovery or lifecycle
	// change adds one, and a session minted under an older one does not load.
	// Read with the password hash in the same row, so a sign-in's session
	// carries the epoch of the hash it checked. Internal; never sent.
	SessionEpoch int64 `json:"-"`

	// DomainExempt switches the allowed-domain list off for this account's SSO
	// sign-ins. Only an administrator can hold it (the database CHECK
	// users_domain_exempt_admin_only), and only another administrator sets it
	// (SetDomainExemption). Never sent on its own: the administrator's views
	// carry it, nothing else does. See AdmitsDomain.
	DomainExempt bool `json:"-"`
}

// Theme is how the person wants the web UI to look (#709).
type Theme string

const (
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
	ThemeDevice Theme = "device" // follow the browser's prefers-color-scheme
)

// Valid reports whether t is one of the three choices. The database's CHECK and
// the browser's own storage reading use the same three.
func (t Theme) Valid() bool { return t == ThemeLight || t == ThemeDark || t == ThemeDevice }

// ErrInvalidTheme is returned for any other value.
var ErrInvalidTheme = errors.New("theme must be light, dark or device")

// IsActive returns true when the user is neither disabled nor soft-deleted.
func (u User) IsActive() bool { return !u.Disabled && u.DeletedAt == nil }

// CanReceiveStaffMail reports whether this account may be sent staff email
// about tickets (#441): staff or admin, active, with an address.
//
// Every staff-mail recipient is filtered through here, at the moment of
// sending as well as when the mail is queued. A service account (#434, #490:
// the identity an OAuth client acts as) is never mailed.
func (u User) CanReceiveStaffMail() bool {
	return u.IsActive() && !u.ServiceAccount && u.Email != "" && (u.Role == RoleStaff || u.Role == RoleAdmin)
}

// EmailPreferencesPatch changes only the switches that are set.
type EmailPreferencesPatch struct {
	Assigned, Activity, Group *bool
	SLA                       *bool
}

// Validate returns an error if the user is structurally invalid.
// It does not validate the password hash or MFA secret — those are set by
// the service layer during specific operations.
// ValidateEmail checks that s is a single, bare email address and returns it
// normalised.
//
// Nothing in this application validated an email address. Register stored
// whatever arrived, User.Validate only checked non-empty, and the sole
// mail.ParseAddress lived in the mail sender — which meant an address
// containing CRLF was accepted at signup, written to the database, and became
// a real account on verification. The SMTP layer refuses to send to it, so a
// header was never injected, but the address is also a login identity and it
// was never a valid one.
//
// A display name is rejected: "Attacker <victim@example.com>" parses happily
// and would store a different address than it appears to.
func ValidateEmail(s string) (string, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", fmt.Errorf("%w: email is required", ErrValidation)
	}
	// Addresses must be ASCII so that they compare reliably.
	if !isASCII(trimmed) {
		return "", fmt.Errorf("%w: email address must contain only ASCII characters", ErrValidation)
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %q is not an email address", ErrValidation, trimmed)
	}
	if addr.Name != "" {
		return "", fmt.Errorf("%w: email address must not include a display name", ErrValidation)
	}
	if addr.Address == "" {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}
	// mail.ParseAddress drops the quotes from a quoted local part, so
	// "john doe"@example.com comes back as john doe@example.com, which is no
	// longer an address. Stored, it fails when the mailer parses it again, and
	// the person is never sent anything (#389). So the result must parse back
	// to itself. A quoted local part that never needed its quotes
	// ("john"@example.com, stored as john@example.com) still passes.
	if again, err := mail.ParseAddress(addr.Address); err != nil || again.Address != addr.Address {
		return "", fmt.Errorf("%w: %q cannot be used: an address that needs quotation marks is not supported", ErrValidation, trimmed)
	}
	return strings.ToLower(addr.Address), nil
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// asciiLower lower-cases A-Z and nothing else. For text that may be non-ASCII
// and is only compared, never stored.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// checkDisplayText refuses a display name Postgres cannot store (a NUL, or bytes
// that are not UTF-8): a NUL is refused at every write, so nothing faults in
// the database and the caller is told what was wrong.
func checkDisplayText(name string) error {
	if !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		return fmt.Errorf("%w: display name must be valid UTF-8 with no NUL character", ErrValidation)
	}
	return nil
}

func (u *User) Validate() error {
	// The parsed form is kept, not discarded. ValidateEmail accepts the
	// angle-bracket spelling — mail.ParseAddress does — and throwing its
	// answer away stored "<someone@example.com>" verbatim, brackets and all.
	// Login looks up the bare address, so the account could only be signed
	// into by typing the brackets, which nobody does.
	addr, err := ValidateEmail(u.Email)
	if err != nil {
		return err
	}
	u.Email = addr
	if strings.TrimSpace(u.DisplayName) == "" {
		return fmt.Errorf("%w: display name is required", ErrValidation)
	}
	if err := checkDisplayText(u.DisplayName); err != nil {
		return err
	}
	switch u.Role {
	case RoleAdmin, RoleStaff, RoleUser:
	default:
		return fmt.Errorf("%w: invalid role", ErrValidation)
	}
	return nil
}

// IsLocalAuthAllowed returns true if this user may log in with a username and
// password. When SAML is globally enabled, only admins retain local auth as a
// failsafe. In all other cases local auth is available to everyone.
func IsLocalAuthAllowed(u User, samlEnabled bool) bool {
	return MaySignInWithoutSAML(u.Role, samlEnabled)
}

// MaySignInWithoutSAML is the rule behind "Require SAML for staff and users"
// (saml_enabled): with it on, only an administrator may sign in by any means
// other than SAML — a password or OIDC. Administrators keep that as the way
// back in when SAML is down or misconfigured.
func MaySignInWithoutSAML(role Role, samlEnabled bool) bool {
	return !samlEnabled || role == RoleAdmin
}

// AssignableStaff is somebody work can be given to: an id and a name, and
// nothing else.
//
// Its own type rather than a User with most fields blank, because what staff
// may read about their colleagues is narrower than what an administrator may:
// an email address, a role and a login state are not needed to assign a
// ticket, so they are not in this.
type AssignableStaff struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	// Assignable is false for somebody who is still here but cannot be given
	// work — suspended, or moved to a reporting role. Their name is still
	// needed: a ticket already assigned to them has to show who has it, and
	// calling them a former staff member would be untrue.
	Assignable bool `json:"assignable"`
}
