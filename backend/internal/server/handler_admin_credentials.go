package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Admin machine credentials: API keys and OAuth clients. Webhooks are in
// handler_admin_webhooks.go.
//
// Split out of handler_admin.go, which had grown to 1,332 lines across twelve
// unrelated resources.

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
