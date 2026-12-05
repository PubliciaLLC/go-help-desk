package ticket

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// StatusesWithCounts is every status, each with the number of tickets the
// caller is counted for (GET /statuses, MCP list_statuses):
//
//   - an administrator: every ticket (this also drives the admin statuses page's
//     hard-delete check);
//   - staff: the tickets assigned to them or to a group they belong to. That can
//     be fewer than they may SEE under scope enforcement, and it is the rule,
//     not a gap (a test pins it: "19 versus 20" in the audit);
//   - a requester: the tickets they reported;
//   - anybody else (a guest, a viewer nobody built): refused. A caller with no
//     account used to be counted every ticket.
//
// One grouped statement for the counts, however many statuses there are. A
// count that fails fails the call: it used to leave 0 in place, which the admin
// page reads as "no tickets, safe to hard-delete".
//
// Named so to avoid sla.Service.StatusesFor.
func (s *Service) StatusesWithCounts(ctx context.Context, v viewer.Viewer) ([]Status, error) {
	if err := capability.Require(v, capability.StatusesCounts); err != nil {
		return nil, err
	}
	var (
		counts map[uuid.UUID]int64
		err    error
	)
	switch v.Kind {
	case viewer.Admin:
		counts, err = s.statuses.CountPerStatus(ctx)
	case viewer.Staff:
		counts, err = s.statuses.CountPerStatusForAssignee(ctx, v.UserID)
	case viewer.Requester:
		counts, err = s.statuses.CountPerStatusForReporter(ctx, v.UserID)
	default:
		// The table refuses every other kind above; a kind it learns to admit
		// must be given a rule here, not counted as somebody else.
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, fmt.Errorf("counting tickets per status: %w", err)
	}
	statuses, err := s.statuses.ListStatuses(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing statuses: %w", err)
	}
	for i := range statuses {
		statuses[i].TicketCount = counts[statuses[i].ID]
	}
	return statuses, nil
}
