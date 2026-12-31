package server_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// heldUpload is an upload whose body arrives when the test sends it. The
// handler reads a body only once the upload has its turn.
type heldUpload struct {
	w       *io.PipeWriter
	tail    []byte
	reading chan struct{} // closed when the server has read the first part
	done    chan struct{}
	rec     *httptest.ResponseRecorder
}

func startHeldUpload(t *testing.T, h *harness, ticketID string) *heldUpload {
	t.Helper()
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	fw, err := mw.CreateFormFile("file", "log.txt")
	require.NoError(t, err)
	_, err = fw.Write([]byte("log"))
	require.NoError(t, err)
	head := bytes.Clone(body.Bytes())
	require.NoError(t, mw.Close())

	pr, pw := io.Pipe()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/"+ticketID+"/attachments", pr)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	h.authorize(t, req, h.asRequester)
	u := &heldUpload{
		w: pw, tail: body.Bytes()[len(head):],
		reading: make(chan struct{}), done: make(chan struct{}), rec: httptest.NewRecorder(),
	}
	go func() {
		defer close(u.done)
		h.srv.ServeHTTP(u.rec, req)
		_ = pr.Close()
	}()
	go func() {
		if _, err := pw.Write(head); err == nil {
			close(u.reading)
		}
	}()
	return u
}

func (u *heldUpload) finish(t *testing.T) {
	t.Helper()
	_, err := u.w.Write(u.tail)
	require.NoError(t, err)
	require.NoError(t, u.w.Close())
	await(t, u.done)
	require.Equal(t, http.StatusCreated, u.rec.Code, u.rec.Body.String())
}

func await(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out")
	}
}

// One account has two uploads in progress at once; a third waits, unread, and
// another account is not held up by them. The harness shares one database
// connection, so the requests are stepped one at a time.
func TestAttachmentUploads_OneAccountUploadsTwoAtOnce(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := h.requesterTicketForUpload(t)

	first := startHeldUpload(t, h, id)
	await(t, first.reading)
	second := startHeldUpload(t, h, id)
	await(t, second.reading)
	third := startHeldUpload(t, h, id)
	select {
	case <-third.reading:
		t.Fatal("a third upload of one account was read")
	case <-third.done:
		t.Fatalf("a third upload was answered: %d %s", third.rec.Code, third.rec.Body.String())
	case <-time.After(500 * time.Millisecond):
	}

	require.Equal(t, http.StatusCreated, uploadAttachment(t, h, id, "staff.txt", []byte("log")).StatusCode)

	first.finish(t)
	await(t, third.reading)
	second.finish(t)
	third.finish(t)
}

// requesterTicketForUpload is a ticket the seeded requester reported.
func (h *harness) requesterTicketForUpload(t *testing.T) string {
	t.Helper()
	tk, err := h.ticketSvc.Create(context.Background(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Mine", Description: "x", CategoryID: h.catID, ReporterUserID: &h.userID,
	})
	require.NoError(t, err)
	return tk.ID.String()
}
