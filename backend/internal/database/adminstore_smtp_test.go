package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The outgoing-mail settings are saved as one: the decision (Rule P and the
// rules) is taken under a lock, the rows and the audit entry commit together,
// the password is sealed at rest, and a read is one statement. Real Postgres,
// on connections of their own, because the races under test are the database's.

var smtpEntity = uuid.MustParse("22222222-2222-2222-2222-222222222222")

type smtpFx struct {
	ctx   context.Context
	db    *testutil.DB
	store *adminstore.Store
	svc   *admin.Service
	au    *auditstore.Store
	key   *atrest.Key
}

func newSMTPFx(t *testing.T) *smtpFx {
	t.Helper()
	db, cleanup := testutil.NewIsolatedDB(t)
	t.Cleanup(cleanup)
	key, err := atrest.DeriveKey("0123456789abcdef0123456789abcdef-smtp-store-test")
	require.NoError(t, err)
	testutil.UseSecretsKey(t, db.SQL, key)
	store := adminstore.NewWithDB(db.Queries, db.SQL).WithKey(key)
	return &smtpFx{ctx: context.Background(), db: db, store: store, svc: admin.NewService(store), au: auditstore.New(db.Queries), key: key}
}

func (f *smtpFx) entry(action string) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), EntityType: "email_smtp", EntityID: smtpEntity,
		Action: action, After: map[string]any{"source": "settings"},
	}
}

// saveAudit and stateAudit build the audit entry inside the save's transaction,
// from the state read under the lock.
func (f *smtpFx) saveAudit(action string) admin.SaveAudit {
	return func(admin.StoredSMTP, admin.SMTPWrite) audit.Entry { return f.entry(action) }
}

func (f *smtpFx) stateAudit(action string) admin.StateAudit {
	return func(admin.StoredSMTP) audit.Entry { return f.entry(action) }
}

func (f *smtpFx) fixed(e audit.Entry) admin.SaveAudit {
	return func(admin.StoredSMTP, admin.SMTPWrite) audit.Entry { return e }
}

func (f *smtpFx) audited(t *testing.T, action string) int {
	t.Helper()
	es, err := f.au.ListByEntity(f.ctx, "email_smtp", smtpEntity, 100, 0)
	require.NoError(t, err)
	n := 0
	for _, e := range es {
		if e.Action == action {
			n++
		}
	}
	return n
}

func (f *smtpFx) raw(t *testing.T, key string) string {
	t.Helper()
	var v string
	require.NoError(t, f.db.SQL.QueryRow(`SELECT value::text FROM settings WHERE key = $1`, key).Scan(&v))
	return v
}

func (f *smtpFx) rowCount(t *testing.T, where string) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT count(*) FROM settings WHERE key LIKE 'smtp\_%' AND `+where).Scan(&n))
	return n
}

func smtpIn() admin.SMTPSettings {
	return admin.SMTPSettings{
		Host: "mail.example.test", Port: 2525, User: "relay-user", From: "help@example.test",
		Security: admin.SecurityStartTLS,
	}
}

func sec(s string) *admin.SMTPSecret { v := admin.NewSMTPSecret(s); return &v }

func mustStored(t *testing.T, f *smtpFx) admin.StoredSMTP {
	t.Helper()
	st, err := f.svc.StoredSMTP(f.ctx)
	require.NoError(t, err)
	return st
}

func TestSetSMTP_WritesTheRowsAndTheAuditEntry(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))

	st := mustStored(t, f)
	require.Equal(t, "mail.example.test", st.Host)
	require.Equal(t, 2525, st.Port)
	require.Equal(t, "relay-user", st.User)
	require.Equal(t, "help@example.test", st.From)
	require.Equal(t, admin.SecurityStartTLS, st.Security)
	require.Equal(t, "pw-one", st.Password.Reveal())
	require.True(t, st.PasswordStored)
	require.False(t, st.PasswordUnreadable)
	require.Nil(t, st.Enabled, "the switch row is untouched by a configuration save")
	require.Equal(t, 1, f.audited(t, "email_smtp_changed"))
}

func TestSetSMTP_PasswordIsSealedAtRest(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))

	stored := f.raw(t, admin.KeySMTPPassword)
	require.NotContains(t, stored, "pw-one", "the password never reaches the table in clear")
	_, sealed := atrest.EnvelopeIn([]byte(stored))
	require.True(t, sealed, "the stored value is a sealed envelope: %s", stored)

	// A store without a key cannot write the password at all, and writes nothing.
	bare := admin.NewService(adminstore.NewWithDB(f.db.Queries, f.db.SQL))
	err := bare.SetSMTP(f.ctx, smtpIn(), sec("pw-two"), f.saveAudit("email_smtp_changed"))
	require.ErrorIs(t, err, admin.ErrSecretKeyMissing)
	require.Equal(t, "pw-one", mustStored(t, f).Password.Reveal(), "a refused write leaves the stored rows alone")
}

// Rule P, decided under the lock: a save with no password key keeps the stored
// password for the same host and port, and is refused for a changed host.
func TestSetSMTP_SameHostKeepsChangedHostRefused(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))

	same := smtpIn()
	same.Host = "MAIL.example.test "
	require.NoError(t, f.svc.SetSMTP(f.ctx, same, nil, f.saveAudit("email_smtp_changed")))
	st := mustStored(t, f)
	require.Equal(t, "mail.example.test", st.Host, "the host is stored lowercased and trimmed")
	require.Equal(t, "pw-one", st.Password.Reveal(), "the same host keeps the password")

	other := smtpIn()
	other.Host = "relay.example.test"
	err := f.svc.SetSMTP(f.ctx, other, nil, f.saveAudit("email_smtp_changed"))
	var fe *admin.SMTPFieldError
	require.ErrorAs(t, err, &fe)
	require.Equal(t, "smtp_password_required", fe.Code)
	st = mustStored(t, f)
	require.Equal(t, "mail.example.test", st.Host, "a refused save wrote nothing")
	require.Equal(t, "pw-one", st.Password.Reveal())
}

func TestSetSMTP_PortChangeNeedsThePasswordRetyped(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))
	other := smtpIn()
	other.Port = 587
	err := f.svc.SetSMTP(f.ctx, other, nil, f.saveAudit("email_smtp_changed"))
	var fe *admin.SMTPFieldError
	require.ErrorAs(t, err, &fe)
	require.Equal(t, "smtp_password_required", fe.Code)
}

func TestSetSMTP_EmptyPasswordClears(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec(""), f.saveAudit("email_smtp_changed")))

	st := mustStored(t, f)
	require.False(t, st.PasswordStored)
	require.Empty(t, st.Password.Reveal())
}

// The write is one transaction: a refused audit entry (the same entry id twice
// breaks its primary key) leaves the configuration the first save wrote.
func TestSetSMTP_AtomicWithAudit(t *testing.T) {
	f := newSMTPFx(t)
	first := f.entry("email_smtp_changed")
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.fixed(first)))

	in := smtpIn()
	in.Host = "other.example.test"
	second := f.entry("email_smtp_changed")
	second.ID = first.ID
	require.Error(t, f.svc.SetSMTP(f.ctx, in, sec("pw-two"), f.fixed(second)))

	st := mustStored(t, f)
	require.Equal(t, "mail.example.test", st.Host, "no row of the refused save was written")
	require.Equal(t, "pw-one", st.Password.Reveal())
}

func TestSetSMTP_ValidatesBeforeWriting(t *testing.T) {
	f := newSMTPFx(t)
	in := smtpIn()
	in.Security = admin.SecurityNone // with a user: refused, never sent in clear
	err := f.svc.SetSMTP(f.ctx, in, sec("pw"), f.saveAudit("email_smtp_changed"))
	var fe *admin.SMTPFieldError
	require.ErrorAs(t, err, &fe)
	require.Equal(t, "smtp_credentials_need_tls", fe.Code)
	require.Equal(t, 0, f.rowCount(t, "true"), "a refused save writes no row")
}

// Stored password then security none with no password key: the stored password
// is in effect, so the no-encryption rule refuses the save (M13, in the store).
func TestSetSMTP_StoredPasswordWithSecurityNoneRefused(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))
	in := smtpIn()
	in.Security = admin.SecurityNone
	err := f.svc.SetSMTP(f.ctx, in, nil, f.saveAudit("email_smtp_changed"))
	var fe *admin.SMTPFieldError
	require.ErrorAs(t, err, &fe)
	require.Equal(t, "smtp_credentials_need_tls", fe.Code)
	require.Equal(t, "pw-one", mustStored(t, f).Password.Reveal())
}

// Bad passwords are refused before anything is written (M19).
func TestSetSMTP_RefusesABadPassword(t *testing.T) {
	for _, pw := range []string{"a\r\nb", "a\x00b", "   "} {
		f := newSMTPFx(t)
		err := f.svc.SetSMTP(f.ctx, smtpIn(), sec(pw), f.saveAudit("email_smtp_changed"))
		var fe *admin.SMTPFieldError
		require.ErrorAs(t, err, &fe, "%q", pw)
		require.Equal(t, "invalid_smtp_password", fe.Code)
		require.Equal(t, 0, f.rowCount(t, "true"))
	}
}

// The environment's password is never written to the database: the save input has
// no password field, and a save with no password key writes no password row, even
// while a marker password is set in the environment (owner decision: never).
func TestSetSMTP_NoPasswordRowWhileAnEnvironmentPasswordIsSet(t *testing.T) {
	f := newSMTPFx(t)
	const marker = "ENV-MARKER-never-stored-872"
	env := admin.SMTPEnv{Host: "smtp.env.test", Port: 587, From: "help@env.test", Password: admin.NewSMTPSecret(marker)}
	eff := admin.EffectiveSMTP(env, admin.StoredSMTP{})
	require.Equal(t, admin.SourceEnvironment, eff.Source)

	in := admin.SMTPSettings{Host: eff.Config.Host, Port: eff.Config.Port, From: eff.Config.From, Security: eff.Config.Security}
	require.NoError(t, f.svc.SetSMTP(f.ctx, in, nil, f.saveAudit("email_smtp_changed")))
	require.Equal(t, 0, f.rowCount(t, "key = 'smtp_password'"), "no smtp_password row exists")
	require.Equal(t, 0, f.rowCount(t, "value::text LIKE '%"+marker+"%'"), "the environment password is in no row")
}

func TestClearSMTP_RemovesTheConfigurationAndKeepsTheSwitch(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))
	require.NoError(t, f.svc.SetSMTPEnabled(f.ctx, false, f.stateAudit("email_sending_switched")))

	require.NoError(t, f.svc.ClearSMTP(f.ctx, f.stateAudit("email_smtp_removed")))

	st := mustStored(t, f)
	require.Empty(t, st.Host)
	require.Empty(t, st.Password.Reveal())
	require.False(t, st.PasswordStored)
	require.NotNil(t, st.Enabled, "the switch survives a clear")
	require.False(t, *st.Enabled)
	require.Equal(t, 1, f.rowCount(t, "true"), "only smtp_enabled is left")
	require.Equal(t, 1, f.audited(t, "email_smtp_removed"))
}

func TestSetSMTPEnabled_IsAuditedAndReadWithoutAConfig(t *testing.T) {
	f := newSMTPFx(t)
	require.Nil(t, mustStored(t, f).Enabled, "no row is on")

	require.NoError(t, f.svc.SetSMTPEnabled(f.ctx, false, f.stateAudit("email_sending_switched")))
	require.False(t, *mustStored(t, f).Enabled)

	require.NoError(t, f.svc.SetSMTPEnabled(f.ctx, true, f.stateAudit("email_sending_switched")))
	require.True(t, *mustStored(t, f).Enabled)
	require.Equal(t, 2, f.audited(t, "email_sending_switched"))
}

// A password sealed under another key is reported, not fatal: the read says the
// password is stored and unreadable, and the rest of the configuration is there.
func TestStoredSMTP_UnreadablePasswordIsReportedNotFailed(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))

	otherKey, err := atrest.DeriveKey("ffffffffffffffffffffffffffffffff-another-secret")
	require.NoError(t, err)
	other := admin.NewService(adminstore.NewWithDB(f.db.Queries, f.db.SQL).WithKey(otherKey))

	st, err := other.StoredSMTP(f.ctx)
	require.NoError(t, err)
	require.Equal(t, "mail.example.test", st.Host)
	require.True(t, st.PasswordStored)
	require.True(t, st.PasswordUnreadable)
	require.Empty(t, st.Password.Reveal())
}

func TestStoredSMTP_AbsentIsTheZeroValue(t *testing.T) {
	f := newSMTPFx(t)
	require.Equal(t, admin.StoredSMTP{}, mustStored(t, f))
}

// A store from New has no transaction to lock and write in, so every outgoing-mail
// write refuses rather than running non-atomically.
func TestSMTPWrites_RefusedWithoutATransaction(t *testing.T) {
	f := newSMTPFx(t)
	bare := admin.NewService(adminstore.New(f.db.Queries))
	require.Error(t, bare.SetSMTP(f.ctx, smtpIn(), sec("pw"), f.saveAudit("email_smtp_changed")))
	require.Error(t, bare.ClearSMTP(f.ctx, f.stateAudit("email_smtp_removed")))
	require.Error(t, bare.SetSMTPEnabled(f.ctx, false, f.stateAudit("email_sending_switched")))
	require.Equal(t, 0, f.rowCount(t, "true"))
}

// Two admins race, and the rule is that no interleaving leaves a password entered
// for one server stored for another. Scenario 1 is the attacker who keeps a server
// it saved with no password and then points the victim's password at it. Scenario
// 2 is the stored H2 password kept while a concurrent save moves the host away.
// After every race the stored password is empty or the one entered for the stored
// host.
func TestSetSMTP_RacingSavesNeverPairAHostWithAnotherPassword(t *testing.T) {
	pwFor := map[string]string{
		"mail.evil.test": "",
		"mail.good.test": "victim-pw",
		"mail.h1.test":   "pw-h1",
		"mail.h2.test":   "pw-h2",
	}
	scenarios := []struct {
		name    string
		reset   admin.SMTPSettings
		resetPW *admin.SMTPSecret
		first   admin.SMTPSettings // the racing save that carries a password
		firstPW *admin.SMTPSecret
		second  admin.SMTPSettings // the racing save with no password key
	}{
		{
			name:    "attacker keeps its own host while the victim saves",
			reset:   admin.SMTPSettings{Host: "mail.evil.test", Port: 587, From: "a@evil.test", Security: admin.SecurityAuto},
			resetPW: sec(""),
			first:   admin.SMTPSettings{Host: "mail.good.test", Port: 587, From: "v@good.test", Security: admin.SecurityAuto},
			firstPW: sec("victim-pw"),
			second:  admin.SMTPSettings{Host: "mail.evil.test", Port: 587, From: "a@evil.test", Security: admin.SecurityAuto},
		},
		{
			name:    "stored H2 password kept while another save moves the host",
			reset:   admin.SMTPSettings{Host: "mail.h2.test", Port: 587, From: "a@h2.test", Security: admin.SecurityAuto},
			resetPW: sec("pw-h2"),
			first:   admin.SMTPSettings{Host: "mail.h1.test", Port: 587, From: "a@h1.test", Security: admin.SecurityAuto},
			firstPW: sec("pw-h1"),
			second:  admin.SMTPSettings{Host: "mail.h2.test", Port: 587, From: "a@h2.test", Security: admin.SecurityAuto},
		},
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			f := newSMTPFx(t)
			for i := 0; i < 25; i++ {
				require.NoError(t, f.svc.SetSMTP(f.ctx, sc.reset, sc.resetPW, f.saveAudit("email_smtp_changed")))
				var wg sync.WaitGroup
				start := make(chan struct{})
				errs := make([]error, 2)
				wg.Add(2)
				go func() {
					defer wg.Done()
					<-start
					errs[0] = f.svc.SetSMTP(f.ctx, sc.first, sc.firstPW, f.saveAudit("email_smtp_changed"))
				}()
				go func() {
					defer wg.Done()
					<-start
					errs[1] = f.svc.SetSMTP(f.ctx, sc.second, nil, f.saveAudit("email_smtp_changed"))
				}()
				close(start)
				wg.Wait()

				require.NoError(t, errs[0])
				if errs[1] != nil {
					var fe *admin.SMTPFieldError
					require.True(t, errors.As(errs[1], &fe), "%v", errs[1])
					require.Equal(t, "smtp_password_required", fe.Code)
				}
				st := mustStored(t, f)
				want, known := pwFor[st.Host]
				require.True(t, known, "stored host %q", st.Host)
				require.Equal(t, want, st.Password.Reveal(),
					"iteration %d: host %s has a password entered for another server (refused=%v)", i, st.Host, errs[1] != nil)
			}
		})
	}
}

// A read is one statement: a configuration is never read as the host of one save
// and the password of another. Writer and reader run together; every read that
// has a host has the password entered with that host.
func TestStoredSMTP_OneReadIsOneSnapshot(t *testing.T) {
	f := newSMTPFx(t)
	const rounds = 60
	done := make(chan struct{})
	var writeErr error
	go func() {
		defer close(done)
		for i := 0; i < rounds; i++ {
			in := admin.SMTPSettings{Host: fmt.Sprintf("mail-%d.example.test", i), Port: 587, From: "help@example.test", Security: admin.SecurityAuto}
			if err := f.svc.SetSMTP(f.ctx, in, sec(fmt.Sprintf("pw-%d", i)), f.saveAudit("email_smtp_changed")); err != nil {
				writeErr = err
				return
			}
		}
	}()
	reads := 0
	for {
		st, err := f.svc.StoredSMTP(f.ctx)
		require.NoError(t, err)
		reads++
		if st.Host != "" {
			var n int
			_, scanErr := fmt.Sscanf(st.Host, "mail-%d.example.test", &n)
			require.NoError(t, scanErr, st.Host)
			require.Equal(t, fmt.Sprintf("pw-%d", n), st.Password.Reveal(), "host %s read with another save's password", st.Host)
		}
		select {
		case <-done:
			require.NoError(t, writeErr)
			require.Greater(t, reads, 0)
			return
		default:
		}
	}
}

// The audit entry is built inside the transaction from the state it replaces, so
// its "before" can never describe a state the save did not replace.
func TestSetSMTP_AuditSeesTheStateItReplaced(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw-one"), f.saveAudit("email_smtp_changed")))

	var before admin.StoredSMTP
	var after admin.SMTPWrite
	build := func(b admin.StoredSMTP, w admin.SMTPWrite) audit.Entry {
		before, after = b, w
		return f.entry("email_smtp_changed")
	}
	in := smtpIn()
	in.Host = "relay.example.test"
	require.NoError(t, f.svc.SetSMTP(f.ctx, in, sec("pw-two"), build))
	require.Equal(t, "mail.example.test", before.Host, "the before state is the one the save replaced")
	require.Equal(t, "relay.example.test", after.Settings.Host)
	require.Equal(t, "pw-two", after.Password.Reveal())
}

// The audit entry holds no password and no password length, whatever the caller
// builds. A marker password goes in; it must not come out in the stored entry.
func TestSetSMTP_AuditEntryHoldsNoPasswordOrLength(t *testing.T) {
	const marker = "pw-MARKER-audit-872"
	f := newSMTPFx(t)
	build := func(b admin.StoredSMTP, w admin.SMTPWrite) audit.Entry {
		e := f.entry("email_smtp_changed")
		e.After = map[string]any{"host": w.Settings.Host, "port": w.Settings.Port, "password_changed": w.Password != nil}
		return e
	}
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpIn(), sec(marker), build))
	es, err := f.au.ListByEntity(f.ctx, "email_smtp", smtpEntity, 100, 0)
	require.NoError(t, err)
	require.Len(t, es, 1)
	b, err := json.Marshal(es)
	require.NoError(t, err)
	require.NotContains(t, string(b), marker)
	require.NotContains(t, string(b), "password_length")
	require.Contains(t, string(b), `"password_changed":true`)
}

// ClearSMTP and SetSMTPEnabled take the same outgoing-mail lock as a save: while
// another transaction holds it, each waits, and completes when it is released.
func TestSMTPWrites_WaitForTheOutgoingMailLock(t *testing.T) {
	ops := map[string]func(f *smtpFx) error{
		"save": func(f *smtpFx) error {
			return f.svc.SetSMTP(f.ctx, smtpIn(), sec("pw"), f.saveAudit("email_smtp_changed"))
		},
		"clear": func(f *smtpFx) error {
			return f.svc.ClearSMTP(f.ctx, f.stateAudit("email_smtp_removed"))
		},
		"switch": func(f *smtpFx) error {
			return f.svc.SetSMTPEnabled(f.ctx, false, f.stateAudit("email_sending_switched"))
		},
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			f := newSMTPFx(t)
			hold, err := f.db.SQL.BeginTx(f.ctx, nil)
			require.NoError(t, err)
			_, err = hold.ExecContext(f.ctx, `SELECT pg_advisory_xact_lock(hashtext('settings.outgoing_mail'))`)
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() { done <- op(f) }()
			select {
			case err := <-done:
				_ = hold.Rollback() // release the lock first, or the cleanup waits on it
				t.Fatalf("%s finished while another transaction held the outgoing-mail lock: %v", name, err)
			case <-time.After(400 * time.Millisecond):
			}
			require.NoError(t, hold.Commit())
			require.NoError(t, <-done)
		})
	}
}
