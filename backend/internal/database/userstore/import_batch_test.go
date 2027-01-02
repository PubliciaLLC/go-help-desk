package userstore_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A whole file's accounts against a real Postgres (#876): one transaction, and
// what happens when part of it fails. Every database here is the test's own and
// commits, because what is rolled back is the point.

// badName is a display name the constraint refuseBadNames adds turns away, which
// stands for anything the database refuses that the Go checks let through.
const badName = "REFUSE ME"

func refuseBadNames(t *testing.T, e *samlEnv) {
	t.Helper()
	e.exec(t, `ALTER TABLE users ADD CONSTRAINT import_test_name CHECK (display_name <> 'REFUSE ME')`)
}

// batchOf is a file of requesters, one for each name, at addresses that sort in
// the order given.
func batchOf(actor uuid.UUID, names ...string) user.ImportBatch {
	b := user.ImportBatch{ActorID: actor, ImportID: uuid.New(), Mode: user.PasswordChoose, Notify: true}
	run := uuid.NewString()[:8]
	for i, n := range names {
		b.Rows = append(b.Rows, user.ImportRow{Email: fmt.Sprintf("%03d-%s@batch.test", i, run), DisplayName: n, Role: user.RoleUser})
	}
	b.Summary = func(done []user.Imported) audit.Entry {
		return audit.Entry{ID: uuid.New(), ActorID: &b.ActorID, EntityType: "user_import", EntityID: b.ImportID,
			Action: "users_imported", After: map[string]any{"import_rows": len(done)}}
	}
	return b
}

// written counts everything an import writes.
func written(t *testing.T, e *samlEnv) [3]int {
	t.Helper()
	return [3]int{
		e.count(t, `SELECT count(*) FROM users`),
		e.count(t, `SELECT count(*) FROM notification_outbox`),
		e.count(t, `SELECT count(*) FROM audit_log`),
	}
}

func importActor(t *testing.T, e *samlEnv) uuid.UUID {
	t.Helper()
	return e.localUser(t, uniqueAddr("import-admin")).ID
}

// A row the database refuses is rejected wherever it is, and every other row is
// created, with its mail and entry.
func TestImportUsers_ARefusedRowDoesNotStopTheRest(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows int
		bad  []int
	}{
		{"first", 9, []int{0}},
		{"middle", 9, []int{4}},
		{"last", 9, []int{8}},
		{"adjacent", 9, []int{3, 4}},
		{"both ends", 9, []int{0, 8}},
		{"all", 5, []int{0, 1, 2, 3, 4}},
		{"the only one", 1, []int{0}},
		{"among many", 500, []int{250}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newCommittedSAMLEnv(t)
			actor := importActor(t, e)
			refuseBadNames(t, e)
			names := make([]string, tc.rows)
			for i := range names {
				names[i] = "Fine"
			}
			for _, i := range tc.bad {
				names[i] = badName
			}
			before := written(t, e)

			done, err := e.svc.Import(e.ctx, batchOf(actor, names...))

			require.NoError(t, err)
			require.Len(t, done, tc.rows)
			for i, d := range done {
				if names[i] == badName {
					require.Equal(t, user.ImportRejected, d.Outcome, "row %d", i)
					require.Equal(t, "23514", d.SQLState)
					require.Equal(t, "import_test_name", d.Constraint)
					continue
				}
				require.Equal(t, user.ImportCreated, d.Outcome, "row %d", i)
			}
			good := tc.rows - len(tc.bad)
			require.Equal(t, [3]int{before[0] + good, before[1] + good, before[2] + good + 1}, written(t, e))
		})
	}
}

// Class 22 is split the same way as class 23.
func TestImportUsers_ARefusedValueIsIsolated(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	actor := importActor(t, e)
	e.exec(t, `CREATE FUNCTION import_test_value() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.display_name = 'REFUSE ME' THEN RAISE EXCEPTION 'no' USING ERRCODE = '22001'; END IF;
			RETURN NEW;
		END $$`)
	e.exec(t, `CREATE TRIGGER import_test_value BEFORE INSERT ON users FOR EACH ROW EXECUTE FUNCTION import_test_value()`)

	done, err := e.svc.Import(e.ctx, batchOf(actor, "Fine", badName, "Fine"))

	require.NoError(t, err)
	require.Equal(t, []user.ImportOutcome{user.ImportCreated, user.ImportRejected, user.ImportCreated},
		[]user.ImportOutcome{done[0].Outcome, done[1].Outcome, done[2].Outcome})
	require.Equal(t, "22001", done[1].SQLState)
}

// A refused row releases nothing: the deleted account keeps its address. One
// that is created beside it takes its deleted holder's.
func TestImportUsers_ARefusedRowReleasesNoAddress(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	actor := importActor(t, e)
	refuseBadNames(t, e)
	b := batchOf(actor, badName, "Fine")
	kept := e.seedDeleted(t, "local", b.Rows[0].Email)
	gave := e.seedDeleted(t, "local", b.Rows[1].Email)

	done, err := e.svc.Import(e.ctx, b)

	require.NoError(t, err)
	require.Equal(t, user.ImportRejected, done[0].Outcome)
	require.Equal(t, user.ImportReleased, done[1].Outcome)
	require.Equal(t, []uuid.UUID{gave.ID}, done[1].Released)
	require.Equal(t, b.Rows[0].Email, e.row(t, kept.ID).Email)
	require.Equal(t, "deleted-"+gave.ID.String()+"@invalid", e.row(t, gave.ID).Email)
	require.NotContains(t, e.auditOf(t, kept.ID), "email_released")
	require.Contains(t, e.auditOf(t, gave.ID), "email_released")
	require.Contains(t, e.auditOf(t, done[1].UserID), "replaced_deleted_user")
}

// failOn makes a statement on table fail with a constraint's SQLSTATE, which is
// what would be split if it came from the insert of the accounts.
func failOn(t *testing.T, e *samlEnv, event, table string) {
	t.Helper()
	e.exec(t, `CREATE FUNCTION import_test_fail() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'injected' USING ERRCODE = '23514'; END $$`)
	e.exec(t, `CREATE TRIGGER import_test_fail BEFORE `+event+` ON `+table+` FOR EACH ROW EXECUTE FUNCTION import_test_fail()`)
}

// A fault anywhere but the insert of the accounts creates nothing and rejects no
// row: it is never split.
func TestImportUsers_AFaultCreatesNothing(t *testing.T) {
	for _, tc := range []struct{ name, event, table string }{
		{"the release of a deleted address", "UPDATE", "users"},
		{"the mail queue", "INSERT", "notification_outbox"},
		{"the audit trail", "INSERT", "audit_log"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newCommittedSAMLEnv(t)
			actor := importActor(t, e)
			b := batchOf(actor, "One", "Two", "Three")
			gone := e.seedDeleted(t, "local", b.Rows[1].Email)
			before := written(t, e)
			failOn(t, e, tc.event, tc.table)

			done, err := e.svc.Import(e.ctx, b)

			require.Error(t, err)
			require.Nil(t, done)
			require.Equal(t, before, written(t, e))
			require.Equal(t, b.Rows[1].Email, e.row(t, gone.ID).Email)
		})
	}
}

// A deadlock reruns the whole import, which leaves one of everything.
func TestImportUsers_ADeadlockRerunsTheImport(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	actor := importActor(t, e)
	// The first audit entry is refused as a deadlock would be. A sequence is not
	// rolled back with the transaction, so the rerun gets through.
	e.exec(t, `CREATE SEQUENCE import_test_once`)
	e.exec(t, `CREATE FUNCTION import_test_once() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF nextval('import_test_once') = 1 THEN RAISE EXCEPTION 'injected' USING ERRCODE = '40P01'; END IF;
			RETURN NEW;
		END $$`)
	e.exec(t, `CREATE TRIGGER import_test_once BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION import_test_once()`)
	before := written(t, e)

	done, err := e.svc.Import(e.ctx, batchOf(actor, "One", "Two", "Three"))

	require.NoError(t, err)
	for _, d := range done {
		require.Equal(t, user.ImportCreated, d.Outcome)
	}
	require.Equal(t, [3]int{before[0] + 3, before[1] + 3, before[2] + 4}, written(t, e))
	require.Greater(t, e.count(t, `SELECT last_value::int FROM import_test_once`), 1, "the fault was hit")
}

// Two imports of overlapping files, written in opposite orders, both finish, and
// each address gets one account.
func TestImportUsers_OverlappingImports(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	actor := importActor(t, e)
	for round := range 5 {
		a := batchOf(actor)
		for i := range 300 {
			a.Rows = append(a.Rows, user.ImportRow{Email: fmt.Sprintf("%d-%03d@overlap.test", round, i), DisplayName: "O", Role: user.RoleUser})
		}
		b := batchOf(actor)
		for i := len(a.Rows) - 1; i >= 0; i -= 1 {
			b.Rows = append(b.Rows, a.Rows[i])
		}
		// Some of the addresses are held by deleted accounts, which both release.
		for i := 0; i < 300; i += 50 {
			e.seedDeleted(t, "local", a.Rows[i].Email)
		}

		var wg sync.WaitGroup
		var done [2][]user.Imported
		var errs [2]error
		start := make(chan struct{})
		for i, batch := range []user.ImportBatch{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				done[i], errs[i] = e.svc.Import(e.ctx, batch)
			}()
		}
		close(start)
		wg.Wait()

		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		made := 0
		for _, d := range append(done[0], done[1]...) {
			switch d.Outcome {
			case user.ImportCreated, user.ImportReleased:
				made++
			default:
				require.Equal(t, user.ImportExists, d.Outcome)
			}
		}
		require.Equal(t, 300, made, "round %d", round)
		require.Equal(t, 300, e.count(t, `SELECT count(*) FROM users WHERE email LIKE $1`, fmt.Sprintf("%d-%%@overlap.test", round)))
	}
}

func TestImportUsers_ACancelledContextCreatesNothing(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	actor := importActor(t, e)
	before := written(t, e)
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()

	_, err := e.svc.Import(ctx, batchOf(actor, "One", "Two"))

	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, before, written(t, e))
}

func TestImportHolders(t *testing.T) {
	e := newCommittedSAMLEnv(t)
	live := e.createLocal(t, uniqueAddr("holder-live"), user.RoleStaff, "Live")
	off := e.createLocal(t, uniqueAddr("holder-off"), user.RoleUser, "Off")
	e.exec(t, `UPDATE users SET disabled = true WHERE id = $1`, off.ID)
	gone := uniqueAddr("holder-gone")
	e.seedDeleted(t, "local", gone)

	got, err := e.svc.ImportHolders(e.ctx, []string{live.Email, off.Email, gone, uniqueAddr("holder-nobody")})

	require.NoError(t, err)
	require.Equal(t, map[string]user.Holder{live.Email: user.HolderLive, off.Email: user.HolderLive, gone: user.HolderDeleted}, got)
}
