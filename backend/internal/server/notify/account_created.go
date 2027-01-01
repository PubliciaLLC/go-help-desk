package notify

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// AccountCreatedStep is the send-time half of the account-created mail (#876).
// The queued event names the account by id, so the account is read now: one
// deleted or disabled since the import is mailed nothing, nor is a service
// account, and the row is settled. send is normally
// EmailDispatcher.SendAccountCreatedEmail.
func AccountCreatedStep(users StaffUsers, send func(ctx context.Context, to string, sso bool) error) func(context.Context, notification.Event) error {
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
		if len(found) == 0 || !found[0].IsActive() || found[0].ServiceAccount {
			return nil
		}
		return send(ctx, found[0].Email, sso)
	}
}

// SendAccountCreatedEmail tells a person their account exists and where to go:
// Forgot password to choose a password, or the sign-in page for single sign-on.
// It carries no token, name or address (GHSA-p2wx-wvfr-7h3p). The link's host
// comes from configuration.
func (d *EmailDispatcher) SendAccountCreatedEmail(ctx context.Context, to string, sso bool) error {
	c, ok, err := d.sendConfig(ctx)
	if err != nil || !ok {
		return err
	}
	name := "account_created"
	if sso {
		name = "account_created_sso"
	}
	return d.sendAccountMail(ctx, c, to, name, map[string]string{
		"SignInURL": strings.TrimRight(d.cfg.BaseURL, "/") + signInPath(name),
	})
}

// signInPath is the page each account-created mail points at.
func signInPath(template string) string {
	if template == "account_created_sso" {
		return "/login"
	}
	return "/forgot-password"
}
