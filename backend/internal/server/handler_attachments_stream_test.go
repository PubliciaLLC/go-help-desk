package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// streamedUpload posts a file of size bytes without holding it: the body is
// written into a pipe as the handler reads it, so the test's own memory does not
// grow with the file. It returns the response and the SHA-256 of what was sent.
func streamedUpload(t *testing.T, h *harness, ticketID, name string, size int) (*http.Response, string) {
	t.Helper()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	sum := sha256.New()
	go func() {
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			pw.CloseWithError(err)
			return
		}
		chunk := make([]byte, 64<<10)
		for i := range chunk {
			chunk[i] = byte('a' + i%26)
		}
		for left := size; left > 0; {
			n := min(left, len(chunk))
			sum.Write(chunk[:n])
			if _, err := fw.Write(chunk[:n]); err != nil {
				return
			}
			left -= n
		}
		pw.CloseWithError(mw.Close())
	}()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/"+ticketID+"/attachments", pr)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "ApiKey "+h.apiKey)
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	_ = pr.Close()
	return rec.Result(), hex.EncodeToString(sum.Sum(nil))
}

// What an upload costs in memory does not grow with the file. A file of 48 MiB
// used to be read whole (then copied for the scanner's and the archive's sake),
// so a 100 MB limit meant hundreds of megabytes per upload, and uploads queued
// for want of room. It is now written to disk as it arrives, hashed on the way
// past, and stored by a rename: the bytes that come out are the bytes that went in.
func TestUpload_TheMemoryItTakesDoesNotGrowWithTheFile(t *testing.T) {
	const mib = 1 << 20
	const size = 48 * mib
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetInt(t.Context(), admin.KeyAttachmentMaxMB, 100))
	require.NoError(t, h.adminSvc.SetString(t.Context(), admin.KeyAttachmentScanPolicy, "off"))
	id := ticketForUpload(t, h)

	// Warmed, so what is counted is the upload and not first use of anything.
	warm, _ := streamedUpload(t, h, id, "warm.txt", mib)
	require.Equal(t, http.StatusCreated, warm.StatusCode)
	_ = warm.Body.Close()

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res, wantSHA := streamedUpload(t, h, id, "big.txt", size)
	runtime.ReadMemStats(&after)
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(body))

	// Everything allocated while the request ran, garbage included. The old path
	// allocated more than three times the file; this one a few megabytes of
	// buffers and the response. A third of the file is far above the one and far
	// below the other.
	allocated := after.TotalAlloc - before.TotalAlloc
	require.Less(t, allocated, uint64(size/3),
		"the upload allocated %d MiB for a %d MiB file", allocated>>20, size>>20)

	atts := attachmentsOf(t, h, mustUUID(t, id))
	var stored int
	for _, a := range atts {
		if a.Filename != "big.txt" {
			continue
		}
		stored++
		require.Equal(t, int64(size), a.SizeBytes)
		require.NotNil(t, a.SHA256)
		require.Equal(t, wantSHA, *a.SHA256, "the hash is of the bytes that were sent")
		onDisk, err := os.Stat(a.StoragePath)
		require.NoError(t, err)
		require.Equal(t, int64(size), onDisk.Size(), "the stored file is the whole upload")
	}
	require.Equal(t, 1, stored)
}

// A file that is received and then refused leaves nothing on disk, wherever in
// the pipeline it is refused: the copy is cut off by the size limit, the image
// cannot be decoded, the type is not accepted, the field is missing.
func TestUpload_AReceivedFileIsRemovedWhenTheUploadIsRefused(t *testing.T) {
	const mib = 1 << 20
	cases := []struct {
		name string
		do   func(t *testing.T, h *harness, id string) *http.Response
		want int
	}{
		{"past the size limit", func(t *testing.T, h *harness, id string) *http.Response {
			require.NoError(t, h.adminSvc.SetInt(t.Context(), admin.KeyAttachmentMaxMB, 2))
			res, _ := streamedUpload(t, h, id, "big.txt", 3*mib)
			return res
		}, http.StatusRequestEntityTooLarge},
		{"an image that cannot be decoded", func(t *testing.T, h *harness, id string) *http.Response {
			return uploadAttachment(t, h, id, "photo.png", []byte("this is not a png"))
		}, http.StatusUnprocessableEntity},
		{"a type that is not accepted", func(t *testing.T, h *harness, id string) *http.Response {
			return uploadAttachment(t, h, id, "tool.exe", []byte("MZ"))
		}, http.StatusUnsupportedMediaType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetString(t.Context(), admin.KeyAttachmentScanPolicy, "off"))
			id := ticketForUpload(t, h)

			res := tc.do(t, h, id)
			defer res.Body.Close()
			require.Equal(t, tc.want, res.StatusCode)
			assertUploadLeftNothingBehind(t, h, id)
		})
	}
}

// A stored upload is the only file in its ticket's directory: the file it was
// received into is its own, renamed, and not a copy left beside it.
func TestUpload_StoringAFileLeavesOnlyTheStoredFile(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetString(t.Context(), admin.KeyAttachmentScanPolicy, "off"))
	id := ticketForUpload(t, h)

	res := uploadAttachment(t, h, id, "notes.txt", []byte("some notes"))
	_ = res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)

	entries, err := os.ReadDir(filepath.Join(h.attachDir, "tickets", id))
	require.NoError(t, err)
	require.Len(t, entries, 1, "one stored file and nothing beside it")
	require.NotContains(t, entries[0].Name(), ".incoming-")
}
