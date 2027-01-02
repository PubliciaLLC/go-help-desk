package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// unreadableSigning fails the read of the signing switch alone.
type unreadableSigning struct{ admin.Store }

func (u unreadableSigning) Get(ctx context.Context, key string) ([]byte, error) {
	if key == admin.KeySAMLSignRequests {
		return nil, errors.New("the database is briefly unreachable")
	}
	return u.Store.Get(ctx, key)
}

// A save that cannot read whether requests are signed must stop: read as "off",
// it would accept a pair that cannot sign.
func TestSaveSAMLConfig_AnUnreadableSigningSwitchStopsTheSave(t *testing.T) {
	store := newMemSettings()
	s := &Server{
		cfg:      &config.Config{BaseURL: "https://help.example.com"},
		adminSvc: admin.NewService(unreadableSigning{store}),
	}
	// An ECDSA pair: valid, and unable to sign requests.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	body, err := json.Marshal(map[string]string{
		// Refused further on (400), so a save that carries on past the failed
		// read ends there and not in this answer.
		"metadata_xml": "not metadata",
		"cert_pem":     string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		"key_pem":      string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
	})
	require.NoError(t, err)
	before := len(store.data)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/api/v1/admin/saml", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	s.handleSaveSAMLConfig(w, r)

	require.Equal(t, http.StatusInternalServerError, w.Code, "%s", w.Body)
	require.Len(t, store.data, before, "nothing was written")
}
