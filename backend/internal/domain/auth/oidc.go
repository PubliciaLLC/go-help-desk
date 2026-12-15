package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

// ErrNonceMismatch reports an ID token whose nonce claim does not match the one
// issued with the authorization request that began this login.
var ErrNonceMismatch = errors.New("oidc: id token nonce mismatch")

// ErrWrongAuthorizedParty reports an ID token whose azp claim names another
// client than ours: a token issued to someone else that lists this client among
// its audiences is not a token for this login (OIDC Core 3.1.3.7, rule 4).
var ErrWrongAuthorizedParty = errors.New("oidc: id token was issued to another client")

// OIDCConfig defines the configuration required to connect
// to an OpenID Connect identity provider.
type OIDCConfig struct {
	Enabled bool

	IssuerURL string

	ClientID string

	ClientSecret string

	RedirectURL string

	// HTTPClient supplies the TLS roots for every fetch from the provider
	// (discovery, the key set, the token exchange). Nil means the default
	// transport. Tests give one that trusts their TLS server; see idpClient for
	// what is added to it.
	HTTPClient *http.Client
}

// OIDCProvider represents an initialized OIDC authorization provider.
type OIDCProvider struct {
	Config   *oauth2.Config
	Verifier *oidc.IDTokenVerifier

	// Issuer is the issuer the provider was discovered at. The authorization
	// response's iss parameter (RFC 9207) is held to it.
	Issuer string

	// fetchTimeout bounds the token exchange; zero means oidcFetchTimeout.
	// A field so a test can shorten it, nothing else sets it.
	fetchTimeout time.Duration

	// httpClient is the config's HTTPClient, for the token exchange.
	httpClient *http.Client
}

func (p *OIDCProvider) exchangeTimeout() time.Duration {
	if p.fetchTimeout > 0 {
		return p.fetchTimeout
	}
	return oidcFetchTimeout
}

// OIDCClaims contains the standard identity claims returned
// in an OpenID Connect ID token.
type OIDCClaims struct {
	Subject string `json:"sub"`

	Email string `json:"email"`

	// EmailVerified is true for the boolean true and for the string "true", which
	// AWS Cognito sends; anything else is false, and never an error (see
	// UnmarshalJSON).
	EmailVerified bool `json:"email_verified"`

	Name string `json:"name"`

	GivenName string `json:"given_name"`

	FamilyName string `json:"family_name"`

	PreferredUsername string `json:"preferred_username"`

	// AMR lists how the provider authenticated the user (RFC 8176). Entra
	// sends it in v2.0 ID tokens only when `amr` is added as an optional
	// claim on the app registration.
	AMR amrList `json:"amr"`

	// ACR is the authentication context class reference (OIDC Core 2): a
	// string, and absent (never an error) when it is anything else. The profile
	// the administrator chose decides whether the REFEDS MFA value counts.
	ACR acrValue `json:"acr"`

	// AuthTime is when the provider authenticated the person, in seconds since
	// the epoch (OIDC Core 2.). Zero when the provider does not send it, or
	// sends something that is not a number: a sign-in never fails because of it.
	AuthTime authTime `json:"auth_time"`
}

// UnmarshalJSON reads the claims, with email_verified read by looseBool. The
// field stays a bool for everything that reads it.
func (c *OIDCClaims) UnmarshalJSON(raw []byte) error {
	type plain OIDCClaims // no methods, so no recursion
	aux := struct {
		*plain
		EmailVerified looseBool `json:"email_verified"`
	}{plain: (*plain)(c)}
	if err := json.Unmarshal(raw, &aux); err != nil {
		return err
	}
	c.EmailVerified = bool(aux.EmailVerified)
	return nil
}

// AuthenticatedAt is AuthTime as a time, zero when the provider sent none.
func (c OIDCClaims) AuthenticatedAt() time.Time {
	if c.AuthTime <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(c.AuthTime), 0)
}

// authTime reads auth_time as the NumericDate it is (RFC 7519): any JSON
// number, whole or not, truncated to seconds. Anything else (a string, null, an
// array) reads as absent rather than as an error. Decoding it as int64 made a
// token with "auth_time": 1700000000.5, which go-oidc itself accepts, fail every
// sign-in from that provider with an internal error.
type authTime int64

func (t *authTime) UnmarshalJSON(b []byte) error {
	*t = 0
	// json.Number would also take the string "1700000000"; only a number is one.
	if len(b) == 0 || (b[0] != '-' && (b[0] < '0' || b[0] > '9')) {
		return nil
	}
	var f float64
	err := json.Unmarshal(b, &f)
	if err != nil || f <= 0 || f > math.MaxInt64/2 {
		return nil
	}
	*t = authTime(f)
	return nil
}

// looseBool reads a claim that is a boolean by the specification and a string
// from some providers. Only true and "true" are true. Every other value, of any
// type, is false rather than an error: decoding the claim as a plain bool made a
// provider that sent a string fail every sign-in as an internal error, and the
// claim only ever decides whether an address counts, where "no" is the safe
// answer to anything unclear. go-oidc's own UserInfo reads the claim the same way.
type looseBool bool

func (b *looseBool) UnmarshalJSON(raw []byte) error {
	*b = false
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	switch t := v.(type) {
	case bool:
		*b = looseBool(t)
	case string:
		*b = t == "true"
	}
	return nil
}

// amrList accepts amr as the array OIDC Core specifies or as a single string.
// Before amr was read at all, a provider that sent a string broke nothing;
// failing to decode one would turn every sign-in from it into a 500.
type amrList []string

func (l *amrList) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*l = amrList{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*l = many
	return nil
}

// AssertedMFA reports whether the provider says the user completed a second
// factor: "mfa" in amr, the RFC 8176 value Entra, Okta and others send. A
// provider that sends no amr fails closed — the sign-in still succeeds, it
// just does not count as having proved a factor. It is AssertedMFAUnder with
// the none profile; the callback reads the administrator's.
func (c OIDCClaims) AssertedMFA() bool {
	return c.AssertedMFAUnder(OIDCMFAProfileNone)
}

// oidcFetchTimeout bounds discovery, JWKS fetches and token exchange. Discovery
// and the key fetch get it from the client NewOIDCProvider puts on its context;
// the exchange runs on the caller's context, so Exchange sets it itself.
const oidcFetchTimeout = 15 * time.Second

// oidcMaxResponseBytes bounds a discovery document or key set. Real ones are a
// few KiB; the token response is capped at 1 MiB by golang.org/x/oauth2.
const oidcMaxResponseBytes = 1 << 20

// NewOIDCProvider initializes an OIDC provider using discovery.
func NewOIDCProvider(
	ctx context.Context,
	cfg OIDCConfig,
) (*OIDCProvider, error) {

	// go-oidc uses http.DefaultClient unless one is in the context: no timeout
	// at all. Discovery runs synchronously at startup, so a tarpit issuer hung
	// the boot indefinitely. This context reaches discovery and the key set
	// only; Exchange builds its own client the same way.
	//
	// Not address-guarded, for the same reason as the SAML metadata fetch (see
	// idpClient). The same client reads the discovery document and, later, the
	// key set, so it also caps the body of each, and an https issuer is never
	// redirected to http by either.
	issuerURL, _ := url.Parse(cfg.IssuerURL)
	ctx = oidc.ClientContext(ctx, idpClient(cfg.HTTPClient, oidcFetchTimeout, oidcMaxResponseBytes, issuerURL))

	provider, err := oidc.NewProvider(
		ctx,
		cfg.IssuerURL,
	)

	if err != nil {
		return nil, fmt.Errorf(
			"OIDC discovery for issuer %q: %w",
			cfg.IssuerURL,
			err,
		)
	}

	// The discovery document decides where the code and the client secret go (the
	// token endpoint), whose ID tokens verify (the key set) and where the person
	// is sent. An https issuer that names an endpoint that is not https is refused.
	// An issuer that is not https is a stored legacy one (a save refuses a new
	// one), and keeps the endpoints its own document names.
	if issuerURL != nil && issuerURL.Scheme == "https" {
		var doc struct {
			JWKSURI string `json:"jwks_uri"`
		}
		if err := provider.Claims(&doc); err != nil {
			return nil, fmt.Errorf("OIDC discovery for issuer %q: reading the discovery document: %w", cfg.IssuerURL, err)
		}
		endpoint := provider.Endpoint()
		for _, e := range []struct{ name, raw string }{
			{"authorization_endpoint", endpoint.AuthURL},
			{"token_endpoint", endpoint.TokenURL},
			{"jwks_uri", doc.JWKSURI},
		} {
			if u, err := url.Parse(e.raw); err != nil || u.Scheme != "https" {
				return nil, fmt.Errorf("OIDC discovery for issuer %q: %s is not an https URL: an https issuer must name https endpoints", cfg.IssuerURL, e.name)
			}
		}
	}

	verifier := provider.Verifier(
		&oidc.Config{
			ClientID: cfg.ClientID,
		},
	)

	oauthCfg := &oauth2.Config{
		ClientID: cfg.ClientID,

		ClientSecret: cfg.ClientSecret,

		Endpoint: provider.Endpoint(),

		RedirectURL: cfg.RedirectURL,

		Scopes: []string{
			"openid",
			"profile",
			"email",
		},
	}

	return &OIDCProvider{
		Config:   oauthCfg,
		Verifier: verifier,
		Issuer:   cfg.IssuerURL,

		httpClient: cfg.HTTPClient,
	}, nil
}

// AuthRequest is the result of starting a login: the URL to send the visitor
// to, plus the two per-login secrets the callback needs to finish it.
//
// Nonce and Verifier must be stored against the visitor's session and are
// useless — in fact dangerous — if shared between logins. They exist as one
// struct so a caller cannot generate the URL and forget to keep them.
type AuthRequest struct {
	URL string

	// Nonce is echoed by the IdP in the ID token, binding that token to this
	// authorization request.
	Nonce string

	// Verifier is the PKCE code_verifier. Its S256 challenge goes to the IdP
	// now; the verifier itself is presented at token exchange, proving the
	// exchange comes from whoever started the login.
	Verifier string
}

// AuthorizationURL creates the redirect URL to the OIDC provider, along with
// the nonce and PKCE verifier that must survive until the callback.
//
// access_type=offline is deliberately not requested: it asks the IdP for a
// refresh token, and this application neither stores nor uses one. Asking for
// a standing grant we throw away is gratuitous.
func (p *OIDCProvider) AuthorizationURL(state string) AuthRequest {
	return p.authorizationURL(state)
}

// AuthorizationURLForReauth is AuthorizationURL for a sign-in that must prove
// the person is here now (C-02): prompt=login makes the provider ask for
// credentials and max_age=0 says no earlier authentication is recent enough.
// Whether the provider honoured it is checked at the callback, from auth_time.
func (p *OIDCProvider) AuthorizationURLForReauth(state string) AuthRequest {
	return p.authorizationURL(state,
		oauth2.SetAuthURLParam("prompt", "login"),
		oauth2.SetAuthURLParam("max_age", "0"),
	)
}

func (p *OIDCProvider) authorizationURL(state string, extra ...oauth2.AuthCodeOption) AuthRequest {

	// uuid.New draws from crypto/rand; this matches how state is generated.
	nonce := uuid.New().String()

	// PKCE generation is left to oauth2 rather than hand-rolled.
	verifier := oauth2.GenerateVerifier()

	return AuthRequest{
		URL: p.Config.AuthCodeURL(
			state,
			append([]oauth2.AuthCodeOption{
				oidc.Nonce(nonce),
				oauth2.S256ChallengeOption(verifier),
			}, extra...)...,
		),
		Nonce:    nonce,
		Verifier: verifier,
	}
}

// Exchange exchanges the authorization code returned by the provider, proving
// via the PKCE verifier that this exchange belongs to the login that started it.
func (p *OIDCProvider) Exchange(
	ctx context.Context,
	code string,
	verifier string,
) (*oauth2.Token, error) {

	// The client rides on the context: oauth2 takes it from there, and with
	// none it uses http.DefaultClient, which waits forever. Set here rather
	// than at the call so no caller can forget it. It is the discovery client's
	// kind: the code and the client secret go only to an https token endpoint
	// that stays https.
	tokenURL, _ := url.Parse(p.Config.Endpoint.TokenURL)
	ctx = oidc.ClientContext(ctx, idpClient(p.httpClient, p.exchangeTimeout(), oidcMaxResponseBytes, tokenURL))

	return p.Config.Exchange(
		ctx,
		code,
		oauth2.VerifierOption(verifier),
	)
}

// VerifyIDToken validates the ID token signature and claims, then checks that
// its nonce matches the one issued for this login.
//
// The nonce check is not optional and is why the caller must pass one: a token
// minted for a different session, or replayed from an earlier one, satisfies
// every signature and audience check just as well as a fresh one.
func (p *OIDCProvider) VerifyIDToken(
	ctx context.Context,
	rawIDToken string,
	nonce string,
) (*oidc.IDToken, error) {

	idToken, err := p.Verifier.Verify(
		ctx,
		rawIDToken,
	)

	if err != nil {
		return nil, err
	}

	// An empty expected nonce would otherwise match a token carrying no nonce
	// at all, quietly reinstating the defect this check exists to close.
	if nonce == "" || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(nonce)) != 1 {
		return nil, ErrNonceMismatch
	}

	// azp, when the provider sends it, is the client the token was issued to.
	// go-oidc checks the audience but not this. A claim that is not a string is
	// a token this client cannot make sense of.
	var party struct {
		AZP string `json:"azp"`
	}
	if err := idToken.Claims(&party); err != nil {
		return nil, fmt.Errorf("reading the azp claim: %w", err)
	}
	if party.AZP != "" && party.AZP != p.Config.ClientID {
		return nil, ErrWrongAuthorizedParty
	}

	return idToken, nil
}
