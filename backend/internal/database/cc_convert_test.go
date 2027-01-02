package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// convertFixture is a guest-submitted ticket with a copy row for an address
// that has no account yet, and the service that converts copy rows.
type convertFixture struct {
	db     *testutil.DB
	ts     *ticketstore.Store
	svc    *ticket.Service
	tk     ticket.Ticket
	acctID uuid.UUID
}

func newConvertFixture(t *testing.T) convertFixture {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()

	cat := category.Category{ID: uuid.New(), Name: "Convert " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, categorystore.New(db.Queries).CreateCategory(ctx, cat))
	ts := ticketstore.New(db.Queries)
	st, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)
	guest := "guest-" + uuid.NewString()[:8] + "@example.test"
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: ticket.TrackingNumber("CV-" + uuid.NewString()[:8]),
		Subject: "Convert", Description: "Convert", CategoryID: cat.ID, Priority: ticket.PriorityLow,
		StatusID: st.ID, GuestEmail: &guest, GuestName: "Ada",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, ts.Create(ctx, tk))

	svc := ticket.NewService(ts, ts, notification.Noop{}, auditstore.New(db.Queries),
		txrunner.New(db.SQL, nil, nil), nil)
	svc.SetCCDeps(ticket.CCDeps{AllowedDomains: func(context.Context) ([]string, error) { return nil, nil }})

	return convertFixture{db: db, ts: ts, svc: svc, tk: tk, acctID: uuid.New()}
}

// addAccount creates a live user-role account whose current address is email.
func (f convertFixture) addAccount(t *testing.T, email string) {
	t.Helper()
	_, err := f.db.SQL.ExecContext(context.Background(),
		`INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Pat', 'user')`, f.acctID, email)
	require.NoError(t, err)
}

// TestConvert_MergeRepointsTokens: the account already holds a linked copy row
// on the ticket under an older address. Its email-only row for the current
// address merges into that row: the old row is deleted, its link is re-pointed
// to the surviving row and revoked, so the old link leads to the ticket through
// /me/cc-link and no longer works as a guest link.
func TestConvert_MergeRepointsTokens(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	current := "pat-" + f.acctID.String() + "@example.test"
	older := "old-" + f.acctID.String() + "@example.test"
	f.addAccount(t, current)

	linked := ccRowFor(f.tk.ID, older)
	linked.UserID = uuid.NullUUID{UUID: f.acctID, Valid: true}
	_, err := f.ts.InsertCC(ctx, linked)
	require.NoError(t, err)

	emailOnly := ccRowFor(f.tk.ID, current)
	_, err = f.ts.UpsertCC(ctx, emailOnly)
	require.NoError(t, err)
	exp := time.Now().Add(time.Hour)
	require.NoError(t, f.ts.CreateCCGuestToken(ctx, uuid.New(), f.tk.ID, emailOnly.ID, "cc-email-only", exp))

	n, err := f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, current, ticket.ConvertedByOIDC)
	require.NoError(t, err)
	require.Equal(t, 1, n)

	rows, err := f.ts.ListCCs(ctx, f.tk.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1, "the email-only row is merged away")
	require.Equal(t, linked.ID, rows[0].ID)

	var cc uuid.UUID
	var revoked bool
	require.NoError(t, f.db.SQL.QueryRowContext(ctx,
		`SELECT cc_id, revoked_at IS NOT NULL FROM guest_access_tokens WHERE token_hash = $1`,
		"cc-email-only").Scan(&cc, &revoked))
	require.Equal(t, linked.ID, cc, "the old token is re-pointed to the surviving row")
	require.True(t, revoked, "the re-pointed token is revoked")

	_, _, err = f.ts.TicketAndCCByGuestToken(ctx, "cc-email-only")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "a revoked link resolves to nothing")
}

// TestConvert_LocksOnlyCCRows: the conversion's read of the email-only rows
// takes row locks on ticket_ccs and on nothing else, so it cannot wait on a
// ticket lock (the reset path converts without locking the users row, and a
// ticket write must not queue behind a proof).
func TestConvert_LocksOnlyCCRows(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	addr := "lock-" + uuid.NewString()[:8] + "@example.test"
	emailOnly := ccRowFor(f.tk.ID, addr)
	_, err := f.ts.UpsertCC(ctx, emailOnly)
	require.NoError(t, err)

	tx, err := f.db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	rows, err := ticketstore.New(f.db.Queries.WithTx(tx)).EmailOnlyCCsForUpdate(ctx, addr)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	var one int
	require.NoError(t, f.db.SQL.QueryRowContext(ctx,
		`SELECT 1 FROM tickets WHERE id = $1 FOR UPDATE NOWAIT`, f.tk.ID).Scan(&one),
		"the ticket row is not locked by the conversion")
	require.Error(t, f.db.SQL.QueryRowContext(ctx,
		`SELECT 1 FROM ticket_ccs WHERE id = $1 FOR UPDATE NOWAIT`, emailOnly.ID).Scan(&one),
		"the copy row is locked by the conversion")
}

// TestConvert_AuditsEachConvertedRow: each row that converts writes one
// cc_linked entry, as the converted account, with the proof and whether the
// row merged.
func TestConvert_AuditsEachConvertedRow(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	current := "audit-" + f.acctID.String() + "@example.test"
	f.addAccount(t, current)
	emailOnly := ccRowFor(f.tk.ID, current)
	_, err := f.ts.UpsertCC(ctx, emailOnly)
	require.NoError(t, err)

	n, err := f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, current, ticket.ConvertedBySignup)
	require.NoError(t, err)
	require.Equal(t, 1, n)

	entries, err := auditstore.New(f.db.Queries).ListByEntity(ctx, "ticket", f.tk.ID, 100, 0)
	require.NoError(t, err)
	var found bool
	for _, e := range entries {
		if e.Action != "cc_linked" {
			continue
		}
		found = true
		require.NotNil(t, e.ActorID)
		require.Equal(t, f.acctID, *e.ActorID)
		require.Equal(t, emailOnly.ID.String(), e.After["cc_id"])
		require.Equal(t, false, e.After["merged"])
		require.Equal(t, "signup", e.After["cc_linked_via"])
	}
	require.True(t, found, "a cc_linked entry is written")
}

// ccRowFor is a requester-added copy row that can reply, as the requester's own
// add writes it.
func ccRowFor(ticketID uuid.UUID, email string) ticketstore.CC {
	return ticketstore.CC{ID: uuid.New(), TicketID: ticketID, Email: email,
		AddedBy: "requester", CanReply: true}
}

// TestConvert_RequesterRowIsDeleted: the account is the ticket's requester, so
// its email-only copy row merges away with its links. The requester reaches the
// ticket without a copy, and the row and its links go.
func TestConvert_RequesterRowIsDeleted(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	current := "req-" + f.acctID.String() + "@example.test"
	f.addAccount(t, current)
	_, err := f.db.SQL.ExecContext(ctx, `UPDATE tickets SET reporter_user_id = $1 WHERE id = $2`, f.acctID, f.tk.ID)
	require.NoError(t, err)

	emailOnly := ccRowFor(f.tk.ID, current)
	_, err = f.ts.UpsertCC(ctx, emailOnly)
	require.NoError(t, err)
	require.NoError(t, f.ts.CreateCCGuestToken(ctx, uuid.New(), f.tk.ID, emailOnly.ID, "cc-requester", time.Now().Add(time.Hour)))

	n, err := f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, current, ticket.ConvertedByPasswordReset)
	require.NoError(t, err)
	require.Equal(t, 1, n)

	rows, err := f.ts.ListCCs(ctx, f.tk.ID)
	require.NoError(t, err)
	require.Empty(t, rows, "the requester's row is merged away")
	_, _, err = f.ts.TicketAndCCByGuestToken(ctx, "cc-requester")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "its links go with it")
}

// An allowed-domain list that cannot be read converts nothing: the answer is
// the read's error, no row converts, and no cc_linked entry is written. Once
// the list reads again, the same proof converts the row (F7).
func TestConvertEmailOnlyCCs_AnUnreadableDomainListConvertsNothing(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	current := "domains-" + f.acctID.String() + "@example.test"
	f.addAccount(t, current)
	_, err := f.ts.UpsertCC(ctx, ccRowFor(f.tk.ID, current))
	require.NoError(t, err)

	fault := errors.New("connection refused")
	f.svc.SetCCDeps(ticket.CCDeps{AllowedDomains: func(context.Context) ([]string, error) { return nil, fault }})
	n, err := f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, current, ticket.ConvertedBySignup)
	require.ErrorIs(t, err, fault)
	require.Equal(t, 0, n)

	entries, err := auditstore.New(f.db.Queries).ListByEntity(ctx, "ticket", f.tk.ID, 100, 0)
	require.NoError(t, err)
	for _, e := range entries {
		require.NotEqual(t, "cc_linked", e.Action, "a refused conversion writes no audit entry")
	}

	f.svc.SetCCDeps(ticket.CCDeps{AllowedDomains: func(context.Context) ([]string, error) { return nil, nil }})
	n, err = f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, current, ticket.ConvertedBySignup)
	require.NoError(t, err)
	require.Equal(t, 1, n, "the row is still email-only, so a healthy read converts it")
}

// An address off the allowed-domain list never converts a copy, whatever proof
// asked. A SAML or OIDC sign-in is refused off the list before it gets here, so
// this is the conversion's own line, held on its own: it is what stops a copy
// for any proof that reaches it with an address the list does not admit.
func TestConvertEmailOnlyCCs_AnAddressOffTheDomainListConvertsNothing(t *testing.T) {
	f := newConvertFixture(t)
	ctx := context.Background()
	current := "off-list-" + f.acctID.String() + "@example.test"
	f.addAccount(t, current)
	_, err := f.ts.UpsertCC(ctx, ccRowFor(f.tk.ID, current))
	require.NoError(t, err)

	f.svc.SetCCDeps(ticket.CCDeps{AllowedDomains: func(context.Context) ([]string, error) { return []string{"elsewhere.test"}, nil }})
	n, err := f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, current, ticket.ConvertedBySAML)
	require.NoError(t, err)
	require.Equal(t, 0, n, "the list does not admit the address")

	f.svc.SetCCDeps(ticket.CCDeps{AllowedDomains: func(context.Context) ([]string, error) { return []string{"example.test"}, nil }})
	n, err = f.svc.ConvertEmailOnlyCCs(ctx, f.acctID, current, ticket.ConvertedBySAML)
	require.NoError(t, err)
	require.Equal(t, 1, n, "the control: a list that admits it converts the row")
}
