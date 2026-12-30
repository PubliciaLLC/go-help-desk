package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ratelimitstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// ticketLookupConns is small because each use is one short statement. Two, so
// one slow read does not queue every other ticket change behind it.
const ticketLookupConns = 2

// openTicketLookups opens the second pool, for what the ticket service reads and
// spends while its transaction holds a connection of the first
// (server.TicketLookups says why they cannot share one). Nothing that holds one
// of these connections waits for the main pool or for a ticket's row, so the
// wait always ends.
//
// It connects under the server's own name: the secrets commands refuse to run
// beside a connection of that name, and these read sealed rows too.
func openTicketLookups(ctx context.Context, databaseURL string, key *atrest.Key) (server.TicketLookups, func(), error) {
	pool, err := database.NewLimited(ctx, databaseURL, atreststore.ServerAppName, ticketLookupConns)
	if err != nil {
		return server.TicketLookups{}, nil, fmt.Errorf("opening the ticket lookup pool: %w", err)
	}
	q := dbgen.New(stdlib.OpenDBFromPool(pool))
	return server.TicketLookups{
		Admin:     admin.NewService(adminstore.New(q).WithKey(key)),
		Users:     user.NewService(userstore.New(q).WithKey(key), auth.KeyCeiling),
		Groups:    group.NewService(groupstore.New(q)),
		RateStore: ratelimitstore.New(q),
	}, pool.Close, nil
}
