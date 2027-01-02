package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// Stage 3 beyond the owner's decisions written in sso_oidc_decisions_test.go:
// the same fetch rules at every load, the rules for a stored legacy http
// issuer, the sweep's backoff and what GET /admin/oidc shows.

// An https issuer that redirects to http is refused at start-up too, not only
// at a save: nothing makes an unattended load less careful than a save.
func TestInitOIDC_DoesNotFollowAnHTTPSToHTTPRedirect(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	var plainHits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { plainHits.Add(1) }))
	t.Cleanup(plain.Close)
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(front.Close)

	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: front.URL, ClientID: "c", ClientSecret: "s",
	}))
	require.Error(t, h.srv.InitOIDC(ctx))
	require.Zero(t, plainHits.Load(), "the http hop was never made")
	require.False(t, h.srv.OIDCReachableForTest())
}

// The rule is about the issuer a request sets. A 1.2 install with an http issuer
// can still save its other fields, and a save that sets another http issuer, on
// or off, is refused.
func TestSaveOIDCConfig_AStoredHTTPIssuerIsNotJudgedAgain(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	legacy := newFakeOIDC(t)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: legacy.issuer(), ClientID: legacy.clientID, ClientSecret: legacy.clientSecret,
	}))
	require.NoError(t, h.srv.InitOIDC(ctx))

	t.Run("the same issuer, another client id", func(t *testing.T) {
		res, body := sess.send(t, http.MethodPut, oidcAdminPath, map[string]any{
			"enabled": true, "issuer_url": legacy.issuer(), "client_id": legacy.clientID, "client_secret": "",
		})
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"])
	})

	t.Run("the PATCH that does not set the issuer", func(t *testing.T) {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_client_id": legacy.clientID})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	})

	t.Run("another http issuer is refused, also when it is switched off", func(t *testing.T) {
		other := newFakeOIDC(t)
		for _, enabled := range []bool{true, false} {
			res, body := putOIDC(t, sess, other.issuer(), enabled)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "enabled=%v body: %s", enabled, body)
			require.Equal(t, "invalid_url", errorCodeOf(t, body))
		}
		require.Equal(t, legacy.issuer(), adminGet(t, sess, oidcAdminPath)["issuer_url"])
	})

	t.Run("clearing the issuer is not an http issuer", func(t *testing.T) {
		res, body := sess.send(t, http.MethodPut, oidcAdminPath, map[string]any{
			"enabled": false, "issuer_url": "", "client_id": "", "client_secret": "",
		})
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	})
}

// A PATCH that turns OIDC on, or changes the client, is held to the same load
// test as the PUT: the stored issuer is fetched, and a refusal writes nothing.
func TestPatchSettings_RefusesAnOIDCSaveThatCannotBeLoaded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	idp := tlsIdP(t)
	idp.down.Store(true)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: false, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret,
	}))

	for _, body := range []map[string]any{
		{"oidc_enabled": true},
		{"oidc_enabled": true, "oidc_client_id": "another"},
	} {
		res, raw := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", body)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", raw)
		require.Equal(t, codeInvalidOIDCConfig, errorCodeOf(t, raw))
		require.False(t, oidcSettings(t, h.adminSvc, ctx).Enabled, "nothing was written")
	}

	t.Run("switching it off needs no discovery", func(t *testing.T) {
		res, raw := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_enabled": false})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", raw)
	})

	t.Run("it loads once the provider is up", func(t *testing.T) {
		idp.down.Store(false)
		res, raw := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_enabled": true})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", raw)
		require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"])
	})
}

// An hour is long to wait for a provider that is down, and a provider that stays
// down is not asked every hour for ever: the sweep tries on the first sweep after
// a failure, then on every second, fourth and eighth sweep, and no less often
// than every eighth after that.
func TestOIDCSweep_BacksOffWhileTheProviderStaysDown(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	idp := tlsIdP(t)
	idp.down.Store(true)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret,
	}))
	require.Error(t, h.srv.InitOIDC(ctx))

	var tried []int
	for sweep := 1; sweep <= 20; sweep++ {
		before := idp.hits.Load()
		h.srv.RefreshSSO(ctx)
		if idp.hits.Load() != before {
			tried = append(tried, sweep)
		}
	}
	require.Equal(t, []int{1, 2, 4, 8, 16}, tried)

	idp.down.Store(false)
	for sweep := 21; sweep <= 40 && !h.srv.OIDCReachableForTest(); sweep++ {
		h.srv.RefreshSSO(ctx)
	}
	require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"], "it loads when the provider is back")
}

// A save that works starts the sweep over: the next outage is retried at once.
func TestOIDCSweep_ASuccessfulLoadForgetsTheBackoff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	idp := tlsIdP(t)
	idp.down.Store(true)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret,
	}))
	require.Error(t, h.srv.InitOIDC(ctx))
	for i := 0; i < 2; i++ { // sweeps 1 and 2 try and fail; sweep 3 would be skipped
		h.srv.RefreshSSO(ctx)
	}

	idp.down.Store(false)
	require.NoError(t, h.srv.InitOIDC(ctx), "an administrator's save, or a restart")
	require.True(t, h.srv.OIDCReachableForTest())

	other := tlsIdP(t)
	other.down.Store(true)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: other.issuer(), ClientID: other.clientID, ClientSecret: other.clientSecret,
	}))
	before := other.hits.Load()
	h.srv.RefreshSSO(ctx)
	require.NotEqual(t, before, other.hits.Load(), "the first sweep after a success tries at once")
}

// A provider that is loaded is not fetched again by the sweep: OIDC keeps its
// own key set fresh, and a refetch has nothing to add.
func TestOIDCSweep_DoesNotRefetchALoadedProvider(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	idp := liveOIDC(t, h, sess)

	before := idp.hits.Load()
	for i := 0; i < 3; i++ {
		h.srv.RefreshSSO(context.Background())
	}
	require.Equal(t, before, idp.hits.Load())
}

// Settings an administrator saved on another replica are the ones this one
// should be running: a loaded provider built from other settings is not live,
// and the sweep loads the stored ones.
func TestOIDCSweep_LoadsSettingsThatAreNotTheLoadedOnes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	liveOIDC(t, h, sess)

	other := tlsIdP(t)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: other.issuer(), ClientID: other.clientID, ClientSecret: other.clientSecret,
	}))
	require.Equal(t, false, adminGet(t, sess, oidcAdminPath)["live"])

	h.srv.RefreshSSO(ctx)
	require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"])
	res := h.rawGet(t, "/api/v1/auth/oidc/login", nil)
	res.Body.Close()
	require.Contains(t, res.Header.Get("Location"), other.issuer()+"/authorize")
}

// The redirect URL an administrator copies into the identity provider is the
// one the app will send, stored or computed.
func TestGetOIDCConfig_ShowsTheRedirectURLInUse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	idp := liveOIDC(t, h, sess)

	computed := h.cfgBaseURL() + "/api/v1/auth/oidc/callback"
	require.Equal(t, computed, adminGet(t, sess, oidcAdminPath)["redirect_url"])

	stored := "https://old.example.test/api/v1/auth/oidc/callback"
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret, RedirectURL: stored,
	}))
	require.NoError(t, h.srv.InitOIDC(ctx))
	require.Equal(t, stored, adminGet(t, sess, oidcAdminPath)["redirect_url"])

	// A save keeps a stored one as it is, and does not replace it with the default.
	res, body := putOIDC(t, sess, idp.issuer(), true)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Equal(t, stored, oidcSettings(t, h.adminSvc, ctx).RedirectURL)
	login := h.rawGet(t, "/api/v1/auth/oidc/login", nil)
	login.Body.Close()
	loc, err := url.Parse(login.Header.Get("Location"))
	require.NoError(t, err)
	require.Equal(t, stored, loc.Query().Get("redirect_uri"))
}

// Not echoing what discovery said holds for the refusals too: the body is one
// fixed sentence per code.
func TestSaveOIDCConfig_RefusalBodiesAreFixed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	broken := tlsIdP(t)
	broken.down.Store(true)

	res, body := putOIDC(t, sess, broken.issuer(), true)
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
	var out struct {
		Error struct{ Code, Message string }
	}
	require.NoError(t, json.Unmarshal(body, &out))
	require.Equal(t, codeInvalidOIDCConfig, out.Error.Code)
	require.Contains(t, out.Error.Message, "nothing was saved")
}

// Review F1. A 1.2 or beta install that ever saved OIDC has the default redirect
// URL frozen in the setting (the old PUT filled it in). A save now stores the
// default as blank, so the install stops being frozen without anyone knowing.
func TestSaveOIDCConfig_UnfreezesAStoredRedirectURLThatIsTheDefault(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	idp := tlsIdP(t)

	computed := h.cfgBaseURL() + "/api/v1/auth/oidc/callback"
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret, RedirectURL: computed,
	}))

	res, body := putOIDC(t, sess, idp.issuer(), true)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Empty(t, oidcSettings(t, h.adminSvc, ctx).RedirectURL, "the frozen default is gone")
	require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"])
}

// Review F1, the remedy the banner gives. Clearing the stored redirect URL
// (PATCH oidc_redirect_url "") is what moves sign-in to this instance's address
// and what clears the warning; registering the new address at the identity
// provider alone changes nothing.
func TestPatchSettings_ClearingAStaleRedirectURLFixesIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	idp := liveOIDC(t, h, sess)

	stale := "https://old.example.test/api/v1/auth/oidc/callback"
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret, RedirectURL: stale,
	}))
	require.NoError(t, h.srv.InitOIDC(ctx))
	require.Contains(t, adminGet(t, sess, securityWarningsPath), warnOIDCRedirectURL)

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_redirect_url": ""})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.NotContains(t, adminGet(t, sess, securityWarningsPath), warnOIDCRedirectURL)
	require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"])
	login := h.rawGet(t, "/api/v1/auth/oidc/login", nil)
	login.Body.Close()
	loc, err := url.Parse(login.Header.Get("Location"))
	require.NoError(t, err)
	require.Equal(t, h.cfgBaseURL()+"/api/v1/auth/oidc/callback", loc.Query().Get("redirect_uri"))
}

// Review F2. An administrator who switches OIDC off on one replica (the identity
// provider was compromised, say) must not leave the others signing people in
// until they restart: the sweep converges on "off" as it does on a new issuer.
func TestOIDCSweep_UnloadsAProviderThatWasSwitchedOffElsewhere(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	idp := liveOIDC(t, h, sess)

	// Another replica's save: the store changes, this process is not told.
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: false, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret,
	}))
	require.True(t, h.srv.OIDCReachableForTest(), "precondition: this replica still runs it")

	h.srv.RefreshSSO(ctx)
	require.False(t, h.srv.OIDCReachableForTest(), "the sweep unloaded it")
	res := h.rawGet(t, "/api/v1/auth/oidc/login", nil)
	res.Body.Close()
	require.NotEqual(t, http.StatusFound, res.StatusCode, "sign-in through it has stopped")
}
