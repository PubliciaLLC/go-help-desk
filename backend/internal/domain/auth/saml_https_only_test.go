package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// The periodic metadata refresh runs with nobody watching, so it may only trust
// what arrives over TLS: not an http URL, and not a redirect that leaves https.
func TestNewSAMLMiddleware_HTTPSOnly(t *testing.T) {
	certPEM, keyPEM := selfSignedSP(t)
	cfg := func(url string, client *http.Client, httpsOnly bool) auth.SAMLConfig {
		return auth.SAMLConfig{
			BaseURL: "https://hd.test", MetadataURL: url, CertPEM: certPEM, KeyPEM: keyPEM,
			HTTPClient: client, HTTPSOnly: httpsOnly,
		}
	}
	serve := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(samlIDPMetadataXML)) }

	t.Run("an https URL loads", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(serve))
		defer srv.Close()
		if _, err := auth.NewSAMLMiddleware(context.Background(), cfg(srv.URL, srv.Client(), true)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("an http URL is refused without a request", func(t *testing.T) {
		var hits atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); serve(w, r) }))
		defer srv.Close()
		_, err := auth.NewSAMLMiddleware(context.Background(), cfg(srv.URL, nil, true))
		if err == nil || !strings.Contains(err.Error(), "https") {
			t.Fatalf("err = %v, want a refusal naming https", err)
		}
		if hits.Load() != 0 {
			t.Fatal("the http URL was requested")
		}
	})

	t.Run("an http URL still loads when https is not required (a stored URL, at startup)", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(serve))
		defer srv.Close()
		if _, err := auth.NewSAMLMiddleware(context.Background(), cfg(srv.URL, nil, false)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a redirect from https to http is refused", func(t *testing.T) {
		var plainHits atomic.Int64
		plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { plainHits.Add(1); serve(w, r) }))
		defer plain.Close()
		tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL, http.StatusFound)
		}))
		defer tls.Close()
		if _, err := auth.NewSAMLMiddleware(context.Background(), cfg(tls.URL, tls.Client(), true)); err == nil {
			t.Fatal("followed a redirect to http")
		}
		if plainHits.Load() != 0 {
			t.Fatal("the http redirect target was requested")
		}
	})

	// A save and the hourly refresh refuse the redirect; startup follows it.
	redirecting := func(t *testing.T) (tls *httptest.Server, plainHits *atomic.Int64) {
		t.Helper()
		hits := &atomic.Int64{}
		plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); serve(w, r) }))
		t.Cleanup(plain.Close)
		tls = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL, http.StatusFound)
		}))
		t.Cleanup(tls.Close)
		return tls, hits
	}

	t.Run("a save refuses a redirect from https to http", func(t *testing.T) {
		tls, plainHits := redirecting(t)
		c := cfg(tls.URL, tls.Client(), false)
		c.RefuseHTTPRedirect = true
		_, err := auth.NewSAMLMiddleware(context.Background(), c)
		if err == nil || !strings.Contains(err.Error(), "redirected away from https") {
			t.Fatalf("err = %v, want a refusal of the redirect away from https", err)
		}
		if plainHits.Load() != 0 {
			t.Fatal("the http redirect target was requested")
		}
	})

	t.Run("startup follows a redirect from https to http, as a stored URL always has", func(t *testing.T) {
		tls, plainHits := redirecting(t)
		if _, err := auth.NewSAMLMiddleware(context.Background(), cfg(tls.URL, tls.Client(), false)); err != nil {
			t.Fatalf("startup: %v", err)
		}
		if plainHits.Load() != 1 {
			t.Fatalf("the redirect target was requested %d times, want 1", plainHits.Load())
		}
	})
}

// Fetched metadata gets the signing-certificate check pasted XML gets at save,
// since the library fails every sign-in when a signing certificate is unreadable.
func TestNewSAMLMiddleware_FetchedMetadataWithAnUnreadableCertificateIsRefused(t *testing.T) {
	certPEM, keyPEM := selfSignedSP(t)
	bad := samlCertRE.ReplaceAllString(samlIDPMetadataXML, "${1}bm90IGEgY2VydA==${2}")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(bad)) }))
	defer srv.Close()

	_, err := auth.NewSAMLMiddleware(context.Background(), auth.SAMLConfig{
		BaseURL: "https://hd.test", MetadataURL: srv.URL, CertPEM: certPEM, KeyPEM: keyPEM,
	})
	if !errors.Is(err, auth.ErrIdPMetadataInvalid) {
		t.Fatalf("err = %v, want ErrIdPMetadataInvalid", err)
	}
}
