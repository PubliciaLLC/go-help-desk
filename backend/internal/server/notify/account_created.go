package notify

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// TemporaryPasswords is what AccountCreatedStep needs for a row that asks for
// an emailed password (a generate import, #876).
type TemporaryPasswords struct {
	// SAMLRequired reports the "Require SAML" setting at send time.
	SAMLRequired func(ctx context.Context) (bool, error)
	// Issue generates a password, hands it to send and then stores it:
	// user.Service.IssueTemporaryPassword.
	Issue func(ctx context.Context, u user.User, send func(ctx context.Context, password string, expiresAt time.Time) error) error
	// Send mails it: EmailDispatcher.SendAccountPasswordEmail.
	Send func(ctx context.Context, to, password string, expiresAt time.Time) error
}

// AccountCreatedStep is the send-time half of the account-created mail (#876).
// The queued event names the account by id, so the account is read now: one
// deleted or disabled since the import is mailed nothing, nor is a service
// account, and the row is settled. send is normally
// EmailDispatcher.SendAccountCreatedEmail.
//
// A row that asks for a temporary password gets one only while the account is
// still waiting for its first: a person who has chosen their own since is left
// alone. If "Require SAML" has been turned on since, and the account is one it
// applies to, a password would be useless and the single sign-on mail goes
// instead.
func AccountCreatedStep(users StaffUsers, send func(ctx context.Context, to string, sso bool) error, temp TemporaryPasswords) func(context.Context, notification.Event) error {
	return func(ctx context.Context, ev notification.Event) error {
		raw, _ := ev.Payload["user_id"].(string)
		id, err := uuid.Parse(raw)
		if err != nil {
			return fmt.Errorf("account created event without a user id: %w: %w", ErrPermanent, err)
		}
		sso, _ := ev.Payload["sso"].(bool)
		// GetByIDs leaves a deleted account out rather than failing.
		found, err := users.GetByIDs(ctx, []uuid.UUID{id})
		if err != nil {
			return fmt.Errorf("reading the new account: %w", err)
		}
		if changed, _ := ev.Payload["address_changed"].(bool); changed && len(found) == 1 && found[0].Disabled {
			return errDisabledKept
		}
		if len(found) == 0 || !found[0].IsActive() || found[0].ServiceAccount {
			return nil
		}
		u := found[0]
		if temporary, _ := ev.Payload["temporary_password"].(bool); !temporary {
			return send(ctx, u.Email, sso)
		}
		if !u.FirstPasswordAllowed {
			return nil
		}
		samlRequired, err := temp.SAMLRequired(ctx)
		if err != nil {
			return fmt.Errorf("reading the SAML setting: %w", err)
		}
		if !user.IsLocalAuthAllowed(u, samlRequired) {
			return send(ctx, u.Email, true)
		}
		return temp.Issue(ctx, u, func(ctx context.Context, password string, expiresAt time.Time) error {
			return temp.Send(ctx, u.Email, password, expiresAt)
		})
	}
}

// errDisabledKept keeps the mail an address change queued for a disabled
// account, for Send again.
var errDisabledKept = fmt.Errorf("the account is disabled: %w", ErrPermanent)

// errEmailOff fails an account mail at once when email is off. Settling it as
// sent would lose it: a generate import's person would have no way in and
// nothing would say so. A failed row is kept, and "Send again" queues it.
var errEmailOff = fmt.Errorf("email is off: %w", ErrPermanent)

// SendAccountCreatedEmail tells a person their account exists and where to go:
// Forgot password to choose a password, or the sign-in page for single sign-on.
// It carries no token, name or address (GHSA-p2wx-wvfr-7h3p). The link's host
// comes from configuration.
func (d *EmailDispatcher) SendAccountCreatedEmail(ctx context.Context, to string, sso bool) error {
	name := "account_created"
	if sso {
		name = "account_created_sso"
	}
	return d.sendNewAccountMail(ctx, to, name, map[string]string{})
}

// SendAccountPasswordEmail is SendAccountCreatedEmail with a temporary password
// and when it stops working (#876). No name or address in it either.
func (d *EmailDispatcher) SendAccountPasswordEmail(ctx context.Context, to, password string, expiresAt time.Time) error {
	return d.sendNewAccountMail(ctx, to, "account_created_password", map[string]string{
		"Password": password, "ExpiresAt": expiryText(expiresAt),
	})
}

func (d *EmailDispatcher) sendNewAccountMail(ctx context.Context, to, name string, view map[string]string) error {
	c, ok, err := d.sendConfig(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errEmailOff
	}
	view["SignInURL"] = strings.TrimRight(d.cfg.BaseURL, "/") + signInPath(name)
	return d.sendAccountMail(ctx, c, to, name, view)
}

// expiryText is a time as the mail says it: "15 January 2027 at 14:05 UTC".
func expiryText(t time.Time) string { return t.UTC().Format("2 January 2006 at 15:04 UTC") }

// signInPath is the page each account-created mail points at.
func signInPath(template string) string {
	if template == "account_created" {
		return "/forgot-password"
	}
	return "/login"
}
