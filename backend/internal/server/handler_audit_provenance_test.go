package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// WP-G: the audit views say which door an entry came through and which
// credential opened it (migration 000075). The admin-wide view also takes both
// as filters and sends the credential's row id; the per-ticket feed sends the
// door and the kind and never the id (DESIGN, "Which door, which credential").

type provenanceEntry struct {
	ID             string  `json:"id"`
	EntityID       string  `json:"entity_id"`
	Action         string  `json:"action"`
	Via            string  `json:"via"`
	CredentialKind string  `json:"credential_kind"`
	CredentialID   *string `json:"credential_id"`
}

type provenanceResponse struct {
	Entries []provenanceEntry `json:"entries"`
	Total   int               `json:"total"`
}

func (h *harness) adminAuditEntries(t *testing.T, query url.Values) (int, provenanceResponse) {
	t.Helper()
	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/audit?"+query.Encode(), nil)
	b := readAll(t, resp)
	var got provenanceResponse
	if resp.StatusCode == http.StatusOK {
		require.NoError(t, json.Unmarshal(b, &got), string(b))
	}
	return resp.StatusCode, got
}

// twoDoors files one ticket with the staff API key and one with an admin's
// session, so the table holds an "api" entry and a "web" entry to tell apart.
func twoDoors(t *testing.T, h *harness) (viaKey, viaSession uuid.UUID) {
	t.Helper()
	viaKey = fileTicket(t, h, func() *http.Response { return h.do(t, http.MethodPost, "/api/v1/tickets", ticketBody(h)) })
	viaSession = fileTicket(t, h, func() *http.Response {
		return h.doSession(t, h.session(t, asAdmin), http.MethodPost, "/api/v1/tickets", ticketBody(h))
	})
	return viaKey, viaSession
}

func has(es []provenanceEntry, entityID uuid.UUID, action string) bool {
	for _, e := range es {
		if e.EntityID == entityID.String() && e.Action == action {
			return true
		}
	}
	return false
}

func TestAdminAudit_RowsCarryDoorAndCredential(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	viaKey, viaSession := twoDoors(t, h)

	code, got := h.adminAuditEntries(t, url.Values{"action": {"created"}, "entity_type": {"ticket"}, "limit": {"200"}})
	require.Equal(t, http.StatusOK, code)

	var sawKey, sawSession bool
	for _, e := range got.Entries {
		switch e.EntityID {
		case viaKey.String():
			sawKey = true
			require.Equal(t, "api", e.Via)
			require.Equal(t, "api_key", e.CredentialKind)
			require.NotNil(t, e.CredentialID, "the admin view sends the credential's row id")
			require.Equal(t, h.keyRowID(t, h.staffID).String(), *e.CredentialID)
		case viaSession.String():
			sawSession = true
			require.Equal(t, "web", e.Via)
			require.Empty(t, e.CredentialKind, "a session is not a credential")
			require.Nil(t, e.CredentialID)
		}
	}
	require.True(t, sawKey && sawSession, "both fixtures are on the page")
}

func TestAdminAudit_ViaFilter(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	viaKey, viaSession := twoDoors(t, h)

	code, got := h.adminAuditEntries(t, url.Values{"via": {"api"}, "limit": {"200"}})
	require.Equal(t, http.StatusOK, code)
	require.True(t, has(got.Entries, viaKey, "created"))
	require.False(t, has(got.Entries, viaSession, "created"), "a web entry is not an api entry")
	for _, e := range got.Entries {
		require.Equal(t, "api", e.Via)
	}

	code, got = h.adminAuditEntries(t, url.Values{"via": {"web"}, "limit": {"200"}})
	require.Equal(t, http.StatusOK, code)
	require.True(t, has(got.Entries, viaSession, "created"))
	require.False(t, has(got.Entries, viaKey, "created"))
}

// The filter is a closed set: a door the column cannot hold is a 400 with the
// reason, not an empty page that reads as "nothing came through there".
func TestAdminAudit_ViaFilterRefusesUnknownDoors(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// A NUL byte is the text check's 400, the rest are this filter's.
	for _, via := range []string{"bogus", "API", "oauth_token", "web,api", "%", "api\x00"} {
		resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/audit?"+url.Values{"via": {via}}.Encode(), nil)
		b := readAll(t, resp)
		require.Equal(t, http.StatusBadRequest, resp.StatusCode, "via=%q: %s", via, b)
		if !strings.ContainsRune(via, 0) {
			require.Contains(t, string(b), "via must be one of")
		}
	}
}

func TestAdminAudit_CredentialIDFilter(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	viaKey, viaSession := twoDoors(t, h)
	keyID := h.keyRowID(t, h.staffID)

	code, got := h.adminAuditEntries(t, url.Values{"credential_id": {keyID.String()}, "limit": {"200"}})
	require.Equal(t, http.StatusOK, code)
	require.True(t, has(got.Entries, viaKey, "created"))
	require.False(t, has(got.Entries, viaSession, "created"))
	for _, e := range got.Entries {
		require.NotNil(t, e.CredentialID)
		require.Equal(t, keyID.String(), *e.CredentialID)
	}

	// Another credential's id finds none of them.
	code, got = h.adminAuditEntries(t, url.Values{"credential_id": {uuid.NewString()}})
	require.Equal(t, http.StatusOK, code)
	require.Empty(t, got.Entries)
}

func TestAdminAudit_CredentialIDFilterRefusesNonUUID(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for _, v := range []string{"not-a-uuid", "1", "%"} {
		resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/audit?"+url.Values{"credential_id": {v}}.Encode(), nil)
		b := readAll(t, resp)
		require.Equal(t, http.StatusBadRequest, resp.StatusCode, "credential_id=%q: %s", v, b)
		require.Contains(t, string(b), "credential_id")
	}
}

// The two filters narrow together, and with the ones that were there.
func TestAdminAudit_ViaAndCredentialNarrowTogether(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	viaKey, _ := twoDoors(t, h)
	keyID := h.keyRowID(t, h.staffID)

	code, got := h.adminAuditEntries(t, url.Values{"via": {"web"}, "credential_id": {keyID.String()}})
	require.Equal(t, http.StatusOK, code)
	require.Empty(t, got.Entries, "a key's entries came through api, not web")

	code, got = h.adminAuditEntries(t, url.Values{"via": {"api"}, "credential_id": {keyID.String()}, "action": {"created"}, "entity_type": {"ticket"}})
	require.Equal(t, http.StatusOK, code)
	require.True(t, has(got.Entries, viaKey, "created"))
}

// The ticket's own feed says the door and the kind. The credential's id stays
// on the admin view: it is not the ticket feed's to send, to staff or to an
// administrator.
func TestListTicketAudit_CarriesDoorAndKindNeverTheCredentialID(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	viaKey, viaSession := twoDoors(t, h)

	for _, tc := range []struct {
		name string
		do   func(path string) *http.Response
	}{
		{"admin", func(p string) *http.Response { return h.doAsAdmin(t, http.MethodGet, p, nil) }},
		{"staff", func(p string) *http.Response { return h.do(t, http.MethodGet, p, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for id, want := range map[uuid.UUID]struct{ via, kind string }{
				viaKey:     {"api", "api_key"},
				viaSession: {"web", ""},
			} {
				resp := tc.do("/api/v1/tickets/" + id.String() + "/audit")
				b := readAll(t, resp)
				require.Equal(t, http.StatusOK, resp.StatusCode, string(b))
				require.NotContains(t, string(b), "credential_id")

				var entries []map[string]any
				require.NoError(t, json.Unmarshal(b, &entries))
				var created map[string]any
				for _, e := range entries {
					if e["action"] == "created" {
						created = e
					}
				}
				require.NotNil(t, created, string(b))
				require.Equal(t, want.via, created["via"])
				if want.kind == "" {
					require.NotContains(t, created, "credential_kind")
				} else {
					require.Equal(t, want.kind, created["credential_kind"])
				}
			}
		})
	}
}

// The ticket feed's reporting-user branch is unreachable behind the route's role
// gate, and kept so that loosening the gate does not start naming staff. It
// withholds the actor of an assignment; it must withhold the door and the
// credential kind of that entry too, which say how the staff member worked. The
// other entries keep theirs.
func TestListTicketAudit_ReportingUserBranchNamesNeitherActorNorDoor(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id, _ := twoDoors(t, h)
	res := h.do(t, http.MethodPatch, "/api/v1/tickets/"+id.String(), map[string]any{"assignee_user_id": h.staffID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))

	store := fixedSessions{data: auth.SessionData{UserID: h.userID, Role: user.RoleUser, MFAPassed: true, FactorVerified: true}}
	rec := httptest.NewRecorder()
	authmw.SessionAuth(store)(h.srv.TicketAuditHandlerForTest(id)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var entries []map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &entries))
	var sawAssigned, sawCreated bool
	for _, e := range entries {
		switch e["action"] {
		case "assigned":
			sawAssigned = true
			require.Nil(t, e["actor_id"])
			require.NotContains(t, e, "via")
			require.NotContains(t, e, "credential_kind")
		case "created":
			sawCreated = true
			require.Equal(t, "api", e["via"], "an entry that names nobody keeps its door")
		}
	}
	require.True(t, sawAssigned && sawCreated, rec.Body.String())
}

// A search with text runs a different query from one without: both honour the
// two filters.
func TestAdminAudit_ProvenanceFiltersApplyToATextSearch(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	viaKey, viaSession := twoDoors(t, h)
	keyID := h.keyRowID(t, h.staffID)

	code, got := h.adminAuditEntries(t, url.Values{"q": {"created"}, "via": {"api"}, "limit": {"200"}})
	require.Equal(t, http.StatusOK, code)
	require.True(t, has(got.Entries, viaKey, "created"))
	require.False(t, has(got.Entries, viaSession, "created"))

	code, got = h.adminAuditEntries(t, url.Values{"q": {"created"}, "credential_id": {keyID.String()}, "limit": {"200"}})
	require.Equal(t, http.StatusOK, code)
	require.True(t, has(got.Entries, viaKey, "created"))
	require.False(t, has(got.Entries, viaSession, "created"))
	for _, e := range got.Entries {
		require.NotNil(t, e.CredentialID)
		require.Equal(t, keyID.String(), *e.CredentialID)
	}
}
