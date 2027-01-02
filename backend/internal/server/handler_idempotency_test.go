package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Idempotency-Key on POST /tickets and POST /tickets/{id}/replies: a retry with
// the same key from the same account is answered with what the first request
// made, and writes, audits, announces and mails nothing.

const (
	idemCreatePath = "/api/v1/tickets"
	idemReplayed   = "Idempotent-Replayed"
)

// asCred puts a credential on a request.
type asCred func(t *testing.T, req *http.Request)

func (h *harness) asKey(key string) asCred {
	return func(t *testing.T, req *http.Request) { h.authorize(t, req, key) }
}

func asCookie(cookie string) asCred {
	return func(_ *testing.T, req *http.Request) { req.Header.Set("Cookie", cookie) }
}

// keyed sends raw as a JSON body with one Idempotency-Key header per element of
// keys (none: no header).
func (h *harness) keyed(t *testing.T, as asCred, method, path string, keys []string, raw string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(raw))
	as(t, req)
	req.Header.Set("Content-Type", "application/json")
	for _, k := range keys {
		req.Header.Add("Idempotency-Key", k)
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

func bodyJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

func (h *harness) newTicketBody(extra map[string]any) string {
	body := map[string]any{"subject": "Printer jammed", "description": "again", "category_id": h.catID.String()}
	for k, v := range extra {
		body[k] = v
	}
	b, _ := json.Marshal(body)
	return string(b)
}

// idemAnswer is what a create or a reply answered: its id, the replay header and
// the status.
type idemAnswer struct {
	status   int
	id       string
	replayed string
	body     string
}

func answerOf(t *testing.T, res *http.Response) idemAnswer {
	t.Helper()
	a := idemAnswer{status: res.StatusCode, replayed: res.Header.Get(idemReplayed)}
	raw := readAll(t, res)
	a.body = string(raw)
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &out)
	a.id = out.ID
	return a
}

// keyRows is how many keys the account holds.
func (h *harness) keyRows(t *testing.T, account uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRowContext(context.Background(),
		`SELECT count(*) FROM idempotency_keys WHERE user_id = $1`, account).Scan(&n))
	return n
}

func (h *harness) replyCount(t *testing.T, ticketID string) int {
	t.Helper()
	id, err := uuid.Parse(ticketID)
	require.NoError(t, err)
	replies, err := h.ticketSvc.ListReplies(context.Background(), id)
	require.NoError(t, err)
	return len(replies)
}

// auditRows is how many audit entries this test's transaction has written.
func (h *harness) auditRows(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRowContext(context.Background(),
		`SELECT count(*) FROM audit_log WHERE xmin::text = (txid_current() % 4294967296)::text`).Scan(&n))
	return n
}

func replyPath(ticketID string) string { return "/api/v1/tickets/" + ticketID + "/replies" }

func TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.dispatcher.record = true
	body := h.newTicketBody(nil)

	first := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"key-1"}, body))
	require.Equal(t, http.StatusCreated, first.status, first.body)
	require.NotEmpty(t, first.id)
	require.Empty(t, first.replayed, "the first answer is not a replay")
	events := len(h.dispatcher.queued)
	require.NotZero(t, events, "positive control: a create announces itself")

	second := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"key-1"}, body))
	require.Equal(t, http.StatusCreated, second.status, second.body)
	require.Equal(t, first.id, second.id, "the same ticket")
	require.Equal(t, "true", second.replayed)

	require.Equal(t, 1, ticketCount(t, h), "one ticket row")
	createdAuditActor(t, h, uuid.MustParse(first.id)) // exactly one created entry
	require.Len(t, h.dispatcher.queued, events, "a replay announced nothing")
	require.Equal(t, 1, h.keyRows(t, h.staffID))
	require.NotContains(t, second.body, `"warnings"`, "a replay carries no warnings")
}

func TestIdempotencyKey_ReplyTwiceMakesOneReply(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.dispatcher.record = true
	id := createTicketIDAsAdmin(t, h)
	body := bodyJSON(t, map[string]any{"body": "On it"})
	before := len(h.dispatcher.queued)

	first := answerOf(t, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, replyPath(id), []string{"reply-1"}, body))
	require.Equal(t, http.StatusCreated, first.status, first.body)
	require.NotEmpty(t, first.id)
	require.Empty(t, first.replayed)
	events := len(h.dispatcher.queued)
	require.Greater(t, events, before, "positive control: a reply announces itself")

	second := answerOf(t, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, replyPath(id), []string{"reply-1"}, body))
	require.Equal(t, http.StatusCreated, second.status, second.body)
	require.Equal(t, first.id, second.id)
	require.Equal(t, "true", second.replayed)
	require.Contains(t, second.body, "On it")

	require.Equal(t, 1, h.replyCount(t, id), "one reply row")
	require.Len(t, h.dispatcher.queued, events, "a replay announced nothing")
}

func TestIdempotencyKey_DifferentBodyIs422(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tid := createTicketIDAsAdmin(t, h)

	cases := []struct {
		name  string
		path  string
		first string
		other string
	}{
		{"create", idemCreatePath, h.newTicketBody(nil), h.newTicketBody(map[string]any{"subject": "Something else"})},
		{"reply", replyPath(tid), bodyJSON(t, map[string]any{"body": "one"}), bodyJSON(t, map[string]any{"body": "two"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := []string{"k-" + tc.name}
			require.Equal(t, http.StatusCreated, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, tc.path, key, tc.first).StatusCode)
			tickets, replies := ticketCount(t, h), h.replyCount(t, tid)

			res := h.keyed(t, h.asKey(h.adminKey), http.MethodPost, tc.path, key, tc.other)
			require.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)
			require.Empty(t, res.Header.Get(idemReplayed))
			code, msg := envelopeOf(t, res)
			require.Equal(t, "idempotency_key_reused", code)
			require.Equal(t, "this Idempotency-Key was already used for a different request", msg)
			require.Equal(t, tickets, ticketCount(t, h), "nothing was written")
			require.Equal(t, replies, h.replyCount(t, tid), "nothing was written")
		})
	}
}

// A reply's ticket is part of the request: the same key and body on another
// ticket is a different request.
func TestIdempotencyKey_ReplyKeyOnAnotherTicketIs422(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	a, b := createTicketIDAsAdmin(t, h), createTicketIDAsAdmin(t, h)
	body := bodyJSON(t, map[string]any{"body": "same words"})

	require.Equal(t, http.StatusCreated, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, replyPath(a), []string{"k"}, body).StatusCode)
	res := h.keyed(t, h.asKey(h.adminKey), http.MethodPost, replyPath(b), []string{"k"}, body)
	require.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)
	code, _ := envelopeOf(t, res)
	require.Equal(t, "idempotency_key_reused", code)
	require.Zero(t, h.replyCount(t, b))
}

// The request is the decoded body: member order and spacing are not part of it.
func TestIdempotencyKey_KeyOrderAndSpacingAreTheSameRequest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cat := h.catID.String()
	one := `{"subject":"Printer jammed","description":"again","category_id":"` + cat + `"}`
	two := "{ \"category_id\" : \"" + cat + "\",\n  \"description\":\"again\",   \"subject\" : \"Printer jammed\" }"

	first := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, one))
	require.Equal(t, http.StatusCreated, first.status, first.body)
	second := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, two))
	require.Equal(t, http.StatusCreated, second.status, second.body)
	require.Equal(t, first.id, second.id)
	require.Equal(t, "true", second.replayed)
}

// A key belongs to the account: another account's request with the same key
// makes its own ticket.
func TestIdempotencyKey_OtherAccountSameKeyMakesItsOwn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	body := h.newTicketBody(nil)

	staff := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"shared"}, body))
	admin := answerOf(t, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, idemCreatePath, []string{"shared"}, body))
	require.Equal(t, http.StatusCreated, staff.status, staff.body)
	require.Equal(t, http.StatusCreated, admin.status, admin.body)
	require.NotEqual(t, staff.id, admin.id)
	require.Empty(t, staff.replayed)
	require.Empty(t, admin.replayed)
	require.Equal(t, 2, ticketCount(t, h))
}

// A browser session and an API key of one account are one key space.
func TestIdempotencyKey_SessionAndAPIKeyOfOneAccountShareTheKey(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	body := h.newTicketBody(nil)

	viaKey := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"shared"}, body))
	viaSession := answerOf(t, h.keyed(t, asCookie(h.session(t, asStaff)), http.MethodPost, idemCreatePath, []string{"shared"}, body))
	require.Equal(t, http.StatusCreated, viaKey.status, viaKey.body)
	require.Equal(t, http.StatusCreated, viaSession.status, viaSession.body)
	require.Equal(t, viaKey.id, viaSession.id)
	require.Equal(t, "true", viaSession.replayed)
	require.Equal(t, 1, ticketCount(t, h))
}

// The form of a key is checked before the body is read, on both routes.
func TestIdempotencyKey_MalformedIs400BeforeTheBody(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tid := createTicketIDAsAdmin(t, h)

	keys := []struct {
		name string
		keys []string
	}{
		{"empty", []string{""}},
		{"129 characters", []string{strings.Repeat("k", 129)}},
		{"a space", []string{"two words"}},
		{"a non-ASCII letter", []string{"café"}},
		{"sent twice", []string{"a", "b"}},
		{"sent twice, the same", []string{"a", "a"}},
	}
	paths := map[string]string{"create": idemCreatePath, "reply": replyPath(tid)}
	before, replies := ticketCount(t, h), h.replyCount(t, tid)
	for pathName, path := range paths {
		for _, k := range keys {
			t.Run(pathName+"/"+k.name, func(t *testing.T) {
				// The body is not JSON: if it were read first, this would be bad_request.
				res := h.keyed(t, h.asKey(h.adminKey), http.MethodPost, path, k.keys, `{`)
				require.Equal(t, http.StatusBadRequest, res.StatusCode)
				code, msg := envelopeOf(t, res)
				require.Equal(t, "invalid_idempotency_key", code)
				require.Equal(t, "Idempotency-Key must be 1 to 128 visible ASCII characters", msg)
			})
		}
	}
	require.Equal(t, before, ticketCount(t, h))
	require.Equal(t, replies, h.replyCount(t, tid))

	// The longest key that is allowed is allowed.
	longest := answerOf(t, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, idemCreatePath,
		[]string{strings.Repeat("k", 128)}, h.newTicketBody(nil)))
	require.Equal(t, http.StatusCreated, longest.status, longest.body)
}

// A request that was refused made nothing, so it holds no key: the corrected
// request may use the same one.
func TestIdempotencyKey_ARefusedRequestStoresNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	bad := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"},
		h.newTicketBody(map[string]any{"subject": ""})))
	require.Equal(t, http.StatusBadRequest, bad.status, bad.body)
	require.Zero(t, h.keyRows(t, h.staffID))

	good := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, h.newTicketBody(nil)))
	require.Equal(t, http.StatusCreated, good.status, good.body)
	require.Empty(t, good.replayed, "a new ticket, not a replay")
	require.Equal(t, 1, h.keyRows(t, h.staffID))
}

// A replay spends no unit of the on-behalf budget (40 an hour per staff member):
// the lookup comes before it.
func TestIdempotencyKey_ReplaySpendsNoOnBehalfUnit(t *testing.T) {
	h, cleanup := newLimitHarness(t)
	defer cleanup()
	body := h.newTicketBody(map[string]any{"reporter_email": "walk-in-keyed@example.test", "guest_name": "Ada"})

	first := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, body)
	require.Equal(t, http.StatusCreated, first.StatusCode, readBody(t, first))
	for i := 0; i < onBehalfMailBudget+5; i++ {
		res := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, body)
		require.Equal(t, http.StatusCreated, res.StatusCode, "replay %d: %s", i, readBody(t, res))
		require.Equal(t, "true", res.Header.Get(idemReplayed))
	}
	// One unit is spent, by the first request: 39 more are allowed and then 429.
	for i := 0; i < onBehalfMailBudget-1; i++ {
		res := typedNew(t, h, "staff", i)
		require.Equal(t, http.StatusCreated, res.StatusCode, "typed #%d: %s", i, readBody(t, res))
		res.Body.Close()
	}
	require.Equal(t, http.StatusTooManyRequests, typedNew(t, h, "staff", onBehalfMailBudget).StatusCode)
}

// A replay spends no unit of a copy recipient's reply budget (20 an hour).
func TestIdempotencyKey_ReplaySpendsNoCopyReplyUnit(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestCCEnabled, true))
	tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{
		Subject: "Copied", Description: "x", DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		CategoryID: h.catID, Priority: ticket.PriorityMedium, ReporterUserID: &h.userID,
	})
	require.NoError(t, err)
	cc, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: "idem-cc@test.local", DisplayName: "Copy", Role: user.RoleUser, Password: "password"})
	require.NoError(t, err)
	_, err = h.ticketStore.InsertCC(ctx, ticketstore.CC{
		ID: uuid.New(), TicketID: tk.ID, Email: cc.Email, UserID: uuid.NullUUID{UUID: cc.ID, Valid: true},
		AddedBy: "requester", CanReply: true,
	})
	require.NoError(t, err)
	as := asCookie(h.sessionCookieFor(t, auth.SessionData{UserID: cc.ID, Role: user.RoleUser, MFAPassed: true}))
	path := replyPath(tk.ID.String())
	body := bodyJSON(t, map[string]any{"body": "from a copy"})

	first := h.keyed(t, as, http.MethodPost, path, []string{"k"}, body)
	require.Equal(t, http.StatusCreated, first.StatusCode, readBody(t, first))
	for i := 0; i < 25; i++ {
		res := h.keyed(t, as, http.MethodPost, path, []string{"k"}, body)
		require.Equal(t, http.StatusCreated, res.StatusCode, "replay %d: %s", i, readBody(t, res))
		require.Equal(t, "true", res.Header.Get(idemReplayed))
	}
	// One unit is spent: 19 more replies are allowed, then 429.
	for i := 0; i < 19; i++ {
		res := h.keyed(t, as, http.MethodPost, path, nil, bodyJSON(t, map[string]any{"body": fmt.Sprintf("more %d", i)}))
		require.Equal(t, http.StatusCreated, res.StatusCode, "reply %d: %s", i, readBody(t, res))
		res.Body.Close()
	}
	res := h.keyed(t, as, http.MethodPost, path, nil, bodyJSON(t, map[string]any{"body": "one too many"}))
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	res.Body.Close()
}

// The replay writes no outbox row (the harness's queue stands in for it) and no
// audit entry: nobody is mailed twice.
func TestIdempotencyKey_ReplayMailsNobody(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.dispatcher.record = true
	tid := createTicketIDAsAdmin(t, h)

	for _, tc := range []struct {
		name, path, body string
	}{
		{"create", idemCreatePath, h.newTicketBody(nil)},
		{"reply", replyPath(tid), bodyJSON(t, map[string]any{"body": "hello"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := h.keyed(t, h.asKey(h.adminKey), http.MethodPost, tc.path, []string{"mail-" + tc.name}, tc.body)
			require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
			events, audits := len(h.dispatcher.queued), h.auditRows(t)
			res = h.keyed(t, h.asKey(h.adminKey), http.MethodPost, tc.path, []string{"mail-" + tc.name}, tc.body)
			require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
			require.Equal(t, "true", res.Header.Get(idemReplayed))
			require.Len(t, h.dispatcher.queued, events)
			require.Equal(t, audits, h.auditRows(t), "a replay audited")
		})
	}
}

// A requester who filed a ticket and can no longer open it is not handed it back
// by a replay: 404, as a GET would answer.
func TestIdempotencyKey_ReplayOfATicketTheCallerCanNoLongerOpenIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	as := h.asKey(h.asRequester)
	body := h.newTicketBody(nil)

	first := answerOf(t, h.keyed(t, as, http.MethodPost, idemCreatePath, []string{"k"}, body))
	require.Equal(t, http.StatusCreated, first.status, first.body)
	_, err := h.tx.ExecContext(context.Background(), `UPDATE tickets SET reporter_user_id = $1 WHERE id = $2`, h.staffID, first.id)
	require.NoError(t, err)

	res := h.keyed(t, as, http.MethodPost, idemCreatePath, []string{"k"}, body)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
	require.Empty(t, res.Header.Get(idemReplayed))
	code, _ := envelopeOf(t, res)
	require.Equal(t, "not_found", code)
}

// The ticket is gone: the replay is 404 too, not a second ticket.
func TestIdempotencyKey_ReplayOfATicketThatIsGoneIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	body := h.newTicketBody(nil)
	first := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, body))
	require.Equal(t, http.StatusCreated, first.status, first.body)
	_, err := h.tx.ExecContext(context.Background(), `DELETE FROM tickets WHERE id = $1`, first.id)
	require.NoError(t, err)

	res := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, body)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
}

// unknownNothingSaved is a COMMIT that reports an unknown outcome and did not
// save anything: fn never ran.
type unknownNothingSaved struct {
	armed *atomic.Bool
	next  ticket.Atomic
}

func (u unknownNothingSaved) InTx(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	if u.armed.CompareAndSwap(true, false) {
		return fmt.Errorf("committing transaction: %w: %w", ticket.ErrCommitUnknown, context.DeadlineExceeded)
	}
	return u.next.InTx(ctx, fn)
}

// After 500 outcome_unknown the same request with the same key is safe, whether
// the change was saved (the retry replays it) or not (the retry makes it): the
// reason for the feature.
func TestIdempotencyKey_AfterOutcomeUnknownTheRetryIsSafe(t *testing.T) {
	cases := []struct {
		name      string
		saved     bool
		wantReply string // the replay header of the retry
	}{
		{"it was saved: the retry replays it", true, "true"},
		{"it was not saved: the retry makes it", false, ""},
	}
	for _, tc := range cases {
		for _, door := range []string{"create", "reply"} {
			t.Run(tc.name+"/"+door, func(t *testing.T) {
				armed := &atomic.Bool{}
				h, cleanup := newHarnessWrapped(t, func(next ticket.Atomic) ticket.Atomic {
					if tc.saved {
						return unknownCommitOnce{Atomic: next, armed: armed}
					}
					return unknownNothingSaved{armed: armed, next: next}
				})
				defer cleanup()
				path, body := idemCreatePath, h.newTicketBody(nil)
				if door == "reply" {
					tk, err := h.ticketSvc.Create(context.Background(), ticket.CreateInput{
						Subject: "x", Description: "x", DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
						CategoryID: h.catID, Priority: ticket.PriorityMedium, ReporterUserID: &h.userID,
					})
					require.NoError(t, err)
					path, body = replyPath(tk.ID.String()), bodyJSON(t, map[string]any{"body": "hello"})
				}
				count := func() int {
					if door == "create" {
						return ticketCount(t, h)
					}
					var n int
					require.NoError(t, h.tx.QueryRowContext(context.Background(), `SELECT count(*) FROM ticket_replies`).Scan(&n))
					return n
				}
				base := count()

				armed.Store(true)
				res := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, path, []string{"k"}, body)
				require.Equal(t, http.StatusInternalServerError, res.StatusCode)
				code, _ := envelopeOf(t, res)
				require.Equal(t, "outcome_unknown", code)

				retry := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, path, []string{"k"}, body)
				require.Equal(t, http.StatusCreated, retry.StatusCode, readBody(t, retry))
				require.Equal(t, tc.wantReply, retry.Header.Get(idemReplayed))
				require.Equal(t, base+1, count(), "saved once, whichever it was")
			})
		}
	}
}

// lazyRunner is the production transaction runner on the committed harness's
// pool, which exists only once the harness has been built.
type lazyRunner struct{ get func() ticket.Atomic }

func (l lazyRunner) InTx(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	return l.get().InTx(ctx, fn)
}

// Ten requests with one key, at once, on real connections: one ticket, and nine
// answers that are the replay of it. Postgres makes the second wait for the
// first's transaction; there is no 409.
func TestIdempotencyKey_ConcurrentDuplicatesMakeOneTicket(t *testing.T) {
	var h *harness
	h, cleanup := newHarnessMode(t, testutil.NewIsolatedDB, 0, "", nil, true, true, func(ticket.Atomic) ticket.Atomic {
		return lazyRunner{get: func() ticket.Atomic { return txrunner.New(h.sqlDB, []string{"webhook"}, nil) }}
	})
	defer cleanup()
	body := h.newTicketBody(nil)
	outboxRows := func() int {
		var n int
		require.NoError(t, h.sqlDB.QueryRow(`SELECT count(*) FROM notification_outbox`).Scan(&n))
		return n
	}
	// What one create announces, measured on a create of its own.
	probe := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, nil, body)
	require.Equal(t, http.StatusCreated, probe.StatusCode, readBody(t, probe))
	perCreate := outboxRows()
	require.NotZero(t, perCreate, "positive control: a create announces itself")

	const n = 10
	answers := make([]idemAnswer, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range answers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodPost, idemCreatePath, strings.NewReader(body))
			req.Header.Set("Authorization", "ApiKey "+h.apiKey)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "one-key")
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			res := rr.Result()
			defer res.Body.Close()
			answers[i] = idemAnswer{status: res.StatusCode, replayed: res.Header.Get(idemReplayed)}
			var out struct {
				ID string `json:"id"`
			}
			_ = json.NewDecoder(res.Body).Decode(&out)
			answers[i].id = out.ID
		}()
	}
	close(start)
	wg.Wait()

	replays := 0
	for i, a := range answers {
		require.Equal(t, http.StatusCreated, a.status, "request %d", i)
		require.Equal(t, answers[0].id, a.id, "request %d answered another ticket", i)
		if a.replayed == "true" {
			replays++
		}
	}
	require.Equal(t, n-1, replays, "exactly one request made the ticket")
	var tickets, keys int
	require.NoError(t, h.sqlDB.QueryRow(`SELECT count(*) FROM tickets`).Scan(&tickets))
	require.NoError(t, h.sqlDB.QueryRow(`SELECT count(*) FROM idempotency_keys`).Scan(&keys))
	require.Equal(t, 2, tickets, "the probe, and the one the ten made")
	require.Equal(t, 1, keys)
	require.Equal(t, 2*perCreate, outboxRows(), "the ten announced one create between them")
}

// The reply door's twin of the test above, on real connections: ten identical
// replies with one key at once make one reply, and nine answers that are its
// replay (the loser of the race waits for the winner's transaction, then
// replays; without the taken-key branch in the door it would answer 500). Then
// ten different replies with one key: one is made, the other nine are 422.
func TestIdempotencyKey_ConcurrentDuplicateRepliesMakeOneReply(t *testing.T) {
	var h *harness
	h, cleanup := newHarnessMode(t, testutil.NewIsolatedDB, 0, "", nil, true, true, func(ticket.Atomic) ticket.Atomic {
		return lazyRunner{get: func() ticket.Atomic { return txrunner.New(h.sqlDB, []string{"webhook"}, nil) }}
	})
	defer cleanup()
	tk := answerOf(t, h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, nil, h.newTicketBody(nil)))
	require.Equal(t, http.StatusCreated, tk.status, tk.body)

	// race sends the bodies at once, all with key, and returns the answers.
	race := func(key string, bodies []string) []idemAnswer {
		answers := make([]idemAnswer, len(bodies))
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range bodies {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				req := httptest.NewRequest(http.MethodPost, replyPath(tk.id), strings.NewReader(bodies[i]))
				req.Header.Set("Authorization", "ApiKey "+h.apiKey)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", key)
				rr := httptest.NewRecorder()
				h.srv.ServeHTTP(rr, req)
				res := rr.Result()
				defer res.Body.Close()
				answers[i] = idemAnswer{status: res.StatusCode, replayed: res.Header.Get(idemReplayed)}
				var out struct {
					ID string `json:"id"`
				}
				_ = json.NewDecoder(res.Body).Decode(&out)
				answers[i].id = out.ID
			}()
		}
		close(start)
		wg.Wait()
		return answers
	}
	replyRows := func() int {
		var n int
		require.NoError(t, h.sqlDB.QueryRow(`SELECT count(*) FROM ticket_replies WHERE ticket_id = $1`, tk.id).Scan(&n))
		return n
	}

	const n = 10
	same := make([]string, n)
	for i := range same {
		same[i] = `{"body":"the same reply"}`
	}
	replays := 0
	answers := race("same-body", same)
	for i, a := range answers {
		require.Equal(t, http.StatusCreated, a.status, "request %d", i)
		require.NotEmpty(t, a.id)
		require.Equal(t, answers[0].id, a.id, "request %d answered another reply", i)
		if a.replayed == "true" {
			replays++
		}
	}
	require.Equal(t, n-1, replays, "exactly one request made the reply")
	require.Equal(t, 1, replyRows())

	different := make([]string, n)
	for i := range different {
		different[i] = fmt.Sprintf(`{"body":"reply number %d"}`, i)
	}
	made, refused := 0, 0
	for i, a := range race("other-bodies", different) {
		switch a.status {
		case http.StatusCreated:
			made++
		case http.StatusUnprocessableEntity:
			refused++
		default:
			t.Errorf("request %d: %d, want 201 or 422", i, a.status)
		}
	}
	require.Equal(t, 1, made, "one body won the key")
	require.Equal(t, n-1, refused, "the others used it for another request")
	require.Equal(t, 2, replyRows(), "the first race's reply and the one the second made")
}

// On REST the copies-off refusal runs in the handler, before the door reads the
// key (as every refusal of the create door comes before anything is looked up).
// So a create that carried copy recipients, retried after the switch was turned
// off, is refused like any such request, and not replayed. The ticket it made
// is still there. MCP checks no switch ahead of the door, so its replay answers.
func TestIdempotencyKey_CreateReplayWithCopiesIsRefusedWhileCopiesAreOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	staff := asCookie(h.session(t, asStaff)) // copies are a browser session's to set
	_, err := h.userSvc.Create(context.Background(), user.CreateUserInput{Email: "idem-cc2@test.local", DisplayName: "Copy", Role: user.RoleUser, Password: "password"})
	require.NoError(t, err)
	body := h.newTicketBody(map[string]any{"cc": []string{"idem-cc2@test.local"}})

	first := answerOf(t, h.keyed(t, staff, http.MethodPost, idemCreatePath, []string{"cc-key"}, body))
	require.Equal(t, http.StatusCreated, first.status, first.body)

	setTicketCC(t, h, false)
	again := answerOf(t, h.keyed(t, staff, http.MethodPost, idemCreatePath, []string{"cc-key"}, body))
	require.Equal(t, http.StatusForbidden, again.status, again.body)
	require.Contains(t, again.body, "copy recipients are turned off")
	require.Empty(t, again.replayed)

	setTicketCC(t, h, true)
	back := answerOf(t, h.keyed(t, staff, http.MethodPost, idemCreatePath, []string{"cc-key"}, body))
	require.Equal(t, http.StatusCreated, back.status, back.body)
	require.Equal(t, first.id, back.id)
	require.Equal(t, "true", back.replayed, "with copies on again the same key replays")
}

// Only the two routes read the header: anywhere else it is an unknown header.
func TestIdempotencyKey_IgnoredOnOtherRoutes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enableGuests(t, h)
	tid := createTicketIDAsAdmin(t, h)

	patch := h.keyed(t, h.asKey(h.adminKey), http.MethodPatch, "/api/v1/tickets/"+tid, []string{"k"}, `{"priority":"high"}`)
	require.Equal(t, http.StatusOK, patch.StatusCode, readBody(t, patch))
	require.Empty(t, patch.Header.Get(idemReplayed))

	guest := map[string]any{
		"subject": "Printer", "description": "jammed", "category_id": h.catID.String(),
		"guest_email": "visitor@example.test", "guest_name": "Visitor",
	}
	for i := 0; i < 2; i++ {
		res := h.doUnauthWithHeaders(t, http.MethodPost, "/api/v1/guest/tickets", guest, map[string]string{"Idempotency-Key": "k"})
		require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
		require.Empty(t, res.Header.Get(idemReplayed), "the guest form takes no key")
	}
	// Even a malformed one is not looked at there.
	res := h.doUnauthWithHeaders(t, http.MethodPost, "/api/v1/guest/tickets", guest, map[string]string{"Idempotency-Key": ""})
	require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))

	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM idempotency_keys`).Scan(&n))
	require.Zero(t, n, "no route but the two wrote a key")
}

// Positive control: without the header nothing is written and nothing differs.
func TestIdempotencyKey_WithoutTheHeaderNothingChanges(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	body := h.newTicketBody(nil)
	tid := createTicketIDAsAdmin(t, h)

	for i := 0; i < 2; i++ {
		res := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, nil, body)
		require.Equal(t, http.StatusCreated, res.StatusCode)
		require.Empty(t, res.Header.Get(idemReplayed))
		res = h.keyed(t, h.asKey(h.apiKey), http.MethodPost, replyPath(tid), nil, bodyJSON(t, map[string]any{"body": "x"}))
		require.Equal(t, http.StatusCreated, res.StatusCode)
		require.Empty(t, res.Header.Get(idemReplayed))
	}
	require.Equal(t, 3, ticketCount(t, h), "two more tickets, and the one made first")
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM idempotency_keys`).Scan(&n))
	require.Zero(t, n)
}
