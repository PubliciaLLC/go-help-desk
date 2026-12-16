package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	osuser "os/user"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The two ways an operator resolves a live pair before the upgrade. Each acts on
// the one account the operator names by id; nothing here chooses between the
// two accounts of a pair, because which person keeps the address is not
// something a program can know.
//
// They run on the NEW image against the CURRENT database, so against a schema
// older than the one this build writes (a 1.2 install is at 000021): they use
// plain SQL on columns and tables every version has, and read the shape of the
// database first for the few that came later (service accounts, the session
// epoch, MCP connections, audit provenance). They neither need nor create
// anything from migration 000090. The statements are the ones the web
// administrator's change of address and Delete run (queries/users.sql:
// UpdateUserProfile and SoftDeleteUserUnlessLastAdmin) minus what an older
// schema does not have; TestEmailTwinsRetire_LeavesWhatTheWebDeleteLeaves holds
// the two to the same result at the current schema.
//
// Both refuse an account that is not live and one of a pair that blocks the
// upgrade (requireTwin), so they are no general rename or delete, and on a
// database already at 000090, where the schema refuses a pair, they refuse every
// account and change nothing.
//
// Both are a dry run unless --confirm is given, and both are one transaction:
// the change, what it revokes and its audit entries commit together or not at
// all. A dry run is the same transaction rolled back, so what it reports is
// what --confirm would do, counts included.

const (
	emailTwinsUsage       = "usage: email-twins [rename <user-id> <new-address> [--confirm] | retire <user-id> [--confirm]]"
	emailTwinsRenameUsage = "usage: email-twins rename <user-id> <new-address> [--confirm]"
	emailTwinsRetireUsage = "usage: email-twins retire <user-id> [--confirm]"
)

// shape is which tables and columns this database has, as "table" and
// "table.column". It is read once per command, inside the transaction.
type shape map[string]bool

func (s shape) hasTable(t string) bool     { return s[t] }
func (s shape) hasColumn(t, c string) bool { return s[t+"."+c] }
func (s shape) column(t, c, absent string) string {
	if s.hasColumn(t, c) {
		return c
	}
	return absent
}

// requireTwin refuses unless the account is live and another live account holds
// its address ignoring case: the pair that blocks the upgrade. It runs in the
// command's own transaction, after the account's row is locked, and it LOCKS the
// live holders of the address rather than reading them: under READ COMMITTED a
// plain read of the twin sees its last committed state, so a rename or delete of
// the twin that has not committed yet would be missed, and both writes would
// pass the check against a pair that, once both commit, is no pair. A lock waits
// for that write, and Postgres then re-checks the address and the live state
// against the newest version of the row, so a twin that moved or was deleted
// drops out and the command refuses. Two commands that lock in opposite orders
// are broken up by Postgres with nothing changed, which is a refusal too. This
// is what keeps the commands from being a general rename or delete for ever
// after the upgrade, and from deleting an unrelated account on a pasted id.
func requireTwin(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM users
		WHERE lower(email) = lower((SELECT email FROM users WHERE id = $1))
		  AND deleted_at IS NULL
		ORDER BY id FOR UPDATE`, id)
	if err != nil {
		return fmt.Errorf("checking that the account is one of a pair: %w", err)
	}
	defer rows.Close()
	var self, others int
	for rows.Next() {
		var holder uuid.UUID
		if err := rows.Scan(&holder); err != nil {
			return fmt.Errorf("checking that the account is one of a pair: %w", err)
		}
		if holder == id {
			self++
		} else {
			others++
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("checking that the account is one of a pair: %w", err)
	}
	if self == 0 || others == 0 {
		return fmt.Errorf("account %s is not one of a pair that blocks the upgrade; nothing to do", id)
	}
	return nil
}

func readShape(ctx context.Context, tx *sql.Tx) (shape, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name IN ('users', 'audit_log', 'sessions', 'api_keys', 'oauth_grants', 'oauth_authorization_requests', 'tickets', 'ticket_followers')`)
	if err != nil {
		return nil, fmt.Errorf("reading the schema: %w", err)
	}
	defer rows.Close()
	s := shape{}
	for rows.Next() {
		var t, c string
		if err := rows.Scan(&t, &c); err != nil {
			return nil, fmt.Errorf("reading the schema: %w", err)
		}
		s[t], s[t+"."+c] = true, true
	}
	return s, rows.Err()
}

// emailTwinsCommand is "server email-twins [rename|retire ...]". With no
// argument it lists (emailTwins). The exit status is the listing's (1 while a
// live pair blocks the upgrade) or 0, and 2 for a mistake or a refusal, which
// comes back as the error.
func emailTwinsCommand(ctx context.Context, args []string, out io.Writer) (int, error) {
	if len(args) == 0 {
		return emailTwins(ctx, out)
	}
	var positional []string
	confirm := false
	for _, a := range args[1:] {
		switch {
		case a == "--confirm" || a == "-confirm":
			confirm = true
		case strings.HasPrefix(a, "-"):
			return 2, fmt.Errorf("unknown option %q; %s", a, emailTwinsUsage)
		default:
			positional = append(positional, a)
		}
	}
	var want int
	var usage string
	switch args[0] {
	case "rename":
		want, usage = 2, emailTwinsRenameUsage
	case "retire":
		want, usage = 1, emailTwinsRetireUsage
	default:
		return 2, fmt.Errorf("unknown email-twins command %q; %s", args[0], emailTwinsUsage)
	}
	if len(positional) != want {
		return 2, errors.New(usage)
	}
	id, err := uuid.Parse(positional[0])
	if err != nil {
		return 2, fmt.Errorf("%q is not a user id; %s", positional[0], usage)
	}

	// A command on the server is a door of its own: every entry says "cli".
	ctx = audit.WithProvenance(ctx, audit.Provenance{Via: audit.ViaCLI})
	cfg, err := config.Load()
	if err != nil {
		return 2, fmt.Errorf("loading config: %w", err)
	}
	pool, err := database.New(ctx, cfg.DatabaseURL, "go-help-desk-cli")
	if err != nil {
		return 2, fmt.Errorf("connecting to the database: %w", err)
	}
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()

	if args[0] == "rename" {
		err = renameTwin(ctx, db, id, positional[1], confirm, out)
	} else {
		err = retireTwin(ctx, db, id, confirm, out)
	}
	if err != nil {
		return 2, err
	}
	return 0, nil
}

// inPlan runs do in a transaction and prints what it reports. Without confirm
// the transaction is rolled back, so the report is a forecast made by doing the
// work. do returns one line per thing it changed.
func inPlan(ctx context.Context, db *sql.DB, confirm bool, out io.Writer, do func(tx *sql.Tx, s shape) ([]string, error)) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting the transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op once committed; Commit's own error is returned
	s, err := readShape(ctx, tx)
	if err != nil {
		return err
	}
	if !s.hasTable("users") {
		return errors.New("this database has no users table; is DATABASE_URL the help desk's database?")
	}
	lines, err := do(tx, s)
	if err != nil {
		return err
	}
	if !confirm {
		fmt.Fprintln(out, "Would:")
		for _, l := range lines {
			fmt.Fprintln(out, "  "+l)
		}
		fmt.Fprintln(out, "\nNothing was changed. Run again with --confirm to do this.")
		return nil // the deferred rollback ends it
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	fmt.Fprintln(out, "Done:")
	for _, l := range lines {
		fmt.Fprintln(out, "  "+l)
	}
	return nil
}

// consolePayload is what every entry the console writes carries besides its own
// facts: who is at the console and where, as the other commands record it.
func consolePayload(facts map[string]any) map[string]any {
	osUsername := "unknown"
	if osu, err := osuser.Current(); err == nil {
		osUsername = osu.Username
	}
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	p := map[string]any{"actor": "server console", "source": "cli", "os_user": osUsername, "host": host}
	for k, v := range facts {
		p[k] = v
	}
	return p
}

// writeEntry inserts one audit entry with no actor. Its door is "cli" where the
// column exists (migration 000075); an older schema has no such column.
func writeEntry(ctx context.Context, tx *sql.Tx, s shape, e audit.Entry) error {
	after, err := json.Marshal(e.After)
	if err != nil {
		return fmt.Errorf("encoding the audit entry: %w", err)
	}
	var before []byte // NULL when the entry has none
	if e.Before != nil {
		if before, err = json.Marshal(e.Before); err != nil {
			return fmt.Errorf("encoding the audit entry: %w", err)
		}
	}
	if s.hasColumn("audit_log", "via") {
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, entity_type, entity_id, action, before, after, via)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, uuid.New(), e.EntityType, e.EntityID, e.Action, before, after, audit.ViaCLI)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, entity_type, entity_id, action, before, after)
			VALUES ($1, $2, $3, $4, $5, $6)`, uuid.New(), e.EntityType, e.EntityID, e.Action, before, after)
	}
	if err != nil {
		return fmt.Errorf("writing the audit entry: %w", err)
	}
	return nil
}

// renameTwin changes the address of one live account. The address is checked by
// the validator every door of the app uses (it lower-cases), and refused when
// any account, deleted ones included, holds it in any capitals: the old schema
// compares exactly, so asking it for an exact match would let "BOSS@x" through
// beside "boss@x", which is the twin this exists to remove.
//
// Only the address and updated_at change. Sessions, keys, credentials and
// tickets are not touched: the person is the same person.
func renameTwin(ctx context.Context, db *sql.DB, id uuid.UUID, address string, confirm bool, out io.Writer) error {
	addr, err := user.ValidateEmail(address)
	if err != nil {
		return err
	}
	return inPlan(ctx, db, confirm, out, func(tx *sql.Tx, s shape) ([]string, error) {
		var current string
		var deleted bool
		err := tx.QueryRowContext(ctx, `SELECT email, deleted_at IS NOT NULL FROM users WHERE id = $1 FOR UPDATE`, id).
			Scan(&current, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("no account with the id %s", id)
		}
		if err != nil {
			return nil, fmt.Errorf("reading the account: %w", err)
		}
		if deleted {
			return nil, fmt.Errorf("account %s is deleted: migration 000090 retires the address of a deleted account (where the schema is at 90, it has), so there is nothing to rename", id)
		}
		if err := requireTwin(ctx, tx, id); err != nil {
			return nil, err
		}
		var holder uuid.UUID
		var holderDeleted bool
		err = tx.QueryRowContext(ctx, `SELECT id, deleted_at IS NOT NULL FROM users WHERE lower(email) = lower($1) ORDER BY id = $2 LIMIT 1`, addr, id).
			Scan(&holder, &holderDeleted)
		if err == nil {
			state := "live"
			if holderDeleted {
				state = "deleted"
			}
			who := "account " + holder.String() + " (" + state + ")"
			if holder == id {
				who = "this account itself"
			}
			return nil, fmt.Errorf("%s is already held by %s, ignoring capitals", addr, who)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("checking the address: %w", err)
		}

		if _, err := tx.ExecContext(ctx, `UPDATE users SET email = $2, updated_at = now() WHERE id = $1`, id, addr); err != nil {
			return nil, fmt.Errorf("changing the address: %w", err)
		}
		// Ids only: no address, old or new, is written to the trail.
		if err := writeEntry(ctx, tx, s, audit.Entry{
			EntityType: "user", EntityID: id, Action: "email_changed",
			After: consolePayload(map[string]any{"email_changed": true}),
		}); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("change the address of account %s from %s to %s", id, escaped(current), addr),
			"leave its sessions, keys, credentials and tickets as they are"}, nil
	})
}

// retireTwin deletes one account as the administrator's Delete does: the row
// stays (its tickets and history stay with it), it stops authenticating, and
// what it held is revoked, so migration 000090 later retires its address. The
// last administrator and a service account are refused, as the web refuses them.
//
// What the web delete does, in the order it does it (SoftDeleteUserUnlessLastAdmin,
// then the session sweep, then UnassignForUser): lock the administrators, refuse
// unless another live administrator remains, mark the row deleted and move its
// session epoch, delete its sessions, API keys, MCP connections and pending
// connection approvals, put its open tickets back in the queue and drop its
// follow of each (audited as unfollowed). What the schema does not have is
// skipped. This is a second implementation of those steps, not the web code: the
// web code is written against the current schema (its statements name columns
// and tables a 1.2 database does not have), and this has to run on that
// database. TestEmailTwinsRetire_LeavesWhatTheWebDeleteLeaves runs both on one
// current database and compares everything they leave. Webhooks and staff mail
// for the unassigned tickets are not sent: no server is running to send them.
func retireTwin(ctx context.Context, db *sql.DB, id uuid.UUID, confirm bool, out io.Writer) error {
	return inPlan(ctx, db, confirm, out, func(tx *sql.Tx, s shape) ([]string, error) {
		// The administrators first, in id order, as the web statement locks them,
		// so the guard and the delete see one set of administrators.
		rows, err := tx.QueryContext(ctx, `SELECT id FROM users
			WHERE role = 'admin' AND deleted_at IS NULL AND disabled = FALSE ORDER BY id FOR UPDATE`)
		if err != nil {
			return nil, fmt.Errorf("reading the administrators: %w", err)
		}
		others := 0
		for rows.Next() {
			var a uuid.UUID
			if err := rows.Scan(&a); err != nil {
				rows.Close()
				return nil, fmt.Errorf("reading the administrators: %w", err)
			}
			if a != id {
				others++
			}
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("reading the administrators: %w", err)
		}
		rows.Close()

		var deleted, service, enabledAdmin bool
		var address, name string
		err = tx.QueryRowContext(ctx, `SELECT deleted_at IS NOT NULL, `+s.column("users", "service_account", "false")+
			`, role = 'admin' AND NOT disabled, email, display_name FROM users WHERE id = $1 FOR UPDATE`, id).
			Scan(&deleted, &service, &enabledAdmin, &address, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("no account with the id %s", id)
		}
		if err != nil {
			return nil, fmt.Errorf("reading the account: %w", err)
		}
		switch {
		case deleted:
			return nil, fmt.Errorf("account %s is already deleted: migration 000090 retires the address of a deleted account (where the schema is at 90, it has), so there is nothing to delete", id)
		case service:
			return nil, fmt.Errorf("account %s is the service account of an OAuth client: delete the client instead, in the web app", id)
		}
		if err := requireTwin(ctx, tx, id); err != nil {
			return nil, err
		}
		switch {
		case others == 0 && enabledAdmin:
			return nil, fmt.Errorf("account %s: this is the only administrator, so it cannot be deleted", id)
		case others == 0:
			return nil, fmt.Errorf("account %s: there is no enabled administrator, so no account can be deleted; enable one first", id)
		}

		set := "deleted_at = now(), updated_at = now()"
		if s.hasColumn("users", "session_epoch") {
			set += ", session_epoch = session_epoch + 1"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET `+set+` WHERE id = $1`, id); err != nil {
			return nil, fmt.Errorf("deleting the account: %w", err)
		}

		// What the account held. The MCP connection tables go with the grants
		// (a pending approval has its own table); each is skipped on a schema
		// that does not have it.
		revoke := func(table string) (int64, error) {
			if !s.hasTable(table) {
				return 0, nil
			}
			res, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id = $1`, id)
			if err != nil {
				return 0, fmt.Errorf("revoking from %s: %w", table, err)
			}
			return res.RowsAffected()
		}
		sessions, err := revoke("sessions")
		if err != nil {
			return nil, err
		}
		keys, err := revoke("api_keys")
		if err != nil {
			return nil, err
		}
		conns, err := revoke("oauth_grants")
		if err != nil {
			return nil, err
		}
		if _, err := revoke("oauth_authorization_requests"); err != nil {
			return nil, err
		}

		// Open tickets go back in the queue; a resolved or closed one keeps who
		// handled it (UnassignTicketsForUser).
		trows, err := tx.QueryContext(ctx, `UPDATE tickets SET assignee_user_id = NULL, updated_at = now()
			WHERE assignee_user_id = $1 AND resolved_at IS NULL AND closed_at IS NULL RETURNING id`, id)
		if err != nil {
			return nil, fmt.Errorf("returning its open tickets to the queue: %w", err)
		}
		var tickets []uuid.UUID
		for trows.Next() {
			var t uuid.UUID
			if err := trows.Scan(&t); err != nil {
				trows.Close()
				return nil, fmt.Errorf("returning its open tickets to the queue: %w", err)
			}
			tickets = append(tickets, t)
		}
		if err := trows.Err(); err != nil {
			return nil, fmt.Errorf("returning its open tickets to the queue: %w", err)
		}
		trows.Close()

		entries := []audit.Entry{{
			EntityType: "user", EntityID: id, Action: "account_deleted",
			After: consolePayload(map[string]any{
				"sessions_ended": sessions, "keys_revoked": keys, "connections_revoked": conns,
				"tickets_unassigned": len(tickets),
			}),
		}}
		if keys > 0 {
			entries = append(entries, audit.Entry{
				EntityType: "user", EntityID: id, Action: "api_keys_revoked",
				After: map[string]any{"keys_revoked": keys, "key_revocation_reason": user.ConnReasonDeleted},
			})
		}
		if conns > 0 {
			c := connection.UserRevokedEntry(time.Now(), nil, id, conns, user.ConnReasonDeleted)
			entries = append(entries, c)
		}
		// Taken off a ticket, the account stops following it (dropAssigneeFollow):
		// a follow row, if there is one, goes and is audited as unfollowed. The
		// follows of tickets the account keeps stay, as on the web.
		follows := 0
		for _, t := range tickets {
			entries = append(entries, audit.Entry{
				EntityType: "ticket", EntityID: t, Action: "unassigned",
				Before: map[string]any{"assignee_user_id": id.String()},
				After:  consolePayload(map[string]any{"assignee_user_id": nil}),
			})
			if !s.hasTable("ticket_followers") {
				continue
			}
			res, err := tx.ExecContext(ctx, `DELETE FROM ticket_followers WHERE ticket_id = $1 AND user_id = $2`, t, id)
			if err != nil {
				return nil, fmt.Errorf("dropping the follow of a ticket returned to the queue: %w", err)
			}
			if n, err := res.RowsAffected(); err != nil {
				return nil, fmt.Errorf("dropping the follow of a ticket returned to the queue: %w", err)
			} else if n > 0 {
				follows++
				entries = append(entries, audit.Entry{
					EntityType: "ticket", EntityID: t, Action: "unfollowed",
					Before: map[string]any{"following": true, "assignee_user_id": id.String()},
					After:  consolePayload(map[string]any{"following": false, "assignee_user_id": nil}),
				})
			}
		}
		for _, e := range entries {
			if err := writeEntry(ctx, tx, s, e); err != nil {
				return nil, err
			}
		}
		return []string{
			fmt.Sprintf("delete account %s, %s (%q); the row, its tickets and its history stay", id, escaped(address), name),
			fmt.Sprintf("end %d session(s), delete %d API key(s) and %d MCP connection(s)", sessions, keys, conns),
			fmt.Sprintf("return %d open ticket(s) to the queue and drop its follow of %d of them", len(tickets), follows),
			"migration 000090 then retires its address",
		}, nil
	})
}
