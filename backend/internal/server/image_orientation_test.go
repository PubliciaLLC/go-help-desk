package server_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A phone stores a portrait photo sideways and says so only in EXIF. What is
// downloaded must be upright, since no tag is written back.
func TestUpload_APhoneJPEGIsStoredUpright(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	tk, err := h.ticketSvc.Create(t.Context(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Orientation", Description: "x", CategoryID: h.catID,
		ReporterUserID: &h.staffID,
	})
	require.NoError(t, err)

	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 24)), nil))
	// SOI, then an APP1 whose one big-endian tag is Orientation = 6.
	in := append([]byte("\xFF\xD8\xFF\xE1\x00\x22Exif\x00\x00MM\x00\x2A\x00\x00\x00\x08\x00\x01"+
		"\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"), buf.Bytes()[2:]...)

	res := uploadNamed(t, h, tk.ID.String(), "photo.jpg", in)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)

	list := attachmentsOverHTTP(t, h, tk.ID.String())
	require.Len(t, list, 1)
	dl := h.do(t, http.MethodGet,
		"/api/v1/tickets/"+tk.ID.String()+"/attachments/"+list[0].ID.String(), nil)
	defer dl.Body.Close()
	require.Equal(t, http.StatusOK, dl.StatusCode)
	got, _, err := image.Decode(dl.Body)
	require.NoError(t, err)
	require.Equal(t, image.Pt(24, 40), got.Bounds().Size())
}
