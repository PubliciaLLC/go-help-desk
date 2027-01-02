package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	"github.com/gorilla/sessions"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// noSession is a browser that holds no session.
type noSession struct{ SessionStore }

func (noSession) Get(*http.Request, string) (*sessions.Session, error) {
	return &sessions.Session{Values: map[any]any{}}, nil
}

// With an attribute named, a confirmation is judged by its time and never by
// AuthnInstant, which is fresh in every case here. No database: each case is
// answered before anything is read or written about the person.
func TestSAMLReauth_NamedAttributeDecides(t *testing.T) {
	now := time.Now()
	secs := func(d time.Duration) []string { return []string{strconv.FormatInt(now.Add(d).Unix(), 10)} }
	for name, tc := range map[string]struct {
		setting string
		values  []string
		want    string
	}{
		"missing":                 {`"auth_time"`, nil, "reauth_not_proved"},
		"not a time":              {`"auth_time"`, []string{"today"}, "reauth_not_proved"},
		"more than one":           {`"auth_time"`, append(secs(0), secs(0)...), "reauth_not_proved"},
		"too old":                 {`"auth_time"`, secs(-auth.SSOFreshProofWindow - time.Minute), "reauth_not_proved"},
		"too far ahead":           {`"auth_time"`, secs(auth.ProofClockSkew + time.Minute), "reauth_not_proved"},
		"padded name":             {`" auth_time "`, secs(-time.Hour), "reauth_not_proved"},
		"the setting is not text": {`7`, secs(0), "internal_error"},
	} {
		t.Run(name, func(t *testing.T) {
			store := newMemSettings()
			store.data[admin.KeySAMLAuthTimeAttribute] = []byte(tc.setting)
			s := &Server{
				cfg:      &config.Config{BaseURL: "https://help.example.com"},
				adminSvc: admin.NewService(store),
				sessions: noSession{},
				// The provider the assertion below names, loaded.
				samlHandler: &samlsp.Middleware{ServiceProvider: saml.ServiceProvider{
					IDPMetadata: &saml.EntityDescriptor{EntityID: "https://idp.example.com"},
				}},
			}
			attrs := samlsp.Attributes{
				auth.SAMLAuthnInstantAttr: {now.UTC().Format(time.RFC3339)},
				"ghd:reauth":              {"1"},
				"ghd:provider":            {"https://idp.example.com"},
			}
			if tc.values != nil {
				attrs["auth_time"] = tc.values
			}
			r := httptest.NewRequest(http.MethodGet, "/api/v1/auth/saml/complete", nil)
			r = r.WithContext(samlsp.ContextWithSession(r.Context(), samlsp.JWTSessionClaims{Attributes: attrs}))
			w := httptest.NewRecorder()
			s.handleSAMLSession(w, r)
			require.Equal(t, http.StatusSeeOther, w.Code)
			require.Equal(t, "/login?error="+tc.want, w.Header().Get("Location"))
		})
	}
}
