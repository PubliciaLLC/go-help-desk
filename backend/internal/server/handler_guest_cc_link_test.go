package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/outboxstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// A CC's own link (WP-10). A guest link and a CC's link are two principals on
// one ticket: the guest's own link needs guest submission, and a CC's link
// needs ticket_cc_enabled and a position that admits it on this kind of
// ticket. Every refusal is the generic 404 the guest routes already give.

// The three guest positions, as the two switches are set (admin.PositionOf).
const (
	posOff        = "off"
	posCopyOnly   = "copy_recipients_only"
	posSubmission = "guest_submission"
)

// setGuestPosition writes the two guest switches for one position. SetBool
// does not run the email rule, so the copy position can be set on a harness
// with no SMTP.
func setGuestPosition(t *testing.T, h *harness, pos string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, pos == posSubmission))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestCCEnabled, pos != posOff))
}

// guestOwnedTicket is a guest's ticket and the guest's own link to it.
func guestOwnedTicket(t *testing.T, h *harness) (ticket.Ticket, string) {
	t.Helper()
	ctx := context.Background()
	email := "guest@test.local"
	tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Printer jammed", Description: "again", CategoryID: h.catID,
		GuestEmail: &email, GuestName: "Ada",
	})
	require.NoError(t, err)
	token, err := h.ticketSvc.IssueGuestToken(ctx, tk.ID)
	require.NoError(t, err)
	require.NotEmpty(t, token)
	return tk, token
}

// ccLinkOn makes an email-only copy of a ticket and mints that CC's own link.
// The row is written through the store, as copyStaffOn does, because the add
// door's budgets are not what these tests are about.
func ccLinkOn(t *testing.T, h *harness, ticketID uuid.UUID, email string) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: id, TicketID: ticketID, Email: email, AddedBy: "requester", CanReply: true})
	require.NoError(t, err)
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.ticketStore.CreateCCGuestToken(ctx, uuid.New(), ticketID, id, hashed, time.Now().Add(ticket.GuestTokenTTL)))
	return id, raw
}

// The guest's token, and a CC's on the same guest ticket, each reach the ticket.
func TestCCLink_OnGuestTicketNeedsSubmission(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	tk, _ := guestOwnedTicket(t, h)
	_, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")

	setGuestPosition(t, h, posCopyOnly)
	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", cc, nil)
	res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode, "copy recipients only: a CC's link on a guest's ticket is refused")

	setGuestPosition(t, h, posSubmission)
	res = h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", cc, nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "guest submission: the CC's link reads the ticket")
}

// A CC's link never has the guest's follow-up. The guest's own link does, on a
// closed ticket, in the same position.
func TestCCLink_FollowUpIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	tk, own := guestOwnedTicket(t, h)
	_, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")
	closeGuestTicket(t, h, tk)

	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/follow-up", cc, nil)
	res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode, "a CC's link cannot follow up")

	res = h.doGuest(t, http.MethodPost, "/api/v1/guest/follow-up", own, nil)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode, "the guest's own link still follows up")
}

// A restricted browser session (S1) does not change a CC's link: the guest
// routes never read the session, so the answer is the same bytes as with no
// cookie at all.
func TestCCLink_WorksWithRestrictedCookie(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	mfaOptionalForStaff(t, h)
	directTOTP(t, h)
	restricted := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, ProvedWith: "password"}))}
	require.True(t, isRestricted(t, restricted), "precondition: the password-only session is restricted")

	tk, _ := guestOwnedTicket(t, h)
	_, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")

	rRes, rBody := guestSend(t, h, restricted, http.MethodGet, "/api/v1/guest/ticket", cc, "", nil)
	aRes, aBody := guestSend(t, h, nil, http.MethodGet, "/api/v1/guest/ticket", cc, "", nil)
	require.Equal(t, http.StatusOK, aRes.StatusCode, "no cookie: %s", aBody)
	require.Equal(t, http.StatusOK, rRes.StatusCode, "restricted: %s", rBody)
	require.Equal(t, string(aBody), string(rBody), "a restricted session changes the CC's answer")
}

// The CC switch is the master: with ticket_cc_enabled off a CC's link on an
// account's ticket reads nothing, and it reads again when the switch is back.
func TestCCLink_DiesWhenTicketCCIsOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")

	read := func() int {
		res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", cc, nil)
		res.Body.Close()
		return res.StatusCode
	}
	require.Equal(t, http.StatusOK, read(), "copy recipients only: a CC's link on an account's ticket reads")
	setTicketCC(t, h, false)
	require.Equal(t, http.StatusNotFound, read(), "ticket_cc_enabled off: the link is dead")
	setTicketCC(t, h, true)
	require.Equal(t, http.StatusOK, read(), "the link lives again when the switch is back")
}

// answers is the status a route gives in off, copy-only and submission.
type answers struct{ off, copyOnly, submission int }

// The position table: every guest-token route, for each principal, in each
// position. The seven gate sites of handler_guest.go are the rows that carry a
// token or a position; a CC's link is refused on the three routes that are
// not yet built for it (replies and uploads by a CC link await their tier, WP-21
// and WP-7's reply path, and follow-up is never a CC's).
func TestGuestPosition_EverySiteByPrincipal(t *testing.T) {
	const (
		guestLink   = "guest's link"
		ccOnGuest   = "CC's link, guest ticket"
		ccOnAccount = "CC's link, account ticket"
	)
	want := map[string]map[string]answers{
		"GET /guest/ticket": {
			guestLink:   {404, 404, 200},
			ccOnGuest:   {404, 404, 200},
			ccOnAccount: {404, 200, 200},
		},
		"POST /guest/follow-up": { // on a closed ticket
			guestLink:   {404, 404, 201},
			ccOnGuest:   {404, 404, 404},
			ccOnAccount: {404, 404, 404},
		},
		"POST /guest/replies": { // a copy's link replies where its position admits it (WP-11b 2)
			guestLink:   {404, 404, 201},
			ccOnGuest:   {404, 404, 201},
			ccOnAccount: {404, 201, 201},
		},
		"POST /guest/attachments": { // a copy uploads where its position admits it, as it replies (WP-21)
			guestLink:   {404, 404, 201},
			ccOnGuest:   {404, 404, 201},
			ccOnAccount: {404, 201, 201},
		},
	}
	positions := []struct {
		name string
		pick func(answers) int
		pos  string
	}{
		{"off", func(a answers) int { return a.off }, posOff},
		{"copy recipients only", func(a answers) int { return a.copyOnly }, posCopyOnly},
		{"guest submission", func(a answers) int { return a.submission }, posSubmission},
	}
	for _, p := range positions {
		t.Run(p.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			setTicketCC(t, h, true)
			setGuestPosition(t, h, p.pos)
			setGuestUploads(t, h, true)
			setTicketCCUploads(t, h, true)

			for route, byPrincipal := range want {
				for principal, a := range byPrincipal {
					status := probeGuestRoute(t, h, route, principal)
					require.Equal(t, p.pick(a), status, "%s by %s at %s", route, principal, p.name)
				}
			}

			// The three sites that take no token are decided by the position
			// alone. Resend is answered in copy recipients only: it sends nothing
			// for a guest's ticket there, and that is decided at send time.
			tk, _ := guestOwnedTicket(t, h)
			fields := h.doGuest(t, http.MethodGet, "/api/v1/guest/fields?category_id="+h.catID.String(), "", nil)
			fields.Body.Close()
			require.Equal(t, p.pick(answers{404, 404, 200}), fields.StatusCode, "GET /guest/fields at %s", p.name)
			create := h.doGuest(t, http.MethodPost, "/api/v1/guest/tickets", "", json.RawMessage(guestTicketBody(h)))
			createBody, _ := io.ReadAll(create.Body)
			create.Body.Close()
			require.Equal(t, p.pick(answers{404, 404, 201}), create.StatusCode, "POST /guest/tickets at %s: %s", p.name, createBody)
			resendRes := h.doGuest(t, http.MethodPost, "/api/v1/guest/resend", "",
				map[string]any{"tracking_number": string(tk.TrackingNumber), "email": "guest@test.local"})
			resendRes.Body.Close()
			require.Equal(t, p.pick(answers{404, 202, 202}), resendRes.StatusCode, "POST /guest/resend at %s", p.name)
		})
	}
}

// probeGuestRoute makes one guest-token call with a fresh ticket of the kind the
// principal needs, and returns the status it got.
func probeGuestRoute(t *testing.T, h *harness, route, principal string) int {
	t.Helper()
	var (
		tk    ticket.Ticket
		token string
	)
	switch principal {
	case "guest's link":
		tk, token = guestOwnedTicket(t, h)
	case "CC's link, guest ticket":
		tk, _ = guestOwnedTicket(t, h)
		_, token = ccLinkOn(t, h, tk.ID, "copied@test.local")
	case "CC's link, account ticket":
		tk = ticketFor(t, h, "Account ticket", h.userID)
		_, token = ccLinkOn(t, h, tk.ID, "copied@test.local")
	default:
		t.Fatalf("unknown principal %q", principal)
	}
	if route == "POST /guest/follow-up" {
		closeGuestTicket(t, h, tk)
	}
	switch route {
	case "GET /guest/ticket":
		res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
		res.Body.Close()
		return res.StatusCode
	case "POST /guest/follow-up":
		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/follow-up", token, nil)
		res.Body.Close()
		return res.StatusCode
	case "POST /guest/replies":
		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, map[string]any{"body": "any news?"})
		res.Body.Close()
		return res.StatusCode
	case "POST /guest/attachments":
		return guestUpload(t, h, token).StatusCode
	}
	t.Fatalf("unknown route %q", route)
	return 0
}

// guestUpload posts one small file through a guest link.
func guestUpload(t *testing.T, h *harness, token string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "note.txt")
	require.NoError(t, err)
	_, err = fw.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guest/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Guest "+token)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	res := rr.Result()
	res.Body.Close()
	return res
}

// A CC on an account's ticket can resend their own link, and the link that is
// sent works. Copy recipients only is enough for it.
func TestGuestResend_CopyOnlyCCGetsItsLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	ccLinkOn(t, h, tk.ID, "copied@test.local")

	store := outboxstore.New(h.q)
	h.dispatcher.outbox = notify.NewOutboxDispatcher(store, []string{"email"}, nil)
	resend(t, h, string(tk.TrackingNumber), "copied@test.local")
	rows, err := store.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NoError(t, store.Retry(ctx, rows[0].ID, time.Now().Add(-time.Second), "released by test"))

	email := &recordingChannel{}
	w := notify.NewWorker(store, map[string]notification.Dispatcher{
		"email": notify.NewGuestLinkDispatcher(email, h.srv.PrepareGuestLink),
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, err = w.RunOnce(ctx)
	require.NoError(t, err)
	require.Len(t, email.got, 1, "the CC's link was not sent")
	require.Equal(t, "copied@test.local", email.got[0].Recipient)

	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", email.got[0].GuestToken, nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "the link that was sent does not work")
}

// A copy's own resend is one per row per five minutes (the copy's budget,
// guest-resend:<ticket>:<copy> in the limiter). Without it, anyone who knows a
// tracking number and a copy's address could have that copy mailed a new link
// per request, each one killing the link the copy holds. It spends nothing of
// the guest's own budget on the ticket.
func TestGuestResend_ACopysBudgetIsOnePerRowPerFiveMinutes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	ccLinkOn(t, h, tk.ID, "copied@test.local")
	ev := resendEvent(string(tk.TrackingNumber), "copied@test.local")

	out, ok, err := h.srv.PrepareGuestLink(context.Background(), ev)
	require.NoError(t, err)
	require.True(t, ok, "the first resend of a copy's row is sent")
	require.NotEmpty(t, out.GuestToken)

	out, ok, err = h.srv.PrepareGuestLink(context.Background(), ev)
	require.NoError(t, err)
	require.False(t, ok, "a second resend of the same row inside five minutes is not sent")
	require.Empty(t, out.GuestToken, "and no link was made, so the copy's link is not killed")

	require.Empty(t, rateRows(t, h, "guest-resend:"+tk.ID.String()), "a copy's resend does not spend the guest's guest-resend:<ticket>")

	// The stored row is the limiter's name, then the key: guest-resend:<ticket>:<copy>.
	rows := rateRows(t, h, "guest-resend:")
	require.Len(t, rows, 1, "one row for the copy's resend")
	for k, n := range rows {
		require.True(t, strings.HasPrefix(k, "guest-resend:"+tk.ID.String()+":"), "stored as %q", k)
		require.Equal(t, 1, n, "the first resend is counted once")
	}
}

// Copy recipients only sends nothing for a guest's own address: a guest ticket
// gets no link in that position, whatever a resend asks for.
func TestGuestResend_CopyOnlyNeverSendsAGuestTicketsLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setGuestPosition(t, h, posCopyOnly)
	tk, _ := guestOwnedTicket(t, h)

	store := outboxstore.New(h.q)
	h.dispatcher.outbox = notify.NewOutboxDispatcher(store, []string{"email"}, nil)
	resend(t, h, string(tk.TrackingNumber), "guest@test.local")
	rows, err := store.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NoError(t, store.Retry(ctx, rows[0].ID, time.Now().Add(-time.Second), "released by test"))

	email := &recordingChannel{}
	w := notify.NewWorker(store, map[string]notification.Dispatcher{
		"email": notify.NewGuestLinkDispatcher(email, h.srv.PrepareGuestLink),
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, err = w.RunOnce(ctx)
	require.NoError(t, err)
	require.Empty(t, email.got, "copy recipients only sent a link on a guest ticket")
}

// A copy on a guest's ticket can ask for its own link again (S9): a copy whose
// link expired or was lost has no other way back to the ticket until the next
// mail. The guest ticket's position rule decides it: guest submission admits a
// copy's link there, copy recipients only does not.
func TestGuestResend_ACopyOnAGuestTicketGetsItsLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	tk, _ := guestOwnedTicket(t, h)
	ccLinkOn(t, h, tk.ID, "copied@test.local")

	setGuestPosition(t, h, posSubmission)
	out, ok, err := h.srv.PrepareGuestLink(ctx, resendEvent(string(tk.TrackingNumber), "copied@test.local"))
	require.NoError(t, err)
	require.True(t, ok, "a copy on a guest's ticket is sent its own link in guest submission")
	require.NotEmpty(t, out.GuestToken)
	require.Equal(t, "copied@test.local", out.Recipient)
}

// The negative half of S9, on its own: in copy recipients only a copy on a
// guest's ticket gets no link. It must not share a row with the test above,
// because that test's send already spends the row's resend budget, and a
// refusal from the budget would pass this assertion for the wrong reason.
func TestGuestResend_ACopyOnAGuestTicketIsNotSentInCopyOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	tk, _ := guestOwnedTicket(t, h)
	ccLinkOn(t, h, tk.ID, "copied@test.local")

	setGuestPosition(t, h, posCopyOnly)
	out, ok, err := h.srv.PrepareGuestLink(ctx, resendEvent(string(tk.TrackingNumber), "copied@test.local"))
	require.NoError(t, err)
	require.False(t, ok, "copy recipients only sends nothing for a copy on a guest's ticket")
	require.Empty(t, out.GuestToken)
}

func setTicketCC(t *testing.T, h *harness, on bool) {
	t.Helper()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyTicketCCEnabled, on))
}
