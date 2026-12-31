package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// meSettings is every setting GET /me can ask for, read in one statement. One
// left out is still answered, at the cost of a statement of its own.
var meSettings = []string{
	admin.KeyAttachmentMaxMB,
	admin.KeyAttachmentAllowedTypes,
	admin.KeySAMLEnabled,
	admin.KeySAMLSignedRequired,
	admin.KeyUsersShowItems,
	admin.KeyStaffCanCreateAPIKeys,
	admin.KeyAPIKeyMaxLifetimeYears,
	admin.KeyAvailableQueueRoles,
	admin.KeySLAEnabled,
	admin.KeyStaffEmailAssignedOverride,
	admin.KeyStaffEmailActivityOverride,
	admin.KeyStaffEmailGroupOverride,
	admin.KeyStaffEmailSLAOverride,
	admin.KeyMCPConnectionsEnabled,
	admin.KeyMCPEnabled,
}

// GET /api/v1/me
func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)

	// An OAuth client is not a person, and this route is deliberately open to
	// machine credentials because an integration legitimately needs to know
	// what it is acting as. It used to look up the nil user id and answer
	// 404 "user 00000000-0000-0000-0000-000000000000", which is nonsense
	// dressed as an error.
	//
	// What it can honestly say is what the credential is: its role and the
	// scopes it holds, which is the part an integration checks.
	//
	// Keyed on the client id and not the user id: since #420 a client's actor
	// does carry a user id (its service user's), and the shape this route
	// answers for a client must not change just because of that.
	if a.ClientID != "" {
		JSON(w, http.StatusOK, map[string]any{
			"machine": true,
			"role":    a.Role,
			"scopes":  a.Scopes,
		})
		return
	}

	r = r.WithContext(s.adminSvc.Prefetch(r.Context(), meSettings...))
	u, err := s.users.GetByID(r.Context(), a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	if _, err := s.guestLevels(r.Context()); err != nil {
		handleError(w, err)
		return
	}
	v := s.meView(r.Context(), u)
	// A key has nothing to prove and is not told how: the fields below are for
	// the dialog a session's holder is shown (C-02).
	if a.Machine {
		v.ReauthMethods = nil
		v.ReauthSSO = ""
		v.NeedsBackupFactor = false
	} else {
		v.MFACleanupRequired = a.CleanupOnly
		// MCP connections: for the Account page, which a key has none of.
		on := s.connectionsEffective(r.Context())
		v.ConnectionsEnabled = &on
		if on {
			v.MCPURL = s.connections.Issuer() + "/mcp"
		}
	}
	JSON(w, http.StatusOK, v)
}

// meUser is the signed-in account as /me reports it: the user itself, plus for
// staff and administrators what their email switches actually amount to.
type meUser struct {
	user.User
	EmailNotifications *emailNotifications `json:"email_notifications,omitempty"`
	// CanCreateAPIKeys is whether the Account page should offer to make a key
	// (#450). Present for staff and administrators, so a client can tell false
	// from an old server; absent for a requester, who can never have a key
	// (REST-AUTHZ F13), and so is told nothing about them.
	CanCreateAPIKeys *bool `json:"can_create_api_keys,omitempty"`
	// APIKeyMaxLifetimeYears is the longest a new key may live: 1 to 5, or -1
	// for no limit (#450). The create forms cap the expiry with it. Absent for
	// a requester, like CanCreateAPIKeys.
	APIKeyMaxLifetimeYears *int `json:"api_key_max_lifetime_years,omitempty"`
	// ReauthMethods is how this person can prove who they are now (C-02), in
	// the order password, totp, passkey, sso. A pointer so that an empty list
	// is sent as [] (the dialog says there is no way) while a machine
	// credential, which has nothing to prove, gets no field at all.
	ReauthMethods *[]string `json:"reauth_methods,omitempty"`
	// ReauthSSO is the provider "sso" in ReauthMethods means: "oidc" or "saml".
	// Present only when "sso" is listed, so the dialog never has to guess which
	// login route to send the person to.
	ReauthSSO string `json:"reauth_sso,omitempty"`
	// NeedsBackupFactor: an administrator with no password, no authenticator and
	// no passkey, who could not confirm it is them if the identity provider
	// were unavailable. The Account page tells them to add one.
	NeedsBackupFactor bool `json:"needs_backup_factor"`
	// CanUseAvailableQueue is whether the Available view (scope=unassigned) is
	// open to this person (#676): an administrator always, staff while the
	// available_queue_roles setting lists them, a requester never. Always
	// present, so a client can tell false from an old server.
	CanUseAvailableQueue bool `json:"can_use_available_queue"`
	// SLAEnabled is whether SLA tracking is on, for staff and administrators
	// only: the ticket list offers the SLA filter and sort only while it is.
	// Absent for a requester, who is never shown anything about SLA, and when
	// the setting could not be read (a client must treat absent as unknown, not
	// as off). Not on the public /site, which anyone can read.
	SLAEnabled *bool `json:"sla_enabled,omitempty"`
	// AttachmentMaxBytes is the instance-wide per-file limit in bytes, for
	// every role, so the client can refuse an oversize file before sending it
	// (#673). Not a guest's limit, which is lower and is on /site.
	AttachmentMaxBytes int64 `json:"attachment_max_bytes"`
	// AttachmentAllowedTypes is the extensions an upload may have, for every
	// role, so the upload control offers what the server accepts.
	AttachmentAllowedTypes []string `json:"attachment_allowed_types"`
	// CanChooseItem is whether the new-ticket page offers this person an Item
	// selector (#711): always for staff and administrators, and for a requester
	// whether Items is visible to them (users_show_items). Always present, so a client can tell
	// false from an old server. Not on the public /site, which anyone can read.
	CanChooseItem bool `json:"can_choose_item"`
	// ConnectionsEnabled is whether people may connect AI assistants right now:
	// the switch is on, BASE_URL can be an issuer and MCP is on. Sessions
	// only, so a client can tell false from an old server (absent). The Account
	// page shows Connected apps while it is true, or while the list is not empty.
	ConnectionsEnabled *bool `json:"connections_enabled,omitempty"`
	// MCPURL is the address a person gives an assistant, present while
	// connections are on: the issuer's /mcp, which is what a token is issued for.
	MCPURL string `json:"mcp_url,omitempty"`
	// MFACleanupRequired is true for a restricted session (S1): the account's
	// second step changed, and this session has not proved a factor the
	// account holds now, so every route but the cleanup screen's answers 403
	// mfa_cleanup_required. Absent otherwise, so a client that does not know
	// the field sees no change.
	MFACleanupRequired bool `json:"mfa_cleanup_required,omitempty"`
}

// switchState is one email switch as it applies to this person: whether they
// get that mail, and whether an administrator decided that for everyone (so
// their own choice is not what applies).
type switchState struct {
	Enabled bool `json:"enabled"`
	Forced  bool `json:"forced"`
}

type emailNotifications struct {
	Assigned switchState `json:"assigned"`
	Activity switchState `json:"activity"`
	Group    switchState `json:"group"`
	SLA      switchState `json:"sla"`
}

// attachmentAllowedTypes is the allow-list as a sorted list, [] when empty. The
// upload handler stays the authority.
func (s *Server) attachmentAllowedTypes(ctx context.Context) []string {
	out := []string{}
	for ext := range s.adminSvc.AllowedTypes(ctx) {
		out = append(out, ext)
	}
	slices.Sort(out)
	return out
}

// meView adds the effective email state (#441). A requester is never sent
// staff mail, so has none to report.
func (s *Server) meView(ctx context.Context, u user.User) meUser {
	v := meUser{
		User:                   u,
		AttachmentMaxBytes:     s.attachmentMaxBytes(ctx),
		AttachmentAllowedTypes: s.attachmentAllowedTypes(ctx),
	}
	methods, sso, noFactor := s.reauthMethods(ctx, u)
	v.ReauthMethods = &methods
	v.ReauthSSO = sso
	v.NeedsBackupFactor = u.Role == user.RoleAdmin && u.PasswordHash == "" && noFactor
	v.CanChooseItem = s.levelsOf(ctx, catalogue.WhoOfRole(u.Role)).Items
	if u.Role != user.RoleUser {
		can := u.Role == user.RoleAdmin || s.adminSvc.StaffCanCreateAPIKeys(ctx)
		years := s.adminSvc.APIKeyMaxLifetimeYears(ctx)
		v.CanCreateAPIKeys, v.APIKeyMaxLifetimeYears = &can, &years
	}
	v.CanUseAvailableQueue = s.adminSvc.AvailableQueueAllowed(ctx, string(u.Role))
	if u.Role == user.RoleUser {
		return v
	}
	if on, err := s.adminSvc.SLAEnabled(ctx); err != nil {
		slog.WarnContext(ctx, "reading SLA enabled setting failed; omitting sla_enabled from /me", "error", err)
	} else {
		v.SLAEnabled = &on
	}
	ov := s.adminSvc.StaffEmailOverrides(ctx)
	prefs := notification.StaffPrefs{Assigned: u.EmailNotifyAssigned, Activity: u.EmailNotifyActivity, Group: u.EmailNotifyGroup, SLA: u.EmailNotifySLA}
	state := func(sw notification.StaffSwitch) switchState {
		return switchState{Enabled: ov.Allows(sw, prefs), Forced: ov.Forced(sw)}
	}
	v.EmailNotifications = &emailNotifications{
		Assigned: state(notification.SwitchAssigned),
		Activity: state(notification.SwitchActivity),
		Group:    state(notification.SwitchGroup),
		SLA:      state(notification.SwitchSLA),
	}
	return v
}

// PATCH /api/v1/me/email-preferences
//
// The caller's own staff-email switches (#441, and SLA alerts, #670). Each is
// optional; only the ones sent change. An administrator's override can still force a switch on or off
// for everyone, whatever is saved here.
func (s *Server) handleUpdateEmailPreferences(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	var body struct {
		Assigned *bool `json:"email_notify_assigned"`
		Activity *bool `json:"email_notify_activity"`
		Group    *bool `json:"email_notify_group"`
		SLA      *bool `json:"email_notify_sla"`
	}
	if !decodeJSONOr(w, r, &body, "the email switches must be true or false") {
		return
	}
	if err := s.users.SetEmailPreferences(r.Context(), a.UserID, user.EmailPreferencesPatch{
		Assigned: body.Assigned, Activity: body.Activity, Group: body.Group, SLA: body.SLA,
	}); err != nil {
		handleError(w, err)
		return
	}
	u, err := s.users.GetByID(r.Context(), a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, s.meView(r.Context(), u))
}

// PATCH /api/v1/me/appearance
//
// The caller's own choice of how the web UI looks (#709): {"theme": "light" |
// "dark" | "device"}. A missing, null, non-string or unknown value is
// 400 invalid_theme; no body, a body that is not JSON, or one that names
// another field, is the decoder's 400. The answer is the /me view as saved. Not audited: it is a
// display preference and changes nothing anyone else sees. Any role.
func (s *Server) handleUpdateAppearance(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	// Raw, so a theme that is not a string is an invalid_theme like any other
	// value that is not one, and not a decoding error.
	var body struct {
		Theme json.RawMessage `json:"theme"`
	}
	// A body that is not a JSON object with only this key is the decoder's
	// refusal (C-12), and so is no body at all.
	if !decodeJSON(w, r, &body) {
		return
	}
	var theme string
	if json.Unmarshal(body.Theme, &theme) != nil || !user.Theme(theme).Valid() {
		Error(w, http.StatusBadRequest, "invalid_theme", user.ErrInvalidTheme.Error())
		return
	}
	if err := s.users.SetTheme(r.Context(), a.UserID, user.Theme(theme)); err != nil {
		handleError(w, err)
		return
	}
	u, err := s.users.GetByID(r.Context(), a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, s.meView(r.Context(), u))
}

// verifyOwnPassword checks the password a signed-in person types to prove it is
// them: the Account page's change form and POST /me/reauth share it, and so
// share the budget. It answers the refusal itself and returns false; on
// success it returns the stored hash the password was checked against.
//
// Guessing it from a held session is throttled like guessing it at sign-in:
// per user, failures only, and an over-budget caller waits rather than being
// refused before the check, so the right password always works and nothing
// here can keep somebody out of their own account. See handleLocalLogin for the
// reasoning behind that ordering.
func (s *Server) verifyOwnPassword(w http.ResponseWriter, r *http.Request, id uuid.UUID, email, password string) (string, bool) {
	throttleKey := "change-password:" + id.String()
	s.tarpitIfExceeded(r.Context(), throttleKey)
	u, err := s.users.VerifyPassword(r.Context(), email, password)
	if err != nil {
		if r.Context().Err() != nil && errors.Is(err, context.Canceled) {
			return "", false // it hung up before the password was checked
		}
		if errors.Is(err, user.ErrBusy) {
			passwordCheckBusy(w)
			return "", false // not a failed attempt: no password was checked
		}
		if !allowOrRefuse(r.Context(), w, s.loginLimiter, throttleKey) {
			return "", false
		}
		// 400, not 401 (#555): the session is good and a field in the body is
		// wrong. The web client treats any 401 as an expired session and signs
		// the person out, so a mistyped current password ended their session.
		Error(w, http.StatusBadRequest, "invalid_current_password", "current password is incorrect")
		return "", false
	}
	return u.PasswordHash, true
}

// PATCH /api/v1/me/password
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
		// Deprecated: the original name for NewPassword. Kept so an API
		// consumer using it is not broken by the rename; it is only honoured
		// when new_password is absent, and current_password is required
		// either way.
		Password string `json:"password"`
		// DisconnectApps ends the person's MCP connections in the same statement
		// as the new password. Absent means false, so a script written
		// before connections existed keeps its behaviour; the page sends true
		// by default, as a ticked box.
		DisconnectApps bool `json:"disconnect_apps"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	next := body.NewPassword
	if next == "" {
		next = body.Password
	}
	if err := user.ValidatePassword(next); err != nil {
		Error(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	// The current password, checked.
	//
	// It was not asked for at all: a session cookie was the whole of it. So
	// anyone who got hold of a session — a shared machine left unlocked, a
	// stolen cookie — could set a new password, and the owner was locked out
	// of their own account permanently, because the change also revokes every
	// other session. The cost of asking is one field; the cost of not asking
	// is that a borrowed session becomes a taken account.
	//
	// The frontend's API client has sent current_password since it was
	// written. Nothing read it.
	u, err := s.users.GetByID(r.Context(), a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	// Read before the current password is checked and before anything is
	// written. Whether this change is a proof depends on it (provedByPassword),
	// and a read that fails must not be taken as "SAML off": that stamps a fresh
	// proof for an account sign-in would refuse a password. A fault answers 500
	// with nothing changed: not the password, not the hash an upgrade would
	// rewrite (verifyOwnPassword can), not the wrong-password budget.
	samlOn, err := s.adminSvc.ReadSAMLEnabled(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	verified, ok := s.verifyOwnPassword(w, r, a.UserID, u.Email, body.CurrentPassword)
	if !ok {
		return
	}
	// The administrator who set this password knows it, so keeping it would
	// satisfy the requirement and change nothing. Checked only after the current
	// password, so the answer confirms no guess.
	if u.MustChangePassword && next == body.CurrentPassword {
		Error(w, http.StatusBadRequest, "password_unchanged", "choose a password different from the temporary one")
		return
	}

	// The session the request was authenticated with, as it loaded.
	current, _ := s.sessions.Get(r, auth.SessionName)
	prev, _ := current.Values[auth.SessionDataKey].(auth.SessionData)
	owedPasskey, heldPasskey := prev.PasskeyOwed, prev.PasskeyHeld

	// The statement ends every session of the account, this one included, and
	// writes only while the account still holds the hash just checked and the
	// epoch this session carries: a reset or any other recovery that landed
	// while this request was in flight wins, and this one changes nothing.
	// Changing your password is how you evict someone who has your old one, so
	// the other sessions must die — but signing yourself out of the tab you
	// just used to do it is a bug, not security: the caller is given a new
	// session under the epoch the change produced.
	//
	// The asking session's row is checked under the same lock (CallerSession): a
	// session the owner ended while this request was in flight writes nothing.
	epoch, err := s.users.SetPassword(r.Context(), a.UserID, next,
		user.PasswordProof{VerifiedHash: verified, SessionEpoch: prev.Epoch, CallerSession: current.ID}, body.DisconnectApps)
	switch {
	case errors.Is(err, user.ErrCurrentPasswordChanged):
		// 400 as for a wrong one (#555): the password typed is not the
		// account's password any more.
		Error(w, http.StatusBadRequest, "invalid_current_password", "current password is incorrect")
		return
	case err != nil:
		handleError(w, err)
		return
	}
	sd := auth.SessionData{
		UserID:         a.UserID,
		Role:           a.Role,
		MFAPassed:      a.MFAPassed,
		FactorVerified: a.FactorVerified,
		// The current password was just checked: a proof (C-02), where sign-in
		// would accept that password (samlOn, read above). Where it would not
		// (SAML is required for this role) the password is no more a proof here
		// than at POST /me/reauth, and the earlier one is carried.
		ProvedAt: provedByPassword(u, samlOn, prev.ProvedAt, time.Now()),
		// Carried: the proof of the factor the session holds is not lost by
		// changing the password (the restriction reads it at load).
		ProvedWith: prev.ProvedWith,
		// Carried, or a session that owes a passkey could change its password
		// and then pass MFA with a TOTP code (#616c).
		PasskeyOwed: owedPasskey,
		PasskeyHeld: heldPasskey,
	}
	// Only a session that owed the change can get here without having passed
	// MFA (RequireMFAOrPasswordChange), and it still owes the enrolment or the
	// key. It keeps the deadline its sign-in gave, as afterTOTPFields does (#452): a
	// change that minted a fresh one would be a way to hold a pending session
	// open indefinitely.
	if !sd.MFAPassed {
		sd.PendingUntil = prev.PendingUntil
	}
	// The change ended every session, this one included, so the new one is
	// minted fresh (startFreshSession), not as a re-mint of a row that is gone.
	if err := s.startFreshSession(w, r, sd, epoch); err != nil {
		handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// provedByPassword is the ProvedAt after a correct password: now where sign-in
// would accept a password for the account, otherwise the earlier value.
func provedByPassword(u user.User, samlEnabled bool, earlier, now time.Time) time.Time {
	if user.IsLocalAuthAllowed(u, samlEnabled) {
		return now
	}
	return earlier
}

// POST /api/v1/me/mfa/enroll
func (s *Server) handleMFAEnrollStart(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	// This route sits outside RequireMFA so a user compelled to enrol can
	// finish. That makes it reachable with a session that has NOT passed the
	// MFA challenge, so re-enrolment of an already-protected account is only
	// permitted once this session has proved a factor — otherwise a password
	// alone would be enough to replace the victim's authenticator.
	// FactorVerified, not MFAPassed: a login that owed nothing has MFAPassed
	// without having proved anything (#333).
	//
	// The secret is minted but NOT written to the user row. Writing it there
	// overwrote the authenticator the user was still relying on, while
	// MFAEnabled stayed true — so opening this screen and closing it locked
	// them out, and an administrator reset was the only way back. It is staged
	// in the session and becomes the user's only once they prove possession by
	// confirming a code from it.
	// Asked through the shared guard, not GenerateMFASecret's own check.
	//
	// That check reads u.MFAEnabled, which is the TOTP column. It was a
	// complete answer to "does this account already have a second factor"
	// while TOTP was the only kind. Passkeys made it a partial one: an
	// account protected by a passkey and no TOTP reads MFAEnabled false, so
	// a session holding only the password could enrol its own authenticator
	// here and walk through the very gate the passkey was protecting.
	//
	// The guard asks about both kinds. Adding a second sort of factor without
	// widening every question that means "has a factor" is how one door gets
	// locked and the one beside it does not.
	if !s.requireFactorOrFirstEnrolment(w, r) {
		return
	}
	secret, qrURL, err := s.users.GenerateMFASecret(r.Context(), a.UserID, s.cfg.BaseURL, a.FactorVerified)
	if err != nil {
		if errors.Is(err, user.ErrMFAAlreadyEnrolled) {
			Error(w, http.StatusForbidden, "mfa_already_enrolled",
				"MFA is already enabled. Verify with your current authenticator before enrolling a new one, or ask an administrator to reset it.")
			return
		}
		handleError(w, err)
		return
	}
	// Render the otpauth:// URL as a QR code PNG encoded as a data URL so the
	// client can render it inline — never sending the secret to a third party.
	png, err := qrcode.Encode(qrURL, qrcode.Medium, 256)
	if err != nil {
		handleError(w, err)
		return
	}
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	sd.PendingMFASecret = secret
	if err := s.writeSession(w, r, sd); err != nil {
		handleError(w, err)
		return
	}

	qrDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	JSON(w, http.StatusOK, map[string]string{
		"secret":      secret,
		"qr_url":      qrURL,
		"qr_data_url": qrDataURL,
	})
}

// POST /api/v1/me/mfa/enroll/confirm
//
// Body: {"code", "disconnect_other_sessions", "disconnect_apps"}; both boxes are
// optional and default to unticked. Answers 200 with what the change did (S1
// cases F and 1, 2): the caller keeps access and is handed a session that
// proves the new secret.
func (s *Server) handleMFAEnrollConfirm(w http.ResponseWriter, r *http.Request) {
	// Re-checked here, not just at /mfa/enroll: that call staged a secret at
	// a moment the account happened to be unprotected, and this one decides
	// whether to adopt it. Without re-running the guard, an attacker who
	// staged a secret while the account was still unprotected could confirm
	// it later — even after the legitimate owner finished their own
	// enrolment in the meantime — and silently overwrite it. See #327;
	// register/finish has carried the equivalent re-check for passkeys
	// since #307 item 3.
	if !s.requireFactorOrFirstEnrolment(w, r) {
		return
	}
	a := authmw.GetActor(r)
	var body struct {
		Code                    string `json:"code"`
		DisconnectOtherSessions bool   `json:"disconnect_other_sessions"`
		DisconnectApps          bool   `json:"disconnect_apps"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// Only a replacement of an authenticator the account already has may end
	// other sessions. Refused before anything is written: a first factor, or a
	// later add by a session that proved a passkey, ends none.
	if body.DisconnectOtherSessions {
		u, err := s.users.GetByID(r.Context(), a.UserID)
		if err != nil {
			handleError(w, err)
			return
		}
		if !a.FactorVerified || !u.MFAEnabled {
			Error(w, http.StatusBadRequest, "bad_request",
				"signing out other sessions applies only when you replace your authenticator app. "+
					"Adding a second factor ends no other sessions.")
			return
		}
	}
	// Same durable budget as verification, and spent the same way: before the
	// code is checked, so concurrent attempts cannot all pass an unchanged
	// count.
	if err := s.users.ClaimMFAAttempt(r.Context(), a.UserID); err != nil {
		var locked *user.MFALockedError
		if errors.As(err, &locked) {
			tooManyAttempts(w, locked.RetryAfter)
			return
		}
		handleError(w, err)
		return
	}
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)

	// sd.Epoch: the write is refused (401 session_ended, nothing written) when
	// a recovery of the account landed after this request was authenticated.
	// The replacement is a FactorVerified caller: allowReplace is what it proved.
	ends := user.FactorChangeEnds{OtherSessions: body.DisconnectOtherSessions, Apps: body.DisconnectApps}
	res, err := s.users.ConfirmMFAEnrollmentChange(r.Context(), a.UserID, sd.PendingMFASecret, body.Code,
		a.FactorVerified, sd.Epoch, session.ID, ends)
	if err != nil {
		// Another confirm enrolled this account between the guard above and
		// the write (#338): the same refusal the guard gives, not a bad code.
		if errors.Is(err, user.ErrMFAAlreadyEnrolled) {
			Error(w, http.StatusForbidden, "mfa_required",
				"this account already has a second factor. Verify with it before adding or removing one, "+
					"or ask an administrator to reset it.")
			return
		}
		// What the person got wrong is a 400; a storage fault is the server's
		// and used to land here too, telling them their code was bad (#421).
		if errors.Is(err, user.ErrMFANotStarted) || errors.Is(err, user.ErrMFAInvalidCode) {
			Error(w, http.StatusBadRequest, "invalid_code", err.Error())
			return
		}
		handleError(w, err)
		return
	}
	if err := s.users.ClearMFAFailures(r.Context(), a.UserID); err != nil {
		handleError(w, err)
		return
	}
	// The caller proved the secret it has just adopted, so it keeps access (C-02:
	// an enrolment is not a fresh proof, and carries the earlier one). It is
	// handed a new session under the epoch the change left: the same one unless
	// the sessions box moved it.
	proved := "totp:" + auth.TOTPFingerprint(sd.PendingMFASecret)
	if err := s.reissueSession(w, r, afterTOTPEnrol(sd, a, proved), res.Epoch); err != nil {
		handleError(w, err)
		return
	}
	replaced := res.Replaced
	JSON(w, http.StatusOK, factorChangeAnswer{
		Replaced:         &replaced,
		SessionsEnded:    res.SessionsEnded,
		CallerRestricted: res.CallerRestricted,
	})
}
