package auth

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func mustParse(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// The client every IdP document fetch uses: SAML metadata and OIDC discovery,
// the key set and the token exchange. One policy, written once.
func TestIdPClient_RedirectPolicy(t *testing.T) {
	var plainHits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		plainHits.Add(1)
		_, _ = w.Write([]byte("plain"))
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-http":
			http.Redirect(w, r, plain.URL, http.StatusFound)
		case "/to-https":
			http.Redirect(w, r, "/end", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		default:
			_, _ = w.Write([]byte("secure"))
		}
	}))
	defer secure.Close()
	toSecure := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, secure.URL+"/end", http.StatusFound)
	}))
	defer toSecure.Close()

	cases := []struct {
		name    string
		start   string
		wantErr string
		body    string
	}{
		{name: "an https URL that redirects to http is refused", start: secure.URL + "/to-http", wantErr: "redirects to http"},
		{name: "an https URL may redirect to https", start: secure.URL + "/to-https", body: "secure"},
		{name: "an https URL that redirects in a loop stops", start: secure.URL + "/loop", wantErr: "10 redirects"},
		{name: "a stored http URL keeps the default policy and may redirect to https", start: toSecure.URL, body: "secure"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plainHits.Store(0)
			c := idpClient(secure.Client(), 5*time.Second, 1<<20, mustParse(t, tc.start))
			resp, err := c.Get(tc.start)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one containing %q", err, tc.wantErr)
				}
				if plainHits.Load() != 0 {
					t.Fatal("the http hop was requested")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			b, _ := io.ReadAll(resp.Body)
			if string(b) != tc.body {
				t.Fatalf("body = %q, want %q", b, tc.body)
			}
		})
	}
}

func TestIdPClient_TimeoutCapAndTheCallersClient(t *testing.T) {
	t.Run("a nil base gets the timeout and the default transport", func(t *testing.T) {
		c := idpClient(nil, 7*time.Second, 10, mustParse(t, "https://idp.example"))
		if c.Timeout != 7*time.Second {
			t.Fatalf("timeout = %v", c.Timeout)
		}
		if c.Transport == nil {
			t.Fatal("no transport: the body cap is missing")
		}
	})
	t.Run("a shorter timeout on the caller's client is kept, a longer one is not", func(t *testing.T) {
		short := idpClient(&http.Client{Timeout: time.Second}, 15*time.Second, 10, mustParse(t, "https://idp.example"))
		if short.Timeout != time.Second {
			t.Fatalf("timeout = %v, want the caller's 1s", short.Timeout)
		}
		long := idpClient(&http.Client{Timeout: time.Hour}, 15*time.Second, 10, mustParse(t, "https://idp.example"))
		if long.Timeout != 15*time.Second {
			t.Fatalf("timeout = %v, want 15s", long.Timeout)
		}
	})
	t.Run("the caller's client is not changed", func(t *testing.T) {
		base := &http.Client{}
		_ = idpClient(base, time.Second, 10, mustParse(t, "https://idp.example"))
		if base.CheckRedirect != nil || base.Timeout != 0 || base.Transport != nil {
			t.Fatalf("the caller's client was modified: %+v", base)
		}
	})
	t.Run("the caller's TLS roots are used", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
		defer srv.Close()
		if _, err := idpClient(nil, time.Second, 10, mustParse(t, srv.URL)).Get(srv.URL); err == nil {
			t.Fatal("a certificate nobody vouched for was accepted")
		}
		resp, err := idpClient(srv.Client(), time.Second, 10, mustParse(t, srv.URL)).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	})
	t.Run("a body over the cap fails the read, and the message names the cap", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", 2<<20+1)))
		}))
		defer srv.Close()
		for _, max := range []int64{1 << 20, 2 << 20} {
			resp, err := idpClient(nil, 5*time.Second, max, mustParse(t, srv.URL)).Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			_, err = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if !errors.Is(err, errIdPResponseTooLarge) {
				t.Fatalf("err = %v, want errIdPResponseTooLarge", err)
			}
			want := map[int64]string{1 << 20: "1 MiB", 2 << 20: "2 MiB"}[max]
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("err = %q, want it to name %s", err, want)
			}
		}
	})
}
