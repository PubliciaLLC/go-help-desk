package database_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	sealKeyASecret = "0123456789abcdef0123456789abcdef-sealed-write-A"
	sealKeyBSecret = "0123456789abcdef0123456789abcdef-sealed-write-B"
)

// sealFx is an isolated database with two keys. Each store call runs on its
// own connection (the store's own transaction), so a test can hold a lock on one
// connection while another one waits.
type sealFx struct {
	ctx  context.Context
	db   *testutil.DB
	keyA *atrest.Key
	keyB *atrest.Key
}

func newSealFx(t *testing.T) *sealFx {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	a, err := atrest.DeriveKey(sealKeyASecret)
	require.NoError(t, err)
	b, err := atrest.DeriveKey(sealKeyBSecret)
	require.NoError(t, err)
	return &sealFx{ctx: context.Background(), db: db, keyA: a, keyB: b}
}

// openA starts the database under key A, the way a server does.
func (f *sealFx) openA(t *testing.T) {
	t.Helper()
	_, err := atreststore.Open(f.ctx, f.db.SQL, f.keyA)
	require.NoError(t, err)
}

// rotateToB moves the database from A to B.
func (f *sealFx) rotateToB(t *testing.T) {
	t.Helper()
	rep, err := atreststore.Rotate(f.ctx, f.db.SQL, f.keyA, f.keyB, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
}

// fingerprint reads every stored secret and the audit log as one value. A
// refused write must leave it exactly as it was.
func (f *sealFx) fingerprint(t *testing.T) string {
	t.Helper()
	const q = `SELECT
		(SELECT coalesce(md5(string_agg(key || '=' || value::text, ',' ORDER BY key)), '') FROM settings)
		|| '|' ||
		(SELECT coalesce(md5(string_agg(id::text || secret, ',' ORDER BY id::text)), '') FROM webhook_configs)
		|| '|' ||
		(SELECT coalesce(md5(string_agg(id::text || mfa_secret, ',' ORDER BY id::text)), '') FROM users)
		|| '|' ||
		(SELECT count(*)::text FROM audit_log)`
	var out string
	require.NoError(t, f.db.SQL.QueryRowContext(f.ctx, q).Scan(&out))
	return out
}

// staleAdmin is an admin store that still holds key A, after the database moved
// on. It runs each write on its own transaction, as a server request does.
func (f *sealFx) staleAdmin() *adminstore.Store {
	return adminstore.NewWithDB(dbgen.New(f.db.SQL), f.db.SQL).WithKey(f.keyA)
}

func (f *sealFx) staleAuth() *authstore.Store {
	return authstore.NewWithDB(dbgen.New(f.db.SQL), f.db.SQL).WithKey(f.keyA)
}

func sealTestAudit(action string) audit.Entry {
	return audit.Entry{
		ID:         uuid.New(),
		EntityType: "secrets",
		EntityID:   uuid.Nil,
		Action:     action,
		CreatedAt:  time.Now(),
		Via:        audit.ViaCLI,
	}
}

func sealTestWebhook(id uuid.UUID, secret string) authstore.WebhookConfig {
	return authstore.WebhookConfig{
		ID:        id,
		URL:       "https://example.test/hook",
		Events:    []string{"ticket.created"},
		Secret:    secret,
		Enabled:   true,
		CreatedAt: time.Now(),
	}
}

// TestSealedWrite_RefusedAfterRotation: a stale server, still under A, cannot
// save any sealed secret once the database is rotated to B. Each path refuses
// with ErrSecretKeyChanged, and nothing it would have written changes.
func TestSealedWrite_RefusedAfterRotation(t *testing.T) {
	ctx := context.Background()
	webhookID := uuid.New()
	userID := uuid.New()

	cases := []struct {
		name  string
		setup func(t *testing.T, f *sealFx) // what exists before the stale write
		write func(t *testing.T, f *sealFx) error
	}{
		{"setting", nil, func(t *testing.T, f *sealFx) error {
			return f.staleAdmin().Set(ctx, admin.KeyAttachmentReputationVirusTotalKey, []byte(`"vt-key"`))
		}},
		{"settings batch", nil, func(t *testing.T, f *sealFx) error {
			return f.staleAdmin().SetMany(ctx, map[string][]byte{
				admin.KeyAttachmentReputationPolySwarmKey: []byte(`"ps-key"`),
			}, nil)
		}},
		{"SAML pair", nil, func(t *testing.T, f *sealFx) error {
			_, err := f.staleAdmin().SetSAMLSPPair(ctx, "cert", "key", false, sealTestAudit("saml_set"))
			return err
		}},
		{"SMTP password", nil, func(t *testing.T, f *sealFx) error {
			set := admin.SMTPSettings{Host: "smtp.example.test", Port: 587, From: "help@example.test", Security: admin.SecurityStartTLS}
			pw := admin.NewSMTPSecret("smtp-pass")
			return f.staleAdmin().SaveSMTP(ctx, set, &pw, func(admin.StoredSMTP, admin.SMTPWrite) audit.Entry {
				return sealTestAudit("smtp_saved")
			})
		}},
		{"webhook create", nil, func(t *testing.T, f *sealFx) error {
			return f.staleAuth().CreateWebhook(ctx, sealTestWebhook(uuid.New(), "whsec"))
		}},
		{"webhook update", func(t *testing.T, f *sealFx) {
			// A hook made under B, before the stale store edits it.
			wh := sealTestWebhook(webhookID, "whsec-b")
			require.NoError(t, authstore.NewWithDB(dbgen.New(f.db.SQL), f.db.SQL).WithKey(f.keyB).CreateWebhook(ctx, wh))
		}, func(t *testing.T, f *sealFx) error {
			wh := sealTestWebhook(webhookID, "whsec-a")
			return f.staleAuth().UpdateWebhook(ctx, wh)
		}},
		{"TOTP enrolment", func(t *testing.T, f *sealFx) {
			require.NoError(t, userstore.NewWithDB(dbgen.New(f.db.SQL), f.db.SQL).WithKey(f.keyB).Create(ctx,
				user.User{ID: userID, Email: "enrol@example.test", DisplayName: "E", Role: user.RoleStaff}))
		}, func(t *testing.T, f *sealFx) error {
			_, _, err := userstore.NewWithDB(dbgen.New(f.db.SQL), f.db.SQL).WithKey(f.keyA).
				SetSessionMFA(ctx, userID, "JBSWY3DPEHPK3PXP", 0, 0, false, "", user.FactorChangeEnds{})
			return err
		}},
		{"webhook create audited", nil, func(t *testing.T, f *sealFx) error {
			return f.staleAuth().CreateWebhookAudited(ctx, sealTestWebhook(uuid.New(), "whsec"), sealTestAudit("webhook_created"))
		}},
		{"webhook update audited", func(t *testing.T, f *sealFx) {
			require.NoError(t, authstore.NewWithDB(dbgen.New(f.db.SQL), f.db.SQL).WithKey(f.keyB).CreateWebhook(ctx, sealTestWebhook(webhookID, "whsec-b")))
		}, func(t *testing.T, f *sealFx) error {
			return f.staleAuth().UpdateWebhookAudited(ctx, webhookID, func(before authstore.WebhookConfig) (authstore.WebhookConfig, *audit.Entry, error) {
				before.Secret = "whsec-a"
				return before, nil, nil
			})
		}},
		{"TOTP", nil, func(t *testing.T, f *sealFx) error {
			u := user.User{ID: userID, Email: "totp@example.test", DisplayName: "T", Role: user.RoleStaff, MFASecret: "JBSWY3DPEHPK3PXP"}
			return userstore.NewWithDB(dbgen.New(f.db.SQL), f.db.SQL).WithKey(f.keyA).Create(ctx, u)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSealFx(t)
			f.openA(t)
			f.rotateToB(t)
			if tc.setup != nil {
				tc.setup(t, f)
			}
			before := f.fingerprint(t)
			err := tc.write(t, f)
			require.ErrorIs(t, err, admin.ErrSecretKeyChanged)
			require.Equal(t, before, f.fingerprint(t), "a refused write changed the database")
		})
	}
}

// TestSealedWrite_RefusedAfterRekeyByStart: a server under A starts with no
// secrets stored. A second server starts under B and re-keys the check row. The
// first one's later save is refused, not stored under A.
func TestSealedWrite_RefusedAfterRekeyByStart(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	f.openA(t)
	// The start under B: nothing is sealed under A, so it takes the row.
	rep, err := atreststore.Open(ctx, f.db.SQL, f.keyB)
	require.NoError(t, err)
	require.True(t, rep.Rekeyed)

	err = f.staleAdmin().Set(ctx, admin.KeyAttachmentReputationVirusTotalKey, []byte(`"vt-key"`))
	require.ErrorIs(t, err, admin.ErrSecretKeyChanged)
	raw := rawSetting(t, f, admin.KeyAttachmentReputationVirusTotalKey)
	require.Empty(t, raw, "the refused save stored a value")
}

// TestSealedWrite_RefusedAfterUnseal: once the secrets are unsealed the check
// row carries no key, so a stale server's save is refused.
func TestSealedWrite_RefusedAfterUnseal(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	f.openA(t)
	rep, err := atreststore.Unseal(ctx, f.db.SQL, f.keyA, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)

	before := f.fingerprint(t)
	err = f.staleAdmin().Set(ctx, admin.KeyAttachmentReputationVirusTotalKey, []byte(`"vt-key"`))
	require.ErrorIs(t, err, admin.ErrSecretKeyChanged)
	require.Equal(t, before, f.fingerprint(t))
}

// TestSealedWrite_RefusedWithoutCheckRow: a sealed write with no check row is
// refused too: a test or a damaged database must not store under no key.
func TestSealedWrite_RefusedWithoutCheckRow(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	_, err := f.db.SQL.ExecContext(ctx, `DELETE FROM secret_key_check`)
	require.NoError(t, err)
	err = f.staleAdmin().Set(ctx, admin.KeyAttachmentReputationVirusTotalKey, []byte(`"vt-key"`))
	require.ErrorIs(t, err, admin.ErrSecretKeyChanged)
}

// TestSealedWrite_StoresUnderTheCurrentKey: the guard passes when the check row
// names the key the store holds, so the normal path is unchanged.
func TestSealedWrite_StoresUnderTheCurrentKey(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	f.openA(t)
	require.NoError(t, f.staleAdmin().Set(ctx, admin.KeyAttachmentReputationVirusTotalKey, []byte(`"vt-key"`)))
	got, err := f.staleAdmin().Get(ctx, admin.KeyAttachmentReputationVirusTotalKey)
	require.NoError(t, err)
	require.Equal(t, `"vt-key"`, string(got))
}

// TestSealedWrite_RotateWaitsForASaveInFlight: a rotation that starts while a
// save holds its share lock waits for the save, then re-seals the value the
// save wrote.
func TestSealedWrite_RotateWaitsForASaveInFlight(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	f.openA(t)

	// The save is an uncommitted webhook insert under A.
	tx, err := f.db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	id := uuid.New()
	require.NoError(t, authstore.New(dbgen.New(tx)).WithKey(f.keyA).CreateWebhook(ctx, sealTestWebhook(id, "whsec")))

	rotateErr := make(chan error, 1)
	var rep atreststore.RotateReport
	go func() {
		var err error
		rep, err = atreststore.Rotate(ctx, f.db.SQL, f.keyA, f.keyB, true)
		rotateErr <- err
	}()
	requireWaitingOn(t, f, "secret_key_check")
	require.NoError(t, tx.Commit())
	require.NoError(t, <-rotateErr)
	require.True(t, rep.Applied)
	require.Equal(t, 1, rep.Rotated, "the rotation did not see the save it waited for")
	require.Empty(t, rep.Unreadable)
	got, err := authstore.New(dbgen.New(f.db.SQL)).WithKey(f.keyB).GetWebhook(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "whsec", got.Secret)
}

// TestUpdateWebhookAudited_LocksTheKeyCheckFirst: an edit takes the check row
// before the hook, so it waits for a rotation in flight even for a hook with no
// secret.
func TestUpdateWebhookAudited_LocksTheKeyCheckFirst(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	f.openA(t)
	id := uuid.New()
	require.NoError(t, authstore.New(dbgen.New(f.db.SQL)).WithKey(f.keyA).CreateWebhook(ctx, sealTestWebhook(id, "")))

	// Someone holds the check row, as a rotation does.
	tx, err := f.db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = dbgen.New(tx).GetSecretKeyCheckForUpdate(ctx)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		done <- f.staleAuth().UpdateWebhookAudited(ctx, id, func(before authstore.WebhookConfig) (authstore.WebhookConfig, *audit.Entry, error) {
			before.Enabled = false
			return before, nil, nil
		})
	}()
	requireWaitingOn(t, f, "secret_key_check")
	require.NoError(t, tx.Rollback())
	require.NoError(t, <-done)
}

// TestUnseal_LeavesMarkerNoStartReseals: after unseal, a start under A or under
// B is told the secrets are unsealed and waits; it does not seal the plaintext
// again. The values stay as plaintext.
func TestUnseal_LeavesMarkerNoStartReseals(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	f.openA(t)
	f.seedSealedWebhook(t)
	_, err := atreststore.Unseal(ctx, f.db.SQL, f.keyA, true)
	require.NoError(t, err)

	for _, k := range []*atrest.Key{f.keyA, f.keyB} {
		v, det, err := atreststore.Check(ctx, f.db.SQL, k)
		require.NoError(t, err)
		require.Equal(t, atreststore.WaitUnsealed, v)
		require.True(t, det.CheckRow)

		_, err = atreststore.Open(ctx, f.db.SQL, k)
		require.ErrorIs(t, err, atreststore.ErrUnsealed)
	}
	require.Equal(t, "whsec", f.webhookSecretRaw(t))
}

// TestUnseal_RerunIsHarmless: a second unseal changes nothing and still leaves
// the marker. Rotate refuses, and adopt releases the database without
// discarding a value.
func TestUnseal_RerunIsHarmless(t *testing.T) {
	ctx := context.Background()
	f := newSealFx(t)
	f.openA(t)
	f.seedSealedWebhook(t)
	_, err := atreststore.Unseal(ctx, f.db.SQL, f.keyA, true)
	require.NoError(t, err)

	rep, err := atreststore.Unseal(ctx, f.db.SQL, f.keyA, true)
	require.NoError(t, err)
	require.Equal(t, 0, rep.Unsealed)
	require.Equal(t, "whsec", f.webhookSecretRaw(t))

	_, err = atreststore.Rotate(ctx, f.db.SQL, f.keyA, f.keyB, true)
	require.ErrorIs(t, err, atreststore.ErrUnsealed)

	arep, err := atreststore.Adopt(ctx, f.db.SQL, f.keyB, true)
	require.NoError(t, err)
	require.True(t, arep.Applied)
	require.Empty(t, arep.Discarded, "adopt discarded a value after an unseal")
	require.Equal(t, 1, arep.Sealed, "adopt should seal the plaintext under the key it adopts")
	_, err = atreststore.Open(ctx, f.db.SQL, f.keyB)
	require.NoError(t, err)
}

// seedSealedWebhook stores one hook whose secret is sealed under A.
func (f *sealFx) seedSealedWebhook(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, authstore.New(dbgen.New(f.db.SQL)).WithKey(f.keyA).CreateWebhook(f.ctx, sealTestWebhook(id, "whsec")))
	return id
}

// webhookSecretRaw is the stored secret of the only hook in the database.
func (f *sealFx) webhookSecretRaw(t *testing.T) string {
	t.Helper()
	var s string
	require.NoError(t, f.db.SQL.QueryRowContext(f.ctx, `SELECT secret FROM webhook_configs LIMIT 1`).Scan(&s))
	return s
}

// rawSetting is the stored text of a setting, "" when it is not there.
func rawSetting(t *testing.T, f *sealFx, key string) string {
	t.Helper()
	var s sql.NullString
	err := f.db.SQL.QueryRowContext(f.ctx, `SELECT value::text FROM settings WHERE key = $1`, key).Scan(&s)
	if err == sql.ErrNoRows {
		return ""
	}
	require.NoError(t, err)
	return s.String
}

// requireWaitingOn polls until a statement that names relation is waiting for a
// lock. It waits for the wait itself, not for a delay.
func requireWaitingOn(t *testing.T, f *sealFx, relation string) {
	t.Helper()
	// A row lock is waited on through the holder's transaction id, so the wait
	// shows in pg_stat_activity, by the statement that waits, not in pg_locks.
	const q = `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
		AND pid <> pg_backend_pid() AND wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%'`
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		require.NoError(t, f.db.SQL.QueryRowContext(f.ctx, q, relation).Scan(&n))
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no connection waits on %s", relation)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestLocks_StartsAndCommandsWaitForASaveInFlight: Open, Unseal and Adopt each
// take the check row before they read any stored value, so each waits for a
// sealed write that holds the row share-locked. Removing the lock from any of
// them makes that command finish at once, and the wait below fails.
func TestLocks_StartsAndCommandsWaitForASaveInFlight(t *testing.T) {
	ops := []struct {
		name string
		run  func(f *sealFx) error
	}{
		{"Open", func(f *sealFx) error {
			_, err := atreststore.Open(f.ctx, f.db.SQL, f.keyA)
			return err
		}},
		{"Unseal", func(f *sealFx) error {
			_, err := atreststore.Unseal(f.ctx, f.db.SQL, f.keyA, true)
			return err
		}},
		{"Adopt", func(f *sealFx) error {
			// Adopt under the key the database already names returns
			// ErrNothingToAdopt, but only after it has taken the check row.
			_, err := atreststore.Adopt(f.ctx, f.db.SQL, f.keyA, true)
			if errors.Is(err, atreststore.ErrNothingToAdopt) {
				return nil
			}
			return err
		}},
	}
	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			f := newSealFx(t)
			f.openA(t)
			f.seedSealedWebhook(t)

			// The save in flight: an uncommitted hook under A, share-locking the row.
			tx, err := f.db.SQL.BeginTx(f.ctx, nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			require.NoError(t, authstore.New(dbgen.New(tx)).WithKey(f.keyA).CreateWebhook(f.ctx, sealTestWebhook(uuid.New(), "whsec")))

			done := make(chan error, 1)
			go func() { done <- op.run(f) }()
			requireWaitingOn(t, f, "secret_key_check")
			require.NoError(t, tx.Commit())
			require.NoError(t, <-done)
		})
	}
}
