package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// The OIDC fetches (discovery, the key set, the token exchange) go through the
// one client SAML's metadata fetch uses: the caller's TLS roots, a timeout, a
// body cap and no redirect from https to http.

func tlsConfig(idp *fakeIDP) auth.OIDCConfig {
	cfg := idp.config("https://app.test/callback")
	cfg.HTTPClient = idp.srv.Client()
	return cfg
}

func TestNewOIDCProvider_UsesTheClientItIsGiven(t *testing.T) {
	idp := newFakeIDPTLS(t)

	_, err := auth.NewOIDCProvider(context.Background(), idp.config("https://app.test/callback"))
	require.Error(t, err, "a certificate nobody vouched for is not accepted by default")

	p, err := auth.NewOIDCProvider(context.Background(), tlsConfig(idp))
	require.NoError(t, err)

	idp.stage(idp.mint(t, idpClaims{Subject: "sub-tls", Email: "tls@example.com", EmailVerified: true, Nonce: "n"}))
	tok, err := p.Exchange(context.Background(), "the-code", "the-verifier")
	require.NoError(t, err, "the token exchange trusts the same roots")
	raw, _ := tok.Extra("id_token").(string)
	_, err = p.VerifyIDToken(context.Background(), raw, "n")
	require.NoError(t, err, "so does the key set")
}

func TestNewOIDCProvider_RefusesEndpointsThatAreNotHTTPSOnAnHTTPSIssuer(t *testing.T) {
	for _, field := range []string{"token_endpoint", "jwks_uri", "authorization_endpoint"} {
		t.Run(field, func(t *testing.T) {
			idp := newFakeIDPTLS(t)
			idp.discoveryPatch = func(doc map[string]any) { doc[field] = "http://idp.example.test/" + field }
			p, err := auth.NewOIDCProvider(context.Background(), tlsConfig(idp))
			require.Error(t, err)
			require.Nil(t, p)
			require.Contains(t, err.Error(), field)
			require.Contains(t, err.Error(), "https")
		})
	}
}

// A 1.2 install may hold an http issuer. It keeps loading, with the endpoints
// its own document names.
func TestNewOIDCProvider_AnHTTPIssuerKeepsLoadingWithItsHTTPEndpoints(t *testing.T) {
	idp := newFakeIDP(t)
	p, err := auth.NewOIDCProvider(context.Background(), idp.config("http://app.test/callback"))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(p.Config.Endpoint.TokenURL, "http://"))
}

func TestNewOIDCProvider_DoesNotFollowAnHTTPSToHTTPRedirect(t *testing.T) {
	var plainHits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { plainHits.Add(1) }))
	defer plain.Close()

	t.Run("the discovery document", func(t *testing.T) {
		plainHits.Store(0)
		front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusFound)
		}))
		defer front.Close()
		_, err := auth.NewOIDCProvider(context.Background(), auth.OIDCConfig{
			Enabled: true, IssuerURL: front.URL, ClientID: "c", ClientSecret: "s", HTTPClient: front.Client(),
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "redirects to http")
		require.Zero(t, plainHits.Load(), "the http hop was never made")
	})

	t.Run("the key set", func(t *testing.T) {
		plainHits.Store(0)
		idp := newFakeIDPTLS(t)
		idp.discoveryPatch = func(doc map[string]any) {
			// Still https, so the document passes; the server it names redirects.
			doc["jwks_uri"] = idp.issuer() + "/moved"
		}
		// /moved is not served by the fake: wrap it to redirect to plain http.
		orig := idp.srv.Config.Handler
		idp.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/moved" {
				http.Redirect(w, r, plain.URL, http.StatusFound)
				return
			}
			orig.ServeHTTP(w, r)
		})
		p, err := auth.NewOIDCProvider(context.Background(), tlsConfig(idp))
		require.NoError(t, err)
		raw := idp.mint(t, idpClaims{Subject: "s", Nonce: "n"})
		_, err = p.VerifyIDToken(context.Background(), raw, "n")
		require.Error(t, err)
		require.Zero(t, plainHits.Load())
	})

	t.Run("the token exchange", func(t *testing.T) {
		plainHits.Store(0)
		idp := newFakeIDPTLS(t)
		idp.discoveryPatch = func(doc map[string]any) { doc["token_endpoint"] = idp.issuer() + "/moved" }
		orig := idp.srv.Config.Handler
		idp.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/moved" {
				http.Redirect(w, r, plain.URL, http.StatusTemporaryRedirect)
				return
			}
			orig.ServeHTTP(w, r)
		})
		p, err := auth.NewOIDCProvider(context.Background(), tlsConfig(idp))
		require.NoError(t, err)
		_, err = p.Exchange(context.Background(), "the-code", "the-verifier")
		require.Error(t, err)
		require.Zero(t, plainHits.Load(), "the code and the client secret were not sent over http")
	})
}
