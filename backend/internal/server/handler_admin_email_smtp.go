package server

import (
	"errors"
	"net/http"
	"net/mail"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// The outgoing-mail server and its switch (#872). The environment wins: while it
// claims SMTP, the server cannot be saved from here, and a test with a draft is
// refused. Deleting the saved server and switching sending on or off work for
// every source.

// msgSMTPManaged is the refusal while the environment claims SMTP.
const msgSMTPManaged = "Outgoing email is set in the server's environment (docker/.env). Change it there and restart."

// smtpTestsPerWindow caps test sends per administrator: each is a real message
// through the operator's relay.
const (
	smtpTestsPerWindow = 5
	smtpTestWindow     = 10 * time.Minute
)

// smtpBody is the server as an administrator types it. Password is nil when the
// form sent none, which keeps the stored password (Rule P); "" clears it.
type smtpBody struct {
	Host     string  `json:"host"`
	Port     int     `json:"port"`
	User     string  `json:"user"`
	From     string  `json:"from"`
	Security string  `json:"security"`
	Password *string `json:"password"`
}

func (b smtpBody) settings() admin.SMTPSettings {
	return admin.SMTPSettings{Host: b.Host, Port: b.Port, User: b.User, From: b.From, Security: admin.Security(b.Security)}
}

// secret is the password the body sent, or nil when it sent none.
func (b smtpBody) secret() *admin.SMTPSecret {
	if b.Password == nil {
		return nil
	}
	sec := admin.NewSMTPSecret(*b.Password)
	return &sec
}

// smtpView is the outgoing-mail settings as the screen reads them. It has no
// password field: a password is reported only as set or not.
type smtpView struct {
	Source             admin.EmailSource `json:"source"`
	Enabled            bool              `json:"enabled"`
	On                 bool              `json:"on"`
	Configured         bool              `json:"configured"`
	Config             smtpViewConfig    `json:"config"`
	PasswordSet        bool              `json:"password_set"`
	PasswordUnreadable bool              `json:"password_unreadable"`
	Environment        smtpViewEnv       `json:"environment"`
	Stored             smtpViewStored    `json:"stored"`
	StoredOverridden   bool              `json:"stored_overridden"`
}

type smtpViewConfig struct {
	Host     string         `json:"host"`
	Port     int            `json:"port"`
	User     string         `json:"user"`
	From     string         `json:"from"`
	Security admin.Security `json:"security"`
}

type smtpViewEnv struct {
	Claims  bool     `json:"claims"`
	Missing []string `json:"missing"`
	Ignored []string `json:"ignored"`
}

type smtpViewStored struct {
	Host        *string `json:"host"`
	PasswordSet bool    `json:"password_set"`
}

// smtpViewOf builds the view from one read. Every list is an array, never null.
func smtpViewOf(eff admin.EffectiveEmail, st admin.StoredSMTP) smtpView {
	cfg := eff.Config
	if eff.Source == admin.SourceNone {
		cfg = admin.SMTPConfig{Port: admin.SMTPDefaultPort, Security: admin.SecurityAuto}
	}
	v := smtpView{
		Source:             eff.Source,
		Enabled:            eff.SwitchOn,
		On:                 eff.On(),
		Configured:         eff.Configured(),
		Config:             smtpViewConfig{Host: cfg.Host, Port: cfg.Port, User: cfg.User, From: cfg.From, Security: cfg.Security},
		PasswordUnreadable: eff.PasswordUnreadable,
		Environment: smtpViewEnv{
			Claims:  eff.Source == admin.SourceEnvironment,
			Missing: nonNilStrings(eff.EnvIncomplete),
			Ignored: nonNilStrings(eff.EnvIgnored),
		},
		StoredOverridden: eff.StoredOverridden,
		Stored:           smtpViewStored{PasswordSet: st.PasswordStored},
	}
	if st.Host != "" {
		host := st.Host
		v.Stored.Host = &host
	}
	switch eff.Source {
	case admin.SourceEnvironment:
		v.PasswordSet = cfg.Password.IsSet()
	case admin.SourceSettings:
		v.PasswordSet = st.PasswordStored
	}
	return v
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// environmentClaimsSMTP reads the environment the process started with. It
// needs no store read: the claim is SMTP_HOST or SMTP_FROM set.
func (s *Server) environmentClaimsSMTP() bool {
	return admin.EffectiveSMTP(SMTPEnv(s.cfg), admin.StoredSMTP{}).Source == admin.SourceEnvironment
}

// writeSMTPView answers with the settings as they are now, one read, so every
// write answers with the state it left.
func (s *Server) writeSMTPView(w http.ResponseWriter, r *http.Request) {
	eff, st, err := s.effectiveEmail(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, smtpViewOf(eff, st))
}

// writeSMTPError answers a refused field with its code and sentence. Anything
// else is answered as the server's other failures are.
func writeSMTPError(w http.ResponseWriter, err error) {
	var fe *admin.SMTPFieldError
	if errors.As(err, &fe) {
		Error(w, http.StatusBadRequest, fe.Code, fe.Message)
		return
	}
	handleError(w, err)
}

// smtpAudit is the entry of one outgoing-mail change, on the settings' entity.
// The store calls its builder inside the transaction, which may run again on a
// retry, so the id is made here, not by the caller.
func smtpAudit(actor uuid.UUID, action string, before, after map[string]any) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "setting", EntityID: settingEntityID("smtp"),
		Action: action, Before: before, After: after, CreatedAt: time.Now(),
	}
}

// smtpStateAudit is the part of the saved server an entry records: its kind of
// security only. The host, the port, the user name and the addresses are never
// written to the audit log.
func smtpStateAudit(st admin.StoredSMTP) map[string]any {
	if st.Host == "" {
		return nil
	}
	return map[string]any{"smtp_security": string(st.Security)}
}

// GET /api/v1/admin/email/smtp
//
// No fresh proof: the page shows no secret, and opening it must not prompt.
func (s *Server) handleGetSMTP(w http.ResponseWriter, r *http.Request) {
	s.writeSMTPView(w, r)
}

// PUT /api/v1/admin/email/smtp
//
// The store decides the save under its lock (Rule P against the stored host and
// port, and the field rules), so the handler does not check them a second time.
func (s *Server) handlePutSMTP(w http.ResponseWriter, r *http.Request) {
	if s.environmentClaimsSMTP() {
		Error(w, http.StatusConflict, "smtp_managed_by_environment", msgSMTPManaged)
		return
	}
	var in smtpBody
	if !decodeJSON(w, r, &in) {
		return
	}
	actor := authmw.GetActor(r).UserID
	build := func(before admin.StoredSMTP, after admin.SMTPWrite) audit.Entry {
		return smtpAudit(actor, "email_smtp_changed", smtpStateAudit(before), map[string]any{
			"smtp_security": string(after.Settings.Security),
			// A password is replaced when one is set, or a saved one is cleared. An
			// empty password with nothing saved replaces nothing.
			"credential_replaced": after.Password != nil && (after.Password.IsSet() || before.PasswordStored),
		})
	}
	if err := s.adminSvc.SetSMTP(r.Context(), in.settings(), in.secret(), build); err != nil {
		writeSMTPError(w, err)
		return
	}
	s.writeSMTPView(w, r)
}

// DELETE /api/v1/admin/email/smtp
//
// Allowed for every source: it removes the saved server and its password, and
// keeps the switch. While the environment wins it removes the saved rows the
// environment does not read.
func (s *Server) handleDeleteSMTP(w http.ResponseWriter, r *http.Request) {
	actor := authmw.GetActor(r).UserID
	build := func(before admin.StoredSMTP) audit.Entry {
		return smtpAudit(actor, "email_smtp_removed", smtpStateAudit(before), nil)
	}
	if err := s.adminSvc.ClearSMTP(r.Context(), build); err != nil {
		handleError(w, err)
		return
	}
	s.writeSMTPView(w, r)
}

// sendingBody is the switch. Enabled is a pointer so an absent key is a refusal,
// not a switch off.
type sendingBody struct {
	Enabled *bool `json:"enabled"`
}

// PUT /api/v1/admin/email/sending
//
// Works for every source: it is a pause, not configuration. While off, mail is
// dropped, not queued.
func (s *Server) handlePutSending(w http.ResponseWriter, r *http.Request) {
	var in sendingBody
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		Error(w, http.StatusBadRequest, "bad_request", "enabled is required: true or false")
		return
	}
	on := *in.Enabled
	actor := authmw.GetActor(r).UserID
	env := SMTPEnv(s.cfg)
	build := func(before admin.StoredSMTP) audit.Entry {
		eff := admin.EffectiveSMTP(env, before)
		return smtpAudit(actor, "email_sending_switched",
			map[string]any{"enabled": eff.SwitchOn},
			map[string]any{"enabled": on, "source": string(eff.Source)})
	}
	if err := s.adminSvc.SetSMTPEnabled(r.Context(), on, build); err != nil {
		handleError(w, err)
		return
	}
	s.writeSMTPView(w, r)
}

// plainRecipient is the one bare address a test message goes to. A form the
// message builder would refuse later (a quoted local part, a second address, a
// line break, more than 254 characters) is refused here, before any budget is
// spent or any audit entry is written.
func plainRecipient(s string) (string, bool) {
	addr, err := mail.ParseAddress(s)
	if err != nil || len(addr.Address) > 254 {
		return "", false
	}
	again, err := mail.ParseAddress(addr.Address)
	if err != nil || again.Address != addr.Address {
		return "", false
	}
	return addr.Address, true
}

// smtpTestBody is one test send. Draft, when given, is the server to test in
// place of the saved one; it is refused while the environment claims SMTP.
type smtpTestBody struct {
	To    string    `json:"to"`
	Draft *smtpBody `json:"draft"`
}

// smtpTestAnswer is the result of a test send. A failed test is an answer, not
// an HTTP error. Code is the server's reply code, or null.
type smtpTestAnswer struct {
	OK            bool   `json:"ok"`
	Stage         string `json:"stage"`
	TLS           string `json:"tls"`
	Authenticated bool   `json:"authenticated"`
	Code          *int   `json:"code"`
	Message       string `json:"message"`
}

func smtpTestAnswerOf(res notify.SMTPTestResult) smtpTestAnswer {
	a := smtpTestAnswer{OK: res.OK, Stage: res.Stage, TLS: res.TLS, Authenticated: res.Authenticated, Message: res.Message}
	if res.Code != 0 {
		code := res.Code
		a.Code = &code
	}
	return a
}

// POST /api/v1/admin/email/smtp/test
//
// Sends one fixed message to the address given, through the saved or the
// environment server, or through a draft. The switch is not read: a test is the
// administrator checking a setup before turning sending on.
func (s *Server) handleTestSMTP(w http.ResponseWriter, r *http.Request) {
	var in smtpTestBody
	if !decodeJSON(w, r, &in) {
		return
	}
	to, ok := plainRecipient(in.To)
	if !ok {
		Error(w, http.StatusBadRequest, "bad_request", "to must be one email address")
		return
	}
	if in.Draft != nil && s.environmentClaimsSMTP() {
		Error(w, http.StatusConflict, "smtp_managed_by_environment", msgSMTPManaged)
		return
	}
	eff, st, err := s.effectiveEmail(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	unreadable := func() {
		JSON(w, http.StatusOK, smtpTestAnswer{Stage: "auth", TLS: "none", Message: notify.ErrSMTPPasswordUnreadable.Error()})
	}

	var cfg admin.SMTPConfig
	source := string(eff.Source)
	if in.Draft == nil {
		if !eff.Configured() {
			Error(w, http.StatusConflict, "email_not_configured", "email is not set up: there is no server to test")
			return
		}
		if eff.PasswordUnreadable {
			unreadable()
			return
		}
		cfg = eff.Config
	} else {
		// The draft meets the save's own rules. Without a password it keeps the
		// stored one only for the same server (Rule P), as a save would.
		plan, err := admin.PlanSMTPSave(st, in.Draft.settings(), in.Draft.secret())
		if err != nil {
			writeSMTPError(w, err)
			return
		}
		cfg = admin.SMTPConfig{
			Host: plan.Settings.Host, Port: plan.Settings.Port, User: plan.Settings.User,
			From: plan.Settings.From, Security: plan.Settings.Security,
		}
		switch {
		case plan.Password != nil:
			cfg.Password = *plan.Password
		case st.PasswordUnreadable:
			unreadable()
			return
		default:
			cfg.Password = st.Password
		}
		source = "draft"
	}

	if s.templateMailer == nil {
		Error(w, http.StatusServiceUnavailable, "not_available", "email is not available")
		return
	}
	// Spent before the send, and not given back on failure: a relay that refuses
	// is still a relay being hit.
	actor := authmw.GetActor(r)
	if !allowOrRefuse(r.Context(), w, s.smtpTestLimiter, actor.UserID.String()) {
		return
	}
	res := s.templateMailer.SendSMTPTest(r.Context(), cfg, to)
	// Best effort, like the template test: the entry names the kind of server
	// and the step, never the address or the server.
	if s.auditStore != nil {
		s.writeAudit(r.Context(), smtpAudit(actor.UserID, "email_smtp_test_sent", nil, map[string]any{
			"source": source, "smtp_security": string(cfg.Security), "smtp_stage": res.Stage,
		}))
	}
	JSON(w, http.StatusOK, smtpTestAnswerOf(res))
}
