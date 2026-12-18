package server_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// WP-21 (design §2.4 guest link, steps 2 and 3): a copy's own link uploads
// under the same budgets as the guest's, and a copy at read is refused before
// any budget is spent or any byte of the body is read.

// readSpy records whether anything read the request body.
type readSpy struct {
	r    io.Reader
	read bool
}

func (s *readSpy) Read(p []byte) (int, error) {
	s.read = true
	return s.r.Read(p)
}

// guestUploadSpy posts one small file through a guest-token link, and reports
// whether the body was read.
func guestUploadSpy(t *testing.T, h *harness, token, name string) (*http.Response, *readSpy) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = fw.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	spy := &readSpy{r: &buf}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guest/attachments", spy)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Guest "+token)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result(), spy
}

// TestGuestUpload_ReadOnlyCCSpendsNothingReadsNothing: a read-only copy's link
// is refused with the generic 404 however often it tries, the body is never
// read, and the ticket's cap, refusal budget and hour are all still whole.
// The tier-1 copy's upload that follows is accepted, and only then is the
// hour spent.
func TestGuestUpload_ReadOnlyCCSpendsNothingReadsNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	setGuestUploads(t, h, true)
	setTicketCCUploads(t, h, true)
	setInt(t, h, perTicketKey, 5)
	setInt(t, h, perHourKey, 1)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, readOnly := ccReadOnlyLinkOn(t, h, tk.ID, "read-only-upload@test.local")
	_, reply := ccLinkOn(t, h, tk.ID, "reply-upload@test.local")

	// More attempts than the refusal budget of a ticket (20 an hour): any of
	// them that were charged would refuse the copy's upload below.
	const attempts = 25
	for i := range attempts {
		res, spy := guestUploadSpy(t, h, readOnly, "try.txt")
		body := readBody(t, res)
		require.Equal(t, http.StatusNotFound, res.StatusCode, "attempt %d: %s", i+1, body)
		require.False(t, spy.read, "attempt %d read the body of a refused upload", i+1)
	}

	res, _ := guestUploadSpy(t, h, reply, "first.txt")
	require.Equal(t, http.StatusCreated, res.StatusCode, "the copy who can reply is not held up by the read-only attempts: %s", readBody(t, res))

	res, _ = guestUploadSpy(t, h, reply, "second.txt")
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the one hour is spent by the copy's own upload: %s", readBody(t, res))

	atts, err := h.ticketSvc.ListAttachments(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Len(t, atts, 1)
}

// TestGuestUpload_ACCLinkSpendsTheGuestsHour: on a guest's ticket, the guest
// and a tier-1 copy share one cap and one hour. Each file a copy attaches
// counts as a guest file and spends the ticket's hour.
func TestGuestUpload_ACCLinkSpendsTheGuestsHour(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posSubmission)
	setGuestUploads(t, h, true)
	setTicketCCUploads(t, h, true)
	setInt(t, h, perTicketKey, 5)
	setInt(t, h, perHourKey, 2)
	tk, guestToken := guestOwnedTicket(t, h)
	_, copyToken := ccLinkOn(t, h, tk.ID, "copy-of-guest@test.local")

	res, _ := guestUploadSpy(t, h, guestToken, "guest.txt")
	require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
	res, _ = guestUploadSpy(t, h, copyToken, "copy.txt")
	require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))

	res, _ = guestUploadSpy(t, h, guestToken, "guest-again.txt")
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the guest's second file is past the shared hour: %s", readBody(t, res))
	res, _ = guestUploadSpy(t, h, copyToken, "copy-again.txt")
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the copy's second file is past the shared hour: %s", readBody(t, res))

	atts, err := h.ticketSvc.ListAttachments(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Len(t, atts, 2)
	n, err := h.ticketStore.CountGuestAttachments(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Equal(t, 2, n, "a copy's file counts in the guest cap, as the guest's does")
	var copied int
	for _, a := range atts {
		if a.CCID != nil {
			copied++
		}
	}
	require.Equal(t, 1, copied, "the copy's file names its row, and the guest's does not")
}

// TestGuestUpload_CopyLinkSharesTheCap: the cap is the ticket's, not the link's.
// A copy's file takes the last slot, and the guest is then answered as a full
// ticket.
func TestGuestUpload_CopyLinkSharesTheCap(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	setGuestUploads(t, h, true)
	setTicketCCUploads(t, h, true)
	setInt(t, h, perTicketKey, 1)
	setInt(t, h, perHourKey, 5)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyToken := ccLinkOn(t, h, tk.ID, "cap-copy@test.local")
	_, otherCopy := ccLinkOn(t, h, tk.ID, "cap-other@test.local")

	res, _ := guestUploadSpy(t, h, copyToken, "copy.txt")
	require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
	res, _ = guestUploadSpy(t, h, otherCopy, "other.txt")
	require.Equal(t, http.StatusConflict, res.StatusCode, "the ticket's one slot is taken: %s", readBody(t, res))
}

// TestGuestUpload_CopyLinkRefusedWhileCopyUploadsAreOff: with the copy uploads
// switch off, a copy's link is refused as a guest's is, whatever the position
// and whatever guest_attachments_enabled says.
func TestGuestUpload_CopyLinkRefusedWhileCopyUploadsAreOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	setGuestUploads(t, h, true)
	setTicketCCUploads(t, h, false)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyToken := ccLinkOn(t, h, tk.ID, "off-copy@test.local")

	res, spy := guestUploadSpy(t, h, copyToken, "off.txt")
	require.Equal(t, http.StatusNotFound, res.StatusCode, readBody(t, res))
	require.False(t, spy.read)
}

// TestGuestUpload_CopySwitchIsIndependentOfTheGuestsSwitch: the copy uploads
// switch admits a copy's link without guest_attachments_enabled, and does not
// admit the guest's own link, which still needs its own switch.
func TestGuestUpload_CopySwitchIsIndependentOfTheGuestsSwitch(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posSubmission)
	setGuestUploads(t, h, false)
	setTicketCCUploads(t, h, true)
	tk, guestToken := guestOwnedTicket(t, h)
	_, copyToken := ccLinkOn(t, h, tk.ID, "independent-copy@test.local")

	res, spy := guestUploadSpy(t, h, copyToken, "copy.txt")
	require.Equal(t, http.StatusCreated, res.StatusCode, "a copy's upload needs only the copy switch: %s", readBody(t, res))
	require.True(t, spy.read)

	res, spy = guestUploadSpy(t, h, guestToken, "guest.txt")
	require.Equal(t, http.StatusNotFound, res.StatusCode, "the guest's own upload still needs guest_attachments_enabled: %s", readBody(t, res))
	require.False(t, spy.read)
}

// TestGuestUpload_CopySwitchDefaultsOff: an install that has never set the copy
// uploads switch refuses a copy's upload, even with guest uploads on.
func TestGuestUpload_CopySwitchDefaultsOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	setGuestUploads(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyToken := ccLinkOn(t, h, tk.ID, "default-copy@test.local")

	res, spy := guestUploadSpy(t, h, copyToken, "default.txt")
	require.Equal(t, http.StatusNotFound, res.StatusCode, readBody(t, res))
	require.False(t, spy.read)
}

// setTicketCCUploads turns the copy recipients' upload switch on or off.
func setTicketCCUploads(t *testing.T, h *harness, on bool) {
	t.Helper()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyTicketCCAttachmentsEnabled, on))
}
