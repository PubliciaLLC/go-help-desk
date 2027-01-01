package server_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// oidcSettings reads the stored OIDC settings, failing the test if the read does.
func oidcSettings(t testing.TB, svc *admin.Service, ctx context.Context) auth.OIDCConfig {
	t.Helper()
	cfg, err := svc.OIDCSettings(ctx)
	require.NoError(t, err)
	return cfg
}

// samlSettings reads the stored SAML metadata URL, certificate and key, failing
// the test if the read does.
func samlSettings(t testing.TB, svc *admin.Service, ctx context.Context) (metadataURL, certPEM, keyPEM string) {
	t.Helper()
	metadataURL, _, certPEM, keyPEM, err := svc.SAMLSettings(ctx)
	require.NoError(t, err)
	return metadataURL, certPEM, keyPEM
}
