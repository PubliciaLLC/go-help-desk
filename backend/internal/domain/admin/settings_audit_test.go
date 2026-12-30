package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// auditedStore records the entries SetMany is handed, and can fail reads.
type auditedStore struct {
	*fakeAdminStore
	entries []*audit.Entry
	writes  int
	readErr error
}

func (s *auditedStore) SetMany(ctx context.Context, values map[string][]byte, e *audit.Entry) error {
	s.writes++
	s.entries = append(s.entries, e)
	return s.fakeAdminStore.SetMany(ctx, values, e)
}

func (s *auditedStore) Get(ctx context.Context, key string) ([]byte, error) {
	if s.readErr != nil {
		return nil, s.readErr
	}
	return s.fakeAdminStore.Get(ctx, key)
}

func TestSettingsSave_AuditsChangedSecuritySettingsByName(t *testing.T) {
	stored := map[string]string{
		admin.KeyMFAEnabled:       `false`,
		admin.KeyMFAEnforcedRoles: `["staff", "admin"]`, // as jsonb reformats it
		admin.KeySiteName:         `"Old"`,
	}
	cases := []struct {
		name string
		body map[string]string
		want string // "" = no entry
	}{
		{name: "changed names, sorted",
			body: map[string]string{admin.KeyMFAEnabled: `true`, admin.KeyAuditRetentionDays: `30`},
			want: "audit_retention_days, mfa_enabled"},
		{name: "unchanged value", body: map[string]string{admin.KeyMFAEnabled: `false`}},
		{name: "same JSON, other spacing", body: map[string]string{admin.KeyMFAEnforcedRoles: `["staff","admin"]`}},
		{name: "session settings only", body: map[string]string{admin.KeySiteName: `"New"`, admin.KeyTicketScopeEnforced: `true`}},
		{name: "mixed body names step-up settings only",
			body: map[string]string{admin.KeySiteName: `"New"`, admin.KeyMFAEnabled: `true`},
			want: "mfa_enabled"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &auditedStore{fakeAdminStore: newFakeAdminStore()}
			for k, v := range stored {
				store.data[k] = []byte(v)
			}
			actor := uuid.New()
			body := map[string]json.RawMessage{}
			for k, v := range tc.body {
				body[k] = json.RawMessage(v)
			}

			require.NoError(t, admin.NewService(store).SetRawMany(context.Background(), &actor, body))

			require.Equal(t, 1, store.writes)
			e := store.entries[0]
			if tc.want == "" {
				require.Nil(t, e)
				return
			}
			require.NotNil(t, e)
			require.Equal(t, "setting", e.EntityType)
			require.Equal(t, "security_settings_changed", e.Action)
			require.Equal(t, uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:security_settings")), e.EntityID)
			require.NotEqual(t, uuid.Nil, e.ID)
			require.Equal(t, &actor, e.ActorID)
			require.Nil(t, e.Before)
			require.Equal(t, map[string]any{"changed_settings": tc.want}, e.After)
		})
	}
}

func TestSettingsSave_OtherDoorsAreAudited(t *testing.T) {
	store := &auditedStore{fakeAdminStore: newFakeAdminStore()}
	svc := admin.NewService(store)
	ctx := context.Background()
	actor := uuid.New()

	require.NoError(t, svc.SetOIDCConfig(ctx, &actor, auth.OIDCConfig{ClientSecret: "s3cret"}))
	require.NoError(t, svc.SaveSAMLSettings(ctx, &actor, "https://idp.test/m", "", "", ""))

	require.Len(t, store.entries, 2)
	require.Equal(t, "oidc_client_id, oidc_client_secret, oidc_enabled, oidc_issuer_url, oidc_redirect_url",
		store.entries[0].After["changed_settings"])
	require.Equal(t, "saml_cert_pem, saml_key_pem, saml_metadata_url, saml_metadata_xml",
		store.entries[1].After["changed_settings"])
}

func TestSettingsSave_ReadFaultSavesNothing(t *testing.T) {
	fault := errors.New("read fault")
	store := &auditedStore{fakeAdminStore: newFakeAdminStore(), readErr: fault}
	err := admin.NewService(store).SetRawMany(context.Background(), nil,
		map[string]json.RawMessage{admin.KeyMFAEnabled: json.RawMessage(`true`)})
	require.ErrorIs(t, err, fault)
	require.Zero(t, store.writes)
}
