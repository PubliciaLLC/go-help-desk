package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

var noon = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

func fixedClock() func() time.Time { return func() time.Time { return noon } }

func TestRecentAuth_Window(t *testing.T) {
	cases := []struct {
		name string
		a    *Actor
		want bool
	}{
		{"just now", &Actor{ProvedAt: noon}, true},
		{"14m59", &Actor{ProvedAt: noon.Add(-14*time.Minute - 59*time.Second)}, true},
		{"exactly the window", &Actor{ProvedAt: noon.Add(-auth.RecentAuthWindow)}, true},
		{"15m01", &Actor{ProvedAt: noon.Add(-15*time.Minute - time.Second)}, false},
		{"a few seconds ahead (clock skew) counts as now", &Actor{ProvedAt: noon.Add(30 * time.Second)}, true},
		{"exactly the skew ahead still counts", &Actor{ProvedAt: noon.Add(auth.ProofClockSkew)}, true},
		{"more than the skew ahead is not a proof (it must not stretch the window)", &Actor{ProvedAt: noon.Add(auth.ProofClockSkew + time.Second)}, false},
		{"hours ahead is not a proof", &Actor{ProvedAt: noon.Add(3 * time.Hour)}, false},
		{"a session saved before ProvedAt existed", &Actor{}, false},
		{"a machine credential, however fresh", &Actor{Machine: true, ProvedAt: noon}, false},
		{"no actor", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, RecentAuth(tc.a, noon))
		})
	}
}

// RequireRecentAuth is the one rule; RecentAuthOrRefuse is the same rule for a
// handler that asks only for some bodies, and says the same thing.
func TestRequireRecentAuth_Refusals(t *testing.T) {
	cases := []struct {
		name       string
		actor      *Actor
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{"fresh proof passes", &Actor{ProvedAt: noon.Add(-time.Minute)}, 200, "", ""},
		{"a pending session is judged the same way (enrolment routes sit outside RequireMFA)",
			&Actor{ProvedAt: noon.Add(-time.Minute), MFAPassed: false}, 200, "", ""},
		{"stale", &Actor{ProvedAt: noon.Add(-time.Hour)}, 403, "reauth_required", "Confirm it's you to continue."},
		{"never proved", &Actor{}, 403, "reauth_required", "Confirm it's you to continue."},
		{"machine credential", &Actor{Machine: true, ProvedAt: noon}, 403, "session_required",
			"this action requires a signed-in session, not an API key or OAuth client"},
		{"no actor", nil, 401, "unauthorized", "authentication required"},
	}
	for _, tc := range cases {
		for _, via := range []string{"middleware", "function"} {
			t.Run(tc.name+" via "+via, func(t *testing.T) {
				reached := false
				ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
				var h http.Handler
				if via == "middleware" {
					h = RequireRecentAuth(fixedClock())(ok)
				} else {
					h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if RecentAuthOrRefuse(w, r, fixedClock()) {
							ok.ServeHTTP(w, r)
						}
					})
				}
				req := httptest.NewRequest(http.MethodPost, "/", nil)
				if tc.actor != nil {
					req = setActor(req, tc.actor)
				}
				rr := httptest.NewRecorder()
				h.ServeHTTP(rr, req)

				if tc.wantStatus == 200 {
					require.True(t, reached)
					return
				}
				require.False(t, reached, "a refusal must not reach the handler")
				require.Equal(t, tc.wantStatus, rr.Code)
				require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
				var got struct {
					Error struct{ Code, Message string } `json:"error"`
				}
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got), rr.Body.String())
				require.Equal(t, tc.wantCode, got.Error.Code)
				require.Equal(t, tc.wantMsg, got.Error.Message)
			})
		}
	}
}

// SessionAuth copies the session's proof onto the actor; nothing else does.
func TestSessionAuth_CopiesProvedAt(t *testing.T) {
	proved := noon.Add(-3 * time.Minute)
	st := &stubStore{data: auth.SessionData{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true, ProvedAt: proved}}
	got := runSessionAuth(t, st)
	require.NotNil(t, got)
	require.True(t, got.ProvedAt.Equal(proved))
}

// The scheme prefixes and the machine-credential refusal are written once
// (auth.go says so): a second copy is how the three middlewares that must agree
// about what "named a credential" means stop agreeing.
func TestAuthMiddleware_SharesItsSchemeConstantsAndRefusalText(t *testing.T) {
	b, err := os.ReadFile("auth.go")
	require.NoError(t, err)
	src := string(b)
	require.False(t, strings.Contains(src, "const prefix"), "APIKeyAuth and BearerAuth must use apiKeyScheme and bearerScheme")
	require.Equal(t, 1, strings.Count(src, "this action requires a signed-in session"),
		"the machine-credential refusal is written once, by writeSessionRequired")
}

// RequireLocalProof asks for a proof given here and just now.
func TestRequireLocalProof(t *testing.T) {
	for _, tc := range []struct {
		name  string
		actor *Actor
		want  int
	}{
		{"just now, here", &Actor{ProvedAt: noon}, 200},
		{"exactly the window", &Actor{ProvedAt: noon.Add(-auth.LocalProofWindow)}, 200},
		{"recent, but for an earlier action", &Actor{ProvedAt: noon.Add(-auth.LocalProofWindow - time.Second)}, 403},
		{"the identity provider's word", &Actor{ProvedAt: noon, ProvedBySSO: true}, 403},
		{"never", &Actor{}, 403},
		{"a machine credential", &Actor{Machine: true, ProvedAt: noon}, 403},
		{"nobody", nil, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodDelete, "/", nil)
			if tc.actor != nil {
				r = setActor(r, tc.actor)
			}
			w := httptest.NewRecorder()
			RequireLocalProof(fixedClock())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })).ServeHTTP(w, r)
			require.Equal(t, tc.want, w.Code)
		})
	}
}
