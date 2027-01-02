package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// ── what the builder returns ─────────────────────────────────────────────────

// setCatalogueSettings sets the four settings #711's policy reads.
func setCatalogueSettings(t *testing.T, h *harness, guests, guestTypes, guestItems, userItems bool) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, guests))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestsShowTypes, guestTypes))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestsShowItems, guestItems))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyUsersShowItems, userItems))
}

func actorOf(role user.Role, id uuid.UUID) *authmw.Actor {
	return &authmw.Actor{UserID: id, Role: role, MFAPassed: true}
}

// The viewer's Levels are the #711 policy and nothing else: for every kind of
// caller and every one of the sixteen settings combinations they equal what
// catalogue.VisibleLevels says for that kind's Who.
func TestBuildViewer_LevelsAreTheCataloguePolicy(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	half := actorOf(user.RoleAdmin, h.adminID)
	half.MFAPassed = false
	owes := actorOf(user.RoleStaff, h.staffID)
	owes.MustChangePassword = true

	callers := []struct {
		name  string
		actor *authmw.Actor
		kind  viewer.Kind
		who   catalogue.Who
	}{
		{"nobody", nil, viewer.Anonymous, catalogue.Unknown},
		{"requester", actorOf(user.RoleUser, h.userID), viewer.Requester, catalogue.Requester},
		{"staff", actorOf(user.RoleStaff, h.staffID), viewer.Staff, catalogue.Staff},
		{"admin", actorOf(user.RoleAdmin, h.adminID), viewer.Admin, catalogue.Staff},
		{"role nobody knows", actorOf(user.Role("auditor"), uuid.New()), viewer.Requester, catalogue.Requester},
		{"half-signed-in admin", half, viewer.Requester, catalogue.Requester},
		{"staff who owes a password change", owes, viewer.Requester, catalogue.Requester},
	}
	for mask := 0; mask < 16; mask++ {
		setCatalogueSettings(t, h, mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0)
		for _, c := range callers {
			v, err := h.srv.BuildViewerForTest(ctx, c.actor)
			require.NoError(t, err, c.name)
			require.Equal(t, c.kind, v.Kind, "%s kind", c.name)
			require.Equal(t, catalogue.VisibleLevels(ctx, h.adminSvc, c.who), v.Levels, "%s, settings %04b", c.name, mask)
		}
	}
}

// On the public catalogue a caller with no credential is the guest form, and
// sees what a guest sees; anywhere else the same caller is Anonymous and sees
// nothing below the category (DC3). Both are a nil actor.
func TestBuildCatalogueViewer_NoActorIsTheGuestForm(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	for mask := 0; mask < 8; mask++ {
		setCatalogueSettings(t, h, mask&1 != 0, mask&2 != 0, mask&4 != 0, false)
		want := catalogue.VisibleLevels(ctx, h.adminSvc, catalogue.Guest)

		g, err := h.srv.BuildCatalogueViewerForTest(ctx, nil)
		require.NoError(t, err)
		require.Equal(t, viewer.Guest, g.Kind)
		require.Equal(t, want, g.Levels)
		require.Equal(t, uuid.Nil, g.GuestTicketID, "the guest form is bound to no ticket")
		require.Equal(t, uuid.Nil, g.UserID)

		a, err := h.srv.BuildViewerForTest(ctx, nil)
		require.NoError(t, err)
		require.Equal(t, viewer.Viewer{}, a, "everywhere else a nil actor is the zero viewer")
	}

	// A signed-in caller is built the same on both.
	setCatalogueSettings(t, h, true, true, true, true)
	for _, role := range []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin} {
		act := actorOf(role, uuid.New())
		a, err := h.srv.BuildViewerForTest(ctx, act)
		require.NoError(t, err)
		c, err := h.srv.BuildCatalogueViewerForTest(ctx, act)
		require.NoError(t, err)
		require.Equal(t, a, c, role)
	}
}

// The credential the viewer names, and the door it came through, come from the
// actor: a session is a session and nothing is recorded for it; a key, a client
// and a token name themselves.
func TestBuildViewer_CredentialViaAndScopes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	keyID, clientRow := uuid.New(), uuid.New()

	cases := []struct {
		name       string
		actor      *authmw.Actor
		via        viewer.Via
		credential viewer.CredentialKind
		credID     uuid.UUID
		machine    bool
		scopes     []string
	}{
		{"session", actorOf(user.RoleStaff, h.staffID), viewer.ViaWeb, viewer.CredentialSession, uuid.Nil, false, nil},
		{"api key", &authmw.Actor{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, Machine: true,
			APIKeyID: keyID, Scopes: []string{"tickets:read"}}, viewer.ViaAPI, viewer.CredentialAPIKey, keyID, true, []string{"tickets:read"}},
		{"oauth client", &authmw.Actor{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, Machine: true,
			ClientID: "public-id", OAuthClientRowID: clientRow, Scopes: []string{"tickets:write"}},
			viewer.ViaAPI, viewer.CredentialOAuthClient, clientRow, true, []string{"tickets:write"}},
	}
	for _, c := range cases {
		v, err := h.srv.BuildViewerForTest(ctx, c.actor)
		require.NoError(t, err, c.name)
		require.Equal(t, c.via, v.Via, c.name)
		require.Equal(t, c.credential, v.Credential, c.name)
		require.Equal(t, c.credID, v.CredentialID, c.name)
		require.Equal(t, c.machine, v.Machine, c.name)
		require.Equal(t, c.scopes, v.Scopes, c.name)
		require.Equal(t, c.actor.UserID, v.UserID, c.name)
	}
}

// The scope is loaded for staff and only when the instance enforces it: it is a
// query nobody else should pay for, and a field nobody else should read.
func TestBuildViewer_ScopeOnlyWhenEnforcedAndStaff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	g, err := h.groupSvc.Create(ctx, "Desk", "")
	require.NoError(t, err)
	empty, err := h.groupSvc.Create(ctx, "Empty", "")
	require.NoError(t, err)
	for _, id := range []uuid.UUID{h.staffID, h.adminID, h.userID} {
		require.NoError(t, h.groupSvc.AddMember(ctx, g.ID, id))
	}
	require.NoError(t, h.groupSvc.AddMember(ctx, empty.ID, h.staffID))
	require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: g.ID, CategoryID: h.catID}))

	actors := map[string]*authmw.Actor{
		"staff":     actorOf(user.RoleStaff, h.staffID),
		"admin":     actorOf(user.RoleAdmin, h.adminID),
		"requester": actorOf(user.RoleUser, h.userID),
	}

	// Enforcement off: nobody carries a scope, which is how every release before
	// enforcement behaved.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, false))
	for name, a := range actors {
		v, err := h.srv.BuildViewerForTest(ctx, a)
		require.NoError(t, err)
		require.Equal(t, viewer.Scope{}, v.Scope, name)
	}

	// On: only staff carry one.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, true))
	for _, name := range []string{"admin", "requester"} {
		v, err := h.srv.BuildViewerForTest(ctx, actors[name])
		require.NoError(t, err)
		require.Equal(t, viewer.Scope{}, v.Scope, name)
	}
	v, err := h.srv.BuildViewerForTest(ctx, actors["staff"])
	require.NoError(t, err)
	require.True(t, v.Scope.Enforced)
	require.ElementsMatch(t, []uuid.UUID{g.ID, empty.ID}, v.Scope.GroupIDs, "a group that covers nothing is still theirs")
	require.Equal(t, []viewer.ScopeRule{{CategoryID: h.catID}}, v.Scope.Scopes)
}

// viewerForUser is for somebody who is not the caller: a follower, a mail
// recipient. It carries the account's role and scope and no credential.
func TestViewerForUser_NoCredentialRoleAndScope(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	staff, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	g, err := h.groupSvc.Create(ctx, "Desk", "")
	require.NoError(t, err)
	require.NoError(t, h.groupSvc.AddMember(ctx, g.ID, h.staffID))
	require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: g.ID, CategoryID: h.catID}))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, true))

	v, err := h.srv.ViewerForUserForTest(ctx, staff)
	require.NoError(t, err)
	require.Equal(t, viewer.Staff, v.Kind)
	require.Equal(t, h.staffID, v.UserID)
	require.True(t, v.Scope.Enforced)
	require.Equal(t, []uuid.UUID{g.ID}, v.Scope.GroupIDs)
	require.Equal(t, viewer.Via(""), v.Via)
	require.Equal(t, viewer.CredentialNone, v.Credential)
	require.False(t, v.Machine)

	// A role nobody recognises is a requester, as everywhere else.
	odd := staff
	odd.Role = user.Role("auditor")
	v, err = h.srv.ViewerForUserForTest(ctx, odd)
	require.NoError(t, err)
	require.Equal(t, viewer.Requester, v.Kind)
	require.Equal(t, viewer.Scope{}, v.Scope)
}

// A settings read that fails is an error, not "every setting is off": the
// middleware answers it 500 rather than serve the caller as somebody with less.
func TestBuildViewer_AFaultIsAnError(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := h.srv.BuildViewerForTest(ctx, actorOf(user.RoleUser, h.userID))
	require.Error(t, err)
}

// ── what it costs ────────────────────────────────────────────────────────────

// recorder is a dbgen.DBTX that remembers every statement it is sent.
type recorder struct {
	dbgen.DBTX
	mu  sync.Mutex
	sql []string
}

func (r *recorder) note(q string) {
	r.mu.Lock()
	r.sql = append(r.sql, q)
	r.mu.Unlock()
}
func (r *recorder) reset() {
	r.mu.Lock()
	r.sql = nil
	r.mu.Unlock()
}
func (r *recorder) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	r.note(q)
	return r.DBTX.ExecContext(ctx, q, a...)
}
func (r *recorder) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	// A batch read of settings is marked when it is the viewer's (it asks for
	// the scope switch), so it can be told from another caller's (GET /me).
	if strings.Contains(fmt.Sprint(a...), admin.KeyTicketScopeEnforced) {
		r.note(q + viewerRead)
	} else {
		r.note(q)
	}
	return r.DBTX.QueryContext(ctx, q, a...)
}
func (r *recorder) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	r.note(q)
	return r.DBTX.QueryRowContext(ctx, q, a...)
}

const viewerRead = " -- the viewer's settings"

// snapshots is how many times the viewer's settings were read in one statement
// since the last reset.
func (r *recorder) snapshots() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, q := range r.sql {
		if strings.Contains(q, "FROM settings WHERE key = ANY") && strings.HasSuffix(q, viewerRead) {
			n++
		}
	}
	return n
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sql)
}

// useRecordingSettings puts the server's settings on the real adminstore over a
// recorder, so what the builder costs is counted at the database.
func useRecordingSettings(h *harness) *recorder {
	rec := &recorder{DBTX: h.tx}
	q := dbgen.New(rec)
	h.srv.SetAdminServiceForTest(admin.NewService(adminstore.New(q)))
	h.srv.SetGroupsForTest(group.NewService(groupstore.New(q)))
	return rec
}

// Everything the viewer needs of the settings is one statement through the real
// store, plus one more for a staff member's scope when the instance enforces it,
// and nothing for a caller who is nobody.
func TestBuildViewer_OneSettingsRead(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, true))
	rec := useRecordingSettings(h)

	cases := []struct {
		name       string
		actor      *authmw.Actor
		wantSnaps  int
		wantTotals int
	}{
		{"requester", actorOf(user.RoleUser, h.userID), 1, 1},
		{"admin", actorOf(user.RoleAdmin, h.adminID), 1, 1},
		{"staff, enforcement on: settings and scope", actorOf(user.RoleStaff, h.staffID), 1, 2},
		{"nobody", nil, 0, 0},
	}
	for _, c := range cases {
		rec.reset()
		_, err := h.srv.BuildViewerForTest(ctx, c.actor)
		require.NoError(t, err, c.name)
		require.Equal(t, c.wantSnaps, rec.snapshots(), "%s: settings reads", c.name)
		require.Equal(t, c.wantTotals, rec.count(), "%s: statements", c.name)
	}

	// A guest form: the same one read.
	rec.reset()
	_, err := h.srv.BuildCatalogueViewerForTest(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 1, rec.snapshots())
	require.Equal(t, 1, rec.count())
}

// The viewer is built where the contract's placement list says and nowhere
// else: once per request on the groups that read it, and not at all on the
// public routes, the login, or the two lists whose handlers read no actor (/tags,
// /staff; DC14). A request that is refused before the install pays nothing.
func TestBuildViewer_BuiltOncePerRequestWhereInstalled(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := newStaffTicket(t, h)
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
	rec := useRecordingSettings(h)

	staff, adm, req := h.session(t, asStaff), h.session(t, asAdmin), h.session(t, asReporter)
	id := tk.ID.String()
	// A key that holds no tickets scope: the ticket routes refuse it after the
	// auth layers and before the install point.
	_, noTickets := h.issueKeyFor(t, adm, h.staffID, "groups:read")

	type probe struct {
		name   string
		cookie string // "" = no credential
		key    string // an API key, when cookie is ""
		method string
		path   string
		want   int // times the viewer was built
	}
	probes := []probe{
		// Installed.
		{"ticket list", staff, "", http.MethodGet, "/api/v1/tickets", 1},
		{"ticket list, requester", req, "", http.MethodGet, "/api/v1/tickets", 1},
		{"ticket list, api key", "", h.apiKey, http.MethodGet, "/api/v1/tickets", 1},
		{"ticket fields", staff, "", http.MethodGet, "/api/v1/tickets/fields", 1},
		// One build, however many checks the request makes of it: the access
		// middleware reads the viewer the group built and rebuilds nothing.
		{"one ticket", staff, "", http.MethodGet, "/api/v1/tickets/" + id, 1},
		{"replies", staff, "", http.MethodGet, "/api/v1/tickets/" + id + "/replies", 1},
		{"catalogue, signed in", staff, "", http.MethodGet, "/api/v1/categories", 1},
		{"catalogue, no credential, guests on", "", "", http.MethodGet, "/api/v1/categories", 1},
		{"statuses", staff, "", http.MethodGet, "/api/v1/statuses", 1},
		{"admin statuses", adm, "", http.MethodGet, "/api/v1/admin/statuses", 1},
		{"dashboard", staff, "", http.MethodGet, "/api/v1/dashboard", 1},
		{"kpi report", staff, "", http.MethodGet, "/api/v1/reports/kpi", 1},
		// Not installed. Each of these is sent with a credential that WOULD be
		// built for, a signed-in session and an API key, because a request with
		// no actor builds nothing whether or not the middleware is there and
		// would pass whatever the placement.
		{"me (nothing reads a viewer there)", staff, "", http.MethodGet, "/api/v1/me", 0},
		{"health, session", staff, "", http.MethodGet, "/health", 0},
		{"health, api key", "", h.apiKey, http.MethodGet, "/health", 0},
		{"site config, session", staff, "", http.MethodGet, "/api/v1/site", 0},
		{"site config, api key", "", h.apiKey, http.MethodGet, "/api/v1/site", 0},
		{"logo, session", staff, "", http.MethodGet, "/api/v1/logo", 0},
		{"logo, api key", "", h.apiKey, http.MethodGet, "/api/v1/logo", 0},
		{"tags", staff, "", http.MethodGet, "/api/v1/tags", 0},
		{"assignable staff", staff, "", http.MethodGet, "/api/v1/staff", 0},
		{"groups", staff, "", http.MethodGet, "/api/v1/groups", 0},
		{"sign in, session", staff, "", http.MethodPost, "/api/v1/auth/login", 0},
		{"sign in, api key", "", h.apiKey, http.MethodPost, "/api/v1/auth/login", 0},
		// Refused before the install: the credential is real and the route refuses
		// it after the auth layers.
		{"ticket list, key without the tickets scope", "", noTickets, http.MethodGet, "/api/v1/tickets", 0},
		{"admin statuses, not an admin", staff, "", http.MethodGet, "/api/v1/admin/statuses", 0},
		{"ticket list, nobody", "", "", http.MethodGet, "/api/v1/tickets", 0},
	}
	for _, p := range probes {
		rec.reset()
		var res *http.Response
		switch {
		case p.cookie != "":
			res = h.doSession(t, p.cookie, p.method, p.path, nil)
		case p.key != "":
			res = h.keySend(t, p.key)(p.method, p.path, nil)
		default:
			res = h.doUnauth(t, p.method, p.path, nil)
		}
		res.Body.Close()
		require.Equal(t, p.want, rec.snapshots(), "%s %s: times the viewer was built (status %d)", p.method, p.path, res.StatusCode)
	}
}

// A session that has passed the password and owes a second factor is refused by
// RequireMFA before anything is built for it, on every route that installs the
// viewer. It must be a PENDING session (PendingUntil in the future): one with no
// deadline is treated as expired, attaches no actor, and is refused 401 before it
// reaches RequireMFA, which would make this an anonymous request that passes
// whatever the order.
func TestBuildViewer_NotBuiltForAHalfSignedInSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	rec := useRecordingSettings(h)
	pending := h.sessionCookieFor(t, auth.SessionData{
		UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: false, PendingUntil: time.Now().Add(time.Hour),
	})
	for _, path := range []string{
		"/api/v1/tickets", "/api/v1/tickets/fields", "/api/v1/statuses",
		"/api/v1/dashboard", "/api/v1/reports/kpi", "/api/v1/categories",
	} {
		rec.reset()
		res := h.doSession(t, pending, http.MethodGet, path, nil)
		var body struct {
			Error struct{ Code string } `json:"error"`
		}
		require.NoError(t, json.Unmarshal(readAll(t, res), &body))
		require.Equal(t, http.StatusForbidden, res.StatusCode, path)
		require.Equal(t, "mfa_required", body.Error.Code, "%s: refused for the second factor, not as a stranger", path)
		require.Zero(t, rec.snapshots(), "%s: nothing is built for a session that owes a second factor", path)
	}
}

// The public routes and the login carry no viewer, so nothing on them can come
// to depend on one. Each is sent as a signed-in staff session and with an API
// key as well as with nothing: a request with no actor builds nothing whether or
// not a viewer is installed, so only the credentialled ones can see a misplaced
// install. The guest router builds its own from the token.
func TestBuildViewer_NotInstalledOnHealthSiteLogoAuth(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	rec := useRecordingSettings(h)
	staff := h.session(t, asStaff)
	paths := []struct{ method, path string }{
		{http.MethodGet, "/health"},
		{http.MethodGet, "/api/v1/site"},
		{http.MethodGet, "/api/v1/logo"},
		{http.MethodGet, "/api/v1/setup/status"},
		{http.MethodPost, "/api/v1/auth/login"},
		{http.MethodGet, "/api/v1/auth/providers"},
		{http.MethodGet, "/api/v1/guest/ticket"},
	}
	creds := map[string]func(*http.Request){
		"nobody":  func(*http.Request) {},
		"session": func(r *http.Request) { r.Header.Set("Cookie", staff) },
		"api key": func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) },
	}
	for name, set := range creds {
		for _, p := range paths {
			rec.reset()
			req := httptest.NewRequest(p.method, p.path, nil)
			set(req)
			h.srv.ServeHTTP(httptest.NewRecorder(), req)
			require.Zero(t, rec.snapshots(), fmt.Sprintf("%s %s as %s built a viewer", p.method, p.path, name))
		}
	}
}

// issueKeyFor issues a key for userID through the real route and returns the
// token (the cookie argument is an administrator's session).
func (h *harness) issueKeyFor(t *testing.T, adminCookie string, userID uuid.UUID, scopes ...string) (uuid.UUID, string) {
	t.Helper()
	res, b := h.issueFor(t, adminCookie, userID, scopes...)
	require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
	var k issuedKey
	require.NoError(t, json.Unmarshal(b, &k))
	return k.ID, k.Token
}

// ViewerOf is the one hook the MCP tools get a viewer through (mcp.Authorizer):
// the request's own when the context carries one built for this account, else a
// fresh build, and nobody for no actor.
func TestViewerOf_RequestsViewerOrAFreshOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	rec := useRecordingSettings(h)

	staff := actorOf(user.RoleStaff, h.staffID)
	built, err := h.srv.BuildViewerForTest(ctx, staff)
	require.NoError(t, err)
	carrying := authmw.WithViewer(ctx, built)

	rec.reset()
	got, err := h.srv.ViewerOf(carrying, staff)
	require.NoError(t, err)
	require.Equal(t, built, got)
	require.Zero(t, rec.snapshots(), "the request's viewer is reused: nothing is read")

	rec.reset()
	got, err = h.srv.ViewerOf(carrying, actorOf(user.RoleUser, h.userID))
	require.NoError(t, err)
	require.Equal(t, viewer.Requester, got.Kind, "a context carrying somebody else's viewer is not theirs")
	require.Equal(t, h.userID, got.UserID)
	require.Equal(t, 1, rec.snapshots())

	rec.reset()
	got, err = h.srv.ViewerOf(ctx, staff)
	require.NoError(t, err)
	require.Equal(t, viewer.Staff, got.Kind)
	require.Equal(t, 1, rec.snapshots(), "no viewer on the context: built")

	got, err = h.srv.ViewerOf(carrying, nil)
	require.NoError(t, err)
	require.Equal(t, viewer.Viewer{}, got, "no actor is nobody")
}

// A guest link's viewer carries what a guest sees of the catalogue now: the same
// policy as every other viewer, from one read of the settings.
func TestGuestLevels_AreTheGuestsCataloguePolicy(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	for mask := 0; mask < 16; mask++ {
		setCatalogueSettings(t, h, mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0)
		got, err := h.srv.GuestLevelsForTest(ctx)
		require.NoError(t, err)
		require.Equal(t, catalogue.VisibleLevels(ctx, h.adminSvc, catalogue.Guest), got, "settings %04b", mask)
	}

	rec := useRecordingSettings(h)
	_, err := h.srv.GuestLevelsForTest(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, rec.snapshots())
	require.Equal(t, 1, rec.count())

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = h.srv.GuestLevelsForTest(cancelled)
	require.Error(t, err, "a fault is an error, never 'a guest who sees nothing'")
}
