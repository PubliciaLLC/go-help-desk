package main

import (
	"bytes"
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func provenanceFor(t *testing.T, db *sql.DB, entityID uuid.UUID, action string) (via, kind sql.NullString) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT via, credential_kind FROM audit_log WHERE entity_id = $1 AND action = $2`, entityID, action).Scan(&via, &kind))
	return via, kind
}

// The server's scheduled work (the sweeps, the auto-close, the retention purge)
// has no request and no person: its writes say "system", set once at the root of
// the scheduler's context. The root context the server starts from is NOT
// stamped, so a write nobody gave a door to stays NULL and is never mistaken for
// the scheduler's.
func TestAuditProvenance_SchedulerIsSystem(t *testing.T) {
	root := context.Background()
	ctx, stop := schedulerContext(root)
	defer stop()

	p, ok := audit.ProvenanceFrom(ctx)
	require.True(t, ok)
	require.Equal(t, audit.Provenance{Via: audit.ViaSystem}, p)
	_, ok = audit.ProvenanceFrom(root)
	require.False(t, ok, "the root context is not stamped")

	stop()
	require.Error(t, ctx.Err(), "it is still the cancellable context the sweeps stop with")
	ctx = context.WithoutCancel(ctx) // a write detached from the sweep keeps what it was stamped with

	f := newUnlockFixture(t)
	e := audit.Entry{ID: uuid.New(), EntityType: "scheduler_test", EntityID: uuid.New(), Action: "swept"}
	require.NoError(t, auditstore.New(f.q).Create(ctx, e))
	via, kind := provenanceFor(t, f.sqlDB, e.EntityID, "swept")
	require.Equal(t, "system", via.String)
	require.False(t, kind.Valid)

	e = audit.Entry{ID: uuid.New(), EntityType: "scheduler_test", EntityID: uuid.New(), Action: "unstamped"}
	require.NoError(t, auditstore.New(f.q).Create(root, e))
	via, _ = provenanceFor(t, f.sqlDB, e.EntityID, "unstamped")
	require.False(t, via.Valid, "no provenance is NULL, not system")
}

// unlock and reset-factors are run from a shell on the server: their entries say
// "cli", with the plain root context main hands them.
func TestAuditProvenance_CLIIsCLI(t *testing.T) {
	f := newUnlockFixture(t)
	ctx := context.Background()

	u, _ := f.lockedOutAdmin(t)
	require.NoError(t, unlock(ctx, u.Email, &bytes.Buffer{}))
	via, kind := provenanceFor(t, f.sqlDB, u.ID, "account_unlock")
	require.Equal(t, "cli", via.String)
	require.False(t, kind.Valid)

	other := user.User{ID: uuid.New(), Email: "mfa-" + uuid.NewString() + "@test.local", DisplayName: "Lost Phone",
		Role: user.RoleAdmin, PasswordHash: "$2a$10$x", MFASecret: "S", MFAEnabled: true}
	require.NoError(t, f.users.Create(ctx, other))
	require.NoError(t, resetFactors(ctx, other.Email))
	via, kind = provenanceFor(t, f.sqlDB, other.ID, "mfa_reset")
	require.Equal(t, "cli", via.String)
	require.False(t, kind.Valid)
}
