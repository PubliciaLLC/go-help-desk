package server_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Dashboard, report and download behaviours that had no test (#1038).

// copiedTicket files a ticket for the seeded requester and copies account on it,
// with copies switched on. A copy reaches nothing until copy recipients are on
// too, so both switches are set.
func copiedTicket(t *testing.T, h *harness, account uuid.UUID, email string) ticket.Ticket {
	t.Helper()
	ctx := context.Background()
	setTicketCC(t, h, true)
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestCCEnabled, true))
	tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{
		Subject: "Copied", Description: "x", DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		CategoryID: h.catID, Priority: ticket.PriorityMedium, ReporterUserID: &h.userID,
	})
	require.NoError(t, err)
	_, err = h.ticketStore.InsertCC(ctx, ticketstore.CC{
		ID: uuid.New(), TicketID: tk.ID, Email: email, UserID: uuid.NullUUID{UUID: account, Valid: true},
		AddedBy: "requester", CanReply: true,
	})
	require.NoError(t, err)
	return tk
}

func TestDashboard_ATicketOnlyCopiedOnIsNotCounted(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	acct, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
		Email: "dash-copy@test.local", DisplayName: "Copy", Role: user.RoleUser, Password: "a-real-passphrase",
	})
	require.NoError(t, err)
	tk := copiedTicket(t, h, acct.ID, "dash-copy@test.local")
	sess := verifiedSession(t, h, acct.ID, user.RoleUser)

	res, raw := sess.send(t, http.MethodGet, "/api/v1/tickets/"+tk.ID.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "positive control: the copy reaches the ticket: %s", raw)

	res, raw = sess.send(t, http.MethodGet, "/api/v1/dashboard", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "%s", raw)
	require.Contains(t, string(raw), `"key":"my_tickets","count":0`)
}

func TestKPI_ACopiedTicketOutsideAStaffMembersScopeIsNotCounted(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enableScope(t, h)
	tk := copiedTicket(t, h, h.staffID, "staff@test.local")

	res := h.do(t, http.MethodGet, "/api/v1/tickets/"+tk.ID.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "positive control: the copy reaches the ticket")
	res.Body.Close()
	admin := h.kpiAs(t, "admin", "")
	require.Equal(t, http.StatusOK, admin.status, "%s", admin.raw)
	require.EqualValues(t, 1, admin.Measures.Current.Created, "positive control: the ticket is in the period")

	staff := h.kpiAs(t, "staff", "")
	require.Equal(t, http.StatusOK, staff.status, "%s", staff.raw)
	require.Zero(t, staff.Measures.Current.Created)
	require.Zero(t, staff.createdInPeriod())
	require.Zero(t, staff.Backlog.Total)
	require.Zero(t, staff.Workload.Total)
}

func TestAttachmentDownload_ARefusedRenderSaysNotDownloadable(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, err := h.ticketSvc.Create(context.Background(), ticket.CreateInput{
		Subject: "Fetch dest", Description: "x", DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		CategoryID: h.catID, ReporterUserID: &h.staffID,
	})
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	res := uploadNamed(t, h, tk.ID.String(), "logo.png", buf.Bytes())
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	url := "/api/v1/tickets/" + tk.ID.String() + "/attachments/" + attachmentIDNamed(t, h, tk.ID.String(), "logo.png")

	res = h.doWithHeaders(t, http.MethodGet, url, nil, map[string]string{"Sec-Fetch-Dest": "image"})
	defer res.Body.Close()
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	code, _ := envelopeOf(t, res)
	require.Equal(t, "not_downloadable", code)
}
