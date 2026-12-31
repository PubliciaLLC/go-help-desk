package server_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// WP-20 (design §2.4, signed-in door): a copy recipient attaches to a ticket as
// themselves, at the tier the copy holds. A read-only copy is 403 and stores
// nothing; a Closed ticket and a Resolved one past its window are refused for
// every copy; a staff member outside scope who is a copy is judged as a copy.

// uploadAsSession posts one file as the signed-in session s.
func uploadAsSession(t *testing.T, s *session, ticketID, name string, content []byte) *http.Response {
	t.Helper()
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	fw, err := mw.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = fw.Write(content)
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/"+ticketID+"/attachments", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, c := range s.jar {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	s.h.srv.ServeHTTP(rec, req)
	return rec.Result()
}

// resolvePastWindow moves the ticket to Resolved, resolved long enough ago that
// the reopen window has closed.
func resolvePastWindow(t *testing.T, h *harness, id uuid.UUID) {
	t.Helper()
	_, err := h.tx.Exec(`UPDATE tickets SET status_id = (SELECT id FROM statuses WHERE name = $1),
	                      resolved_at = now() - interval '30 days' WHERE id = $2`, ticket.StatusNameResolved, id)
	require.NoError(t, err)
}

// attachmentsOf is what the ticket stores, read back through the domain.
func attachmentsOf(t *testing.T, h *harness, id uuid.UUID) []ticket.Attachment {
	t.Helper()
	atts, err := h.ticketSvc.ListAttachments(context.Background(), id)
	require.NoError(t, err)
	return atts
}

// TestUploadAttachment_CopyUploadsAsTheCopy: a reply-tier copy with an account
// attaches: 201, the file names the copy row and its address, and it is not a
// guest's upload (the cap does not count it).
func TestUploadAttachment_CopyUploadsAsTheCopy(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const addr = "copy-upload@test.local"
	tk, acct, _ := convertedCCLink(t, h, addr)
	setTicketCCUploads(t, h, true)

	res := uploadAsSession(t, verifiedSession(t, h, acct.ID, user.RoleUser), tk.String(), "shot.txt", []byte("log"))
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(body))

	atts := attachmentsOf(t, h, tk)
	require.Len(t, atts, 1)
	require.NotNil(t, atts[0].CCID, "the file names the copy row it came through")
	require.Equal(t, addr, atts[0].CCEmail, "staff see the copy's address, the customer never does")
	require.False(t, atts[0].UploadedByGuest)
}

func TestUploadAttachment_CopyOnClosedTicketIs409(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk, acct, _ := convertedCCLink(t, h, "copy-closed@test.local")
	setTicketCCUploads(t, h, true)
	require.NoError(t, h.ticketSvc.Close(ctx, tk, ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}))

	res := uploadAsSession(t, verifiedSession(t, h, acct.ID, user.RoleUser), tk.String(), "shot.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusConflict, res.StatusCode)
	require.Empty(t, attachmentsOf(t, h, tk))
}

func TestUploadAttachment_CopyPastReopenWindowIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, acct, _ := convertedCCLink(t, h, "copy-window@test.local")
	setTicketCCUploads(t, h, true)
	resolvePastWindow(t, h, tk)

	res := uploadAsSession(t, verifiedSession(t, h, acct.ID, user.RoleUser), tk.String(), "shot.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusConflict, res.StatusCode, "reopen_window_closed")
	require.Empty(t, attachmentsOf(t, h, tk))
}

// TestUploadAttachment_ReadOnlyCopyIs403AndStoresNothing: a copy added by staff
// without "Can reply" reads only, and is refused before anything is stored.
func TestUploadAttachment_ReadOnlyCopyIs403AndStoresNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	const addr = "copy-readonly@test.local"
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	setTicketCCUploads(t, h, true)
	tk := ticketFor(t, h, "Read only copy", h.userID)
	acct, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: addr, DisplayName: "Read only", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)
	_, err = h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: uuid.New(), TicketID: tk.ID, Email: addr,
		AddedBy: "staff", AddedByUserID: database.NullUUID(&h.staffID), CanReply: false, StaffGrant: true})
	require.NoError(t, err)
	_, err = h.ticketSvc.ConvertEmailOnlyCCs(ctx, acct.ID, addr, ticket.ConvertedBySignup)
	require.NoError(t, err)

	res := uploadAsSession(t, verifiedSession(t, h, acct.ID, user.RoleUser), tk.ID.String(), "shot.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	require.Empty(t, attachmentsOf(t, h, tk.ID))
}

// TestUploadAttachment_StaffCopyOutOfScope: a staff member outside the ticket's
// scope, reached only as a copy, attaches as a copy (reply_notes): 201 on an
// open ticket, and refused on a Closed one, as any copy is.
func TestUploadAttachment_StaffCopyOutOfScope(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly) // where a copy reaches an account's ticket
	setTicketCCUploads(t, h, true)
	enableScope(t, h)
	tk := ticketFor(t, h, "Out of scope for the staff member", h.userID)
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: uuid.New(), TicketID: tk.ID, Email: "staff-copy@test.local",
		UserID: uuid.NullUUID{UUID: h.staffID, Valid: true}, AddedBy: "requester", CanReply: true, StaffGrant: true})
	require.NoError(t, err)
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)

	res := uploadAsSession(t, staff, tk.ID.String(), "note.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)

	// Still staff: the requester's hourly upload budget (20) is not theirs.
	for range 20 {
		res = uploadAsSession(t, staff, tk.ID.String(), "more.txt", []byte("log"))
		defer res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
	}

	require.NoError(t, h.ticketSvc.Close(ctx, tk.ID, ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}))
	res = uploadAsSession(t, staff, tk.ID.String(), "note2.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusConflict, res.StatusCode)
}

// TestUploadAttachment_CopyRefusedWhileCopyUploadsAreOff: the switch governs a
// copy's upload signed in as it governs the copy's link (ticket_cc_attachments_enabled,
// off by default). A copy with the switch off gets the generic 404 that its link
// gets, before the lifecycle is read, so a Closed ticket answers 404 too, and
// nothing is stored. The reporter is not a copy and is not governed by it.
func TestUploadAttachment_CopyRefusedWhileCopyUploadsAreOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	const addr = "copy-off@test.local"
	tk, acct, _ := convertedCCLink(t, h, addr)
	copySession := verifiedSession(t, h, acct.ID, user.RoleUser)

	res := uploadAsSession(t, copySession, tk.String(), "shot.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode, readBody(t, res))
	require.Empty(t, attachmentsOf(t, h, tk))

	require.NoError(t, h.ticketSvc.Close(ctx, tk, ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}))
	res = uploadAsSession(t, copySession, tk.String(), "shot2.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode, readBody(t, res))
	require.Empty(t, attachmentsOf(t, h, tk))

	reported := ticketFor(t, h, "Reporter uploads with copies off", h.userID)
	res = uploadAsSession(t, verifiedSession(t, h, h.userID, user.RoleUser), reported.ID.String(), "mine.txt", []byte("log"))
	defer res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
}
