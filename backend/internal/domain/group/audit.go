package group

import (
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// AuditEntity is the entity type of a group's audit entries.
const AuditEntity = "group"

// Archiving, restoring and deleting a group is audited in the same transaction
// as the change: the store writes these entries where it writes the change. Creating,
// renaming, membership and scope edits are not audited.

// ActiveChangeEntry is the archive or restore entry, or nil when active did not
// change. Both sides carry the group's name, so a rename in the same update
// shows in the entry.
func ActiveChangeEntry(actor *uuid.UUID, before, after Group) *audit.Entry {
	if before.Active == after.Active {
		return nil
	}
	action := AuditEntity + "_archived"
	if after.Active {
		action = AuditEntity + "_restored"
	}
	return &audit.Entry{
		ID: uuid.New(), ActorID: actor, EntityType: AuditEntity, EntityID: after.ID, Action: action,
		Before:    map[string]any{"group_name": before.Name, "active": before.Active},
		After:     map[string]any{"group_name": after.Name, "active": after.Active},
		CreatedAt: time.Now(),
	}
}

// DeletedEntry is the entry for a deleted group: its name and active flag before,
// nothing after.
func DeletedEntry(actor *uuid.UUID, g Group) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), ActorID: actor, EntityType: AuditEntity, EntityID: g.ID, Action: AuditEntity + "_deleted",
		Before:    map[string]any{"group_name": g.Name, "active": g.Active},
		CreatedAt: time.Now(),
	}
}
