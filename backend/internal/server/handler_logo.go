package server

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

const (
	logoMaxBytes  = 2 << 20 // 2 MB
	logoMaxWidth  = 320
	logoMaxHeight = 64
	logoSubdir    = "site"
	logoBasename  = "logo"
)

// detectLogoType inspects magic bytes and returns the canonical kind and
// file extension. Returns an error if the format is not allowed.
func detectLogoType(data []byte) (kind, ext string, _ error) {
	if len(data) >= 4 && data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 {
		return "png", "png", nil
	}
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "jpeg", "jpg", nil
	}
	if len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))) {
		return "gif", "gif", nil
	}
	// No SVG. The logo is the one uploaded file this application renders
	// inline in its own origin, where the staff sessions live, so none of the
	// download-only reasoning that makes attachments safe applies to it. SVG
	// is XML with a scripting model, the defence was a set of regexes, and the
	// 1.2.0 advisory already contains one escape from them through XML
	// character references the raw match never saw. There is no safe subset
	// worth maintaining; raster covers every real use.
	return "", "", fmt.Errorf("unsupported file type: must be PNG, JPG, or GIF")
}

// fitWithin returns the largest dimensions that fit inside maxW×maxH while
// preserving the aspect ratio of srcW×srcH. If the source already fits,
// the original dimensions are returned unchanged.
func fitWithin(srcW, srcH, maxW, maxH int) (int, int) {
	if srcW <= maxW && srcH <= maxH {
		return srcW, srcH
	}
	scaleW := float64(maxW) / float64(srcW)
	scaleH := float64(maxH) / float64(srcH)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	w := int(float64(srcW) * scale)
	h := int(float64(srcH) * scale)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

// decodeRaster decodes an uploaded logo or icon of the kind its bytes were
// recognised as. A GIF gives its first frame.
func decodeRaster(data []byte, kind string) (image.Image, error) {
	switch kind {
	case "png":
		return png.Decode(bytes.NewReader(data))
	case "jpeg":
		return jpeg.Decode(bytes.NewReader(data))
	case "gif":
		return gif.Decode(bytes.NewReader(data))
	}
	return nil, fmt.Errorf("unexpected raster kind: %s", kind)
}

// resizeRasterLogo decodes a PNG, JPEG, or GIF image, scales it to fit within
// logoMaxWidth × logoMaxHeight (nearest-neighbor, aspect-ratio preserved), and
// re-encodes the result as PNG. The returned bytes are always a valid PNG.
func resizeRasterLogo(data []byte, kind string) ([]byte, error) {
	// Same decompression bomb as attachments: the 2 MB logo limit still admits
	// a 949 KB file that decodes to 859 MB. Lower blast radius — the caller is
	// an administrator — but a leaked credential should not be a one-request
	// denial of service.
	if err := decodedSizeWithin(data, maxImagePixels, maxDecodedBytes); err != nil {
		return nil, err
	}

	// And the same limit on how many run at once, for the same reason: the
	// size check bounds one request and nothing bounds how many arrive.
	imageWork <- struct{}{}
	defer func() { <-imageWork }()

	src, err := decodeRaster(data, kind)
	if err != nil {
		return nil, fmt.Errorf("decoding image: %w", err)
	}

	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	dstW, dstH := fitWithin(srcW, srcH, logoMaxWidth, logoMaxHeight)

	// Build the output image using nearest-neighbor sampling. We always
	// re-encode as PNG to normalise the format and strip embedded metadata.
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := range dstH {
		for x := range dstW {
			srcX := bounds.Min.X + x*srcW/dstW
			srcY := bounds.Min.Y + y*srcH/dstH
			dst.Set(x, y, src.At(srcX, srcY))
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, fmt.Errorf("encoding resized image: %w", err)
	}
	return buf.Bytes(), nil
}

// replaceFile writes data beside path and renames it into place, so that a
// write that fails leaves the old file as it was.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), logoBasename+"-*.tmp")
	if err != nil {
		return err
	}
	// After the rename nothing has this name, and the remove does nothing.
	defer func() { _ = os.Remove(tmp.Name()) }()

	_, err = tmp.Write(data)
	// CreateTemp makes the file 0600.
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// deleteLogoFile removes any existing logo files from logoDir. "svg" is still
// in the list although nothing writes one any more: an instance upgrading from
// a release that accepted SVG has one on disk, and the next upload or delete
// is what finally clears it.
func deleteLogoFile(logoDir string) {
	for _, ext := range []string{"png", "svg"} {
		path := filepath.Join(logoDir, logoBasename+"."+ext)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			slog.Warn("failed to remove old logo file", "path", path, "error", err)
		}
	}
}

// handleUploadLogo accepts a multipart/form-data POST with a "logo" file field,
// validates the type, resizes the image to fit within 320×64, stores the
// result as PNG, and records the URL in settings.
func (s *Server) handleUploadLogo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, logoMaxBytes+4096)
	if err := r.ParseMultipartForm(logoMaxBytes); err != nil {
		Error(w, http.StatusBadRequest, "invalid_form", "file too large or invalid multipart form")
		return
	}

	f, _, err := r.FormFile("logo")
	if err != nil {
		Error(w, http.StatusBadRequest, "missing_field", "missing file field 'logo'")
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, logoMaxBytes+1))
	if err != nil {
		Error(w, http.StatusInternalServerError, "read_error", "reading uploaded file")
		return
	}
	if int64(len(data)) > logoMaxBytes {
		Error(w, http.StatusBadRequest, "file_too_large", "file exceeds the 2 MB limit")
		return
	}

	kind, ext, err := detectLogoType(data)
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_type", err.Error())
		return
	}

	// Every accepted format is raster and is re-encoded as PNG, which also
	// strips whatever metadata came with it.
	finalData, err := resizeRasterLogo(data, kind)
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_image", fmt.Sprintf("processing %s: %s", ext, err))
		return
	}
	const finalExt = "png"

	logoDir := filepath.Join(s.cfg.AttachmentDir, logoSubdir)
	if err := os.MkdirAll(logoDir, 0o755); err != nil {
		Error(w, http.StatusInternalServerError, "storage_error", "creating storage directory")
		return
	}

	logoPath := filepath.Join(logoDir, logoBasename+"."+finalExt)
	if err := replaceFile(logoPath, finalData); err != nil {
		Error(w, http.StatusInternalServerError, "storage_error", "writing logo file")
		return
	}
	// An SVG left by an older release; only once the new logo is in place.
	svgPath := filepath.Join(logoDir, logoBasename+".svg")
	if err := os.Remove(svgPath); err != nil && !os.IsNotExist(err) {
		slog.Warn("failed to remove old logo file", "path", svgPath, "error", err)
	}

	logoURL := fmt.Sprintf("/api/v1/logo?v=%d", time.Now().Unix())
	if err := s.adminSvc.SetString(r.Context(), admin.KeySiteLogoURL, logoURL); err != nil {
		Error(w, http.StatusInternalServerError, "settings_error", "saving logo URL to settings")
		return
	}

	JSON(w, http.StatusOK, map[string]string{"url": logoURL})
}

// handleDeleteLogo removes the stored logo file and clears the setting.
func (s *Server) handleDeleteLogo(w http.ResponseWriter, r *http.Request) {
	logoDir := filepath.Join(s.cfg.AttachmentDir, logoSubdir)
	deleteLogoFile(logoDir)

	if err := s.adminSvc.SetString(r.Context(), admin.KeySiteLogoURL, ""); err != nil {
		Error(w, http.StatusInternalServerError, "settings_error", "clearing logo URL from settings")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleServeLogo serves the stored logo file. It is a public endpoint (no
// auth required) so the sidebar can display the logo before login.
func (s *Server) handleServeLogo(w http.ResponseWriter, r *http.Request) {
	logoDir := filepath.Join(s.cfg.AttachmentDir, logoSubdir)

	// PNG only. An SVG left by an older release is deliberately not served:
	// it was accepted by the sanitiser this change deletes, and continuing to
	// render it inline would be not believing our own reasoning about that
	// sanitiser. The instance falls back to no logo, and the settings page
	// says why.
	for _, entry := range []struct{ ext, mime string }{
		{"png", "image/png"},
	} {
		path := filepath.Join(logoDir, logoBasename+"."+entry.ext)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		w.Header().Set("Content-Type", entry.mime)
		w.Header().Set("Cache-Control", "public, max-age=300")
		// Stricter than the site-wide policy: see logoCSP.
		w.Header().Set("Content-Security-Policy", logoCSP)
		_, _ = w.Write(data)
		return
	}

	http.NotFound(w, r)
}
