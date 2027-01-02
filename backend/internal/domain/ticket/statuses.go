package ticket

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// ListStatuses returns all configured statuses.
func (s *Service) ListStatuses(ctx context.Context) ([]Status, error) {
	return s.statuses.ListStatuses(ctx)
}

// checkStatusSortOrder refuses a sort order the int32 column cannot hold, so it
// is a 400 rather than a silent wraparound (#581).
func checkStatusSortOrder(n int) error {
	if n < math.MinInt32 || n > math.MaxInt32 {
		return fmt.Errorf("sort_order: must be between %d and %d: %w", math.MinInt32, math.MaxInt32, ErrValidation)
	}
	return nil
}

// checkStatusText refuses a NUL in a status's name or colour: Postgres cannot
// store the character.
func checkStatusText(st Status) error {
	if err := CheckFreeText("name", st.Name); err != nil {
		return err
	}
	return CheckFreeText("color", st.Color)
}

var statusColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// checkStatusColor takes a hex colour, #rgb or #rrggbb, or none.
func checkStatusColor(c string) error {
	if c != "" && !statusColor.MatchString(c) {
		return fmt.Errorf("%w: color must be a hex color such as #3b82f6", ErrValidation)
	}
	return nil
}

// AddStatus creates a new custom status entry. The name is checked for
// emptiness here (NOT NULL alone doesn't reject "") and for uniqueness at the
// store, which maps the statuses_name_key violation to ErrStatusNameTaken
// (#278) rather than letting the raw pgconn error reach handleError
// unrecognized.
//
// Returns the saved Status — with Name trimmed and Active set — rather than
// leaving the caller's own pre-call copy to be echoed back. handleCreateStatus
// used to serialize its own copy, whose Name was never trimmed: a name with
// trailing whitespace came back untrimmed in the 201 body while the stored
// (and trimmed) row disagreed with it (#285). Mirrors
// category.Service.CreateCategory, which returns the saved Category for the
// same reason.
func (s *Service) AddStatus(ctx context.Context, st Status) (Status, error) {
	st.Name = strings.TrimSpace(st.Name)
	if st.Name == "" {
		return Status{}, ErrInvalidStatusName
	}
	if err := checkStatusText(st); err != nil {
		return Status{}, err
	}
	if err := checkStatusColor(st.Color); err != nil {
		return Status{}, err
	}
	if err := checkStatusSortOrder(st.SortOrder); err != nil {
		return Status{}, err
	}
	st.Active = true
	if err := s.statuses.CreateStatus(ctx, st); err != nil {
		return Status{}, err
	}
	return st, nil
}

// SaveStatus persists changes to an existing status record. Renaming a
// system status is refused here, and only here (#269 removed the HTTP
// handler's own inline rename check, so handleUpdateStatus now relies
// entirely on this refusal): system statuses are found by name at startup
// (LoadSystemStatuses) and compared by name in lifecycle rules, so a rename
// that reached the store would reintroduce the restart-crash hazard #263
// closed. Mirrors RemoveStatus's own system-status refusal below. The
// refusal wraps ErrSystemStatusImmutable (#269) so handleError can map it to
// a clean 403 rather than a bare 500 for any caller, HTTP or otherwise, that
// reaches this method.
//
// Returns the saved Status — with Name trimmed — rather than leaving the
// caller's own pre-call copy to be echoed back. handleUpdateStatus used to
// serialize its own copy, whose Name was never trimmed, the same #285
// mismatch AddStatus had. Mirrors AddStatus's own return above.
func (s *Service) SaveStatus(ctx context.Context, st Status) (Status, error) {
	st.Name = strings.TrimSpace(st.Name)
	if st.Name == "" {
		return Status{}, ErrInvalidStatusName
	}
	if err := checkStatusText(st); err != nil {
		return Status{}, err
	}
	if err := checkStatusSortOrder(st.SortOrder); err != nil {
		return Status{}, err
	}
	current, err := s.getStatusByID(ctx, st.ID)
	if err != nil {
		return Status{}, err
	}
	if current.Kind == StatusKindSystem && st.Name != current.Name {
		return Status{}, fmt.Errorf("system status %q cannot be renamed: %w", current.Name, ErrSystemStatusImmutable)
	}
	// Only a new colour: a value saved before the rule must not block a rename.
	if st.Color != current.Color {
		if err := checkStatusColor(st.Color); err != nil {
			return Status{}, err
		}
	}
	if err := s.statuses.UpdateStatus(ctx, st); err != nil {
		return Status{}, err
	}
	return st, nil
}

// RemoveStatus hard-deletes a custom status. Blocked if the status is a
// system status or if any tickets currently have this status. The
// system-status refusal wraps ErrSystemStatusImmutable (#269) for the same
// reason SaveStatus's does: a bare fmt.Errorf here maps to a bare 500 for
// any caller, and DELETE on a system status is reachable via the HTTP
// handler with no inline guard of its own. The two in-use refusals below
// wrap ErrStatusInUse for the same reason (#275): both were still bare
// fmt.Errorf as of review round 4, so the "deactivate it instead" guidance
// they carry never reached the caller — handleError had no case for either
// and both fell through to a 500. The counts and the final DeleteStatus below
// are separate statements, so a ticket can be PATCHed into this status (or
// transitioned through it) between the counts and the delete; that race is
// backstopped at the store layer (ticketstore.Store.DeleteStatus), which maps
// the resulting foreign-key violation to this same ErrStatusInUse rather than
// letting it surface as a 500 — the identical shape slastore.DeletePolicy
// established for the same count-then-delete race (#261), added here for
// #279.
func (s *Service) RemoveStatus(ctx context.Context, id uuid.UUID) error {
	st, err := s.getStatusByID(ctx, id)
	if err != nil {
		return err
	}
	if st.Kind != StatusKindCustom {
		return fmt.Errorf("system status %q cannot be deleted: %w", st.Name, ErrSystemStatusImmutable)
	}
	count, err := s.statuses.CountByStatus(ctx, id)
	if err != nil {
		return fmt.Errorf("counting tickets for status: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("status %q has %d ticket(s); deactivate it instead of deleting: %w", st.Name, count, ErrStatusInUse)
	}
	// Zero current tickets is not enough: ticket_status_history references
	// statuses with no ON DELETE action, so any past transition through this
	// status makes the DELETE fail on a foreign key. That surfaced as a raw
	// 500 and contradicted the "deactivate instead" guidance above, which
	// implies a zero-count status is deletable.
	histCount, err := s.statuses.CountStatusHistoryByStatus(ctx, id)
	if err != nil {
		return fmt.Errorf("counting status history: %w", err)
	}
	if histCount > 0 {
		return fmt.Errorf("status %q appears in %d past ticket transition(s) and cannot be deleted; deactivate it instead: %w", st.Name, histCount, ErrStatusInUse)
	}
	return s.statuses.DeleteStatus(ctx, id)
}

// getStatusByID fetches a status; returns a descriptive error on miss. The
// miss wraps ErrStatusNotFound (#273) so handleError maps it to a 404
// instead of falling through to a 500 for callers that don't do their own
// existence check first — handleDeleteStatus is the one that doesn't.
func (s *Service) getStatusByID(ctx context.Context, id uuid.UUID) (Status, error) {
	statuses, err := s.statuses.ListStatuses(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("listing statuses: %w", err)
	}
	for _, st := range statuses {
		if st.ID == id {
			return st, nil
		}
	}
	return Status{}, fmt.Errorf("status %s not found: %w", id, ErrStatusNotFound)
}
