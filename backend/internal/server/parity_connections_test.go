package server_test

import (
	"context"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// What the eleven routes of MCP connections need of the parity fixture.
//
// A connection is held by each account a route can name: the seeded requester,
// staff member and administrator (DELETE /me/connections/{id} revokes the
// caller's own, so each needs one) and Canary Otherperson (the person the
// administrator's routes name: GET and DELETE /admin/users/{id}/connections and
// the {grantId} of the one-connection delete). Every row of the matrix runs in a
// savepoint that is rolled back, so a delete takes nothing from the next row.
//
// The consent page's own routes are sent a handle that names no request: a
// handle is 256 random bits held with a cookie the matrix cannot hold, and the
// route's answer to a handle it does not know, 404 request_not_found, is the
// answer to a caller the cell lets through (parityDeclaredAnswers). The whole
// consent path, from authorize to the code, is pinned by TestConsent_* and the
// end-to-end flows.

// parityConnectionHandle is a handle no request has.
const parityConnectionHandle = "parity-handle-that-names-no-request"

func parityConnectHandle(*parityFixture) parityBody {
	return parityBody{Body: map[string]any{"handle": parityConnectionHandle}}
}

func parityConnectApprove(*parityFixture) parityBody {
	return parityBody{Body: map[string]any{
		"handle": parityConnectionHandle, "scopes": []string{"tickets:read"}, "role": "user", "disconnect_older": false,
	}}
}

// parityAddConnections gives each of the four accounts a connection to one app
// and records the ids (parityExtras.connGrant).
func parityAddConnections(e *parityEnv) {
	t, h, fx, ctx := e.t, e.h, e.fx, context.Background()
	t.Helper()
	fx.connGrant = map[uuid.UUID]uuid.UUID{}

	name := "Parity assistant"
	const redirect = "https://parity.example/cb"
	app, _, err := h.connections.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{redirect}})
	require.NoError(t, err)
	for _, acct := range []struct {
		id   uuid.UUID
		role user.Role
	}{
		{fx.reqID, user.RoleUser}, {fx.staffID, user.RoleStaff}, {fx.adminID, user.RoleAdmin}, {fx.otherUser.ID, fx.otherUser.Role},
		{fx.cc.account.ID, user.RoleUser}, {fx.cc.staff.ID, user.RoleStaff},
	} {
		started, err := h.connections.Authorize(ctx, connection.AuthorizeInput{
			ClientID: app.ClientID, RedirectURI: redirect, ResponseType: "code",
			CodeChallenge: pkceChallenge, CodeChallengeMethod: "S256", State: "parity", OriginKey: "parity",
		})
		require.NoError(t, err)
		require.Equal(t, connection.ResultPending, started.Kind, "the fixture's request is stored: %v", started.PageError)
		_, err = h.connections.Approve(ctx, connection.ApproveInput{
			Handle: started.Handle, Binding: started.Binding, UserID: acct.id, SessionID: h.liveSession(t, acct.id), ShownRole: acct.role,
			Scopes: []string{"tickets:read"},
		})
		require.NoError(t, err)
		grants, err := h.connections.ListForUser(ctx, acct.id)
		require.NoError(t, err)
		// The account may hold others already (the req_oauth callers' connections are
		// of the same three accounts): this app's is the fixture's.
		var mine []uuid.UUID
		for _, g := range grants {
			if g.Client.ID == app.ID {
				mine = append(mine, g.ID)
			}
		}
		require.Len(t, mine, 1)
		fx.connGrant[acct.id] = mine[0]
	}
}
