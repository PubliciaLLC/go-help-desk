package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// CSV user import over HTTP (#876): preview and confirm.

const (
	importURL  = "/api/v1/admin/users/import"
	previewURL = "/api/v1/admin/users/import/preview"
)

type importAnswerRow struct {
	Line            int        `json:"line"`
	Email           string     `json:"email"`
	DisplayName     string     `json:"display_name"`
	Role            string     `json:"role"`
	Result          string     `json:"result"`
	ReasonCode      string     `json:"reason_code"`
	UserID          *uuid.UUID `json:"user_id"`
	ReplacesDeleted bool       `json:"replaces_deleted"`
}

type importAnswer struct {
	ImportID  string            `json:"import_id"`
	Header    bool              `json:"header"`
	Delimiter string            `json:"delimiter"`
	Rows      []importAnswerRow `json:"rows"`
	Counts    struct {
		Created int            `json:"created"`
		Exists  int            `json:"exists"`
		Error   int            `json:"error"`
		ByRole  map[string]int `json:"by_role"`
	} `json:"counts"`
	PasswordModes map[string]struct {
		Available bool   `json:"available"`
		Why       string `json:"why"`
	} `json:"password_modes"`
	EmailEnabled bool `json:"email_enabled"`
}

// sendCSV posts a file to the preview as the session.
func sendCSV(t *testing.T, s *session, query, contentType, file string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, previewURL+query, strings.NewReader(file))
	req.Header.Set("Content-Type", contentType)
	for _, c := range s.jar {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	s.h.srv.ServeHTTP(rr, req)
	return rr.Code, rr.Body.Bytes()
}

func previewImport(t *testing.T, s *session, file string) importAnswer {
	t.Helper()
	status, body := sendCSV(t, s, "", "text/csv", file)
	require.Equal(t, http.StatusOK, status, "body: %s", body)
	var out importAnswer
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

// importRows builds requester rows for the addresses, on lines from 2.
func importRows(addresses ...string) []map[string]any {
	rows := make([]map[string]any, len(addresses))
	for i, a := range addresses {
		rows[i] = map[string]any{"line": i + 2, "email": a, "display_name": "Imported Marker Name", "role": "user"}
	}
	return rows
}

func importBody(id uuid.UUID, mode string, notify bool, rows []map[string]any) map[string]any {
	return map[string]any{"import_id": id.String(), "password_mode": mode, "notify": notify, "rows": rows}
}

func confirmImport(t *testing.T, s *session, body map[string]any) importAnswer {
	t.Helper()
	res, raw := s.send(t, http.MethodPost, importURL, body)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", raw)
	var out importAnswer
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func userCount(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM users`).Scan(&n))
	return n
}

func welcomeEvents(t *testing.T, h *harness) []string {
	t.Helper()
	rows, err := h.tx.Query(`SELECT event::text FROM notification_outbox WHERE channel = 'welcome'`)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}

func withSSO(t *testing.T, h *harness) *fakeIdP {
	t.Helper()
	return samlIdPFor(t, h)
}

func TestUserImport_PreviewTheHESKFile(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	file, err := os.ReadFile("../domain/userimport/testdata/hesk_sample.csv")
	require.NoError(t, err)
	// One address is held by a live account, one by a deleted one.
	_, err = h.userSvc.Create(ctx, user.CreateUserInput{Email: "b.lee@example.com", DisplayName: "Held", Role: user.RoleUser})
	require.NoError(t, err)
	gone, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: "c.ng@example.com", DisplayName: "Gone", Role: user.RoleUser})
	require.NoError(t, err)
	require.NoError(t, h.userSvc.SoftDelete(ctx, gone.ID, nil))
	before := userCount(t, h)

	got := previewImport(t, adminSession(t, h), string(file))

	id, err := uuid.Parse(got.ImportID)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, id)
	require.True(t, got.Header)
	require.Equal(t, ",", got.Delimiter)
	require.Len(t, got.Rows, 3)
	require.Equal(t, "Arturo Carrera (MS1 Shipping)", got.Rows[0].DisplayName)
	require.Equal(t, "created", got.Rows[0].Result)
	require.Equal(t, "exists", got.Rows[1].Result)
	require.Equal(t, "created", got.Rows[2].Result)
	require.True(t, got.Rows[2].ReplacesDeleted)
	require.Equal(t, 2, got.Counts.Created)
	require.Equal(t, 1, got.Counts.Exists)
	require.Equal(t, 2, got.Counts.ByRole["user"])
	require.True(t, got.PasswordModes["generate"].Available)
	require.False(t, got.PasswordModes["none"].Available, "no single sign-on is set up")
	require.NotEmpty(t, got.PasswordModes["none"].Why)
	require.False(t, got.EmailEnabled)
	require.Equal(t, before, userCount(t, h), "a preview writes nothing")
	require.NotEqual(t, got.ImportID, previewImport(t, adminSession(t, h), string(file)).ImportID, "a new id each time")
}

func TestUserImport_PreviewRefusals(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := adminSession(t, h)
	const file = "email,display_name\na@example.com,A\n"

	cases := []struct {
		name, query, contentType, body string
		status                         int
		code                           string
	}{
		{"over 256 KiB", "", "text/csv", strings.Repeat("a", 256<<10+1), http.StatusRequestEntityTooLarge, "request_too_large"},
		{"json", "", "application/json", "{}", http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"no content type", "", "", file, http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"administrator as the default", "?default_role=admin", "text/csv", file, http.StatusBadRequest, "bad_request"},
		{"an unknown mode", "?password_mode=shared", "text/csv", file, http.StatusBadRequest, "bad_request"},
		{"not UTF-8", "", "text/csv", "email,display_name\n\xff\xfe,A\n", http.StatusBadRequest, "invalid_file"},
		{"over 1,000 rows", "", "text/csv", "email,display_name\n" + strings.Repeat("a@example.com,A\n", 1001), http.StatusBadRequest, "invalid_file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := sendCSV(t, s, tc.query, tc.contentType, tc.body)
			require.Equal(t, tc.status, status, "body: %s", body)
			require.Equal(t, tc.code, errorCodeOf(t, body))
		})
	}
	for _, ct := range []string{"text/plain; charset=utf-8", "application/vnd.ms-excel"} {
		status, body := sendCSV(t, s, "?default_role=staff", ct, file)
		require.Equal(t, http.StatusOK, status, "%s: %s", ct, body)
	}
}

func TestUserImport_Authorisation(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	resp := h.createCredential(t, "/api/v1/admin/oauth-clients", map[string]any{"name": "import probe", "scopes": []string{"tickets:write"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var client struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&client))
	resp.Body.Close()
	bearer := h.oauthToken(t, client.ClientID, client.ClientSecret)
	staff, _ := loginAs(t, h, "staff@test.local")
	stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
	body := importBody(uuid.New(), "generate", false, importRows("authz@test.local"))
	before := userCount(t, h)

	for _, url := range []string{previewURL, importURL} {
		res := h.doAsAdmin(t, http.MethodPost, url, body)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s with an API key: %s", url, readAll(t, res))
		res = h.sendAs(t, "", http.MethodPost, url, "application/json", `{}`)
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, "%s anonymous", url)
		res.Body.Close()

		req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		require.Equal(t, http.StatusForbidden, rr.Code, "%s with an OAuth client: %s", url, rr.Body.String())

		res, raw := staff.send(t, http.MethodPost, url, body)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s as staff: %s", url, raw)
		res, raw = stale.send(t, http.MethodPost, url, body)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s with a stale proof: %s", url, raw)
		require.Equal(t, "reauth_required", errorCodeOf(t, raw))
	}
	require.Equal(t, before, userCount(t, h))
}

func TestUserImport_ConfirmRefusals(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := adminSession(t, h)
	before := userCount(t, h)
	many := make([]string, 26)
	for i := range many {
		many[i] = fmt.Sprintf("many%d@test.local", i)
	}
	good := func() map[string]any {
		return importBody(uuid.New(), "generate", false, importRows("refused@test.local"))
	}
	with := func(k string, v any) map[string]any { b := good(); b[k] = v; return b }

	cases := []struct {
		name   string
		body   map[string]any
		status int
		code   string
	}{
		{"26 rows", with("rows", importRows(many...)), 400, "bad_request"},
		{"no rows", with("rows", []any{}), 400, "bad_request"},
		{"the nil import id", with("import_id", uuid.Nil.String()), 400, "bad_request"},
		{"not an import id", with("import_id", "x"), 400, "bad_request"},
		{"an unknown mode", with("password_mode", "shared"), 400, "bad_request"},
		{"an actor in the body", with("actor_id", h.staffID.String()), 400, "unknown_field"},
		{"domains in the body", with("allowed_domains", []string{}), 400, "unknown_field"},
		{"over 1 MiB", with("import_id", strings.Repeat("a", 1<<20)), 413, "request_too_large"},
		{"notify while email is off", with("notify", true), 409, "email_disabled"},
		{"none without single sign-on", with("password_mode", "none"), 409, "password_mode_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, body := s.send(t, http.MethodPost, importURL, tc.body)
			require.Equal(t, tc.status, res.StatusCode, "body: %s", body)
			require.Equal(t, tc.code, errorCodeOf(t, body))
		})
	}
	require.Equal(t, before, userCount(t, h), "a refused call writes nothing")
}

// Require SAML takes Generate away, and an OIDC provider alone does not make
// None available under it.
func TestUserImport_RequireSAMLModes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	s := adminSession(t, h)
	newOIDCHarnessOn(t, h)
	body := func(mode string) map[string]any {
		return importBody(uuid.New(), mode, false, importRows(mode+"-modes@test.local"))
	}
	got := previewImport(t, s, "email,display_name\nx@test.local,X\n")
	require.True(t, got.PasswordModes["none"].Available, "OIDC counts while SAML is not required")

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySAMLEnabled, true))
	got = previewImport(t, s, "email,display_name\nx@test.local,X\n")
	require.False(t, got.PasswordModes["generate"].Available)
	require.False(t, got.PasswordModes["none"].Available, "Require SAML with no SAML loaded: OIDC does not count")
	for _, mode := range []string{"generate", "none"} {
		res, raw := s.send(t, http.MethodPost, importURL, body(mode))
		require.Equal(t, http.StatusConflict, res.StatusCode, "%s: %s", mode, raw)
		require.Equal(t, "password_mode_unavailable", errorCodeOf(t, raw))
	}
}

// A setting that cannot be read refuses the call: never an empty domain list,
// never "available".
func TestUserImport_UnreadableSettingsRefuse(t *testing.T) {
	for _, key := range []string{admin.KeyAllowedEmailDomains, admin.KeySAMLEnabled} {
		t.Run(key, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			s := adminSession(t, h)
			before := userCount(t, h)
			failRead(t, h, key)
			status, body := sendCSV(t, s, "", "text/csv", "email,display_name\nf@test.local,F\n")
			require.Equal(t, http.StatusInternalServerError, status, "body: %s", body)
			res, raw := s.send(t, http.MethodPost, importURL, importBody(uuid.New(), "generate", false, importRows("f@test.local")))
			require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", raw)
			require.Equal(t, before, userCount(t, h))
		})
	}
}

func TestUserImport_TheServersDomainList(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyAllowedEmailDomains, []byte(`["test.local"]`)))
	s := adminSession(t, h)
	got := confirmImport(t, s, importBody(uuid.New(), "generate", false, importRows("in@test.local", "out@elsewhere.example")))
	require.Equal(t, "created", got.Rows[0].Result)
	require.Equal(t, "error", got.Rows[1].Result)
	require.Equal(t, "domain_not_allowed", got.Rows[1].ReasonCode)
}

func TestUserImport_ConfirmCreates(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	s := adminSession(t, h)

	live, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: "live@test.local", DisplayName: "Live", Role: user.RoleStaff, Password: "password"})
	require.NoError(t, err)
	off, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: "off@test.local", DisplayName: "Off", Role: user.RoleUser})
	require.NoError(t, err)
	require.NoError(t, h.userSvc.Disable(ctx, off.ID, nil))
	gone, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: "gone@test.local", DisplayName: "Gone", Role: user.RoleUser})
	require.NoError(t, err)
	require.NoError(t, h.userSvc.SoftDelete(ctx, gone.ID, nil))
	liveBefore, err := h.userSvc.GetByIDAdmin(ctx, live.ID)
	require.NoError(t, err)

	rows := importRows("new@test.local", "LIVE@test.local", "off@test.local", "gone@test.local")
	rows[0]["role"] = "staff"
	importID := uuid.New()
	got := confirmImport(t, s, importBody(importID, "generate", false, rows))

	require.Equal(t, []string{"created", "exists", "exists", "created"},
		[]string{got.Rows[0].Result, got.Rows[1].Result, got.Rows[2].Result, got.Rows[3].Result})
	require.True(t, got.Rows[3].ReplacesDeleted)
	require.Equal(t, 2, got.Counts.Created)
	require.Equal(t, 2, got.Counts.Exists)
	require.Equal(t, 1, got.Counts.ByRole["staff"])

	created, err := h.userSvc.GetByIDAdmin(ctx, *got.Rows[0].UserID)
	require.NoError(t, err)
	require.Equal(t, user.RoleStaff, created.Role)
	require.Empty(t, created.PasswordHash)
	require.True(t, created.FirstPasswordAllowed)
	require.False(t, created.MustChangePassword)
	after, err := h.userSvc.GetByIDAdmin(ctx, live.ID)
	require.NoError(t, err)
	require.Equal(t, liveBefore, after, "an existing account is not touched")
	require.NotEmpty(t, auditActionsOf(h.entriesFor(t, "user", gone.ID), "email_released"))

	entries := h.entriesFor(t, "user_import", importID)
	require.Len(t, entries, 1)
	require.Equal(t, h.adminID, *entries[0].ActorID, "the session's administrator")
	require.Equal(t, importID.String(), entries[0].After["import_id"])
	for _, id := range []uuid.UUID{importID, *got.Rows[0].UserID, *got.Rows[3].UserID} {
		stored := h.rawAudit(t, id)
		require.NotContains(t, stored, "@", "no address in the trail")
		require.NotContains(t, stored, "Imported Marker Name")
	}
	require.Empty(t, welcomeEvents(t, h), "notify off queues nothing")

	again := confirmImport(t, s, importBody(importID, "generate", false, rows))
	require.Equal(t, 4, again.Counts.Exists, "sending the chunk again creates nothing")
}

func TestUserImport_Notify(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	s := adminSession(t, h)
	rows := importRows("one@test.local", "two@test.local", "admin@test.local")
	confirmImport(t, s, importBody(uuid.New(), "generate", true, rows))
	events := welcomeEvents(t, h)
	require.Len(t, events, 2, "one per created account")
	for _, e := range events {
		require.NotContains(t, e, "@")
	}
	confirmImport(t, s, importBody(uuid.New(), "generate", true, rows))
	require.Len(t, welcomeEvents(t, h), 2, "nobody is mailed twice")
}

// A Generate account gets a reset link from Forgot password; a None account,
// which has no password, gets none.
func TestUserImport_ForgotPasswordByMode(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	withSSO(t, h)
	s := adminSession(t, h)
	confirmImport(t, s, importBody(uuid.New(), "generate", false, importRows("gen@test.local")))
	got := confirmImport(t, s, importBody(uuid.New(), "none", false, importRows("sso@test.local")))
	none, err := h.userSvc.GetByIDAdmin(context.Background(), *got.Rows[0].UserID)
	require.NoError(t, err)
	require.Empty(t, none.PasswordHash)

	status, body := forgot(t, h, "sso@test.local")
	require.Equal(t, http.StatusAccepted, status, body)
	require.Empty(t, h.resetMail.sent)
	status, body = forgot(t, h, "gen@test.local")
	require.Equal(t, http.StatusAccepted, status, body)
	require.Equal(t, "gen@test.local", h.resetMail.latest(t).to)
}

// A None account is linked at its first SAML sign-in.
func TestUserImport_NoneModeAccountIsLinkedAtFirstSignIn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := withSSO(t, h)
	got := confirmImport(t, adminSession(t, h), importBody(uuid.New(), "none", false, importRows("link@test.local")))
	res := samlComplete(t, h, idp, "link@test.local", nil)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/", res.Header.Get("Location"))
	require.Equal(t, *got.Rows[0].UserID, sessionFrom(t, h, appCookies(res)).UserID)
}

// A chunk that spends its time budget is 200 with the rows that ran.
func TestUserImport_TimeBudgetAnswersThePartialRows(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := adminSession(t, h)
	calls, start := 0, time.Now()
	// The first two readings are the start and the first row's check.
	h.srv.SetImportClockForTest(func() time.Time {
		if calls++; calls > 2 {
			return start.Add(time.Hour)
		}
		return start
	})
	got := confirmImport(t, s, importBody(uuid.New(), "generate", false, importRows("first@test.local", "second@test.local")))
	require.Len(t, got.Rows, 1)
	require.Equal(t, "created", got.Rows[0].Result)
	require.Equal(t, 1, got.Counts.Created)
}

// One generate chunk at a time, server-wide; a chunk that hashes nothing does
// not wait.
func TestUserImport_GenerateChunksTakeTurns(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	withSSO(t, h)
	s := adminSession(t, h)
	release, err := h.srv.HoldImportTurnForTest(10 * time.Millisecond)
	require.NoError(t, err)
	body := importBody(uuid.New(), "generate", false, importRows("turn@test.local"))

	res, raw := s.send(t, http.MethodPost, importURL, body)
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "body: %s", raw)
	require.NotEmpty(t, res.Header.Get("Retry-After"))
	confirmImport(t, s, importBody(uuid.New(), "none", false, importRows("noturn@test.local")))

	release()
	require.Equal(t, 1, confirmImport(t, s, body).Counts.Created)
}

// Two confirms of the same rows at once create each address exactly once.
func TestUserImport_ConcurrentConfirmsCreateEachAddressOnce(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	withSSO(t, h)
	sessions := []*session{adminSession(t, h), adminSession(t, h)}
	rows := importRows("race1@test.local", "race2@test.local", "race3@test.local")
	// None mode takes no turn, so the two really do overlap.
	type answer struct {
		status int
		body   []byte
	}
	answers := make([]answer, len(sessions))
	var wg sync.WaitGroup
	for i, s := range sessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			raw, err := json.Marshal(importBody(uuid.New(), "none", false, rows))
			if err != nil {
				return
			}
			req := httptest.NewRequest(http.MethodPost, importURL, strings.NewReader(string(raw)))
			req.Header.Set("Content-Type", "application/json")
			for _, c := range s.jar {
				req.AddCookie(c)
			}
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			answers[i] = answer{rr.Code, rr.Body.Bytes()}
		}()
	}
	wg.Wait()
	created, exists := 0, 0
	for _, a := range answers {
		require.Equal(t, http.StatusOK, a.status, "body: %s", a.body)
		var out importAnswer
		require.NoError(t, json.Unmarshal(a.body, &out))
		created += out.Counts.Created
		exists += out.Counts.Exists
	}
	require.Equal(t, 3, created)
	require.Equal(t, 3, exists)
}

// The whole way in for an imported account: no password until the person asks
// for a link, chooses one and signs in with it (#876).
func TestUserImport_ChooseAFirstPasswordThroughForgotPassword(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	s := adminSession(t, h)
	const email, password = "first@test.local", "a-brand-new-password"
	got := confirmImport(t, s, importBody(uuid.New(), "generate", false, importRows(email)))
	id := *got.Rows[0].UserID
	require.Equal(t, "local", h.entriesFor(t, "user", id)[0].After["auth"])

	detail := func() (hasPassword, pending bool) {
		res, raw := s.send(t, http.MethodGet, "/api/v1/admin/users/"+id.String(), nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", raw)
		var d struct {
			HasPassword          bool `json:"has_password"`
			FirstPasswordPending bool `json:"first_password_pending"`
		}
		require.NoError(t, json.Unmarshal(raw, &d))
		return d.HasPassword, d.FirstPasswordPending
	}
	has, pending := detail()
	require.False(t, has)
	require.True(t, pending)

	// Signing in before then is an ordinary wrong password, to the byte.
	res, body := passwordSignIn(t, h, email, password)
	wrong, wrongBody := passwordSignIn(t, h, "nobody@test.local", password)
	require.Equal(t, wrong.StatusCode, res.StatusCode)
	require.Equal(t, wrongBody, body)

	status, answer := forgot(t, h, email)
	require.Equal(t, http.StatusAccepted, status, answer)
	mail := h.resetMail.latest(t)
	require.Equal(t, email, mail.to)
	reset, resetBody := resetPassword(t, h, mail.token, password)
	require.Equal(t, http.StatusNoContent, reset.StatusCode, resetBody)

	in, inBody := passwordSignIn(t, h, email, password)
	require.Equal(t, http.StatusOK, in.StatusCode, inBody)
	has, pending = detail()
	require.True(t, has)
	require.False(t, pending)
}
