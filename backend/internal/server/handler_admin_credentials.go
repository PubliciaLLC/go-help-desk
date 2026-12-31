package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/publiciallc/go-help-desk/backend/internal/safehttp"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// Admin machine credentials: API keys, OAuth clients and webhooks.
//
// Split out of handler_admin.go, which had grown to 1,332 lines across twelve
// unrelated resources. Moved verbatim: no handler logic changed.

// ── API Keys ─────────────────────────────────────────────────────────────────

// Who may see and revoke which keys (Erik, 2026-10-13, see #466, and narrowed
// the same day): an administrator signed in through the browser sees and
// revokes every key, with its owner shown. An API key sees and revokes only
// itself: not its owner's other keys, and not anyone else's. The distinction
// is the credential, not the role: a key held by an administrator is still a
// key, and a leaked one must not be able to revoke the owner's other keys,
// which are what would let them recover.
func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	var only *uuid.UUID
	if a.Machine {
		only = &a.APIKeyID
	}
	keys, err := s.authStore.ListWithOwner(r.Context(), only)
	if err != nil {
		handleError(w, err)
		return
	}
	// Marked so an administrator can find the keys worth rotating (#450).
	years := s.adminSvc.APIKeyMaxLifetimeYears(r.Context())
	now := time.Now()
	type view struct {
		auth.APIKeyWithOwner
		BeyondLimit bool `json:"beyond_limit"`
	}
	out := make([]view, len(keys))
	for i, k := range keys {
		out[i] = view{k, beyondLimit(years, k.ExpiresAt, now)}
	}
	JSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	var body struct {
		Name      string     `json:"name"`
		Scopes    []string   `json:"scopes"`
		ExpiresAt *string    `json:"expires_at"`
		UserID    *uuid.UUID `json:"user_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// First, as on the OAuth client route: a body wrong in two ways gets the
	// same answer from every route that makes a credential.
	name, ok := validateCredentialName(body.Name)
	if !ok {
		invalidName(w)
		return
	}

	// The key's owner is the caller unless an administrator names someone else
	// (#450). Only a signed-in person reaches this route (see routes.go), so
	// there is no machine credential to guard against here.
	owner := ownerOfKey{id: a.UserID, role: a.Role}
	if body.UserID != nil && *body.UserID != a.UserID {
		target, err := s.users.GetByIDAdmin(r.Context(), *body.UserID)
		if err != nil {
			handleError(w, err)
			return
		}
		if target.DeletedAt != nil {
			handleError(w, fmt.Errorf("user %s: %w", target.ID, user.ErrNotFound))
			return
		}
		// Who may own a key (Erik, 2026-10-16): staff, and the administrator
		// themselves. Judged before the scopes, so the refusal says the real
		// reason. A service account is an OAuth client's identity and has its
		// own credential; a requester never holds a key; and issuing for
		// another administrator is a second administrator's credential minted
		// by the first.
		switch {
		case target.ServiceAccount:
			Error(w, http.StatusBadRequest, "service_account_cannot_own_key",
				"a service account (an OAuth client's identity) cannot own an API key")
			return
		case target.Role == user.RoleUser:
			Error(w, http.StatusBadRequest, "requester_cannot_own_key", "a requester cannot own an API key")
			return
		case target.Role == user.RoleAdmin:
			Error(w, http.StatusBadRequest, "cannot_issue_for_administrator",
				"a key can be issued on behalf of a staff member, or for yourself, but not for another administrator")
			return
		}
		// A disabled account's keys are refused on every request, so the key
		// would be issued dead. Better said now than discovered by the person
		// it was issued for.
		if target.Disabled {
			Error(w, http.StatusBadRequest, "user_disabled", "that account is disabled; enable it before issuing it a key")
			return
		}
		owner = ownerOfKey{id: target.ID, role: target.Role}
	}

	scopes, ok := checkKeyScopes(w, body.Scopes, owner.role)
	if !ok {
		return
	}
	expiresAt, ok := s.checkKeyExpiry(w, r.Context(), body.ExpiresAt)
	if !ok {
		return
	}
	s.issueAPIKey(w, r, owner, name, scopes, expiresAt)
}

// ownerOfKey is who a key will act as. The role is what limits its scopes.
type ownerOfKey struct {
	id   uuid.UUID
	role user.Role
}

// maxCredentialNameRunes is how long a key's or client's name may be.
// Counted in characters, not bytes: a name in any script gets the same room.
const maxCredentialNameRunes = 100

// validateCredentialName is the one rule for what a credential is called (C-13):
// trimmed, one to maxCredentialNameRunes characters, and nothing that does not
// print as itself anywhere: no control character (a newline or an escape
// sequence is a line of forged log or a mangled terminal for whoever lists
// it), no format character (a right-to-left override makes "backup\u202Eyek-nimda"
// read as something else in a list; a zero-width space makes a name that looks
// empty), and no line or paragraph separator. It returns the name to store.
func validateCredentialName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	// A cheap bound first: a megabyte of name is refused without being walked.
	if name == "" || len(name) > maxCredentialNameRunes*utf8.UTFMax {
		return "", false
	}
	if utf8.RuneCountInString(name) > maxCredentialNameRunes {
		return "", false
	}
	if strings.IndexFunc(name, unprintableInName) >= 0 {
		return "", false
	}
	return name, true
}

// unprintableInName is the characters a credential name may not hold: Cc
// (controls), Cf (format: bidi overrides and isolates, zero-width characters,
// the byte order mark) and Zl, Zp (U+2028, U+2029). A name made only of them is
// empty after the trim, so it is refused with the rest.
func unprintableInName(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
}

// invalidName writes the refusal validateCredentialName's callers share.
func invalidName(w http.ResponseWriter) {
	Error(w, http.StatusBadRequest, "invalid_name",
		"name must be 1 to "+strconv.Itoa(maxCredentialNameRunes)+" characters, with no control, invisible or direction-changing characters")
}

// dedupeScopes drops repeats, keeping the first of each and the order given. A
// scope listed twice is stored twice and shown twice, and means nothing more.
func dedupeScopes(scopes []string) []string {
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// checkKeyScopes validates the scopes both key-creating routes accept, writing
// the refusal and returning false when they are not acceptable. It returns the
// list to store: the one given, without repeats.
func checkKeyScopes(w http.ResponseWriter, scopes []string, ownerRole user.Role) ([]string, bool) {
	scopes = dedupeScopes(scopes)
	// Required, not defaulted. With deny-by-default an empty list produces a
	// credential that can do nothing, and the caller would not find out until
	// the integration started returning 403. Omitting the field used to reach
	// the database as NULL and come back as an opaque 500 — on the exact call
	// the upgrade notes tell every operator to make.
	if len(scopes) == 0 {
		Error(w, http.StatusBadRequest, "scopes_required",
			"scopes is required: a credential with no scopes is refused on every route. "+
				"See GET /api/v1/admin/scopes for the available scopes.")
		return nil, false
	}
	// Reject unknown scopes at creation. Unrecognised entries are ignored at
	// enforcement time, so without this a typo produces a credential that
	// looks restricted, is accepted, and quietly grants less than intended.
	if err := auth.ValidateScopes(scopes); err != nil {
		Error(w, http.StatusBadRequest, "invalid_scope", err.Error())
		return nil, false
	}
	// A key acts at its owner's role, so a scope that role has no route for
	// can only mislead: it looks like access the key does not have (#450).
	// Checked against the owner, not the caller: an administrator issuing a
	// key for a requester is limited by what a requester can do.
	if err := auth.WithinRole(string(ownerRole), scopes); err != nil {
		Error(w, http.StatusBadRequest, "invalid_scope", err.Error())
		return nil, false
	}
	return scopes, true
}

// checkKeyExpiry validates the expiry both routes accept: readable, in the
// future, present when a limit applies, and within it. nil means no expiry.
func (s *Server) checkKeyExpiry(w http.ResponseWriter, ctx context.Context, expiresAt *string) (*time.Time, bool) {
	// The expiry was decoded and then dropped on the floor: the field was
	// read off the request, never copied onto the key, and the key never
	// expired. The middleware honours ExpiresAt, the client type declares it,
	// and the admin page has an "Expires" column that could therefore never
	// be filled. Create a key with a date in 2020 and it worked — which is
	// precisely the person this bites, somebody putting an expiry on a
	// script's credential.
	//
	// Refused rather than ignored when it cannot be read, and refused when it
	// is already past: a credential that expires before it is issued is a
	// request nobody means, and silently issuing a working key for it is how
	// this defect looked from outside.
	//
	// And capped (Erik, 2026-10-16): every key lives at most
	// api_key_max_lifetime_years (2 unless an administrator says otherwise),
	// and with a cap the expiry is required. Checked here, when the key is
	// made, and never when it is used: lowering the limit does not break a key
	// that exists.
	// Read with the erroring reader: a fault answers 500 and makes no key. The
	// default is longer than some limits an administrator can set, so a read
	// that failed is never taken as the default.
	years, err := s.adminSvc.ReadAPIKeyMaxLifetimeYears(ctx)
	if err != nil {
		handleError(w, err)
		return nil, false
	}
	if expiresAt == nil || strings.TrimSpace(*expiresAt) == "" {
		if years != admin.APIKeyNoLimit {
			Error(w, http.StatusBadRequest, "expires_at_required",
				"expires_at is required: an API key can live at most "+lifetimeWords(years)+". Use an RFC 3339 timestamp, for example 2027-01-31T00:00:00Z")
			return nil, false
		}
		return nil, true
	}
	at, err := time.Parse(time.RFC3339, *expiresAt)
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_expires_at",
			"expires_at must be an RFC 3339 timestamp, for example 2027-01-31T00:00:00Z")
		return nil, false
	}
	if !at.After(time.Now()) {
		Error(w, http.StatusBadRequest, "invalid_expires_at",
			"expires_at is in the past, so this credential would be refused on every request")
		return nil, false
	}
	if years != admin.APIKeyNoLimit && at.After(time.Now().AddDate(years, 0, 0)) {
		Error(w, http.StatusBadRequest, "expires_at_too_far",
			"expires_at is more than the longest an API key may live, "+lifetimeWords(years)+" from now")
		return nil, false
	}
	return &at, true
}

// lifetimeWords is "1 year" or "N years".
func lifetimeWords(years int) string {
	if years == 1 {
		return "1 year"
	}
	return strconv.Itoa(years) + " years"
}

// beyondLimit reports whether a key outlives the current maximum: no expiry at
// all, or one further off than the limit allows from now. Used only to mark
// keys in the lists so they can be rotated; the limit is not applied to a key
// that already exists.
func beyondLimit(years int, expiresAt *time.Time, now time.Time) bool {
	if years == admin.APIKeyNoLimit {
		return false
	}
	return expiresAt == nil || expiresAt.After(now.AddDate(years, 0, 0))
}

// askingEpoch is the security epoch of the session this request came with, for
// a write that hands out a way in and must not land after a recovery of the
// account (401 session_ended). Only session routes call it, each behind
// DenyMachineCredentials; the authentication middleware has already loaded
// this session, so the registry returns it. Were it missing, the epoch reads 0:
// that fails closed for an account a recovery has touched (its epoch is above
// 0) and lets through one that never was (0 equals 0), so it is not a refusal
// for every account.
func (s *Server) askingEpoch(r *http.Request) int64 {
	current, _ := s.sessions.Get(r, auth.SessionName)
	if current == nil {
		return 0
	}
	asking, _ := current.Values[auth.SessionDataKey].(auth.SessionData)
	return asking.Epoch
}

// issueAPIKey stores a validated key for owner, audits it, and answers 201 with
// the raw token, which is shown once and never again. name is the one
// validateCredentialName returned.
func (s *Server) issueAPIKey(w http.ResponseWriter, r *http.Request, owner ownerOfKey, name string, scopes []string, expiresAt *time.Time) {
	a := authmw.GetActor(r)
	raw, _, err := auth.GenerateToken()
	if err != nil {
		handleError(w, err)
		return
	}
	raw = "GHD_" + raw
	key := auth.APIKey{
		ID:          uuid.New(),
		Name:        name,
		HashedToken: auth.HashToken(raw),
		UserID:      owner.id,
		Scopes:      scopes,
		ExpiresAt:   expiresAt,
		CreatedAt:   time.Now(),
		CreatedBy:   &a.UserID,
	}
	// Only while the caller's account still has the security epoch of the
	// session asking: a recovery of it that landed after this request was
	// authenticated refuses the key (401 session_ended, nothing written), or
	// the key would outlive the recovery its session did not.
	if err := s.authStore.CreateAPIKeyFromSession(r.Context(), key, owner.role, s.askingEpoch(r)); err != nil {
		keyCreateError(w, err)
		return
	}
	s.auditAPIKey(r.Context(), a.UserID, "api_key_issued", key.ID, owner.id, scopes, expiresAt)
	// Return the raw token once — it will never be shown again.
	JSON(w, http.StatusCreated, map[string]any{
		"id":         key.ID,
		"token":      raw, // shown once
		"name":       key.Name,
		"expires_at": key.ExpiresAt,
		"user_id":    key.UserID,
		"created_by": key.CreatedBy,
	})
}

// keyCreateError answers a failed key insert. The insert refuses an owner who
// cannot hold a key (the owner's row is read inside it, FOR SHARE, so a
// disable, a delete or a role change that is racing the request has the last
// word), and refuses the 26th key. The handlers judge most of this first and
// say it more specifically; these are the answers for the ones that changed
// after they looked, and for the cap, which only the insert counts. The codes
// are the ones the handlers' own checks use.
func keyCreateError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrTooManyKeys):
		Error(w, http.StatusConflict, "too_many_keys",
			"Revoke a key before creating another; an account holds at most "+strconv.Itoa(auth.MaxKeysPerAccount)+".")
	case errors.Is(err, auth.ErrRequesterCannotOwnKey):
		Error(w, http.StatusBadRequest, "requester_cannot_own_key", "a requester cannot own an API key")
	case errors.Is(err, user.ErrUserDisabled):
		Error(w, http.StatusBadRequest, "user_disabled", "that account is disabled; enable it before issuing it a key")
	case errors.Is(err, user.ErrRoleChanged):
		Error(w, http.StatusConflict, "conflict", "the account changed (its role, most likely) while the key was being created; try again")
	default:
		handleError(w, err)
	}
}

// auditAPIKey records a key being issued or revoked (#450), for the caller's
// own keys and for other people's alike. on_behalf is the part worth reading
// later: an administrator acting on somebody else's account.
//
// Best effort, like user.Service.writeAuditEntry and for the same reason: the
// entry does not gate anything, and a key that was issued must not be reported
// as failed because the log table had a bad moment. It is detached from the
// request, though, so hanging up right after the key is written cannot be a
// way to leave no trace of having issued it. The name is left out: it is free
// text, and the audit view shows only what cannot carry personal data.
func (s *Server) auditAPIKey(reqCtx context.Context, actorID uuid.UUID, action string, keyID, ownerID uuid.UUID, scopes []string, expiresAt *time.Time) {
	if s.auditStore == nil {
		return
	}
	after := map[string]any{
		"owner_user_id": ownerID.String(),
		"on_behalf":     ownerID != actorID,
		"scopes":        strings.Join(scopes, ","),
	}
	if expiresAt != nil {
		after["expires_at"] = expiresAt.UTC().Format(time.RFC3339)
	}
	s.writeAudit(reqCtx, audit.Entry{
		ID: uuid.New(), ActorID: &actorID, EntityType: "api_key", EntityID: keyID,
		Action: action, After: after, CreatedAt: time.Now(),
	})
}

// writeAudit is the best-effort, detached audit write the key paths share.
// reqCtx is only the parent: context.WithoutCancel keeps its values and drops
// its cancellation, exactly as user.Service.ResetMFA does. Without it a caller
// who disconnects right after the change commits (pgx then reports "context
// canceled") would suppress the entry, which is the one thing the actor
// issuing a credential might want.
func (s *Server) writeAudit(reqCtx context.Context, e audit.Entry) {
	ctx := context.WithoutCancel(reqCtx)
	if err := s.auditStore.Create(ctx, e); err != nil {
		slog.ErrorContext(ctx, "writing audit entry failed", "entity_type", e.EntityType, "entity_id", e.EntityID, "action", e.Action, "error", err)
	}
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	// Not found rather than forbidden for a key that is someone else's: the
	// answer must not say which ids exist.
	if a := authmw.GetActor(r); a.Machine && id != a.APIKeyID {
		handleError(w, fmt.Errorf("API key %s: %w", id, auth.ErrNotFound))
		return
	}
	// The owner is read first so the audit entry can say whose key it was.
	rows, err := s.authStore.ListWithOwner(r.Context(), &id)
	if err != nil {
		handleError(w, err)
		return
	}
	if len(rows) == 0 {
		handleError(w, fmt.Errorf("API key %s: %w", id, auth.ErrNotFound))
		return
	}
	if err := s.authStore.Delete(r.Context(), id); err != nil {
		handleError(w, err)
		return
	}
	s.auditAPIKey(r.Context(), authmw.GetActor(r).UserID, "api_key_revoked", id, rows[0].UserID, rows[0].Scopes, rows[0].ExpiresAt)
	w.WriteHeader(http.StatusNoContent)
}

// handleListScopes returns the scope catalogue.
//
// Served rather than duplicated in the frontend so the picker cannot drift from
// what the server enforces: a scope the UI offers but the server rejects would
// produce a credential that fails at creation, and one the server knows but the
// UI omits would be silently unreachable.
func (s *Server) handleListScopes(w http.ResponseWriter, r *http.Request) {
	type scopeInfo struct {
		Scope    string `json:"scope"`
		Resource string `json:"resource"`
		Action   string `json:"action"`
	}
	all := auth.All()
	// ?role= narrows the list to what a key owned by that role may carry, for
	// the picker when issuing on someone's behalf (#450). Only the roles that
	// can own a key.
	if role := r.URL.Query().Get("role"); role != "" {
		if role != string(user.RoleAdmin) && role != string(user.RoleStaff) {
			Error(w, http.StatusBadRequest, "bad_request", "role must be admin or staff: no other role can own an API key")
			return
		}
		all = auth.ScopesForRole(role)
	}
	out := make([]scopeInfo, len(all))
	for i, sc := range all {
		out[i] = scopeInfo{Scope: sc.String(), Resource: sc.Resource, Action: string(sc.Action)}
	}
	JSON(w, http.StatusOK, out)
}

// ── OAuth Clients ────────────────────────────────────────────────────────────

// oauthClientView is a client as the admin page lists it: the client, the id of
// the service user it acts as (inside OAuthClient), and that user's groups,
// which are the client's ticket scope.
type oauthClientView struct {
	auth.OAuthClient
	Groups []auth.ClientGroup `json:"groups"`
}

func (s *Server) handleListOAuthClients(w http.ResponseWriter, r *http.Request) {
	clients, err := s.authStore.ListOAuthClients(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	// One query for every client's groups, not one per row.
	groups, err := s.authStore.ListOAuthClientGroups(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	out := make([]oauthClientView, len(clients))
	for i, c := range clients {
		out[i] = oauthClientView{OAuthClient: c, Groups: groups[c.ID]}
		if out[i].Groups == nil {
			out[i].Groups = []auth.ClientGroup{} // [] and not null: "no groups" is an answer
		}
	}
	JSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateOAuthClient(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	name, ok := validateCredentialName(body.Name)
	if !ok {
		invalidName(w)
		return
	}
	// Required for the same reason as on API keys: with deny-by-default an
	// empty list creates a client that can do nothing, and omitting the field
	// reached the database as NULL and returned an opaque 500. The client acts
	// as its service user, which is made staff (see CreateOAuthClient); same
	// ceiling as a key owned by staff (#450).
	scopes, ok := checkKeyScopes(w, body.Scopes, user.RoleStaff)
	if !ok {
		return
	}
	// Only a signed-in person reaches this route (routes.go): keys can't make
	// credentials, so there is no machine credential to compare scopes with.
	raw, hashed, err := auth.GenerateToken()
	if err != nil {
		handleError(w, err)
		return
	}
	clientIDRaw, _, err2 := auth.GenerateToken()
	if err2 != nil {
		handleError(w, err2)
		return
	}
	client := auth.OAuthClient{
		ID:           uuid.New(),
		ClientID:     clientIDRaw[:16],
		HashedSecret: hashed,
		Name:         name,
		Scopes:       scopes,
		CreatedAt:    time.Now(),
		UserID:       uuid.New(), // its service user, created in the same statement
	}
	// Only while the administrator's account still has the security epoch of
	// the session asking (askingEpoch): theirs, not the service user's, which
	// is made in the same statement.
	actor := authmw.GetActor(r).UserID
	if err := s.authStore.CreateOAuthClientFromSession(r.Context(), client, oauthClientCreatedEntry(actor, client), actor, s.askingEpoch(r)); err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusCreated, map[string]any{
		"id":            client.ID,
		"client_id":     client.ClientID,
		"client_secret": raw,
		"name":          client.Name,
		// The service user made with it (#420): the identity the client acts
		// as, listed on Admin -> Users, where it can be given groups.
		"user_id": client.UserID,
	})
}

// handleRotateOAuthClientSecret replaces a client's secret at once (#622, D15).
// The client id and service user stay the same; tokens issued under the old
// secret stop working because their version no longer matches (BearerAuth, D16).
func (s *Server) handleRotateOAuthClientSecret(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	raw, hashed, err := auth.GenerateToken()
	if err != nil {
		handleError(w, err)
		return
	}
	actor := authmw.GetActor(r).UserID
	var clientID string
	// Only while the administrator's account still has the security epoch of
	// the session asking (askingEpoch), checked before the client is read.
	if err := s.authStore.RotateOAuthClientSecretFromSession(r.Context(), id, hashed, actor, s.askingEpoch(r), func(before auth.OAuthClient) audit.Entry {
		clientID = before.ClientID
		return oauthClientRotatedEntry(actor, before)
	}); err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{
		"id":            id,
		"client_id":     clientID,
		"client_secret": raw,
	})
}

func (s *Server) handleDeleteOAuthClient(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	actor := authmw.GetActor(r).UserID
	if err := s.authStore.DeleteOAuthClientAudited(r.Context(), id, func(before auth.OAuthClient) audit.Entry {
		return oauthClientDeletedEntry(actor, before)
	}); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Webhooks ─────────────────────────────────────────────────────────────────

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	webhooks, err := s.authStore.ListWebhooks(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	full := !isMachine(r)
	out := make([]webhookView, len(webhooks)) // [] and not null: "no hooks" is an answer
	for i, wh := range webhooks {
		out[i] = newWebhookView(wh, full)
	}
	JSON(w, http.StatusOK, out)
}

// webhookView is a hook as every webhook response shows it: the stored hook's
// own JSON fields, plus url_masked. A Slack, Teams or Discord address is itself
// the credential (anyone holding it can post to the channel), so a key never
// reads it whole (C-08, DE-7): url is there for a signed-in session, which is
// what the Webhooks page shows an administrator, and absent otherwise. The
// outer URL field hides the embedded one of the same JSON name, and omitempty
// drops it when it is empty.
type webhookView struct {
	authstore.WebhookConfig
	URL       string `json:"url,omitempty"`
	URLMasked string `json:"url_masked"`
}

// newWebhookView builds the view; full says whether the caller may read the
// address. The secret is never in it: WebhookConfig does not marshal it.
func newWebhookView(wh authstore.WebhookConfig, full bool) webhookView {
	v := webhookView{WebhookConfig: wh, URLMasked: maskWebhookURL(wh.URL)}
	if full {
		v.URL = wh.URL
	}
	return v
}

// maskWebhookURL is what a key may read of an address: scheme, host and port,
// and "/…" when a path, query or fragment follows. Userinfo is dropped. An
// address that does not parse into a host says nothing at all, rather than
// echoing what it could not read.
func maskWebhookURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	masked := u.Scheme + "://" + u.Host
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		masked += "/…"
	}
	return masked
}

// minWebhookSecretRunes is the shortest signing secret a hook may be given:
// counted in characters, not bytes, so a passphrase in any script gets the same
// floor. A secret stored before the floor keeps working (the security warnings
// name it), and a blank one is not short: it clears (update) or means unsigned
// (create).
const minWebhookSecretRunes = 16

// checkWebhookSecret writes 400 secret_too_short and returns false for a
// non-blank secret under the floor.
func checkWebhookSecret(w http.ResponseWriter, secret string) bool {
	if secret != "" && utf8.RuneCountInString(secret) < minWebhookSecretRunes {
		Error(w, http.StatusBadRequest, "secret_too_short",
			"a signing secret must be at least "+strconv.Itoa(minWebhookSecretRunes)+" characters")
		return false
	}
	return true
}

// validPayloadFormat reports whether v is empty (defaults to raw) or one of
// notify.Formats. Checked here, before the row is written, so a typo is a
// 400 at the moment it's made rather than a constraint violation surfaced as
// a 500 — the CHECK on webhook_configs.payload_format is the last line of
// defense, not the first.
func validPayloadFormat(v string) bool {
	if v == "" {
		return true
	}
	return notify.Format(v).IsValid()
}

// checkEvents validates that events is not empty and every entry is a valid event.
// Empty list: 400 `missing_events`, with the existing message unchanged.
// Otherwise, the first invalid entry gets 400 `invalid_event_name`.
// Returns false after writing the error.
func checkEvents(w http.ResponseWriter, events []string) bool {
	if len(events) == 0 {
		Error(w, http.StatusBadRequest, "missing_events",
			"events is required: a webhook with no events is refused. "+
				"Provide at least one event type.")
		return false
	}
	for _, e := range events {
		if !notify.IsWebhookEvent(e) {
			eventList := make([]string, len(notify.WebhookEvents))
			for i, evt := range notify.WebhookEvents {
				eventList[i] = string(evt)
			}
			msg := fmt.Sprintf("unknown event %q: events must be \"*\" or any of: %s",
				e, strings.Join(eventList, ", "))
			Error(w, http.StatusBadRequest, "invalid_event_name", msg)
			return false
		}
	}
	return true
}

// maxFilterCTIIDs caps type_ids and item_ids. Each id is looked up one by one,
// so the list is what bounds the work a request can cause; no real hook names
// anywhere near this many.
const maxFilterCTIIDs = 200

// checkFilterTypesAndItems validates the type and item conditions (#631): the
// ids must exist, and (D37) must not contradict the conditions above them. A
// type outside the ticked categories, or an item outside the ticked types or
// categories, can never match a ticket (the conditions combine by AND), and a
// hook that can never fire is refused like the empty inverted filter is.
// Inactive types and items are accepted, as inactive categories are.
func (s *Server) checkFilterTypesAndItems(w http.ResponseWriter, ctx context.Context, f notification.WebhookFilter) bool {
	if len(f.TypeIDs) > maxFilterCTIIDs || len(f.ItemIDs) > maxFilterCTIIDs {
		Error(w, http.StatusBadRequest, "invalid_filter",
			fmt.Sprintf("type_ids and item_ids may each hold at most %d ids", maxFilterCTIIDs))
		return false
	}
	// category of each type seen, so an item's type is read once.
	typeCategory := make(map[uuid.UUID]uuid.UUID, len(f.TypeIDs))
	typeOf := func(id uuid.UUID) (uuid.UUID, bool, error) {
		if c, ok := typeCategory[id]; ok {
			return c, true, nil
		}
		t, err := s.categories.GetType(ctx, id)
		if errors.Is(err, category.ErrNotFound) {
			return uuid.Nil, false, nil
		}
		if err != nil {
			return uuid.Nil, false, err
		}
		typeCategory[id] = t.CategoryID
		return t.CategoryID, true, nil
	}
	ticked := func(list []uuid.UUID, id uuid.UUID) bool { return len(list) == 0 || slices.Contains(list, id) }

	for _, id := range f.TypeIDs {
		cat, ok, err := typeOf(id)
		if err != nil {
			handleError(w, err)
			return false
		}
		if !ok {
			Error(w, http.StatusBadRequest, "unknown_filter_type", "no type "+id.String())
			return false
		}
		if !ticked(f.CategoryIDs, cat) {
			Error(w, http.StatusBadRequest, "contradictory_filter",
				"type "+id.String()+" is not in any of the categories in the filter, so it could never match")
			return false
		}
	}
	for _, id := range f.ItemIDs {
		it, err := s.categories.GetItem(ctx, id)
		if errors.Is(err, category.ErrNotFound) {
			Error(w, http.StatusBadRequest, "unknown_filter_item", "no item "+id.String())
			return false
		}
		if err != nil {
			handleError(w, err)
			return false
		}
		cat, ok, err := typeOf(it.TypeID)
		if err != nil {
			handleError(w, err)
			return false
		}
		if !ticked(f.TypeIDs, it.TypeID) || (ok && !ticked(f.CategoryIDs, cat)) {
			Error(w, http.StatusBadRequest, "contradictory_filter",
				"item "+id.String()+" is not under any of the types or categories in the filter, so it could never match")
			return false
		}
	}
	return true
}

// checkFilter decodes and validates a webhook's ticket filter (#413). It
// writes the refusal and returns false when the filter is not acceptable. The
// checks run in this order and the first failure wins, so a refusal names one
// problem. Empty or absent lists are no condition, so only the ids that are
// present are looked up.
func (s *Server) checkFilter(w http.ResponseWriter, ctx context.Context, raw json.RawMessage) (notification.WebhookFilter, bool) {
	var f notification.WebhookFilter
	dec := json.NewDecoder(bytes.NewReader(raw))
	// An unknown key would be ignored, and an ignored key widens the hook: a
	// filter that names a type the server does not know would fire for every
	// ticket. Refusing it is the only honest answer.
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		Error(w, http.StatusBadRequest, "invalid_filter",
			"filter must be an object with category_ids, type_ids, item_ids, priorities, group_ids and invert")
		return notification.WebhookFilter{}, false
	}
	for _, p := range f.Priorities {
		if !ticket.Priority(p).Valid() {
			Error(w, http.StatusBadRequest, "invalid_filter_priority",
				fmt.Sprintf("unknown priority %q: priorities must be any of critical, high, medium, low", p))
			return notification.WebhookFilter{}, false
		}
	}
	// Inactive categories are accepted: a ticket in one still exists, and the
	// hook may be meant for it (#413).
	cats, err := s.categories.ListCategories(ctx, false)
	if err != nil {
		handleError(w, err)
		return notification.WebhookFilter{}, false
	}
	knownCats := make(map[uuid.UUID]bool, len(cats))
	for _, c := range cats {
		knownCats[c.ID] = true
	}
	for _, id := range f.CategoryIDs {
		if !knownCats[id] {
			Error(w, http.StatusBadRequest, "unknown_filter_category", "no category "+id.String())
			return notification.WebhookFilter{}, false
		}
	}
	groups, err := s.groups.List(ctx)
	if err != nil {
		handleError(w, err)
		return notification.WebhookFilter{}, false
	}
	knownGroups := make(map[uuid.UUID]bool, len(groups))
	for _, g := range groups {
		knownGroups[g.ID] = true
	}
	for _, id := range f.GroupIDs {
		if !knownGroups[id] {
			Error(w, http.StatusBadRequest, "unknown_filter_group", "no group "+id.String())
			return notification.WebhookFilter{}, false
		}
	}
	if !s.checkFilterTypesAndItems(w, ctx, f) {
		return notification.WebhookFilter{}, false
	}
	// Inverted with nothing to invert matches no ticket: a hook that can never
	// fire is a mistake to refuse, not to store.
	if f.Invert && f.IsEmpty() {
		Error(w, http.StatusBadRequest, "empty_inverted_filter",
			"invert needs at least one condition: an inverted empty filter matches no ticket")
		return notification.WebhookFilter{}, false
	}
	return f, true
}

// checkMessageLayouts decodes and validates a hook's message layouts (#697). It
// writes the refusal and returns false when they are not acceptable. null and {}
// give nil, which clears them. Strict like the filter: a key the server does not
// know would otherwise be ignored and the administrator would think it worked.
func checkMessageLayouts(w http.ResponseWriter, raw json.RawMessage) (notification.MessageLayouts, bool) {
	refuse := func(msg string) (notification.MessageLayouts, bool) {
		Error(w, http.StatusBadRequest, "invalid_message_layout", msg)
		return nil, false
	}
	var perEvent map[notification.EventType]json.RawMessage
	if err := json.Unmarshal(raw, &perEvent); err != nil {
		return refuse(`message_layouts must be an object that maps an event name to {"subject": true or false, "lines": [...]}`)
	}
	out := make(notification.MessageLayouts, len(perEvent))
	for e, v := range perEvent {
		var l notification.MessageLayout
		dec := json.NewDecoder(bytes.NewReader(v))
		dec.DisallowUnknownFields()
		if string(v) == "null" || dec.Decode(&l) != nil {
			return refuse(fmt.Sprintf(`message layout for %q must be {"subject": true or false, "lines": ["classification", ...]}`, e))
		}
		out[e] = l
	}
	if err := out.Validate(); err != nil {
		return refuse(err.Error())
	}
	if len(out) == 0 {
		return nil, true
	}
	return out, true
}

// messageFieldLabels are the names the admin page shows for each field.
var messageFieldLabels = map[notification.MessageField]string{
	notification.FieldClassification: "Category, type and item",
	notification.FieldHolder:         "Group and assignee",
	notification.FieldPriority:       "Priority",
	notification.FieldStatus:         "Status",
	notification.FieldChanges:        "Other changes",
	notification.FieldReply:          "Reply text",
}

// handleListMessageFields answers what a message layout may hold, so the page
// keeps no second copy: the fields in catalogue order, and for each webhook
// event the fields it offers and each chat format's default layout. Static, and
// readable by whoever may list webhooks.
func (s *Server) handleListMessageFields(w http.ResponseWriter, r *http.Request) {
	type field struct {
		Key   notification.MessageField `json:"key"`
		Label string                    `json:"label"`
	}
	type eventView struct {
		Offered  []notification.MessageField                  `json:"offered"`
		Defaults map[notify.Format]notification.MessageLayout `json:"defaults"`
	}
	fields := make([]field, 0, len(notification.CatalogueFields()))
	for _, f := range notification.CatalogueFields() {
		fields = append(fields, field{Key: f, Label: messageFieldLabels[f]})
	}
	events := make(map[notification.EventType]eventView, len(notification.WebhookEvents))
	for _, e := range notification.WebhookEvents {
		v := eventView{Offered: notification.OfferedFields(e), Defaults: map[notify.Format]notification.MessageLayout{}}
		for _, f := range []notify.Format{notify.FormatSlack, notify.FormatTeams, notify.FormatDiscord} {
			v.Defaults[f] = notify.DefaultLayout(f, e)
		}
		events[e] = v
	}
	JSON(w, http.StatusOK, map[string]any{"fields": fields, "events": events})
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	// A hook is a standing channel that sends ticket data out and outlives the
	// session or key that made it, so only a person makes one, and one who has
	// just proved it is them (C-08, owner decision 2026-11-26). The route says
	// the same (DenyMachineCredentials, RequireRecentAuth); asked again here so
	// the rule does not rest on the route table alone. A machine credential is
	// answered 403 session_required, a stale session 403 reauth_required.
	if !authmw.RecentAuthOrRefuse(w, r, time.Now) {
		return
	}
	var body struct {
		URL           string          `json:"url"`
		Events        []string        `json:"events"`
		Secret        string          `json:"secret"`
		PayloadFormat string          `json:"payload_format"`
		Enabled       *bool           `json:"enabled"`
		Filter        json.RawMessage `json:"filter"`
		// MessageLayouts: absent, null and {} all mean the format's defaults.
		MessageLayouts json.RawMessage `json:"message_layouts"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// A webhook subscription with zero events would silently never fire.
	// Require events to be present and non-empty.
	if !checkEvents(w, body.Events) {
		return
	}
	// Checked here so a bad target is reported when the form is saved. The
	// real boundary is the guarded dialer in notify — a name that passes now
	// can resolve somewhere else by delivery time.
	if err := safehttp.ValidateURL(body.URL); err != nil {
		Error(w, http.StatusBadRequest, "invalid_url", webhookURLRefusal(r.Context(), err))
		return
	}
	if !checkWebhookSecret(w, body.Secret) {
		return
	}
	if !validPayloadFormat(body.PayloadFormat) {
		Error(w, http.StatusBadRequest, "invalid_payload_format",
			"payload_format must be one of: raw, slack, teams, discord, jira")
		return
	}
	payloadFormat := body.PayloadFormat
	if payloadFormat == "" {
		payloadFormat = string(notify.FormatRaw)
	}
	// Absent, null and {} all mean no filter. Checked only when sent.
	var filter notification.WebhookFilter
	if len(body.Filter) > 0 {
		f, ok := s.checkFilter(w, r.Context(), body.Filter)
		if !ok {
			return
		}
		filter = f
	}
	var layouts notification.MessageLayouts
	if len(body.MessageLayouts) > 0 {
		l, ok := checkMessageLayouts(w, body.MessageLayouts)
		if !ok {
			return
		}
		layouts = l
	}
	// Omitted means enabled, which is what create always did. An explicit
	// false lets an operator save a hook before its receiver is ready.
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	wh := authstore.WebhookConfig{
		// No APIKeyID: only a session reaches here, and a hook made in a
		// session is tied to no key.
		ID:             uuid.New(),
		URL:            body.URL,
		Events:         body.Events,
		Secret:         body.Secret,
		Enabled:        enabled,
		CreatedAt:      time.Now(),
		PayloadFormat:  payloadFormat,
		Filter:         filter,
		MessageLayouts: layouts,
	}
	if err := s.authStore.CreateWebhookAudited(r.Context(), wh, webhookCreatedEntry(authmw.GetActor(r).UserID, wh)); err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusCreated, newWebhookView(wh, true))
}

// webhookPatch is a PATCH body that has been read and judged, ready to be laid
// on the hook as the database holds it. A nil field is one the request did not
// send.
type webhookPatch struct {
	url           *string
	events        []string
	secret        *string
	enabled       *bool
	payloadFormat *string
	filter        *notification.WebhookFilter
	// messageLayouts replaces the whole map; a pointer to nil clears it.
	messageLayouts *notification.MessageLayouts
}

// errNeedsProof is what applyTo answers when the edit would change the address
// or turn a switched-off hook back on and the session has no fresh proof. The
// handler turns it into the step-up refusal once the transaction has been
// rolled back.
var errNeedsProof = errors.New("this change to a webhook needs a fresh proof of identity")

// applyTo lays the patch on before, the hook as it is at the moment of the
// write (locked, so no other edit can change it until this one is done), and
// returns the hook to store. Both the merge and the step-up decision are made
// here, on that row, not on the copy the request read first: an edit that
// raced with a re-point must neither put the old address back nor skip the
// proof for a re-point that is only one against the newer row.
//
// A change of address is a re-point and needs fresh; one that resends the
// address the hook has is an ordinary edit and keeps the link to the key that
// made the hook (and so its pause). The comparison is on the raw string, so an
// equivalent spelling asks for proof: it can fail to spare a prompt but never
// lets a change through. A person who chooses the destination approves it, so
// a re-point unties the hook from the key (a hook a key made before 1.3.0 keeps
// that tie until here, or until it is re-approved).
//
// Turning a hook that is switched off back on needs fresh too: it re-opens the
// channel exactly as re-approving one does. Decided on the same locked row, so
// two edits that race cannot turn a hook on without a proof. Switching a hook
// off, or sending enabled:true for one that is on, asks for nothing.
func (p webhookPatch) applyTo(before authstore.WebhookConfig, fresh bool) (authstore.WebhookConfig, error) {
	after := before
	if p.url != nil && *p.url != before.URL {
		if !fresh {
			return authstore.WebhookConfig{}, errNeedsProof
		}
		after.URL = *p.url
		after.APIKeyID = nil
	}
	if p.events != nil {
		after.Events = p.events
	}
	if p.secret != nil {
		after.Secret = *p.secret
		after.SecretUnreadable = false
	} else if before.SecretUnreadable {
		// The stored secret cannot be read, so the hook is paused and its key is
		// unknown. Any other edit would be written on top of that: the admin is
		// asked for the secret, which also lifts the pause.
		return authstore.WebhookConfig{}, errSecretUnreadable
	}
	if p.enabled != nil {
		if *p.enabled && !before.Enabled && !fresh {
			return authstore.WebhookConfig{}, errNeedsProof
		}
		after.Enabled = *p.enabled
	}
	if p.payloadFormat != nil {
		after.PayloadFormat = *p.payloadFormat
		if after.PayloadFormat == "" {
			after.PayloadFormat = string(notify.FormatRaw)
		}
	}
	if p.filter != nil {
		after.Filter = *p.filter
	}
	// No proof for a layout, whatever it says: it opens no destination.
	if p.messageLayouts != nil {
		after.MessageLayouts = *p.messageLayouts
		after.LayoutsUnreadable = false
	}
	return after, nil
}

// refuseMachine answers 403 session_required and returns true when the caller is
// an API key or OAuth client. It is written by the step-up rule itself, so the
// text is the router's and the create handler's, one message for one code.
func refuseMachine(w http.ResponseWriter, r *http.Request) bool {
	if !isMachine(r) {
		return false
	}
	authmw.RecentAuthOrRefuse(w, r, time.Now) // a machine never has proof: it writes session_required
	return true
}

// errSecretUnreadable is what applyTo answers when an edit does not send a
// secret for a hook whose stored one cannot be read. The handler answers 409
// webhook_secret_unreadable.
var errSecretUnreadable = errors.New("this webhook's signing secret cannot be read: send a new secret")

func (s *Server) handleUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	// Editing a hook is a person's act (C-08): a key that could re-point or
	// re-sign one could leave a channel behind that outlives it. The route
	// refuses machine credentials as well; this keeps the handler safe without
	// it, and says the same thing.
	if refuseMachine(w, r) {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	// Read only to answer 404 early and to ask for proof before the address is
	// judged. It is not what the write is built on (see webhookPatch.applyTo).
	peek, err := s.authStore.GetWebhook(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	var body struct {
		URL           *string         `json:"url"`
		Events        []string        `json:"events"`
		Secret        *string         `json:"secret"`
		Enabled       *bool           `json:"enabled"`
		PayloadFormat *string         `json:"payload_format"`
		Filter        json.RawMessage `json:"filter"`
		// MessageLayouts: absent keeps, null or {} clears, an object replaces.
		MessageLayouts json.RawMessage `json:"message_layouts"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// Re-pointing a hook opens a channel to a new destination, and turning one
	// that is switched off back on re-opens a channel, so both ask for a fresh
	// proof; an edit that leaves the address alone (or sends the one it has)
	// and does not turn a hook on does not. Asked before the address is judged,
	// so a stale session learns nothing about it. This is the early answer; the
	// decision that counts is made again on the locked row, inside the write.
	repoints := body.URL != nil && *body.URL != peek.URL
	turnsOn := body.Enabled != nil && *body.Enabled && !peek.Enabled
	if (repoints || turnsOn) && !authmw.RecentAuthOrRefuse(w, r, time.Now) {
		return
	}
	patch := webhookPatch{url: body.URL}
	if body.URL != nil {
		// Checked here for the same reason as on create, and it was missing:
		// an existing hook could be repointed at a private address and accepted
		// with 200. The guarded dialer still refused it at delivery, so nothing
		// was ever fetched — but the hook was then stored, shown as enabled,
		// and silently never delivered, which is indistinguishable from a
		// working one because delivery failures are not recorded anywhere.
		if err := safehttp.ValidateURL(*body.URL); err != nil {
			Error(w, http.StatusBadRequest, "invalid_url", webhookURLRefusal(r.Context(), err))
			return
		}
	}
	if body.Events != nil {
		// Validated only when sent, like url above: a PATCH of {"enabled":
		// false} must not be gated on a field it does not touch.
		if !checkEvents(w, body.Events) {
			return
		}
		patch.events = body.Events
	}
	if body.Secret != nil {
		// A blank secret clears it (by design, see DESIGN); anything else is
		// held to the floor, and a shorter secret stored earlier is not
		// re-judged by an edit that does not touch it.
		if !checkWebhookSecret(w, *body.Secret) {
			return
		}
		patch.secret = body.Secret
	}
	patch.enabled = body.Enabled
	if body.PayloadFormat != nil {
		if !validPayloadFormat(*body.PayloadFormat) {
			Error(w, http.StatusBadRequest, "invalid_payload_format",
				"payload_format must be one of: raw, slack, teams, discord, jira")
			return
		}
		patch.payloadFormat = body.PayloadFormat
	}
	if len(body.Filter) > 0 {
		// Validated only when sent, like the fields above. An object replaces
		// the whole filter; null or {} clears it; absent keeps the current one.
		f, ok := s.checkFilter(w, r.Context(), body.Filter)
		if !ok {
			return
		}
		patch.filter = &f
	}
	if len(body.MessageLayouts) > 0 {
		// Validated only when sent, like the filter. An object replaces the
		// whole map, so an event it leaves out returns to its default.
		l, ok := checkMessageLayouts(w, body.MessageLayouts)
		if !ok {
			return
		}
		patch.messageLayouts = &l
	}
	actor := authmw.GetActor(r)
	fresh := authmw.RecentAuth(actor, time.Now())
	err = s.authStore.UpdateWebhookAudited(r.Context(), id, func(before authstore.WebhookConfig) (authstore.WebhookConfig, *audit.Entry, error) {
		after, err := patch.applyTo(before, fresh)
		if err != nil {
			return authstore.WebhookConfig{}, nil, err
		}
		return after, webhookUpdatedEntry(actor.UserID, before, after), nil
	})
	if errors.Is(err, errSecretUnreadable) {
		Error(w, http.StatusConflict, "webhook_secret_unreadable",
			"this webhook's signing secret cannot be read: set a new signing secret, or an empty one to send unsigned")
		return
	}
	if errors.Is(err, errNeedsProof) {
		// The hook moved between the early look and the write, so this edit is
		// a re-point after all. Nothing was written; answer as for any stale
		// session (the same function writes the same refusal).
		if authmw.RecentAuthOrRefuse(w, r, time.Now) {
			handleError(w, err) // proof arrived in the meantime: not a case worth a retry loop
		}
		return
	}
	if err != nil {
		handleError(w, err)
		return
	}
	// Re-read rather than echo the edited copy: a changed URL clears the last
	// delivery in the database, and the copy still carries the old receiver's
	// result.
	saved, err := s.authStore.GetWebhook(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, newWebhookView(saved, true))
}

// handleReapproveWebhook lets a signed-in administrator vouch for a hook that
// a key made or re-pointed: it clears the link, so the hook no longer depends
// on that key. Keys are refused at the route.
func (s *Server) handleReapproveWebhook(w http.ResponseWriter, r *http.Request) {
	// The route already refuses machine credentials; this keeps the handler
	// safe if it is ever mounted somewhere that does not.
	if refuseMachine(w, r) {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	actor := authmw.GetActor(r).UserID
	if err := s.authStore.ReapproveWebhookAudited(r.Context(), id, func(before authstore.WebhookConfig) audit.Entry {
		return webhookReapprovedEntry(actor, before)
	}); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	actor := authmw.GetActor(r).UserID
	if err := s.authStore.DeleteWebhookAudited(r.Context(), id, func(before authstore.WebhookConfig) audit.Entry {
		return webhookDeletedEntry(actor, before)
	}); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// webhookURLRefusal is what the form says about an address that was refused. What
// the name resolved to, and what the resolver said, go to the log and not to the
// browser: they describe the network the server is on.
func webhookURLRefusal(ctx context.Context, err error) string {
	var dns *net.DNSError
	switch {
	case errors.Is(err, safehttp.ErrBlockedAddress):
		slog.InfoContext(ctx, "webhook address refused", "error", err)
		return "webhooks cannot be sent to an internal or reserved address"
	case errors.As(err, &dns):
		slog.InfoContext(ctx, "webhook host not resolved", "error", err)
		return "the host name in the address could not be found"
	}
	return err.Error()
}
