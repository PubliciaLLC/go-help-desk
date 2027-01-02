package user

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// PasswordMode is how an imported account gets its credential (#876). Neither
// mode stores a password. Generate (the API's name for it) lets the person
// choose a first one through Forgot password (User.FirstPasswordAllowed). None
// does not: the account signs in through single sign-on, which links it at the
// first sign-in.
type PasswordMode string

const (
	PasswordGenerated PasswordMode = "generate"
	PasswordNone      PasswordMode = "none"
)

// ImportInput is one account an import creates. Role is requester (user) or
// staff: an import never creates an administrator.
type ImportInput struct {
	Email       string
	DisplayName string
	Role        Role
	Mode        PasswordMode
	// Notify queues the account-created mail with the account (#876).
	Notify bool
}

// ImportOutcome is what CreateImported did with the address.
type ImportOutcome string

const (
	// ImportCreated: a new account.
	ImportCreated ImportOutcome = "created"
	// ImportExists: a live account already holds the address. Nothing changed.
	ImportExists ImportOutcome = "exists"
	// ImportReleased: a deleted account held the address; it gave the address
	// up and the new account was created (see releaseAudit).
	ImportReleased ImportOutcome = "released"
)

// ErrImportPasswordMode is an unknown PasswordMode.
var ErrImportPasswordMode = errors.New("unknown password mode")

// Holder is what already holds an address, which is what decides what an
// import would do with it.
type Holder string

const (
	HolderNone Holder = "none"
	// HolderLive: a live account of any role, disabled or a service account.
	HolderLive Holder = "live"
	// HolderDeleted: a deleted account, which gives the address up.
	HolderDeleted Holder = "deleted"
)

// ImportClassify says what holds an address, for the import's preview. It
// writes nothing.
func (s *Service) ImportClassify(ctx context.Context, email string) (Holder, error) {
	u, err := s.store.GetByEmailAnyState(ctx, email)
	switch {
	case errors.Is(err, ErrNotFound):
		return HolderNone, nil
	case err != nil:
		return "", fmt.Errorf("looking up an imported address: %w", err)
	case u.DeletedAt != nil:
		return HolderDeleted, nil
	}
	return HolderLive, nil
}

// CreateImported creates one account for an import row, in one transaction
// with its release of a deleted holder's address. A live holder of the address
// is ImportExists with no error: the row is skipped, and nothing about the
// existing account changes. Two creates racing for one address resolve the
// same way, through the unique index. actorID is the administrator; importID
// names the import the row came from, and goes in the account's audit entry.
func (s *Service) CreateImported(ctx context.Context, in ImportInput, actorID, importID uuid.UUID) (User, ImportOutcome, error) {
	if in.Role != RoleUser && in.Role != RoleStaff {
		return User{}, "", fmt.Errorf("%w: an import creates requesters and staff only", ErrValidation)
	}
	if in.Mode != PasswordGenerated && in.Mode != PasswordNone {
		return User{}, "", ErrImportPasswordMode
	}
	u, err := s.newUser(CreateUserInput{Email: in.Email, DisplayName: in.DisplayName, Role: in.Role})
	if err != nil {
		return User{}, "", err
	}
	u.FirstPasswordAllowed = in.Mode == PasswordGenerated
	var mail []notification.NewRow
	if in.Notify {
		row, err := accountCreatedRow(u.ID, in.Mode == PasswordNone)
		if err != nil {
			return User{}, "", err
		}
		mail = append(mail, row)
	}
	// The mail is queued by the create's own transaction: an account that exists
	// already queues nothing, so sending a chunk again mails nobody twice.
	released, err := s.store.CreateReleasingDeleted(ctx, u, ReleaseAnyDeleted, mail...)
	if err != nil {
		if errors.Is(err, ErrEmailTaken) {
			return User{}, ImportExists, nil
		}
		return User{}, "", fmt.Errorf("creating imported user: %w", err)
	}
	s.releaseAudit(ctx, released, u.ID, &actorID)
	s.creationAudit(ctx, u, &actorID, map[string]any{"import_id": importID.String()})
	if len(released) > 0 {
		return u, ImportReleased, nil
	}
	return u, ImportCreated, nil
}

// accountCreatedRow is the outbox row for a new account's mail. It names the
// account by id; sso picks which of the two mails is sent.
func accountCreatedRow(id uuid.UUID, sso bool) (notification.NewRow, error) {
	body, err := notification.EncodeEvent(notification.Event{
		Type:       notification.EventAccountCreated,
		OccurredAt: time.Now(),
		Payload:    map[string]any{"user_id": id.String(), "sso": sso},
	})
	if err != nil {
		return notification.NewRow{}, fmt.Errorf("encoding the account-created event: %w", err)
	}
	return notification.NewRow{ID: uuid.New(), Channel: notification.ChannelWelcome, Event: body}, nil
}

// creationAudit records that actorID created the account u: user_created, the
// role and the kind of sign-in, and anything in extra. Ids and kinds only: no
// address, name or password. Best effort and detached, like every user entry.
func (s *Service) creationAudit(ctx context.Context, u User, actorID *uuid.UUID, extra map[string]any) {
	after := map[string]any{"role": string(u.Role), "auth": authKind(u)}
	for k, v := range extra {
		after[k] = v
	}
	s.writeAuditEntry(context.WithoutCancel(ctx), audit.Entry{
		ActorID: actorID, EntityType: "user", EntityID: u.ID, Action: "user_created", After: after,
	})
}

// authKind is how a new account signs in before any single sign-on link:
// "local" with a password or with a first one still to choose, "none" without.
func authKind(u User) string {
	if u.PasswordHash != "" || u.FirstPasswordAllowed {
		return "local"
	}
	return "none"
}
