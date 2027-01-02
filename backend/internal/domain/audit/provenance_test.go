package audit_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

func TestProvenance_ContextRoundTrip(t *testing.T) {
	id := uuid.New()
	want := audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey, CredentialID: id}

	_, ok := audit.ProvenanceFrom(context.Background())
	require.False(t, ok, "a context nobody stamped has no provenance, and is not a guess")

	ctx := audit.WithProvenance(context.Background(), want)
	got, ok := audit.ProvenanceFrom(ctx)
	require.True(t, ok)
	require.Equal(t, want, got)

	// The detached writes (a goroutine that must outlive the request) keep it.
	got, ok = audit.ProvenanceFrom(context.WithoutCancel(ctx))
	require.True(t, ok)
	require.Equal(t, want, got)

	// The innermost stamp wins: a door narrows what an outer layer said.
	inner := audit.WithProvenance(ctx, audit.Provenance{Via: audit.ViaMCP})
	got, _ = audit.ProvenanceFrom(inner)
	require.Equal(t, audit.Provenance{Via: audit.ViaMCP}, got)
}
