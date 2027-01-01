package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// No database in this file: the stores are fakes, and a method a test does not
// expect to be reached is nil and panics.

type linkSettings struct {
	admin.Store
	values  map[string][]byte
	listErr error
}

func (s linkSettings) List(context.Context) (map[string][]byte, error) { return s.values, s.listErr }
func (s linkSettings) Get(_ context.Context, key string) ([]byte, error) {
	if v, ok := s.values[key]; ok {
		return v, nil
	}
	return nil, admin.ErrSettingNotFound
}

type linkUsers struct {
	user.Store
	cleared *[]string
	admins  []user.User
	notKept []uuid.UUID
}

func (u linkUsers) ClearSSOLinks(_ context.Context, _, provider string, _ *uuid.UUID) (user.ClearedLinks, error) {
	*u.cleared = append(*u.cleared, provider)
	return user.ClearedLinks{}, nil
}
func (u linkUsers) ListActiveAdmins(context.Context) ([]user.User, error) { return u.admins, nil }
func (u linkUsers) ListSSOLinksNotKept(context.Context, string, string, string) ([]uuid.UUID, error) {
	return u.notKept, nil
}

func linkServer(store linkUsers, settings linkSettings) *Server {
	return &Server{
		users:    user.NewService(store, func(user.Role) []string { return nil }),
		adminSvc: admin.NewService(settings),
	}
}

func serveAsAdmin(h http.HandlerFunc, method, target, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, r.WithContext(authmw.WithActor(r.Context(), &authmw.Actor{UserID: uuid.New(), ProvedAt: time.Now()})))
	return w
}

// A provider name the database cannot hold is a bad request.
func TestSSOLinkNames_UnstorableTextIsABadRequest(t *testing.T) {
	s := &Server{}
	for name, h := range map[string]http.HandlerFunc{"saml": s.handleClearSAMLLinks, "oidc": s.handleClearOIDCLinks} {
		for _, q := range []string{"a%00b", "a%ff"} {
			t.Run(name+" clear "+q, func(t *testing.T) {
				w := serveAsAdmin(h, http.MethodDelete, "/?provider="+q, "")
				require.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body)
			})
		}
	}
	t.Run("saml keep_links_from", func(t *testing.T) {
		w := serveAsAdmin(s.handleSaveSAMLConfig, http.MethodPut, "/", `{"keep_links_from":"a\u0000b"}`)
		require.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body)
		require.Contains(t, w.Body.String(), "keep_links_from")
	})
}

func TestClearSAMLLinks_Refusals(t *testing.T) {
	const inUse, earlier = "https://now.test", "https://earlier.test"
	saved := map[string][]byte{admin.KeySAMLMetadataURL: []byte(`"https://now.test/metadata"`)}
	for _, tc := range []struct {
		name     string
		listErr  error
		builtURL string // the metadata URL the loaded provider was built from
		provider string
		status   int
		code     string
	}{
		{"the settings cannot be read", errors.New("down"), "https://now.test/metadata", earlier, http.StatusInternalServerError, "internal_error"},
		{"the provider in use", nil, "https://now.test/metadata", inUse, http.StatusConflict, "provider_in_use"},
		{"the saved configuration is not the running one", nil, "https://before.test/metadata", earlier, http.StatusConflict, "provider_unknown"},
		{"an earlier provider", nil, "https://now.test/metadata", earlier, http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cleared []string
			s := linkServer(linkUsers{cleared: &cleared}, linkSettings{values: saved, listErr: tc.listErr})
			s.samlHandler = &samlsp.Middleware{ServiceProvider: saml.ServiceProvider{IDPMetadata: &saml.EntityDescriptor{EntityID: inUse}}}
			s.samlBuiltFrom = samlSettings{MetadataURL: tc.builtURL}

			w := serveAsAdmin(s.handleClearSAMLLinks, http.MethodDelete, "/?provider="+tc.provider, "")

			require.Equal(t, tc.status, w.Code, "body: %s", w.Body)
			require.Contains(t, w.Body.String(), tc.code)
			if tc.status == http.StatusOK {
				require.Equal(t, []string{earlier}, cleared)
			} else {
				require.Empty(t, cleared)
			}
		})
	}
}

// The guard asks which links will really move before it counts them as a way in.
func TestRefuseIfOrphaning_KeptLinkThatStays(t *testing.T) {
	id := uuid.New()
	admins := []user.User{{ID: id, Role: user.RoleAdmin, OIDCProvider: "https://old.test", OIDCSubject: "s", SAMLProvider: "https://old.test", SAMLSubject: "s"}}
	for name, p := range map[string]user.SSOProviders{
		"saml": {SAML: "https://new.test", SAMLKept: "https://old.test"},
		"oidc": {OIDC: "https://new.test", OIDCKept: "https://old.test"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := linkServer(linkUsers{admins: admins}, linkSettings{}).refuseIfOrphaning(context.Background(), p, nil)
			require.NoError(t, err)
			_, err = linkServer(linkUsers{admins: admins, notKept: []uuid.UUID{id}}, linkSettings{}).refuseIfOrphaning(context.Background(), p, nil)
			require.ErrorIs(t, err, user.ErrWouldOrphanInstance)
		})
	}
}

type boundUser struct {
	user.Store
	u       user.User
	cleared *int
}

func (b boundUser) GetByIDAdmin(context.Context, uuid.UUID) (user.User, error) { return b.u, nil }
func (b boundUser) ClearSSOBinding(context.Context, uuid.UUID) (user.ClearedBinding, bool, error) {
	*b.cleared++
	return user.ClearedBinding{}, true, nil
}

// Clearing one account's link from a provider that is not in use asks for the
// proof that clearing all of them asks. A link at the provider in use asks what
// it did before.
func TestClearSSOBinding_LinkAtAnotherProviderNeedsALocalProof(t *testing.T) {
	const now, earlier = "https://now.test", "https://earlier.test"
	savedOIDC := map[string][]byte{admin.KeyOIDCIssuerURL: []byte(`"` + now + `"`)}
	sso := authmw.Actor{ProvedAt: time.Now(), ProvedBySSO: true}
	stale := authmw.Actor{ProvedAt: time.Now().Add(-5 * time.Minute)}
	local := authmw.Actor{ProvedAt: time.Now()}
	for _, tc := range []struct {
		name  string
		u     user.User
		actor authmw.Actor
		ok    bool
	}{
		{"SAML, another provider, proof through SSO", user.User{SAMLSubject: "s", SAMLProvider: earlier}, sso, false},
		{"SAML, another provider, proof five minutes old", user.User{SAMLSubject: "s", SAMLProvider: earlier}, stale, false},
		{"SAML, another provider, local proof", user.User{SAMLSubject: "s", SAMLProvider: earlier}, local, true},
		{"SAML, the provider in use", user.User{SAMLSubject: "s", SAMLProvider: now}, sso, true},
		{"OIDC, another provider", user.User{OIDCSubject: "s", OIDCProvider: earlier}, sso, false},
		{"OIDC, the saved issuer, not loaded", user.User{OIDCSubject: "s", OIDCProvider: now}, sso, true},
		{"one of two links at another provider", user.User{SAMLSubject: "s", SAMLProvider: now, OIDCSubject: "s", OIDCProvider: earlier}, sso, false},
		{"no link", user.User{}, sso, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleared := 0
			s := &Server{
				users:    user.NewService(boundUser{u: tc.u, cleared: &cleared}, func(user.Role) []string { return nil }),
				adminSvc: admin.NewService(linkSettings{values: savedOIDC}),
			}
			s.samlHandler = &samlsp.Middleware{ServiceProvider: saml.ServiceProvider{IDPMetadata: &saml.EntityDescriptor{EntityID: now}}}

			rc := chi.NewRouteContext()
			rc.URLParams.Add("id", uuid.NewString())
			actor := tc.actor
			actor.UserID = uuid.New()
			r := httptest.NewRequest(http.MethodDelete, "/", nil)
			r = r.WithContext(authmw.WithActor(context.WithValue(r.Context(), chi.RouteCtxKey, rc), &actor))
			w := httptest.NewRecorder()
			s.handleAdminClearSSOBinding(w, r)

			if tc.ok {
				require.Equal(t, http.StatusNoContent, w.Code, "body: %s", w.Body)
				require.Equal(t, 1, cleared)
				return
			}
			require.Equal(t, http.StatusForbidden, w.Code, "body: %s", w.Body)
			require.Contains(t, w.Body.String(), "reauth_required")
			require.Equal(t, "local", w.Header().Get("X-Reauth-Proof"), "the page must not offer single sign-on")
			require.Zero(t, cleared)
		})
	}
}
