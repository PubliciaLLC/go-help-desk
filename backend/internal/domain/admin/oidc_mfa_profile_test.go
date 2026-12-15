package admin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// Which of an OIDC provider's amr and acr values may say MFA (stage 4 of the
// single sign-on programme). An instance that never chose reads none: the
// literal amr values it always read, and nothing else.
func TestAdminService_OIDCMFAProfile_DefaultsToNone(t *testing.T) {
	svc := admin.NewService(newFakeAdminStore())
	require.Equal(t, auth.OIDCMFAProfileNone, svc.OIDCMFAProfile(context.Background()))
}

func TestAdminService_OIDCMFAProfile_EachValueReadsBack(t *testing.T) {
	for _, v := range []auth.OIDCMFAProfile{
		auth.OIDCMFAProfileNone, auth.OIDCMFAProfileStandard, auth.OIDCMFAProfileFactors,
	} {
		t.Run(string(v), func(t *testing.T) {
			svc := admin.NewService(newFakeAdminStore())
			ctx := context.Background()
			require.NoError(t, svc.SetRaw(ctx, admin.KeyOIDCMFAProfile, []byte(`"`+string(v)+`"`)))
			require.Equal(t, v, svc.OIDCMFAProfile(ctx))
		})
	}
}

// A row the PATCH would refuse (only a database edit puts one there) reads as
// none, the direction that recognises less. The SAML profile's names are not
// OIDC's.
func TestAdminService_OIDCMFAProfile_UnrecognisedFallsBackToNone(t *testing.T) {
	for _, bad := range []string{`""`, `"Standard"`, `"entra"`, `"entra-pki-only"`, `" factors"`, `42`, `null`, `true`, `{"factors":true}`} {
		svc := admin.NewService(newFakeAdminStore())
		ctx := context.Background()
		require.NoError(t, svc.SetRaw(ctx, admin.KeyOIDCMFAProfile, []byte(bad)))
		require.Equalf(t, auth.OIDCMFAProfileNone, svc.OIDCMFAProfile(ctx), "%s must read as none", bad)
	}
}

// The two providers' profiles are separate settings: choosing one does not
// choose the other.
func TestAdminService_OIDCMFAProfile_IsNotTheSAMLOne(t *testing.T) {
	svc := admin.NewService(newFakeAdminStore())
	ctx := context.Background()
	require.NoError(t, svc.SetRaw(ctx, admin.KeySAMLMFAProfile, []byte(`"standard"`)))
	require.Equal(t, auth.OIDCMFAProfileNone, svc.OIDCMFAProfile(ctx))
	require.NoError(t, svc.SetRaw(ctx, admin.KeyOIDCMFAProfile, []byte(`"factors"`)))
	require.Equal(t, auth.SAMLMFAProfileStandard, svc.SAMLMFAProfile(ctx))
}
