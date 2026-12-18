package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/slastore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

// ── User store ───────────────────────────────────────────────────────────────

func TestUserStore_CreateAndGet(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	s := userstore.New(q)
	ctx := context.Background()

	u := user.User{
		ID:          uuid.New(),
		Email:       "alice@example.com",
		DisplayName: "Alice",
		Role:        user.RoleUser,
		CreatedAt:   time.Now().UTC().Truncate(time.Millisecond),
		UpdatedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, s.Create(ctx, u))

	got, err := s.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, u.Email, got.Email)
	require.Equal(t, u.Role, got.Role)
}

func TestUserStore_GetByEmail(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	s := userstore.New(q)
	ctx := context.Background()

	u := user.User{
		ID:          uuid.New(),
		Email:       "bob@example.com",
		DisplayName: "Bob",
		Role:        user.RoleStaff,
		CreatedAt:   time.Now().UTC().Truncate(time.Millisecond),
		UpdatedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, s.Create(ctx, u))

	got, err := s.GetByEmail(ctx, u.Email)
	require.NoError(t, err)
	require.Equal(t, u.ID, got.ID)
}

func TestUserStore_NotFound(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	s := userstore.New(q)
	_, err := s.GetByID(context.Background(), uuid.New())
	require.ErrorIs(t, err, userstore.ErrNotFound)
}

func TestUserStore_Update(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	s := userstore.New(q)
	ctx := context.Background()

	u := user.User{
		ID:          uuid.New(),
		Email:       "carol@example.com",
		DisplayName: "Carol",
		Role:        user.RoleUser,
		CreatedAt:   time.Now().UTC().Truncate(time.Millisecond),
		UpdatedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, s.Create(ctx, u))

	u.DisplayName = "Carol Updated"
	u.UpdatedAt = time.Now().UTC().Truncate(time.Millisecond)
	require.NoError(t, s.Update(ctx, u))

	got, err := s.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, "Carol Updated", got.DisplayName)
}

// ── Category store ───────────────────────────────────────────────────────────

func TestCategoryStore_CreateAndList(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	s := categorystore.New(q)
	ctx := context.Background()

	cat := category.Category{
		ID:        uuid.New(),
		Name:      "Hardware",
		SortOrder: 1,
		Active:    true,
	}
	require.NoError(t, s.CreateCategory(ctx, cat))

	list, err := s.ListCategories(ctx, true)
	require.NoError(t, err)

	var found bool
	for _, c := range list {
		if c.ID == cat.ID {
			found = true
			require.Equal(t, "Hardware", c.Name)
		}
	}
	require.True(t, found, "created category not found in list")
}

func TestCategoryStore_TypeAndItem(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	s := categorystore.New(q)
	ctx := context.Background()

	cat := category.Category{ID: uuid.New(), Name: "Software", SortOrder: 1, Active: true}
	require.NoError(t, s.CreateCategory(ctx, cat))

	tp := category.Type{ID: uuid.New(), CategoryID: cat.ID, Name: "OS", SortOrder: 1, Active: true}
	require.NoError(t, s.CreateType(ctx, tp))

	it := category.Item{ID: uuid.New(), TypeID: tp.ID, Name: "Windows", SortOrder: 1, Active: true}
	require.NoError(t, s.CreateItem(ctx, it))

	types, err := s.ListTypes(ctx, cat.ID, true)
	require.NoError(t, err)
	require.Len(t, types, 1)

	items, err := s.ListItems(ctx, tp.ID, true)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Windows", items[0].Name)
}

// ── Ticket store ─────────────────────────────────────────────────────────────

func TestTicketStore_CreateAndGet(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	// Prerequisite: a user and a category.
	reporter := user.User{
		ID:          uuid.New(),
		Email:       "reporter@example.com",
		DisplayName: "Reporter",
		Role:        user.RoleUser,
		CreatedAt:   time.Now().UTC().Truncate(time.Millisecond),
		UpdatedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, us.Create(ctx, reporter))

	cat := category.Category{ID: uuid.New(), Name: "General", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	// Look up the seeded "New" status ID.
	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Millisecond)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2024, 1),
		Subject:        "Printer broken",
		Description:    "It won't print",
		CategoryID:     cat.ID,
		Priority:       ticket.PriorityMedium,
		StatusID:       newSt.ID,
		ReporterUserID: &reporter.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, ts.Create(ctx, tk))

	got, err := ts.GetByID(ctx, tk.ID)
	require.NoError(t, err)
	require.Equal(t, tk.Subject, got.Subject)
	require.Equal(t, tk.TrackingNumber, got.TrackingNumber)

	gotByTN, err := ts.GetByTrackingNumber(ctx, tk.TrackingNumber)
	require.NoError(t, err)
	require.Equal(t, tk.ID, gotByTN.ID)
}

// TestTicketStore_TypeCategoryMismatch guards against a type_id from a
// DIFFERENT category than the ticket's category_id — previously accepted by
// the single-column FKs alone.
func TestTicketStore_TypeCategoryMismatch(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	catA := category.Category{ID: uuid.New(), Name: "TicketCatA", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, catA))
	catB := category.Category{ID: uuid.New(), Name: "TicketCatB", SortOrder: 2, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, catB))
	typeOfB := category.Type{ID: uuid.New(), CategoryID: catB.ID, Name: "TypeOfB", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateType(ctx, typeOfB))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Millisecond)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2024, 2),
		Subject:        "Mismatched CTI",
		Description:    "Should be rejected",
		CategoryID:     catA.ID,
		TypeID:         &typeOfB.ID, // belongs to catB, not catA
		Priority:       ticket.PriorityMedium,
		StatusID:       newSt.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.Error(t, ts.Create(ctx, tk))
}

func TestTicketStore_Reply(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	reporter := user.User{
		ID: uuid.New(), Email: "rep2@example.com", DisplayName: "Rep",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, us.Create(ctx, reporter))

	cat := category.Category{ID: uuid.New(), Name: "Net", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Millisecond)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2024, 2),
		Subject:        "No internet",
		Description:    "Cannot connect",
		CategoryID:     cat.ID,
		Priority:       ticket.PriorityHigh,
		StatusID:       newSt.ID,
		ReporterUserID: &reporter.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, ts.Create(ctx, tk))

	reply := ticket.Reply{BodyFormat: ticket.TextFormatPlain,
		ID:        uuid.New(),
		TicketID:  tk.ID,
		AuthorID:  &reporter.ID,
		Body:      "Have you tried turning it off and on again?",
		Internal:  false,
		CreatedAt: now,
	}
	require.NoError(t, ts.CreateReply(ctx, reply))

	replies, err := ts.ListReplies(ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, replies, 1)
	require.Equal(t, reply.Body, replies[0].Body)
}

func TestTicketStore_NotFound(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ts := ticketstore.New(q)
	_, err := ts.GetByID(context.Background(), uuid.New())
	require.ErrorIs(t, err, ticketstore.ErrNotFound)
}

// TestTicketStore_PersistsSLAPause covers the two new columns from migration
// 000025 (#181): every read path in ticketstore explicitly lists the tickets
// table's columns rather than using SELECT *, so a query left off that list
// fails silently (it compiles, and the field just always reads zero) rather
// than with an error. This round-trips through Update, GetByID,
// GetByIDForUpdate and ListFiltered, which is the query the one-off round-trip
// case above would not have caught.
func TestTicketStore_PersistsSLAPause(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	reporter := user.User{
		ID: uuid.New(), Email: "sla-pause@example.com", DisplayName: "Reporter",
		Role: user.RoleUser, CreatedAt: time.Now().UTC().Truncate(time.Millisecond), UpdatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, us.Create(ctx, reporter))

	cat := category.Category{ID: uuid.New(), Name: "SLA pause", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Millisecond)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2026, 900001),
		Subject:        "SLA pause round trip",
		CategoryID:     cat.ID,
		Priority:       ticket.PriorityMedium,
		StatusID:       newSt.ID,
		ReporterUserID: &reporter.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, ts.Create(ctx, tk))

	// Fresh ticket: not pending, zero accumulated.
	got, err := ts.GetByID(ctx, tk.ID)
	require.NoError(t, err)
	require.Nil(t, got.PendingSince)
	require.Zero(t, got.SLAPausedSeconds)

	// Set both fields.
	pendingSince := now.Add(-5 * time.Minute)
	got.PendingSince = &pendingSince
	got.SLAPausedSeconds = 42
	require.NoError(t, ts.Update(ctx, got))

	reread, err := ts.GetByID(ctx, tk.ID)
	require.NoError(t, err)
	require.NotNil(t, reread.PendingSince)
	require.True(t, reread.PendingSince.Equal(pendingSince))
	require.Equal(t, int64(42), reread.SLAPausedSeconds)

	// GetByIDForUpdate reads the same columns.
	locked, err := ts.GetByIDForUpdate(ctx, tk.ID)
	require.NoError(t, err)
	require.NotNil(t, locked.PendingSince)
	require.Equal(t, int64(42), locked.SLAPausedSeconds)

	// A listing query must carry the fields too — this is what catches a
	// SELECT column list that was missed on one of the ticket reads.
	all, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Limit: 100})
	require.NoError(t, err)
	var found bool
	for _, l := range all {
		if l.ID == tk.ID {
			found = true
			require.NotNil(t, l.PendingSince)
			require.Equal(t, int64(42), l.SLAPausedSeconds)
		}
	}
	require.True(t, found)

	// Clearing PendingSince (leaving Pending) writes back to NULL, not to a
	// zero-value time.Time that would round-trip as "epoch" instead of unset.
	reread.PendingSince = nil
	require.NoError(t, ts.Update(ctx, reread))

	cleared, err := ts.GetByID(ctx, tk.ID)
	require.NoError(t, err)
	require.Nil(t, cleared.PendingSince)
	require.Equal(t, int64(42), cleared.SLAPausedSeconds, "clearing the interval must not touch the accumulated total")
}

// TestTicketStore_ScopedListsAndCounts covers the administrator's lists (every
// ticket, the unassigned queue, and a search in each) and the scoped status
// counts used to drive per-role dashboard numbers.
func TestTicketStore_ScopedListsAndCounts(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	us := userstore.New(q)
	cs := categorystore.New(q)
	gs := groupstore.New(q)
	ts := ticketstore.New(q)

	now := time.Now().UTC().Truncate(time.Millisecond)

	reporter := user.User{ID: uuid.New(), Email: "r@ex.com", DisplayName: "R", Role: user.RoleUser, CreatedAt: now, UpdatedAt: now}
	staff := user.User{ID: uuid.New(), Email: "s@ex.com", DisplayName: "S", Role: user.RoleStaff, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, us.Create(ctx, reporter))
	require.NoError(t, us.Create(ctx, staff))

	cat := category.Category{ID: uuid.New(), Name: "Gen", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	grp := group.Group{ID: uuid.New(), Name: "Infra"}
	require.NoError(t, gs.Create(ctx, grp))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	mkTicket := func(subject string, assigneeUser *uuid.UUID, assigneeGroup *uuid.UUID) ticket.Ticket {
		seq, err := ts.NextSeq(ctx)
		require.NoError(t, err)
		tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			ID:              uuid.New(),
			TrackingNumber:  ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2024, seq),
			Subject:         subject,
			Description:     subject + " body",
			CategoryID:      cat.ID,
			Priority:        ticket.PriorityMedium,
			StatusID:        newSt.ID,
			ReporterUserID:  &reporter.ID,
			AssigneeUserID:  assigneeUser,
			AssigneeGroupID: assigneeGroup,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		require.NoError(t, ts.Create(ctx, tk))
		return tk
	}

	mine := mkTicket("assigned to staff", &staff.ID, nil)
	grpTicket := mkTicket("assigned to group", nil, &grp.ID)
	_ = grpTicket
	// Deliberately not "unassigned alpha/beta": "unassigned" contains
	// "assigned" as a substring, which would make the ILIKE-based search
	// below match these unassigned tickets against the term "assigned" too.
	unassigned1 := mkTicket("no owner alpha", nil, nil)
	unassigned2 := mkTicket("no owner beta", nil, nil)

	t.Run("an unfiltered list returns every ticket", func(t *testing.T) {
		all, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Limit: 100})
		require.NoError(t, err)
		require.Len(t, all, 4)
	})

	t.Run("the unassigned queue returns only unassigned tickets", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Queue: ticket.QueueUnassigned, Limit: 100})
		require.NoError(t, err)
		require.Len(t, got, 2)
		ids := map[uuid.UUID]bool{}
		for _, tk := range got {
			ids[tk.ID] = true
		}
		require.True(t, ids[unassigned1.ID])
		require.True(t, ids[unassigned2.ID])
	})

	t.Run("a search filters by subject", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "alpha", Limit: 100})
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, unassigned1.ID, got[0].ID)
	})

	t.Run("a search in the unassigned queue excludes assigned", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Queue: ticket.QueueUnassigned, Query: "assigned", Limit: 100})
		require.NoError(t, err)
		require.Len(t, got, 0)
	})

	t.Run("CountPerStatusForAssignee counts user+group tickets", func(t *testing.T) {
		// Only direct assignment while the user belongs to no group.
		counts, err := ts.CountPerStatusForAssignee(ctx, staff.ID)
		require.NoError(t, err)
		require.Equal(t, map[uuid.UUID]int64{newSt.ID: 1}, counts)

		// A group's tickets count for its members.
		require.NoError(t, gs.AddMember(ctx, grp.ID, staff.ID))
		counts, err = ts.CountPerStatusForAssignee(ctx, staff.ID)
		require.NoError(t, err)
		require.Equal(t, map[uuid.UUID]int64{newSt.ID: 2}, counts)

		// A user with nothing assigned is counted nothing.
		counts, err = ts.CountPerStatusForAssignee(ctx, uuid.New())
		require.NoError(t, err)
		require.Empty(t, counts)
	})

	t.Run("CountPerStatusForReporter counts only reported tickets", func(t *testing.T) {
		counts, err := ts.CountPerStatusForReporter(ctx, reporter.ID)
		require.NoError(t, err)
		require.Equal(t, map[uuid.UUID]int64{newSt.ID: 4}, counts)

		counts, err = ts.CountPerStatusForReporter(ctx, staff.ID)
		require.NoError(t, err)
		require.Empty(t, counts)
	})

	t.Run("CountPerStatus counts every ticket", func(t *testing.T) {
		counts, err := ts.CountPerStatus(ctx)
		require.NoError(t, err)
		require.Equal(t, int64(4), counts[newSt.ID])
	})

	// Sanity: unscoped global count still reflects every ticket.
	total, err := ts.CountByStatus(ctx, newSt.ID)
	require.NoError(t, err)
	require.Equal(t, int64(4), total)
	_ = mine
}

// TestTicketStore_FullTextSearch covers the Postgres FTS behavior added for
// v2: prefix matching on partial words, AND-matching multiple words, ranking
// a subject match above a description-only match, and excluding tickets that
// don't match at all.
func TestTicketStore_FullTextSearch(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	now := time.Now().UTC().Truncate(time.Millisecond)
	reporter := user.User{ID: uuid.New(), Email: "fts-reporter@ex.com", DisplayName: "R", Role: user.RoleUser, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, us.Create(ctx, reporter))

	cat := category.Category{ID: uuid.New(), Name: "FTS", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	mkTicket := func(subject, description string, createdAt time.Time) ticket.Ticket {
		seq, err := ts.NextSeq(ctx)
		require.NoError(t, err)
		tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			ID:             uuid.New(),
			TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2024, seq),
			Subject:        subject,
			Description:    description,
			CategoryID:     cat.ID,
			Priority:       ticket.PriorityMedium,
			StatusID:       newSt.ID,
			ReporterUserID: &reporter.ID,
			CreatedAt:      createdAt,
			UpdatedAt:      createdAt,
		}
		require.NoError(t, ts.Create(ctx, tk))
		return tk
	}

	// descriptionMatch is deliberately CREATED LATER (and so has a newer
	// created_at, the ORDER BY tiebreak after ts_rank) than subjectMatch —
	// if the subject/description weighting were ever broken and both ranked
	// equally, the created_at tiebreak would put descriptionMatch first,
	// making the "subject ranks above description" assertion below fail
	// loudly instead of accidentally passing on insertion order.
	subjectMatch := mkTicket("Printer is jammed again", "Please send someone to fix it.", now)
	descriptionMatch := mkTicket("Office equipment issue", "The printer in room 4 is jammed.", now.Add(time.Minute))
	unrelated := mkTicket("VPN login failing", "Cannot authenticate with the VPN client.", now.Add(2*time.Minute))

	t.Run("prefix matching on a partial word", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "print", Limit: 100})
		require.NoError(t, err)
		ids := map[uuid.UUID]bool{}
		for _, tk := range got {
			ids[tk.ID] = true
		}
		require.True(t, ids[subjectMatch.ID])
		require.True(t, ids[descriptionMatch.ID])
		require.False(t, ids[unrelated.ID])
	})

	t.Run("multi-word query ANDs terms across subject and description", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "print jam", Limit: 100})
		require.NoError(t, err)
		ids := map[uuid.UUID]bool{}
		for _, tk := range got {
			ids[tk.ID] = true
		}
		require.True(t, ids[subjectMatch.ID])
		require.True(t, ids[descriptionMatch.ID])
		require.False(t, ids[unrelated.ID])

		// A word that appears in neither ticket excludes both.
		got, err = ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "print rebooted", Limit: 100})
		require.NoError(t, err)
		require.Len(t, got, 0)
	})

	t.Run("subject match ranks above description-only match", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "printer", Limit: 100})
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(got), 2)
		require.Equal(t, subjectMatch.ID, got[0].ID, "the ticket with the term in its subject should rank first")
	})

	t.Run("unrelated ticket never matches", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "printer", Limit: 100})
		require.NoError(t, err)
		for _, tk := range got {
			require.NotEqual(t, unrelated.ID, tk.ID)
		}
	})

	t.Run("punctuation-only query matches nothing but never errors", func(t *testing.T) {
		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "---", Limit: 100})
		require.NoError(t, err)
		require.Len(t, got, 0)
	})

	t.Run("a tracking-number-only hit sorts after content matches", func(t *testing.T) {
		// A ticket whose tracking number happens to contain "jam" but whose
		// subject/description don't — so query "jam" matches it ONLY via the
		// tracking_number ILIKE branch (rank 0), while it still content-matches
		// subjectMatch and descriptionMatch (both contain "jammed").
		trackingOnly := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			ID:             uuid.New(),
			TrackingNumber: "JAM-SPECIAL-001",
			Subject:        "Special hardware unit",
			Description:    "Nothing to do with printers.",
			CategoryID:     cat.ID,
			Priority:       ticket.PriorityMedium,
			StatusID:       newSt.ID,
			ReporterUserID: &reporter.ID,
			CreatedAt:      now.Add(3 * time.Minute),
			UpdatedAt:      now.Add(3 * time.Minute),
		}
		require.NoError(t, ts.Create(ctx, trackingOnly))

		got, err := ts.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Query: "jam", Limit: 100})
		require.NoError(t, err)
		require.Len(t, got, 3)
		ids := make([]uuid.UUID, len(got))
		for i, tk := range got {
			ids[i] = tk.ID
		}
		require.Contains(t, ids[:2], subjectMatch.ID)
		require.Contains(t, ids[:2], descriptionMatch.ID)
		require.Equal(t, trackingOnly.ID, ids[2], "the tracking-number-only match should sort last")
	})
}

func TestTicketStore_GetAttachmentByID_NotFound(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ts := ticketstore.New(q)
	_, err := ts.GetAttachmentByID(context.Background(), uuid.New())
	require.ErrorIs(t, err, ticket.ErrNotFound)
}

// ── Group store ──────────────────────────────────────────────────────────────

func TestGroupStore(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	gs := groupstore.New(q)
	cs := categorystore.New(q)

	// Create a group.
	g := group.Group{ID: uuid.New(), Name: "Infra", Description: "Infrastructure team", Active: true}
	require.NoError(t, gs.Create(ctx, g))

	got, err := gs.GetByID(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, "Infra", got.Name)

	// Update the group.
	g.Description = "Updated desc"
	require.NoError(t, gs.Update(ctx, g, nil))
	got, err = gs.GetByID(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, "Updated desc", got.Description)

	// List.
	list, err := gs.List(ctx)
	require.NoError(t, err)
	var found bool
	for _, gr := range list {
		if gr.ID == g.ID {
			found = true
		}
	}
	require.True(t, found)

	// Members.
	us := userstore.New(q)
	member := user.User{
		ID: uuid.New(), Email: "member@example.com", DisplayName: "Member",
		Role: user.RoleStaff, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, us.Create(ctx, member))

	require.NoError(t, gs.AddMember(ctx, g.ID, member.ID))
	members, err := gs.ListMembers(ctx, g.ID)
	require.NoError(t, err)
	require.Contains(t, members, member.ID)

	require.NoError(t, gs.RemoveMember(ctx, g.ID, member.ID))
	members, err = gs.ListMembers(ctx, g.ID)
	require.NoError(t, err)
	require.NotContains(t, members, member.ID)

	// Scopes (needs a real category due to FK constraint).
	cat := category.Category{ID: uuid.New(), Name: "ScopeTest", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	sc := group.GroupScope{GroupID: g.ID, CategoryID: cat.ID, TypeID: nil}
	require.NoError(t, gs.AddScope(ctx, sc))

	scopes, err := gs.ListScopes(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, scopes, 1)
	require.Equal(t, cat.ID, scopes[0].CategoryID)

	inScope, err := gs.ListGroupsInScope(ctx, cat.ID, nil)
	require.NoError(t, err)
	var inScopeFound bool
	for _, gr := range inScope {
		if gr.ID == g.ID {
			inScopeFound = true
		}
	}
	require.True(t, inScopeFound)

	require.NoError(t, gs.RemoveScope(ctx, g.ID, cat.ID, nil))
	scopes, err = gs.ListScopes(ctx, g.ID)
	require.NoError(t, err)
	require.Empty(t, scopes)

	// Delete.
	// An unused group is deleted through the group store (S-4); its members and
	// scope rows go with it.
	require.NoError(t, gs.Delete(ctx, g.ID, nil))
	_, err = gs.GetByID(ctx, g.ID)
	require.Error(t, err)
}

// TestGroupStore_ScopeTypeCategoryMismatch guards against a type_id from a
// DIFFERENT category than the scope's category_id — a state the FKs alone
// didn't reject, silently producing a scope no ticket could ever match.
func TestGroupStore_ScopeTypeCategoryMismatch(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	gs := groupstore.New(q)
	cs := categorystore.New(q)

	g := group.Group{ID: uuid.New(), Name: "Mismatch Test", Description: ""}
	require.NoError(t, gs.Create(ctx, g))

	catA := category.Category{ID: uuid.New(), Name: "ScopeCatA", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, catA))
	catB := category.Category{ID: uuid.New(), Name: "ScopeCatB", SortOrder: 2, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, catB))
	typeOfB := category.Type{ID: uuid.New(), CategoryID: catB.ID, Name: "TypeOfB", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateType(ctx, typeOfB))

	err := gs.AddScope(ctx, group.GroupScope{GroupID: g.ID, CategoryID: catA.ID, TypeID: &typeOfB.ID})
	require.Error(t, err)
}

// ── SLA store ────────────────────────────────────────────────────────────────

func TestSLAStore_Policies(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	ss := slastore.New(q)

	p := sla.Policy{
		ID:                  uuid.New(),
		Name:                "Standard",
		Priority:            prio(ticket.PriorityMedium),
		ResponseTargetMin:   60,
		ResolutionTargetMin: 480,
	}
	require.NoError(t, ss.CreatePolicy(ctx, p))

	got, err := ss.GetPolicy(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, "Standard", got.Name)

	p.Name = "Updated"
	require.NoError(t, ss.UpdatePolicy(ctx, p))
	got, err = ss.GetPolicy(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, "Updated", got.Name)

	list, err := ss.ListPolicies(ctx)
	require.NoError(t, err)
	var found bool
	for _, pol := range list {
		if pol.ID == p.ID {
			found = true
		}
	}
	require.True(t, found)

	// FindPolicy — no match.
	match, err := ss.FindPolicy(ctx, ticket.PriorityLow, uuid.New())
	require.NoError(t, err)
	require.Nil(t, match)

	// FindPolicy — global match (nil CategoryID).
	got2, err := ss.FindPolicy(ctx, ticket.PriorityMedium, uuid.New())
	require.NoError(t, err)
	// May or may not match depending on priority — just verify no error.
	_ = got2

	require.NoError(t, ss.DeletePolicy(ctx, p.ID))
	_, err = ss.GetPolicy(ctx, p.ID)
	require.Error(t, err)
}

func TestSLAStore_Records(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	ss := slastore.New(q)
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	// Seed user + category + ticket.
	u := user.User{
		ID: uuid.New(), Email: "sla@example.com", DisplayName: "SLA User",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, us.Create(ctx, u))

	cat := category.Category{ID: uuid.New(), Name: "SLACat", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Millisecond)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2025, 99),
		Subject:        "SLA test ticket",
		CategoryID:     cat.ID,
		Priority:       ticket.PriorityHigh,
		StatusID:       newSt.ID,
		ReporterUserID: &u.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, ts.Create(ctx, tk))

	// Create a policy.
	p := sla.Policy{
		ID:                  uuid.New(),
		Name:                "SLATest",
		Priority:            prio(ticket.PriorityHigh),
		ResponseTargetMin:   30,
		ResolutionTargetMin: 240,
	}
	require.NoError(t, ss.CreatePolicy(ctx, p))

	// Create record.
	rec := sla.Record{TicketID: tk.ID, PolicyID: p.ID}
	require.NoError(t, ss.CreateRecord(ctx, rec))

	got, err := ss.GetRecord(ctx, tk.ID)
	require.NoError(t, err)
	require.Equal(t, p.ID, got.PolicyID)
	require.Nil(t, got.FirstResponseAt)

	// Update record.
	firstResp := time.Now().UTC().Truncate(time.Millisecond)
	got.FirstResponseAt = &firstResp
	require.NoError(t, ss.UpdateRecord(ctx, got))

	updated, err := ss.GetRecord(ctx, tk.ID)
	require.NoError(t, err)
	require.NotNil(t, updated.FirstResponseAt)
}

// TestSLAStore_DeletePolicy_RefusesPolicyWithRecords pins #261: a policy with
// at least one attached SLA record is refused with sla.ErrPolicyInUse naming
// how many tickets depend on it, rather than the raw foreign-key 500 that
// DELETE FROM sla_policies used to surface as. TestSLAStore_Policies:859
// already covers deleting a policy with zero records.
func TestSLAStore_DeletePolicy_RefusesPolicyWithRecords(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	ss := slastore.New(q)
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	u := user.User{
		ID: uuid.New(), Email: "sla-inuse@example.com", DisplayName: "SLA In Use User",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, us.Create(ctx, u))

	cat := category.Category{ID: uuid.New(), Name: "SLAInUseCat", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Millisecond)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2025, 98),
		Subject:        "SLA in-use test ticket",
		CategoryID:     cat.ID,
		Priority:       ticket.PriorityHigh,
		StatusID:       newSt.ID,
		ReporterUserID: &u.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, ts.Create(ctx, tk))

	p := sla.Policy{
		ID:                  uuid.New(),
		Name:                "SLAInUseTest",
		Priority:            prio(ticket.PriorityHigh),
		ResponseTargetMin:   30,
		ResolutionTargetMin: 240,
	}
	require.NoError(t, ss.CreatePolicy(ctx, p))

	rec := sla.Record{TicketID: tk.ID, PolicyID: p.ID}
	require.NoError(t, ss.CreateRecord(ctx, rec))

	err = ss.DeletePolicy(ctx, p.ID)
	require.ErrorIs(t, err, sla.ErrPolicyInUse)
	require.Contains(t, err.Error(), "1 ticket(s)")

	// The refusal took the count path before issuing a DELETE, so the policy
	// is still there and the transaction is not aborted.
	_, err = ss.GetPolicy(ctx, p.ID)
	require.NoError(t, err)
}

// FindPolicy must choose by specificity, not by insertion order, so every case
// seeds its policies least-specific-first — the order the old query, which
// ordered only on category_id, would have been happy to return.
//
// Tiers 3 and 4 could not exist before sla_policies.priority became nullable:
// a ticket whose priority had no policy of its own silently got no SLA, even
// with a catch-all configured.
func TestSLAStore_FindPolicyTiers(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()

	const (
		tier1 = "priority+category"
		tier2 = "priority only"
		tier3 = "category only"
		tier4 = "catch-all"
	)

	cases := []struct {
		name string
		// seed lists the tiers to create, least specific first.
		seed           []string
		lookupPrio     ticket.Priority
		lookupOtherCat bool
		want           string // "" = no policy should match
	}{
		{
			name:       "all four tiers configured: priority+category wins",
			seed:       []string{tier4, tier3, tier2, tier1},
			lookupPrio: ticket.PriorityHigh,
			want:       tier1,
		},
		{
			name:       "no priority+category policy: priority only wins",
			seed:       []string{tier4, tier3, tier2},
			lookupPrio: ticket.PriorityHigh,
			want:       tier2,
		},
		{
			name:       "no policy for this priority: category only wins",
			seed:       []string{tier4, tier3},
			lookupPrio: ticket.PriorityHigh,
			want:       tier3,
		},
		{
			name:       "only a catch-all: it matches",
			seed:       []string{tier4},
			lookupPrio: ticket.PriorityHigh,
			want:       tier4,
		},
		{
			// The defect this change exists to fix: a ticket whose priority has
			// no policy of its own must still fall through to the catch-all.
			name:           "catch-all covers a priority no policy names",
			seed:           []string{tier4, tier2},
			lookupPrio:     ticket.PriorityLow,
			lookupOtherCat: true,
			want:           tier4,
		},
		{
			name:           "a category-only policy does not leak to another category",
			seed:           []string{tier3},
			lookupPrio:     ticket.PriorityHigh,
			lookupOtherCat: true,
			want:           "",
		},
		{
			name:       "a priority-only policy does not leak to another priority",
			seed:       []string{tier2},
			lookupPrio: ticket.PriorityLow,
			want:       "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, rollback := testutil.TxQueries(t, db)
			defer rollback()

			ctx := context.Background()
			ss := slastore.New(q)
			cs := categorystore.New(q)

			cat := category.Category{ID: uuid.New(), Name: "Tier " + tc.name, SortOrder: 1, Active: true}
			require.NoError(t, cs.CreateCategory(ctx, cat))
			other := category.Category{ID: uuid.New(), Name: "Other " + tc.name, SortOrder: 2, Active: true}
			require.NoError(t, cs.CreateCategory(ctx, other))

			byTier := map[string]sla.Policy{
				tier1: {Name: tier1, Priority: prio(ticket.PriorityHigh), CategoryID: &cat.ID},
				tier2: {Name: tier2, Priority: prio(ticket.PriorityHigh), CategoryID: nil},
				tier3: {Name: tier3, Priority: nil, CategoryID: &cat.ID},
				tier4: {Name: tier4, Priority: nil, CategoryID: nil},
			}
			for _, name := range tc.seed {
				p := byTier[name]
				p.ID = uuid.New()
				p.ResponseTargetMin = 60
				p.ResolutionTargetMin = 480
				require.NoError(t, ss.CreatePolicy(ctx, p))
			}

			lookupCat := cat.ID
			if tc.lookupOtherCat {
				lookupCat = other.ID
			}
			got, err := ss.FindPolicy(ctx, tc.lookupPrio, lookupCat)
			require.NoError(t, err)
			if tc.want == "" {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Equal(t, tc.want, got.Name)
		})
	}
}

// TestSLAStore_ListBreachCandidates exercises the sweep's selection query
// directly, against a fixed policy (30-minute response target, 120-minute
// resolution target). Each case seeds one ticket's sla_records columns
// directly and checks whether its id is returned for a fixed `now`.
//
// pendingAt is the ticket's age (time since CreatedAt) when its *current*
// Pending interval started; zero means the ticket is not currently Pending.
// pausedSec is SLAPausedSeconds: time already paused by earlier, now-closed
// Pending intervals, before the current one (if any) opened. Together with
// age they pin down PendingSince and SLAPausedSeconds the same way
// applyStatusTimestamps would have set them.
//
// Every case that has a record and is not closed also asserts the superset
// invariant: whatever sla.IsResponseBreached / IsResolutionBreached would
// newly stamp, this query must have already returned as a candidate. That
// is what guards against SQL's pause-aware elapsed time drifting out of sync
// with sla.ElapsedFrom.
func TestSLAStore_ListBreachCandidates(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()

	now := time.Now().UTC().Truncate(time.Millisecond)

	cases := []struct {
		name                 string
		age                  time.Duration
		firstResponseAt      bool
		resolvedAt           bool
		responseBreachedAt   bool
		resolutionBreachedAt bool
		responseAtRiskAt     bool
		resolutionAtRiskAt   bool
		closed               bool
		noRecord             bool
		pendingAt            time.Duration
		pausedSec            int64
		want                 bool
	}{
		{name: "no response, age past response target", age: 40 * time.Minute, want: true},
		{name: "no response, age under response target", age: 10 * time.Minute, want: false},
		{name: "responded, unresolved, age past resolution target", age: 3 * time.Hour, firstResponseAt: true, want: true},
		{name: "responded, unresolved, age between the two targets", age: 40 * time.Minute, firstResponseAt: true, want: false},
		{name: "response already stamped, resolution outstanding and overdue", age: 3 * time.Hour, responseBreachedAt: true, want: true},
		{name: "both targets already stamped", age: 3 * time.Hour, responseBreachedAt: true, resolutionBreachedAt: true, want: false},
		{name: "responded and resolved", age: 3 * time.Hour, firstResponseAt: true, resolvedAt: true, want: false},
		{name: "closed ticket, overdue", age: 3 * time.Hour, closed: true, want: false},
		{name: "no SLA record at all", age: 3 * time.Hour, noRecord: true, want: false},

		// #200: pause-aware selection.
		{
			name: "pending, entered before response target, wall-clock past both",
			age:  3 * time.Hour, pendingAt: 10 * time.Minute, want: false,
		},
		{
			name: "pending, breached then parked, never stamped",
			age:  3 * time.Hour, pendingAt: 40 * time.Minute, want: true,
		},
		{
			name: "pending, responded, parked between the two targets",
			age:  3 * time.Hour, firstResponseAt: true, pendingAt: 40 * time.Minute, want: false,
		},
		{
			name: "pending, parked past resolution target, response stamped",
			age:  3 * time.Hour, responseBreachedAt: true, pendingAt: 130 * time.Minute, want: true,
		},
		{
			name: "pending, parked past both targets, both stamped",
			age:  3 * time.Hour, responseBreachedAt: true, resolutionBreachedAt: true, pendingAt: 130 * time.Minute, want: false,
		},
		{
			name: "pending, earlier pauses keep frozen elapsed under target",
			age:  3 * time.Hour, pendingAt: 170 * time.Minute, pausedSec: int64((150 * time.Minute) / time.Second), want: false,
		},
		{
			name: "not pending, earlier pauses keep elapsed under target",
			age:  60 * time.Minute, pausedSec: int64((40 * time.Minute) / time.Second), want: false,
		},
		{
			name: "not pending, earlier pauses, elapsed exactly at target",
			age:  70 * time.Minute, pausedSec: int64((40 * time.Minute) / time.Second), want: true,
		},

		// #670: the at-risk branches. The response target is 30 minutes (80% is
		// 24) and the resolution target 120 (80% is 96), so a target is a
		// candidate from its 80% line on, unless it is met, breached, or already
		// stamped at risk (which leaves only its breach still to find).
		{name: "response exactly at 80%", age: 24 * time.Minute, want: true},
		{name: "response a second under 80%", age: 24*time.Minute - time.Second, want: false},
		{name: "response between 80% and 100%", age: 27 * time.Minute, want: true},
		{name: "response at risk already stamped, still under target", age: 27 * time.Minute, responseAtRiskAt: true, want: false},
		{name: "response at risk already stamped, now past target", age: 31 * time.Minute, responseAtRiskAt: true, want: true},
		{name: "response between 80% and 100%, already breached", age: 27 * time.Minute, responseBreachedAt: true, want: false},
		{name: "response between 80% and 100%, but met", age: 27 * time.Minute, firstResponseAt: true, want: false},
		{name: "resolution exactly at 80%, response met", age: 96 * time.Minute, firstResponseAt: true, want: true},
		{name: "resolution a second under 80%, response met", age: 96*time.Minute - time.Second, firstResponseAt: true, want: false},
		{name: "resolution at 80%, response already stamped", age: 100 * time.Minute, responseBreachedAt: true, want: true},
		{
			name: "resolution at risk already stamped, still under target",
			age:  100 * time.Minute, firstResponseAt: true, resolutionAtRiskAt: true, want: false,
		},
		{
			name: "resolution at risk already stamped, now past target",
			age:  121 * time.Minute, firstResponseAt: true, resolutionAtRiskAt: true, want: true,
		},
		{name: "resolution at 80%, but resolved", age: 100 * time.Minute, firstResponseAt: true, resolvedAt: true, want: false},
		{name: "both targets stamped at risk, both under target", age: 27 * time.Minute, responseAtRiskAt: true, resolutionAtRiskAt: true, want: false},
		{name: "closed ticket at 80%", age: 27 * time.Minute, closed: true, want: false},
		{
			name: "pending, frozen elapsed exactly at 80%",
			age:  3 * time.Hour, pendingAt: 24 * time.Minute, want: true,
		},
		{
			name: "pending, frozen elapsed a second under 80%",
			age:  3 * time.Hour, pendingAt: 24*time.Minute - time.Second, want: false,
		},
		{
			name: "not pending, earlier pauses, elapsed exactly at 80%",
			age:  64 * time.Minute, pausedSec: int64((40 * time.Minute) / time.Second), want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, rollback := testutil.TxQueries(t, db)
			defer rollback()

			ctx := context.Background()
			ss := slastore.New(q)
			us := userstore.New(q)
			cs := categorystore.New(q)
			ts := ticketstore.New(q)

			u := user.User{
				ID: uuid.New(), Email: uuid.NewString() + "@example.com", DisplayName: "Candidate",
				Role: user.RoleUser, CreatedAt: now, UpdatedAt: now,
			}
			require.NoError(t, us.Create(ctx, u))
			cat := category.Category{ID: uuid.New(), Name: "Cand " + tc.name, SortOrder: 1, Active: true}
			require.NoError(t, cs.CreateCategory(ctx, cat))
			newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
			require.NoError(t, err)

			createdAt := now.Add(-tc.age)
			tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
				ID:             uuid.New(),
				TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2025, 700),
				Subject:        "Candidate test ticket",
				CategoryID:     cat.ID,
				Priority:       ticket.PriorityHigh,
				StatusID:       newSt.ID,
				ReporterUserID: &u.ID,
				CreatedAt:      createdAt,
				UpdatedAt:      createdAt,
			}
			require.NoError(t, ts.Create(ctx, tk))

			needsUpdate := tc.closed || tc.pendingAt > 0 || tc.pausedSec > 0
			if tc.pendingAt > 0 {
				pendingSt, err := ts.GetStatusByName(ctx, ticket.StatusNamePending)
				require.NoError(t, err)
				tk.StatusID = pendingSt.ID
				pendingSince := createdAt.Add(tc.pendingAt)
				tk.PendingSince = &pendingSince
			}
			tk.SLAPausedSeconds = tc.pausedSec
			if tc.closed {
				closedAt := now
				tk.ClosedAt = &closedAt
			}
			if needsUpdate {
				require.NoError(t, ts.Update(ctx, tk))
			}

			var policy sla.Policy
			if !tc.noRecord {
				policy = sla.Policy{
					ID: uuid.New(), Name: "Cand policy " + tc.name,
					ResponseTargetMin: 30, ResolutionTargetMin: 120,
				}
				require.NoError(t, ss.CreatePolicy(ctx, policy))

				rec := sla.Record{TicketID: tk.ID, PolicyID: policy.ID}
				stamp := createdAt.Add(time.Minute) // any time before `now`; only nil-ness matters here
				if tc.firstResponseAt {
					rec.FirstResponseAt = &stamp
				}
				if tc.resolvedAt {
					rec.ResolvedAt = &stamp
				}
				if tc.responseBreachedAt {
					rec.ResponseBreachedAt = &stamp
				}
				if tc.resolutionBreachedAt {
					rec.ResolutionBreachedAt = &stamp
				}
				require.NoError(t, ss.CreateRecord(ctx, rec))

				// CreateRecord writes no at-risk stamp (only the sweep does); seed
				// them the way the sweep writes them.
				if tc.responseAtRiskAt || tc.resolutionAtRiskAt {
					cur, err := ss.GetRecord(ctx, tk.ID)
					require.NoError(t, err)
					_, err = ts.StampSLACrossings(ctx, cur.ID, ticket.SLAStampRequest{
						At: stamp, ResponseAtRisk: tc.responseAtRiskAt, ResolutionAtRisk: tc.resolutionAtRiskAt,
					})
					require.NoError(t, err)
				}
			}

			got, err := ss.ListBreachCandidates(ctx, now)
			require.NoError(t, err)
			require.Equal(t, tc.want, containsUUID(got, tk.ID))

			// Superset invariant: anything Go would newly stamp must already
			// have been a candidate.
			if !tc.noRecord && !tc.closed {
				loaded, err := ts.GetByID(ctx, tk.ID)
				require.NoError(t, err)
				rec, err := ss.GetRecord(ctx, tk.ID)
				require.NoError(t, err)

				// The at-risk branches (#670): what sla.Crossings finds due and the
				// record has not yet stamped is what the sweep would newly stamp.
				c := sla.Crossings(rec, policy, loaded, now)
				goWants := (rec.ResponseBreachedAt == nil && sla.IsResponseBreached(rec, policy, loaded, now)) ||
					(rec.ResolvedAt == nil && rec.ResolutionBreachedAt == nil && sla.IsResolutionBreached(rec, policy, loaded, now)) ||
					c.Breach[0].Due || c.Breach[1].Due ||
					(c.AtRisk[0].Due && rec.ResponseAtRiskAt == nil) ||
					(c.AtRisk[1].Due && rec.ResolutionAtRiskAt == nil)
				if goWants {
					require.True(t, got != nil && containsUUID(got, tk.ID), "SQL candidate query missed a ticket Go would stamp")
				}
			}
		})
	}
}

// TestSLAStore_ListBreachCandidates_LeavingPending is the #200 scenario named
// in the issue's third bullet: a ticket parked in Pending under target, then
// released, becomes a candidate again once real (unpaused) elapsed time
// catches up — and the sweep actually stamps it then.
func TestSLAStore_ListBreachCandidates_LeavingPending(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	ss := slastore.New(q)
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	now := time.Now().UTC().Truncate(time.Millisecond)

	u := user.User{
		ID: uuid.New(), Email: uuid.NewString() + "@example.com", DisplayName: "LeavingPending",
		Role: user.RoleUser, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, us.Create(ctx, u))
	cat := category.Category{ID: uuid.New(), Name: "LeavingPending cat", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))

	pendingSt, err := ts.GetStatusByName(ctx, ticket.StatusNamePending)
	require.NoError(t, err)
	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	createdAt := now.Add(-3 * time.Hour)
	pendingSince := createdAt.Add(10 * time.Minute)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2025, 800),
		Subject:        "Leaving pending test ticket",
		CategoryID:     cat.ID,
		Priority:       ticket.PriorityHigh,
		StatusID:       pendingSt.ID,
		ReporterUserID: &u.ID,
		CreatedAt:      createdAt,
		UpdatedAt:      createdAt,
	}
	require.NoError(t, ts.Create(ctx, tk))

	// Create does not persist PendingSince/SLAPausedSeconds (only Update
	// does, matching how applyStatusTimestamps sets them on a real status
	// transition), so entering Pending is itself a separate Update call.
	tk.PendingSince = &pendingSince
	require.NoError(t, ts.Update(ctx, tk))

	policy := sla.Policy{ID: uuid.New(), Name: "LeavingPending policy", ResponseTargetMin: 30, ResolutionTargetMin: 120}
	require.NoError(t, ss.CreatePolicy(ctx, policy))
	require.NoError(t, ss.CreateRecord(ctx, sla.Record{TicketID: tk.ID, PolicyID: policy.ID}))

	// 1. Still Pending, frozen elapsed (10m) under target: not a candidate.
	got, err := ss.ListBreachCandidates(ctx, now)
	require.NoError(t, err)
	require.False(t, containsUUID(got, tk.ID))

	// 2. Leave Pending the way applyStatusTimestamps does: clear
	// PendingSince, fold the closed interval into SLAPausedSeconds, and move
	// off the Pending status.
	tk.PendingSince = nil
	tk.SLAPausedSeconds += int64((170 * time.Minute) / time.Second)
	tk.StatusID = newSt.ID
	require.NoError(t, ts.Update(ctx, tk))

	// Real elapsed is still only 10m (age 3h - paused 170m = 10m): still not
	// a candidate at the same instant.
	got, err = ss.ListBreachCandidates(ctx, now)
	require.NoError(t, err)
	require.False(t, containsUUID(got, tk.ID))

	// 3. 20 minutes later, real elapsed reaches 30m: now a candidate.
	later := now.Add(20 * time.Minute)
	got, err = ss.ListBreachCandidates(ctx, later)
	require.NoError(t, err)
	require.True(t, containsUUID(got, tk.ID))

	// 4. A sweep at that point stamps it, and it drops out of the next sweep
	// at the same instant.
	svc := sla.NewService(ss, testutil.NewJoiningTxRunner(q, nil))
	res, err := svc.SweepBreaches(ctx, ts, now.Add(21*time.Minute), true)
	require.NoError(t, err)
	require.Equal(t, 1, res.Stamped)

	got, err = ss.ListBreachCandidates(ctx, now.Add(21*time.Minute))
	require.NoError(t, err)
	require.False(t, containsUUID(got, tk.ID))
}

func containsUUID(ids []uuid.UUID, id uuid.UUID) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// TestSLAStore_StampBreaches pins the lost-update guard the design relies on:
// StampBreaches only ever fills a NULL breach column, never overwrites one
// already set, and never touches any column it does not own.
func TestSLAStore_StampBreaches(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	ss := slastore.New(q)
	us := userstore.New(q)
	cs := categorystore.New(q)
	ts := ticketstore.New(q)

	u := user.User{
		ID: uuid.New(), Email: "stamp@example.com", DisplayName: "Stamp",
		Role: user.RoleUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, us.Create(ctx, u))
	cat := category.Category{ID: uuid.New(), Name: "StampCat", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))
	newSt, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Millisecond)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2025, 701),
		Subject:        "Stamp test ticket",
		CategoryID:     cat.ID,
		Priority:       ticket.PriorityHigh,
		StatusID:       newSt.ID,
		ReporterUserID: &u.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, ts.Create(ctx, tk))

	p := sla.Policy{ID: uuid.New(), Name: "StampPolicy", ResponseTargetMin: 30, ResolutionTargetMin: 120}
	require.NoError(t, ss.CreatePolicy(ctx, p))
	require.NoError(t, ss.CreateRecord(ctx, sla.Record{TicketID: tk.ID, PolicyID: p.ID}))

	rec0, err := ss.GetRecord(ctx, tk.ID)
	require.NoError(t, err)

	// First stamp: response only.
	t1 := now.Add(10 * time.Minute)
	require.NoError(t, ss.StampBreaches(ctx, rec0.ID, &t1, nil))

	rec, err := ss.GetRecord(ctx, tk.ID)
	require.NoError(t, err)
	require.NotNil(t, rec.ResponseBreachedAt)
	require.True(t, t1.Equal(*rec.ResponseBreachedAt))
	require.Nil(t, rec.ResolutionBreachedAt)

	// A later stamp for both columns: the already-set response column must
	// not move, and the still-NULL resolution column must be filled in.
	t2 := now.Add(20 * time.Minute)
	require.NoError(t, ss.StampBreaches(ctx, rec0.ID, &t2, &t2))

	rec, err = ss.GetRecord(ctx, tk.ID)
	require.NoError(t, err)
	require.True(t, t1.Equal(*rec.ResponseBreachedAt), "response stamp must not move once set")
	require.NotNil(t, rec.ResolutionBreachedAt)
	require.True(t, t2.Equal(*rec.ResolutionBreachedAt))

	// The lost-update guard: a first_response_at written through UpdateRecord
	// (the request path) between two stamp calls must survive a later stamp.
	firstResp := now.Add(5 * time.Minute)
	rec.FirstResponseAt = &firstResp
	require.NoError(t, ss.UpdateRecord(ctx, rec))

	t3 := now.Add(30 * time.Minute)
	require.NoError(t, ss.StampBreaches(ctx, rec0.ID, &t3, &t3))

	rec, err = ss.GetRecord(ctx, tk.ID)
	require.NoError(t, err)
	require.NotNil(t, rec.FirstResponseAt, "a stamp call must not clear a field it does not own")
	require.True(t, firstResp.Equal(*rec.FirstResponseAt))
	require.True(t, t1.Equal(*rec.ResponseBreachedAt))
	require.True(t, t2.Equal(*rec.ResolutionBreachedAt))

	// Stamping a record id that is not a current sla_records row is refused,
	// so the caller knows its decision was not applied (#623).
	require.ErrorIs(t, ss.StampBreaches(ctx, uuid.New(), &t1, nil), sla.ErrRecordSuperseded)
}

// ── Admin store ──────────────────────────────────────────────────────────────

func TestAdminStore(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := adminstore.New(q)

	// Set and get a value.
	require.NoError(t, as.Set(ctx, "test_key", []byte(`"hello"`)))
	got, err := as.Get(ctx, "test_key")
	require.NoError(t, err)
	require.Equal(t, []byte(`"hello"`), got)

	// Upsert (overwrite).
	require.NoError(t, as.Set(ctx, "test_key", []byte(`"world"`)))
	got, err = as.Get(ctx, "test_key")
	require.NoError(t, err)
	require.Equal(t, []byte(`"world"`), got)

	// Missing key returns error.
	_, err = as.Get(ctx, "nonexistent_key")
	require.Error(t, err)

	// List.
	all, err := as.List(ctx)
	require.NoError(t, err)
	require.Contains(t, all, "test_key")
}

// ── Auth store ───────────────────────────────────────────────────────────────

func TestAuthStore_APIKeys(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())
	us := userstore.New(q)

	// Seed a user (FK).
	u := user.User{
		ID: uuid.New(), Email: "apikey@example.com", DisplayName: "APIKey User",
		Role: user.RoleStaff, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, us.Create(ctx, u))

	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	_ = raw

	k := auth.APIKey{
		ID:          uuid.New(),
		Name:        "test-key",
		HashedToken: hashed,
		UserID:      u.ID,
		Scopes:      scopeStringsForTest(),
		CreatedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateAPIKey(ctx, k, u.Role))

	got, err := as.GetByHash(ctx, hashed)
	require.NoError(t, err)
	require.Equal(t, k.ID, got.ID)
	require.Equal(t, k.Name, got.Name)

	// UpdateLastUsed.
	now := time.Now().UTC()
	require.NoError(t, as.UpdateLastUsed(ctx, k.ID, now))

	list, err := as.ListByUser(ctx, u.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, k.ID, list[0].ID)

	require.NoError(t, as.Delete(ctx, k.ID))
	_, err = as.GetByHash(ctx, hashed)
	require.ErrorIs(t, err, auth.ErrNotFound, "a key that is gone is not found, not a fault")
}

// created_by records who issued a key (#450): the owner for a key they made
// themselves, an administrator for one issued on their behalf. DeleteForUser is
// the self-service revoke; it must not be able to touch somebody else's key.
func TestAuthStore_APIKeys_CreatedByAndOwnerScopedDelete(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())
	us := userstore.New(q)

	mk := func(email string, role user.Role) user.User {
		u := user.User{
			ID: uuid.New(), Email: email, DisplayName: email,
			Role: role, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.NoError(t, us.Create(ctx, u))
		return u
	}
	owner := mk("owner-450@example.com", user.RoleStaff)
	other := mk("other-450@example.com", user.RoleStaff)
	admin := mk("admin-450@example.com", user.RoleAdmin)

	newKey := func(userID uuid.UUID, createdBy *uuid.UUID) auth.APIKey {
		_, hashed, err := auth.GenerateToken()
		require.NoError(t, err)
		k := auth.APIKey{
			ID: uuid.New(), Name: "k", HashedToken: hashed, UserID: userID,
			CreatedBy: createdBy, Scopes: []string{"tickets:read"},
			CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
		}
		require.NoError(t, as.CreateAPIKey(ctx, k, user.RoleStaff))
		return k
	}

	issued := newKey(owner.ID, &admin.ID)
	legacy := newKey(owner.ID, nil)

	got, err := as.GetByHash(ctx, issued.HashedToken)
	require.NoError(t, err)
	require.NotNil(t, got.CreatedBy)
	require.Equal(t, admin.ID, *got.CreatedBy)

	got, err = as.GetByHash(ctx, legacy.HashedToken)
	require.NoError(t, err)
	require.Nil(t, got.CreatedBy, "a key with no recorded issuer reads back as nil, not as the zero UUID")

	list, err := as.ListByUser(ctx, owner.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)

	withOwner, err := as.ListWithOwner(ctx, &issued.ID)
	require.NoError(t, err)
	require.Len(t, withOwner, 1)
	require.NotNil(t, withOwner[0].CreatedBy)
	require.Equal(t, admin.ID, *withOwner[0].CreatedBy)

	// Somebody else's key is "not found", the same answer as a key that does
	// not exist, and it is still there afterwards.
	err = as.DeleteForUser(ctx, issued.ID, other.ID)
	require.ErrorIs(t, err, auth.ErrNotFound)
	_, err = as.GetByHash(ctx, issued.HashedToken)
	require.NoError(t, err)

	require.NoError(t, as.DeleteForUser(ctx, issued.ID, owner.ID))
	_, err = as.GetByHash(ctx, issued.HashedToken)
	require.Error(t, err)
}

func TestAuthStore_OAuthClients(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	_, secret, err := auth.GenerateToken()
	require.NoError(t, err)

	c := auth.OAuthClient{
		ID:           uuid.New(),
		ClientID:     "client-test-001",
		HashedSecret: secret,
		Name:         "Test App",
		Scopes:       []string{"tickets:read"},
		CreatedAt:    time.Now().UTC().Truncate(time.Millisecond),
		UserID:       uuid.New(), // every client acts through a service user (#420)
	}
	require.NoError(t, as.CreateOAuthClient(ctx, c))

	list, err := as.ListOAuthClients(ctx)
	require.NoError(t, err)
	var found bool
	for _, cl := range list {
		if cl.ID == c.ID {
			found = true
		}
	}
	require.True(t, found)

	require.NoError(t, as.DeleteOAuthClient(ctx, c.ID))
	list, err = as.ListOAuthClients(ctx)
	require.NoError(t, err)
	for _, cl := range list {
		require.NotEqual(t, c.ID, cl.ID, "the client was not deleted")
	}
}

func TestAuthStore_Webhooks(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Secret:    "hmac-secret",
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, wh.URL, got.URL)

	wh.URL = "https://example.com/hook2"
	require.NoError(t, as.UpdateWebhook(ctx, wh))
	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, "https://example.com/hook2", got.URL)

	list, err := as.ListEnabledWebhooks(ctx)
	require.NoError(t, err)
	var found bool
	for _, w := range list {
		if w.ID == wh.ID {
			found = true
		}
	}
	require.True(t, found)

	require.NoError(t, as.DeleteWebhook(ctx, wh.ID))
	_, err = as.GetWebhook(ctx, wh.ID)
	require.Error(t, err)
}

func TestAuthStore_WebhookDelivery_NoneUntilRecorded(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Secret:    "secret",
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Nil(t, got.LastDelivery, "before any record, LastDelivery must be nil")

	list, err := as.ListWebhooks(ctx)
	require.NoError(t, err)
	for _, w := range list {
		if w.ID == wh.ID {
			require.Nil(t, w.LastDelivery, "ListWebhooks: LastDelivery must be nil before recorded")
		}
	}

	enabled, err := as.ListEnabledWebhooks(ctx)
	require.NoError(t, err)
	for _, w := range enabled {
		if w.ID == wh.ID {
			require.Nil(t, w.LastDelivery, "ListEnabledWebhooks: LastDelivery must be nil before recorded")
		}
	}
}

func TestAuthStore_WebhookDelivery_RecordedAndReadBackEverywhere(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Secret:    "secret",
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	t1 := time.Now().UTC().Truncate(time.Microsecond)
	d1 := authstore.WebhookDelivery{At: t1, Status: 503, Error: "http_status"}
	require.NoError(t, as.RecordWebhookDelivery(ctx, wh.ID, wh.URL, d1))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastDelivery)
	require.Equal(t, t1, got.LastDelivery.At)
	require.Equal(t, 503, got.LastDelivery.Status)
	require.Equal(t, "http_status", got.LastDelivery.Error)

	list, err := as.ListWebhooks(ctx)
	require.NoError(t, err)
	for _, w := range list {
		if w.ID == wh.ID {
			require.NotNil(t, w.LastDelivery)
			require.Equal(t, t1, w.LastDelivery.At)
			require.Equal(t, 503, w.LastDelivery.Status)
			require.Equal(t, "http_status", w.LastDelivery.Error)
		}
	}

	enabled, err := as.ListEnabledWebhooks(ctx)
	require.NoError(t, err)
	for _, w := range enabled {
		if w.ID == wh.ID {
			require.NotNil(t, w.LastDelivery)
			require.Equal(t, t1, w.LastDelivery.At)
			require.Equal(t, 503, w.LastDelivery.Status)
			require.Equal(t, "http_status", w.LastDelivery.Error)
		}
	}

	// Record a newer success, which should overwrite
	t2 := t1.Add(1 * time.Second)
	d2 := authstore.WebhookDelivery{At: t2, Status: 200, Error: ""}
	require.NoError(t, as.RecordWebhookDelivery(ctx, wh.ID, wh.URL, d2))

	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastDelivery)
	require.Equal(t, t2, got.LastDelivery.At)
	require.Equal(t, 200, got.LastDelivery.Status)
	require.Equal(t, "", got.LastDelivery.Error)
}

func TestAuthStore_WebhookDelivery_OlderAttemptDoesNotOverwriteNewer(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Secret:    "secret",
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	t1 := time.Now().UTC().Truncate(time.Microsecond)
	d1 := authstore.WebhookDelivery{At: t1.Add(10 * time.Second), Status: 500, Error: "http_status"}
	require.NoError(t, as.RecordWebhookDelivery(ctx, wh.ID, wh.URL, d1))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastDelivery)
	require.Equal(t, 500, got.LastDelivery.Status)

	// Try to record an older success, which should be rejected
	d2 := authstore.WebhookDelivery{At: t1, Status: 200, Error: ""}
	require.NoError(t, as.RecordWebhookDelivery(ctx, wh.ID, wh.URL, d2))

	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastDelivery)
	require.Equal(t, t1.Add(10*time.Second), got.LastDelivery.At, "older attempt must not overwrite newer one")
	require.Equal(t, 500, got.LastDelivery.Status)
	require.Equal(t, "http_status", got.LastDelivery.Error)
}

func TestAuthStore_WebhookDelivery_ResultForAnOldURLIsIgnored(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Secret:    "secret",
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	// Record with a different URL
	d := authstore.WebhookDelivery{At: time.Now().UTC(), Status: 503, Error: "http_status"}
	require.NoError(t, as.RecordWebhookDelivery(ctx, wh.ID, "https://example.com/old", d))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Nil(t, got.LastDelivery, "result for an old URL must not be stored")
}

func TestAuthStore_WebhookDelivery_URLChangeClearsItOtherEditsKeepIt(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Secret:    "secret",
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	// Record a delivery result
	t1 := time.Now().UTC().Truncate(time.Microsecond)
	d := authstore.WebhookDelivery{At: t1, Status: 503, Error: "http_status"}
	require.NoError(t, as.RecordWebhookDelivery(ctx, wh.ID, wh.URL, d))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastDelivery)

	// Update with same URL but different enabled/events/secret/format: result kept
	wh.Enabled = false
	wh.Events = []string{"ticket.updated"}
	wh.Secret = "newsecret"
	wh.PayloadFormat = "slack"
	require.NoError(t, as.UpdateWebhook(ctx, wh))

	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastDelivery, "result kept when other fields change")
	require.Equal(t, t1, got.LastDelivery.At)
	require.Equal(t, 503, got.LastDelivery.Status)

	// Update with different URL: result cleared
	wh.URL = "https://example.com/newhook"
	require.NoError(t, as.UpdateWebhook(ctx, wh))

	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Nil(t, got.LastDelivery, "result cleared when URL changes")
}

func TestAuthStore_WebhookDelivery_DeletedHookIsANoop(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	unknownID := uuid.New()
	d := authstore.WebhookDelivery{At: time.Now().UTC(), Status: 503, Error: "http_status"}
	// Recording against a deleted/unknown id should not error
	require.NoError(t, as.RecordWebhookDelivery(ctx, unknownID, "https://example.com/hook", d))
}

func TestMigration_WebhookLastDeliveryRefusesFreeText(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()

	ctx := context.Background()

	// set writes one column of a fresh row, in a transaction of its own: a
	// refused statement aborts the transaction it ran in.
	set := func(column string, value any) error {
		tx, err := db.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		id := uuid.New()
		_, err = tx.ExecContext(ctx, `INSERT INTO webhook_configs (id, url) VALUES ($1, $2)`, id, "https://example.com/hook")
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `UPDATE webhook_configs SET `+column+` = $1 WHERE id = $2`, value, id)
		return err
	}
	// Refused by the CHECK in particular (check_violation). Any error would
	// also pass for a misspelt column or a length limit standing in for it.
	requireCheckViolation := func(err error, what string) {
		t.Helper()
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr), "%s: expected a Postgres error, got: %v", what, err)
		require.Equal(t, "23514", pgErr.Code, "%s: expected check_violation, got: %v", what, err)
	}

	requireCheckViolation(set("last_delivery_error", "connection refused to https://x/tok"), "free-text error")
	requireCheckViolation(set("last_delivery_status", 42), "status 42")

	// Every class the dispatcher can record, read from the list it records
	// from, so a class added there without a migration fails here.
	for _, class := range append([]string{""}, notify.DeliveryErrors...) {
		require.NoError(t, set("last_delivery_error", class), "error class %q must be accepted", class)
	}
}

// A row inserted before the payload_format column existed — or by any code
// that still constructs the INSERT without it — must read back as "raw", not
// NULL and not an empty string, so nothing changes about how existing
// subscriptions are dispatched. The CHECK constraint is the last line of
// defense against a bad value that got past the admin handler's own check.
func TestMigration_WebhookPayloadFormatDefaultsToRawAndChecksValue(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()

	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()

	id := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO webhook_configs (id, url) VALUES ($1, $2)`,
		id, "https://example.com/hook")
	require.NoError(t, err)

	var format string
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT payload_format FROM webhook_configs WHERE id = $1`, id).Scan(&format))
	require.Equal(t, "raw", format,
		"a row inserted without payload_format must default to raw, not NULL")

	_, err = tx.ExecContext(ctx,
		`INSERT INTO webhook_configs (id, url, payload_format) VALUES ($1, $2, $3)`,
		uuid.New(), "https://example.com/hook2", "xml")
	require.Error(t, err,
		"the CHECK constraint must refuse a value outside raw|slack|teams|discord|jira")
}

// #413: a hook's ticket filter. '{}' is "no filter", so a hook inserted
// without one, as every hook before #413 was, keeps firing for every ticket.
// The CHECK refuses anything that is not an object.
func TestMigration_WebhookTicketFilterDefaultsToEmptyAndMustBeAnObject(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()

	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()

	id := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO webhook_configs (id, url) VALUES ($1, $2)`,
		id, "https://example.com/hook")
	require.NoError(t, err)

	var filter string
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT ticket_filter::text FROM webhook_configs WHERE id = $1`, id).Scan(&filter))
	require.JSONEq(t, `{}`, filter,
		"a row inserted without ticket_filter must read as no filter, not NULL or an array")

	// Each refusal runs in a savepoint: after one failed statement Postgres
	// aborts the whole transaction, so the second insert would fail for that
	// reason alone and the test would prove nothing about the second value.
	for _, bad := range []string{`'[]'::jsonb`, `'"critical"'::jsonb`} {
		_, err = tx.ExecContext(ctx, `SAVEPOINT bad_filter`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx,
			`INSERT INTO webhook_configs (id, url, ticket_filter) VALUES ($1, $2, `+bad+`)`,
			uuid.New(), "https://example.com/bad")
		require.ErrorContains(t, err, "violates check constraint",
			"the CHECK must refuse %s", bad)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT bad_filter`)
		require.NoError(t, err)
	}
}

// fullFilter is a filter with every kind of condition set and invert on, so a
// round trip that drops any part of it shows.
func fullFilter() notification.WebhookFilter {
	return notification.WebhookFilter{
		CategoryIDs: []uuid.UUID{uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000001"), uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000002")},
		Priorities:  []string{"critical"},
		GroupIDs:    []uuid.UUID{uuid.MustParse("bbbbbbbb-0000-0000-0000-000000000001")},
		Invert:      true,
	}
}

// Every read path returns the filter a create stored, and an update that sends
// the empty filter clears it.
func TestAuthStore_WebhookFilter_RoundTrips(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
		Filter:    fullFilter(),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, wh.Filter, got.Filter)

	list, err := as.ListWebhooks(ctx)
	require.NoError(t, err)
	require.Equal(t, wh.Filter, findWebhook(t, list, wh.ID).Filter)

	enabled, err := as.ListEnabledWebhooks(ctx)
	require.NoError(t, err)
	require.Equal(t, wh.Filter, findWebhook(t, enabled, wh.ID).Filter)

	wh.Filter = notification.WebhookFilter{}
	require.NoError(t, as.UpdateWebhook(ctx, wh))
	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.True(t, got.Filter.IsEmpty(), "an update with the empty filter must clear the stored one")
}

// A hook created with no filter reads back with none, and its JSON carries the
// empty filter with arrays, as the API promises.
func TestAuthStore_WebhookWithoutAFilterReadsBackEmpty(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:        uuid.New(),
		URL:       "https://example.com/hook",
		Events:    []string{"ticket.created"},
		Enabled:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.True(t, got.Filter.IsEmpty())

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"filter":{"category_ids":[],"priorities":[],"group_ids":[],"invert":false}`)
}

// #697: a hook's chat message layouts. '{}' is "every event as the format's
// default", so a hook inserted without any, as every hook before #697 was, keeps
// sending today's messages. The CHECK refuses anything that is not an object.
func TestMigration_MessageLayouts_DefaultEmptyObject(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()

	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()

	id := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO webhook_configs (id, url) VALUES ($1, $2)`,
		id, "https://example.com/hook")
	require.NoError(t, err)

	var layouts string
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT message_layouts::text FROM webhook_configs WHERE id = $1`, id).Scan(&layouts))
	require.JSONEq(t, `{}`, layouts,
		"a row inserted without message_layouts must read as no layouts, not NULL or an array")
}

func TestMigration_MessageLayouts_CheckRefusesNonObject(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()

	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()

	// Each refusal runs in a savepoint, as for the filter above.
	for _, bad := range []string{`'[]'::jsonb`, `'"subject"'::jsonb`, `'null'::jsonb`} {
		_, err = tx.ExecContext(ctx, `SAVEPOINT bad_layouts`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx,
			`INSERT INTO webhook_configs (id, url, message_layouts) VALUES ($1, $2, `+bad+`)`,
			uuid.New(), "https://example.com/bad")
		require.ErrorContains(t, err, "violates check constraint",
			"the CHECK must refuse %s", bad)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT bad_layouts`)
		require.NoError(t, err)
	}
}

func fullLayouts() notification.MessageLayouts {
	return notification.MessageLayouts{
		notification.EventTicketCreated: {Subject: false, Lines: []notification.MessageField{
			notification.FieldPriority, notification.FieldHolder, notification.FieldClassification}},
		notification.EventTicketReplied: {Subject: true, Lines: []notification.MessageField{notification.FieldReply}},
		notification.EventTicketClosed:  {Subject: true, Lines: []notification.MessageField{}},
	}
}

// Every read path returns the layouts a create stored, and an update that
// sends none clears them.
func TestAuthstore_WebhookMessageLayoutsRoundTrip(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	wh := authstore.WebhookConfig{
		ID:             uuid.New(),
		URL:            "https://example.com/hook",
		Events:         []string{"ticket.created"},
		Enabled:        true,
		CreatedAt:      time.Now().UTC().Truncate(time.Millisecond),
		PayloadFormat:  "slack",
		MessageLayouts: fullLayouts(),
	}
	require.NoError(t, as.CreateWebhook(ctx, wh))

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, wh.MessageLayouts, got.MessageLayouts)

	list, err := as.ListWebhooks(ctx)
	require.NoError(t, err)
	require.Equal(t, wh.MessageLayouts, findWebhook(t, list, wh.ID).MessageLayouts)

	enabled, err := as.ListEnabledWebhooks(ctx)
	require.NoError(t, err)
	require.Equal(t, wh.MessageLayouts, findWebhook(t, enabled, wh.ID).MessageLayouts)

	// A replacement replaces the whole map.
	wh.MessageLayouts = notification.MessageLayouts{notification.EventTicketAssigned: {Lines: []notification.MessageField{notification.FieldHolder}}}
	require.NoError(t, as.UpdateWebhook(ctx, wh))
	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, wh.MessageLayouts, got.MessageLayouts)

	wh.MessageLayouts = nil
	require.NoError(t, as.UpdateWebhook(ctx, wh))
	got, err = as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Empty(t, got.MessageLayouts, "an update with none must clear the stored ones")

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"message_layouts":{}`, "the API never sends null")
}

// A stored value that is an object but not layouts (written outside this
// application) reads as none, so the hook sends the default messages and is
// never broken by it. The dispatcher is told, to log it.
func TestAuthstore_UndecodableLayoutsReadAsDefault(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()

	ctx := context.Background()
	as := authstore.New(q).WithKey(webhookAtRestKey())

	id := uuid.New()
	require.NoError(t, as.CreateWebhook(ctx, authstore.WebhookConfig{
		ID: id, URL: "https://example.com/hook", Events: []string{"*"}, Enabled: true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond), PayloadFormat: "slack",
	}))
	// An object, so the CHECK passes, with the wrong shape inside.
	_, err := tx.ExecContext(ctx,
		`UPDATE webhook_configs SET message_layouts = '{"ticket.created": 5}'::jsonb WHERE id = $1`, id)
	require.NoError(t, err)

	got, err := as.GetWebhook(ctx, id)
	require.NoError(t, err, "an unreadable layout must not fail the read")
	require.Empty(t, got.MessageLayouts)
	require.True(t, got.LayoutsUnreadable)
	require.Equal(t, "slack", got.PayloadFormat)

	list, err := as.ListWebhooks(ctx)
	require.NoError(t, err)
	require.True(t, findWebhook(t, list, id).LayoutsUnreadable)
}

// findWebhook returns the hook with id from list, failing the test if absent.
func findWebhook(t *testing.T, list []authstore.WebhookConfig, id uuid.UUID) authstore.WebhookConfig {
	t.Helper()
	for _, w := range list {
		if w.ID == id {
			return w
		}
	}
	require.FailNow(t, "webhook not in list", "id %s", id)
	return authstore.WebhookConfig{}
}

// ── Audit store ──────────────────────────────────────────────────────────────

func TestAuditStore(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	aus := auditstore.New(q)

	entityID := uuid.New()
	e := audit.Entry{
		ID:         uuid.New(),
		ActorID:    nil,
		EntityType: "ticket",
		EntityID:   entityID,
		Action:     "created",
		After:      map[string]any{"subject": "Test"},
	}
	require.NoError(t, aus.Create(ctx, e))

	// Second entry for pagination test.
	e2 := audit.Entry{
		ID:         uuid.New(),
		ActorID:    nil,
		EntityType: "ticket",
		EntityID:   entityID,
		Action:     "status_changed",
	}
	require.NoError(t, aus.Create(ctx, e2))

	entries, err := aus.ListByEntity(ctx, "ticket", entityID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 2)

	// Pagination: offset 1 returns only 1 entry.
	entries, err = aus.ListByEntity(ctx, "ticket", entityID, 10, 1)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

// TestAuditStore_Search covers the admin-wide view's query: every Filter
// field narrows the result independently, and the total count reflects the
// filter, not the page.
//
// Every case filters by one of the two actors created for this test, rather
// than asserting an absolute count with no filter at all — TxQueries
// isolates writes between tests, but not from rows this database already
// holds outside any test's transaction, and this suite is also run against a
// long-lived database (see scripts/test-db.sh's "test" mode), not only a
// fresh one per run.
func TestAuditStore_Search(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	aus := auditstore.New(q)
	us := userstore.New(q)

	actor := seedTestUser(t, ctx, us, "audit-search-actor")
	otherActor := seedTestUser(t, ctx, us, "audit-search-other-actor")
	ticketID := uuid.New()
	userID := uuid.New()

	require.NoError(t, aus.Create(ctx, audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "ticket", EntityID: ticketID, Action: "resolved",
	}))
	require.NoError(t, aus.Create(ctx, audit.Entry{
		ID: uuid.New(), ActorID: &otherActor, EntityType: "ticket", EntityID: ticketID, Action: "closed",
	}))
	require.NoError(t, aus.Create(ctx, audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "user", EntityID: userID, Action: "mfa_reset",
	}))

	cases := []struct {
		name   string
		filter audit.Filter
		want   int
	}{
		{name: "actor narrows to everything they did", filter: audit.Filter{ActorID: &actor}, want: 2},
		{name: "actor and entity type both apply", filter: audit.Filter{ActorID: &actor, EntityType: "ticket"}, want: 1},
		{name: "actor and action both apply", filter: audit.Filter{ActorID: &actor, Action: "mfa_reset"}, want: 1},
		{name: "actor and q both apply, matching entity_type", filter: audit.Filter{ActorID: &actor, Q: "tick"}, want: 1},
		{name: "actor and q both apply, matching action", filter: audit.Filter{ActorID: &actor, Q: "reset"}, want: 1},
		{name: "an actor with no entries matches nothing", filter: audit.Filter{ActorID: ptrUUID(uuid.New())}, want: 0},
		{name: "the other actor's own entry", filter: audit.Filter{ActorID: &otherActor}, want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pg, err := aus.Search(ctx, tc.filter, 10, 0)
			got, total := pg.Entries, pg.Total
			require.NoError(t, err)
			require.Equal(t, tc.want, total)
			require.Len(t, got, tc.want)
		})
	}

	// The total reflects the filter, not the page: this actor has 2 entries,
	// the page is capped to 1, and the count must still say 2.
	pg, err := aus.Search(ctx, audit.Filter{ActorID: &actor}, 1, 0)
	got, total := pg.Entries, pg.Total
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, got, 1)
}

// TestAuditStore_Search_DateRange covers From/To, which the table-driven
// case above can't: it needs entries whose only difference is time, and the
// harness writes CreatedAt as time.Now() on every Create. Scoped to this
// test's own actor for the same reason as TestAuditStore_Search.
func TestAuditStore_Search_DateRange(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	aus := auditstore.New(q)
	us := userstore.New(q)

	actor := seedTestUser(t, ctx, us, "audit-daterange-actor")
	require.NoError(t, aus.Create(ctx, audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "ticket", EntityID: uuid.New(), Action: "created",
	}))
	byThisActor := audit.Filter{ActorID: &actor}

	now := time.Now()
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)

	f := byThisActor
	f.From, f.To = &past, &future
	pg, err := aus.Search(ctx, f, 10, 0)
	total := pg.Total
	require.NoError(t, err)
	require.Equal(t, 1, total, "entry created just now must fall inside a window that spans an hour either side")

	f = byThisActor
	f.From = &future
	pg, err = aus.Search(ctx, f, 10, 0)
	total = pg.Total
	require.NoError(t, err)
	require.Equal(t, 0, total, "a From set an hour in the future must exclude an entry created now")

	f = byThisActor
	f.To = &past
	pg, err = aus.Search(ctx, f, 10, 0)
	total = pg.Total
	require.NoError(t, err)
	require.Equal(t, 0, total, "a To set an hour in the past must exclude an entry created now")
}

func TestAuditStore_DeleteOlderThan(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()

	ctx := context.Background()
	aus := auditstore.New(q)
	us := userstore.New(q)

	actor := seedTestUser(t, ctx, us, "audit-retention-actor")

	// aus.Create always stamps CreatedAt as time.Now(), so the "old" entry is
	// written directly through the same transaction's Queries instead, with
	// an explicit CreatedAt — the one field Create won't let a caller set.
	oldID, newID := uuid.New(), uuid.New()
	require.NoError(t, q.CreateAuditEntry(ctx, dbgen.CreateAuditEntryParams{
		ID: oldID, ActorID: uuid.NullUUID{UUID: actor, Valid: true},
		EntityType: "ticket", EntityID: uuid.New(), Action: "created",
		CreatedAt: time.Now().AddDate(0, 0, -400),
	}))
	require.NoError(t, aus.Create(ctx, audit.Entry{
		ID: newID, ActorID: &actor, EntityType: "ticket", EntityID: uuid.New(), Action: "created",
	}))

	cutoff := time.Now().AddDate(0, 0, -365)
	n, err := aus.DeleteOlderThan(ctx, cutoff)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, int64(1), "must delete at least the one entry this test planted before the cutoff")

	// Scoped to this actor rather than the deleted count above, since a
	// shared long-lived test database may hold other rows past the cutoff —
	// what must hold regardless is that THIS test's old entry is gone and
	// its new one is not.
	pg, err := aus.Search(ctx, audit.Filter{ActorID: &actor}, 10, 0)
	remaining, total := pg.Entries, pg.Total
	require.NoError(t, err)
	require.Equal(t, 1, total, "only this actor's entry older than the cutoff should be gone")
	require.Len(t, remaining, 1)
	require.Equal(t, newID, remaining[0].ID)
}

// seedTestUser creates a minimal staff user for FK-constrained tests
// (audit_log.actor_id references users.id) and returns its ID. The email is
// randomised so repeated runs against a long-lived database never collide.
func seedTestUser(t *testing.T, ctx context.Context, us *userstore.Store, label string) uuid.UUID {
	t.Helper()
	u := user.User{
		ID:          uuid.New(),
		Email:       label + "-" + uuid.New().String() + "@test.local",
		DisplayName: label,
		Role:        user.RoleStaff,
		CreatedAt:   time.Now().UTC().Truncate(time.Millisecond),
		UpdatedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, us.Create(ctx, u))
	return u.ID
}

func ptrUUID(u uuid.UUID) *uuid.UUID { return &u }

func prio(p ticket.Priority) *ticket.Priority { return &p }

// scopeStringsForTest is every scope, spelled out. There is no wildcard.
func scopeStringsForTest() []string {
	all := auth.All()
	out := make([]string, len(all))
	for i, s := range all {
		out[i] = s.String()
	}
	return out
}
