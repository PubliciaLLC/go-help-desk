package userimport

import (
	"context"
	"fmt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// ModeStatus says whether a password mode can be offered, and why not.
type ModeStatus struct {
	Available bool
	Why       string
}

// Options is what the import screen can offer on this instance now.
type Options struct {
	Choose       ModeStatus
	None         ModeStatus
	Generate     ModeStatus
	EmailEnabled bool
}

// Options reads the settings a confirm will ask about again. A setting that
// cannot be read is an error: it is never answered as "available".
func (s *Service) Options(ctx context.Context) (Options, error) {
	var o Options
	saml, err := s.d.SAMLRequired(ctx)
	if err != nil {
		return o, fmt.Errorf("reading the SAML setting: %w", err)
	}
	sso, err := s.d.SSOAvailable(ctx)
	if err != nil {
		return o, fmt.Errorf("reading the single sign-on setting: %w", err)
	}
	if o.EmailEnabled, err = s.d.EmailOn(ctx); err != nil {
		return o, fmt.Errorf("reading the email setting: %w", err)
	}
	o.Choose.Available, o.Choose.Why = ChooseAvailable(saml)
	o.None.Available, o.None.Why = NoneAvailable(sso)
	o.Generate.Available, o.Generate.Why = GenerateAvailable(saml, o.EmailEnabled)
	return o, nil
}

// PreviewRow is a parsed row with what confirm would do to it: ResultCreated,
// ResultExists or ResultError.
type PreviewRow struct {
	Row
	// ReplacesDeleted marks a row whose address a deleted account gives up.
	ReplacesDeleted bool
}

// Preview is the answer for a whole file. ByRole counts the rows that would be
// created.
type Preview struct {
	Rows   []PreviewRow
	Counts Counts
}

// Preview looks up every address that parsed cleanly, in one query. It writes
// nothing and is advisory: Confirm asks again.
//
// A lookup that fails refuses the whole preview. The returned error names the
// SQLSTATE only, and does not wrap the store's error, whose text can quote an
// address; it is safe to log.
func (s *Service) Preview(ctx context.Context, p Parsed) (Preview, error) {
	var emails []string
	for _, row := range p.Rows {
		if row.Result == ResultCreated {
			emails = append(emails, row.Email)
		}
	}
	var holders map[string]user.Holder
	if len(emails) > 0 {
		var err error
		if holders, err = s.d.Accounts.ImportHolders(ctx, emails); err != nil {
			return Preview{}, storeError("looking up the file's addresses", err)
		}
	}
	out := Preview{Rows: make([]PreviewRow, 0, len(p.Rows)), Counts: Counts{ByRole: map[user.Role]int{}}}
	for _, row := range p.Rows {
		pr := PreviewRow{Row: row}
		if row.Result == ResultCreated {
			switch holders[row.Email] {
			case user.HolderLive:
				pr.Result, pr.Reason = ResultExists, "an account with this address already exists"
			case user.HolderDeleted:
				pr.ReplacesDeleted = true
			}
		}
		switch pr.Result {
		case ResultCreated:
			out.Counts.Created++
			out.Counts.ByRole[pr.Role]++
		case ResultExists:
			out.Counts.Exists++
		default:
			out.Counts.Errors++
		}
		out.Rows = append(out.Rows, pr)
	}
	return out, nil
}
