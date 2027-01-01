package audit_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// The role stamp is never serialised: no API response built from an entry
// carries it, and audit.Redact never sees it (it is not in before or after).
func TestAudit_RoleStampIsNeverSerialised(t *testing.T) {
	const marker = "ZZ-ROLE-STAMP"
	actor := uuid.New()
	e := audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: "ticket", EntityID: uuid.New(), Action: "x",
		Before: map[string]any{"status_id": "a"}, After: map[string]any{"reporter_user_id": actor.String()},
		ActorRole: marker, NamedRoles: map[string]string{actor.String(): marker},
	}
	b, err := json.Marshal(e)
	require.NoError(t, err)
	require.NotContains(t, string(b), marker)
	require.NotContains(t, string(b), "actor_role")
	require.NotContains(t, string(b), "named_roles")

	before, after := audit.Redact(e.Before, e.After)
	rb, err := json.Marshal(map[string]any{"before": before, "after": after})
	require.NoError(t, err)
	require.NotContains(t, string(rb), marker)
}
