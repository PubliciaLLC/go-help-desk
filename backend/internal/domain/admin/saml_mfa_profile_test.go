package admin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// Which authentication-context classes a SAML sign-in may say MFA with (#538).
// An instance that never chose reads none: nothing about upgrading changes who
// is counted as having proved a factor.
func TestAdminService_SAMLMFAProfile_DefaultsToNone(t *testing.T) {
	svc := admin.NewService(newFakeAdminStore())
	require.Equal(t, auth.SAMLMFAProfileNone, svc.SAMLMFAProfile(context.Background()))
}

func TestAdminService_SAMLMFAProfile_EachValueReadsBack(t *testing.T) {
	for _, v := range []auth.SAMLMFAProfile{
		auth.SAMLMFAProfileNone, auth.SAMLMFAProfileStandard, auth.SAMLMFAProfileEntra, auth.SAMLMFAProfileEntraPKIOnly,
	} {
		t.Run(string(v), func(t *testing.T) {
			svc := admin.NewService(newFakeAdminStore())
			ctx := context.Background()
			require.NoError(t, svc.SetRaw(ctx, admin.KeySAMLMFAProfile, []byte(`"`+string(v)+`"`)))
			require.Equal(t, v, svc.SAMLMFAProfile(ctx))
		})
	}
}

// A row the PATCH would refuse (only a database edit puts one there) reads as
// none, the direction that recognises less.
func TestAdminService_SAMLMFAProfile_UnrecognisedFallsBackToNone(t *testing.T) {
	for _, bad := range []string{`""`, `"Standard"`, `"both"`, `" entra"`, `42`, `null`, `true`, `{"entra":true}`} {
		svc := admin.NewService(newFakeAdminStore())
		ctx := context.Background()
		require.NoError(t, svc.SetRaw(ctx, admin.KeySAMLMFAProfile, []byte(bad)))
		require.Equalf(t, auth.SAMLMFAProfileNone, svc.SAMLMFAProfile(ctx), "%s must read as none", bad)
	}
}
