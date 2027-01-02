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

// ResultExists is a row whose address a live account already holds. Only the
// store can say so, so Parse never sets it; Preview and Confirm do.
const ResultExists Result = "exists"

// ReasonRejected is a row the database refused on its own. The reason is
// deliberately vague: the cause is logged by its SQLSTATE, constraint and line
// number only.
const ReasonRejected ReasonCode = "rejected"

var (
	// ErrMissingActor is a confirm without its administrator, which is written
	// into every entry, so a zero id would be a silent gap.
	ErrMissingActor = errors.New("an import needs its administrator")
	// ErrModeUnavailable is a password mode the instance cannot use. Its message
	// says why, and nothing is written.
	ErrModeUnavailable = errors.New("password mode unavailable")
	// ErrEmailDisabled is notify requested while email is off. Nothing is written.
	ErrEmailDisabled = errors.New("email is off")
)

// ChooseAvailable says whether the Choose password mode can be offered, and why
// not. Required SAML leaves a password for nobody who can be imported (an import
// never creates an administrator), so it is refused.
func ChooseAvailable(samlRequired bool) (bool, string) {
	if samlRequired {
		return false, "Single sign-on is required for staff and users, so a password would never be used"
	}
	return true, ""
}

// GenerateAvailable says whether the Generate password mode can be offered, and
// why not: its password is no use under required SAML, and reaches the person
// only by mail.
func GenerateAvailable(samlRequired, emailOn bool) (bool, string) {
	if ok, why := ChooseAvailable(samlRequired); !ok {
		return false, why
	}
	if !emailOn {
		return false, "Email is off, so a generated password could not be sent"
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

// Accounts looks the file's addresses up and creates its accounts.
// *user.Service satisfies it.
type Accounts interface {
	ImportHolders(ctx context.Context, emails []string) (map[string]user.Holder, error)
	Import(ctx context.Context, b user.ImportBatch) ([]user.Imported, error)
}

var _ Accounts = (*user.Service)(nil)

// Deps is what a Service needs. The three funcs read the instance's settings
// at the moment a call runs.
type Deps struct {
	Accounts Accounts
	Log      *slog.Logger
	// EmailOn reports whether email is on (notify needs it).
	EmailOn func(ctx context.Context) (bool, error)
	// SAMLRequired reports the "Require SAML" setting.
	SAMLRequired func(ctx context.Context) (bool, error)
	// SSOAvailable reports whether a single sign-on provider is reachable now.
	SSOAvailable func(ctx context.Context) (bool, error)
}

// Service previews and runs an import.
type Service struct{ d Deps }

// NewService returns a Service over d.
func NewService(d Deps) *Service { return &Service{d: d} }

// Input is one confirm call.
type Input struct {
	ActorID uuid.UUID
	Mode    user.PasswordMode
	Notify  bool
	// File is the parsed file, with the default role and the allowed domains
	// already applied.
	File Parsed
}

// RowResult is what happened to one row of the file.
type RowResult struct {
	Line    int
	Result  Result // ResultCreated, ResultExists or ResultError
	Reason  ReasonCode
	Message string
	UserID  uuid.UUID // set when the row created an account
	// Released is set on a created row whose account took over a deleted
	// account's address. The row is still Created: released is a flag, not an
	// outcome of its own.
	Released bool
}

// Counts sums a file. ByRole counts the created rows; Released counts the
// created rows that were released (they are also in Created).
type Counts struct {
	Created  int
	Exists   int
	Errors   int
	Released int
	ByRole   map[user.Role]int
}

// Outcome of a confirm: one row for each row of the file, in file order.
type Outcome struct {
	Rows   []RowResult
	Counts Counts
}

// Confirm creates the accounts of a file in one transaction. Rows the parser
// refused are reported as they are, a row whose address a live account holds is
// exists, and a row the database refuses is rejected; none of those stops the
// others. Anything else that fails (the database, the mail queue, the audit
// trail, the caller hanging up) creates nothing and is returned.
//
// The error names a SQLSTATE and never quotes the store's text, so it is safe to
// log.
func (s *Service) Confirm(ctx context.Context, in Input) (Outcome, error) {
	if in.ActorID == uuid.Nil {
		return Outcome{}, ErrMissingActor
	}
	if in.Mode == user.PasswordGenerate {
		in.Notify = true // see user.Service.Import; the summary says what was done
	}
	if err := s.check(ctx, in); err != nil {
		return Outcome{}, err
	}
	batch := user.ImportBatch{ActorID: in.ActorID, ImportID: uuid.New(), Mode: in.Mode, Notify: in.Notify}
	for _, r := range in.File.Rows {
		if r.Result == ResultCreated {
			batch.Rows = append(batch.Rows, user.ImportRow{Email: r.Email, DisplayName: r.DisplayName, Role: r.Role})
		}
	}
	// The summary is written by the import's own transaction, from what that
	// transaction did.
	batch.Summary = func(done []user.Imported) audit.Entry {
		return summaryEntry(in, batch.ImportID, outcome(in.File, done))
	}
	done, err := s.d.Accounts.Import(ctx, batch)
	if err != nil {
		return Outcome{}, storeError("importing the file", err)
	}
	out := outcome(in.File, done)
	// done is parallel to batch.Rows, which is the good rows in file order.
	next := 0
	for _, r := range in.File.Rows {
		if r.Result != ResultCreated {
			continue
		}
		if d := done[next]; d.Outcome == user.ImportRejected {
			s.d.Log.ErrorContext(ctx, "the database refused an imported row",
				"import_id", batch.ImportID, "line", r.Line, "sqlstate", d.SQLState, "constraint", d.Constraint)
		}
		next++
	}
	return out, nil
}

// outcome matches the store's answers, one for each good row, to the file.
func outcome(file Parsed, done []user.Imported) Outcome {
	out := Outcome{Rows: make([]RowResult, len(file.Rows)), Counts: Counts{ByRole: map[user.Role]int{}}}
	c := &out.Counts
	next := 0
	for i, row := range file.Rows {
		r := RowResult{Line: row.Line, Result: row.Result, Reason: row.Code, Message: row.Reason}
		if row.Result == ResultCreated {
			d := done[next]
			next++
			switch d.Outcome {
			case user.ImportCreated, user.ImportReleased:
				r.UserID, r.Released = d.UserID, d.Outcome == user.ImportReleased
			case user.ImportExists:
				r.Result = ResultExists
			default:
				r.Result, r.Reason, r.Message = ResultError, ReasonRejected, "the database refused this row"
			}
		}
		switch r.Result {
		case ResultCreated:
			c.Created++
			c.ByRole[row.Role]++
			if r.Released {
				c.Released++
			}
		case ResultExists:
			c.Exists++
		default:
			c.Errors++
		}
		out.Rows[i] = r
	}
	return out
}

// check asks the instance's settings whether the import may run at all.
func (s *Service) check(ctx context.Context, in Input) error {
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

func (s *Service) checkMode(ctx context.Context, mode user.PasswordMode) error {
	switch mode {
	case user.PasswordChoose:
		saml, err := s.d.SAMLRequired(ctx)
		if err != nil {
			return fmt.Errorf("reading the SAML setting: %w", err)
		}
		if ok, why := ChooseAvailable(saml); !ok {
			return fmt.Errorf("%w: %s", ErrModeUnavailable, why)
		}
	case user.PasswordGenerate:
		saml, err := s.d.SAMLRequired(ctx)
		if err != nil {
			return fmt.Errorf("reading the SAML setting: %w", err)
		}
		on, err := s.d.EmailOn(ctx)
		if err != nil {
			return fmt.Errorf("reading the email setting: %w", err)
		}
		if ok, why := GenerateAvailable(saml, on); !ok {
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

// sqlStater is what a store error from a driver offers: its SQLSTATE class.
type sqlStater interface{ SQLState() string }

// sqlState is the SQLSTATE of err, or "" when it has none.
func sqlState(err error) string {
	var s sqlStater
	if errors.As(err, &s) {
		return s.SQLState()
	}
	return ""
}

// storeError is a store failure as it may be logged: a driver's message can
// quote the row it failed on, so one with a SQLSTATE is reduced to that. One
// without (a cancelled context, a lost connection) is wrapped.
func storeError(doing string, err error) error {
	if state := sqlState(err); state != "" {
		return fmt.Errorf("%s: SQLSTATE %s", doing, state)
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// summaryEntry is the users_imported entry for a file. Its values are counts, a flag
// and a mode name: no address, name or password. The accounts themselves are
// found by import_id, which each user_created entry carries. notify says whether
// mail was queued for them.
func summaryEntry(in Input, importID uuid.UUID, out Outcome) audit.Entry {
	actor := in.ActorID
	c := out.Counts
	return audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "user_import", EntityID: importID,
		Action: "users_imported", CreatedAt: time.Now(),
		After: map[string]any{
			"import_rows":       len(out.Rows),
			"import_created":    c.Created,
			"import_exists":     c.Exists,
			"import_errors":     c.Errors,
			"import_released":   c.Released,
			"import_role_user":  c.ByRole[user.RoleUser],
			"import_role_staff": c.ByRole[user.RoleStaff],
			"credential_mode":   string(in.Mode),
			"notify":            in.Notify,
			// Also the entry's own id; written here so that a search for the
			// import finds the summary beside its user_created entries.
			"import_id": importID.String(),
		},
	}
}
