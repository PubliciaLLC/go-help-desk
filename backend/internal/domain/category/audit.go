package category

import (
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Archiving, restoring and deleting a category, type or item is audited in the
// same transaction as the change (1.3.0, owner ruling): the store writes these
// entries where it writes the change. The functions here decide what the entries
// say and are pure, so they test without a database. Creating, renaming and
// other edits are not audited.
const (
	AuditCategory = "category"
	AuditType     = "type"
	AuditItem     = "item"
)

// ActiveChangeEntry is the archive or restore entry for a node, or nil when
// active did not change (a rename, or archiving an archived node). Both sides
// carry the node's path, read before and after the change, so a PATCH that
// renames and archives at once shows both.
func ActiveChangeEntry(actor *uuid.UUID, entity string, id uuid.UUID, wasActive, isActive bool, beforePath, afterPath string) *audit.Entry {
	if wasActive == isActive {
		return nil
	}
	action := entity + "_archived"
	if isActive {
		action = entity + "_restored"
	}
	return &audit.Entry{
		ID: uuid.New(), ActorID: actor, EntityType: entity, EntityID: id, Action: action,
		Before:    map[string]any{"cti_path": beforePath, "active": wasActive},
		After:     map[string]any{"cti_path": afterPath, "active": isActive},
		CreatedAt: time.Now(),
	}
}

// DeletedEntry is the entry for a deleted node: its path and active flag before,
// nothing after.
func DeletedEntry(actor *uuid.UUID, entity string, id uuid.UUID, active bool, path string) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), ActorID: actor, EntityType: entity, EntityID: id, Action: entity + "_deleted",
		Before:    map[string]any{"cti_path": path, "active": active},
		CreatedAt: time.Now(),
	}
}
