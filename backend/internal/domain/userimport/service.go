package userimport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// MaxChunkRows is the most rows one confirm call creates. Each Generate row
// costs one bcrypt hash, so the call stays inside the server's write timeout.
const MaxChunkRows = 50

// ResultExists is a row whose address a live account already holds. Only the
// store can say so, so Parse never sets it; Chunk does.
const ResultExists Result = "exists"

// ReasonFailed is a row the store could not create. The reason is deliberately
// vague: the cause is logged by line number only.
const ReasonFailed ReasonCode = "failed"

var (
	// ErrChunkSize is a confirm call with no rows or more than MaxChunkRows.
	ErrChunkSize = fmt.Errorf("a chunk holds 1 to %d rows", MaxChunkRows)
	// ErrModeUnavailable is a password mode the instance cannot use. Its message
	// says why, and nothing is written.
	ErrModeUnavailable = errors.New("password mode unavailable")
	// ErrEmailDisabled is notify requested while email is off. Nothing is written.
	ErrEmailDisabled = errors.New("email is off")
)

// GenerateAvailable says whether the Generate password mode can be offered,
// and why not. Required SAML leaves a password for nobody who can be imported
// (an import never creates an administrator), so it is refused.
func GenerateAvailable(samlRequired bool) (bool, string) {
	if samlRequired {
		return false, "Single sign-on is required for staff and users, so a password would never be used"
	}
	return true, ""
}

// NoneAvailable says whether the No password mode can be offered, and why not.
// An account without a password signs in only through single sign-on.
func NoneAvailable(ssoAvailable bool) (bool, string) {
	if !ssoAvailable {
		return false, "No single sign-on is set up, so an account without a password could never sign in"
	}
	return true, ""
}

// Accounts creates one account for an import row. *user.Service satisfies it.
type Accounts interface {
	CreateImported(ctx context.Context, in user.ImportInput, actorID, importID uuid.UUID) (user.User, user.ImportOutcome, error)
}

var _ Accounts = (*user.Service)(nil)

// Deps is what a Service needs. The three funcs read the instance's settings
// at the moment a chunk runs.
type Deps struct {
	Accounts Accounts
	Audit    audit.Store
	Log      *slog.Logger
	// EmailOn reports whether email is on (notify needs it).
	EmailOn func(ctx context.Context) (bool, error)
	// SAMLRequired reports the "Require SAML" setting.
	SAMLRequired func(ctx context.Context) (bool, error)
	// SSOAvailable reports whether a single sign-on provider is reachable now.
	SSOAvailable func(ctx context.Context) (bool, error)
}

// Service runs a chunk of an import.
type Service struct{ d Deps }

// NewService returns a Service over d.
func NewService(d Deps) *Service { return &Service{d: d} }

// Submitted is one row as the browser sends it back. Role is "user", "staff",
// or empty for the default; the rules are applied again here, so the answer is
// the same as the preview's.
type Submitted struct {
	Line        int
	Email       string
	DisplayName string
	Role        string
}

// ChunkInput is one confirm call.
type ChunkInput struct {
	ImportID       uuid.UUID
	ActorID        uuid.UUID
	Mode           user.PasswordMode
	Notify         bool
	DefaultRole    user.Role
	AllowedDomains []string
	Rows           []Submitted
}

// ChunkRow is what happened to one row.
type ChunkRow struct {
	Line        int
	Email       string
	DisplayName string
	Role        user.Role
	Result      Result // ResultCreated, ResultExists or ResultError
	Reason      ReasonCode
	Message     string
	UserID      uuid.UUID // set when the row created an account
	Released    bool      // the account took over a deleted account's address
}

// Counts sums a chunk. ByRole counts the created rows.
type Counts struct {
	Created  int
	Exists   int
	Errors   int
	Released int
	ByRole   map[user.Role]int
}

// ChunkResult is the outcome of a chunk, one ChunkRow per input row that ran.
type ChunkResult struct {
	Rows   []ChunkRow
	Counts Counts
}

// Chunk validates and creates one chunk of an import. Each row is its own
// transaction in the accounts store. A row that is refused, exists or fails
// does not stop the chunk. A cancelled context stops it between rows; the row
// in flight finishes, and the result says how far it got. One summary entry is
// written per chunk, best effort.
func (s *Service) Chunk(ctx context.Context, in ChunkInput) (ChunkResult, error) {
	res := ChunkResult{Counts: Counts{ByRole: map[user.Role]int{}}}
	if n := len(in.Rows); n < 1 || n > MaxChunkRows {
		return res, ErrChunkSize
	}
	if in.DefaultRole != user.RoleUser && in.DefaultRole != user.RoleStaff {
		return res, ErrBadDefaultRole
	}
	if err := s.checkMode(ctx, in.Mode); err != nil {
		return res, err
	}
	if in.Notify {
		on, err := s.d.EmailOn(ctx)
		if err != nil {
			return res, fmt.Errorf("reading the email setting: %w", err)
		}
		if !on {
			return res, ErrEmailDisabled
		}
	}
	var stop error
	for _, sub := range in.Rows {
		if err := ctx.Err(); err != nil {
			stop = fmt.Errorf("stopped after %d rows: %w", len(res.Rows), err)
			break
		}
		res.Rows = append(res.Rows, s.row(ctx, in, sub, &res.Counts))
	}
	s.summary(ctx, in, res)
	return res, stop
}

func (s *Service) checkMode(ctx context.Context, mode user.PasswordMode) error {
	switch mode {
	case user.PasswordGenerated:
		saml, err := s.d.SAMLRequired(ctx)
		if err != nil {
			return fmt.Errorf("reading the SAML setting: %w", err)
		}
		if ok, why := GenerateAvailable(saml); !ok {
			return fmt.Errorf("%w: %s", ErrModeUnavailable, why)
		}
	case user.PasswordNone:
		sso, err := s.d.SSOAvailable(ctx)
		if err != nil {
			return fmt.Errorf("reading the single sign-on setting: %w", err)
		}
		if ok, why := NoneAvailable(sso); !ok {
			return fmt.Errorf("%w: %s", ErrModeUnavailable, why)
		}
	default:
		return user.ErrImportPasswordMode
	}
	return nil
}

// row validates one submitted row and creates it. The row's values go into the
// result and nowhere else: a failure is logged with its line number only, as
// the store's error text can carry the address.
func (s *Service) row(ctx context.Context, in ChunkInput, sub Submitted, c *Counts) ChunkRow {
	v := ValidateRow(sub.Email, sub.DisplayName, sub.Role, in.DefaultRole, in.AllowedDomains)
	r := ChunkRow{Line: sub.Line, Email: v.Email, DisplayName: v.DisplayName, Role: v.Role}
	if v.Result != ResultCreated {
		r.Result, r.Reason, r.Message = ResultError, v.Code, v.Reason
		c.Errors++
		return r
	}
	u, outcome, err := s.d.Accounts.CreateImported(context.WithoutCancel(ctx), user.ImportInput{
		Email: v.Email, DisplayName: v.DisplayName, Role: v.Role, Mode: in.Mode,
	}, in.ActorID, in.ImportID)
	if err != nil {
		s.d.Log.ErrorContext(ctx, "creating an imported account failed", "import_id", in.ImportID, "line", sub.Line)
		r.Result, r.Reason, r.Message = ResultError, ReasonFailed, "could not be created; try again"
		c.Errors++
		return r
	}
	if outcome == user.ImportExists {
		r.Result = ResultExists
		c.Exists++
		return r
	}
	r.Result, r.UserID, r.Released = ResultCreated, u.ID, outcome == user.ImportReleased
	c.Created++
	c.ByRole[v.Role]++
	if r.Released {
		c.Released++
	}
	return r
}

// summary writes the users_imported entry for a chunk: counts, counts by role,
// and the ids of the accounts created. No address, name or password.
func (s *Service) summary(ctx context.Context, in ChunkInput, res ChunkResult) {
	ids := []string{}
	for _, r := range res.Rows {
		if r.Result == ResultCreated {
			ids = append(ids, r.UserID.String())
		}
	}
	actor := in.ActorID
	c := res.Counts
	err := s.d.Audit.Create(context.WithoutCancel(ctx), audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "user_import", EntityID: in.ImportID,
		Action: "users_imported", CreatedAt: time.Now(),
		After: map[string]any{
			"rows":          len(res.Rows),
			"created":       c.Created,
			"exists":        c.Exists,
			"error":         c.Errors,
			"released":      c.Released,
			"by_role":       map[string]int{string(user.RoleUser): c.ByRole[user.RoleUser], string(user.RoleStaff): c.ByRole[user.RoleStaff]},
			"user_ids":      ids,
			"password_mode": string(in.Mode),
			"notify":        in.Notify,
		},
	})
	if err != nil {
		s.d.Log.ErrorContext(ctx, "writing import summary failed", "import_id", in.ImportID, "error", err)
	}
}
