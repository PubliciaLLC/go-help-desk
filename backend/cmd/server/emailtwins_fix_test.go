package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The schemas the fix commands are tested at. 21 is what a 1.2 install holds
// (it has no service accounts, no session epoch, no connections and no audit
// provenance); 89 is the schema just before the migration that refuses twins.
// "Needs no 000090 objects" is the point of both.
var fixSchemas = []uint{21, 89}

// runTwins runs "email-twins <args>" as the binary does and returns what it
// printed, the exit status and the error.
func runTwins(t *testing.T, args ...string) (string, int, error) {
	t.Helper()
	var out bytes.Buffer
	exit, err := emailTwinsCommand(context.Background(), args, &out)
	return out.String(), exit, err
}

func seedSession(t *testing.T, db *sql.DB, user uuid.UUID) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO sessions (id, user_id, data, expires_at)
		VALUES ($1, $2, '\x00', now() + interval '1 day')`, uuid.NewString(), user)
	require.NoError(t, err)
}

func seedKey(t *testing.T, db *sql.DB, user uuid.UUID) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO api_keys (name, hashed_token, user_id) VALUES ('k', $1, $2)`, uuid.NewString(), user)
	require.NoError(t, err)
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(q, args...).Scan(&n))
	return n
}

// world is every row the commands could touch, as text, so "nothing changed"
// and "exactly this one row changed" are one comparison.
func world(t *testing.T, db *sql.DB) string {
	t.Helper()
	var s string
	require.NoError(t, db.QueryRow(`SELECT
		coalesce((SELECT string_agg(u::text, '|' ORDER BY id) FROM users u), '') || '#' ||
		coalesce((SELECT string_agg(s::text, '|' ORDER BY id) FROM sessions s), '') || '#' ||
		coalesce((SELECT string_agg(k::text, '|' ORDER BY id) FROM api_keys k), '') || '#' ||
		(SELECT count(*) FROM audit_log)::text || '#' ||
		(SELECT count(*) FROM tickets)::text`).Scan(&s))
	return s
}

// userRow is one account's whole row as text.
func userRow(t *testing.T, db *sql.DB, id uuid.UUID) string {
	t.Helper()
	var s string
	require.NoError(t, db.QueryRow(`SELECT u::text FROM users u WHERE id = $1`, id).Scan(&s))
	return s
}

func seedGrant(t *testing.T, db *sql.DB, user uuid.UUID) {
	t.Helper()
	client := uuid.New()
	_, err := db.Exec(`INSERT INTO oauth_public_clients (id, client_id, metadata_hash, redirect_uris)
		VALUES ($1, 'ghd_pc_' || replace(gen_random_uuid()::text, '-', ''), repeat('a', 32) || replace(gen_random_uuid()::text, '-', ''), ARRAY['https://app.example/cb'])`, client)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO oauth_grants (user_id, client_id, scopes, resource, redirect_uri, expires_at)
		VALUES ($1, $2, ARRAY['tickets:read'], 'https://help.example/mcp', 'https://app.example/cb', now() + interval '1 day')`, user, client)
	require.NoError(t, err)
}

// seedTickets makes one open ticket and one resolved ticket, both assigned to
// assignee and filed by reporter.
func seedTickets(t *testing.T, db *sql.DB, assignee, reporter uuid.UUID) (open, resolved uuid.UUID) {
	t.Helper()
	cat := uuid.New()
	_, err := db.Exec(`INSERT INTO categories (id, name) VALUES ($1, $2)`, cat, cat.String())
	require.NoError(t, err)
	// A later schema holds more not-null columns, none with a default; the
	// application always writes them.
	extraCols, extraVals := "", ""
	if hasColumn(t, db, "tickets", "description_format") {
		extraCols, extraVals = ", description_format, source_channel", ", 'plain', 'web'"
	}
	mk := func(done bool) uuid.UUID {
		id := uuid.New()
		_, err := db.Exec(`INSERT INTO tickets (id, tracking_number, subject, category_id, status_id,
			reporter_user_id, assignee_user_id, resolved_at`+extraCols+`)
			VALUES ($1, $2, 's', $3, (SELECT id FROM statuses ORDER BY sort_order LIMIT 1), $4, $5,
			        CASE WHEN $6 THEN now() END`+extraVals+`)`, id, id.String()[:8], cat, reporter, assignee, done)
		require.NoError(t, err)
		return id
	}
	return mk(false), mk(true)
}

// seedFollower makes user follow ticket, on a schema that has followers (an
// assignee follows the ticket they were given).
func seedFollower(t *testing.T, db *sql.DB, ticket, user uuid.UUID) {
	t.Helper()
	if !hasTable(t, db, "ticket_followers") {
		return
	}
	_, err := db.Exec(`INSERT INTO ticket_followers (ticket_id, user_id) VALUES ($1, $2)`, ticket, user)
	require.NoError(t, err)
}

// seedRequest makes a connection approval the account has in hand (a code issued
// and not yet used), on a schema that has them.
func seedRequest(t *testing.T, db *sql.DB, user uuid.UUID) {
	t.Helper()
	if !hasTable(t, db, "oauth_authorization_requests") {
		return
	}
	client := uuid.New()
	_, err := db.Exec(`INSERT INTO oauth_public_clients (id, client_id, metadata_hash, redirect_uris)
		VALUES ($1, 'ghd_pc_' || replace(gen_random_uuid()::text, '-', ''), repeat('a', 32) || replace(gen_random_uuid()::text, '-', ''), ARRAY['https://app.example/cb'])`, client)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO oauth_authorization_requests
		(handle_hash, binding_hash, client_id, origin_key, redirect_uri, redirect_sent, code_challenge, scopes, resource,
		 expires_at, user_id, code_hash, code_expires_at)
		VALUES (replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''), repeat('b', 64), $1, '', 'https://app.example/cb', true, repeat('c', 43),
		        ARRAY['tickets:read'], 'https://help.example/mcp', now() + interval '1 day', $2,
		        replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''), now() + interval '1 day')`, client, user)
	require.NoError(t, err)
}

func hasTable(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	return count(t, db, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = $1`, table) > 0
}

// actionsOn is the actions audited on one entity, sorted, as one string.
func actionsOn(t *testing.T, db *sql.DB, id uuid.UUID) string {
	t.Helper()
	var s string
	require.NoError(t, db.QueryRow(`SELECT coalesce(string_agg(action, ',' ORDER BY action), '') FROM audit_log WHERE entity_id = $1`, id).Scan(&s))
	return s
}

func hasColumn(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	return count(t, db, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, column) > 0
}

type entry struct {
	action, after string
	actor         sql.NullString
	via           sql.NullString
}

func entriesFor(t *testing.T, db *sql.DB, id uuid.UUID) []entry {
	t.Helper()
	via := "NULL"
	if hasColumn(t, db, "audit_log", "via") {
		via = "via"
	}
	rows, err := db.Query(`SELECT action, coalesce(after::text, ''), actor_id::text, `+via+` FROM audit_log
		WHERE entity_id = $1 ORDER BY created_at, action`, id)
	require.NoError(t, err)
	defer rows.Close()
	var out []entry
	for rows.Next() {
		var e entry
		require.NoError(t, rows.Scan(&e.action, &e.after, &e.actor, &e.via))
		out = append(out, e)
	}
	require.NoError(t, rows.Err())
	return out
}

// ---- rename ----------------------------------------------------------------

// A pair that blocks the upgrade, resolved by naming one account. Each refusal
// leaves every row as it was, at the schema of a 1.2 install and at the one
// before the migration.
func TestEmailTwinsRename_Refusals(t *testing.T) {
	for _, v := range fixSchemas {
		t.Run(fmt.Sprintf("schema %d", v), func(t *testing.T) {
			db := emailTwinsFixture(t, v)
			a := insertTwin(t, db, "Boss@Example.com", "admin", "", false, 30)
			b := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)
			gone := insertTwin(t, db, "Old@Example.com", "user", "", true, 20)
			alone := insertTwin(t, db, "other@example.com", "user", "", false, 20)
			// Its only other holder of the address is deleted, which is no twin.
			insertTwin(t, db, "Solo@Example.com", "user", "", true, 20)
			soloLive := insertTwin(t, db, "solo@example.com", "user", "", false, 20)
			seedSession(t, db, a)
			before := world(t, db)

			cases := []struct {
				name string
				args []string
				want string
			}{
				{"unknown id", []string{"rename", uuid.NewString(), "new@example.com"}, "no account"},
				{"an account with no twin", []string{"rename", alone.String(), "new@example.com"}, "not one of a pair that blocks the upgrade; nothing to do"},
				{"an account whose other holder is deleted", []string{"rename", soloLive.String(), "new@example.com"}, "not one of a pair that blocks the upgrade; nothing to do"},
				{"invalid address", []string{"rename", a.String(), "not-an-address"}, "not an email address"},
				{"address with a display name", []string{"rename", a.String(), "Boss <x@example.com>"}, "display name"},
				{"empty address", []string{"rename", a.String(), " "}, "email is required"},
				{"held by the twin, same capitals", []string{"rename", a.String(), "boss@example.com"}, "already held"},
				{"held by the twin, other capitals", []string{"rename", a.String(), "BOSS@EXAMPLE.COM"}, "already held"},
				{"held by an unrelated live account", []string{"rename", b.String(), "OTHER@example.com"}, "already held"},
				{"held by a deleted account", []string{"rename", b.String(), "old@EXAMPLE.com"}, "already held"},
				{"the account's own address", []string{"rename", b.String(), "Boss@example.com"}, "already held"},
				{"a deleted account is not renamed", []string{"rename", gone.String(), "fresh@example.com"}, "deleted"},
				{"id is not a uuid", []string{"rename", "boss", "new@example.com"}, "usage"},
				{"address missing", []string{"rename", a.String()}, "usage"},
				{"an extra argument", []string{"rename", a.String(), "new@example.com", "again"}, "usage"},
				{"an unknown flag", []string{"rename", a.String(), "new@example.com", "--force"}, "usage"},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					for _, confirm := range []bool{false, true} {
						args := tc.args
						if confirm {
							args = append(append([]string{}, args...), "--confirm")
						}
						out, exit, err := runTwins(t, args...)
						require.Error(t, err, "output: %s", out)
						require.Contains(t, err.Error(), tc.want)
						require.Equal(t, 2, exit)
						require.Equal(t, before, world(t, db), "a refusal changes nothing")
					}
				})
			}
		})
	}
}

// A dry run says what it would do and changes nothing; --confirm changes the
// address of the one account named and writes one entry that holds no address.
// Sessions, keys and credentials of the account are not touched.
func TestEmailTwinsRename_DryRunThenConfirm(t *testing.T) {
	for _, v := range fixSchemas {
		t.Run(fmt.Sprintf("schema %d", v), func(t *testing.T) {
			db := emailTwinsFixture(t, v)
			a := insertTwin(t, db, "Boss@Example.com", "admin", "", false, 30)
			b := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)
			seedSession(t, db, a)
			seedKey(t, db, a)
			before := world(t, db)
			bBefore := userRow(t, db, b)

			out, exit, err := runTwins(t, "rename", a.String(), "Boss.Admin@Example.com")
			require.NoError(t, err)
			require.Equal(t, 0, exit)
			require.Contains(t, out, "Would")
			require.Contains(t, out, "--confirm")
			require.Equal(t, before, world(t, db), "a dry run changes nothing")

			// --confirm may come first or last.
			out, exit, err = runTwins(t, "rename", "--confirm", a.String(), "Boss.Admin@Example.com")
			require.NoError(t, err)
			require.Equal(t, 0, exit)
			require.NotContains(t, out, "Would")

			var email string
			require.NoError(t, db.QueryRow(`SELECT email FROM users WHERE id = $1`, a).Scan(&email))
			require.Equal(t, "boss.admin@example.com", email, "the address is stored lower case")
			require.Equal(t, bBefore, userRow(t, db, b), "the other account of the pair is not touched")
			require.Equal(t, 1, count(t, db, `SELECT count(*) FROM sessions WHERE user_id = $1`, a), "sessions are kept")
			require.Equal(t, 1, count(t, db, `SELECT count(*) FROM api_keys WHERE user_id = $1`, a), "keys are kept")
			require.Equal(t, 1, count(t, db, `SELECT count(*) FROM audit_log`), "one entry for the whole change")

			es := entriesFor(t, db, a)
			require.Len(t, es, 1)
			require.Equal(t, "email_changed", es[0].action)
			require.False(t, es[0].actor.Valid, "no actor: nobody signed in")
			if hasColumn(t, db, "audit_log", "via") {
				require.Equal(t, "cli", es[0].via.String)
			}
			require.Contains(t, es[0].after, `"source": "cli"`)
			for _, addr := range []string{"boss", "example.com"} {
				require.NotContains(t, strings.ToLower(es[0].after), addr, "ids only: no address in the entry")
			}
		})
	}
}

// Only the account named is renamed. Nothing picks one of a pair for the
// operator: the other account keeps its address whichever is named.
func TestEmailTwinsRename_NamesTheAccount(t *testing.T) {
	db := emailTwinsFixture(t, 89)
	upper := insertTwin(t, db, "Dee@Example.com", "staff", "", false, 5)
	lower := insertTwin(t, db, "dee@example.com", "staff", "", false, 50)
	insertTwin(t, db, "root@example.com", "admin", "", false, 90)

	_, _, err := runTwins(t, "rename", lower.String(), "dee.two@example.com", "--confirm")
	require.NoError(t, err)

	var e1, e2 string
	require.NoError(t, db.QueryRow(`SELECT email FROM users WHERE id = $1`, upper).Scan(&e1))
	require.NoError(t, db.QueryRow(`SELECT email FROM users WHERE id = $1`, lower).Scan(&e2))
	require.Equal(t, "Dee@Example.com", e1, "the older, the lower-case one was named, and only it moved")
	require.Equal(t, "dee.two@example.com", e2)
}

// ---- retire ----------------------------------------------------------------

func TestEmailTwinsRetire_Refusals(t *testing.T) {
	for _, v := range fixSchemas {
		t.Run(fmt.Sprintf("schema %d", v), func(t *testing.T) {
			db := emailTwinsFixture(t, v)
			// The only live administrator has a twin that is not one: the guard is on
			// the administrator, whatever the pair.
			sole := insertTwin(t, db, "Sole@Example.com", "admin", "", false, 30)
			twin := insertTwin(t, db, "sole@example.com", "staff", "", false, 10)
			gone := insertTwin(t, db, "Gone@Example.com", "user", "", true, 20)
			alone := insertTwin(t, db, "alone@example.com", "staff", "", false, 20)
			var svc uuid.UUID
			if hasColumn(t, db, "users", "service_account") {
				svc = insertTwin(t, db, "svc@example.com", "staff", "", false, 3)
				_, err := db.Exec(`UPDATE users SET service_account = true WHERE id = $1`, svc)
				require.NoError(t, err)
			}
			seedSession(t, db, sole)
			before := world(t, db)

			cases := []struct {
				name string
				args []string
				want string
			}{
				{"unknown id", []string{"retire", uuid.NewString()}, "no account"},
				{"the last administrator", []string{"retire", sole.String()}, "only administrator"},
				{"already deleted", []string{"retire", gone.String()}, "already deleted"},
				{"an account with no twin", []string{"retire", alone.String()}, "not one of a pair that blocks the upgrade; nothing to do"},
				{"id is not a uuid", []string{"retire", "sole"}, "usage"},
				{"no id", []string{"retire"}, "usage"},
				{"an extra argument", []string{"retire", twin.String(), "x"}, "usage"},
			}
			if svc != uuid.Nil {
				cases = append(cases, struct {
					name string
					args []string
					want string
				}{"a service account", []string{"retire", svc.String()}, "service account"})
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					for _, confirm := range []bool{false, true} {
						args := tc.args
						if confirm {
							args = append(append([]string{}, args...), "--confirm")
						}
						out, exit, err := runTwins(t, args...)
						require.Error(t, err, "output: %s", out)
						require.Contains(t, err.Error(), tc.want)
						require.Equal(t, 2, exit)
						require.Equal(t, before, world(t, db), "a refusal changes nothing")
					}
				})
			}
		})
	}
}

// Retire is the administrator's Delete: the row stays, the account stops
// authenticating, its sessions and keys go, its open tickets return to the
// queue, and the entries say it was the console. A dry run changes nothing.
func TestEmailTwinsRetire_DryRunThenConfirm(t *testing.T) {
	for _, v := range fixSchemas {
		t.Run(fmt.Sprintf("schema %d", v), func(t *testing.T) {
			db := emailTwinsFixture(t, v)
			admin := insertTwin(t, db, "Boss@Example.com", "admin", "", false, 30)
			twin := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)
			bystander := insertTwin(t, db, "other@example.com", "staff", "", false, 10)
			seedSession(t, db, twin)
			seedSession(t, db, twin)
			seedKey(t, db, twin)
			seedSession(t, db, bystander)
			seedKey(t, db, bystander)
			if hasTable(t, db, "oauth_grants") {
				seedGrant(t, db, twin)
				seedGrant(t, db, bystander)
			}
			seedRequest(t, db, twin)
			seedRequest(t, db, bystander)
			assigned, resolved := seedTickets(t, db, twin, bystander)
			// The assignee follows what they were given, and so does the reporter.
			seedFollower(t, db, assigned, twin)
			seedFollower(t, db, assigned, bystander)
			seedFollower(t, db, resolved, twin)
			before := world(t, db)
			adminBefore, byBefore := userRow(t, db, admin), userRow(t, db, bystander)

			out, exit, err := runTwins(t, "retire", twin.String())
			require.NoError(t, err)
			require.Equal(t, 0, exit)
			require.Contains(t, out, "Would")
			require.Contains(t, out, "--confirm")
			require.Equal(t, before, world(t, db), "a dry run changes nothing")

			out, exit, err = runTwins(t, "retire", twin.String(), "--confirm")
			require.NoError(t, err)
			require.Equal(t, 0, exit)
			require.NotContains(t, out, "Would")

			require.Equal(t, 1, count(t, db, `SELECT count(*) FROM users WHERE id = $1 AND deleted_at IS NOT NULL`, twin),
				"the row stays, marked deleted")
			require.Equal(t, 2, count(t, db, `SELECT count(*) FROM users WHERE deleted_at IS NULL`), "only that account was deleted")
			require.Equal(t, adminBefore, userRow(t, db, admin))
			require.Equal(t, byBefore, userRow(t, db, bystander))
			require.Zero(t, count(t, db, `SELECT count(*) FROM sessions WHERE user_id = $1`, twin))
			require.Zero(t, count(t, db, `SELECT count(*) FROM api_keys WHERE user_id = $1`, twin))
			require.Equal(t, 1, count(t, db, `SELECT count(*) FROM sessions WHERE user_id = $1`, bystander))
			require.Equal(t, 1, count(t, db, `SELECT count(*) FROM api_keys WHERE user_id = $1`, bystander))
			require.Zero(t, count(t, db, `SELECT count(*) FROM tickets WHERE id = $1 AND assignee_user_id IS NOT NULL`, assigned),
				"an open ticket goes back to the queue")
			require.Equal(t, 1, count(t, db, `SELECT count(*) FROM tickets WHERE id = $1 AND assignee_user_id = $2`, resolved, twin),
				"a resolved ticket keeps who handled it")

			es := entriesFor(t, db, twin)
			actions := map[string]entry{}
			for _, e := range es {
				actions[e.action] = e
			}
			require.Contains(t, actions, "account_deleted")
			require.Contains(t, actions, "api_keys_revoked", "as the web delete writes it")
			for _, e := range es {
				require.False(t, e.actor.Valid, "no actor: nobody signed in")
				if hasColumn(t, db, "audit_log", "via") {
					require.Equal(t, "cli", e.via.String)
				}
				require.NotContains(t, strings.ToLower(e.after), "example.com", "ids only: no address in the entry")
			}
			require.Contains(t, actions["account_deleted"].after, `"source": "cli"`)

			// What the web delete does to the follow of a ticket it takes the
			// account off (dropAssigneeFollow): the follow goes and says so. A
			// ticket the account keeps keeps its follow, and so does the bystander's.
			if hasTable(t, db, "ticket_followers") {
				require.Zero(t, count(t, db, `SELECT count(*) FROM ticket_followers WHERE ticket_id = $1 AND user_id = $2`, assigned, twin),
					"the follow of a ticket returned to the queue goes with it")
				require.Equal(t, 1, count(t, db, `SELECT count(*) FROM ticket_followers WHERE ticket_id = $1 AND user_id = $2`, assigned, bystander))
				require.Equal(t, 1, count(t, db, `SELECT count(*) FROM ticket_followers WHERE ticket_id = $1 AND user_id = $2`, resolved, twin),
					"a resolved ticket keeps who handled it, and who followed it")
				require.Equal(t, "unassigned,unfollowed", actionsOn(t, db, assigned))
				require.Zero(t, count(t, db, `SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'unfollowed'
					AND actor_id IS NOT NULL`, assigned), "no actor")
			} else {
				require.Equal(t, "unassigned", actionsOn(t, db, assigned), "the ticket's return to the queue is audited")
			}
			require.Zero(t, count(t, db, `SELECT count(*) FROM audit_log WHERE entity_id = $1`, resolved))

			// What the account held in the way of MCP connections goes with it,
			// and the bystander's stays.
			for _, table := range []string{"oauth_grants", "oauth_authorization_requests"} {
				if !hasTable(t, db, table) {
					continue
				}
				require.Zero(t, count(t, db, `SELECT count(*) FROM `+table+` WHERE user_id = $1`, twin), table)
				require.Equal(t, 1, count(t, db, `SELECT count(*) FROM `+table+` WHERE user_id = $1`, bystander), table)
			}
			if hasTable(t, db, "oauth_grants") {
				require.Contains(t, actions, "connections_revoked")
				require.Contains(t, actions["account_deleted"].after, `"connections_revoked": 1`)
			}

			// Every entry the command wrote, on every entity, names ids only: no
			// address, and no actor.
			require.Zero(t, count(t, db, `SELECT count(*) FROM audit_log
				WHERE coalesce(before::text, '') || coalesce(after::text, '') ~* '@|example\.com'`), "no address in any entry")
			require.Zero(t, count(t, db, `SELECT count(*) FROM audit_log WHERE actor_id IS NOT NULL`), "no actor on any entry")
		})
	}
}

// The console delete leaves the database in the state the web delete does. The
// two run on two accounts of one database at the current schema and what they
// leave is compared: the account row, what it held (sessions, keys, grants,
// pending approvals), its open and its resolved tickets, who follows them, and
// the actions audited on the account and on each ticket. The web side is what
// handleDeleteUser runs: SoftDelete (which ends the sessions), then UnassignForUser. So
// a column, a table or a step the web path learns about and this one does not is
// caught here.
func TestEmailTwinsRetire_LeavesWhatTheWebDeleteLeaves(t *testing.T) {
	db := emailTwinsFixture(t, 89)
	// The web delete below runs the current code, which writes the actor_role
	// column that migration 000098 adds. At 89 the column does not exist yet, so
	// it is added here, with no stamp: the stamp is not part of what this test
	// compares, and a production server never runs the web delete before its
	// migrations.
	_, err := db.Exec(`ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS actor_role TEXT`)
	require.NoError(t, err)
	root := insertTwin(t, db, "root@example.com", "admin", "", false, 90)
	web := insertTwin(t, db, "web@example.com", "staff", "", false, 10)
	cli := insertTwin(t, db, "cli@example.com", "staff", "", false, 10)
	// The console retires only one of a pair; the web deletes any account.
	insertTwin(t, db, "CLI@example.com", "staff", "", false, 20)
	other := insertTwin(t, db, "other@example.com", "staff", "", false, 10)
	type held struct{ open, resolved []uuid.UUID }
	tickets := map[uuid.UUID]held{}
	for _, id := range []uuid.UUID{web, cli} {
		seedSession(t, db, id)
		seedKey(t, db, id)
		seedGrant(t, db, id)
		seedRequest(t, db, id)
		// Two open tickets and a resolved one, each followed by the assignee, and
		// one followed by somebody else as well.
		o1, r1 := seedTickets(t, db, id, other)
		o2, _ := seedTickets(t, db, id, other)
		for _, tk := range []uuid.UUID{o1, o2, r1} {
			seedFollower(t, db, tk, id)
		}
		seedFollower(t, db, o1, other)
		tickets[id] = held{open: []uuid.UUID{o1, o2}, resolved: []uuid.UUID{r1}}
	}

	ctx := context.Background()
	users := userstore.NewWithDB(dbgen.New(db), db)
	ok, _, err := users.SoftDeleteUnlessLastAdmin(ctx, web, nil, &root)
	require.NoError(t, err)
	require.True(t, ok)
	ts := ticketstore.NewWithDB(dbgen.New(db), db)
	svc := ticket.NewService(ts, ts, notification.Noop{}, auditstore.New(dbgen.New(db)), txrunner.New(db, nil, nil), nil)
	moved, err := svc.UnassignForUser(ctx, root, web)
	require.NoError(t, err)
	require.Equal(t, 2, moved)

	_, _, err = runTwins(t, "retire", cli.String(), "--confirm")
	require.NoError(t, err)

	// What an account looks like afterwards, and what it left on its tickets.
	account := func(id uuid.UUID) string {
		var s string
		require.NoError(t, db.QueryRow(`SELECT format('%s|%s|%s|%s|%s|%s|%s|%s|%s', deleted_at IS NOT NULL, session_epoch, disabled, role, service_account,
			(SELECT count(*) FROM sessions WHERE user_id = $1),
			(SELECT count(*) FROM api_keys WHERE user_id = $1),
			(SELECT count(*) FROM oauth_grants WHERE user_id = $1),
			(SELECT count(*) FROM oauth_authorization_requests WHERE user_id = $1))
			FROM users WHERE id = $1`, id).Scan(&s))
		// The console writes one entry of its own, "account_deleted": who was at
		// the console and what it ended, which the web delete has no entry for
		// (it names the actor on the entries below instead). Everything else is
		// compared.
		return s + "|" + strings.TrimPrefix(actionsOn(t, db, id), "account_deleted,")
	}
	ticketsOf := func(id uuid.UUID) string {
		h := tickets[id]
		var out []string
		for _, tk := range append(append([]uuid.UUID{}, h.open...), h.resolved...) {
			out = append(out, fmt.Sprintf("assigned=%d followers=%d own_follow=%d audit=%s",
				count(t, db, `SELECT count(*) FROM tickets WHERE id = $1 AND assignee_user_id IS NOT NULL`, tk),
				count(t, db, `SELECT count(*) FROM ticket_followers WHERE ticket_id = $1`, tk),
				count(t, db, `SELECT count(*) FROM ticket_followers WHERE ticket_id = $1 AND user_id = $2`, tk, id),
				actionsOn(t, db, tk)))
		}
		return strings.Join(out, "\n")
	}
	require.Equal(t, account(web), account(cli))
	require.Equal(t, ticketsOf(web), ticketsOf(cli))

	// And the common result is what it should be, so two empty halves do not agree.
	require.Equal(t, "t|1|f|staff|f|0|0|0|0|api_keys_revoked,connections_revoked", account(cli))
	require.Equal(t, "assigned=0 followers=1 own_follow=0 audit=unassigned,unfollowed\n"+
		"assigned=0 followers=0 own_follow=0 audit=unassigned,unfollowed\n"+
		"assigned=1 followers=1 own_follow=1 audit=", ticketsOf(cli))
}

// On a database already at 000090 the schema refuses a pair, so no account can
// be one of one: both commands say so and change nothing, even for a live,
// ordinary account (they are not a general rename or delete).
func TestEmailTwinsFix_RefuseEverythingAt90(t *testing.T) {
	db := emailTwinsFixture(t, 90)
	admin := insertTwin(t, db, "root@example.com", "admin", "", false, 90)
	carol := insertTwin(t, db, "carol@example.com", "staff", "", false, 30)
	erin := insertTwin(t, db, "erin@example.com", "user", "", false, 30)
	seedSession(t, db, erin)
	before := world(t, db)

	for _, args := range [][]string{
		{"rename", carol.String(), "Other@Example.com"},
		{"rename", admin.String(), "boss@example.com"},
		{"retire", erin.String()},
		{"retire", carol.String()},
	} {
		for _, confirm := range []bool{false, true} {
			if confirm {
				args = append(append([]string{}, args...), "--confirm")
			}
			out, exit, err := runTwins(t, args...)
			require.Error(t, err, "output: %s", out)
			require.Contains(t, err.Error(), "is not one of a pair that blocks the upgrade; nothing to do")
			require.Equal(t, 2, exit)
			require.NotContains(t, out, "migration 000090 then retires", "nothing untrue is printed")
			require.Equal(t, before, world(t, db), "the world is unchanged")
		}
	}
}

// The refusal for the last administrator says what is true. With no enabled
// administrator at all the guard still refuses (the web does), but "this is the
// only administrator" would be false: the account is a plain user, or an
// administrator who is disabled.
func TestEmailTwinsRetire_WordsTheAdministratorRefusalTruly(t *testing.T) {
	cases := []struct {
		name    string
		seed    func(t *testing.T, db *sql.DB) uuid.UUID
		want    string
		notWant string
	}{
		{"an enabled administrator, the only one", func(t *testing.T, db *sql.DB) uuid.UUID {
			id := insertTwin(t, db, "Sole@Example.com", "admin", "", false, 30)
			insertTwin(t, db, "sole@example.com", "staff", "", false, 10)
			return id
		}, "this is the only administrator", ""},
		{"a plain user and no administrator at all", func(t *testing.T, db *sql.DB) uuid.UUID {
			id := insertTwin(t, db, "Pat@Example.com", "user", "", false, 30)
			insertTwin(t, db, "pat@example.com", "staff", "", false, 10)
			return id
		}, "no enabled administrator", "only administrator"},
		{"a plain user and the one administrator disabled", func(t *testing.T, db *sql.DB) uuid.UUID {
			id := insertTwin(t, db, "Pat@Example.com", "user", "", false, 30)
			insertTwin(t, db, "pat@example.com", "staff", "", false, 10)
			off := insertTwin(t, db, "off@example.com", "admin", "", false, 30)
			_, err := db.Exec(`UPDATE users SET disabled = true WHERE id = $1`, off)
			require.NoError(t, err)
			return id
		}, "no enabled administrator", "only administrator"},
		{"a disabled administrator with no other", func(t *testing.T, db *sql.DB) uuid.UUID {
			id := insertTwin(t, db, "Off@Example.com", "admin", "", false, 30)
			insertTwin(t, db, "off@example.com", "staff", "", false, 10)
			_, err := db.Exec(`UPDATE users SET disabled = true WHERE id = $1`, id)
			require.NoError(t, err)
			return id
		}, "no enabled administrator", "only administrator"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := emailTwinsFixture(t, 89)
			id := tc.seed(t, db)
			before := world(t, db)
			_, exit, err := runTwins(t, "retire", id.String(), "--confirm")
			require.Error(t, err)
			require.Equal(t, 2, exit)
			require.Contains(t, err.Error(), tc.want)
			if tc.notWant != "" {
				require.NotContains(t, err.Error(), tc.notWant)
			}
			require.Equal(t, before, world(t, db))
		})
	}
}

// The plan of a retire names the account by address and display name, so an
// operator who pasted the wrong id can see it before adding --confirm.
func TestEmailTwinsRetire_PlanNamesTheAccount(t *testing.T) {
	db := emailTwinsFixture(t, 89)
	insertTwin(t, db, "root@example.com", "admin", "", false, 90)
	insertTwin(t, db, "Boss@Example.com", "staff", "", false, 30)
	twin := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)
	_, err := db.Exec(`UPDATE users SET display_name = 'Bea Boss' WHERE id = $1`, twin)
	require.NoError(t, err)

	out, _, err := runTwins(t, "retire", twin.String())
	require.NoError(t, err)
	require.Contains(t, out, "boss@example.com")
	require.Contains(t, out, "Bea Boss")
}

// A display name is set by the account holder and may hold a newline or an
// escape sequence. Every line the command prints from stored text (the retire
// plan, the rename plan, the listing) must carry it so it cannot move the
// operator's terminal or forge a line of its own.
func TestEmailTwins_StoredTextCannotMoveTheTerminal(t *testing.T) {
	const evil = "Mallory)\n\nNothing was changed.\n\x1b[2K\x1b[1A\r\u202e"
	const evilAddr = "Evil\x1b[2K@Example.com"

	noControl := func(t *testing.T, out string) {
		t.Helper()
		for _, r := range out {
			if r == '\n' {
				continue
			}
			require.False(t, unicode.IsControl(r) || r == '\u202e', "output holds the control character %q:\n%q", r, out)
		}
		for _, l := range strings.Split(out, "\n") {
			require.NotEqual(t, "Nothing was changed.", l, "a stored name forged a line:\n%s", out)
		}
	}

	db := emailTwinsFixture(t, 89)
	insertTwin(t, db, "root@example.com", "admin", "", false, 90)
	insertTwin(t, db, "Boss@Example.com", "staff", "", false, 30)
	twin := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)
	_, err := db.Exec(`UPDATE users SET display_name = $2 WHERE id = $1`, twin, evil)
	require.NoError(t, err)
	evilTwin := insertTwin(t, db, evilAddr, "staff", "", false, 20)
	insertTwin(t, db, strings.ToLower(evilAddr), "staff", "", false, 5)

	t.Run("retire plan", func(t *testing.T) {
		out, _, err := runTwins(t, "retire", twin.String())
		require.NoError(t, err)
		noControl(t, out)
		require.Contains(t, out, "Mallory", "the name is still shown")
		require.Contains(t, out, `\x1b[2K`, "the escape is shown, not sent")
		require.Contains(t, out, "Nothing was changed. Run again with --confirm", "the real line is there once")
	})
	t.Run("retire report", func(t *testing.T) {
		out, _, err := runTwins(t, "retire", twin.String(), "--confirm")
		require.NoError(t, err)
		noControl(t, out)
	})
	t.Run("rename plan", func(t *testing.T) {
		out, _, err := runTwins(t, "rename", evilTwin.String(), "fresh@example.com")
		require.NoError(t, err)
		noControl(t, out)
		require.Contains(t, out, `\x1b[2K`)
	})
	t.Run("listing", func(t *testing.T) {
		out, _, err := runTwins(t)
		require.NoError(t, err)
		noControl(t, out)
		require.Contains(t, out, `\x1b[2K`)
	})
}

// ---- the listing -----------------------------------------------------------

// Under each account that blocks the upgrade the listing prints the two exact
// commands for that id, and for no other row.
func TestEmailTwinsList_NamesTheCommandsForEachBlockingAccount(t *testing.T) {
	db := emailTwinsFixture(t, 89)
	a := insertTwin(t, db, "Boss@Example.com", "admin", "", false, 30)
	b := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)
	keep := insertTwin(t, db, "Dan@Example.com", "user", "", false, 90)
	gone := insertTwin(t, db, "dan@example.com", "user", "", true, 30)

	out, exit, err := runTwins(t)
	require.NoError(t, err)
	require.Equal(t, 1, exit, "a live pair still blocks")
	for _, id := range []uuid.UUID{a, b} {
		require.Contains(t, out, "email-twins rename "+id.String()+" <new-address>")
		require.Contains(t, out, "email-twins retire "+id.String())
	}
	require.NotContains(t, out, "/app/server", "the line is what is typed after `docker compose run --rm --no-deps app`")
	for _, id := range []uuid.UUID{keep, gone} {
		require.NotContains(t, out, "email-twins rename "+id.String())
		require.NotContains(t, out, "email-twins retire "+id.String())
	}
}

// ---- before the upgrade ----------------------------------------------------

// The reason the commands exist: a 1.2 database with a live pair is upgraded
// with the new image. The upgrade refuses, the operator resolves the pair from
// the console, and the migration then runs to the end.
func TestEmailTwins_ResolveBeforeUpgrade(t *testing.T) {
	cases := []struct {
		name string
		fix  func(t *testing.T, keep, twin uuid.UUID)
	}{
		{"rename the twin", func(t *testing.T, keep, twin uuid.UUID) {
			_, _, err := runTwins(t, "rename", twin.String(), "boss.two@example.com", "--confirm")
			require.NoError(t, err)
		}},
		{"retire the twin", func(t *testing.T, keep, twin uuid.UUID) {
			_, _, err := runTwins(t, "retire", twin.String(), "--confirm")
			require.NoError(t, err)
		}},
		{"rename the other one", func(t *testing.T, keep, twin uuid.UUID) {
			_, _, err := runTwins(t, "rename", keep.String(), "boss.one@example.com", "--confirm")
			require.NoError(t, err)
		}},
	}
	for _, v := range fixSchemas {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("schema %d, %s", v, tc.name), func(t *testing.T) {
				db := emailTwinsFixture(t, v)
				dsn := os.Getenv("DATABASE_URL")
				keep := insertTwin(t, db, "Boss@Example.com", "admin", "", false, 30)
				twin := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)
				seedSession(t, db, twin)

				out, exit, err := runTwins(t)
				require.NoError(t, err)
				require.Equal(t, 1, exit)
				require.Contains(t, out, "BLOCKS UPGRADE")

				err = database.Migrate(context.Background(), database.MigrateURL(dsn))
				require.Error(t, err, "the upgrade refuses while the pair is live")
				require.Equal(t, uint(v), schemaVersion(t, db), "and leaves the schema where it was, clean")

				tc.fix(t, keep, twin)

				out, exit, err = runTwins(t)
				require.NoError(t, err)
				require.Equal(t, 0, exit, "output: %s", out)

				require.NoError(t, database.Migrate(context.Background(), database.MigrateURL(dsn)))
				require.Greater(t, schemaVersion(t, db), uint(89))

				out, exit, err = runTwins(t)
				require.NoError(t, err)
				require.Equal(t, 0, exit)
				require.Contains(t, out, "no twins")
				require.Equal(t, 2, count(t, db, `SELECT count(*) FROM users`), "no account was removed by any of it")
			})
		}
	}
}

func schemaVersion(t *testing.T, db *sql.DB) uint {
	t.Helper()
	var v uint
	var dirty bool
	require.NoError(t, db.QueryRow(`SELECT version, dirty FROM schema_migrations`).Scan(&v, &dirty))
	require.False(t, dirty)
	return v
}

func TestServerArgs_EmailTwinsSubcommandsParse(t *testing.T) {
	require.Empty(t, serverArgsProblem([]string{"email-twins", "rename", uuid.NewString(), "x@example.com"}))
}

// waitBlockedOrDone returns once a statement of this database waits on a row
// lock, or the command has finished, whichever comes first. Without the lock on
// the twin the command never waits, which is what the test then reports.
func waitBlockedOrDone(t *testing.T, db *sql.DB, done <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			return
		default:
		}
		if count(t, db, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The twin check locks the twin. A write to the other account of the pair that
// has not committed yet holds the command until it does, and the command then
// sees the pair as it is: one that is no pair refuses, and changes nothing.
func TestEmailTwinsFix_TheTwinIsLockedNotJustRead(t *testing.T) {
	changes := []struct {
		name  string
		write string // run on the twin, in a transaction that is not committed yet
	}{
		{"the twin is renamed", `UPDATE users SET email = 'moved@example.com' WHERE id = $1`},
		{"the twin is deleted", `UPDATE users SET deleted_at = now() WHERE id = $1`},
	}
	commands := []struct {
		name string
		run  func(id uuid.UUID) []string
	}{
		{"retire", func(id uuid.UUID) []string { return []string{"retire", id.String(), "--confirm"} }},
		{"rename", func(id uuid.UUID) []string {
			return []string{"rename", id.String(), "new@example.com", "--confirm"}
		}},
	}
	for _, v := range fixSchemas {
		for _, ch := range changes {
			for _, cmd := range commands {
				t.Run(fmt.Sprintf("schema %d, %s, %s", v, ch.name, cmd.name), func(t *testing.T) {
					db := emailTwinsFixture(t, v)
					insertTwin(t, db, "Root@Example.com", "admin", "", false, 40)
					b := insertTwin(t, db, "Boss@Example.com", "staff", "", false, 30)
					c := insertTwin(t, db, "boss@example.com", "staff", "", false, 10)

					tx, err := db.Begin()
					require.NoError(t, err)
					defer tx.Rollback() //nolint:errcheck // a no-op once committed
					_, err = tx.Exec(ch.write, c)
					require.NoError(t, err)

					type result struct {
						out  string
						exit int
						err  error
					}
					res := make(chan result, 1)
					done := make(chan struct{})
					go func() {
						out, exit, err := runTwins(t, cmd.run(b)...)
						res <- result{out, exit, err}
						close(done)
					}()
					waitBlockedOrDone(t, db, done)
					require.NoError(t, tx.Commit())

					select {
					case r := <-res:
						require.Error(t, r.err, "the pair was gone when the command acted; output: %s", r.out)
						require.Contains(t, r.err.Error(), "not one of a pair that blocks the upgrade; nothing to do")
						require.Equal(t, 2, r.exit)
					case <-time.After(10 * time.Second):
						t.Fatal("the command did not finish after the twin's write committed")
					}
					require.Equal(t, 0, count(t, db, `SELECT count(*) FROM users WHERE id = $1 AND deleted_at IS NOT NULL`, b), "b is still live")
					require.Equal(t, 1, count(t, db, `SELECT count(*) FROM users WHERE id = $1 AND email = 'Boss@Example.com'`, b), "b keeps its address")
					require.Equal(t, 0, count(t, db, `SELECT count(*) FROM audit_log WHERE entity_id = $1`, b), "nothing was audited")
				})
			}
		}
	}
}

// When the address a rename asks for is held by the pair's other account as well
// as by this one, the refusal names the other account, not "this account itself".
func TestEmailTwinsRename_NamesTheOtherHolderOverItself(t *testing.T) {
	for _, v := range fixSchemas {
		t.Run(fmt.Sprintf("schema %d", v), func(t *testing.T) {
			db := emailTwinsFixture(t, v)
			insertTwin(t, db, "Root@Example.com", "admin", "", false, 40)
			// Several pairs, and each account asking: the ids are random, so
			// an arbitrary pick of holder shows up as a failure in some run.
			for first := 0; first < 6; first++ {
				b := insertTwin(t, db, "Pair"+fmt.Sprint(first)+"@Example.com", "staff", "", false, 30)
				c := insertTwin(t, db, "pair"+fmt.Sprint(first)+"@example.com", "staff", "", false, 10)
				for _, id := range []uuid.UUID{b, c} {
					other := c
					if id == c {
						other = b
					}
					_, _, err := runTwins(t, "rename", id.String(), "PAIR"+fmt.Sprint(first)+"@example.com")
					require.Error(t, err)
					require.Contains(t, err.Error(), other.String())
					require.NotContains(t, err.Error(), "this account itself")
				}
			}
		})
	}
}
