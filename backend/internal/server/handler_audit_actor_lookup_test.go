package server_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"golang.org/x/crypto/bcrypt"
)

// The admin-wide log looks up each page's actors in one query, not one per
// distinct actor (1.3.0 N+1, issue #1163). The statement count for a page does
// not grow with the number of actors on it.
func TestAudit_ActorLookupIsOneQueryPerPage(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	id := createTicketVia(t, h, h.doAsUser)

	counter := &countingDBTX{DBTX: h.tx}
	h.srv.SetUsersForTest(user.NewService(userstore.New(dbgen.New(counter)).WithKey(harnessAtRestKey(t)),
		auth.KeyCeiling, user.WithBcryptCost(bcrypt.MinCost)))
	measure := func() int64 {
		counter.n.Store(0)
		maskEntriesFor(t, h, "admin", id)
		return counter.n.Load()
	}

	before := measure()
	for i := 0; i < 20; i++ {
		acct, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email: fmt.Sprintf("actor%d-%s@test.local", i, uuid.NewString()[:8]), DisplayName: fmt.Sprintf("Actor %d", i), Role: user.RoleStaff})
		require.NoError(t, err)
		require.NoError(t, h.auditStore.Create(ctx, audit.Entry{
			ID: uuid.New(), ActorID: &acct.ID, EntityType: "ticket", EntityID: uuid.MustParse(id),
			Action: "planted", CreatedAt: time.Now().UTC(),
		}))
	}
	require.Equal(t, before, measure(), "twenty more actors on the page cost no more lookups")
}
