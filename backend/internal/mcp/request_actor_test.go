package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The tools read the viewer from the context requestActor builds. It is the
// request's viewer, with the door set to mcp: the same person, the same
// credential and scope as on the web, arriving through this surface.
func TestRequestActor_CopiesTheViewerWithViaMCP(t *testing.T) {
	uid, keyID := uuid.New(), uuid.New()
	in := viewer.Viewer{Kind: viewer.Staff, UserID: uid, Via: viewer.ViaAPI,
		Credential: viewer.CredentialAPIKey, CredentialID: keyID, Machine: true, Scopes: []string{"tickets:read"}}
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r = r.WithContext(authmw.WithViewer(r.Context(), in))

	ctx := requestActor(context.Background(), r)

	got, ok := authmw.ViewerFrom(ctx)
	require.True(t, ok)
	want := in
	want.Via = viewer.ViaMCP
	require.Equal(t, want, got)

	// The request's own viewer is not changed under it.
	require.Equal(t, viewer.ViaAPI, authmw.GetViewer(r).Via)
}

// No viewer on the request means none on the context: a tool that asks gets the
// zero viewer, Anonymous, which sees the least.
func TestRequestActor_NoViewerNoneOnTheContext(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	ctx := requestActor(context.Background(), r)
	_, ok := authmw.ViewerFrom(ctx)
	require.False(t, ok)
}
