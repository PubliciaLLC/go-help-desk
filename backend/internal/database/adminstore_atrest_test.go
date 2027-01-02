package database_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const atRestSecret = "0123456789abcdef0123456789abcdef-adminstore-test"

// atRestFx is a store on one transaction, with the at-rest key. The raw
// statements go through the same transaction, so they see what the store wrote.
type atRestFx struct {
	ctx   context.Context
	tx    *sql.Tx
	q     *dbgen.Queries
	store *adminstore.Store
	key   *atrest.Key
}

func newAtRestFx(t *testing.T) *atRestFx {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	key, err := atrest.DeriveKey(atRestSecret)
	require.NoError(t, err)
	testutil.UseSecretsKey(t, tx, key)
	return &atRestFx{
		ctx:   context.Background(),
		tx:    tx,
		q:     q,
		store: adminstore.New(q).WithKey(key),
		key:   key,
	}
}

// raw is the row as the database holds it, JSON text and all.
func (f *atRestFx) raw(t *testing.T, key string) string {
	t.Helper()
	var v string
	require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT value::text FROM settings WHERE key = $1`, key).Scan(&v))
	return v
}

func (f *atRestFx) setRaw(t *testing.T, key, jsonValue string) {
	t.Helper()
	_, err := f.tx.ExecContext(f.ctx, `INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, jsonValue)
	require.NoError(t, err)
}

// Every write-only setting is stored sealed, whatever it is called: the test
// reads the policy, not a list of its own.
func TestAdminStore_EverySecretKeyIsStoredSealed(t *testing.T) {
	f := newAtRestFx(t)
	for _, k := range admin.SecretKeys() {
		require.NoError(t, f.store.Set(f.ctx, k, []byte(`"the-secret-value"`)), "%s", k)
		stored := f.raw(t, k)
		require.True(t, strings.HasPrefix(stored, `"enc:v1:`), "%s is stored as %s", k, stored)
		require.NotContains(t, stored, "the-secret-value", "%s", k)
	}
}

func TestAdminStore_NonSecretKeysStayPlain(t *testing.T) {
	f := newAtRestFx(t)
	require.NoError(t, f.store.Set(f.ctx, admin.KeySiteName, []byte(`"Acme Help"`)))
	require.JSONEq(t, `"Acme Help"`, f.raw(t, admin.KeySiteName))
	require.NoError(t, f.store.Set(f.ctx, admin.KeySAMLCertPEM, []byte(`"cert-text"`)))
	require.JSONEq(t, `"cert-text"`, f.raw(t, admin.KeySAMLCertPEM), "the certificate is public and stays plain")
}

func TestAdminStore_SecretRoundTripsThroughGetListGetMany(t *testing.T) {
	f := newAtRestFx(t)
	require.NoError(t, f.store.Set(f.ctx, admin.KeyOIDCClientSecret, []byte(`"client-secret-1"`)))

	got, err := f.store.Get(f.ctx, admin.KeyOIDCClientSecret)
	require.NoError(t, err)
	require.JSONEq(t, `"client-secret-1"`, string(got))

	all, err := f.store.List(f.ctx)
	require.NoError(t, err)
	require.JSONEq(t, `"client-secret-1"`, string(all[admin.KeyOIDCClientSecret]))

	many, err := f.store.GetMany(f.ctx, []string{admin.KeyOIDCClientSecret})
	require.NoError(t, err)
	require.JSONEq(t, `"client-secret-1"`, string(many[admin.KeyOIDCClientSecret]))
}

func TestAdminStore_EmptySecretIsStoredAsEmptyString(t *testing.T) {
	f := newAtRestFx(t)
	require.NoError(t, f.store.Set(f.ctx, admin.KeyOIDCClientSecret, []byte(`""`)))
	require.JSONEq(t, `""`, f.raw(t, admin.KeyOIDCClientSecret))
}

// The first-save gate is the stored empty string. A sealed empty value is still
// that string, so a first save still writes and a second still yields.
func TestAdminStore_SetIfEmptyGateStillWorks(t *testing.T) {
	f := newAtRestFx(t)
	e := func(a string) audit.Entry {
		return audit.Entry{ID: uuid.New(), EntityType: "setting",
			EntityID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Action: a}
	}
	written, err := f.store.SetSAMLSPPair(f.ctx, "c1", "k1", true, e("first"))
	require.NoError(t, err)
	require.True(t, written)

	written, err = f.store.SetSAMLSPPair(f.ctx, "c2", "k2", true, e("second"))
	require.NoError(t, err)
	require.False(t, written, "the pair is stored, so the second first-save yields")

	got, err := f.store.Get(f.ctx, admin.KeySAMLKeyPEM)
	require.NoError(t, err)
	require.JSONEq(t, `"k1"`, string(got))
}

func TestAdminStore_SPPairKeyIsSealedCertIsNot(t *testing.T) {
	f := newAtRestFx(t)
	written, err := f.store.SetSAMLSPPair(f.ctx, "cert-pem", "key-pem",
		false, audit.Entry{ID: uuid.New(), EntityType: "setting",
			EntityID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Action: "saml_cert_generated"})
	require.NoError(t, err)
	require.True(t, written)

	require.JSONEq(t, `"cert-pem"`, f.raw(t, admin.KeySAMLCertPEM))
	require.True(t, strings.HasPrefix(f.raw(t, admin.KeySAMLKeyPEM), `"enc:v1:`))
	got, err := f.store.Get(f.ctx, admin.KeySAMLKeyPEM)
	require.NoError(t, err)
	require.JSONEq(t, `"key-pem"`, string(got))
}

// A sealed value moved to another setting does not open: the location is in
// the associated data. The reads say unreadable, and the list omits the key.
func TestAdminStore_SwappedSecretsReadAsUnreadable(t *testing.T) {
	f := newAtRestFx(t)
	require.NoError(t, f.store.Set(f.ctx, admin.KeyOIDCClientSecret, []byte(`"oidc-value"`)))
	require.NoError(t, f.store.Set(f.ctx, admin.KeyAttachmentReputationPolySwarmKey, []byte(`"vt-value"`)))

	oidc := f.raw(t, admin.KeyOIDCClientSecret)
	f.setRaw(t, admin.KeyAttachmentReputationPolySwarmKey, oidc)

	_, err := f.store.Get(f.ctx, admin.KeyAttachmentReputationPolySwarmKey)
	require.ErrorIs(t, err, admin.ErrSecretUnreadable)
	require.False(t, errors.Is(err, admin.ErrSettingNotFound), "unreadable is not unset")
	require.NotContains(t, err.Error(), "enc:v1:", "the error carries no ciphertext")

	all, err := f.store.List(f.ctx)
	require.NoError(t, err)
	_, present := all[admin.KeyAttachmentReputationPolySwarmKey]
	require.False(t, present, "an unreadable value is omitted from the list")
	require.Contains(t, all, admin.KeyOIDCClientSecret, "the value that still opens is listed")

	many, err := f.store.GetMany(f.ctx, []string{admin.KeyAttachmentReputationPolySwarmKey})
	require.NoError(t, err)
	require.Empty(t, many)
}

// Without a key a secret cannot be written, and nothing is stored.
func TestAdminStore_WithoutKeyRefusesSecretWrite(t *testing.T) {
	f := newAtRestFx(t)
	bare := adminstore.New(f.q)

	err := bare.Set(f.ctx, admin.KeyOIDCClientSecret, []byte(`"oidc-value"`))
	require.ErrorIs(t, err, admin.ErrSecretKeyMissing)
	// The migrations seed the row as "", and the refused write leaves it so.
	require.JSONEq(t, `""`, f.raw(t, admin.KeyOIDCClientSecret))

	// A plain setting is written with no key.
	require.NoError(t, bare.Set(f.ctx, admin.KeySiteName, []byte(`"x"`)))
}

// A value stored before the key existed is still read, and is sealed at the
// next start (atreststore), not here.
func TestAdminStore_LegacyPlaintextStillReads(t *testing.T) {
	f := newAtRestFx(t)
	f.setRaw(t, admin.KeyOIDCClientSecret, `"legacy-value"`)

	got, err := f.store.Get(f.ctx, admin.KeyOIDCClientSecret)
	require.NoError(t, err)
	require.JSONEq(t, `"legacy-value"`, string(got))
}

// A secret is whatever JSON was written to it, sealed as that text. A number
// or an object is stored and read back as it was written, as the settings API
// always accepted it, and it is sealed too.
func TestAdminStore_NonStringSecretRoundTrips(t *testing.T) {
	for _, v := range []string{`42`, `{"not":"a string"}`, `true`} {
		t.Run(v, func(t *testing.T) {
			f := newAtRestFx(t)
			require.NoError(t, f.store.Set(f.ctx, admin.KeyAttachmentReputationPolySwarmKey, []byte(v)))
			require.True(t, strings.HasPrefix(f.raw(t, admin.KeyAttachmentReputationPolySwarmKey), `"enc:v1:`))
			got, err := f.store.Get(f.ctx, admin.KeyAttachmentReputationPolySwarmKey)
			require.NoError(t, err)
			require.JSONEq(t, v, string(got))
		})
	}
}
