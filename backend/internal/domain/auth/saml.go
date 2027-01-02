// Package auth contains SAML provider configuration and session helpers.
package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	dsig "github.com/russellhaering/goxmldsig"
)

// metadataFetchTimeout bounds the IdP metadata fetch. It runs while SAML is
// being (re)configured, so an IdP that accepts the connection and then stalls
// would otherwise hang the reload indefinitely, with the admin UI simply never
// returning.
const metadataFetchTimeout = 15 * time.Second

// maxMetadataBytes bounds the IdP metadata document read from a URL. Real
// metadata, even a federation's with hundreds of entities, is well under it.
const maxMetadataBytes = 4 << 20

// SAMLHandoverMaxAge is how long the SAML library's own "token" cookie, and
// the JWT inside it, stay valid. The library's default is an hour, but the
// cookie only carries the assertion from the ACS to /auth/saml/complete, one
// redirect later, where it is spent (#337). The lifetime matters only for a
// copy that never got there. Five minutes, not seconds, because the JWT's
// expiry is checked against the clock of whichever replica serves /complete.
const SAMLHandoverMaxAge = 5 * time.Minute

// HandoverCodec is the library's JWT session codec with one change: every
// token it mints carries a random jti.
//
// /auth/saml/complete records each hand-over cookie it accepts by the SHA-256
// of the JWT's header.payload, and refuses one it has seen before (#337).
// Without a jti, that payload is the assertion's attributes plus iat, nbf and
// exp at one-second precision, so one person signing in twice within the
// same second gets two tokens whose header.payload is byte-for-byte equal,
// and the second, genuine sign-in is refused as a replay. The jti makes each
// token's header.payload, and so its spend key, unique.
type HandoverCodec struct {
	samlsp.JWTSessionCodec
	// ReauthRequestIDs are the requests this browser holds that asked the
	// provider to authenticate the person again. Set per request by the ACS.
	ReauthRequestIDs []string
}

// New builds the session exactly as the embedded codec does, then sets a
// random jti on it (see HandoverCodec for why).
//
// The claims are returned by value: the embedded Encode and the /complete
// handler both type-assert to samlsp.JWTSessionClaims, not a pointer, and
// Encode panics on anything else.
func (c HandoverCodec) New(assertion *saml.Assertion) (samlsp.Session, error) {
	sess, err := c.JWTSessionCodec.New(assertion)
	if err != nil {
		return nil, err
	}

	// The embedded codec returns this type today. If an upgrade changes that,
	// fail the sign-in rather than mint a token without a jti, which would
	// bring back the same-second collision.
	claims, ok := sess.(samlsp.JWTSessionClaims)
	if !ok {
		return nil, fmt.Errorf("expected samlsp.JWTSessionClaims, got %T", sess)
	}

	// 128 random bits: a collision between two live tokens is not a case to
	// plan for.
	jtiBytes := make([]byte, 16)
	if _, err := rand.Read(jtiBytes); err != nil {
		return nil, fmt.Errorf("generating jti: %w", err)
	}
	claims.ID = base64.RawURLEncoding.EncodeToString(jtiBytes)
	// Whatever the provider sent under the reserved prefix is dropped before
	// anything of ours is written there.
	dropReservedSAMLAttrs(claims.Attributes)
	setSAMLProvider(claims.Attributes, assertion)
	setSAMLAuthnInstant(claims.Attributes, assertion)
	setSAMLAuthnContext(claims.Attributes, assertion)
	setSAMLReauth(claims.Attributes, assertion, c.ReauthRequestIDs)
	return claims, nil
}

// NewHandoverCodec constructs a HandoverCodec from SAML options, configured
// with the handover lifetime.
func NewHandoverCodec(opts samlsp.Options) HandoverCodec {
	codec := samlsp.DefaultSessionCodec(opts)
	codec.MaxAge = SAMLHandoverMaxAge
	return HandoverCodec{JWTSessionCodec: codec}
}

// SAMLConfig holds the parameters needed to initialise a SAML service provider.
type SAMLConfig struct {
	// BaseURL is the external root URL of this service, e.g. https://helpdesk.example.com
	BaseURL string
	// MetadataURL is the URL of the IdP's SAML 2.0 metadata XML. It is fetched.
	MetadataURL string
	// MetadataXML is the IdP's SAML 2.0 metadata itself, as pasted. When it is
	// set, MetadataURL is ignored and nothing is fetched (#461). The two are
	// alternatives; both API doors refuse a save that sets both, so both set
	// can only come from a direct database edit, and the XML wins.
	MetadataXML []byte
	// CertPEM and KeyPEM are the PEM-encoded SP signing certificate and private key.
	CertPEM []byte
	KeyPEM  []byte
	// SignRequests signs every authentication request with KeyPEM, which must
	// then be RSA (CheckSAMLSigningKey).
	SignRequests bool
	// HTTPSOnly refuses a metadata URL that is not https, so nothing is fetched.
	// For the periodic refresh, which runs unattended and may swap what the SP
	// trusts.
	HTTPSOnly bool
	// HTTPClient fetches the metadata URL. Nil means a client with
	// metadataFetchTimeout. Tests give one that trusts their TLS server.
	HTTPClient *http.Client
}

// NewSAMLMiddleware constructs a crewjam/saml middleware for the given config.
// CertPEM and KeyPEM are the raw PEM bytes — no files on disk are required.
//
// ctx bounds the IdP metadata fetch; see metadataFetchTimeout.
//
// The SP metadata will be served at {BaseURL}/api/v1/auth/saml/metadata and
// the assertion consumer service at {BaseURL}/api/v1/auth/saml/acs.
func NewSAMLMiddleware(ctx context.Context, cfg SAMLConfig) (*samlsp.Middleware, error) {
	keyPair, err := tls.X509KeyPair(cfg.CertPEM, cfg.KeyPEM)
	if err != nil {
		return nil, fmt.Errorf("parsing SAML certificate/key pair: %w", err)
	}
	keyPair.Leaf, err = x509.ParseCertificate(keyPair.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("parsing SAML leaf certificate: %w", err)
	}

	// The SP root URL is set to the API auth prefix so that the computed
	// ACS and metadata URLs match our registered routes:
	//   {baseURL}/api/v1/auth/saml/acs
	//   {baseURL}/api/v1/auth/saml/metadata
	//
	// The trailing slash is load-bearing, not cosmetic: samlsp.DefaultServiceProvider
	// builds those two URLs via url.ResolveReference(&url.URL{Path: "saml/metadata"})
	// (and "saml/acs"), which is RFC 3986 §5.3 relative resolution — it replaces
	// everything after the LAST slash in the base path, not everything after the
	// base path itself. Without the trailing slash, "auth" is what gets replaced,
	// producing {baseURL}/api/v1/saml/metadata: one path segment short of the
	// route this server actually registers. samlsp.Middleware.ServeHTTP compares
	// r.URL.Path against that computed value with ==, so every real request to
	// the registered route missed it and fell through to a 404 — SAML could
	// never complete a login or serve its own metadata to an IdP, regardless of
	// how correctly everything else here is configured. Caught by a test for an
	// unrelated #304 regression (there was previously no test exercising the SAML
	// metadata route through the live server at all) rather than anything about
	// this function's own logic, which is why it went unnoticed until now.
	spURL, err := url.Parse(cfg.BaseURL + "/api/v1/auth/")
	if err != nil {
		return nil, fmt.Errorf("parsing SP base URL: %w", err)
	}

	var idpMeta *saml.EntityDescriptor
	if len(cfg.MetadataXML) > 0 {
		idpMeta, err = ParseIdPMetadataXML(cfg.MetadataXML)
		if err != nil {
			return nil, fmt.Errorf("parsing IdP metadata XML: %w", err)
		}
	} else {
		idpMeta, err = LoadIdPMetadataURL(ctx, cfg.MetadataURL, cfg.HTTPClient, cfg.HTTPSOnly)
		if err != nil {
			return nil, err
		}
	}

	// samlsp.Options wants a crypto.Signer, not specifically an RSA key —
	// tls.X509KeyPair above happily parses and validates an ECDSA or Ed25519
	// pair too, so asserting straight to *rsa.PrivateKey turned a
	// well-formed non-RSA keypair into an unrecovered panic (a 500 with no
	// useful message) instead of the plain configuration error this is.
	// RSA or ECDSA only: samlsp.New panics on any other signer.
	var signer crypto.Signer
	switch key := keyPair.PrivateKey.(type) {
	case *rsa.PrivateKey:
		signer = key
	case *ecdsa.PrivateKey:
		signer = key
	default:
		return nil, fmt.Errorf("the SAML private key must be RSA or ECDSA (got %T)", key)
	}
	opts := samlsp.Options{
		URL:         *spURL,
		Key:         signer,
		Certificate: keyPair.Leaf,
		IDPMetadata: idpMeta,
	}
	mw, err := samlsp.New(opts)
	if err != nil {
		return nil, err
	}
	// The NameID is the account's permanent key (users.saml_subject), so it has
	// to be the same value every time the same person signs in. Left empty, the
	// library requests "transient", which Entra and others answer with a random
	// value per sign-in: every account then worked for exactly one sign-in.
	// The format in the request overrides the one set in the IdP's own
	// application settings.
	mw.ServiceProvider.AuthnNameIDFormat = saml.PersistentNameIDFormat
	if cfg.SignRequests {
		if err := CheckSAMLSigningKey(cfg.CertPEM, cfg.KeyPEM); err != nil {
			return nil, err
		}
		// Set here, not with Options.SignRequest, which picks SHA-1 for an RSA
		// key. The library then also publishes the signing certificate and
		// AuthnRequestsSigned="true" in the SP metadata.
		mw.ServiceProvider.SignatureMethod = dsig.RSASHA256SignatureMethod
	}
	mw.OnError = onACSError
	// Both lifetimes: the cookie's Max-Age, and the JWT's exp, which is what
	// is actually enforced (a browser can keep a cookie past its Max-Age).
	// Use HandoverCodec to ensure each minted JWT gets a random jti; without
	// it, two mints for one person in the same second share the same
	// header.payload, and the spend (keyed on SHA-256 of header.payload)
	// wrongly rejects the second sign-in (#337).
	codec := NewHandoverCodec(opts)
	session := samlsp.DefaultSessionProvider(opts)
	session.MaxAge = SAMLHandoverMaxAge
	session.Codec = codec
	// Host-only, like the session cookie: /complete is on this host, and the
	// library's default would send the token to every subdomain too.
	session.Domain = ""
	// The "token" cookie is set on the ACS response and read by /complete,
	// a top-level GET that the ACS redirects to, so Lax is enough. Explicit,
	// so it does not rest on each browser's default.
	session.SameSite = http.SameSiteLaxMode
	mw.Session = session

	// The tracking cookie ("saml_" + RelayState) has to come back on the IdP's
	// cross-site POST to the ACS, which only SameSite=None allows. Set on the
	// tracker alone: opts.CookieSameSite would put None on "token" as well.
	// Over http it is left unset, because browsers reject None without
	// Secure (the library sets Secure only for an https ACS); Lax would be
	// worse than unset there, since Chrome's two-minute POST allowance
	// applies only to cookies with no SameSite at all (#399).
	tracker := samlsp.DefaultRequestTracker(opts, &mw.ServiceProvider)
	if spURL.Scheme == "https" {
		tracker.SameSite = http.SameSiteNoneMode
	}
	mw.RequestTracker = hostOnlyTracker{tracker}
	return mw, nil
}

// CheckSAMLSigningKey refuses a pair that cannot sign requests. RSA only:
// Microsoft Entra ID accepts nothing but RSA-SHA256, and the library's ECDSA
// signatures are not in the form XML Signature defines.
func CheckSAMLSigningKey(certPEM, keyPEM []byte) error {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("parsing SAML certificate/key pair: %w", err)
	}
	if _, ok := pair.PrivateKey.(*rsa.PrivateKey); !ok {
		return errors.New("signed SAML requests need an RSA certificate and key; regenerate the certificate, or upload an RSA pair")
	}
	return nil
}

// hostOnlyTracker deletes the tracking cookie the way it was set. The library's
// StopTrackingRequest adds Domain=<ACS host>, which names a different cookie
// from the host-only one TrackRequest set, so on a real host the original
// survived until it expired.
type hostOnlyTracker struct{ samlsp.CookieRequestTracker }

func (t hostOnlyTracker) StopTrackingRequest(w http.ResponseWriter, r *http.Request, index string) error {
	name := t.NamePrefix + index
	if _, err := r.Cookie(name); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: "", Path: t.ServiceProvider.AcsURL.Path, MaxAge: -1,
		HttpOnly: true, Secure: t.ServiceProvider.AcsURL.Scheme == "https", SameSite: t.SameSite,
	})
	return nil
}

// SPMetadata is the SP metadata this instance serves: the library's, minus what
// the app does not serve. Single logout is not supported (no route ends a
// session on the IdP's word), and assertions arrive only by HTTP-POST.
func SPMetadata(sp *saml.ServiceProvider) *saml.EntityDescriptor {
	md := sp.Metadata()
	for i := range md.SPSSODescriptors {
		d := &md.SPSSODescriptors[i]
		d.SingleLogoutServices = nil
		d.AssertionConsumerServices = slices.DeleteFunc(d.AssertionConsumerServices, func(e saml.IndexedEndpoint) bool {
			return e.Binding != saml.HTTPPostBinding
		})
	}
	return md
}

// statusInvalidNameIDPolicy is the second-level status an identity provider
// answers with when it cannot issue the NameID format the request named.
const statusInvalidNameIDPolicy = "urn:oasis:names:tc:SAML:2.0:status:InvalidNameIDPolicy"

// onACSError is the ACS's error handler. Every refusal, whatever the cause (a
// response that does not verify, an IdP-initiated one, a missing tracking
// cookie, a replayed assertion), is a 303 to the login page with one of two
// constant codes, where the library's handler wrote a bare 403 that tells the
// person nothing. Nothing from the response or the error reaches the browser;
// the boundary logs the reason (see buildSAMLMiddleware).
//
// What this does and does not prove. The library has checked the response's
// destination, InResponseTo, issue time and issuer before it looks at the
// status, but not its signature: it returns the bad status first, so an error
// response with a missing or invalid signature still gets here. (Identity
// providers commonly leave error responses unsigned, so requiring one would
// break this.) An unproven response can therefore choose between the two
// fixed redirects below; both targets and messages are constants.
func onACSError(w http.ResponseWriter, r *http.Request, err error) {
	// The NameID code belongs to the status check, so only a response refused
	// for its status gets it, whatever the XML says.
	code := "saml_refused"
	var invalid *saml.InvalidResponseError
	var badStatus saml.ErrBadStatus
	if errors.As(err, &invalid) && errors.As(invalid.PrivateErr, &badStatus) && refusesNameIDPolicy(invalid.Response) {
		code = "saml_nameid_format"
	}
	http.Redirect(w, r, "/login?error="+code, http.StatusSeeOther)
}

// refusesNameIDPolicy reports whether a response's status carries the nested
// InvalidNameIDPolicy code.
func refusesNameIDPolicy(response string) bool {
	var resp saml.Response
	if xml.Unmarshal([]byte(response), &resp) != nil {
		return false
	}
	nested := resp.Status.StatusCode.StatusCode
	return nested != nil && nested.Value == statusInvalidNameIDPolicy
}

// LoadIdPMetadataURL is the URL half of NewSAMLMiddleware: fetch (timeout,
// 4 MiB cap, https never redirected to http), parse, and the signing-certificate
// check. Pasted XML gets that check at save; fetched metadata gets it here, so
// startup, a save and the hourly refresh all refuse what pasted XML always did:
// no signing certificate, or one that does not parse. The library fails every
// sign-in in either case, so such metadata must not replace a working
// configuration (or load at all). A save calls it on its own to refuse a URL
// that does not load before anything is stored.
func LoadIdPMetadataURL(ctx context.Context, rawURL string, client *http.Client, httpsOnly bool) (*saml.EntityDescriptor, error) {
	idpMeta, err := fetchIdPMetadata(ctx, rawURL, client, httpsOnly)
	if err != nil {
		return nil, err
	}
	if err := checkIdPSigningCerts(idpMeta); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrIdPMetadataInvalid, err)
	}
	return idpMeta, nil
}

// fetchIdPMetadata fetches and parses the IdP metadata at rawURL.
func fetchIdPMetadata(ctx context.Context, rawURL string, client *http.Client, httpsOnly bool) (*saml.EntityDescriptor, error) {
	metadataURL, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parsing IdP metadata URL: %w", err)
	}
	if httpsOnly && metadataURL.Scheme != "https" {
		return nil, errors.New("the IdP metadata URL must be https")
	}
	// The caller's context is honoured rather than discarded, so a shutdown or
	// a cancelled admin request stops the fetch instead of outliving it.
	fetchCtx, cancel := context.WithTimeout(ctx, metadataFetchTimeout)
	defer cancel()

	// NOT address-guarded, deliberately: a self-hosted deployment commonly runs
	// its IdP on the same private network, so refusing private addresses here
	// would break a normal topology on upgrade. The exposure is bounded instead
	// by the timeout and by not echoing the fetch error back to the caller —
	// see handleSaveSAMLConfig. Webhook targets ARE guarded, because those are
	// external by definition.
	c := idpClient(client, metadataFetchTimeout, maxMetadataBytes, metadataURL)
	// samlsp.FetchMetadata reads the whole body with io.ReadAll, so the fetch is
	// done here, as it does it, with the read bounded.
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, metadataURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("fetching IdP metadata from %s: %w", rawURL, err)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching IdP metadata from %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("fetching IdP metadata from %s: failed to fetch metadata: unexpected status code %d", rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if errors.Is(err, errIdPResponseTooLarge) {
		return nil, fmt.Errorf("fetching IdP metadata from %s: IdP metadata is larger than 4 MiB", rawURL)
	}
	if err != nil {
		return nil, fmt.Errorf("fetching IdP metadata from %s: %w", rawURL, err)
	}
	idpMeta, err := samlsp.ParseMetadata(data)
	if err != nil {
		return nil, fmt.Errorf("fetching IdP metadata from %s: %w", rawURL, err)
	}
	return idpMeta, nil
}
