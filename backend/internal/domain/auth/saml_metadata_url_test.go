package auth_test

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/crewjam/saml"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// LoadIdPMetadataURL is the URL half of NewSAMLMiddleware, so a save can ask
// "does this URL load?" without building a middleware.
func TestLoadIdPMetadataURL(t *testing.T) {
	good := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(samlIDPMetadataXML)) }
	certless := func(w http.ResponseWriter, _ *http.Request) {
		md := saml.EntityDescriptor{
			EntityID: "https://idp.test/idp",
			IDPSSODescriptors: []saml.IDPSSODescriptor{{
				SingleSignOnServices: []saml.Endpoint{{Binding: saml.HTTPRedirectBinding, Location: "https://idp.test/sso"}},
			}},
		}
		_ = xml.NewEncoder(w).Encode(md)
	}
	cases := []struct {
		name    string
		handler http.HandlerFunc
		wantErr error // checked with errors.Is when set
		anyErr  bool  // any error will do
	}{
		{name: "good metadata loads", handler: good},
		{name: "a 500 is an error", handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", 500) }, anyErr: true},
		{name: "no signing certificate", handler: certless, wantErr: auth.ErrIdPMetadataInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(tc.handler)
			defer srv.Close()
			md, err := auth.LoadIdPMetadataURL(context.Background(), srv.URL, srv.Client(), true)
			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
			case tc.anyErr:
				if err == nil {
					t.Fatal("want an error")
				}
			default:
				if err != nil || md == nil {
					t.Fatalf("md = %v, err = %v, want a descriptor", md, err)
				}
			}
		})
	}

	t.Run("an https URL that redirects to http is an error and the http side is never asked", func(t *testing.T) {
		var hits atomic.Int64
		plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); good(w, r) }))
		defer plain.Close()
		tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL, http.StatusFound)
		}))
		defer tls.Close()
		if _, err := auth.LoadIdPMetadataURL(context.Background(), tls.URL, tls.Client(), true); err == nil {
			t.Fatal("followed a redirect to http")
		}
		if hits.Load() != 0 {
			t.Fatal("the http redirect target was requested")
		}
	})
}
