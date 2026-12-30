package ticketstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// newAccountTicket creates a ticket whose requester is the account reporter,
// in status name (the status's own id is looked up). It is the #857 fixture:
// the requester columns are the only ones these tests care about.
func newAccountTicket(t *testing.T, q *dbgen.Queries, reporter uuid.UUID, status string) (*ticketstore.Store, ticket.Ticket) {
	t.Helper()
	ctx := context.Background()
	ts := ticketstore.New(q)
	cat := category.Category{ID: uuid.New(), Name: "RQ " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, categorystore.New(q).CreateCategory(ctx, cat))
	st, err := ts.GetStatusByName(ctx, status)
	require.NoError(t, err)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: ticket.TrackingNumber("RQ-" + uuid.NewString()[:8]),
		Subject: "Requester", Description: "Requester", CategoryID: cat.ID, Priority: ticket.PriorityLow,
		StatusID: st.ID, ReporterUserID: &reporter,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, ts.Create(ctx, tk))
	return ts, tk
}

// newRequesterUser creates an ordinary requester account.
func newRequesterUser(t *testing.T, q *dbgen.Queries, label string) user.User {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Millisecond)
	u := user.User{ID: uuid.New(), Email: label + "-" + uuid.NewString()[:8] + "@test.local",
		DisplayName: label, Role: user.RoleUser, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, userstore.New(q).Create(context.Background(), u))
	return u
}

func TestStore_UpdateRequester_RoundTrip(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	first := newRequesterUser(t, db.Queries, "first")
	second := newRequesterUser(t, db.Queries, "second")
	const guest = "ann@example.test"

	cases := []struct {
		name     string
		fromUser bool // the ticket starts on account first; otherwise on guest
		to       ticket.Requester
	}{
		{name: "account to account", fromUser: true, to: ticket.Requester{UserID: &second.ID}},
		{name: "account to guest", fromUser: true, to: ticket.Requester{GuestEmail: ptrString(guest), GuestName: "Ann Lee", GuestPhone: "+1 555 0100"}},
		{name: "guest to account", fromUser: false, to: ticket.Requester{UserID: &second.ID}},
		{name: "guest to guest", fromUser: false, to: ticket.Requester{GuestEmail: ptrString("bo@example.test"), GuestName: "Bo"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				ts *ticketstore.Store
				tk ticket.Ticket
			)
			if tc.fromUser {
				ts, tk = newAccountTicket(t, db.Queries, first.ID, ticket.StatusNameNew)
			} else {
				ts, tk = newGuestRequesterTicket(t, db.Queries, guest)
			}
			at := time.Now().UTC().Truncate(time.Millisecond)
			require.NoError(t, ts.UpdateRequester(ctx, tk.ID, tc.to, at))

			got, err := ts.GetByID(ctx, tk.ID)
			require.NoError(t, err)
			if tc.to.UserID != nil {
				require.NotNil(t, got.ReporterUserID)
				require.Equal(t, *tc.to.UserID, *got.ReporterUserID)
				require.Nil(t, got.GuestEmail, "an account target clears the guest address")
				require.Empty(t, got.GuestName)
				require.Empty(t, got.GuestPhone)
			} else {
				require.Nil(t, got.ReporterUserID, "a guest target clears the account")
				require.NotNil(t, got.GuestEmail)
				require.Equal(t, *tc.to.GuestEmail, *got.GuestEmail)
				require.Equal(t, tc.to.GuestName, got.GuestName)
				require.Equal(t, tc.to.GuestPhone, got.GuestPhone)
			}
			require.True(t, got.UpdatedAt.Equal(at), "updated_at is the change's instant")
		})
	}
}

func ptrString(s string) *string { return &s }

// newGuestRequesterTicket is a guest-submitted ticket for the guest address.
func newGuestRequesterTicket(t *testing.T, q *dbgen.Queries, email string) (*ticketstore.Store, ticket.Ticket) {
	t.Helper()
	ctx := context.Background()
	ts := ticketstore.New(q)
	cat := category.Category{ID: uuid.New(), Name: "RG " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, categorystore.New(q).CreateCategory(ctx, cat))
	st, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: ticket.TrackingNumber("RG-" + uuid.NewString()[:8]),
		Subject: "Guest", Description: "Guest", CategoryID: cat.ID, Priority: ticket.PriorityLow,
		StatusID: st.ID, GuestEmail: &email, GuestName: "Ann", GuestPhone: "",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, ts.Create(ctx, tk))
	return ts, tk
}

// The table's CHECK constraint (ticket_reporter_or_guest) holds under the new
// write path: a row with neither an account nor a guest address is refused by
// the database, so no store method can produce one by mistake.
func TestStore_RequesterCheckRefusesNeitherColumn(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	reporter := newRequesterUser(t, db.Queries, "check")
	ts, tk := newAccountTicket(t, db.Queries, reporter.ID, ticket.StatusNameNew)

	err := db.Queries.UpdateTicketRequester(ctx, dbgen.UpdateTicketRequesterParams{
		ID:        tk.ID,
		UpdatedAt: time.Now().UTC(),
	})
	var pgErr *pgconn.PgError
	require.True(t, errors.As(err, &pgErr), "both columns NULL must be refused by the database, got %v", err)
	require.Equal(t, "23514", pgErr.Code, "SQLSTATE 23514 is a check constraint violation")
	require.Equal(t, "ticket_reporter_or_guest", pgErr.ConstraintName)

	got, err := ts.GetByID(ctx, tk.ID)
	require.NoError(t, err)
	require.NotNil(t, got.ReporterUserID, "the refused write left the row as it was")
}

func TestStore_IsRequesterUser(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts := ticketstore.New(db.Queries)
	users := userstore.New(db.Queries)

	live := newRequesterUser(t, db.Queries, "live")
	deleted := newRequesterUser(t, db.Queries, "deleted")
	require.NoError(t, users.SoftDelete(ctx, deleted.ID))
	disabled := newRequesterUser(t, db.Queries, "disabled")
	require.NoError(t, users.Disable(ctx, disabled.ID))
	svc := newRequesterUser(t, db.Queries, "svc")
	_, err := db.SQL.ExecContext(ctx, `UPDATE users SET service_account = TRUE WHERE id = $1`, svc.ID)
	require.NoError(t, err)

	cases := []struct {
		name string
		id   uuid.UUID
		want bool
	}{
		{"a live requester", live.ID, true},
		{"a deleted account", deleted.ID, false},
		{"a disabled account", disabled.ID, false},
		{"a service account", svc.ID, false},
		{"no account at all", uuid.New(), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ts.IsRequesterUser(ctx, tc.id)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// A Closed ticket's guest links are revoked by a change of requester, and a
// copy's own link is not: the copy is still a recipient of the ticket.
func TestStore_DeleteGuestTokensForTicket_ClosedTicket(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newGuestRequesterTicket(t, db.Queries, "closed@example.test")
	closed, err := ts.GetStatusByName(ctx, ticket.StatusNameClosed)
	require.NoError(t, err)
	tk.StatusID = closed.ID
	require.NoError(t, ts.Update(ctx, tk))

	cc := ccRow(tk.ID, "copy@example.test", ccFlags{canReply: true})
	_, err = ts.UpsertCC(ctx, cc)
	require.NoError(t, err)
	exp := time.Now().Add(time.Hour)
	require.NoError(t, ts.CreateGuestToken(ctx, uuid.New(), tk.ID, "guest-link", exp))
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "copy-link", exp))

	require.NoError(t, ts.DeleteGuestTokensForTicket(ctx, tk.ID, time.Time{}))

	_, _, err = ts.TicketAndCCByGuestToken(ctx, "guest-link")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "the guest's link on a Closed ticket is revoked")
	_, got, err := ts.TicketAndCCByGuestToken(ctx, "copy-link")
	require.NoError(t, err, "the copy's link survives")
	require.Equal(t, cc.ID, got.UUID)
}
