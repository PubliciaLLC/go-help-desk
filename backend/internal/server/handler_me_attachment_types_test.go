package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// The upload control is told which types this instance accepts, so it does not
// carry a list of its own that an administrator's change leaves behind.
func TestMe_AttachmentAllowedTypes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	read := func() []string {
		t.Helper()
		res := h.doAsUser(t, http.MethodGet, "/api/v1/me", nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		var body struct {
			Types []string `json:"attachment_allowed_types"`
		}
		require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
		return body.Types
	}

	require.Equal(t, []string{".bmp", ".docx", ".jpeg", ".jpg", ".log", ".pdf", ".png", ".txt", ".xlsx"}, read())

	setAllowedTypes(t, h, `[".jpg",".exe"]`)
	require.Equal(t, []string{".exe", ".jpeg", ".jpg"}, read())

	setAllowedTypes(t, h, `[]`)
	got := read()
	require.NotNil(t, got, "an empty list is [], never null")
	require.Empty(t, got)
}

// The public site config carries the list only while a page without a session
// can upload: guests, or copy recipients.
func TestSiteConfig_AttachmentAllowedTypesOnlyWhileUploadsAreOn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setAllowedTypes(t, h, `[".pdf"]`)

	require.NotContains(t, siteConfig(t, h), "attachment_allowed_types")

	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))
	setGuestUploads(t, h, true)
	require.Equal(t, []any{".pdf"}, siteConfig(t, h)["attachment_allowed_types"])
}
