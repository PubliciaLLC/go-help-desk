package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The administrator's view of every connection: list them, by app or by
// person, and end them: one, a person's, everyone's from one app, all. Session
// only for the reason the person's own are, and every delete asks for a fresh
// proof and is audited with the administrator as the actor.

const adminConnections = "/api/v1/admin/connections"

type adminGrant struct {
	meGrant
	AppID           uuid.UUID `json:"app_id"`
	SoftwareID      *string   `json:"software_id"`
	SoftwareVersion *string   `json:"software_version"`
	Owner           *struct {
		ID          uuid.UUID `json:"id"`
		DisplayName string    `json:"display_name"`
		Email       string    `json:"email"`
		Role        string    `json:"role"`
	} `json:"owner"`
}

func (h *harness) adminList(t *testing.T, path string) ([]adminGrant, *http.Response) {
	t.Helper()
	res := h.doSession(t, h.session(t, asAdmin), http.MethodGet, path, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var out []adminGrant
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	return out, res
}

// adminFixture is three apps and five connections: Claude held by the requester,
// the staff member and the administrator, Other by the requester and the staff
// member.
type adminFixture struct {
	claude, other connection.Client
}

func (h *harness) adminFixture(t *testing.T) adminFixture {
	t.Helper()
	connectionsOn(t, h)
	name, version := "assistant", "2.1"
	c, _, err := h.connections.Register(context.Background(), connection.RegistrationInput{
		Name: strPtr("Claude"), RedirectURIs: []string{"https://app.example/cb"}, SoftwareID: &name, SoftwareVersion: &version,
	})
	require.NoError(t, err)
	f := adminFixture{claude: c, other: h.newApp(t, "Other", "https://other.example/cb")}
	h.seedGrant(t, f.claude, h.userID, user.RoleUser)
	h.seedGrant(t, f.claude, h.staffID, user.RoleStaff)
	h.seedGrant(t, f.claude, h.adminID, user.RoleAdmin)
	h.seedGrant(t, f.other, h.userID, user.RoleUser)
	h.seedGrant(t, f.other, h.staffID, user.RoleStaff)
	return f
}

func strPtr(s string) *string { return &s }

func authSessionOf(id uuid.UUID, role user.Role) auth.SessionData {
	return auth.SessionData{UserID: id, Role: role, MFAPassed: true}
}

func TestAdminConnections_ListByClient(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := h.adminFixture(t)

	all, res := h.adminList(t, adminConnections)
	require.Len(t, all, 5)
	require.Equal(t, "5", res.Header.Get("X-Total-Count"))
	for _, g := range all {
		require.NotNil(t, g.Owner, "the administrator's list names the owner")
		require.NotEmpty(t, g.Owner.Email)
		require.NotEqual(t, uuid.Nil, g.AppID)
	}

	one, res := h.adminList(t, adminConnections+"?client="+f.claude.ID.String())
	require.Len(t, one, 3)
	require.Equal(t, "3", res.Header.Get("X-Total-Count"))
	roles := map[string]bool{}
	for _, g := range one {
		require.Equal(t, "Claude", g.ClientName)
		require.Equal(t, f.claude.ID, g.AppID)
		require.Equal(t, "assistant", *g.SoftwareID)
		require.Equal(t, "2.1", *g.SoftwareVersion)
		require.Equal(t, "app.example", g.Redirect.Host)
		roles[g.Owner.Role] = true
	}
	require.Equal(t, map[string]bool{"user": true, "staff": true, "admin": true}, roles)

	none, _ := h.adminList(t, adminConnections+"?client="+uuid.NewString())
	require.Empty(t, none)
	require.JSONEq(t, `[]`, string(mustMarshal(t, none)))
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestAdminConnections_ListPages(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.adminFixture(t)

	seen := map[uuid.UUID]bool{}
	for offset := 0; offset < 5; offset += 2 {
		page, res := h.adminList(t, adminConnections+"?limit=2&offset="+strconv.Itoa(offset))
		require.Equal(t, "5", res.Header.Get("X-Total-Count"), "the total is of the whole list, not the page")
		require.LessOrEqual(t, len(page), 2)
		for _, g := range page {
			require.False(t, seen[g.ID], "no connection on two pages")
			seen[g.ID] = true
		}
	}
	require.Len(t, seen, 5)

	for _, bad := range []string{"limit=0", "limit=x", "offset=-1", "client=not-an-id"} {
		res := h.doSession(t, h.session(t, asAdmin), http.MethodGet, adminConnections+"?"+bad, nil)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, bad)
	}
}

func TestAdminConnections_ListOfAPerson(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.adminFixture(t)

	theirs, _ := h.adminList(t, "/api/v1/admin/users/"+h.staffID.String()+"/connections")
	require.Len(t, theirs, 2)
	for _, g := range theirs {
		require.NotEmpty(t, g.ClientName, "the app is named")
	}
	require.Equal(t, "assistant", *firstNamed(theirs, "Claude").SoftwareID, "the app's software id and version are on the administrator's list")

	res := h.doSession(t, h.session(t, asAdmin), http.MethodGet, "/api/v1/admin/users/"+uuid.NewString()+"/connections", nil)
	require.Equal(t, http.StatusNotFound, res.StatusCode, "a person who is not there")
}

func firstNamed(gs []adminGrant, name string) adminGrant {
	for _, g := range gs {
		if g.ClientName == name {
			return g
		}
	}
	return adminGrant{}
}

// Everyone from one app: one audit entry per connection, written in the same
// transaction, with the administrator as the actor and the reason admin_app. It
// asks for a fresh proof.
func TestAdminConnections_DisconnectEveryoneFromApp(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := h.adminFixture(t)
	path := adminConnections + "?client=" + f.claude.ID.String()

	stale, _ := h.staleSessionFor(t, authSessionOf(h.adminID, user.RoleAdmin))
	res, b := stale.send(t, http.MethodDelete, path, nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "reauth_required", errCode(t, b))
	all, _ := h.adminList(t, adminConnections)
	require.Len(t, all, 5, "a stale session ended nothing")

	res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, path, nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.JSONEq(t, `{"revoked": 3}`, string(b))

	left, _ := h.adminList(t, adminConnections)
	require.Len(t, left, 2)
	for _, g := range left {
		require.Equal(t, "Other", g.ClientName, "the other app's connections stay")
	}
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'connection_revoked' AND before->>'connection_reason' = 'admin_app' AND actor_id = $1`, h.adminID).Scan(&n))
	require.Equal(t, 3, n, "one entry per connection")
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'connection_revoked' AND before->>'connection_reason' = 'admin_app' AND before->>'client_name' = 'Claude'`).Scan(&n))
	require.Equal(t, 3, n, "each says which app it was")
}

func TestAdminConnections_DisconnectAll(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.adminFixture(t)

	stale, _ := h.staleSessionFor(t, authSessionOf(h.adminID, user.RoleAdmin))
	res, b := stale.send(t, http.MethodDelete, adminConnections, nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "reauth_required", errCode(t, b))

	res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, adminConnections, nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.JSONEq(t, `{"revoked": 5}`, string(b))
	left, _ := h.adminList(t, adminConnections)
	require.Empty(t, left)

	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'all_connections_revoked' AND actor_id = $1 AND after->>'connections_revoked' = '5'`, h.adminID).Scan(&n))
	require.Equal(t, 1, n)

	res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, adminConnections, nil)
	require.JSONEq(t, `{"revoked": 0}`, string(readAll(t, res)))
}

func TestAdminConnections_DisconnectAPersonAndOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.adminFixture(t)
	person := "/api/v1/admin/users/" + h.staffID.String() + "/connections"
	mine := h.grantIDs(t, h.staffID)
	require.Len(t, mine, 2)

	// One of theirs: asks for a fresh proof; the path names the person, so a
	// connection that is somebody else's is not found.
	stale, _ := h.staleSessionFor(t, authSessionOf(h.adminID, user.RoleAdmin))
	res, b := stale.send(t, http.MethodDelete, person+"/"+mine[0].String(), nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "reauth_required", errCode(t, b))

	requesters := h.grantIDs(t, h.userID)
	res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, person+"/"+requesters[0].String(), nil)
	require.Equal(t, http.StatusNotFound, res.StatusCode, "the connection is the requester's, not the staff member's")
	res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, person+"/"+mine[0].String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, string(readAll(t, res)))
	require.Len(t, h.grantIDs(t, h.staffID), 1)
	require.Equal(t, 1, h.revokedEntries(t, "admin"), "audited as an administrator's act")

	// All of theirs: the same, and only theirs.
	res, b = stale.send(t, http.MethodDelete, person, nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, person, nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.JSONEq(t, `{"revoked": 1}`, string(b))
	require.Empty(t, h.grantIDs(t, h.staffID))
	require.Len(t, h.grantIDs(t, h.userID), 2, "the requester's stay")
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'connections_revoked' AND entity_id = $1 AND actor_id = $2 AND after->>'connection_reason' = 'admin'`, h.staffID, h.adminID).Scan(&n))
	require.Equal(t, 1, n)

	for _, p := range []string{"/api/v1/admin/users/" + uuid.NewString() + "/connections", "/api/v1/admin/users/" + uuid.NewString() + "/connections/" + uuid.NewString()} {
		res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, p, nil)
		require.Equal(t, http.StatusNotFound, res.StatusCode, p)
	}
	res = h.doSession(t, h.session(t, asAdmin), http.MethodDelete, person+"/not-an-id", nil)
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
}

// The administrator's routes are for a signed-in administrator: staff and
// requesters are refused, and so is every machine credential, an administrator's
// key with every scope included.
func TestAdminConnections_SessionOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := h.adminFixture(t)
	client := h.newOverScopedServiceClient(t, "assistant", allScopes()...)
	mine := h.grantIDs(t, h.staffID)[0]
	paths := []struct{ method, path string }{
		{http.MethodGet, adminConnections},
		{http.MethodDelete, adminConnections},
		{http.MethodDelete, adminConnections + "?client=" + f.claude.ID.String()},
		{http.MethodGet, "/api/v1/admin/users/" + h.staffID.String() + "/connections"},
		{http.MethodDelete, "/api/v1/admin/users/" + h.staffID.String() + "/connections"},
		{http.MethodDelete, "/api/v1/admin/users/" + h.staffID.String() + "/connections/" + mine.String()},
	}

	for name, tc := range map[string]struct {
		do   func(method, path string) *http.Response
		code string
	}{
		"an administrator's key": {func(m, p string) *http.Response { return h.doAsAdmin(t, m, p, nil) }, "session_required"},
		"an OAuth client":        {func(m, p string) *http.Response { return h.doBearer(t, client.Token, m, p, nil) }, "forbidden"},
		"a staff session":        {func(m, p string) *http.Response { return h.doSession(t, h.session(t, asStaff), m, p, nil) }, "forbidden"},
		"a requester's session":  {func(m, p string) *http.Response { return h.doSession(t, h.session(t, asReporter), m, p, nil) }, "forbidden"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, c := range paths {
				res := tc.do(c.method, c.path)
				b := readAll(t, res)
				require.Equal(t, http.StatusForbidden, res.StatusCode, "%s %s: %s", c.method, c.path, b)
				require.Equal(t, tc.code, errCode(t, b), "%s %s", c.method, c.path)
			}
		})
	}
	require.Len(t, h.grantIDs(t, h.staffID), 2, "nothing was ended")
	res := h.doSession(t, "", http.MethodGet, adminConnections, nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
}

func TestAdminConnections_ClientQueryIsAnId(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.adminFixture(t)
	q := url.Values{"client": {"ghd_pc_" + "00000000000000000000000000000000"}}
	res := h.doSession(t, h.session(t, asAdmin), http.MethodDelete, adminConnections+"?"+q.Encode(), nil)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "the public client id is not the row id, and nothing is deleted for it")
	require.Len(t, h.grantIDs(t, h.userID), 2)
}

// A client parameter that is present is one app's id, exactly once. An empty
// one (the page building ?client= from a missing id) or a repeated one is a
// 400 and deletes nothing: without this, "disconnect everyone from this app"
// with no app was "disconnect everybody from everything".
func TestAdminConnections_ClientQueryPresentMeansOneId(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := h.adminFixture(t)
	admin := h.session(t, asAdmin)
	all := func() int {
		var n int
		require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_grants`).Scan(&n))
		return n
	}
	require.Equal(t, 5, all(), "precondition: the five connections")
	for _, query := range []string{
		"client=",
		"client",
		"client=" + f.claude.ID.String() + "&client=" + f.other.ID.String(),
		"client=" + f.claude.ID.String() + "&client=",
		"client=not-a-uuid",
	} {
		t.Run(query, func(t *testing.T) {
			for _, method := range []string{http.MethodDelete, http.MethodGet} {
				res := h.doSession(t, admin, method, adminConnections+"?"+query, nil)
				b := readAll(t, res)
				require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s: %s", method, b)
				require.Equal(t, "bad_request", errCode(t, b))
			}
			require.Equal(t, 5, all(), "nothing was deleted")
		})
	}
}

// A parameter these routes do not take is refused, naming it: ?Client= or
// ?client_id= must not read as "no client" and delete every connection on the
// instance.
func TestAdminConnections_AnUnknownParameterIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := h.adminFixture(t)
	admin := h.session(t, asAdmin)
	all := func() int {
		var n int
		require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_grants`).Scan(&n))
		return n
	}
	id := f.claude.ID.String()
	cases := []struct{ method, query, param string }{
		{http.MethodDelete, "Client=" + id, "Client"},
		{http.MethodDelete, "client_id=" + id, "client_id"},
		{http.MethodDelete, "client=" + id + "&all=true", "all"},
		{http.MethodDelete, "limit=1", "limit"},
		{http.MethodGet, "Client=" + id, "Client"},
		{http.MethodGet, "client=" + id + "&sort=name", "sort"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.query, func(t *testing.T) {
			res := h.doSession(t, admin, tc.method, adminConnections+"?"+tc.query, nil)
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s", b)
			require.Equal(t, "bad_request", errCode(t, b))
			require.Contains(t, string(b), tc.param)
			require.Equal(t, 5, all(), "nothing was deleted")
		})
	}
	t.Run("the parameters the list takes", func(t *testing.T) {
		res := h.doSession(t, admin, http.MethodGet, adminConnections+"?client="+id+"&limit=1&offset=0", nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, "%s", b)
	})
}
