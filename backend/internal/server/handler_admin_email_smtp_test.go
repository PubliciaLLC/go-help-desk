package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The outgoing-mail server and its switch (#872, PR 3b): the five routes, the
// test send, and the audit entries they write.

const (
	smtpPath        = "/api/v1/admin/email/smtp"
	smtpSendingPath = "/api/v1/admin/email/sending"
	smtpTestPath    = "/api/v1/admin/email/smtp/test"
)

// smtpTestLimit is the test sends an administrator may make in the window: the
// server's smtpTestsPerWindow, which this package cannot see.
const smtpTestLimit = 5

// smtpSettingEntity is the audit entity of the outgoing-mail settings.
var smtpSettingEntity = uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:smtp"))

// joiningSMTP is the outgoing-mail store of the ordinary harness. The three writes
// of adminstore run their own transaction, which the harness does not have (it is
// one rolled-back transaction, and PR 1 refuses a write without one). These three
// run on the harness's queries with the same decisions: PlanSMTPSave on the rows
// read, the same rows written, the same audit entry. The committed harness runs
// the real store.
type joiningSMTP struct {
	*adminstore.Store
	q *dbgen.Queries
}

func (j joiningSMTP) put(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return j.Set(ctx, key, b)
}

func (j joiningSMTP) SaveSMTP(ctx context.Context, in admin.SMTPSettings, password *admin.SMTPSecret, build admin.SaveAudit) error {
	cur, err := j.ReadSMTP(ctx)
	if err != nil {
		return err
	}
	w, err := admin.PlanSMTPSave(cur, in, password)
	if err != nil {
		return err
	}
	for key, v := range map[string]any{
		admin.KeySMTPHost: w.Settings.Host, admin.KeySMTPPort: w.Settings.Port, admin.KeySMTPUser: w.Settings.User,
		admin.KeySMTPFrom: w.Settings.From, admin.KeySMTPSecurity: string(w.Settings.Security),
	} {
		if err := j.put(ctx, key, v); err != nil {
			return err
		}
	}
	if w.Password != nil {
		if err := j.put(ctx, admin.KeySMTPPassword, w.Password.Reveal()); err != nil {
			return err
		}
	}
	return auditstore.New(j.q).Create(ctx, build(cur, w))
}

func (j joiningSMTP) ClearSMTP(ctx context.Context, build admin.StateAudit) error {
	cur, err := j.ReadSMTP(ctx)
	if err != nil {
		return err
	}
	keys := []string{admin.KeySMTPHost, admin.KeySMTPPort, admin.KeySMTPUser, admin.KeySMTPFrom, admin.KeySMTPSecurity, admin.KeySMTPPassword}
	if _, err := j.q.DeleteSettingsByKeys(ctx, keys); err != nil {
		return err
	}
	return auditstore.New(j.q).Create(ctx, build(cur))
}

func (j joiningSMTP) SetSMTPEnabled(ctx context.Context, on bool, build admin.StateAudit) error {
	cur, err := j.ReadSMTP(ctx)
	if err != nil {
		return err
	}
	if err := j.put(ctx, admin.KeySMTPEnabled, on); err != nil {
		return err
	}
	return auditstore.New(j.q).Create(ctx, build(cur))
}

// newCommittedEnvHarness is the committed harness with the environment set by mutate.
func newCommittedEnvHarness(t *testing.T, mutate func(*config.Config)) (*harness, func()) {
	t.Helper()
	return newHarnessMode(t, testutil.NewIsolatedDB, 0, "", mutate, true, true, nil)
}

// newEnvHarness is the ordinary harness with the environment set by mutate.
func newEnvHarness(t *testing.T, mutate func(*config.Config)) (*harness, func()) {
	t.Helper()
	return newHarnessMode(t, testutil.NewDB, 0, "", mutate, true, false, nil)
}

// smtpEnvAt points the environment at a server the tests start, or at a port
// nothing listens on.
func smtpEnvAt(port int) func(*config.Config) {
	return func(c *config.Config) {
		c.SMTPHost, c.SMTPPort, c.SMTPFrom = "127.0.0.1", port, "help@example.test"
	}
}

// startSMTPFake is a plain SMTP server on a loopback port: no STARTTLS, no AUTH,
// every message accepted. It counts the messages it accepts.
func startSMTPFake(t *testing.T) (port int, delivered *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	delivered = &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				r := bufio.NewReader(c)
				say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
				say("220 fake")
				inData := false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if inData {
						if line == ".\r\n" {
							inData = false
							delivered.Add(1)
							say("250 queued")
						}
						continue
					}
					switch strings.ToUpper(strings.Fields(line + " x")[0]) {
					case "EHLO", "HELO":
						say("250 fake")
					case "DATA":
						say("354 go")
						inData = true
					case "QUIT":
						say("221 bye")
						return
					default:
						say("250 ok")
					}
				}
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, delivered
}

// closedPort is a loopback port nothing listens on: a send is refused at once.
const closedPort = 1

// smtpAnswer is the read model of GET /admin/email/smtp, as the tests read it.
type smtpAnswer struct {
	Source     string `json:"source"`
	Enabled    bool   `json:"enabled"`
	On         bool   `json:"on"`
	Configured bool   `json:"configured"`
	Config     struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		From     string `json:"from"`
		Security string `json:"security"`
	} `json:"config"`
	PasswordSet        bool `json:"password_set"`
	PasswordUnreadable bool `json:"password_unreadable"`
	Environment        struct {
		Claims  bool     `json:"claims"`
		Missing []string `json:"missing"`
		Ignored []string `json:"ignored"`
	} `json:"environment"`
	Stored struct {
		Host        *string `json:"host"`
		PasswordSet bool    `json:"password_set"`
	} `json:"stored"`
	StoredOverridden bool `json:"stored_overridden"`
}

// smtpTestReply is the answer of POST /admin/email/smtp/test.
type smtpTestReply struct {
	OK            bool   `json:"ok"`
	Stage         string `json:"stage"`
	TLS           string `json:"tls"`
	Authenticated bool   `json:"authenticated"`
	Code          *int   `json:"code"`
	Message       string `json:"message"`
}

// smtpBodyOK is a server the screen can save: a name and a sender, no credentials.
var smtpBodyOK = map[string]any{"host": "mail.example.test", "port": 587, "user": "", "from": "help@example.test", "security": "auto"}

func smtpGet(t *testing.T, h *harness) (smtpAnswer, []byte) {
	t.Helper()
	res := h.doAsAdminSession(t, http.MethodGet, smtpPath, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var a smtpAnswer
	require.NoError(t, json.Unmarshal(b, &a))
	return a, b
}

// smtpSeed writes the stored server straight to the rows, as an earlier save did.
// It writes no audit entry.
func smtpSeed(t *testing.T, h *harness, host string, port int, from string, password *string, enabled *bool) {
	t.Helper()
	ctx := context.Background()
	put := func(key string, v any) {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, h.adminStore.Set(ctx, key, b))
	}
	put(admin.KeySMTPHost, host)
	put(admin.KeySMTPPort, port)
	put(admin.KeySMTPUser, "")
	put(admin.KeySMTPFrom, from)
	put(admin.KeySMTPSecurity, "auto")
	if password != nil {
		put(admin.KeySMTPPassword, *password)
	}
	if enabled != nil {
		put(admin.KeySMTPEnabled, *enabled)
	}
}

func smtpSwitch(t *testing.T, h *harness, on bool) {
	t.Helper()
	res := h.doAsAdminSession(t, http.MethodPut, smtpSendingPath, map[string]any{"enabled": on})
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
}

// smtpSettingAudit is the audit entries of the outgoing-mail settings, newest first.
func smtpSettingAudit(t *testing.T, h *harness) []smtpAuditRow {
	t.Helper()
	entries, err := h.auditStore.ListByEntity(context.Background(), "setting", smtpSettingEntity, 100, 0)
	require.NoError(t, err)
	out := make([]smtpAuditRow, 0, len(entries))
	for _, e := range entries {
		out = append(out, smtpAuditRow{Action: e.Action, Before: e.Before, After: e.After, ActorID: e.ActorID})
	}
	return out
}

// smtpAuditRow is the part of an audit entry these tests read.
type smtpAuditRow struct {
	Action  string
	Before  map[string]any
	After   map[string]any
	ActorID *uuid.UUID
}

func actionsOfSMTP(entries []smtpAuditRow, action string) []smtpAuditRow {
	var out []smtpAuditRow
	for _, e := range entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// TestSMTPRoutes_SessionAndFreshProof pins the five routes: a session and an
// administrator only, and a fresh proof on the writes. The read asks for none.
func TestSMTPRoutes_SessionAndFreshProof(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	key := h.fullAdminKey(t) // every scope there is: the refusal is the route's rule, not a missing scope
	stale := h.staleAdmin(t)
	staff := h.session(t, asStaff)

	routes := []struct {
		method, path string
		body         any
		write        bool
	}{
		{http.MethodGet, smtpPath, nil, false},
		{http.MethodPut, smtpPath, smtpBodyOK, true},
		{http.MethodDelete, smtpPath, nil, true},
		{http.MethodPut, smtpSendingPath, map[string]any{"enabled": true}, true},
		{http.MethodPost, smtpTestPath, map[string]any{"to": "someone@example.test"}, true},
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			res := keyDo(t, h, key, rt.method, rt.path, rt.body)
			b := readAll(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
			require.Equal(t, "session_required", errorCodeOf(t, b))

			res = h.doSession(t, staff, rt.method, rt.path, rt.body)
			require.Equal(t, http.StatusForbidden, res.StatusCode, "a staff member is refused: %s", readAll(t, res))

			res, b2 := stale.send(t, rt.method, rt.path, rt.body)
			if rt.write {
				require.Equal(t, http.StatusForbidden, res.StatusCode, string(b2))
				require.Equal(t, "reauth_required", errorCodeOf(t, b2))
			} else {
				require.Equal(t, http.StatusOK, res.StatusCode, "the read asks for no fresh proof: %s", b2)
			}
		})
	}
}

// TestGetSMTP_States is the read model in each way the server can stand.
func TestGetSMTP_States(t *testing.T) {
	const pw = "MARKER-ENV-PASSWORD"
	storedPW := "stored-pw"
	off := false
	cases := []struct {
		name   string
		mutate func(*config.Config)
		seed   func(*testing.T, *harness)
		check  func(*testing.T, smtpAnswer)
	}{
		{name: "none, switch on", check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "none", a.Source)
			require.True(t, a.Enabled)
			require.False(t, a.On)
			require.False(t, a.Configured)
			require.Equal(t, 587, a.Config.Port)
			require.Equal(t, "auto", a.Config.Security)
			require.Nil(t, a.Stored.Host)
		}},
		{name: "none, switch off", seed: func(t *testing.T, h *harness) { smtpSeed(t, h, "", 0, "", nil, &off) }, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "none", a.Source)
			require.False(t, a.Enabled)
			require.False(t, a.On)
		}},
		{name: "settings, switch on", seed: func(t *testing.T, h *harness) {
			smtpSeed(t, h, "mail.example.test", 587, "help@example.test", &storedPW, nil)
		}, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "settings", a.Source)
			require.True(t, a.On)
			require.True(t, a.Configured)
			require.Equal(t, "mail.example.test", a.Config.Host)
			require.True(t, a.PasswordSet)
			require.False(t, a.PasswordUnreadable)
			require.NotNil(t, a.Stored.Host)
			require.False(t, a.StoredOverridden)
		}},
		{name: "settings, switch off", seed: func(t *testing.T, h *harness) {
			smtpSeed(t, h, "mail.example.test", 587, "help@example.test", nil, &off)
		}, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "settings", a.Source)
			require.False(t, a.Enabled)
			require.False(t, a.On)
			require.True(t, a.Configured)
		}},
		{name: "environment, switch on", mutate: smtpEnvAt(closedPort), check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "environment", a.Source)
			require.True(t, a.On)
			require.True(t, a.Environment.Claims)
			require.Nil(t, a.Stored.Host)
			require.Empty(t, a.Environment.Missing)
		}},
		{name: "environment, switch off", mutate: smtpEnvAt(closedPort), seed: func(t *testing.T, h *harness) {
			smtpSeed(t, h, "", 0, "", nil, &off)
		}, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "environment", a.Source)
			require.False(t, a.On)
			require.True(t, a.Environment.Claims)
		}},
		{name: "environment with saved settings, switch on", mutate: smtpEnvAt(closedPort), seed: func(t *testing.T, h *harness) {
			smtpSeed(t, h, "saved.example.test", 587, "saved@example.test", &storedPW, nil)
		}, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "environment", a.Source)
			require.True(t, a.StoredOverridden)
			require.NotNil(t, a.Stored.Host)
			require.Equal(t, "saved.example.test", *a.Stored.Host)
			require.True(t, a.Stored.PasswordSet)
			require.Equal(t, "127.0.0.1", a.Config.Host, "the environment's values, never the saved ones")
		}},
		{name: "environment with saved settings, switch off", mutate: smtpEnvAt(closedPort), seed: func(t *testing.T, h *harness) {
			smtpSeed(t, h, "saved.example.test", 587, "saved@example.test", nil, &off)
		}, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "environment", a.Source)
			require.True(t, a.StoredOverridden)
			require.False(t, a.On)
		}},
		{name: "environment with the host only", mutate: func(c *config.Config) { c.SMTPHost = "127.0.0.1" }, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "environment", a.Source)
			require.True(t, a.Environment.Claims)
			require.False(t, a.Configured)
			require.False(t, a.On)
			require.Equal(t, []string{"SMTP_FROM"}, a.Environment.Missing)
		}},
		{name: "environment with the sender only", mutate: func(c *config.Config) { c.SMTPFrom = "help@example.test" }, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "environment", a.Source)
			require.False(t, a.On)
			require.Equal(t, []string{"SMTP_HOST"}, a.Environment.Missing)
		}},
		{name: "user and password without a server are ignored", mutate: func(c *config.Config) {
			c.SMTPUser, c.SMTPPassword = "u", pw
		}, check: func(t *testing.T, a smtpAnswer) {
			require.Equal(t, "none", a.Source)
			require.False(t, a.Environment.Claims)
			require.Equal(t, []string{"SMTP_USER", "SMTP_PASSWORD"}, a.Environment.Ignored)
			require.Equal(t, []string{}, a.Environment.Missing, "an array, never null")
		}},
		{name: "environment password is reported only as set", mutate: func(c *config.Config) {
			smtpEnvAt(closedPort)(c)
			c.SMTPPassword = pw
		}, check: func(t *testing.T, a smtpAnswer) {
			require.True(t, a.PasswordSet)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newEnvHarness(t, tc.mutate)
			defer cleanup()
			if tc.seed != nil {
				tc.seed(t, h)
			}
			a, raw := smtpGet(t, h)
			tc.check(t, a)
			require.NotContains(t, string(raw), pw, "the environment password is never returned")
			require.NotContains(t, string(raw), storedPW, "the saved password is never returned")
		})
	}

	t.Run("an unreadable saved password is reported, not returned", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		smtpSeed(t, h, "mail.example.test", 587, "help@example.test", &storedPW, nil)
		h.srv.SetAdminServiceForTest(admin.NewService(unsealedSMTP{h.adminStore}))
		a, raw := smtpGet(t, h)
		require.Equal(t, "settings", a.Source)
		require.True(t, a.PasswordUnreadable)
		require.True(t, a.PasswordSet)
		require.NotContains(t, string(raw), storedPW)
	})
}

// TestPutSMTP_SavesAndAudits is a save through the real store: the rows, the
// view it answers with, and one entry that names no host and no address.
func TestPutSMTP_SavesAndAudits(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()

	body := map[string]any{"host": "mail.example.test", "port": 587, "user": "relay-user", "from": "Help <help@example.test>", "security": "starttls", "password": "pw-one"}
	res := h.doAsAdminSession(t, http.MethodPut, smtpPath, body)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var a smtpAnswer
	require.NoError(t, json.Unmarshal(b, &a))
	require.Equal(t, "settings", a.Source)
	require.True(t, a.On)
	require.True(t, a.Stored.PasswordSet)
	require.NotContains(t, string(b), "pw-one")

	got, _ := smtpGet(t, h)
	require.Equal(t, "mail.example.test", got.Config.Host)
	require.Equal(t, "starttls", got.Config.Security)

	entries := smtpSettingAudit(t, h)
	changed := actionsOfSMTP(entries, "email_smtp_changed")
	require.Len(t, changed, 1)
	require.Equal(t, "starttls", changed[0].After["smtp_security"])
	require.Equal(t, true, changed[0].After["credential_replaced"])
	require.Nil(t, changed[0].Before, "a first save has nothing before it")
	require.NotNil(t, changed[0].ActorID)
	for k := range changed[0].After {
		require.NotContains(t, []string{"smtp_host", "smtp_port", "smtp_user", "smtp_from"}, k)
	}
	require.NotContains(t, strings.ToLower(smtpJSON(t, changed[0].After)), "mail.example.test")
}

func smtpJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

// TestPutSMTP_FieldErrors answers each refused field with its code, writes
// nothing and records nothing.
func TestPutSMTP_FieldErrors(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		code string
	}{
		{"host with a scheme", map[string]any{"host": "https://mail.example.test", "port": 587, "from": "help@example.test", "security": "auto"}, "invalid_smtp_host"},
		{"host on link-local", map[string]any{"host": "169.254.169.254", "port": 587, "from": "help@example.test", "security": "auto"}, "smtp_address_refused"},
		{"no encryption to a public address", map[string]any{"host": "8.8.8.8", "port": 587, "from": "help@example.test", "security": "none"}, "smtp_none_needs_private"},
		{"port zero", map[string]any{"host": "mail.example.test", "port": 0, "from": "help@example.test", "security": "auto"}, "invalid_smtp_port"},
		{"sender is not an address", map[string]any{"host": "mail.example.test", "port": 587, "from": "not an address", "security": "auto"}, "invalid_smtp_from"},
		{"user with a control character", map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "auto", "user": "a\u0001b"}, "invalid_smtp_user"},
		{"unknown security", map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "ssl"}, "invalid_smtp_security"},
		{"credentials without encryption", map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "none", "user": "u"}, "smtp_credentials_need_tls"},
		{"password with a line break", map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "auto", "password": "a\nb"}, "invalid_smtp_password"},
	}
	h, cleanup := newHarness(t)
	defer cleanup()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := h.doAsAdminSession(t, http.MethodPut, smtpPath, tc.body)
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
			require.Equal(t, tc.code, errorCodeOf(t, b))
		})
	}
	got, _ := smtpGet(t, h)
	require.Nil(t, got.Stored.Host, "a refused save writes nothing")
	require.Empty(t, actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_changed"), "and records nothing")
}

// TestPutSMTP_RuleP: the saved password is kept only for the same host and the
// same port; another host or another port needs the password again.
func TestPutSMTP_RuleP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	first := map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "auto", "password": "kept-pw"}
	res := h.doAsAdminSession(t, http.MethodPut, smtpPath, first)
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))

	put := func(host string, port int, password *string) (*http.Response, []byte) {
		body := map[string]any{"host": host, "port": port, "from": "help@example.test", "security": "auto"}
		if password != nil {
			body["password"] = *password
		}
		res := h.doAsAdminSession(t, http.MethodPut, smtpPath, body)
		return res, readAll(t, res)
	}

	res2, b := put("mail.example.test", 587, nil)
	require.Equal(t, http.StatusOK, res2.StatusCode, string(b))
	require.True(t, mustSMTP(t, b).Stored.PasswordSet, "the same server keeps its password")

	res2, b = put("MAIL.example.test", 587, nil)
	require.Equal(t, http.StatusOK, res2.StatusCode, "a host that differs only in case is the same server: %s", b)
	require.True(t, mustSMTP(t, b).Stored.PasswordSet)

	res2, b = put("other.example.test", 587, nil)
	require.Equal(t, http.StatusBadRequest, res2.StatusCode, string(b))
	require.Equal(t, "smtp_password_required", errorCodeOf(t, b))

	res2, b = put("mail.example.test", 2525, nil)
	require.Equal(t, http.StatusBadRequest, res2.StatusCode, string(b))
	require.Equal(t, "smtp_password_required", errorCodeOf(t, b), "another port is another listener")

	empty := ""
	res2, b = put("mail.example.test", 587, &empty)
	require.Equal(t, http.StatusOK, res2.StatusCode, string(b))
	require.False(t, mustSMTP(t, b).Stored.PasswordSet, "an empty password clears it")
}

func mustSMTP(t *testing.T, b []byte) smtpAnswer {
	t.Helper()
	var a smtpAnswer
	require.NoError(t, json.Unmarshal(b, &a), string(b))
	return a
}

// TestPutSMTP_RefusedWhileEnvironmentClaims: the environment wins, and a save is
// refused whichever of its two variables is set.
func TestPutSMTP_RefusedWhileEnvironmentClaims(t *testing.T) {
	cases := map[string]func(*config.Config){
		"both":        smtpEnvAt(closedPort),
		"host only":   func(c *config.Config) { c.SMTPHost = "127.0.0.1" },
		"sender only": func(c *config.Config) { c.SMTPFrom = "help@example.test" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newEnvHarness(t, mutate)
			defer cleanup()
			res := h.doAsAdminSession(t, http.MethodPut, smtpPath, smtpBodyOK)
			b := readAll(t, res)
			require.Equal(t, http.StatusConflict, res.StatusCode, string(b))
			require.Equal(t, "smtp_managed_by_environment", errorCodeOf(t, b))
			got, _ := smtpGet(t, h)
			require.Nil(t, got.Stored.Host)
			require.Empty(t, actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_changed"))
		})
	}
}

// TestDeleteSMTP_ClearsAndKeepsTheSwitch: the saved server and its password go,
// the switch stays, and the repeat is a 200. It works while the environment wins.
func TestDeleteSMTP_ClearsAndKeepsTheSwitch(t *testing.T) {
	t.Run("a saved server", func(t *testing.T) {
		h, cleanup := newCommittedHarness(t)
		defer cleanup()
		res := h.doAsAdminSession(t, http.MethodPut, smtpPath, map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "auto", "password": "pw"})
		require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
		smtpSwitch(t, h, false)

		res = h.doAsAdminSession(t, http.MethodDelete, smtpPath, nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		a := mustSMTP(t, b)
		require.Nil(t, a.Stored.Host)
		require.False(t, a.Stored.PasswordSet)
		require.False(t, a.Enabled, "the switch is kept")

		res = h.doAsAdminSession(t, http.MethodDelete, smtpPath, nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "repeating it is a 200")

		// Newest first: the repeat removed nothing, so it has nothing before it.
		removed := actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_removed")
		require.Len(t, removed, 2)
		require.Nil(t, removed[0].Before)
		require.Equal(t, "auto", removed[1].Before["smtp_security"])
		require.Nil(t, removed[1].After)
	})

	t.Run("while the environment wins", func(t *testing.T) {
		h, cleanup := newCommittedEnvHarness(t, smtpEnvAt(closedPort))
		defer cleanup()
		pw := "saved-pw"
		smtpSeed(t, h, "saved.example.test", 587, "saved@example.test", &pw, nil)
		res := h.doAsAdminSession(t, http.MethodDelete, smtpPath, nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		a := mustSMTP(t, b)
		require.Equal(t, "environment", a.Source)
		require.False(t, a.StoredOverridden)
		require.Nil(t, a.Stored.Host)
	})
}

// TestSending_WorksForEverySource: the switch is a pause, so it works whatever
// the source, with an entry that names the source.
func TestSending_WorksForEverySource(t *testing.T) {
	pw := "stored-pw"
	sources := map[string]struct {
		mutate func(*config.Config)
		seed   func(*testing.T, *harness)
		source string
	}{
		"none": {source: "none"},
		"settings": {seed: func(t *testing.T, h *harness) {
			smtpSeed(t, h, "mail.example.test", 587, "help@example.test", &pw, nil)
		}, source: "settings"},
		"environment": {mutate: smtpEnvAt(closedPort), source: "environment"},
	}
	for name, src := range sources {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newCommittedEnvHarness(t, src.mutate)
			defer cleanup()
			if src.seed != nil {
				src.seed(t, h)
			}
			res := h.doAsAdminSession(t, http.MethodPut, smtpSendingPath, map[string]any{"enabled": false})
			b := readAll(t, res)
			require.Equal(t, http.StatusOK, res.StatusCode, string(b))
			require.False(t, mustSMTP(t, b).Enabled)

			res = h.doAsAdminSession(t, http.MethodPut, smtpSendingPath, map[string]any{"enabled": true})
			b = readAll(t, res)
			require.Equal(t, http.StatusOK, res.StatusCode, string(b))
			a := mustSMTP(t, b)
			require.True(t, a.Enabled)
			require.Equal(t, src.source, a.Source)

			switched := actionsOfSMTP(smtpSettingAudit(t, h), "email_sending_switched")
			require.Len(t, switched, 2)
			require.Equal(t, src.source, switched[0].After["source"], "newest first")
			require.Equal(t, true, switched[0].After["enabled"])
			require.Equal(t, false, switched[1].After["enabled"])

			res = h.doAsAdminSession(t, http.MethodPut, smtpSendingPath, map[string]any{})
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "a switch with no value is refused, not switched off")
			require.Equal(t, "bad_request", errorCodeOf(t, readAll(t, res)))
		})
	}
}

// TestSending_OffReachesEveryReader: after the switch is off, the public site,
// the sign-in providers and the security warnings all say so.
func TestSending_OffReachesEveryReader(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	pw := "stored-pw"
	smtpSeed(t, h, "mail.example.test", 587, "help@example.test", &pw, nil)

	anon := func(path string) []byte {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		return rr.Body.Bytes()
	}
	var site struct {
		EmailEnabled bool `json:"email_enabled"`
	}
	var providers struct {
		PasswordReset bool `json:"password_reset"`
	}
	require.NoError(t, json.Unmarshal(anon("/api/v1/site"), &site))
	require.NoError(t, json.Unmarshal(anon("/api/v1/auth/providers"), &providers))
	require.True(t, site.EmailEnabled)
	require.True(t, providers.PasswordReset)

	smtpSwitch(t, h, false)

	require.NoError(t, json.Unmarshal(anon("/api/v1/site"), &site))
	require.NoError(t, json.Unmarshal(anon("/api/v1/auth/providers"), &providers))
	require.False(t, site.EmailEnabled, "the public site reads the switch")
	require.False(t, providers.PasswordReset, "the sign-in page reads the switch")

	res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var warn struct {
		Email struct {
			Enabled     bool `json:"enabled"`
			SwitchedOff bool `json:"switched_off"`
		} `json:"email"`
	}
	require.NoError(t, json.Unmarshal(b, &warn))
	require.False(t, warn.Email.Enabled)
	require.True(t, warn.Email.SwitchedOff)
}

// smtpTest posts one test send and returns the answer.
func smtpTest(t *testing.T, h *harness, body map[string]any) (int, smtpTestReply, []byte) {
	t.Helper()
	res := h.doAsAdminSession(t, http.MethodPost, smtpTestPath, body)
	b := readAll(t, res)
	var out smtpTestReply
	if res.StatusCode == http.StatusOK {
		require.NoError(t, json.Unmarshal(b, &out), string(b))
	}
	return res.StatusCode, out, b
}

// TestSMTPTest_SourcesAndDraft: the test sends through the environment without a
// draft, refuses a draft while the environment claims SMTP, sends a draft with no
// saved server, ignores the switch, and keeps Rule P for a draft.
func TestSMTPTest_SourcesAndDraft(t *testing.T) {
	port, delivered := startSMTPFake(t)
	to := map[string]any{"to": "someone@example.test"}

	t.Run("the environment is sent without a draft", func(t *testing.T) {
		h, cleanup := newEnvHarness(t, smtpEnvAt(port))
		defer cleanup()
		code, out, b := smtpTest(t, h, to)
		require.Equal(t, http.StatusOK, code, string(b))
		require.True(t, out.OK, string(b))
		require.Equal(t, "done", out.Stage)
		require.Equal(t, "none", out.TLS)
		require.Nil(t, out.Code)
		require.Equal(t, int32(1), delivered.Load())

		audited := actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_test_sent")
		require.Len(t, audited, 1)
		require.Equal(t, "environment", audited[0].After["source"])
		require.Equal(t, "done", audited[0].After["smtp_stage"])
		require.NotContains(t, smtpJSON(t, audited[0].After), "127.0.0.1")
		require.NotContains(t, smtpJSON(t, audited[0].After), "someone@example.test")
	})

	t.Run("a draft is refused while the environment claims SMTP", func(t *testing.T) {
		h, cleanup := newEnvHarness(t, smtpEnvAt(port))
		defer cleanup()
		before := delivered.Load()
		body := map[string]any{"to": "someone@example.test", "draft": smtpBodyOK}
		code, _, b := smtpTest(t, h, body)
		require.Equal(t, http.StatusConflict, code, string(b))
		require.Equal(t, "smtp_managed_by_environment", errorCodeOf(t, b))
		require.Equal(t, before, delivered.Load(), "nothing is sent")
	})

	t.Run("a draft with no saved server is sent, with the switch off", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		smtpSwitch(t, h, false)
		before := delivered.Load()
		body := map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port, "user": "", "from": "help@example.test", "security": "auto"}}
		code, out, b := smtpTest(t, h, body)
		require.Equal(t, http.StatusOK, code, string(b))
		require.True(t, out.OK, "the test ignores the switch: %s", b)
		require.Equal(t, before+1, delivered.Load())
		audited := actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_test_sent")
		require.Len(t, audited, 1)
		require.Equal(t, "draft", audited[0].After["source"])
	})

	t.Run("a draft with no password keeps the saved one only for the same server", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		pw := "saved-pw"
		smtpSeed(t, h, "127.0.0.1", port, "help@example.test", &pw, nil)
		// Another port is another listener: the saved password is not sent to it.
		code, _, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port + 1, "from": "help@example.test", "security": "auto"}})
		require.Equal(t, http.StatusBadRequest, code, string(b))
		require.Equal(t, "smtp_password_required", errorCodeOf(t, b))

		// The same server: the saved password is used, and this server offers no
		// STARTTLS, so a password is never sent in clear: the send stops at TLS.
		before := delivered.Load()
		code, out, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port, "from": "help@example.test", "security": "auto"}})
		require.Equal(t, http.StatusOK, code, string(b))
		require.False(t, out.OK)
		require.Equal(t, "tls", out.Stage, "the saved password was used, so the plain connection is refused")
		require.Equal(t, before, delivered.Load())
	})

	t.Run("a draft to another host on the same port needs its password", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		pw := "saved-pw"
		smtpSeed(t, h, "mail.example.test", port, "help@example.test", &pw, nil)
		before := delivered.Load()
		code, _, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "other.example.test", "port": port, "from": "help@example.test", "security": "auto"}})
		require.Equal(t, http.StatusBadRequest, code, string(b))
		require.Equal(t, "smtp_password_required", errorCodeOf(t, b))
		require.Equal(t, before, delivered.Load())
	})

	t.Run("a draft that clears the password sends without the saved one", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		pw := "stored-pw"
		smtpSeed(t, h, "mail.example.test", 587, "help@example.test", &pw, nil)
		before := delivered.Load()
		code, out, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port, "password": "", "from": "help@example.test", "security": "auto"}})
		require.Equal(t, http.StatusOK, code, string(b))
		require.True(t, out.OK, "the saved password belongs to another server and is not sent: %s", b)
		require.Equal(t, "done", out.Stage)
		require.Equal(t, before+1, delivered.Load())
	})

	t.Run("a bad recipient is refused before the budget is spent", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		for _, to := range []string{"", "a@example.test, b@example.test", "a@example.test\r\nBcc: x@evil.test", `"a b"@example.test`, `"<a@evil.test>"@example.com`} {
			code, _, b := smtpTest(t, h, map[string]any{"to": to, "draft": map[string]any{"host": "127.0.0.1", "port": port, "from": "help@example.test", "security": "auto"}})
			require.Equal(t, http.StatusBadRequest, code, "%q: %s", to, b)
			require.Equal(t, "bad_request", errorCodeOf(t, b), to)
		}
		for i := 0; i < smtpTestLimit; i++ {
			code, _, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port, "from": "help@example.test", "security": "auto"}})
			require.Equal(t, http.StatusOK, code, "a refused recipient spent no budget: %s", b)
		}
		// Only the five sends that went out are audited: a refusal writes no entry.
		require.Len(t, actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_test_sent"), smtpTestLimit)
	})

	t.Run("an unreadable saved password answers without a dial", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		pw := "saved-pw"
		smtpSeed(t, h, "127.0.0.1", port, "help@example.test", &pw, nil)
		h.srv.SetAdminServiceForTest(admin.NewService(unsealedSMTP{h.adminStore}))
		before := delivered.Load()
		code, out, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port, "from": "help@example.test", "security": "auto"}})
		require.Equal(t, http.StatusOK, code, string(b))
		require.False(t, out.OK)
		require.Equal(t, "auth", out.Stage)
		require.Equal(t, before, delivered.Load())
	})

	t.Run("an unreadable saved password, in force, answers without a dial", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		pw := "saved-pw"
		smtpSeed(t, h, "127.0.0.1", port, "help@example.test", &pw, nil)
		h.srv.SetAdminServiceForTest(admin.NewService(unsealedSMTP{h.adminStore}))
		before := delivered.Load()
		code, out, b := smtpTest(t, h, to)
		require.Equal(t, http.StatusOK, code, string(b))
		require.False(t, out.OK)
		require.Equal(t, "auth", out.Stage)
		require.Equal(t, before, delivered.Load(), "the server in force is not dialled without its password")
	})

	t.Run("not configured is refused and spends no budget", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		for i := 0; i < smtpTestLimit+1; i++ {
			code, _, b := smtpTest(t, h, to)
			require.Equal(t, http.StatusConflict, code, string(b))
			require.Equal(t, "email_not_configured", errorCodeOf(t, b))
		}
		code, out, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port, "from": "help@example.test", "security": "auto"}})
		require.Equal(t, http.StatusOK, code, "a refusal before the send does not use the limit: %s", b)
		require.True(t, out.OK)
	})
}

// TestSMTPTest_LimitedToFive: the sixth send in the window is refused with
// Retry-After and does not reach the server, whoever it is to; another
// administrator has a budget of their own. Each send names a different recipient.
func TestSMTPTest_LimitedToFive(t *testing.T) {
	port, delivered := startSMTPFake(t)
	h, cleanup := newEnvHarness(t, smtpEnvAt(port))
	defer cleanup()
	for i := 0; i < smtpTestLimit; i++ {
		code, out, b := smtpTest(t, h, map[string]any{"to": fmt.Sprintf("user%d@example.test", i)})
		require.Equal(t, http.StatusOK, code, "send %d: %s", i+1, b)
		require.True(t, out.OK, "send %d: %s", i+1, b)
	}
	require.Equal(t, int32(smtpTestLimit), delivered.Load())
	res := h.doAsAdminSession(t, http.MethodPost, smtpTestPath, map[string]any{"to": "sixth@example.test"})
	b := readAll(t, res)
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, string(b))
	require.NotEmpty(t, res.Header.Get("Retry-After"))
	require.Equal(t, int32(smtpTestLimit), delivered.Load(), "the refused send does not reach the server")

	other, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
		Email: "second-admin@test.local", DisplayName: "Second Admin", Role: user.RoleAdmin, Password: "password",
	})
	require.NoError(t, err)
	cookie := h.sessionCookieFor(t, auth.SessionData{UserID: other.ID, Role: user.RoleAdmin, MFAPassed: true})
	res = h.doSession(t, cookie, http.MethodPost, smtpTestPath, map[string]any{"to": "someone@example.test"})
	require.Equal(t, http.StatusOK, res.StatusCode, "another administrator is not limited: %s", readAll(t, res))
	require.Equal(t, int32(smtpTestLimit+1), delivered.Load())
}

// TestSMTP_NoPasswordAnywhere: a marker password, from the environment, from the
// saved settings and from a draft, is absent from every response, every audit row
// and everything the server logs.
func TestSMTP_NoPasswordAnywhere(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(prev)

	const envMarker, storedMarker, draftMarker = "MARKER-ENV-PW-7d2", "MARKER-STORED-PW-3c9", "MARKER-DRAFT-PW-9a1"
	var answers []string
	collect := func(b []byte) { answers = append(answers, string(b)) }

	// One ordinary harness at a time: each holds an open transaction that seeds
	// the same administrators, so a second one would wait on the first.
	func() {
		env, cleanup := newEnvHarness(t, func(c *config.Config) {
			smtpEnvAt(closedPort)(c)
			c.SMTPUser, c.SMTPPassword = "relay", envMarker
		})
		defer cleanup()
		collect(smtpGetRaw(t, env))
		_, _, b := smtpTest(t, env, map[string]any{"to": "someone@example.test"})
		collect(b)
		res := env.doAsAdminSession(t, http.MethodDelete, smtpPath, nil)
		collect(readAll(t, res))
		assertNoMarkers(t, env, []string{envMarker}, answers, logs.String())
	}()

	answers = nil
	logs.Reset()
	saved, cleanupSaved := newHarness(t)
	defer cleanupSaved()
	res := saved.doAsAdminSession(t, http.MethodPut, smtpPath, map[string]any{"host": "mail.example.test", "port": 587, "user": "relay", "from": "help@example.test", "security": "auto", "password": storedMarker})
	collect(readAll(t, res))
	collect(smtpGetRaw(t, saved))
	_, _, b := smtpTest(t, saved, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": closedPort, "user": "relay", "from": "help@example.test", "security": "auto", "password": draftMarker}})
	collect(b)
	smtpSwitch(t, saved, false)
	collect(smtpGetRaw(t, saved))
	assertNoMarkers(t, saved, []string{storedMarker, draftMarker}, answers, logs.String())
	for _, name := range []string{"relay", "mail.example.test", "someone@example.test", "help@example.test"} {
		require.NotContains(t, logs.String(), name, "the log names a user, a host or an address")
	}
}

// TestSMTP_AuditEntriesCarryOnlyKinds pins the exact keys of each outgoing-mail
// entry, Before and After, and that no host, user name, sender or recipient is in
// any of them.
func TestSMTP_AuditEntriesCarryOnlyKinds(t *testing.T) {
	port, _ := startSMTPFake(t)
	h, cleanup := newHarness(t)
	defer cleanup()
	put := func(body map[string]any) {
		res := h.doAsAdminSession(t, http.MethodPut, smtpPath, body)
		require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
	}
	put(map[string]any{"host": "mail.example.test", "port": 587, "user": "relay", "from": "help@example.test", "security": "auto", "password": "pw-one"})
	put(map[string]any{"host": "mail.example.test", "port": 587, "user": "relay", "from": "help@example.test", "security": "starttls"})
	smtpSwitch(t, h, false)
	code, _, b := smtpTest(t, h, map[string]any{"to": "someone@example.test", "draft": map[string]any{"host": "127.0.0.1", "port": port, "password": "", "from": "help@example.test", "security": "auto"}})
	require.Equal(t, http.StatusOK, code, string(b))
	res := h.doAsAdminSession(t, http.MethodDelete, smtpPath, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))

	entries := smtpSettingAudit(t, h)
	keys := func(m map[string]any) []string {
		out := []string{}
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}

	changed := actionsOfSMTP(entries, "email_smtp_changed")
	require.Len(t, changed, 2)
	require.Equal(t, []string{"smtp_security"}, keys(changed[0].Before))
	require.Equal(t, []string{"credential_replaced", "smtp_security"}, keys(changed[0].After))
	require.Equal(t, false, changed[0].After["credential_replaced"], "a save that keeps the password replaces nothing")
	require.Nil(t, changed[1].Before, "the first save has nothing before it")
	require.Equal(t, true, changed[1].After["credential_replaced"])
	require.Nil(t, changed[1].Before["credential_replaced"])

	removed := actionsOfSMTP(entries, "email_smtp_removed")
	require.Len(t, removed, 1)
	require.Equal(t, "starttls", removed[0].Before["smtp_security"])
	require.Nil(t, removed[0].After)

	switched := actionsOfSMTP(entries, "email_sending_switched")
	require.Len(t, switched, 1)
	require.Equal(t, []string{"enabled"}, keys(switched[0].Before))
	require.Equal(t, true, switched[0].Before["enabled"], "the switch was on before")
	require.Equal(t, []string{"enabled", "source"}, keys(switched[0].After))
	require.Equal(t, false, switched[0].After["enabled"])
	require.Equal(t, "settings", switched[0].After["source"])

	tested := actionsOfSMTP(entries, "email_smtp_test_sent")
	require.Len(t, tested, 1)
	require.Nil(t, tested[0].Before)
	require.Equal(t, []string{"smtp_security", "smtp_stage", "source"}, keys(tested[0].After))
	require.Equal(t, "draft", tested[0].After["source"])
	require.Equal(t, "done", tested[0].After["smtp_stage"])

	all := smtpJSON(t, entries)
	for _, forbidden := range []string{"mail.example.test", "relay", "help@example.test", "someone@example.test", "127.0.0.1", "pw-one"} {
		require.NotContains(t, all, forbidden)
	}
}

// TestPutSMTP_AuditFailureChangesNothing: the save and its entry commit together,
// so an entry that cannot be written leaves the saved server as it was.
func TestPutSMTP_AuditFailureChangesNothing(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	res := h.doAsAdminSession(t, http.MethodPut, smtpPath, map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "auto", "password": "pw-one"})
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))

	ctx := context.Background()
	_, err := h.sqlDB.ExecContext(ctx, `CREATE OR REPLACE FUNCTION refuse_smtp_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit refused (test)'; END $$`)
	require.NoError(t, err)
	_, err = h.sqlDB.ExecContext(ctx, `CREATE TRIGGER refuse_smtp_audit BEFORE INSERT ON audit_log FOR EACH ROW WHEN (NEW.action = 'email_smtp_changed') EXECUTE FUNCTION refuse_smtp_audit()`)
	require.NoError(t, err)

	res = h.doAsAdminSession(t, http.MethodPut, smtpPath, map[string]any{"host": "other.example.test", "port": 587, "from": "help@example.test", "security": "auto", "password": "pw-two"})
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, string(readAll(t, res)))

	got, _ := smtpGet(t, h)
	require.NotNil(t, got.Stored.Host)
	require.Equal(t, "mail.example.test", *got.Stored.Host, "the rows are as the refused save left them")
	require.True(t, got.Stored.PasswordSet)
	require.Len(t, actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_changed"), 1)
}

func smtpGetRaw(t *testing.T, h *harness) []byte {
	t.Helper()
	_, raw := smtpGet(t, h)
	return raw
}

// assertNoMarkers fails when a marker is in a response, an audit row or the log.
func assertNoMarkers(t *testing.T, h *harness, markers []string, answers []string, logs string) {
	t.Helper()
	rows, err := h.tx.QueryContext(context.Background(), `SELECT COALESCE(before::text, '') || COALESCE(after::text, '') FROM audit_log`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var all []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		all = append(all, s)
	}
	require.NoError(t, rows.Err())
	for _, m := range markers {
		for _, a := range answers {
			require.NotContains(t, a, m, "a response carries a password")
		}
		for _, s := range all {
			require.NotContains(t, s, m, "an audit row carries a password")
		}
		require.NotContains(t, logs, m, "the log carries a password")
	}
}

// TestPatchSettings_SMTPKeysAreReadonly: the seven outgoing-mail keys are the
// routes' to write, and the settings PATCH refuses each of them.
func TestPatchSettings_SMTPKeysAreReadonly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	values := map[string]any{
		admin.KeySMTPHost: "x.example.test", admin.KeySMTPPort: 587, admin.KeySMTPUser: "u",
		admin.KeySMTPFrom: "help@example.test", admin.KeySMTPSecurity: "auto", admin.KeySMTPPassword: "p", admin.KeySMTPEnabled: false,
	}
	for key, v := range values {
		res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{key: v})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s: %s", key, b)
		require.Equal(t, "readonly_setting", settingsErrorCode(t, b), key)
	}
}

// TestPutSMTP_CredentialReplacedIsTrueOnlyForAChange: an empty password with
// nothing saved replaces nothing; clearing a saved password does.
func TestPutSMTP_CredentialReplacedIsTrueOnlyForAChange(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	save := func(password any) {
		body := map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "auto"}
		if password != nil {
			body["password"] = password
		}
		res := h.doAsAdminSession(t, http.MethodPut, smtpPath, body)
		require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
	}
	save("")
	changed := actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_changed")
	require.Len(t, changed, 1)
	require.Equal(t, false, changed[0].After["credential_replaced"], "an empty password with nothing saved replaces nothing")

	save("pw-one")
	save("")
	changed = actionsOfSMTP(smtpSettingAudit(t, h), "email_smtp_changed")
	require.Len(t, changed, 3)
	require.Equal(t, true, changed[0].After["credential_replaced"], "clearing a saved password replaces it")
	require.Equal(t, true, changed[1].After["credential_replaced"], "setting a password replaces it")
	require.Equal(t, false, changed[2].After["credential_replaced"])
}
