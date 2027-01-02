package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	osuser "os/user"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// unlockPasswordLength is well past the minimum (user.MinPasswordLength) and
// well under the bcrypt limit (user.MaxPasswordLength). 24 characters from a
// 57-character alphabet is about 140 bits.
const unlockPasswordLength = 24

// unlockAlphabet leaves out 0 O 1 l I: the password is read off a terminal and
// typed once, and a character that can be misread is a lockout all over again.
const unlockAlphabet = "23456789abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ"

// unlock is reset-factors plus everything else that keeps somebody out: a
// disabled account, a spent MFA budget, a password they cannot use. It puts
// the account back in a state the owner can sign in from, using nothing but
// shell access to the server, so it adds no remote attack surface (#497; see
// docs/DESIGN.md → Authentication → Passkeys, "The way back in").
//
// For an administrator it also takes "admin" off passkey_required_roles
// (dropAdminPasskeyRequirement), which would otherwise ask them for a device.
//
// Everything below the lookup happens in ONE transaction, the audit entry
// included, and the password is printed only after it commits. A password the
// database never stored is worse than none, and an unlock nobody can see in
// the audit trail is exactly what #306 asked not to have. This is stricter
// than reset-factors, which logs and swallows an audit failure: that command
// changes nothing about how the account authenticates afterwards, this one
// hands out a credential.
//
// The password is returned through out and nowhere else: not slog, not the
// audit entry. It is shown once and the account must replace it at its next
// sign-in (users.must_change_password).
//
// The sign-in throttle (rate_limit_counters) is not touched. It only ever
// delays a login, never refuses the right password, and ends within a minute,
// so it cannot be what is keeping anybody out.
func unlock(ctx context.Context, email string, out io.Writer) error {
	// A command on the server is a door of its own: every entry it writes says
	// "cli". Set here, at the root, because the caller's context carries none.
	ctx = audit.WithProvenance(ctx, audit.Provenance{Via: audit.ViaCLI})
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return fmt.Errorf("usage: /app/server unlock <email>")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	pool, err := database.New(ctx, cfg.DatabaseURL, "go-help-desk-cli")
	if err != nil {
		return fmt.Errorf("connecting to the database: %w", err)
	}
	defer pool.Close()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	// GetByEmail hides deleted accounts and matches exactly, which is the
	// refusal wanted: an unknown or deleted address is an error, not a guess.
	base := dbgen.New(sqlDB)
	lookup := userstore.New(base)
	u, err := lookup.GetByEmail(ctx, email)
	if err != nil {
		// GetByEmail hides an OAuth client's service account (#490), so a
		// miss may be one. It has no password to unlock and the database
		// would refuse one, so say what it is rather than "no such account".
		if name, svcErr := lookup.ServiceAccountName(ctx, email); svcErr == nil {
			return fmt.Errorf("this is the service account for OAuth client %q; manage it through the client", name)
		}
		return fmt.Errorf("no account with the address %q: %w", email, err)
	}
	// Read now so the operator can be told, below, that the password will not
	// get this account in. The unlock still goes ahead: it is still a reset of
	// everything else.
	localAllowed := user.IsLocalAuthAllowed(u, admin.NewService(adminstore.New(base)).SAMLEnabled(ctx))

	password, err := generatePassword()
	if err != nil {
		return err
	}
	// Hashed before the transaction opens: bcrypt at production cost is a
	// quarter of a second that should not be spent holding a row lock.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), user.ProductionBcryptCost)
	if err != nil {
		return fmt.Errorf("hashing the new password: %w", err)
	}

	osUsername := "unknown"
	if osu, err := osuser.Current(); err == nil {
		osUsername = osu.Username
	}
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting the transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op once committed; the failure that matters is Commit's

	q := dbgen.New(sqlDB).WithTx(tx)
	users := userstore.New(q)

	// Factors, and every session with them, exactly as reset-factors does it.
	// Sessions go for the reason reset-factors spells out: a live one carries
	// MFAPassed from the factor just cleared and could register its own.
	removed, err := users.ClearFactors(ctx, u.ID, nil, user.ConnReasonUnlocked)
	if err != nil {
		return fmt.Errorf("clearing their factors and ending their sessions: %w", err)
	}
	if err := users.Unlock(ctx, u.ID, string(hash)); err != nil {
		return err
	}

	var passkeys passkeyChange
	if u.Role == user.RoleAdmin {
		if passkeys, err = dropAdminPasskeyRequirement(ctx, adminstore.New(q)); err != nil {
			return err
		}
	}

	// ActorID nil and "actor" spelled out: nobody signed in, and the console is
	// a fact where an invented user id would be a claim. The OS user and host
	// say who is at it. Neither the password nor its hash is recorded.
	entry := audit.Entry{
		ID:         uuid.New(),
		ActorID:    nil,
		EntityType: "user",
		EntityID:   u.ID,
		Action:     "account_unlock",
		After: map[string]any{
			"actor":                "server console",
			"source":               "cli",
			"os_user":              osUsername,
			"host":                 host,
			"passkeys_removed":     removed,
			"totp_cleared":         true,
			"sessions_revoked":     true,
			"was_disabled":         u.Disabled,
			"mfa_lockout_cleared":  true,
			"password_replaced":    true,
			"must_change_password": true,
		},
		CreatedAt: time.Now(),
	}
	if passkeys.to != "" {
		entry.After["settings_repaired"] = map[string]any{
			admin.KeyPasskeyRequiredRoles: map[string]any{"from": passkeys.from, "to": passkeys.to},
		}
	}
	if err := auditstore.New(q).Create(ctx, entry); err != nil {
		return fmt.Errorf("writing the audit entry: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}

	// To the writer given, not the structured log: somebody is watching this
	// run in a terminal, and a log line is a copy that outlives it.
	fmt.Fprintf(out,
		"Unlocked %s (%s).\n"+
			"  Every second factor cleared (passkeys removed: %d)\n"+
			"  Account enabled, MFA lockout cleared\n"+
			"  All sessions ended\n\n"+
			"  New password: %s\n\n"+
			"This is shown once and is not stored anywhere in readable form. They must\n"+
			"change it when they sign in; until they do, it is all the account can do.\n",
		u.Email, u.DisplayName, removed, password)
	if passkeys.to != "" {
		why := "it required one of administrators"
		if passkeys.unreadable {
			why = "it could not be read, which required one of everyone"
		}
		fmt.Fprintf(out,
			"\nChanged a setting: administrators no longer need a passkey, because\n"+
				"%s %s.\n"+
				"  Was: %s\n"+
				"  Now: %s\n"+
				"Review it under Admin, Settings after signing in.\n",
			admin.KeyPasskeyRequiredRoles, why, passkeys.from, passkeys.to)
	}
	if !localAllowed {
		fmt.Fprintf(out,
			"\nNote: SAML sign-in is required on this instance, so this account cannot sign in\n"+
				"with a password; only administrators can. The password above will not get them in.\n")
	}
	return nil
}

// passkeyChange is what unlock did to passkey_required_roles: the zero value
// when nothing.
type passkeyChange struct {
	from, to   string
	unreadable bool
}

// dropAdminPasskeyRequirement takes "admin" off passkey_required_roles, so an
// administrator with no device can finish signing in (Erik's rule: the console
// always gets an administrator in). An unreadable list is read by the server as
// every role, so it is rewritten as every role but "admin". Every other role
// stays as it was held.
func dropAdminPasskeyRequirement(ctx context.Context, settings *adminstore.Store) (passkeyChange, error) {
	none := passkeyChange{}
	raw, err := settings.Get(ctx, admin.KeyPasskeyRequiredRoles)
	if errors.Is(err, admin.ErrSettingNotFound) {
		return none, nil
	}
	if err != nil {
		return none, err
	}
	inForce, unreadable := admin.InForce(admin.KeyPasskeyRequiredRoles, raw)
	var roles []string
	if err := json.Unmarshal(inForce, &roles); err != nil {
		return none, fmt.Errorf("reading %s: %w", admin.KeyPasskeyRequiredRoles, err)
	}
	isAdmin := func(r string) bool { return r == string(user.RoleAdmin) }
	if !slices.ContainsFunc(roles, isAdmin) {
		return none, nil
	}
	value, err := json.Marshal(slices.DeleteFunc(roles, isAdmin))
	if err != nil {
		return none, fmt.Errorf("encoding the passkey roles: %w", err)
	}
	if err := settings.Set(ctx, admin.KeyPasskeyRequiredRoles, value); err != nil {
		return none, fmt.Errorf("replacing %s: %w", admin.KeyPasskeyRequiredRoles, err)
	}
	return passkeyChange{from: string(raw), to: string(value), unreadable: unreadable}, nil
}

// generatePassword draws unlockPasswordLength characters from unlockAlphabet
// with crypto/rand. big.Int rather than a modulo of random bytes, which would
// favour the first few letters.
func generatePassword() (string, error) {
	limit := big.NewInt(int64(len(unlockAlphabet)))
	b := make([]byte, unlockPasswordLength)
	for i := range b {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", fmt.Errorf("generating a password: %w", err)
		}
		b[i] = unlockAlphabet[n.Int64()]
	}
	return string(b), nil
}
