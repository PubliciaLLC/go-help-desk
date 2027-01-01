package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// samlSettings reads the stored SAML metadata URL, certificate and key, failing
// the test if the read does.
func samlSettings(t testing.TB, svc *admin.Service, ctx context.Context) (metadataURL, certPEM, keyPEM string) {
	t.Helper()
	metadataURL, _, certPEM, keyPEM, err := svc.SAMLSettings(ctx)
	require.NoError(t, err)
	return metadataURL, certPEM, keyPEM
}
