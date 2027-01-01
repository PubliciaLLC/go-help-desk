package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// unreadableSMTP is the real settings store with one read broken: the
// outgoing-mail state. Every other read and every write is the real store's.
type unreadableSMTP struct{ *adminstore.Store }

func (unreadableSMTP) ReadSMTP(context.Context) (admin.StoredSMTP, error) {
	return admin.StoredSMTP{}, errors.New("outgoing email settings could not be read (test)")
}

// smtpDev points the environment at a port nothing listens on, so a test send
// is refused at once and never reaches a network.
func smtpDev(c *config.Config) {
	c.SMTPHost, c.SMTPPort, c.SMTPFrom = "127.0.0.1", 1, "help@example.test"
}

func seedSavedSMTP(t *testing.T, h *harness) {
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetString(ctx, admin.KeySMTPHost, "127.0.0.1"))
	require.NoError(t, h.adminSvc.SetInt(ctx, admin.KeySMTPPort, 1))
	require.NoError(t, h.adminSvc.SetString(ctx, admin.KeySMTPFrom, "help@example.test"))
}

func seedSMTPSwitchOff(t *testing.T, h *harness) {
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySMTPEnabled, false))
}

// smtpState is one way the outgoing-mail settings can stand (PR 3a design, §6).
type smtpState struct {
	name   string
	mutate func(*config.Config)
	seed   func(*testing.T, *harness)
	fail   bool
}

var smtpStates = []smtpState{
	{name: "environment on", mutate: smtpDev},
	{name: "environment set, switch off", mutate: smtpDev, seed: seedSMTPSwitchOff},
	{name: "settings on", seed: seedSavedSMTP},
	{name: "read failing", mutate: smtpDev, fail: true},
}

// open builds the harness for one state: the environment, the stored rows, then
// the one broken read.
func (st smtpState) open(t *testing.T) (*harness, func()) {
	mutate := st.mutate
	if mutate == nil {
		mutate = func(*config.Config) {}
	}
	h, cleanup := newHarnessCfg(t, 0, "", mutate)
	if st.seed != nil {
		st.seed(t, h)
	}
	if st.fail {
		h.srv.SetAdminServiceForTest(admin.NewService(unreadableSMTP{h.adminStore}))
	}
	return h, cleanup
}

// callAnswer is what a caller says in one state: the status, and what the body
// says in words (an error code, a warning reason, or a value). An empty code
// is not checked.
type callAnswer struct {
	status int
	code   string
}

// smtpCaller is one converted caller. run performs the request and returns its
// status and what the callAnswer says; it may also check what was written.
type smtpCaller struct {
	name    string
	answers map[string]callAnswer // by smtpState name
	run     func(t *testing.T, h *harness, state string) (int, string)
}

// smtpBodyCode is the error code of an error body, or "" when there is none.
func smtpBodyCode(raw []byte) string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	return e.Error.Code
}

// smtpWarningReason says which warning a 2xx ticket or change callAnswer carries, by
// its reason. Empty when none is named.
func smtpWarningReason(raw []byte, reasons ...string) string {
	for _, r := range reasons {
		if strings.Contains(string(raw), `"`+r+`"`) {
			return r
		}
	}
	return ""
}

func smtpReadBody(t *testing.T, res *http.Response) []byte {
	t.Helper()
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return raw
}

// smtpCallers is every caller of "is email on" that PR 3a converts, except the
// startup line (cmd/server) and the copy-sender check (TestAddCC_SavedSenderIsRefused).
var smtpCallers = []smtpCaller{
	{
		// #456: turning guest copies on is refused while email is off; a failed read
		// answers 500 and writes nothing.
		name: "PATCH settings turns guest copies on (#456)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusNoContent},
			"environment set, switch off": {status: http.StatusBadRequest, code: "email_required"},
			"settings on":                 {status: http.StatusNoContent},
			"read failing":                {status: http.StatusInternalServerError},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			status, e := patchEmailSettings(t, h, map[string]any{admin.KeyGuestCCEnabled: true})
			on, _ := h.adminSvc.GetBool(context.Background(), admin.KeyGuestCCEnabled)
			if status != http.StatusNoContent {
				require.False(t, on, "a refused write was stored")
			}
			return status, e.Error.Code
		},
	},
	{
		// #858: a staff member files for a typed address. The guest switch is
		// read only while email is on, so with email off the ticket is filed and
		// warned (no_link_sent, the doors warning); with email on it needs guest
		// submission, which is off here.
		name: "file for a typed address (#858, no_link_sent)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusBadRequest, code: "guest_submission_required"},
			"environment set, switch off": {status: http.StatusCreated, code: "no_link_sent"},
			"settings on":                 {status: http.StatusBadRequest, code: "guest_submission_required"},
			"read failing":                {status: http.StatusInternalServerError},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "walk-in@example.test", "guest_name": "Ann"})
			raw := smtpReadBody(t, res)
			if res.StatusCode == http.StatusCreated {
				return res.StatusCode, smtpWarningReason(raw, "no_link_sent")
			}
			return res.StatusCode, smtpBodyCode(raw)
		},
	},
	{
		// #1124: the new requester is mailed only while email is on; a failed
		// read is 500 before the change is made.
		name: "change requester with notify (#1124)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusOK},
			"environment set, switch off": {status: http.StatusOK, code: "notify_not_sent"},
			"settings on":                 {status: http.StatusOK},
			"read failing":                {status: http.StatusInternalServerError},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			tk := newStaffTicket(t, h)
			target := changeAccount(t, h, "active")
			res := h.doAsAdminSession(t, http.MethodPut, requesterPath(tk.ID),
				map[string]any{"reporter_user_id": target.String(), "notify_new_requester": true})
			raw := smtpReadBody(t, res)
			got, err := h.ticketSvc.GetByID(context.Background(), tk.ID)
			require.NoError(t, err)
			if res.StatusCode != http.StatusOK {
				require.Equal(t, h.userID, *got.ReporterUserID, "a refused change was made")
				return res.StatusCode, smtpBodyCode(raw)
			}
			return res.StatusCode, smtpWarningReason(raw, "notify_not_sent")
		},
	},
	{
		// #1124: the change dialog offers "Notify" only when the public site says
		// email is on. A failed read says off, so the page still loads.
		name: "GET /site email_enabled (#1124)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusOK, code: "true"},
			"environment set, switch off": {status: http.StatusOK, code: "false"},
			"settings on":                 {status: http.StatusOK, code: "true"},
			"read failing":                {status: http.StatusOK, code: "false"},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			res := h.do(t, http.MethodGet, "/api/v1/site", nil)
			var site map[string]any
			decodeJSON(t, res, &site)
			return res.StatusCode, fmt.Sprint(site["email_enabled"])
		},
	},
	{
		// Forgot password: 503 while email is off, and a failed read is 503 too
		// (the documented exception: it keeps its 503).
		name: "POST forgot-password (#451)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusAccepted},
			"environment set, switch off": {status: http.StatusServiceUnavailable, code: "email_not_configured"},
			"settings on":                 {status: http.StatusAccepted},
			"read failing":                {status: http.StatusServiceUnavailable, code: "email_not_configured"},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/forgot-password", map[string]any{"email": "someone@example.test"})
			return res.StatusCode, smtpBodyCode(smtpReadBody(t, res))
		},
	},
	{
		// /auth/providers says whether "Forgot password" works: the same callAnswer
		// as the route above, and false when the read fails.
		name: "GET /auth/providers password_reset (#451)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusOK, code: "true"},
			"environment set, switch off": {status: http.StatusOK, code: "false"},
			"settings on":                 {status: http.StatusOK, code: "true"},
			"read failing":                {status: http.StatusOK, code: "false"},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			res := h.doUnauth(t, http.MethodGet, "/api/v1/auth/providers", nil)
			var p map[string]any
			decodeJSON(t, res, &p)
			return res.StatusCode, fmt.Sprint(p["password_reset"])
		},
	},
	{
		// Requeueing failed mail while off would settle each row as sent, so it
		// is refused; a failed read is 500, and the rows stay failed either way.
		name: "POST email/resend-failed (#872)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusOK},
			"environment set, switch off": {status: http.StatusServiceUnavailable, code: "email_not_configured"},
			"settings on":                 {status: http.StatusOK},
			"read failing":                {status: http.StatusInternalServerError},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			failedMail(t, h, []byte(`{"type":"test"}`))
			res := h.doAsAdminSession(t, http.MethodPost, resendFailedPath, nil)
			raw := smtpReadBody(t, res)
			if res.StatusCode != http.StatusOK {
				require.EqualValues(t, 1, failedMailCount(t, h), "a refused resend changed the failed rows")
			}
			return res.StatusCode, smtpBodyCode(raw)
		},
	},
	{
		// The template test sends through the configuration, with or without the
		// switch (it needs Configured(), not On()). The dial to a closed port is
		// refused: the relay's failure is 502 send_failed, for every state that
		// has a configuration. A failed read is 500.
		name: "POST email-templates/{name}/test (O8)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusBadGateway, code: "send_failed"},
			"environment set, switch off": {status: http.StatusBadGateway, code: "send_failed"},
			"settings on":                 {status: http.StatusBadGateway, code: "send_failed"},
			"read failing":                {status: http.StatusInternalServerError, code: "internal_error"},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/email-templates/ticket_created/test", map[string]any{})
			return res.StatusCode, smtpBodyCode(smtpReadBody(t, res))
		},
	},
	{
		// The security warnings email: enabled is On(), and a failed read is a
		// 500 for the whole route (the importer reads enabled false as safe).
		name: "GET security-warnings email.enabled (§3)",
		answers: map[string]callAnswer{
			"environment on":              {status: http.StatusOK, code: "true"},
			"environment set, switch off": {status: http.StatusOK, code: "false"},
			"settings on":                 {status: http.StatusOK, code: "true"},
			"read failing":                {status: http.StatusInternalServerError},
		},
		run: func(t *testing.T, h *harness, _ string) (int, string) {
			res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
			if res.StatusCode != http.StatusOK {
				return res.StatusCode, smtpBodyCode(smtpReadBody(t, res))
			}
			var w struct {
				Email struct {
					Enabled bool `json:"enabled"`
				} `json:"email"`
			}
			decodeJSON(t, res, &w)
			return res.StatusCode, fmt.Sprint(w.Email.Enabled)
		},
	},
}

// TestEmailOn_EveryCaller runs each converted caller in the four states: the
// environment on, the environment with the switch off, saved settings on, and
// a read that fails. A decision answers 500 when the read fails and writes
// nothing; a display shows off.
func TestEmailOn_EveryCaller(t *testing.T) {
	for _, c := range smtpCallers {
		t.Run(c.name, func(t *testing.T) {
			for _, st := range smtpStates {
				t.Run(st.name, func(t *testing.T) {
					want, ok := c.answers[st.name]
					require.True(t, ok, "no callAnswer recorded for state %q", st.name)
					h, cleanup := st.open(t)
					defer cleanup()
					status, code := c.run(t, h, st.name)
					require.Equal(t, want.status, status, "status")
					if want.code != "" {
						require.Equal(t, want.code, code, "code")
					}
				})
			}
		})
	}
}

// unsealedSMTP is the real store with the saved password reported as one that
// does not open (sealed under another SESSION_SECRET).
type unsealedSMTP struct{ *adminstore.Store }

func (u unsealedSMTP) ReadSMTP(ctx context.Context) (admin.StoredSMTP, error) {
	st, err := u.Store.ReadSMTP(ctx)
	st.PasswordUnreadable = true
	return st, err
}

// TestSecurityWarnings_EmailSourceAndSwitch is the email object of the security
// warnings in each way the settings can stand (PR 3a design §3, v2 §6).
func TestSecurityWarnings_EmailSourceAndSwitch(t *testing.T) {
	type email struct {
		Enabled            bool     `json:"enabled"`
		Source             string   `json:"source"`
		SwitchedOff        bool     `json:"switched_off"`
		PasswordUnreadable bool     `json:"password_unreadable"`
		StoredOverridden   bool     `json:"stored_overridden"`
		Missing            []string `json:"missing"`
	}
	cases := []struct {
		name   string
		mutate func(*config.Config)
		seed   func(*testing.T, *harness)
		fail   func(*harness)
		want   email
	}{
		{name: "environment on", mutate: smtpDev,
			want: email{Enabled: true, Source: "environment", Missing: []string{}}},
		{name: "environment set, switch off", mutate: smtpDev, seed: seedSMTPSwitchOff,
			want: email{Source: "environment", SwitchedOff: true, Missing: []string{}}},
		{name: "environment with saved settings", mutate: smtpDev, seed: seedSavedSMTP,
			want: email{Enabled: true, Source: "environment", StoredOverridden: true, Missing: []string{}}},
		{name: "settings on", seed: seedSavedSMTP,
			want: email{Enabled: true, Source: "settings", Missing: []string{}}},
		{name: "settings off", seed: func(t *testing.T, h *harness) { seedSavedSMTP(t, h); seedSMTPSwitchOff(t, h) },
			want: email{Source: "settings", SwitchedOff: true, Missing: []string{}}},
		{name: "settings with an unreadable password", seed: seedSavedSMTP,
			fail: func(h *harness) { h.srv.SetAdminServiceForTest(admin.NewService(unsealedSMTP{h.adminStore})) },
			want: email{Enabled: true, Source: "settings", PasswordUnreadable: true, Missing: []string{}}},
		{name: "nothing set up",
			want: email{Source: "none", Missing: []string{"SMTP_HOST", "SMTP_FROM"}}},
		{name: "half set: host only", mutate: func(c *config.Config) { c.SMTPHost, c.SMTPPort = "127.0.0.1", 1 },
			want: email{Source: "environment", Missing: []string{"SMTP_FROM"}}},
		{name: "half set: from only", mutate: func(c *config.Config) { c.SMTPFrom = "help@example.test" },
			want: email{Source: "environment", Missing: []string{"SMTP_HOST"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mutate := c.mutate
			if mutate == nil {
				mutate = func(*config.Config) {}
			}
			h, cleanup := newHarnessCfg(t, 0, "", mutate)
			defer cleanup()
			if c.seed != nil {
				c.seed(t, h)
			}
			if c.fail != nil {
				c.fail(h)
			}
			res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
			require.Equal(t, http.StatusOK, res.StatusCode)
			var w struct {
				Email email `json:"email"`
			}
			decodeJSON(t, res, &w)
			require.Equal(t, c.want, w.Email)
		})
	}
}

// TestAddCC_SavedSenderIsRefused: the help desk's own address may not be copied,
// and the address is the one in force, so a saved sender counts as much as the
// environment's. A failed read fails the add and adds nothing.
func TestAddCC_SavedSenderIsRefused(t *testing.T) {
	ctx := context.Background()
	t.Run("the saved sender is refused", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, 0, "", func(*config.Config) {})
		defer cleanup()
		seedSavedSMTP(t, h)
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
		tk := ticketFor(t, h, "Sender check", h.userID)
		res := ccRead(t, h.doAsAdminSession(t, http.MethodPost, ccsPathOf(tk.ID),
			map[string]any{"emails": []string{"help@example.test"}}))
		require.Equal(t, http.StatusBadRequest, res.status, string(res.raw))
		require.Contains(t, string(res.raw), "not an address that can be copied")
		listed := ccRead(t, h.doAsAdminSession(t, http.MethodGet, ccsPathOf(tk.ID), nil))
		require.Len(t, ccRowList(t, listed.v), 0, "the desk's own address was copied")
	})
	t.Run("a failed read adds nothing", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, 0, "", func(*config.Config) {})
		defer cleanup()
		seedSavedSMTP(t, h)
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
		h.srv.SetAdminServiceForTest(admin.NewService(unreadableSMTP{h.adminStore}))
		tk := ticketFor(t, h, "Sender check", h.userID)
		res := h.doAsAdminSession(t, http.MethodPost, ccsPathOf(tk.ID),
			map[string]any{"emails": []string{"someone@example.test"}})
		require.Equal(t, http.StatusInternalServerError, res.StatusCode)
		h.srv.SetAdminServiceForTest(h.adminSvc)
		listed := ccRead(t, h.doAsAdminSession(t, http.MethodGet, ccsPathOf(tk.ID), nil))
		require.Len(t, ccRowList(t, listed.v), 0, "a failed read still copied the address")
	})
}

// TestSetupCCSwitches_FollowEmailOn is the fresh-install row of the table: the
// copy switches start on only where mail can be sent, and a failed read is a
// 500 that sets up nothing.
func TestSetupCCSwitches_FollowEmailOn(t *testing.T) {
	for _, st := range smtpStates {
		t.Run(st.name, func(t *testing.T) {
			mutate := st.mutate
			if mutate == nil {
				mutate = func(*config.Config) {}
			}
			h, db, cleanup := newBareHarnessMode(t, true, mutate)
			defer cleanup()
			h.adminSvc = admin.NewService(adminstore.New(dbgen.New(db)))
			if st.seed != nil {
				st.seed(t, h)
			}
			if st.fail {
				h.srv.SetAdminServiceForTest(admin.NewService(unreadableSMTP{adminstore.New(dbgen.New(db))}))
			}
			res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", connectionsSetupBody())
			res.Body.Close()
			if st.fail {
				require.Equal(t, http.StatusInternalServerError, res.StatusCode)
				require.Empty(t, settingRow(t, db, admin.KeyTicketCCEnabled))
				return
			}
			require.Equal(t, http.StatusCreated, res.StatusCode)
			want := ""
			if st.name == "environment on" || st.name == "settings on" {
				want = "true"
			}
			require.Equal(t, want, settingRow(t, db, admin.KeyTicketCCEnabled))
			require.Equal(t, want, settingRow(t, db, admin.KeyGuestCCEnabled))
		})
	}
}

// TestEmailOn_ReadsEachTime: the answer is read at each ask, so a switch that
// changes while the server runs is seen by the next request (no cache). The
// public site's email_enabled asks emailOn.
func TestEmailOn_ReadsEachTime(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", smtpDev)
	defer cleanup()
	enabled := func() bool {
		res := h.do(t, http.MethodGet, "/api/v1/site", nil)
		var site map[string]any
		decodeJSON(t, res, &site)
		return site["email_enabled"] == true
	}
	require.True(t, enabled())
	seedSMTPSwitchOff(t, h)
	require.False(t, enabled(), "a switch turned off was not seen by the next read")
}

// TestCreateDoor_NoLinkSentWarning is the create door's row (doors.go): a
// ticket filed for an address with an account-less guest is warned no_link_sent
// while no link can be mailed.
func TestCreateDoor_NoLinkSentWarning(t *testing.T) {
	for _, st := range smtpStates {
		t.Run(st.name, func(t *testing.T) {
			h, cleanup := st.open(t)
			defer cleanup()
			enableGuests(t, h) // the door's own refusal: an account-less address needs guest submission with email on
			ctx := context.Background()
			v, err := h.srv.ViewerOf(ctx, actorOf(user.RoleStaff, h.staffID))
			require.NoError(t, err)
			guest := "guest@example.test"
			out, err := h.srv.CreateTicket(ctx, v, ticket.CreateRequest{
				Subject: "Guest question", Description: "x", DescriptionFormat: ticket.TextFormatPlain,
				CategoryID: h.catID, ReporterEmail: &guest, GuestName: "Gus",
			})
			if st.fail {
				// The on-behalf check that runs before the warning reads the same
				// state, so the door refuses first: nothing is filed.
				require.ErrorContains(t, err, "outgoing email settings could not be read")
				return
			}
			require.NoError(t, err)
			warned := false
			for _, w := range out.Warnings {
				warned = warned || w.Reason == "no_link_sent"
			}
			require.Equal(t, st.name == "environment set, switch off", warned)
		})
	}
}

// countingSMTP is the real store with its reads counted. From the failFrom-th
// read on (1-based; 0 never) each read fails.
type countingSMTP struct {
	*adminstore.Store
	calls    *int
	failFrom int
}

func (c countingSMTP) ReadSMTP(ctx context.Context) (admin.StoredSMTP, error) {
	*c.calls++
	if c.failFrom > 0 && *c.calls >= c.failFrom {
		return admin.StoredSMTP{}, errors.New("outgoing email settings could not be read (test)")
	}
	return c.Store.ReadSMTP(ctx)
}

// TestUpdateSettings_EmailReadOnlyForTurningOn: the #456 refusal reads the mail
// state only when a switch is set to true. Turning one off, or naming another
// key, never reads, so a failed read cannot block them.
func TestUpdateSettings_EmailReadOnlyForTurningOn(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		body   map[string]any
		status int
		reads  int
	}{
		{"turning guest submission off is not read", map[string]any{admin.KeyGuestSubmissionEnabled: false}, http.StatusNoContent, 0},
		{"turning signup off is not read", map[string]any{admin.KeySelfSignupEnabled: false}, http.StatusNoContent, 0},
		{"an unrelated key is not read", map[string]any{admin.KeyTicketPrefix: "HD"}, http.StatusNoContent, 0},
		{"turning guest submission on is read and fails closed", map[string]any{admin.KeyGuestSubmissionEnabled: true}, http.StatusInternalServerError, 1},
		{"turning signup on is read and fails closed", map[string]any{admin.KeySelfSignupEnabled: true}, http.StatusInternalServerError, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, cleanup := newHarnessCfg(t, 0, "", smtpDev)
			defer cleanup()
			calls := 0
			h.srv.SetAdminServiceForTest(admin.NewService(countingSMTP{Store: h.adminStore, calls: &calls, failFrom: 1}))
			status, e := patchEmailSettings(t, h, c.body)
			require.Equal(t, c.status, status, e.Error.Code)
			require.Equal(t, c.reads, calls, "reads of the mail state")
			if status == http.StatusInternalServerError {
				for key := range c.body {
					on, _ := h.adminSvc.GetBool(ctx, key)
					require.False(t, on, "a refused write was stored: %s", key)
				}
			}
		})
	}
}

// TestAddCC_SenderRefusedWithDisplayNameAndSwitchOff: the sender is the address
// in the configuration, whatever its display name, and whatever the switch says
// (the copy check reads the configuration, not the switch).
func TestAddCC_SenderRefusedWithDisplayNameAndSwitchOff(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		from string
		off  bool
	}{
		{"a display name in the sender is still refused", "Help Desk <help@example.test>", false},
		{"switch off, the own address is still refused", "help@example.test", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, cleanup := newHarnessCfg(t, 0, "", func(*config.Config) {})
			defer cleanup()
			seedSavedSMTP(t, h)
			require.NoError(t, h.adminSvc.SetString(ctx, admin.KeySMTPFrom, c.from))
			if c.off {
				seedSMTPSwitchOff(t, h)
			}
			require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
			tk := ticketFor(t, h, "Sender check", h.userID)
			res := ccRead(t, h.doAsAdminSession(t, http.MethodPost, ccsPathOf(tk.ID),
				map[string]any{"emails": []string{"help@example.test"}}))
			require.Equal(t, http.StatusBadRequest, res.status, string(res.raw))
			require.Contains(t, string(res.raw), "not an address that can be copied")
		})
	}
}

// TestDoor_FailedSecondReadStillWarnsNoLinkSent: the on-behalf check reads the
// mail state first and it succeeds; the door's own read (the warning) then
// fails. The ticket is still filed, and it is warned no_link_sent, never an error.
func TestDoor_FailedSecondReadStillWarnsNoLinkSent(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", smtpDev)
	defer cleanup()
	enableGuests(t, h)
	calls := 0
	h.srv.SetAdminServiceForTest(admin.NewService(countingSMTP{Store: h.adminStore, calls: &calls, failFrom: 2}))
	ctx := context.Background()
	v, err := h.srv.ViewerOf(ctx, actorOf(user.RoleStaff, h.staffID))
	require.NoError(t, err)
	guest := "guest@example.test"
	out, err := h.srv.CreateTicket(ctx, v, ticket.CreateRequest{
		Subject: "Guest question", Description: "x", DescriptionFormat: ticket.TextFormatPlain,
		CategoryID: h.catID, ReporterEmail: &guest, GuestName: "Gus",
	})
	require.NoError(t, err)
	require.GreaterOrEqual(t, calls, 2, "the door did not make its own read")
	warned := false
	for _, w := range out.Warnings {
		warned = warned || w.Reason == "no_link_sent"
	}
	require.True(t, warned, "a failed read must warn no_link_sent")
}
