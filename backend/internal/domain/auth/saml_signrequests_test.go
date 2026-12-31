package auth_test

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml/samlsp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

func spWith(t *testing.T, sign bool, certPEM, keyPEM []byte) (*samlsp.Middleware, error) {
	t.Helper()
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(samlIDPMetadataXML))
	}))
	t.Cleanup(idp.Close)
	return auth.NewSAMLMiddleware(context.Background(), auth.SAMLConfig{
		BaseURL: "https://helpdesk.example.com", MetadataURL: idp.URL,
		CertPEM: certPEM, KeyPEM: keyPEM, SignRequests: sign,
	})
}

func startURL(t *testing.T, mw *samlsp.Middleware) *url.URL {
	t.Helper()
	rec := httptest.NewRecorder()
	mw.HandleStartAuthFlow(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/saml/complete", nil))
	u, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	return u
}

func metadataXML(t *testing.T, mw *samlsp.Middleware) string {
	t.Helper()
	b, err := xml.Marshal(auth.SPMetadata(&mw.ServiceProvider))
	require.NoError(t, err)
	return string(b)
}

func TestNewSAMLMiddleware_SignRequestsOff(t *testing.T) {
	certPEM, keyPEM := selfSignedSP(t)
	mw, err := spWith(t, false, certPEM, keyPEM)
	require.NoError(t, err)
	require.Empty(t, startURL(t, mw).Query().Get("Signature"))
	md := metadataXML(t, mw)
	require.Contains(t, md, `AuthnRequestsSigned="false"`)
	require.NotContains(t, md, `use="signing"`)
}

func TestNewSAMLMiddleware_SignRequestsOn(t *testing.T) {
	certPEM, keyPEM := selfSignedSP(t)
	mw, err := spWith(t, true, certPEM, keyPEM)
	require.NoError(t, err)

	u := startURL(t, mw)
	require.Equal(t, "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256", u.Query().Get("SigAlg"))
	signed, _, ok := strings.Cut(u.RawQuery, "&Signature=")
	require.True(t, ok)
	require.Contains(t, signed, "RelayState=")
	sig, err := base64.StdEncoding.DecodeString(u.Query().Get("Signature"))
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(signed))
	require.NoError(t, rsa.VerifyPKCS1v15(mw.ServiceProvider.Certificate.PublicKey.(*rsa.PublicKey), crypto.SHA256, sum[:], sig))

	md := metadataXML(t, mw)
	require.Contains(t, md, `AuthnRequestsSigned="true"`)
	require.Contains(t, md, `use="signing"`)
	require.Contains(t, md, `use="encryption"`)
}

// samlsp.New panics on an Ed25519 key, which would stop the server at start-up.
func TestNewSAMLMiddleware_Ed25519IsAnError(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, pub, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	_, err = spWith(t, false, certPEM, keyPEM)
	require.ErrorContains(t, err, "must be RSA or ECDSA")
	require.ErrorContains(t, auth.CheckSAMLSigningKey(certPEM, keyPEM), "RSA")
}
