package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// C-20: the IdP metadata fetch has a 15-second timeout and, until this, no
// size limit: an address that streams forever filled memory until the timeout.
func TestNewSAMLMiddleware_MetadataOver4MiBIsRefused(t *testing.T) {
	certPEM, keyPEM := selfSignedSP(t)
	cfg := func(url string) auth.SAMLConfig {
		return auth.SAMLConfig{BaseURL: "https://hd.test", MetadataURL: url, CertPEM: certPEM, KeyPEM: keyPEM}
	}

	t.Run("a 5 MiB response is refused, naming the limit", func(t *testing.T) {
		var sent atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			chunk := []byte(strings.Repeat(" ", 64<<10))
			for i := 0; i < 80; i++ { // 5 MiB
				n, err := w.Write(chunk)
				sent.Add(int64(n))
				if err != nil {
					return
				}
			}
		}))
		defer srv.Close()

		_, err := auth.NewSAMLMiddleware(context.Background(), cfg(srv.URL))
		if err == nil || !strings.Contains(err.Error(), "IdP metadata is larger than 4 MiB") {
			t.Fatalf("err = %v, want a refusal naming 4 MiB", err)
		}
	})

	t.Run("ordinary metadata still loads", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(samlIDPMetadataXML))
		}))
		defer srv.Close()
		if _, err := auth.NewSAMLMiddleware(context.Background(), cfg(srv.URL)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a document just under the limit is read, not refused for size", func(t *testing.T) {
		// Padded with a comment so it is still one XML document. It is not
		// refused for its size; whatever the library then says about it is not
		// this limit's.
		pad := strings.Repeat("a", 4<<20-len(samlIDPMetadataXML)-16)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(samlIDPMetadataXML + "<!--" + pad + "-->"))
		}))
		defer srv.Close()
		_, err := auth.NewSAMLMiddleware(context.Background(), cfg(srv.URL))
		if err != nil && strings.Contains(err.Error(), "larger than 4 MiB") {
			t.Fatalf("a document under the limit was refused for its size: %v", err)
		}
	})
}
