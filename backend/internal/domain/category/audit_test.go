package category_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
)

// Archiving and restoring a category, type or item writes one entry, only on a
// change of active; the entry shows the node's path before and after.
func TestActiveChangeEntry(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	cases := []struct {
		entity     string
		wasActive  bool
		isActive   bool
		wantAction string
	}{
		{category.AuditCategory, true, false, "category_archived"},
		{category.AuditType, true, false, "type_archived"},
		{category.AuditItem, true, false, "item_archived"},
		{category.AuditCategory, false, true, "category_restored"},
		{category.AuditType, false, true, "type_restored"},
		{category.AuditItem, false, true, "item_restored"},
	}
	for _, tc := range cases {
		t.Run(tc.wantAction, func(t *testing.T) {
			e := category.ActiveChangeEntry(&actor, tc.entity, id, tc.wasActive, tc.isActive, "Hardware", "Hardware")
			require.NotNil(t, e)
			require.Equal(t, tc.wantAction, e.Action)
			require.Equal(t, tc.entity, e.EntityType)
			require.Equal(t, id, e.EntityID)
			require.Equal(t, &actor, e.ActorID)
			require.Equal(t, map[string]any{"cti_path": "Hardware", "active": tc.wasActive}, e.Before)
			require.Equal(t, map[string]any{"cti_path": "Hardware", "active": tc.isActive}, e.After)
		})
	}

	t.Run("a rename with the archive shows both paths", func(t *testing.T) {
		e := category.ActiveChangeEntry(nil, category.AuditType, id, true, false, "Hardware › Laptop", "Hardware › Notebook")
		require.NotNil(t, e)
		require.Equal(t, "Hardware › Laptop", e.Before["cti_path"])
		require.Equal(t, "Hardware › Notebook", e.After["cti_path"])
	})

	t.Run("no change writes nothing", func(t *testing.T) {
		require.Nil(t, category.ActiveChangeEntry(&actor, category.AuditItem, id, true, true, "a", "b"))
		require.Nil(t, category.ActiveChangeEntry(&actor, category.AuditItem, id, false, false, "a", "a"))
	})
}

// Deleting a node writes one entry that keeps its path and active flag, and
// has no after side.
func TestDeletedEntry(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	for _, entity := range []string{category.AuditCategory, category.AuditType, category.AuditItem} {
		e := category.DeletedEntry(&actor, entity, id, false, "Hardware › Laptop")
		require.Equal(t, entity+"_deleted", e.Action)
		require.Equal(t, entity, e.EntityType)
		require.Equal(t, map[string]any{"cti_path": "Hardware › Laptop", "active": false}, e.Before)
		require.Nil(t, e.After)
	}
}
