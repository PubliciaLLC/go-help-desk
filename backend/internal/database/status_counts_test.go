package database_test

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// statementLog counts what a service sends to the database.
type statementLog struct {
	dbgen.DBTX
	mu  sync.Mutex
	sql []string
}

func (l *statementLog) note(q string) {
	l.mu.Lock()
	l.sql = append(l.sql, q)
	l.mu.Unlock()
}

func (l *statementLog) reset() {
	l.mu.Lock()
	l.sql = nil
	l.mu.Unlock()
}

func (l *statementLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.sql...)
}

func (l *statementLog) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	l.note(q)
	return l.DBTX.ExecContext(ctx, q, a...)
}
func (l *statementLog) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	l.note(q)
	return l.DBTX.QueryContext(ctx, q, a...)
}
func (l *statementLog) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	l.note(q)
	return l.DBTX.QueryRowContext(ctx, q, a...)
}

type statusFx struct {
	ctx                      context.Context
	svc                      *ticket.Service
	log                      *statementLog
	ts                       *ticketstore.Store
	staff, other, reporter   user.User
	admin                    user.User
	group                    group.Group
	catMine, catElse         category.Category
	mkTicket                 func(subject string, cat category.Category, reporter *user.User, assigneeUser *uuid.UUID, assigneeGroup *uuid.UUID, status uuid.UUID) ticket.Ticket
	newSt, resolvedSt        ticket.Status
	sc                       viewer.Scope
	adminV, staffV, reqV, xV viewer.Viewer
}

func newStatusFx(t *testing.T) *statusFx {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	_, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)

	ctx := context.Background()
	log := &statementLog{DBTX: tx}
	q := dbgen.New(log)
	ts := ticketstore.New(q)
	svc := ticket.NewService(ts, ts, notification.Noop{}, auditstore.New(q), nil, nil)
	require.NoError(t, svc.LoadSystemStatuses(ctx))

	now := time.Now().UTC().Truncate(time.Millisecond)
	us, cs, gs := userstore.New(q), categorystore.New(q), groupstore.New(q)
	mkUser := func(role user.Role, name string) user.User {
		u := user.User{ID: uuid.New(), Email: name + "-" + uuid.NewString()[:8] + "@test.local", DisplayName: name, Role: role, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, us.Create(ctx, u))
		return u
	}
	f := &statusFx{ctx: ctx, svc: svc, log: log, ts: ts}
	f.admin, f.staff, f.other, f.reporter = mkUser(user.RoleAdmin, "adm"), mkUser(user.RoleStaff, "staff"), mkUser(user.RoleStaff, "other"), mkUser(user.RoleUser, "rep")

	f.catMine = category.Category{ID: uuid.New(), Name: "Mine " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	f.catElse = category.Category{ID: uuid.New(), Name: "Else " + uuid.NewString()[:8], SortOrder: 2, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, f.catMine))
	require.NoError(t, cs.CreateCategory(ctx, f.catElse))

	f.group = group.Group{ID: uuid.New(), Name: "Infra " + uuid.NewString()[:8]}
	require.NoError(t, gs.Create(ctx, f.group))
	require.NoError(t, gs.AddMember(ctx, f.group.ID, f.staff.ID))
	require.NoError(t, gs.AddScope(ctx, group.GroupScope{GroupID: f.group.ID, CategoryID: f.catMine.ID}))

	var err error
	f.newSt, err = ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)
	f.resolvedSt, err = ts.GetStatusByName(ctx, ticket.StatusNameResolved)
	require.NoError(t, err)

	f.mkTicket = func(subject string, cat category.Category, reporter *user.User, au, ag *uuid.UUID, status uuid.UUID) ticket.Ticket {
		seq, err := ts.NextSeq(ctx)
		require.NoError(t, err)
		tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			ID: uuid.New(), TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2024, seq),
			Subject: subject, Description: subject, CategoryID: cat.ID, Priority: ticket.PriorityMedium, StatusID: status,
			AssigneeUserID: au, AssigneeGroupID: ag, CreatedAt: now, UpdatedAt: now,
		}
		if reporter != nil {
			tk.ReporterUserID = &reporter.ID
		}
		require.NoError(t, ts.Create(ctx, tk))
		return tk
	}

	f.sc = viewer.Scope{Enforced: true, GroupIDs: []uuid.UUID{f.group.ID}, Scopes: []viewer.ScopeRule{{CategoryID: f.catMine.ID}}}
	f.adminV = viewer.Viewer{Kind: viewer.Admin, UserID: f.admin.ID}
	f.staffV = viewer.Viewer{Kind: viewer.Staff, UserID: f.staff.ID, Scope: f.sc}
	f.xV = viewer.Viewer{Kind: viewer.Staff, UserID: f.other.ID}
	f.reqV = viewer.Viewer{Kind: viewer.Requester, UserID: f.reporter.ID}
	return f
}

func (f *statusFx) countsFor(t *testing.T, v viewer.Viewer) map[uuid.UUID]int64 {
	t.Helper()
	got, err := f.svc.StatusesWithCounts(f.ctx, v)
	require.NoError(t, err)
	out := map[uuid.UUID]int64{}
	for _, st := range got {
		out[st.ID] = st.TicketCount
	}
	return out
}

// However many statuses there are, the counts are one grouped statement (and
// the list of statuses is the other): there is no count per status any more.
func TestStatusesWithCounts_OneQuery(t *testing.T) {
	f := newStatusFx(t)
	for i := 0; i < 6; i++ {
		require.NoError(t, f.ts.CreateStatus(f.ctx, ticket.Status{ID: uuid.New(), Name: "extra " + uuid.NewString()[:8], Kind: ticket.StatusKindCustom, SortOrder: 10 + i, Color: "#123456", Active: true}))
	}
	f.mkTicket("a", f.catMine, &f.reporter, &f.staff.ID, nil, f.newSt.ID)

	for name, v := range map[string]viewer.Viewer{"admin": f.adminV, "staff": f.staffV, "requester": f.reqV} {
		f.log.reset()
		got, err := f.svc.StatusesWithCounts(f.ctx, v)
		require.NoError(t, err, name)
		require.GreaterOrEqual(t, len(got), 9, "the instance has its three system statuses and the six added")
		stmts := f.log.all()
		require.Len(t, stmts, 2, "%s: %v", name, stmts)
		grouped := 0
		for _, s := range stmts {
			if strings.Contains(s, "GROUP BY status_id") {
				grouped++
			}
		}
		require.Equal(t, 1, grouped, "%s: exactly one grouped count", name)
	}
	// A caller who is refused costs nothing.
	f.log.reset()
	_, err := f.svc.StatusesWithCounts(f.ctx, viewer.Viewer{})
	require.Error(t, err)
	require.Empty(t, f.log.all())
}

// The audit found 19 against 20: a scoped staff member is counted the tickets
// assigned to them or to their groups, which are fewer than the ones they may
// SEE. That is the rule (owner ruling Q7), pinned here so nobody "fixes" it.
func TestStatusCount_IsAssignedNotVisible(t *testing.T) {
	f := newStatusFx(t)
	mine := f.mkTicket("assigned to staff", f.catElse, &f.reporter, &f.staff.ID, nil, f.newSt.ID)
	viaGroup := f.mkTicket("assigned to their group", f.catElse, &f.reporter, nil, &f.group.ID, f.newSt.ID)
	inScopeUnassigned := f.mkTicket("in scope, nobody's", f.catMine, &f.reporter, nil, nil, f.newSt.ID)
	inScopeTaken := f.mkTicket("in scope, held by someone else", f.catMine, &f.reporter, &f.other.ID, nil, f.newSt.ID)
	outside := f.mkTicket("outside scope, held by someone else", f.catElse, &f.reporter, &f.other.ID, nil, f.newSt.ID)
	resolvedMine := f.mkTicket("resolved, assigned to staff", f.catElse, &f.reporter, &f.staff.ID, nil, f.resolvedSt.ID)

	all := []ticket.Ticket{mine, viaGroup, inScopeUnassigned, inScopeTaken, outside, resolvedMine}
	visible := 0
	for _, tk := range all {
		if ticket.CanView(tk, f.staffV) {
			visible++
		}
	}
	require.Equal(t, 5, visible, "precondition: scope lets them see 5 of the 6")

	counts := f.countsFor(t, f.staffV)
	require.Equal(t, int64(2), counts[f.newSt.ID], "assigned to them (1) or their group (1): not the 4 they may see in New")
	require.Equal(t, int64(1), counts[f.resolvedSt.ID])

	// The same staff member with enforcement off is still counted by assignment.
	off := f.staffV
	off.Scope = viewer.Scope{}
	require.Equal(t, counts, f.countsFor(t, off))

	// Somebody in no group is counted only what is theirs.
	other := f.countsFor(t, f.xV)
	require.Equal(t, int64(2), other[f.newSt.ID])
	require.Equal(t, int64(0), other[f.resolvedSt.ID])

	// An administrator is counted every ticket, a requester their own.
	adm := f.countsFor(t, f.adminV)
	require.GreaterOrEqual(t, adm[f.newSt.ID], int64(5), "every ticket (the instance may hold others)")
	req := f.countsFor(t, f.reqV)
	require.Equal(t, int64(5), req[f.newSt.ID])
	require.Equal(t, int64(1), req[f.resolvedSt.ID])
	nobody := f.countsFor(t, viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New()})
	require.Equal(t, int64(0), nobody[f.newSt.ID])
}
