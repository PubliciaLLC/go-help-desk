package database_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The outgoing-mail settings are written as one: the rows and the audit entry
// commit together or not at all, the password is sealed at rest, and a read
// reports a password that does not open rather than failing. Real Postgres, on
// connections of their own, because the atomicity under test is the database's.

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
	store := adminstore.NewWithDB(db.Queries, db.SQL).WithKey(key)
	return &smtpFx{ctx: context.Background(), db: db, store: store, svc: admin.NewService(store), au: auditstore.New(db.Queries), key: key}
}

func (f *smtpFx) entry(action string) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), EntityType: "email_smtp", EntityID: smtpEntity,
		Action: action, After: map[string]any{"source": "settings"},
	}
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

func (f *smtpFx) rowCount(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT count(*) FROM settings WHERE key LIKE 'smtp\_%'`).Scan(&n))
	return n
}

func smtpCfg() admin.SMTPConfig {
	return admin.SMTPConfig{
		Host: "mail.example.test", Port: 2525, User: "relay-user", From: "help@example.test",
		Security: admin.SecurityStartTLS,
	}
}

func strp(s string) *string { return &s }

func TestSetSMTP_WritesTheRowsAndTheAuditEntry(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp("pw-one"), f.entry("email_smtp_changed")))

	st, err := f.svc.StoredSMTP(f.ctx)
	require.NoError(t, err)
	require.Equal(t, "mail.example.test", st.Host)
	require.Equal(t, 2525, st.Port)
	require.Equal(t, "relay-user", st.User)
	require.Equal(t, "help@example.test", st.From)
	require.Equal(t, admin.SecurityStartTLS, st.Security)
	require.Equal(t, "pw-one", st.Password)
	require.True(t, st.PasswordStored)
	require.False(t, st.PasswordUnreadable)
	require.Nil(t, st.Enabled, "the switch row is untouched by a configuration save")
	require.Equal(t, 1, f.audited(t, "email_smtp_changed"))
}

func TestSetSMTP_PasswordIsSealedAtRest(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp("pw-one"), f.entry("email_smtp_changed")))

	stored := f.raw(t, admin.KeySMTPPassword)
	require.NotContains(t, stored, "pw-one", "the password never reaches the table in clear")
	_, sealed := atrest.EnvelopeIn([]byte(stored))
	require.True(t, sealed, "the stored value is a sealed envelope: %s", stored)

	// A store without a key cannot write the password at all, and writes nothing.
	bare := admin.NewService(adminstore.NewWithDB(f.db.Queries, f.db.SQL))
	err := bare.SetSMTP(f.ctx, smtpCfg(), strp("pw-two"), f.entry("email_smtp_changed"))
	require.ErrorIs(t, err, admin.ErrSecretKeyMissing)
	require.Equal(t, "pw-one", mustStored(t, f).Password, "a refused write leaves the stored rows alone")
}

func mustStored(t *testing.T, f *smtpFx) admin.StoredSMTP {
	t.Helper()
	st, err := f.svc.StoredSMTP(f.ctx)
	require.NoError(t, err)
	return st
}

func TestSetSMTP_NilPasswordKeepsTheStoredOne(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp("pw-one"), f.entry("email_smtp_changed")))

	cfg := smtpCfg()
	cfg.Host = "relay.example.test"
	require.NoError(t, f.svc.SetSMTP(f.ctx, cfg, nil, f.entry("email_smtp_changed")))

	st := mustStored(t, f)
	require.Equal(t, "relay.example.test", st.Host)
	require.Equal(t, "pw-one", st.Password, "no password key keeps the row as it is")
}

func TestSetSMTP_EmptyPasswordClears(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp("pw-one"), f.entry("email_smtp_changed")))
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp(""), f.entry("email_smtp_changed")))

	st := mustStored(t, f)
	require.False(t, st.PasswordStored)
	require.Empty(t, st.Password)
}

// The write is one transaction: a refused audit entry (the same entry id twice
// breaks its primary key) leaves the configuration the first save wrote.
func TestSetSMTP_AtomicWithAudit(t *testing.T) {
	f := newSMTPFx(t)
	first := f.entry("email_smtp_changed")
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp("pw-one"), first))

	cfg := smtpCfg()
	cfg.Host = "other.example.test"
	second := f.entry("email_smtp_changed")
	second.ID = first.ID
	require.Error(t, f.svc.SetSMTP(f.ctx, cfg, strp("pw-two"), second))

	st := mustStored(t, f)
	require.Equal(t, "mail.example.test", st.Host, "no row of the refused save was written")
	require.Equal(t, "pw-one", st.Password)
}

func TestSetSMTP_ValidatesBeforeWriting(t *testing.T) {
	f := newSMTPFx(t)
	cfg := smtpCfg()
	cfg.Security = admin.SecurityNone // with a user: refused, never sent in clear
	err := f.svc.SetSMTP(f.ctx, cfg, strp("pw"), f.entry("email_smtp_changed"))
	var fe *admin.SMTPFieldError
	require.True(t, errors.As(err, &fe))
	require.Equal(t, "smtp_credentials_need_tls", fe.Code)
	require.Equal(t, 0, f.rowCount(t), "a refused save writes no row")
}

func TestClearSMTP_RemovesTheConfigurationAndKeepsTheSwitch(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp("pw-one"), f.entry("email_smtp_changed")))
	require.NoError(t, f.svc.SetSMTPEnabled(f.ctx, false, f.entry("email_sending_switched")))

	require.NoError(t, f.svc.ClearSMTP(f.ctx, f.entry("email_smtp_removed")))

	st := mustStored(t, f)
	require.Empty(t, st.Host)
	require.Empty(t, st.Password)
	require.False(t, st.PasswordStored)
	require.NotNil(t, st.Enabled, "the switch survives a clear")
	require.False(t, *st.Enabled)
	require.Equal(t, 1, f.rowCount(t), "only smtp_enabled is left")
	require.Equal(t, 1, f.audited(t, "email_smtp_removed"))
}

func TestSetSMTPEnabled_IsAuditedAndReadWithoutAConfig(t *testing.T) {
	f := newSMTPFx(t)
	st := mustStored(t, f)
	require.Nil(t, st.Enabled, "no row is on")

	require.NoError(t, f.svc.SetSMTPEnabled(f.ctx, false, f.entry("email_sending_switched")))
	require.False(t, *mustStored(t, f).Enabled)

	require.NoError(t, f.svc.SetSMTPEnabled(f.ctx, true, f.entry("email_sending_switched")))
	require.True(t, *mustStored(t, f).Enabled)
	require.Equal(t, 2, f.audited(t, "email_sending_switched"))
}

// A password sealed under another key is reported, not fatal: the read says
// the password is stored and unreadable, and the rest of the configuration is
// still there.
func TestStoredSMTP_UnreadablePasswordIsReportedNotFailed(t *testing.T) {
	f := newSMTPFx(t)
	require.NoError(t, f.svc.SetSMTP(f.ctx, smtpCfg(), strp("pw-one"), f.entry("email_smtp_changed")))

	otherKey, err := atrest.DeriveKey("ffffffffffffffffffffffffffffffff-another-secret")
	require.NoError(t, err)
	other := admin.NewService(adminstore.NewWithDB(f.db.Queries, f.db.SQL).WithKey(otherKey))

	st, err := other.StoredSMTP(f.ctx)
	require.NoError(t, err)
	require.Equal(t, "mail.example.test", st.Host)
	require.True(t, st.PasswordStored)
	require.True(t, st.PasswordUnreadable)
	require.Empty(t, st.Password)
}

func TestStoredSMTP_AbsentIsTheZeroValue(t *testing.T) {
	f := newSMTPFx(t)
	st, err := f.svc.StoredSMTP(f.ctx)
	require.NoError(t, err)
	require.Equal(t, admin.StoredSMTP{}, st)
}
