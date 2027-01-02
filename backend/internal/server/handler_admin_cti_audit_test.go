package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A category, type or item archived, restored or deleted is audited in the same
// transaction as the change (1.3.0). The Audit Log shows the path and the
// change; the entry names the administrator.

type auditedNode struct {
	ID string `json:"id"`
}

// ctiAuditEntries lists the audit entries of one entity type.
func ctiAuditEntries(t *testing.T, h *harness, entityType string) []audit.Entry {
	t.Helper()
	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/audit?limit=500&entity_type="+url.QueryEscape(entityType), nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var page struct {
		Entries []audit.Entry `json:"entries"`
	}
	decode(t, res, &page)
	return page.Entries
}

func TestAdminCTI_ArchiveRestoreDeleteAreAudited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	var cat, tp, it auditedNode
	res := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/categories", map[string]any{"name": "Hardware"})
	require.Equal(t, http.StatusCreated, res.StatusCode)
	decode(t, res, &cat)
	res = h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/categories/"+cat.ID+"/types", map[string]any{"name": "Laptop"})
	require.Equal(t, http.StatusCreated, res.StatusCode)
	decode(t, res, &tp)
	res = h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/categories/"+cat.ID+"/types/"+tp.ID+"/items", map[string]any{"name": "Dock"})
	require.Equal(t, http.StatusCreated, res.StatusCode)
	decode(t, res, &it)

	typePath := "/api/v1/admin/categories/" + cat.ID + "/types/" + tp.ID
	itemPath := typePath + "/items/" + it.ID
	require.Equal(t, http.StatusOK, h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/categories/"+cat.ID, map[string]any{"active": false}).StatusCode)
	require.Equal(t, http.StatusOK, h.doAsAdmin(t, http.MethodPatch, typePath, map[string]any{"active": false}).StatusCode)
	require.Equal(t, http.StatusOK, h.doAsAdmin(t, http.MethodPatch, itemPath, map[string]any{"active": false}).StatusCode)
	require.Equal(t, http.StatusOK, h.doAsAdmin(t, http.MethodPatch, itemPath, map[string]any{"active": true}).StatusCode)
	require.Equal(t, http.StatusNoContent, h.doAsAdmin(t, http.MethodDelete, itemPath, nil).StatusCode)

	items := ctiAuditEntries(t, h, "item")
	require.Len(t, items, 3, "restore, archive and delete of the item")
	byAction := map[string]audit.Entry{}
	for _, e := range items {
		byAction[e.Action] = e
	}
	restored, deleted := byAction["item_restored"], byAction["item_deleted"]
	require.Equal(t, "Hardware › Laptop › Dock", restored.After["cti_path"])
	require.Equal(t, h.adminID, *restored.ActorID, "the signed-in administrator")
	require.Equal(t, "Hardware › Laptop › Dock", deleted.Before["cti_path"])
	require.Nil(t, deleted.After, "a delete has no after side")

	types := ctiAuditEntries(t, h, "type")
	require.Len(t, types, 1)
	require.Equal(t, "type_archived", types[0].Action)
	require.Equal(t, "Hardware › Laptop", types[0].After["cti_path"])

	categories := ctiAuditEntries(t, h, "category")
	require.Len(t, categories, 1)
	require.Equal(t, "category_archived", categories[0].Action)
	require.Equal(t, false, categories[0].After["active"])
}

// A key with categories:write archives a type; the entry names the key and
// its owner, the administrator, as every key change does.
func TestAdminCTI_KeyArchiveNamesTheKeyAndItsOwner(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	var cat, tp auditedNode
	res := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/categories", map[string]any{"name": "Software"})
	require.Equal(t, http.StatusCreated, res.StatusCode)
	decode(t, res, &cat)
	res = h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/categories/"+cat.ID+"/types", map[string]any{"name": "Editor"})
	require.Equal(t, http.StatusCreated, res.StatusCode)
	decode(t, res, &tp)

	token := adminKeyWithScopes(t, h, "categories:write")
	body, err := json.Marshal(map[string]any{"active": false})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/categories/"+cat.ID+"/types/"+tp.ID, bytes.NewReader(body))
	req.Header.Set("Authorization", "ApiKey "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	entries := ctiAuditEntries(t, h, "type")
	require.Len(t, entries, 1)
	e := entries[0]
	require.Equal(t, "type_archived", e.Action)
	require.Equal(t, "api", e.Via)
	require.Equal(t, "api_key", e.CredentialKind)
	require.Equal(t, h.adminID, *e.ActorID, "the key's owner")
}

// adminKeyWithScopes issues a key owned by the administrator. keyWithScopes
// records the owner as staff, which the account check refuses for an admin.
func adminKeyWithScopes(t *testing.T, h *harness, scopes ...string) string {
	t.Helper()
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
		ID: uuid.New(), Name: "admin scoped", HashedToken: hashed, UserID: h.adminID, Scopes: scopes, CreatedAt: time.Now(),
	}, user.RoleAdmin))
	return raw
}
