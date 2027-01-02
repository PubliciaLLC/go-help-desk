package ticketstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/report"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The report's numbers are one snapshot while another write runs. The writer
// holds an exclusive lock on users, which stops the report at its workload
// query with the earlier ones already answered, then files a second ticket and
// commits, which lets the report go on. Every later number must still be the
// one-ticket one.
func TestKPI_AWriteDuringTheReportIsNotSeenByItsLaterQueries(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	ts := ticketstore.NewWithDB(db.Queries, db.SQL)
	now := time.Now().UTC()
	reporter := user.User{ID: uuid.New(), Email: "snap@example.com", DisplayName: "Snap", Role: user.RoleUser, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, userstore.New(db.Queries).Create(ctx, reporter))
	cat := category.Category{ID: uuid.New(), Name: "Snapshot", Active: true}
	require.NoError(t, categorystore.New(db.Queries).CreateCategory(ctx, cat))
	status, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)
	file := func(store *ticketstore.Store, seq int64) error {
		return store.Create(ctx, ticket.Ticket{
			ID: uuid.New(), TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2026, seq),
			Subject: "kpi", Description: "kpi", DescriptionFormat: ticket.TextFormatPlain,
			SourceChannel: ticket.ChannelWeb, CategoryID: cat.ID, Priority: ticket.PriorityMedium, StatusID: status.ID,
			ReporterUserID: &reporter.ID, CreatedAt: now.Add(-time.Minute), UpdatedAt: now,
		})
	}
	require.NoError(t, file(ts, 1))

	writer, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = writer.Rollback() }()
	_, err = writer.ExecContext(ctx, `LOCK TABLE users IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)

	// From yesterday: just after midnight the ticket above was filed then.
	today, err := report.ParseDay(now.Format(time.DateOnly))
	require.NoError(t, err)
	yesterday, err := report.ParseDay(now.AddDate(0, 0, -1).Format(time.DateOnly))
	require.NoError(t, err)
	period := report.Period{From: yesterday, To: today}

	type answer struct {
		raw report.Raw
		err error
	}
	done := make(chan answer, 1)
	go func() {
		raw, err := ts.KPI(ctx, report.Request{
			ActorID: reporter.ID, Visibility: ticket.VisibilityAll, Query: report.Query{TZ: "UTC"},
			Current: period, Previous: period.Previous(), Now: now,
		})
		done <- answer{raw, err}
	}()

	require.Eventually(t, func() bool {
		var waiting int
		err := db.SQL.QueryRowContext(ctx,
			`SELECT count(*) FROM pg_locks l JOIN pg_class c ON c.oid = l.relation
			 WHERE c.relname = 'users' AND NOT l.granted`).Scan(&waiting)
		return err == nil && waiting > 0
	}, 20*time.Second, 20*time.Millisecond, "the report never reached the locked table")

	require.NoError(t, file(ticketstore.New(dbgen.New(db.SQL).WithTx(writer)), 2))
	require.NoError(t, writer.Commit())

	got := <-done
	require.NoError(t, got.err)
	require.EqualValues(t, 1, got.raw.Current.Created, "the first query ran before the write")
	var assignees, groups int64
	for _, h := range got.raw.ByAssignee {
		assignees += h.Count
	}
	for _, h := range got.raw.ByGroup {
		groups += h.Count
	}
	require.EqualValues(t, 1, assignees)
	require.EqualValues(t, 1, groups)
}
