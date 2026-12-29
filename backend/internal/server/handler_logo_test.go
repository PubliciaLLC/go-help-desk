package server_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func pngOfSize(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))))
	return buf.Bytes()
}

func servedLogo(t *testing.T, h *harness) []byte {
	t.Helper()
	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/logo", nil)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return body
}

// A replacement that cannot be written must not cost the instance the logo it
// already has.
func TestUploadLogo_FailedReplacementKeepsTheOldLogo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	h, cleanup := newHarness(t)
	defer cleanup()

	ok := uploadLogo(t, h, "logo.png", samplePNG(t))
	defer ok.Body.Close()
	require.Equal(t, http.StatusOK, ok.StatusCode)
	before := servedLogo(t, h)

	logoDir := filepath.Join(h.attachDir, "site")
	require.NoError(t, os.Chmod(logoDir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(logoDir, 0o700) })

	res := uploadLogo(t, h, "logo.png", pngOfSize(t, 16, 16))
	defer res.Body.Close()
	require.Equal(t, http.StatusInternalServerError, res.StatusCode)
	require.Equal(t, before, servedLogo(t, h))
}

func TestUploadLogo_OverTheBodyCapIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := uploadLogo(t, h, "logo.png", make([]byte, 3<<20))
	defer res.Body.Close()
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), `"invalid_form"`)
}

func TestUploadLogo_ScalesToFitKeepingProportions(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := uploadLogo(t, h, "logo.png", pngOfSize(t, 1000, 500))
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	cfg, err := png.DecodeConfig(bytes.NewReader(servedLogo(t, h)))
	require.NoError(t, err)
	require.Equal(t, 128, cfg.Width)
	require.Equal(t, 64, cfg.Height)
}

func TestDeleteLogo_RemovesTheFileAndTheURL(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	ok := uploadLogo(t, h, "logo.png", samplePNG(t))
	defer ok.Body.Close()
	require.Equal(t, http.StatusOK, ok.StatusCode)

	// The logo routes are session only.
	res := h.doAsAdminSession(t, http.MethodDelete, "/api/v1/admin/settings/logo", nil)
	defer res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode)
	require.NoFileExists(t, filepath.Join(h.attachDir, "site", "logo.png"))
	require.Empty(t, h.adminSvc.SiteLogoURL(context.Background()))
}
