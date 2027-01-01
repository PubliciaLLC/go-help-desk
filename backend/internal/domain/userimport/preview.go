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
	Generate     ModeStatus
	None         ModeStatus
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
	o.Generate.Available, o.Generate.Why = GenerateAvailable(saml)
	o.None.Available, o.None.Why = NoneAvailable(sso)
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

// Preview looks up every row that parsed cleanly. It writes nothing and is
// advisory: Chunk applies the rules again.
//
// A lookup that fails refuses the whole preview. The returned error names the
// line and the SQLSTATE only, and does not wrap the store's error, whose text
// quotes the address; it is safe to log.
func (s *Service) Preview(ctx context.Context, p Parsed) (Preview, error) {
	out := Preview{Rows: make([]PreviewRow, 0, len(p.Rows)), Counts: Counts{ByRole: map[user.Role]int{}}}
	for _, row := range p.Rows {
		pr := PreviewRow{Row: row}
		if row.Result == ResultCreated {
			holder, err := s.d.Accounts.ImportClassify(ctx, row.Email)
			if err != nil {
				return Preview{}, fmt.Errorf("looking up line %d: SQLSTATE %s", row.Line, sqlState(err))
			}
			switch holder {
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
