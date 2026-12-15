package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// POST /api/v1/me/cc-link (WP-19, design §2.3 and §4 route 7). A signed-in
// person who holds an old copy link answers the ticket it opens, and nothing
// else. Every mismatch is the one generic 404, the same bytes whatever the
// reason, so the answer does not say whether the link was ever real.

const ccLinkPath = "/api/v1/me/cc-link"

// ccLinkReply is one answer of the route: its status and its raw body.
type ccLinkReply struct {
	status int
	raw    []byte
}

// postCCLink sends the token in the route's body as session s.
func postCCLink(t *testing.T, s *session, token string) ccLinkReply {
	t.Helper()
	res, b := s.send(t, http.MethodPost, ccLinkPath, map[string]any{"token": token})
	return ccLinkReply{status: res.StatusCode, raw: b}
}

// ccLinkCode is the error code of an answer, "" when the body is no envelope.
func ccLinkCode(t *testing.T, raw []byte) string {
	t.Helper()
	var v map[string]any
	require.NoError(t, json.Unmarshal(raw, &v), string(raw))
	return ccErrCode(v)
}

// mintCCLink gives a copy row its own link, as a send to the copy would.
func mintCCLink(t *testing.T, h *harness, ticketID, rowID uuid.UUID) string {
	t.Helper()
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.ticketStore.CreateCCGuestToken(context.Background(), uuid.New(), ticketID, rowID, hashed, time.Now().Add(ticket.GuestTokenTTL)))
	return raw
}

// convertedCCLink is a copy of a ticket for addr, after the account for addr
// proved the address: the copy is linked to that account and its link is
// revoked. It returns the ticket, the account and the revoked link.
func convertedCCLink(t *testing.T, h *harness, addr string) (uuid.UUID, user.User, string) {
	t.Helper()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	acct, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: addr, DisplayName: "Copy", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)
	tk, row := emailOnlyCopy(t, h, addr)
	raw := mintCCLink(t, h, tk, row)
	_, err = h.ticketSvc.ConvertEmailOnlyCCs(ctx, acct.ID, addr, ticket.ConvertedBySignup)
	require.NoError(t, err)
	require.True(t, copyAccount(t, h, row).Valid, "precondition: the copy converted to the account")
	return tk, acct, raw
}

func TestCCLink_ConvertedLinkAnswersTheTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, acct, raw := convertedCCLink(t, h, "linked-copy@test.local")

	got := postCCLink(t, verifiedSession(t, h, acct.ID, user.RoleUser), raw)
	require.Equal(t, http.StatusOK, got.status, string(got.raw))
	var body map[string]any
	require.NoError(t, json.Unmarshal(got.raw, &body))
	require.Equal(t, map[string]any{"ticket_id": tk.String()}, body)
}

func TestCCLink_EveryMismatchIsTheGeneric404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, acct, _ := convertedCCLink(t, h, "mismatch-copy@test.local")
	s := verifiedSession(t, h, acct.ID, user.RoleUser)

	// An unknown link is the reference answer; every mismatch must match it
	// byte for byte.
	generic := postCCLink(t, s, uuid.NewString())
	require.Equal(t, http.StatusNotFound, generic.status, string(generic.raw))
	require.Equal(t, "not_found", ccLinkCode(t, generic.raw))

	same := func(name string, got ccLinkReply) {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, generic.status, got.status, string(got.raw))
			require.Equal(t, string(generic.raw), string(got.raw))
		})
	}

	same("an empty token", postCCLink(t, s, ""))

	// A link to a copy nobody converted: live, and not the caller's.
	liveTicket, liveRow := emailOnlyCopy(t, h, "live-copy@test.local")
	same("a live link that was never converted", postCCLink(t, s, mintCCLink(t, h, liveTicket, liveRow)))

	// A converted link of another account.
	_, _, otherRaw := convertedCCLink(t, h, "other-copy@test.local")
	same("another account's converted link", postCCLink(t, s, otherRaw))

	// A converted copy that has since been removed from the ticket.
	gone, goneAcct, goneRaw := convertedCCLink(t, h, "removed-copy@test.local")
	goneRow := uuid.Nil
	require.NoError(t, h.tx.QueryRow(`SELECT id FROM ticket_ccs WHERE ticket_id = $1 AND user_id = $2`, gone, goneAcct.ID).Scan(&goneRow))
	_, err := h.ticketStore.DeleteCC(context.Background(), gone, goneRow)
	require.NoError(t, err)
	same("a link whose copy was removed", postCCLink(t, verifiedSession(t, h, goneAcct.ID, user.RoleUser), goneRaw))

	// A converted link on a ticket the position no longer reaches.
	_, _, posRaw := convertedCCLink(t, h, "position-copy@test.local")
	setGuestPosition(t, h, posOff)
	same("a converted link while the guest position refuses it", postCCLink(t, s, posRaw))
}

func TestCCLink_MachineIsSessionRequired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, _, raw := convertedCCLink(t, h, "machine-copy@test.local")
	// A requester cannot own a key, so the key belongs to the staff account. The
	// route refuses any key, whoever owns it.
	adminCookie := h.sessionCookieFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
	_, key := h.issueKeyFor(t, adminCookie, h.staffID, "tickets:read")

	req := httptest.NewRequest(http.MethodPost, ccLinkPath, bytes.NewBufferString(`{"token":"`+raw+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "ApiKey "+key)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	require.Equal(t, "session_required", ccLinkCode(t, rr.Body.Bytes()))
}

func TestCCLink_StaffCallerIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk, row := emailOnlyCopy(t, h, "staff-linked@test.local")
	// The conversion never links a staff account, but a role can change after
	// a link was made. The route still answers the generic 404 for it.
	_, err := h.ticketStore.LinkCC(context.Background(), row, h.staffID)
	require.NoError(t, err)
	raw := mintCCLink(t, h, tk, row)
	require.NoError(t, h.ticketStore.RevokeCCTokens(context.Background(), row))

	got := postCCLink(t, verifiedSession(t, h, h.staffID, user.RoleStaff), raw)
	require.Equal(t, http.StatusNotFound, got.status, string(got.raw))
	require.Equal(t, "not_found", ccLinkCode(t, got.raw))
}

func TestCCLink_RestrictedSessionIsCleanupRequired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, acct, raw := convertedCCLink(t, h, "restricted-copy@test.local")
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	// The account has a factor now; a password-only session has not proved it.
	setTOTP(t, ctx, h.userStore, acct.ID)
	restricted := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: acct.ID, Role: user.RoleUser, MFAPassed: true, ProvedWith: "password"}))}
	require.True(t, isRestricted(t, restricted), "precondition: the password-only session is restricted")

	res, body := restricted.send(t, http.MethodPost, ccLinkPath, map[string]any{"token": raw})
	refusedAsCleanup(t, res, body, "a restricted session asks the route")
}

func TestCCLink_SwitchOffIs403WithWords(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, acct, raw := convertedCCLink(t, h, "switch-copy@test.local")
	setTicketCC(t, h, false)

	got := postCCLink(t, verifiedSession(t, h, acct.ID, user.RoleUser), raw)
	require.Equal(t, http.StatusForbidden, got.status, string(got.raw))
	require.Equal(t, "forbidden", ccLinkCode(t, got.raw))
}

// A signed-in copy that cannot see the ticket does not learn it from the link:
// the answer in Off is the generic 404, byte for byte, and it comes back when
// the position reaches the ticket again (DESIGN: "that account can still see
// the ticket as a CC").
func TestCCLink_OutOfReachIsTheGeneric404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, acct, raw := convertedCCLink(t, h, "out-of-reach-copy@test.local")
	s := verifiedSession(t, h, acct.ID, user.RoleUser)

	generic := postCCLink(t, s, uuid.NewString())
	require.Equal(t, http.StatusNotFound, generic.status, string(generic.raw))

	setGuestPosition(t, h, posOff)
	got := postCCLink(t, s, raw)
	require.Equal(t, generic.status, got.status, string(got.raw))
	require.Equal(t, string(generic.raw), string(got.raw))
	require.Equal(t, "not_found", ccLinkCode(t, got.raw))

	setGuestPosition(t, h, posCopyOnly)
	got = postCCLink(t, s, raw)
	require.Equal(t, http.StatusOK, got.status, string(got.raw))
	require.JSONEq(t, `{"ticket_id":"`+tk.String()+`"}`, string(got.raw))
}

// A guest's ticket is reached by a signed-in copy only in Guest submission
// (DESIGN: one reach rule). The converted link answers the ticket there and
// the generic 404, byte for byte, in Copy recipients only and in Off.
func TestCCLink_GuestTicketNeedsGuestSubmission(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posSubmission)
	tk, _ := guestOwnedTicket(t, h)
	addr := "guest-ticket-copy@test.local"
	acct, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: addr, DisplayName: "Copy", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)
	row := uuid.New()
	_, err = h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: row, TicketID: tk.ID, Email: addr, AddedBy: "requester", CanReply: true})
	require.NoError(t, err)
	raw := mintCCLink(t, h, tk.ID, row)
	_, err = h.ticketSvc.ConvertEmailOnlyCCs(ctx, acct.ID, addr, "signup")
	require.NoError(t, err)
	s := verifiedSession(t, h, acct.ID, user.RoleUser)
	generic := postCCLink(t, s, uuid.NewString())
	require.Equal(t, http.StatusNotFound, generic.status, string(generic.raw))

	got := postCCLink(t, s, raw)
	require.Equal(t, http.StatusOK, got.status, string(got.raw))
	require.JSONEq(t, `{"ticket_id":"`+tk.ID.String()+`"}`, string(got.raw))

	for _, pos := range []string{posCopyOnly, posOff} {
		setGuestPosition(t, h, pos)
		got = postCCLink(t, s, raw)
		require.Equal(t, generic.status, got.status, pos)
		require.Equal(t, string(generic.raw), string(got.raw), pos)
	}
}
