package auditstore

import "github.com/publiciallc/go-help-desk/backend/internal/dbgen"

// The audit reads return one row type each, with the stored columns and the two
// roles the query reads beside them (audit_role_read). These copy the stored
// columns into the one type pageEntry takes.

func searchLog(r dbgen.SearchAuditLogRow) dbgen.AuditLog {
	return dbgen.AuditLog{
		ID:             r.ID,
		ActorID:        r.ActorID,
		EntityType:     r.EntityType,
		EntityID:       r.EntityID,
		Action:         r.Action,
		Before:         r.Before,
		After:          r.After,
		CreatedAt:      r.CreatedAt,
		Via:            r.Via,
		CredentialKind: r.CredentialKind,
		CredentialID:   r.CredentialID,
		ActorRole:      r.ActorRole,
		NamedRoles:     r.NamedRoles,
		RoleStamped:    r.RoleStamped,
	}
}

func searchTextLog(r dbgen.SearchAuditLogTextRow) dbgen.AuditLog {
	return dbgen.AuditLog{
		ID:             r.ID,
		ActorID:        r.ActorID,
		EntityType:     r.EntityType,
		EntityID:       r.EntityID,
		Action:         r.Action,
		Before:         r.Before,
		After:          r.After,
		CreatedAt:      r.CreatedAt,
		Via:            r.Via,
		CredentialKind: r.CredentialKind,
		CredentialID:   r.CredentialID,
		ActorRole:      r.ActorRole,
		NamedRoles:     r.NamedRoles,
		RoleStamped:    r.RoleStamped,
	}
}

func entityLog(r dbgen.ListAuditByEntityRow) dbgen.AuditLog {
	return dbgen.AuditLog{
		ID:             r.ID,
		ActorID:        r.ActorID,
		EntityType:     r.EntityType,
		EntityID:       r.EntityID,
		Action:         r.Action,
		Before:         r.Before,
		After:          r.After,
		CreatedAt:      r.CreatedAt,
		Via:            r.Via,
		CredentialKind: r.CredentialKind,
		CredentialID:   r.CredentialID,
		ActorRole:      r.ActorRole,
		NamedRoles:     r.NamedRoles,
		RoleStamped:    r.RoleStamped,
	}
}

func feedLog(r dbgen.ListAuditByEntityActionsRow) dbgen.AuditLog {
	return dbgen.AuditLog{
		ID:             r.ID,
		ActorID:        r.ActorID,
		EntityType:     r.EntityType,
		EntityID:       r.EntityID,
		Action:         r.Action,
		Before:         r.Before,
		After:          r.After,
		CreatedAt:      r.CreatedAt,
		Via:            r.Via,
		CredentialKind: r.CredentialKind,
		CredentialID:   r.CredentialID,
		ActorRole:      r.ActorRole,
		NamedRoles:     r.NamedRoles,
		RoleStamped:    r.RoleStamped,
	}
}
