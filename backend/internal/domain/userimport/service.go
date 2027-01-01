package userimport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// MaxChunkRows is the most rows one confirm call creates. Each Generate row
// costs one bcrypt hash of about 0.2 s on the measured machine, so 25 rows is
// about 5 s of work, well inside the server's 30 s write timeout (the timeout
// does not cancel the request's context, so the budget below is what stops a
// slow chunk).
const MaxChunkRows = 25

// DefaultBudget is the time a chunk may spend before it stops between rows
// (Deps.Budget when that is zero).
const DefaultBudget = 15 * time.Second

// DefaultOpTimeout bounds one create, one summary write and one settings read
// (Deps.OpTimeout when that is zero). Creates and the summary are detached from
// the request, so without it one waiting on a lock would never end, and neither
// would the caller's turn to run a chunk.
const DefaultOpTimeout = 5 * time.Second

// ResultExists is a row whose address a live account already holds. Only the
// store can say so, so Parse never sets it; Chunk does.
const ResultExists Result = "exists"

// ReasonFailed is a row the store could not create. The reason is deliberately
// vague: the cause is logged by its SQLSTATE and line number only.
const ReasonFailed ReasonCode = "failed"

var (
	// ErrChunkSize is a confirm call with no rows or more than MaxChunkRows.
	ErrChunkSize = fmt.Errorf("a chunk holds 1 to %d rows", MaxChunkRows)
	// ErrMissingID is a chunk without its administrator or its import id. Both
	// are written into every entry, so a zero id would be a silent gap.
	ErrMissingID = errors.New("an import needs its administrator and its import id")
	// ErrModeUnavailable is a password mode the instance cannot use. Its message
	// says why, and nothing is written.
	ErrModeUnavailable = errors.New("password mode unavailable")
	// ErrEmailDisabled is notify requested while email is off. Nothing is written.
	ErrEmailDisabled = errors.New("email is off")
	// ErrTimeBudget is a chunk that stopped because its time budget was spent.
	// It is not a failure of the chunk: the rows that ran are in the result and
	// the rest were not attempted.
	ErrTimeBudget = errors.New("the time budget for this chunk is spent; send the rest again")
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

// Accounts looks an address up and creates one account for an import row.
// *user.Service satisfies it.
type Accounts interface {
	ImportClassify(ctx context.Context, email string) (user.Holder, error)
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
	// Budget is how long a chunk may run before it stops between rows; zero is
	// DefaultBudget.
	Budget time.Duration
	// OpTimeout is DefaultOpTimeout when zero.
	OpTimeout time.Duration
	// Now is the clock the budget reads; nil is time.Now. Tests inject one.
	Now func() time.Time
}

// Service runs a chunk of an import.
type Service struct{ d Deps }

// NewService returns a Service over d, with the defaults filled in.
func NewService(d Deps) *Service {
	if d.Budget == 0 {
		d.Budget = DefaultBudget
	}
	if d.OpTimeout == 0 {
		d.OpTimeout = DefaultOpTimeout
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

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
	// Released is set on a created row whose account took over a deleted
	// account's address. The row is still Created: released is a flag, not an
	// outcome of its own.
	Released bool
}

// Counts sums a chunk. ByRole counts the created rows; Released counts the
// created rows that were released (they are also in Created).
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
// does not stop the chunk.
//
// A chunk stops early in two cases, and in both the result holds the rows that
// ran, one ChunkRow each, and the rows after them were not attempted (match
// them by Line):
//   - a cancelled context, which the caller returns as its own error;
//   - the time budget, which returns ErrTimeBudget. This is not a failure: the
//     HTTP layer must answer 200 with the partial rows, and the browser sends
//     the rest again. The accounts already created come back as exists.
//
// One summary entry is written per chunk, best effort, whatever the outcome.
func (s *Service) Chunk(ctx context.Context, in ChunkInput) (ChunkResult, error) {
	res := ChunkResult{Counts: Counts{ByRole: map[user.Role]int{}}}
	if n := len(in.Rows); n < 1 || n > MaxChunkRows {
		return res, ErrChunkSize
	}
	if in.ActorID == uuid.Nil || in.ImportID == uuid.Nil {
		return res, ErrMissingID
	}
	if in.DefaultRole != user.RoleUser && in.DefaultRole != user.RoleStaff {
		return res, ErrBadDefaultRole
	}
	if err := s.check(ctx, in); err != nil {
		return res, err
	}
	start := s.d.Now()
	var stop error
	for _, sub := range in.Rows {
		if err := ctx.Err(); err != nil {
			stop = fmt.Errorf("stopped after %d rows: %w", len(res.Rows), err)
			break
		}
		if s.d.Now().Sub(start) > s.d.Budget {
			stop = fmt.Errorf("%w (after %d rows)", ErrTimeBudget, len(res.Rows))
			break
		}
		res.Rows = append(res.Rows, s.row(ctx, in, sub, &res.Counts))
	}
	s.summary(ctx, in, res)
	return res, stop
}

// check asks the instance's settings whether the chunk may run at all.
func (s *Service) check(ctx context.Context, in ChunkInput) error {
	ctx, cancel := context.WithTimeout(ctx, s.d.OpTimeout)
	defer cancel()
	if err := s.checkMode(ctx, in.Mode); err != nil {
		return err
	}
	if !in.Notify {
		return nil
	}
	on, err := s.d.EmailOn(ctx)
	if err != nil {
		return fmt.Errorf("reading the email setting: %w", err)
	}
	if !on {
		return ErrEmailDisabled
	}
	return nil
}

// detached is a write's context: the caller hanging up does not stop it, and
// OpTimeout does.
func (s *Service) detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), s.d.OpTimeout)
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
// result and nowhere else. A failure is logged with its line number and the
// SQLSTATE of the store error, never its text: a driver's message can quote the
// row it failed on.
func (s *Service) row(ctx context.Context, in ChunkInput, sub Submitted, c *Counts) ChunkRow {
	v := ValidateRow(sub.Email, sub.DisplayName, sub.Role, in.DefaultRole, in.AllowedDomains)
	r := ChunkRow{Line: sub.Line, Email: v.Email, DisplayName: v.DisplayName, Role: v.Role}
	if v.Result != ResultCreated {
		r.Result, r.Reason, r.Message = ResultError, v.Code, v.Reason
		c.Errors++
		return r
	}
	createCtx, cancel := s.detached(ctx)
	defer cancel()
	u, outcome, err := s.d.Accounts.CreateImported(createCtx, user.ImportInput{
		Email: v.Email, DisplayName: v.DisplayName, Role: v.Role, Mode: in.Mode, Notify: in.Notify,
	}, in.ActorID, in.ImportID)
	if err != nil {
		s.d.Log.ErrorContext(ctx, "creating an imported account failed",
			"import_id", in.ImportID, "line", sub.Line, "sqlstate", sqlState(err))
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

// sqlStater is what a store error from a driver offers: its SQLSTATE class.
type sqlStater interface{ SQLState() string }

// sqlState is the SQLSTATE of err, or "" when it has none. It is the only part
// of a store error that is logged.
func sqlState(err error) string {
	var s sqlStater
	if errors.As(err, &s) {
		return s.SQLState()
	}
	return ""
}

// credentialMode names a password mode for the audit view: "generated" or
// "none". The mode's own name, generate, is hidden by the view as a password.
func credentialMode(mode user.PasswordMode) string {
	if mode == user.PasswordGenerated {
		return "generated"
	}
	return string(mode)
}

// summary writes the users_imported entry for a chunk. Its values are counts,
// flags, a mode name and the ids of the accounts created: no address, name or
// password. notify says whether mail was queued for them.
func (s *Service) summary(ctx context.Context, in ChunkInput, res ChunkResult) {
	ids := []string{}
	for _, r := range res.Rows {
		if r.Result == ResultCreated {
			ids = append(ids, r.UserID.String())
		}
	}
	actor := in.ActorID
	c := res.Counts
	writeCtx, cancel := s.detached(ctx)
	defer cancel()
	err := s.d.Audit.Create(writeCtx, audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "user_import", EntityID: in.ImportID,
		Action: "users_imported", CreatedAt: s.d.Now(),
		After: map[string]any{
			"import_rows":       len(res.Rows),
			"import_created":    c.Created,
			"import_exists":     c.Exists,
			"import_errors":     c.Errors,
			"import_released":   c.Released,
			"import_role_user":  c.ByRole[user.RoleUser],
			"import_role_staff": c.ByRole[user.RoleStaff],
			"import_user_ids":   strings.Join(ids, ","),
			"credential_mode":   credentialMode(in.Mode),
			"notify":            in.Notify,
			// Also the entry's own id; written here so that a search for the
			// import finds the summary beside its user_created entries.
			"import_id": in.ImportID.String(),
		},
	})
	if err != nil {
		s.d.Log.ErrorContext(ctx, "writing import summary failed",
			"import_id", in.ImportID, "sqlstate", sqlState(err))
	}
}
