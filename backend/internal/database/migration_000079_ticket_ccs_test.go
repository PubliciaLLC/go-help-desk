package database_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration079Up   = "migrations/000079_ticket_ccs.up.sql"
	migration079Down = "migrations/000079_ticket_ccs.down.sql"
)

// ccTx runs migration 000079's constraints in a transaction on a database of
// the test's own. Every refused statement runs under a savepoint, so one test
// can assert many refusals in one transaction.
type ccTx struct {
	t   *testing.T
	ctx context.Context
	tx  *sql.Tx
}

// openCCTx migrates a database of its own (000079 included) and opens the
// transaction the test works in. The transaction is rolled back at the end.
func openCCTx(t *testing.T) (ccTx, func()) {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	return ccTx{t: t, ctx: ctx, tx: tx}, func() {
		_ = tx.Rollback()
		closeDB()
	}
}

func (c ccTx) refused(msg, stmt string, args ...any) {
	c.t.Helper()
	_, err := c.tx.ExecContext(c.ctx, `SAVEPOINT s`)
	require.NoError(c.t, err)
	_, err = c.tx.ExecContext(c.ctx, stmt, args...)
	require.Error(c.t, err, msg)
	_, err = c.tx.ExecContext(c.ctx, `ROLLBACK TO SAVEPOINT s`)
	require.NoError(c.t, err)
}

func (c ccTx) must(stmt string, args ...any) {
	c.t.Helper()
	_, err := c.tx.ExecContext(c.ctx, stmt, args...)
	require.NoError(c.t, err, stmt)
}

func (c ccTx) count(query string, args ...any) (n int) {
	c.t.Helper()
	require.NoError(c.t, c.tx.QueryRowContext(c.ctx, query, args...).Scan(&n))
	return n
}

func (c ccTx) tableExists(table string) (ok bool) {
	c.t.Helper()
	require.NoError(c.t, c.tx.QueryRowContext(c.ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&ok))
	return ok
}

func (c ccTx) newUser(email string) uuid.UUID {
	c.t.Helper()
	id := uuid.New()
	c.must(`INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'U', 'user')`, id, email)
	return id
}

func (c ccTx) newTicket() uuid.UUID {
	c.t.Helper()
	cat := uuid.New()
	c.must(`INSERT INTO categories (id, name) VALUES ($1, 'CC')`, cat)
	id := uuid.New()
	c.must(`INSERT INTO tickets (id, tracking_number, subject, category_id, status_id, guest_email, description_format, source_channel)
		VALUES ($1, $2, 'x', $3, (SELECT id FROM statuses LIMIT 1), 'g@example.test', 'plain', 'web')`,
		id, "CC-"+id.String(), cat)
	return id
}

const insertCC = `INSERT INTO ticket_ccs (id, ticket_id, email, user_id, added_by, can_reply, staff_grant)
	VALUES ($1, $2, $3, $4, $5, $6, $7)`

// newCC inserts a CC row. user is nil for an email-only address.
func (c ccTx) newCC(ticket uuid.UUID, user *uuid.UUID, email, addedBy string, canReply, staffGrant bool) uuid.UUID {
	c.t.Helper()
	id := uuid.New()
	var uid any
	if user != nil {
		uid = *user
	}
	c.must(insertCC, id, ticket, email, uid, addedBy, canReply, staffGrant)
	return id
}

// TestMigration000079_UpDownUp checks that 000079 goes down and up again, and
// that the down removes what it cannot keep: a CC's link token. A guest's
// token survives the round trip.
func TestMigration000079_UpDownUp(t *testing.T) {
	c, done := openCCTx(t)
	defer done()

	ticket := c.newTicket()
	user := c.newUser("cc-up@example.com")
	cc := c.newCC(ticket, &user, "cc-up@example.com", "requester", true, false)
	guest := uuid.New()
	c.must(`INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at) VALUES ($1, $2, $3, now() + interval '1 day')`,
		guest, ticket, strings.Repeat("a", 64))
	ccToken := uuid.New()
	c.must(`INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at, cc_id) VALUES ($1, $2, $3, now() + interval '1 day', $4)`,
		ccToken, ticket, strings.Repeat("b", 64), cc)

	execMigrationFile(t, c.ctx, c.tx, migration079Down, nil)
	require.False(t, c.tableExists("ticket_ccs"), "ticket_ccs is gone after down")
	require.False(t, c.tableExists("ticket_cc_optouts"), "ticket_cc_optouts is gone after down")
	require.Zero(t, c.count(`SELECT count(*) FROM guest_access_tokens WHERE id = $1`, ccToken),
		"a CC's token is deleted by down: it would otherwise become a working guest link")
	require.Equal(t, 1, c.count(`SELECT count(*) FROM guest_access_tokens WHERE id = $1`, guest),
		"a guest's token survives down")

	execMigrationFile(t, c.ctx, c.tx, migration079Up, nil)
	require.True(t, c.tableExists("ticket_ccs"))
	require.True(t, c.tableExists("ticket_cc_optouts"))
	require.Zero(t, c.count(`SELECT count(*) FROM ticket_ccs`), "up again starts empty")
	require.Equal(t, 1, c.count(`SELECT count(*) FROM guest_access_tokens WHERE id = $1`, guest),
		"the guest's token is still there after up")
	var byCC string
	require.NoError(t, c.tx.QueryRowContext(c.ctx,
		`SELECT column_default || ' ' || is_nullable FROM information_schema.columns
		 WHERE table_name = 'ticket_replies' AND column_name = 'by_cc'`).Scan(&byCC))
	require.Equal(t, "false NO", byCC, "ticket_replies.by_cc is NOT NULL DEFAULT false")

	// The up leaves a schema that works: a CC row can be written again.
	c.newCC(c.newTicket(), nil, "after@example.com", "requester", true, false)
}

func TestMigration000079_ChecksRefuseAStaffRowWithoutGrant(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticket := c.newTicket()

	c.refused("a staff-added row with no staff grant", insertCC, uuid.New(), ticket, "s@example.com", nil, "staff", true, false)
	c.newCC(ticket, nil, "staff-ok@example.com", "staff", true, true)
	c.newCC(ticket, nil, "requester-ok@example.com", "requester", true, false)
}

func TestMigration000079_ChecksRefuseReadOnlyWithoutGrant(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticket := c.newTicket()

	c.refused("a read-only row the requester made", insertCC, uuid.New(), ticket, "r@example.com", nil, "requester", false, false)
	c.refused("a read-only row with no grant, staff-added", insertCC, uuid.New(), ticket, "r2@example.com", nil, "staff", false, false)
	c.newCC(ticket, nil, "readonly@example.com", "staff", false, true)
	c.newCC(ticket, nil, "writer@example.com", "requester", true, false)
}

func TestMigration000079_CompositeFKRefusesACCLinkToAnotherTicket(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticketA := c.newTicket()
	ticketB := c.newTicket()
	cc := c.newCC(ticketA, nil, "fk@example.com", "requester", true, false)

	const insertToken = `INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at, cc_id)
		VALUES ($1, $2, $3, now() + interval '1 day', $4)`
	c.refused("a CC token on another ticket", insertToken, uuid.New(), ticketB, strings.Repeat("c", 64), cc)
	c.must(insertToken, uuid.New(), ticketA, strings.Repeat("d", 64), cc)
}

func TestMigration000079_UniqueLinkedAccountPerTicket(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticketA := c.newTicket()
	ticketB := c.newTicket()
	user := c.newUser("linked@example.com")

	c.newCC(ticketA, &user, "linked@example.com", "requester", true, false)
	c.refused("the same account twice on one ticket, under another address", insertCC,
		uuid.New(), ticketA, "other@example.com", user, "requester", true, false)
	c.refused("the same address twice on one ticket", insertCC,
		uuid.New(), ticketA, "linked@example.com", nil, "requester", true, false)
	c.newCC(ticketB, &user, "linked@example.com", "requester", true, false)
	c.newCC(ticketA, nil, "email-only-1@example.com", "requester", true, false)
	c.newCC(ticketA, nil, "email-only-2@example.com", "requester", true, false)
}

func TestMigration000079_RevokedOnlyOnCCTokens(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticket := c.newTicket()
	cc := c.newCC(ticket, nil, "revoke@example.com", "requester", true, false)

	c.refused("a guest token that is revoked", `INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at, revoked_at)
		VALUES ($1, $2, $3, now() + interval '1 day', now())`, uuid.New(), ticket, strings.Repeat("e", 64))
	c.must(`INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at, cc_id, revoked_at)
		VALUES ($1, $2, $3, now() + interval '1 day', $4, now())`, uuid.New(), ticket, strings.Repeat("f", 64), cc)
	c.must(`INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at) VALUES ($1, $2, $3, now() + interval '1 day')`,
		uuid.New(), ticket, strings.Repeat("9", 64))
}

func TestMigration000079_EmailLowerCaseAndLength(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticket := c.newTicket()

	c.refused("an address in upper case", insertCC, uuid.New(), ticket, "Upper@example.com", nil, "requester", true, false)
	c.refused("an address of 255 bytes", insertCC, uuid.New(), ticket,
		strings.Repeat("a", 243)+"@example.com", nil, "requester", true, false)
	// Length is in octets, not characters: 130 two-byte letters are 260 bytes.
	c.refused("an address of 270 octets but 140 characters", insertCC, uuid.New(), ticket,
		strings.Repeat("é", 130)+"@x.example", nil, "requester", true, false)
	c.newCC(ticket, nil, strings.Repeat("a", 242)+"@example.com", "requester", true, false)

	c.refused("an opt-out address in upper case", `INSERT INTO ticket_cc_optouts (ticket_id, email) VALUES ($1, $2)`,
		ticket, "Opt@example.com")
	c.must(`INSERT INTO ticket_cc_optouts (ticket_id, email) VALUES ($1, $2)`, ticket, "opt@example.com")
}

// An opt-out is keyed by address, so it outlives the account it was made on,
// whether the account is soft deleted or removed.
func TestMigration000079_OptOutSurvivesUserSoftDelete(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticket := c.newTicket()
	user := c.newUser("optout@example.com")
	c.newCC(ticket, &user, "optout@example.com", "requester", true, false)
	c.must(`INSERT INTO ticket_cc_optouts (ticket_id, email) VALUES ($1, 'optout@example.com')`, ticket)

	c.must(`UPDATE users SET deleted_at = now() WHERE id = $1`, user)
	require.Equal(t, 1, c.count(`SELECT count(*) FROM ticket_cc_optouts WHERE ticket_id = $1 AND email = 'optout@example.com'`, ticket),
		"the opt-out survives a soft delete")

	c.must(`DELETE FROM users WHERE id = $1`, user)
	require.Zero(t, c.count(`SELECT count(*) FROM ticket_ccs WHERE ticket_id = $1`, ticket),
		"the linked row goes with the account")
	require.Equal(t, 1, c.count(`SELECT count(*) FROM ticket_cc_optouts WHERE ticket_id = $1`, ticket),
		"the opt-out survives a hard delete")
}

// Removing a CC row deletes its link tokens. The composite foreign key does it
// with ON DELETE CASCADE; a SET NULL on cc_id would leave a working guest link.
func TestMigration000079_DeletingACCRowDeletesItsToken(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticket := c.newTicket()
	cc := c.newCC(ticket, nil, "gone@example.com", "requester", true, false)
	token := uuid.New()
	c.must(`INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at, cc_id)
		VALUES ($1, $2, $3, now() + interval '1 day', $4)`, token, ticket, strings.Repeat("7", 64), cc)

	c.must(`DELETE FROM ticket_ccs WHERE id = $1`, cc)
	require.Zero(t, c.count(`SELECT count(*) FROM guest_access_tokens WHERE id = $1`, token),
		"the removed CC's token goes with the row: it must not survive as a guest link")
}

// Removing a CC row keeps what the CC wrote. The reply and the file stay with
// their side (by_cc) and their address; only the link to the row is cleared.
func TestMigration000079_DeletingACCRowKeepsItsRepliesAndFiles(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	ticket := c.newTicket()
	cc := c.newCC(ticket, nil, "writer@example.com", "requester", true, false)
	reply := uuid.New()
	c.must(`INSERT INTO ticket_replies (id, ticket_id, body, body_format, cc_id, cc_email, by_cc)
		VALUES ($1, $2, 'from the CC', 'plain', $3, 'writer@example.com', true)`, reply, ticket, cc)
	file := uuid.New()
	c.must(`INSERT INTO attachments (id, ticket_id, filename, mime_type, size_bytes, storage_path, cc_id, cc_email)
		VALUES ($1, $2, 'a.txt', 'text/plain', 1, 'p', $3, 'writer@example.com')`, file, ticket, cc)

	c.must(`DELETE FROM ticket_ccs WHERE id = $1`, cc)
	require.Equal(t, 1, c.count(`SELECT count(*) FROM ticket_replies WHERE id = $1 AND by_cc AND cc_email = 'writer@example.com' AND cc_id IS NULL`, reply),
		"a removed CC's reply stays, on the CC side, with its address")
	require.Equal(t, 1, c.count(`SELECT count(*) FROM attachments WHERE id = $1 AND cc_email = 'writer@example.com' AND cc_id IS NULL`, file),
		"a removed CC's file stays, with its address")
}

// The two cc_id columns are looked up on every CC removal. Without an index
// each removal scans ticket_replies and attachments in full.
func TestMigration000079_CCReferencesAreIndexed(t *testing.T) {
	c, done := openCCTx(t)
	defer done()
	for _, table := range []string{"ticket_replies", "attachments"} {
		require.Equal(t, 1, c.count(`SELECT count(*) FROM pg_indexes
			WHERE tablename = $1 AND indexdef LIKE '%(cc_id)%' AND indexdef LIKE '%WHERE%cc_id IS NOT NULL%'`, table),
			"%s.cc_id has a partial index", table)
	}
}
