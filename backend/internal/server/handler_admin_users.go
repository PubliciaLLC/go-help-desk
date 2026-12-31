package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Admin user management: listing, creation, profile edits, password reset.
//
// Split out of handler_admin.go, which had grown to 1,332 lines across twelve
// unrelated resources. Moved verbatim: no handler logic changed.

// ── Users ────────────────────────────────────────────────────────────────��───

// adminUserSummary is the list-view representation of a user for admins.
// It exposes disabled status and auth type without returning sensitive fields.
type adminUserSummary struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        user.Role `json:"role"`
	Disabled    bool      `json:"disabled"`
	AuthType    string    `json:"auth_type"` // "local", "saml", "oidc", "both" (local+saml), or "+"-joined ("local+oidc", "saml+oidc", "local+saml+oidc"); "service" for a service account
	// ServiceAccount: the identity an OAuth client acts as. Listed here so an
	// administrator can rename it, give it groups and switch it off, and
	// badged "Service" because it can never sign in.
	//
	// No appearance choice (#709) is shown here: it is the person's own, no
	// administrator route writes it, and an administrator has no use for it
	// (B-01, TestAdminUserView_HasNoTheme). GET /me carries it.
	ServiceAccount bool `json:"service_account"`
	MFAEnabled     bool `json:"mfa_enabled"`
	// DomainExempt: an administrator exempted from the allowed-domain list
	// (false for every other account). Only the administrator's views carry it:
	// the account's own view, the staff views and MCP do not.
	DomainExempt bool      `json:"domain_exempt"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// adminUserDetail extends the summary with group memberships.
type adminUserDetail struct {
	adminUserSummary
	HasPassword bool `json:"has_password"`
	// PasskeyCount lets the page tell "has a second factor" from "has TOTP":
	// MFAEnabled is the TOTP flag only, so a passkey-only account read as
	// having nothing to reset (#307).
	PasskeyCount int           `json:"passkey_count"`
	Groups       []group.Group `json:"groups"`
}

// authTypeOf names the ways an account can sign in, read off what it holds: a
// password hash, a SAML subject, an OIDC subject. One method is its own name;
// several are joined with "+" in that order. "both" is local plus SAML and
// keeps the meaning it has always had. An account with nothing yet reads
// "local", as before.
func authTypeOf(u user.User) string {
	// First, before anything is read off the row: a service account is none of
	// the sign-in methods below and never signs in (#420).
	if u.ServiceAccount {
		return "service"
	}
	var methods []string
	if u.PasswordHash != "" {
		methods = append(methods, "local")
	}
	if u.SAMLSubject != "" {
		methods = append(methods, "saml")
	}
	if u.OIDCSubject != "" {
		methods = append(methods, "oidc")
	}
	switch got := strings.Join(methods, "+"); got {
	case "":
		return "local"
	case "local+saml":
		return "both"
	default:
		return got
	}
}

func toAdminSummary(u user.User) adminUserSummary {
	return adminUserSummary{
		ID:             u.ID,
		Email:          u.Email,
		DisplayName:    u.DisplayName,
		Role:           u.Role,
		Disabled:       u.Disabled,
		AuthType:       authTypeOf(u),
		ServiceAccount: u.ServiceAccount,
		MFAEnabled:     u.MFAEnabled,
		DomainExempt:   u.ExemptFromDomainList(),
		CreatedAt:      u.CreatedAt,
		UpdatedAt:      u.UpdatedAt,
	}
}

// GET /admin/users is always paged (#449, C-14).
//
// It began as the newest 200 accounts in one call, ignoring every query
// parameter, and paging came in behind ?page= so that a client that never asked
// for it saw what it always saw. A key holding users:read could then read 200
// addresses in one request, so since 1.3.0 a request without page is page 1 at
// the default per_page, with X-Total-Count, and reads nothing else from the
// query: limit, offset, q and role did nothing before and still do nothing. A
// client that wants more asks for later pages, or for per_page up to 200.
const (
	usersDefaultPerPage = 50
	usersMaxPerPage     = 200
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("page") {
		r = r.Clone(r.Context())
		r.URL.RawQuery = "page=1"
	}
	s.handleListUsersPaged(w, r)
}

// boolFilter reads an optional true/false query value: "" is no filter (nil),
// "true" and "false" are the filter, anything else is not a value it accepts.
func boolFilter(v string) (*bool, bool) {
	switch v {
	case "":
		return nil, true
	case "true", "false":
		b := v == "true"
		return &b, true
	default:
		return nil, false
	}
}

// handleListUsersPaged answers a bare array with the number of matches in
// X-Total-Count so a client can show "n of N". A page past the end is an empty
// array, not an error.
func (s *Server) handleListUsersPaged(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 {
		Error(w, http.StatusBadRequest, "bad_request", "page must be a whole number, 1 or more")
		return
	}
	perPage := usersDefaultPerPage
	if v := q.Get("per_page"); v != "" {
		perPage, err = strconv.Atoi(v)
		if err != nil || perPage < 1 {
			Error(w, http.StatusBadRequest, "bad_request", "per_page must be a whole number, 1 or more")
			return
		}
		perPage = min(perPage, usersMaxPerPage)
	}
	role := q.Get("role")
	switch user.Role(role) {
	case "", user.RoleAdmin, user.RoleStaff, user.RoleUser:
	default:
		Error(w, http.StatusBadRequest, "bad_request", "role must be one of: admin, staff, user")
		return
	}

	// service_account=true is only service users, false only people, absent (or
	// empty) everyone. disabled=true is only disabled accounts, false only
	// enabled ones, absent everyone. Paged mode only, like q and role.
	serviceAccount, ok := boolFilter(q.Get("service_account"))
	if !ok {
		Error(w, http.StatusBadRequest, "bad_request", "service_account must be true or false")
		return
	}
	disabled, ok := boolFilter(q.Get("disabled"))
	if !ok {
		Error(w, http.StatusBadRequest, "bad_request", "disabled must be true or false")
		return
	}

	// The store takes an int32. A page number big enough to overflow it is
	// past the end of any table, so it gets the same empty answer.
	offset := math.MaxInt32
	if page-1 <= (math.MaxInt32-perPage)/perPage {
		offset = (page - 1) * perPage
	}
	users, total, err := s.users.SearchAdmin(r.Context(), role, strings.TrimSpace(q.Get("q")), serviceAccount, disabled, perPage, offset)
	if err != nil {
		handleError(w, err)
		return
	}
	out := make([]adminUserSummary, len(users))
	for i, u := range users {
		out[i] = toAdminSummary(u)
	}
	w.Header().Set("X-Total-Count", strconv.FormatInt(total, 10))
	JSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Role        string `json:"role"`
		Password    string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var actorID *uuid.UUID
	if actor := authmw.GetActor(r); actor != nil {
		actorID = &actor.UserID
	}
	u, err := s.users.CreateByAdmin(r.Context(), user.CreateUserInput{
		Email:       body.Email,
		DisplayName: body.DisplayName,
		Role:        user.Role(body.Role),
		Password:    body.Password,
	}, actorID)
	if err != nil {
		// A deleted account no longer holds its address here, so a taken
		// address is a live account. The sentinel's own text says "possibly a
		// deleted account", which is true for the paths that still refuse one.
		if errors.Is(err, user.ErrEmailTaken) {
			Error(w, http.StatusConflict, "email_taken", "an account with that email address already exists")
			return
		}
		handleError(w, err)
		return
	}
	JSON(w, http.StatusCreated, u)
}

func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid user ID")
		return
	}
	u, err := s.users.GetByIDAdmin(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	detail, err := s.adminUserDetailFor(r.Context(), u)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, detail)
}

// adminUserDetailFor is the one place the detail view is built, so GET and
// PATCH cannot disagree about what it carries (PATCH once answered
// passkey_count: 0 for every account).
func (s *Server) adminUserDetailFor(ctx context.Context, u user.User) (adminUserDetail, error) {
	groups, err := s.groups.ListGroupsForUser(ctx, u.ID)
	if err != nil {
		return adminUserDetail{}, err
	}
	passkeys, err := s.passkeyStore.CountForUser(ctx, u.ID)
	if err != nil {
		return adminUserDetail{}, err
	}
	return adminUserDetail{
		adminUserSummary: toAdminSummary(u),
		HasPassword:      u.PasswordHash != "",
		PasskeyCount:     int(passkeys),
		Groups:           groups,
	}, nil
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid user ID")
		return
	}
	var body struct {
		DisplayName *string `json:"display_name"`
		Email       *string `json:"email"`
		Role        *string `json:"role"`
		Disabled    *bool   `json:"disabled"`
		ResetMFA    bool    `json:"reset_mfa"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}

	// Every field is checked before the first write (#419). The steps below
	// each commit on their own, so a request refused halfway — a disable
	// followed by an email that does not parse — had already disabled the
	// account and ended its sessions, and still answered 400.
	//
	// Only a signed-in administrator gets this far. The router answers every
	// machine credential before the body is read, in this order: 403 forbidden
	// for one whose owner is not an administrator (a staff member's key, every
	// OAuth client: a service user is never an admin), then 403
	// insufficient_scope for an administrator's key without users:write (every
	// key the product can mint), then 403 session_required
	// (DenyMachineCredentials) for a stored legacy key that holds it. A
	// malformed body from one of them is never read.
	if body.Role != nil && !user.Role(*body.Role).Valid() {
		handleError(w, fmt.Errorf("%w: invalid role", user.ErrValidation))
		return
	}
	// An address that is invalid is refused unless it is the one the account
	// already holds: an account stored before addresses had to be ASCII must
	// still be renamed or given a new role. Decided below, once the account is
	// read, and still before the first write.
	var emailErr error
	if body.Email != nil {
		_, emailErr = user.ValidateEmail(*body.Email)
	}
	if body.DisplayName != nil {
		if _, err := user.ValidateDisplayName(*body.DisplayName); err != nil {
			handleError(w, err)
			return
		}
	}

	// A deleted account is not there to change. Asked before the first write
	// for the same reason as the validation above: the steps below would
	// otherwise reach the deleted row one at a time, applying some and then
	// answering 404 for the rest.
	target, err := s.users.GetByIDAdmin(r.Context(), id)
	if err != nil {
		if emailErr != nil {
			err = emailErr
		}
		handleError(w, err)
		return
	}
	emailUnchanged := body.Email != nil && strings.EqualFold(strings.TrimSpace(*body.Email), target.Email)
	if emailErr != nil && !emailUnchanged {
		handleError(w, emailErr)
		return
	}
	if target.DeletedAt != nil {
		handleError(w, fmt.Errorf("user %s: %w", id, user.ErrNotFound))
		return
	}

	// A service user follows its OAuth client (#434, Erik): it can be renamed
	// (the client takes the name), given groups, disabled, and set to staff or
	// user (Q2, 2026-10-13: "admin is never allowed"). Refused here, whole and
	// before the first write, because the page hiding the fields stops nobody
	// who sends the request: its address (made up, not for a person to
	// change), the admin role, and an MFA reset (for a factor it can never
	// hold; reset_mfa:false asks for nothing and is not refused). 409
	// service_account, as the delete refusal answers. Groups are not on this
	// route (group membership is).
	if target.ServiceAccount {
		var refused []string
		if body.Email != nil {
			refused = append(refused, "email")
		}
		if body.Role != nil && user.Role(*body.Role) == user.RoleAdmin {
			refused = append(refused, "role admin")
		}
		if body.ResetMFA {
			refused = append(refused, "reset_mfa")
		}
		if len(refused) > 0 {
			msg := "This is the service account for an OAuth client."
			if name, err := s.authStore.OAuthClientNameForUser(r.Context(), id); err == nil {
				msg = "This is the service account for OAuth client " + name + "."
			}
			Error(w, http.StatusConflict, "service_account", msg+" Only its name, groups, disabled state and a role of staff or user can be changed; refused: "+
				strings.Join(refused, ", ")+".")
			return
		}
	}

	// The two refusals that depend on what the database holds, asked now for
	// the same reason: an MFA reset followed by a refused demotion had already
	// cleared the factors, and a disable followed by a taken address had
	// already disabled the account. These are checks, not locks, so a request
	// that loses a race still reaches the guarded statements below, which
	// refuse on their own; this only closes the ordinary case.
	if target.Role == user.RoleAdmin && !target.Disabled &&
		((body.Disabled != nil && *body.Disabled) || (body.Role != nil && user.Role(*body.Role) != user.RoleAdmin)) {
		if err := s.users.CheckNotLastAdmin(r.Context(), id); err != nil {
			handleError(w, err)
			return
		}
	}
	if body.Email != nil && !emailUnchanged {
		addr, err := user.ValidateEmail(*body.Email)
		if err != nil {
			handleError(w, err)
			return
		}
		if addr != strings.ToLower(target.Email) {
			taken, err := s.users.EmailIsTaken(r.Context(), addr)
			if err != nil {
				handleError(w, err)
				return
			}
			if taken {
				handleError(w, user.ErrEmailTaken)
				return
			}
		}
	}

	// Not your own second factor (D3). The same bypass as removing your own
	// passkey through the admin route: adminRouter checks only MFAPassed, which
	// a session that owed no factor has without proving one, so this would clear
	// the account's factors around requireFactorOrFirstEnrolment. Refused whole
	// and before any write, like the other refusals here, and after the two that
	// depend on the database so that a request refused for those keeps its
	// answer (the last administrator is a 400 whether or not reset_mfa is set).
	// reset_mfa:false asks for nothing and is not refused.
	if actor := authmw.GetActor(r); body.ResetMFA && actor != nil && actor.UserID == id {
		Error(w, http.StatusConflict, "own_account", ownSecondFactorMessage)
		return
	}

	// A fresh proof for what changes who can sign in as this account or how
	// (C-02): a new role or address, an MFA reset, re-enabling. Not for a
	// rename and not for disabling, which only ever removes access. Asked last
	// of the refusals and before the first write, so a body that mixes a rename
	// with a role change does neither, and the request is never half done and
	// answered twice. The route has already refused a machine credential;
	// RecentAuthOrRefuse refuses one too, so this does not rest on it.
	roleChanges := body.Role != nil && user.Role(*body.Role) != target.Role
	reEnables := body.Disabled != nil && !*body.Disabled && target.Disabled
	if (roleChanges || (body.Email != nil && !emailUnchanged) || body.ResetMFA || reEnables) &&
		!authmw.RecentAuthOrRefuse(w, r, time.Now) {
		return
	}

	// Disable/enable toggle (processed before any profile update).
	if body.Disabled != nil {
		if *body.Disabled {
			// Disable refuses the last active administrator itself — the
			// check and the write are one statement, because asking first
			// and writing second lost the race to two parallel requests.
			if err := s.users.Disable(r.Context(), id, actorIDOf(r)); err != nil {
				handleError(w, err)
				return
			}
			// Disabling an account that keeps working until its cookie
			// expires is not disabling it. The statement already ended its
			// sessions with its connections; this is belt and braces.
			if err := s.sessions.DeleteForUser(r.Context(), id); err != nil {
				handleError(w, err)
				return
			}
		} else if reEnables {
			// Only what the proof check above was made for. Enable ran for any
			// disabled:false before, so a body that asked for nothing (the
			// account read as enabled) could still undo a disable that landed
			// between that read and this write, with no proof.
			if err := s.users.Enable(r.Context(), id); err != nil {
				handleError(w, err)
				return
			}
		}
	}

	// MFA reset (works regardless of disabled state).
	//
	// This deliberately does NOT force a password rotation. It briefly did, to
	// defend a chain where someone already holding the password burns the
	// victim's TOTP budget, waits for an administrator to clear MFA, and
	// enrols first. That chain is real but needs a targeted attacker who
	// already has valid credentials and is racing the victim; the ordinary
	// reason for a reset is a new phone. Making every routine reset also
	// require conveying a new password out of band was a large, permanent cost
	// for a rare one, so the requirement was removed. Password reset remains
	// available separately when an administrator judges it warranted.
	if body.ResetMFA {
		actor := authmw.GetActor(r)
		var actorID *uuid.UUID
		if actor != nil {
			actorID = &actor.UserID
		}
		if err := s.users.ResetMFA(r.Context(), id, actorID); err != nil {
			handleError(w, err)
			return
		}
		// Belt and braces. ResetMFA's statement (ClearFactors) already ended
		// this account's sessions in the same write, so this finds nothing to
		// delete today. It is kept because an existing session carries
		// MFAPassed=true and handleMFAEnrollStart passes that straight in as
		// allowReenroll, so whoever holds a cookie minted before the reset
		// could enrol their own authenticator afterwards, no password needed,
		// should ResetMFA ever stop ending sessions itself.
		if err := s.sessions.DeleteForUser(r.Context(), id); err != nil {
			handleError(w, err)
			return
		}
	}

	// Profile field updates.
	if body.DisplayName != nil || body.Email != nil || body.Role != nil {
		u, err := s.users.GetByIDAdmin(r.Context(), id)
		if err != nil {
			handleError(w, err)
			return
		}
		originalRole := u.Role
		if body.DisplayName != nil {
			u.DisplayName = *body.DisplayName
		}
		if body.Email != nil && !emailUnchanged {
			// Lowercased and trimmed, the same as Create, SAML and OIDC.
			// Without it an administrator who typed a capital letter stored
			// the address verbatim, and login — which lowercases before
			// looking up — could no longer find the account under either
			// spelling. The user was locked out and nothing said why.
			u.Email = strings.ToLower(strings.TrimSpace(*body.Email))
		}
		// A role change is its own operation, not part of the profile write.
		//
		// It revokes sessions, it is refused to machine credentials, and it
		// is the one that can leave an instance with no administrator — so it
		// goes through the statement that checks and writes together. Folding
		// it into the general update would put the guard back in front of the
		// write, which is where it lost.
		//
		// And only when the row the proof check was made on said the role
		// changes too (roleChanges): the second read can differ from the
		// first when another request lands between them, and a role written
		// because THIS read differed is a role nobody was asked to prove.
		roleChanged := roleChanges && user.Role(*body.Role) != originalRole
		if roleChanged {
			if err := s.users.SetRole(r.Context(), id, user.Role(*body.Role), actorIDOf(r)); err != nil {
				handleError(w, err)
				return
			}
			// And carried into the profile write below, which writes the role
			// column too.
			//
			// Without this the request undid itself: SetRole wrote the new
			// role and Update immediately wrote the old one back, so nobody
			// could be promoted or demoted — while the target was still
			// signed out for a change that did not happen. It answered 200
			// and the response carried the old role, which is the shape that
			// gets believed.
			u.Role = user.Role(*body.Role)

			// Revoked HERE, straight after the role is committed — not after
			// the profile write below.
			//
			// A session carries the role in its payload, so a demoted
			// administrator with a live cookie is still an administrator
			// until it is revoked. Doing that after the profile write meant
			// any failure in between — a blank display name, an email that
			// belongs to somebody else — left the demotion committed and the
			// session alive, answering 400. Retrying then saw the role
			// already changed, so roleChanged was false and it never revoked
			// at all: a demoted account kept full authority for the life of
			// the cookie, and could promote itself straight back.
			//
			// The order that survives a failure is: change the authority,
			// then revoke what was granted under the old one, then do the
			// cosmetic part. The role statement ends the sessions, and moves
			// the account's security epoch, in the transaction that ends the
			// connections; this delete repeats it and finds nothing.
			if err := s.sessions.DeleteForUser(r.Context(), id); err != nil {
				handleError(w, err)
				return
			}
		}
		// Only the address and the name. Update writes the whole row from
		// the copy read at the top of this handler, so a password set, an MFA
		// enrolment or another administrator's role change that landed in
		// between would be written back.
		if err := s.users.UpdateProfile(r.Context(), id, u.Email, u.DisplayName); err != nil {
			handleError(w, err)
			return
		}
	}

	// Re-fetch and return the updated detail view.
	u, err := s.users.GetByIDAdmin(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	detail, err := s.adminUserDetailFor(r.Context(), u)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, detail)
}

// isMachine reports whether an API key or OAuth client made this request.
func isMachine(r *http.Request) bool {
	a := authmw.GetActor(r)
	return a != nil && a.Machine
}

// ownPasswordMessage is what an administrator is told when they aim the admin
// password route at their own account.
const ownPasswordMessage = "Change your own password on the Account page. " +
	"If you do not have it, another administrator can set one, or unlock can on the server."

func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid user ID")
		return
	}
	var body struct {
		NewPassword string `json:"new_password"`
		// Also revoke every API key the account owns (#450). Off unless sent:
		// a reset is often a routine one, and a script's key is not the thing
		// being fixed. Someone resetting because a credential leaked ticks it.
		RevokeAPIKeys bool `json:"revoke_api_keys"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// The body is decoded and checked before the account is looked at (#419).
	// The machine check below reads the target, so with it first an API key
	// was told 404 or 403 before its password was ever validated, while a
	// session reached the password check first and got a 400.
	if err := user.CheckNewPassword(body.NewPassword); err != nil {
		handleError(w, err)
		return
	}
	actor := authmw.GetActor(r)
	var actorID *uuid.UUID
	if actor != nil {
		actorID = &actor.UserID
		// One's own password is changed on the Account page, which asks for
		// the current one. This route does not, so it is for other accounts.
		if actor.UserID == id {
			Error(w, http.StatusConflict, "own_account", ownPasswordMessage)
			return
		}
	}
	// The keys, when asked, go in the reset's own transaction: all or nothing
	// with the password, the sessions and the connections. A key minted by a
	// request in flight from the account's old session is refused by its own
	// insert (the epoch), so nothing the reset promised to remove outlives it.
	if err := s.users.AdminResetPassword(r.Context(), id, body.NewPassword, actorID, body.RevokeAPIKeys); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid user ID")
		return
	}
	// A service user is deleted by deleting its OAuth client. Deleting it alone
	// would leave the client listed and permanently dead, so say so, naming it.
	if u, err := s.users.GetByIDAdmin(r.Context(), id); err == nil && u.ServiceAccount {
		msg := "This is the service account for an OAuth client. Delete the client instead."
		if name, err := s.authStore.OAuthClientNameForUser(r.Context(), id); err == nil {
			msg = "This is the service account for OAuth client " + name + ". Delete the client instead."
		}
		Error(w, http.StatusConflict, "service_account", msg)
		return
	}
	// SoftDelete refuses the last active administrator itself: setup does not
	// reopen, so the instance would be left with no way in at all.
	if err := s.users.SoftDelete(r.Context(), id, actorIDOf(r)); err != nil {
		handleError(w, err)
		return
	}
	// SoftDelete is an UPDATE, so the sessions table's ON DELETE CASCADE never
	// fires and the deleted user's sessions would outlive them.
	if err := s.sessions.DeleteForUser(r.Context(), id); err != nil {
		handleError(w, err)
		return
	}
	// And their open tickets go back in the queue.
	//
	// The assignee column kept pointing at the soft-deleted row, which no
	// longer appears in the user list — so the ticket showed as "Unassigned"
	// on the page, was NOT in the unassigned queue because the column was not
	// null, and was in nobody's "assigned to me". It sat in the gap between
	// the two lists with nothing to prompt anyone to pick it up. Disabling an
	// account does not have this problem, because a disabled user is still in
	// the list.
	//
	// Not fatal if it fails: the account is already gone and refusing the
	// request now would leave the caller unsure whether it worked. Logged
	// instead, with the count, because an administrator watching a departure
	// wants to know how many tickets just landed back in the queue.
	actor := authmw.GetActor(r)
	var actorID uuid.UUID
	if actor != nil {
		actorID = actor.UserID
	}
	moved, err := s.tickets.UnassignForUser(r.Context(), actorID, id)
	if err != nil {
		slog.ErrorContext(r.Context(), "could not unassign the deleted user's tickets",
			"user_id", id, "error", err)
	} else if moved > 0 {
		slog.InfoContext(r.Context(), "returned the deleted user's open tickets to the queue",
			"user_id", id, "tickets", moved)
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/v1/staff — the staff directory: who work can be given to, and who it
// has been given to.
//
// Staff-readable on purpose, and deliberately narrow: an id and a display
// name, which is what assigning a ticket needs and what staff already see on
// every ticket they can read. No email, no role, no login state — that is the
// administrator's view and it stays there. It names staff and administrators
// (disabled ones too) and whoever currently holds a ticket, and no other
// requester: a requester's name reaches staff on the ticket that is about them,
// and anything else that has to name one asks GET /users/lookup?id= (a session)
// or GET /admin/users (administrators). See user.Service.ListStaffNames.
func (s *Server) handleListAssignableStaff(w http.ResponseWriter, r *http.Request) {
	staff, err := s.users.ListStaffNames(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	if staff == nil {
		staff = []user.AssignableStaff{}
	}
	JSON(w, http.StatusOK, staff)
}

// The requester picker's floor (#444). A query shorter than this is refused
// rather than answered, and a broad one gets at most ten (the ceiling is the
// query's own LIMIT), so the lookup is a way to find a person and not a way to
// list everyone.
const userLookupMinQuery = 2

// userLookupHit is all the picker draws: who, and the address a typed
// reporter_email would have been.
type userLookupHit struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

// GET /api/v1/users/lookup?q= — find accounts to file a ticket for.
// GET /api/v1/users/lookup?id= — the same lookup for one account.
//
// Staff and administrators in a signed-in session only: an API key or OAuth
// client is refused whatever scopes it holds (#290, no user lookup for
// machine credentials; an administrator's key reads accounts with GET
// /admin/users?page=1&q=). Any role of account can be a requester, so unlike
// /staff it is not limited to staff; unlike /admin/users it returns three
// fields, never pages, and never answers a short query. Service identities,
// deleted accounts and disabled accounts are not found.
func (s *Server) handleLookupUsers(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("id") {
		s.handleLookupUserByID(w, r)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) < userLookupMinQuery {
		Error(w, http.StatusBadRequest, "bad_request",
			fmt.Sprintf("q must be at least %d characters", userLookupMinQuery))
		return
	}
	// One bounded read: disabled, deleted and service accounts are excluded by
	// the query, which also caps the answer at ten.
	users, err := s.users.LookupRequesters(r.Context(), q)
	if err != nil {
		handleError(w, err)
		return
	}
	out := make([]userLookupHit, 0, len(users))
	for _, u := range users {
		out = append(out, userLookupHit{ID: u.ID, DisplayName: u.DisplayName, Email: u.Email})
	}
	JSON(w, http.StatusOK, out)
}

// handleLookupUserByID answers ?id=: one account as a bare userLookupHit, for
// the ticket list's requester chip, which holds only an id after a reload. It
// is the same lookup as ?q= (same route, so the same session-only and role
// rules) and leaves out the same accounts. An unknown id and an excluded
// account get one fixed 404, not handleError's, whose text repeats the id and
// would let a caller tell the two apart from the wording of the refusal.
func (s *Server) handleLookupUserByID(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Has("q") {
		Error(w, http.StatusBadRequest, "bad_request", "give id or q, not both")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(query.Get("id")))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "id must be a UUID")
		return
	}
	u, err := s.users.LookupRequesterByID(r.Context(), id)
	if errors.Is(err, user.ErrNotFound) {
		Error(w, http.StatusNotFound, "not_found", "no such account")
		return
	}
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, userLookupHit{ID: u.ID, DisplayName: u.DisplayName, Email: u.Email})
}
