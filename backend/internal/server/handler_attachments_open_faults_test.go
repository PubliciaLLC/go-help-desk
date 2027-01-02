package server_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A download whose stored file is missing is the 404 it always was, now logged:
// the row names a file that is gone, which is lost data an operator must see. A
// file that is there and cannot be opened is a fault, a 500.
func storeOneAttachment(t *testing.T, h *harness) (ticketID, attachID, path string) {
	t.Helper()
	tk, err := h.ticketSvc.Create(context.Background(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain,
		SourceChannel: ticket.ChannelWeb, Subject: "Attachment", Description: "has one", CategoryID: h.catID,
		ReporterUserID: &h.staffID})
	require.NoError(t, err)
	res := uploadAttachment(t, h, tk.ID.String(), "notes.txt", []byte("hello"))
	require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
	files := filesUnder(t, h.attachDir)
	require.Len(t, files, 1)
	return tk.ID.String(), attachmentIDNamed(t, h, tk.ID.String(), "notes.txt"), files[0]
}

func TestDownloadAttachment_AnOpenFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID, attachID, path := storeOneAttachment(t, h)

	res := h.do(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/attachments/"+attachID, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "healthy first")
	res.Body.Close()

	// A symbolic link to itself cannot be opened (ELOOP), whoever the process
	// runs as, so this is an open that fails for a reason other than "missing".
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Symlink(path, path))
	log := captureLogs(t)
	res = h.do(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/attachments/"+attachID, nil)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Contains(t, log.String(), "opening attachment")
}

func TestDownloadAttachment_AMissingFileIs404AndLogged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID, attachID, path := storeOneAttachment(t, h)

	require.NoError(t, os.Remove(path))
	log := captureLogs(t)
	res := h.do(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/attachments/"+attachID, nil)
	body := readBody(t, res)
	require.Equal(t, http.StatusNotFound, res.StatusCode, body)
	require.Contains(t, body, "file not found on disk")
	require.Contains(t, log.String(), "attachment row has no file")
	require.Contains(t, log.String(), attachID, "the log names the attachment, never the file's path")
	require.NotContains(t, log.String(), filepath.Base(path))
}
