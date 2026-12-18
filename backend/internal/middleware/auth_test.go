package middleware

// White-box test: same package to access setActor and actorKey.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/stretchr/testify/require"
)

// ok200 is a handler that always responds 200.
var ok200 = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
})

// ── RequireRole ───────────────────────────────────────────────────────────────

func TestRequireRole_NoActor_401(t *testing.T) {
	handler := RequireRole(user.RoleAdmin)(ok200)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	require.Equal(t, http.StatusUnauthorized, rr.Code)
}

func TestRequireRole_WrongRole_403(t *testing.T) {
	handler := RequireRole(user.RoleAdmin)(ok200)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = setActor(req, &Actor{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true})
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code)
}

func TestRequireRole_CorrectRole_200(t *testing.T) {
	handler := RequireRole(user.RoleAdmin, user.RoleStaff)(ok200)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = setActor(req, &Actor{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true})
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)
}

// ── RequireMFA ────────────────────────────────────────────────────────────────

func TestRequireMFA_NotPassed_403(t *testing.T) {
	handler := RequireMFA(ok200)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = setActor(req, &Actor{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: false})
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code)
}

func TestRequireMFA_Passed_200(t *testing.T) {
	handler := RequireMFA(ok200)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = setActor(req, &Actor{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true})
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)
}

// ── APIKeyAuth ────────────────────────────────────────────────────────────────

func TestAPIKeyAuth_ValidKey_SetsActor(t *testing.T) {
	rawToken := "deadbeefdeadbeefdeadbeef12345678"
	hashed := auth.HashToken(rawToken)

	expectedUser := user.User{
		ID:    uuid.New(),
		Role:  user.RoleStaff,
		Email: "staff@example.com",
	}
	key := auth.APIKey{
		ID:          uuid.New(),
		HashedToken: hashed,
		UserID:      expectedUser.ID,
		Scopes:      []string{"tickets:read"},
	}

	lookup := APIKeyAuthFunc(func(_ context.Context, h string) (auth.APIKey, user.User, bool, error) {
		if h == hashed {
			return key, expectedUser, true, nil
		}
		return auth.APIKey{}, user.User{}, false, nil
	})

	var captured *Actor
	handler := APIKeyAuth(lookup, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "ApiKey "+rawToken)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.NotNil(t, captured)
	require.Equal(t, expectedUser.ID, captured.UserID)
	require.Equal(t, user.RoleStaff, captured.Role)
	require.True(t, captured.MFAPassed)
}

func TestAPIKeyAuth_ExpiredKey_PassesThrough(t *testing.T) {
	rawToken := "deadbeefdeadbeefdeadbeef12345679"
	hashed := auth.HashToken(rawToken)

	past := time.Now().Add(-time.Hour)
	key := auth.APIKey{
		ID:          uuid.New(),
		HashedToken: hashed,
		UserID:      uuid.New(),
		ExpiresAt:   &past,
	}
	u := user.User{ID: key.UserID, Role: user.RoleUser}

	lookup := APIKeyAuthFunc(func(_ context.Context, _ string) (auth.APIKey, user.User, bool, error) {
		return key, u, true, nil
	})

	var captured *Actor
	handler := APIKeyAuth(lookup, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "ApiKey "+rawToken)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.Nil(t, captured, "expired key must not set actor")
}

func TestAPIKeyAuth_SkipsWhenActorAlreadySet(t *testing.T) {
	existingActor := &Actor{UserID: uuid.New(), Role: user.RoleAdmin, MFAPassed: true}

	lookup := APIKeyAuthFunc(func(_ context.Context, _ string) (auth.APIKey, user.User, bool, error) {
		// Should never be called.
		t.Fatal("lookup should not be called when actor is already set")
		return auth.APIKey{}, user.User{}, true, nil
	})

	var captured *Actor
	handler := APIKeyAuth(lookup, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = setActor(req, existingActor)
	req.Header.Set("Authorization", "ApiKey sometoken")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.Equal(t, existingActor, captured)
}

// ── BearerAuth ────────────────────────────────────────────────────────────────

func TestBearerAuth_ValidJWT_SetsActor(t *testing.T) {
	jwtSecret := "test-jwt-secret"
	client := auth.OAuthClient{
		ID:       uuid.New(),
		ClientID: "client-abc",
		Scopes:   []string{"tickets:write"},
	}
	token, err := auth.IssueAccessToken(client, client.Scopes, jwtSecret)
	require.NoError(t, err)

	var captured *Actor
	handler := BearerAuth(jwtSecret, clientFound)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.NotNil(t, captured)
	require.Equal(t, user.RoleStaff, captured.Role)
	require.Equal(t, "client-abc", captured.ClientID)
	require.True(t, captured.MFAPassed)
	require.True(t, captured.Machine)
	// It acts as its service user (#420), not as nobody.
	require.Equal(t, serviceUserID, captured.UserID)
	require.Equal(t, []string{"tickets:write"}, captured.Scopes)
}

// The actor names the client two ways and they are not the same id: ClientID is
// the public one in the token, OAuthClientRowID is the oauth_clients row the
// audit trail names a client by. The row comes from the lookup, not the token.
func TestBearerAuth_ActorCarriesTheClientRowID(t *testing.T) {
	const jwtSecret = "test-secret"
	rowID := uuid.New()
	token, err := auth.IssueAccessToken(auth.OAuthClient{
		ID: uuid.New(), ClientID: "client-abc", Scopes: []string{"tickets:read"},
	}, []string{"tickets:read"}, jwtSecret)
	require.NoError(t, err)
	lookup := func(_ context.Context, clientID string) (auth.OAuthClient, user.User, bool, error) {
		return auth.OAuthClient{ID: rowID, ClientID: clientID}, serviceUser(nil), true, nil
	}
	var captured *Actor
	h := BearerAuth(jwtSecret, lookup)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	h.ServeHTTP(httptest.NewRecorder(), req)

	require.NotNil(t, captured)
	require.Equal(t, rowID, captured.OAuthClientRowID)
	require.Equal(t, "client-abc", captured.ClientID, "the public id stays")
	require.Equal(t, uuid.Nil, captured.APIKeyID)
}

// Rotating a client's secret refuses the tokens issued under the old one (#622).
// A token that names no secret version predates that and is still accepted, so
// the upgrade does not log every integration out.
func TestBearerAuth_SecretVersion(t *testing.T) {
	const jwtSecret = "test-secret"
	_, oldHash, _ := auth.GenerateToken()
	_, newHash, _ := auth.GenerateToken()
	issue := func(hash string) string {
		tok, err := auth.IssueAccessToken(auth.OAuthClient{
			ID: uuid.New(), ClientID: "client-abc", HashedSecret: hash, Scopes: []string{"tickets:read"},
		}, []string{"tickets:read"}, jwtSecret)
		require.NoError(t, err)
		return tok
	}
	// The client as stored now: its secret has been rotated to newHash.
	lookup := func(_ context.Context, clientID string) (auth.OAuthClient, user.User, bool, error) {
		return auth.OAuthClient{ClientID: clientID, HashedSecret: newHash}, serviceUser(nil), true, nil
	}
	run := func(token string) *Actor {
		var captured *Actor
		h := BearerAuth(jwtSecret, lookup)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			captured = GetActor(r)
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		h.ServeHTTP(httptest.NewRecorder(), req)
		return captured
	}

	require.NotNil(t, run(issue(newHash)), "a token under the current secret works")
	require.Nil(t, run(issue(oldHash)), "a token under a replaced secret does not")
	require.NotNil(t, run(issue("")), "a token with no version predates rotation and is accepted")
}

// serviceUserID is the id of the user clientFound's clients act as.
var serviceUserID = uuid.MustParse("5e5e5e5e-0000-4000-8000-000000000001")

func serviceUser(mut func(*user.User)) user.User {
	u := user.User{ID: serviceUserID, DisplayName: "client", Role: user.RoleStaff, ServiceAccount: true}
	if mut != nil {
		mut(&u)
	}
	return u
}

// bearerActor runs one request with a valid token for a client whose lookup
// answers (client, u, err), and returns the actor the handler saw.
func bearerActor(t *testing.T, u user.User, lookupErr error) *Actor {
	t.Helper()
	const jwtSecret = "test-secret"
	token, err := auth.IssueAccessToken(auth.OAuthClient{
		ID: uuid.New(), ClientID: "client-abc", Scopes: []string{"tickets:read"},
	}, []string{"tickets:read"}, jwtSecret)
	require.NoError(t, err)
	lookup := func(_ context.Context, clientID string) (auth.OAuthClient, user.User, bool, error) {
		return auth.OAuthClient{ClientID: clientID}, u, lookupErr == nil, lookupErr
	}
	var captured *Actor
	handler := BearerAuth(jwtSecret, lookup)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	return captured
}

// The actor's role is the service user's stored role, so an administrator can
// make a client a reporting user and have the router believe it.
func TestBearerAuth_ActorRoleIsTheUsersStoredRole(t *testing.T) {
	a := bearerActor(t, serviceUser(func(u *user.User) { u.Role = user.RoleUser }), nil)
	require.NotNil(t, a)
	require.Equal(t, user.RoleUser, a.Role)
}

// Switching the service user off switches the client off.
func TestBearerAuth_DisabledOrDeletedServiceUser_PassesThrough(t *testing.T) {
	now := time.Now()
	for name, mut := range map[string]func(*user.User){
		"disabled": func(u *user.User) { u.Disabled = true },
		"deleted":  func(u *user.User) { u.DeletedAt = &now },
	} {
		t.Run(name, func(t *testing.T) {
			require.Nil(t, bearerActor(t, serviceUser(mut), nil),
				"a %s service user must not produce an actor", name)
		})
	}
}

// A client row pointing at a person would hand the client that person's
// identity, so the middleware insists on a service account.
func TestBearerAuth_ClientPointingAtAPerson_PassesThrough(t *testing.T) {
	person := serviceUser(func(u *user.User) { u.ServiceAccount = false; u.Role = user.RoleAdmin })
	require.Nil(t, bearerActor(t, person, nil))
}

func TestBearerAuth_Invalid_PassesThrough(t *testing.T) {
	var captured *Actor
	handler := BearerAuth("secret", clientFound)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer notavalidjwt")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.Nil(t, captured, "invalid JWT must not set actor")
}

// ── APIKeyAuth: disabled and deleted users ────────────────────────────────────

// APIKeyAuth checked the key's own expiry and nothing about the owner, so
// disabling a user revoked their sessions and left their API key — the
// scriptable, longer-lived credential — working. Soft-delete happened to be
// covered because the store's lookup filters deleted_at, which is why this
// looked handled.
func TestAPIKeyAuth_DisabledUser_AttachesNoActor(t *testing.T) {
	cases := []struct {
		name      string
		u         user.User
		wantActor bool
	}{
		{
			name:      "active user authenticates",
			u:         user.User{ID: uuid.New(), Role: user.RoleStaff},
			wantActor: true,
		},
		{
			name:      "disabled user does not",
			u:         user.User{ID: uuid.New(), Role: user.RoleStaff, Disabled: true},
			wantActor: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lookup := APIKeyAuthFunc(func(_ context.Context, _ string) (auth.APIKey, user.User, bool, error) {
				return auth.APIKey{ID: uuid.New(), Scopes: []string{"tickets:read"}}, tc.u, true, nil
			})

			var got *Actor
			h := APIKeyAuth(lookup, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = GetActor(r)
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "ApiKey whatever")
			h.ServeHTTP(httptest.NewRecorder(), req)

			if !tc.wantActor {
				require.Nil(t, got, "a disabled user's key must not produce an actor")
				return
			}
			require.NotNil(t, got)
			require.Equal(t, tc.u.ID, got.UserID)
		})
	}
}

// A soft-deleted user reaching the middleware must also be refused. The store
// filters them out today, so this pins the middleware's own behaviour rather
// than relying on the query to keep doing that.
func TestAPIKeyAuth_SoftDeletedUser_AttachesNoActor(t *testing.T) {
	deleted := time.Now()
	lookup := APIKeyAuthFunc(func(_ context.Context, _ string) (auth.APIKey, user.User, bool, error) {
		return auth.APIKey{ID: uuid.New()}, user.User{
			ID: uuid.New(), Role: user.RoleStaff, DeletedAt: &deleted,
		}, true, nil
	})

	var got *Actor
	h := APIKeyAuth(lookup, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = GetActor(r)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "ApiKey whatever")
	h.ServeHTTP(httptest.NewRecorder(), req)

	require.Nil(t, got, "a soft-deleted user's key must not produce an actor")
}

// clientFound is the lookup for tests about token validity itself: the client
// still exists, so the only thing under test is the token.
func clientFound(_ context.Context, clientID string) (auth.OAuthClient, user.User, bool, error) {
	return auth.OAuthClient{ClientID: clientID}, serviceUser(nil), true, nil
}

// A signature-valid, unexpired token for a client that has since been deleted
// must not authenticate. Deleting the client is the only revocation this system
// offers; before the lookup it revoked nothing and the token ran its full hour.
func TestBearerAuth_DeletedClient_PassesThrough(t *testing.T) {
	const jwtSecret = "test-secret"
	token, err := auth.IssueAccessToken(auth.OAuthClient{
		ID: uuid.New(), ClientID: "client-gone", Scopes: []string{"tickets:read"},
	}, []string{"tickets:read"}, jwtSecret)
	require.NoError(t, err)

	notFound := func(_ context.Context, _ string) (auth.OAuthClient, user.User, bool, error) {
		return auth.OAuthClient{}, user.User{}, false, nil
	}

	var captured *Actor
	handler := BearerAuth(jwtSecret, notFound)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.Nil(t, captured, "a deleted client's token must not produce an actor")
}

// Guard against wiring BearerAuth with no lookup and silently restoring the old
// behaviour: refuse rather than authenticate.
func TestBearerAuth_NilLookup_RefusesRatherThanTrusts(t *testing.T) {
	const jwtSecret = "test-secret"
	token, err := auth.IssueAccessToken(auth.OAuthClient{
		ID: uuid.New(), ClientID: "client-abc",
	}, nil, jwtSecret)
	require.NoError(t, err)

	var captured *Actor
	handler := BearerAuth(jwtSecret, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = GetActor(r)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.Nil(t, captured, "no lookup means no way to check revocation, so refuse")
}

// ── an explicit credential wins over the cookie ──────────────────────

// sessionSeen runs SessionAuth over a stored, fully signed-in session and
// reports whether the handler saw an actor (the session's) for the given
// Authorization header.
func sessionSeen(t *testing.T, header string) bool {
	t.Helper()
	st := &stubStore{data: auth.SessionData{UserID: uuid.New(), Role: user.RoleAdmin, MFAPassed: true}}
	var got *Actor
	h := SessionAuth(st)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = GetActor(r) }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got != nil
}

func TestSessionAuth_KeyHeaderWins(t *testing.T) {
	cases := []struct {
		header      string
		wantSession bool
	}{
		{"", true},
		{"ApiKey whatever", false},
		{"Bearer whatever", false},
		// Not schemes this server authenticates: the session still counts, so
		// a reverse proxy doing HTTP Basic does not sign everyone out.
		{"Basic dXNlcjpwYXNz", true},
		{"Guest sometoken", true},
		{"Negotiate abc", true},
		// The prefixes are exactly those APIKeyAuth and BearerAuth read.
		{"apikey whatever", true},
		{"ApiKey", true},
	}
	for _, tc := range cases {
		t.Run(tc.header, func(t *testing.T) {
			require.Equal(t, tc.wantSession, sessionSeen(t, tc.header))
		})
	}
}

// A request that names a key is not given the session's reach when the key is
// bad either: nothing authenticates it.
func TestSessionAuth_KeyHeaderDoesNotReadTheSession(t *testing.T) {
	st := &stubStore{data: auth.SessionData{UserID: uuid.New(), Role: user.RoleStaff, PendingUntil: time.Now().Add(-time.Hour)}}
	h := SessionAuth(st)(ok200)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "ApiKey whatever")
	h.ServeHTTP(httptest.NewRecorder(), req)
	require.False(t, st.deleted, "the session is not even looked at, so an expired one is not swept by a key request")
}

// ── C-03 defence in depth ────────────────────────────────────────────────────

func apiKeyActor(t *testing.T, role user.Role) *Actor {
	t.Helper()
	const raw = "deadbeefdeadbeefdeadbeef12345679"
	lookup := APIKeyAuthFunc(func(context.Context, string) (auth.APIKey, user.User, bool, error) {
		return auth.APIKey{ID: uuid.New(), Scopes: []string{"tickets:read"}}, user.User{ID: uuid.New(), Role: role}, true, nil
	})
	var got *Actor
	h := APIKeyAuth(lookup, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = GetActor(r) }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "ApiKey "+raw)
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

// A key's owner must hold a role that may hold keys at all. Migration 000072
// and the lifecycle statements delete requesters' keys; this is the belt to
// their braces, for a row that gets past both.
func TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody(t *testing.T) {
	require.NotNil(t, apiKeyActor(t, user.RoleAdmin))
	require.NotNil(t, apiKeyActor(t, user.RoleStaff))
	require.Nil(t, apiKeyActor(t, user.RoleUser), "a key owned by a requester must authenticate nobody")
	require.Nil(t, apiKeyActor(t, user.Role("")), "nor one whose owner has no recognised role")
}

// The asymmetry is deliberate: a service user set to the user role is a
// requester's integration (DESIGN, A credential's life follows its owner's),
// so BearerAuth serves it, and a user-consented token acts at the owner's
// current role.
func TestBearerAuth_UserRoleServiceUserIsServed(t *testing.T) {
	a := bearerActor(t, serviceUser(func(u *user.User) { u.Role = user.RoleUser }), nil)
	require.NotNil(t, a)
	require.Equal(t, user.RoleUser, a.Role)
	require.True(t, a.Machine)
}

// The flag is computed by the session store at load; SessionAuth only carries
// it to the actor, so a restricted session's actor is restricted and an
// unrestricted one is not.
func TestSessionAuth_CarriesCleanupOnlyToTheActor(t *testing.T) {
	for _, restricted := range []bool{true, false} {
		st := &stubStore{data: auth.SessionData{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true, CleanupOnly: restricted}}
		var got *Actor
		h := SessionAuth(st)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = GetActor(r) }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		require.NotNil(t, got)
		require.Equal(t, restricted, got.CleanupOnly)
	}
}

// A session that holds no user is not a sign-in. GET /oidc/login stores the
// state, nonce and PKCE verifier in one, and so does a passkey sign-in's
// challenge; for the ten minutes it lives it must answer as no session at all
// (401), not as an actor with no role (403, "insufficient permissions").
func TestSessionAuth_ASessionWithoutAUserIsNoActor(t *testing.T) {
	cases := []struct {
		name string
		data auth.SessionData
		want bool // an actor is attached
	}{
		{"state, nonce and verifier only", auth.SessionData{OIDCState: "s", OIDCNonce: "n", OIDCCodeVerifier: "v"}, false},
		{"nothing at all", auth.SessionData{}, false},
		{"a signed-in user", auth.SessionData{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true}, true},
		{"a user who owes a second factor", auth.SessionData{UserID: uuid.New(), Role: user.RoleStaff, PendingUntil: time.Now().Add(time.Hour)}, true},
		// A signed-in browser that starts an OIDC re-authentication keeps its user.
		{"a user in the middle of a re-authentication", auth.SessionData{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true, ReauthRequested: true, OIDCState: "s"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &stubStore{data: tc.data}
			var got *Actor
			h := SessionAuth(st)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = GetActor(r) }))
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
			require.Equal(t, tc.want, got != nil)
		})
	}
}
