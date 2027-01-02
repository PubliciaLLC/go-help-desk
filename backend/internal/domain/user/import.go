package user

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// PasswordMode is how an imported account gets its credential (#876). No mode
// stores a password at import. Choose lets the person choose a first one through
// Forgot password (User.FirstPasswordAllowed). Generate does the same and also
// queues a mail that gives them a temporary one (IssueTemporaryPassword). None
// does neither: the account signs in through single sign-on, which links it at
// the first sign-in.
type PasswordMode string

const (
	PasswordChoose   PasswordMode = "choose"
	PasswordNone     PasswordMode = "none"
	PasswordGenerate PasswordMode = "generate"
)

// ImportRow is one account an import creates. Role is requester (user) or
// staff: an import never creates an administrator.
type ImportRow struct {
	Email       string
	DisplayName string
	Role        Role
}

// ImportBatch is a whole import.
type ImportBatch struct {
	// ActorID is the administrator; ImportID names the import, and goes in each
	// account's audit entry.
	ActorID, ImportID uuid.UUID
	Mode              PasswordMode
	// Notify queues the account-created mail with each account (#876).
	Notify bool
	Rows   []ImportRow
	// Summary is the import's own audit entry, made from what happened to each
	// row (parallel to Rows). It is written in the import's transaction, so it
	// may be called again if that is rerun.
	Summary func([]Imported) audit.Entry
}

// ImportOutcome is what an import did with one address.
type ImportOutcome string

const (
	// ImportCreated: a new account.
	ImportCreated ImportOutcome = "created"
	// ImportExists: a live account already holds the address. Nothing changed.
	ImportExists ImportOutcome = "exists"
	// ImportReleased: a deleted account held the address; it gave the address
	// up and the new account was created (see releaseEntries).
	ImportReleased ImportOutcome = "released"
	// ImportRejected: the database refused this account on its own.
	ImportRejected ImportOutcome = "rejected"
)

// Imported is what happened to one account of an import.
type Imported struct {
	UserID  uuid.UUID // the new account's, when Outcome is created or released
	Outcome ImportOutcome
	// Released are the deleted accounts that gave up the address.
	Released []uuid.UUID
	// SQLState and Constraint say why a row was rejected. Never a value.
	SQLState, Constraint string
}

// ImportFinish is what else an import writes, from what it did to each account:
// the mail to queue and the audit entries.
type ImportFinish func([]Imported) ([]notification.NewRow, []audit.Entry, error)

// ErrImportPasswordMode is an unknown PasswordMode.
var ErrImportPasswordMode = errors.New("unknown password mode")

// Holder is what already holds an address, which is what decides what an
// import would do with it.
type Holder string

const (
	HolderNone Holder = ""
	// HolderLive: a live account of any role, disabled or a service account.
	HolderLive Holder = "live"
	// HolderDeleted: a deleted account, which gives the address up.
	HolderDeleted Holder = "deleted"
)

// ImportHolders says what holds each of the addresses, for the import's preview;
// an address nobody holds is not in the map. It writes nothing.
func (s *Service) ImportHolders(ctx context.Context, emails []string) (map[string]Holder, error) {
	holders, err := s.store.HoldersByEmail(ctx, emails)
	if err != nil {
		return nil, fmt.Errorf("looking up imported addresses: %w", err)
	}
	return holders, nil
}

// Import creates the accounts of b in one transaction, with their mail and audit
// entries, and answers what happened to each, parallel to b.Rows. A live holder
// of an address is ImportExists: the row is skipped, and nothing about the
// existing account changes. Two imports racing for one address resolve the same
// way, through the unique index. A row the database refuses is ImportRejected and
// the rest are created. Any other failure creates nothing.
func (s *Service) Import(ctx context.Context, b ImportBatch) ([]Imported, error) {
	switch b.Mode {
	case PasswordChoose, PasswordNone:
	case PasswordGenerate:
		b.Notify = true // the mail is the only way the password reaches anyone
	default:
		return nil, ErrImportPasswordMode
	}
	users := make([]User, len(b.Rows))
	for i, row := range b.Rows {
		if row.Role != RoleUser && row.Role != RoleStaff {
			return nil, fmt.Errorf("%w: an import creates requesters and staff only", ErrValidation)
		}
		u, err := s.newUser(CreateUserInput{Email: row.Email, DisplayName: row.DisplayName, Role: row.Role})
		if err != nil {
			return nil, err
		}
		u.FirstPasswordAllowed = b.Mode != PasswordNone
		users[i] = u
	}
	// In address order, so that two imports of overlapping files take their locks
	// in the same order and wait for each other instead of deadlocking. order[k]
	// is the row the k'th sorted account came from.
	order := make([]int, len(users))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(users[a].Email, users[b].Email) })
	sorted := make([]User, len(users))
	for k, i := range order {
		sorted[k] = users[i]
	}
	inRowOrder := func(done []Imported) []Imported {
		out := make([]Imported, len(done))
		for k, i := range order {
			out[i] = done[k]
		}
		return out
	}

	done, err := s.store.ImportUsers(ctx, sorted, func(done []Imported) ([]notification.NewRow, []audit.Entry, error) {
		var mail []notification.NewRow
		var entries []audit.Entry
		for k, d := range done {
			if d.Outcome != ImportCreated && d.Outcome != ImportReleased {
				continue
			}
			u := sorted[k]
			if b.Notify {
				row, err := accountCreatedRow(u.ID, b.Mode)
				if err != nil {
					return nil, nil, err
				}
				mail = append(mail, row)
			}
			entries = append(entries, releaseEntries(d.Released, u.ID, &b.ActorID)...)
			entries = append(entries, creationEntry(u, &b.ActorID, map[string]any{"import_id": b.ImportID.String()}))
		}
		now := time.Now()
		for i := range entries {
			entries[i].ID, entries[i].CreatedAt = uuid.New(), now
		}
		if b.Summary != nil {
			entries = append(entries, b.Summary(inRowOrder(done)))
		}
		return mail, entries, nil
	})
	if err != nil {
		return nil, fmt.Errorf("importing users: %w", err)
	}
	return inRowOrder(done), nil
}

// AddressChangedRow is the account mail queued when a new address revoked a
// temporary password (#876). sso is for an account that has a single sign-on
// link, which gets no new password.
func AddressChangedRow(id uuid.UUID, sso bool) (notification.NewRow, error) {
	mode := PasswordGenerate
	if sso {
		mode = PasswordNone
	}
	return accountMailRow(id, mode, map[string]any{"address_changed": true})
}

// accountCreatedRow is the outbox row for a new account's mail. It names the
// account by id and says which mail is sent: never a password, which is made
// when the mail goes.
func accountCreatedRow(id uuid.UUID, mode PasswordMode) (notification.NewRow, error) {
	return accountMailRow(id, mode, map[string]any{})
}

func accountMailRow(id uuid.UUID, mode PasswordMode, payload map[string]any) (notification.NewRow, error) {
	payload["user_id"], payload["sso"] = id.String(), mode == PasswordNone
	if mode == PasswordGenerate {
		payload["temporary_password"] = true
	}
	body, err := notification.EncodeEvent(notification.Event{
		Type:       notification.EventAccountCreated,
		OccurredAt: time.Now(),
		Payload:    payload,
	})
	if err != nil {
		return notification.NewRow{}, fmt.Errorf("encoding the account-created event: %w", err)
	}
	return notification.NewRow{ID: uuid.New(), Channel: notification.ChannelWelcome, Event: body}, nil
}

// creationEntry records that actorID created the account u: user_created, the
// role and the kind of sign-in, and anything in extra. Ids and kinds only: no
// address, name or password.
func creationEntry(u User, actorID *uuid.UUID, extra map[string]any) audit.Entry {
	after := map[string]any{"role": string(u.Role), "auth": authKind(u)}
	for k, v := range extra {
		after[k] = v
	}
	return audit.Entry{ActorID: actorID, EntityType: "user", EntityID: u.ID, Action: "user_created", After: after}
}

// authKind is how a new account signs in before any single sign-on link:
// "local" with a password or with a first one still to choose, "none" without.
func authKind(u User) string {
	if u.PasswordHash != "" || u.FirstPasswordAllowed {
		return "local"
	}
	return "none"
}
