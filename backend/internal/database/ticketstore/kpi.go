package ticketstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/report"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The KPI reports' queries (#131, DESIGN.md "KPI reports", SQL). Each runs on a
// *dbgen.Queries it is handed rather than on the store's own, so Store.KPI can
// run them all inside one transaction. What they share is a kpiScope.

// kpiScope is what every KPI query is filled with besides its dates: the zone,
// the visibility parameters exactly as the ticket list fills them, and the
// request's three filters.
type kpiScope struct {
	tz string
	dbgen.KPIOpenByAssigneeParams
}

// kpiScope fills the scope for req. The visibility parameters come from
// filterParams, the list's own, so there is one place that reads a caller's
// groups and what they cover.
func (s *Store) kpiScope(ctx context.Context, req report.Request) (kpiScope, error) {
	p, err := s.filterParams(ctx, ticket.Filter{ActorID: req.ActorID, Visibility: req.Visibility}, req.Now)
	if err != nil {
		return kpiScope{}, fmt.Errorf("filling the report's visibility: %w", err)
	}
	return kpiScope{
		tz: req.Query.TZ,
		KPIOpenByAssigneeParams: dbgen.KPIOpenByAssigneeParams{
			Unrestricted:         p.Unrestricted,
			ReporterOnly:         p.ReporterOnly,
			ExcludeReported:      p.ExcludeReported,
			CopiedTicketIds:      p.CopiedTicketIds, // never nil; the dashboard counts own tickets only
			ActorID:              p.ActorID,
			ScopeGroupIds:        p.ScopeGroupIds,
			ScopeCategoryIds:     p.ScopeCategoryIds,
			ScopeTypeIds:         p.ScopeTypeIds,
			ScopeTypeCategoryIds: p.ScopeTypeCategoryIds,
			CategoryID:           database.NullUUID(req.Query.CategoryID),
			Priorities:           priorityNames(req.Query.Priorities), // never nil: the SQL guard is cardinality()
			AssigneeGroupID:      database.NullUUID(req.Query.GroupID),
		},
	}, nil
}

// in is the scope over the days of p. The conversions below compile only while
// the queries' generated parameter types have the same fields in the same order.
func (sc kpiScope) in(p report.Period) dbgen.KPICreatedByCategoryParams {
	return dbgen.KPICreatedByCategoryParams{
		Tz:                   sc.tz,
		FromDay:              p.From.Time(),
		ToDay:                p.To.Time(),
		Unrestricted:         sc.Unrestricted,
		ReporterOnly:         sc.ReporterOnly,
		ExcludeReported:      sc.ExcludeReported,
		CopiedTicketIds:      sc.CopiedTicketIds,
		ActorID:              sc.ActorID,
		ScopeGroupIds:        sc.ScopeGroupIds,
		ScopeCategoryIds:     sc.ScopeCategoryIds,
		ScopeTypeIds:         sc.ScopeTypeIds,
		ScopeTypeCategoryIds: sc.ScopeTypeCategoryIds,
		CategoryID:           sc.CategoryID,
		Priorities:           sc.Priorities,
		AssigneeGroupID:      sc.AssigneeGroupID,
	}
}

// kpiPeriod is the period measures of p: what was created in it, and what
// finished in it.
func kpiPeriod(ctx context.Context, q *dbgen.Queries, sc kpiScope, p report.Period) (report.PeriodRow, error) {
	r, err := q.KPIPeriod(ctx, dbgen.KPIPeriodParams{
		Tz:                   sc.tz,
		FromDay:              p.From.Time(),
		ToDay:                p.To.Time(),
		Unrestricted:         sc.Unrestricted,
		ReporterOnly:         sc.ReporterOnly,
		ExcludeReported:      sc.ExcludeReported,
		CopiedTicketIds:      sc.CopiedTicketIds,
		ActorID:              sc.ActorID,
		ScopeGroupIds:        sc.ScopeGroupIds,
		ScopeCategoryIds:     sc.ScopeCategoryIds,
		ScopeTypeIds:         sc.ScopeTypeIds,
		ScopeTypeCategoryIds: sc.ScopeTypeCategoryIds,
		CategoryID:           sc.CategoryID,
		Priorities:           sc.Priorities,
		AssigneeGroupID:      sc.AssigneeGroupID,
	})
	if err != nil {
		return report.PeriodRow{}, fmt.Errorf("reading the period measures %s to %s: %w", p.From, p.To, err)
	}
	return report.PeriodRow{
		Created:  r.Created,
		Resolved: r.Resolved,
		// The query cannot say NULL (sqlc has no nullable aggregate), so it
		// says 0 and the count beside each figure says whether it is one.
		ResolveMedianSeconds:       secondsIf(r.Resolved, r.ResolveMedian),
		ResolveP90Seconds:          secondsIf(r.Resolved, r.ResolveP90),
		FirstResponseCount:         r.FirstResponseCount,
		FirstResponseMedianSeconds: secondsIf(r.FirstResponseCount, r.FirstResponseMedian),
		SLATracked:                 r.SlaTracked,
		SLAMet:                     r.SlaMet,
		SLAResponseMet:             r.SlaResponseMet,
		SLAResolutionMet:           r.SlaResolutionMet,
		Reopened:                   r.Reopened,
	}, nil
}

// secondsIf is v, or nil when the population it was taken over is empty.
func secondsIf(count, v int64) *int64 {
	if count == 0 {
		return nil
	}
	return &v
}

// kpiCreatedByCategory is the tickets created in p by category, largest first.
func kpiCreatedByCategory(ctx context.Context, q *dbgen.Queries, sc kpiScope, p report.Period) ([]report.CategoryCount, error) {
	rows, err := q.KPICreatedByCategory(ctx, sc.in(p))
	if err != nil {
		return nil, fmt.Errorf("counting created tickets by category: %w", err)
	}
	out := make([]report.CategoryCount, len(rows))
	for i, r := range rows {
		out[i] = report.CategoryCount{ID: r.CategoryID, Name: r.Name, Count: r.N}
	}
	return out, nil
}

// kpiCreatedByPriority is the tickets created in p by priority. Only the
// priorities that have tickets are rows.
func kpiCreatedByPriority(ctx context.Context, q *dbgen.Queries, sc kpiScope, p report.Period) ([]report.PriorityCount, error) {
	rows, err := q.KPICreatedByPriority(ctx, dbgen.KPICreatedByPriorityParams(sc.in(p)))
	if err != nil {
		return nil, fmt.Errorf("counting created tickets by priority: %w", err)
	}
	out := make([]report.PriorityCount, len(rows))
	for i, r := range rows {
		out[i] = report.PriorityCount{Priority: ticket.Priority(r.Priority), Count: r.N}
	}
	return out, nil
}

// kpiVolume is the tickets created and resolved on each day of p, oldest first,
// zeros included. It is the dashboard's TicketVolumeByDay over p and the
// request's filters.
func kpiVolume(ctx context.Context, q *dbgen.Queries, sc kpiScope, p report.Period) ([]ticket.DayVolume, error) {
	rows, err := q.TicketVolumeByDay(ctx, dbgen.TicketVolumeByDayParams{
		Tz:                   sc.tz,
		FromDay:              p.From.Time(),
		ToDay:                p.To.Time(),
		Unrestricted:         sc.Unrestricted,
		ReporterOnly:         sc.ReporterOnly,
		ExcludeReported:      sc.ExcludeReported,
		CopiedTicketIds:      sc.CopiedTicketIds,
		ActorID:              sc.ActorID,
		ScopeGroupIds:        sc.ScopeGroupIds,
		ScopeCategoryIds:     sc.ScopeCategoryIds,
		ScopeTypeIds:         sc.ScopeTypeIds,
		ScopeTypeCategoryIds: sc.ScopeTypeCategoryIds,
		CategoryID:           sc.CategoryID,
		Priorities:           sc.Priorities,
		AssigneeGroupID:      sc.AssigneeGroupID,
	})
	if err != nil {
		return nil, fmt.Errorf("counting ticket volume by day: %w", err)
	}
	out := make([]ticket.DayVolume, len(rows))
	for i, r := range rows {
		out[i] = ticket.DayVolume{Day: r.Day.Format("2006-01-02"), Created: r.Created, Resolved: r.Resolved}
	}
	return out, nil
}

// kpiOpenByAge is the open tickets now by whole days of age, capped at 31.
func kpiOpenByAge(ctx context.Context, q *dbgen.Queries, sc kpiScope, now time.Time) ([]report.AgeCount, error) {
	rows, err := q.KPIOpenByAge(ctx, dbgen.KPIOpenByAgeParams{
		Now:                  now,
		Unrestricted:         sc.Unrestricted,
		ReporterOnly:         sc.ReporterOnly,
		ExcludeReported:      sc.ExcludeReported,
		CopiedTicketIds:      sc.CopiedTicketIds,
		ActorID:              sc.ActorID,
		ScopeGroupIds:        sc.ScopeGroupIds,
		ScopeCategoryIds:     sc.ScopeCategoryIds,
		ScopeTypeIds:         sc.ScopeTypeIds,
		ScopeTypeCategoryIds: sc.ScopeTypeCategoryIds,
		CategoryID:           sc.CategoryID,
		Priorities:           sc.Priorities,
		AssigneeGroupID:      sc.AssigneeGroupID,
	})
	if err != nil {
		return nil, fmt.Errorf("counting open tickets by age: %w", err)
	}
	out := make([]report.AgeCount, len(rows))
	for i, r := range rows {
		out[i] = report.AgeCount{Days: int(r.AgeDays), Count: r.N}
	}
	return out, nil
}

// kpiOpenByAssignee is the open tickets now by the person holding them. The
// row with no person has a nil ID and Name.
func kpiOpenByAssignee(ctx context.Context, q *dbgen.Queries, sc kpiScope) ([]report.Holder, error) {
	rows, err := q.KPIOpenByAssignee(ctx, sc.KPIOpenByAssigneeParams)
	if err != nil {
		return nil, fmt.Errorf("counting open tickets by assignee: %w", err)
	}
	out := make([]report.Holder, len(rows))
	for i, r := range rows {
		out[i] = report.Holder{ID: database.UUIDPtr(r.AssigneeUserID), Name: nullString(r.DisplayName), Count: r.N}
	}
	return out, nil
}

// kpiOpenByGroup is the open tickets now by the group holding them. The row
// with no group has a nil ID and Name.
func kpiOpenByGroup(ctx context.Context, q *dbgen.Queries, sc kpiScope) ([]report.Holder, error) {
	rows, err := q.KPIOpenByGroup(ctx, dbgen.KPIOpenByGroupParams(sc.KPIOpenByAssigneeParams))
	if err != nil {
		return nil, fmt.Errorf("counting open tickets by group: %w", err)
	}
	out := make([]report.Holder, len(rows))
	for i, r := range rows {
		out[i] = report.Holder{ID: database.UUIDPtr(r.AssigneeGroupID), Name: nullString(r.Name), Count: r.N}
	}
	return out, nil
}

func nullString(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	return &n.String
}

// KPI runs the eight queries of one request, in order, in one read-only
// REPEATABLE READ transaction, so the numbers are one snapshot: the daily
// series sums to the headline and the workload total equals the backlog total
// even while tickets are being written. It implements report.Store.
func (s *Store) KPI(ctx context.Context, req report.Request) (report.Raw, error) {
	sc, err := s.kpiScope(ctx, req)
	if err != nil {
		return report.Raw{}, err
	}
	var raw report.Raw
	err = database.InSnapshot(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		var err error
		if raw.Current, err = kpiPeriod(ctx, q, sc, req.Current); err != nil {
			return err
		}
		if raw.Previous, err = kpiPeriod(ctx, q, sc, req.Previous); err != nil {
			return err
		}
		if raw.Days, err = kpiVolume(ctx, q, sc, req.Current); err != nil {
			return err
		}
		if raw.ByCategory, err = kpiCreatedByCategory(ctx, q, sc, req.Current); err != nil {
			return err
		}
		if raw.ByPriority, err = kpiCreatedByPriority(ctx, q, sc, req.Current); err != nil {
			return err
		}
		if raw.Ages, err = kpiOpenByAge(ctx, q, sc, req.Now); err != nil {
			return err
		}
		if raw.ByAssignee, err = kpiOpenByAssignee(ctx, q, sc); err != nil {
			return err
		}
		raw.ByGroup, err = kpiOpenByGroup(ctx, q, sc)
		return err
	})
	if err != nil {
		return report.Raw{}, fmt.Errorf("reading the KPI snapshot: %w", err)
	}
	return raw, nil
}
