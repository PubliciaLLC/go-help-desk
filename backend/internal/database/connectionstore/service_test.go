package connectionstore_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The test values the contract leaves to the caller: the issuer is the origin
// of BASE_URL, the allow-list is the zero value (no restriction, which is what
// an absent setting means), and the redirect is a plain https address that is
// not the issuer's own host.
const (
	e2eIssuer   = "https://help.example.test"
	e2eRedirect = "https://app.example/cb"
)

// failAudit runs the real Runner but hands the function an audit store that
// refuses one action, to prove the change before it rolls back with the entry.
type failAudit struct {
	audit.Store
	action string
}

func (f failAudit) Create(ctx context.Context, e audit.Entry) error {
	if e.Action == f.action {
		return fmt.Errorf("audit store refused %s", e.Action)
	}
	return f.Store.Create(ctx, e)
}

type failingAtomic struct {
	*connectionstore.Runner
	action string
}

func (a failingAtomic) InTx(ctx context.Context, fn func(connection.Store, audit.Store) error) error {
	return a.Runner.InTx(ctx, func(s connection.Store, au audit.Store) error {
		return fn(s, failAudit{Store: au, action: a.action})
	})
}

type e2e struct {
	t        *testing.T
	ctx      context.Context
	db       *sql.DB
	svc      *connection.Service
	owner    uuid.UUID
	client   connection.Client
	verifier string
}

func (e *e2e) count(query string, args ...any) (n int) {
	e.t.Helper()
	require.NoError(e.t, e.db.QueryRowContext(e.ctx, query, args...).Scan(&n))
	return n
}

func (e *e2e) audited(grantID uuid.UUID, action string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM audit_log WHERE entity_type = $1 AND entity_id = $2 AND action = $3`,
		connection.EntityGrant, grantID, action)
}

func (e *e2e) authorize() (handle, binding string) {
	e.t.Helper()
	sum := sha256.Sum256([]byte(e.verifier))
	res, err := e.svc.Authorize(e.ctx, connection.AuthorizeInput{
		ClientID: e.client.ClientID, RedirectURI: e2eRedirect, ResponseType: "code",
		CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]), CodeChallengeMethod: "S256",
		State: "s1", Scope: "tickets:read tickets:write",
	})
	require.NoError(e.t, err)
	require.Equal(e.t, connection.ResultPending, res.Kind, "page error %q", res.PageError)
	return res.Handle, res.Binding
}

// session is a signed-in session of the owner's, the one an approval says it
// came from.
func (e *e2e) session() string {
	e.t.Helper()
	id := "session-" + uuid.NewString()
	_, err := e.db.ExecContext(e.ctx, `INSERT INTO sessions (id, user_id, data, expires_at)
		VALUES ($1, $2, '\x00', now() + interval '1 hour')`, id, e.owner)
	require.NoError(e.t, err)
	return id
}

func (e *e2e) approve(svc *connection.Service, handle, binding string, replaceOlder bool) (string, error) {
	return svc.Approve(e.ctx, connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: e.owner, SessionID: e.session(), ShownRole: user.RoleStaff,
		Scopes: []string{"tickets:read", "tickets:write"}, DisconnectOlder: replaceOlder,
	})
}

func codeOf(t *testing.T, redirect string) string {
	t.Helper()
	u, err := url.Parse(redirect)
	require.NoError(t, err)
	require.Equal(t, e2eIssuer, u.Query().Get("iss"))
	require.Equal(t, "s1", u.Query().Get("state"))
	code := u.Query().Get("code")
	require.NotEmpty(t, code)
	return code
}

func (e *e2e) exchange(code string) (connection.TokenPair, connection.Outcome) {
	e.t.Helper()
	pair, out, err := e.svc.Exchange(e.ctx, connection.ExchangeInput{
		Code: code, ClientID: e.client.ClientID, CodeVerifier: e.verifier, RedirectURI: e2eRedirect,
	})
	require.NoError(e.t, err)
	return pair, out
}

// connect is a whole consent: authorize, approve, exchange.
func (e *e2e) connect() (pair connection.TokenPair, code string, grantID uuid.UUID) {
	e.t.Helper()
	handle, binding := e.authorize()
	redirect, err := e.approve(e.svc, handle, binding, false)
	require.NoError(e.t, err)
	code = codeOf(e.t, redirect)
	pair, out := e.exchange(code)
	require.Equal(e.t, connection.Issued, out)
	owner, err := e.svc.LookupToken(e.ctx, pair.Access)
	require.NoError(e.t, err)
	return pair, code, owner.GrantID
}

// The Service over the real store and Runner, end to end: the two halves agree
// on what each statement returns, who locks and what commits, not only on the
// shape of the types.
func TestService_OverTheRealStore(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()

	owner := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Owner', 'staff')`,
		owner, owner.String()+"@example.com")
	require.NoError(t, err)

	runner := connectionstore.NewRunner(db.SQL)
	clock := func() time.Time { return time.Now().UTC() }
	svc := connection.NewService(connectionstore.New(db.Queries), runner, connection.Config{Issuer: e2eIssuer}, clock)

	name := "Test app"
	client, created, err := svc.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{e2eRedirect}})
	require.NoError(t, err)
	require.True(t, created)
	again, created, err := svc.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{e2eRedirect}})
	require.NoError(t, err)
	require.False(t, created, "identical metadata is the same client")
	require.Equal(t, client.ID, again.ID)

	e := &e2e{t: t, ctx: ctx, db: db.SQL, svc: svc, owner: owner, client: client, verifier: strings.Repeat("v", 43)}
	grants := func() int { return e.count(`SELECT count(*) FROM oauth_grants`) }

	t.Run("approve, exchange, refresh, replay of the code deletes the connection", func(t *testing.T) {
		handle, binding := e.authorize()

		req, view, err := svc.Lookup(ctx, handle, binding, owner)
		require.NoError(t, err)
		require.Equal(t, client.ID, req.Client.ID)
		require.Equal(t, []string{"tickets:read", "tickets:write"}, req.Scopes)
		require.Equal(t, e2eIssuer+"/mcp", req.Resource)
		require.True(t, view.FirstSeen)
		_, _, err = svc.Lookup(ctx, handle, strings.Repeat("0", 43), owner)
		require.ErrorIs(t, err, connection.ErrOtherBrowser)

		redirect, err := e.approve(svc, handle, binding, false)
		require.NoError(t, err)
		code := codeOf(t, redirect)
		_, _, err = svc.Lookup(ctx, handle, binding, owner)
		require.ErrorIs(t, err, connection.ErrRequestNotFound, "an approved request is spent")

		pair, out := e.exchange(code)
		require.Equal(t, connection.Issued, out)
		require.Equal(t, []string{"tickets:read", "tickets:write"}, pair.Scopes)
		require.Equal(t, 3600, pair.ExpiresIn)

		ow, err := svc.LookupToken(ctx, pair.Access)
		require.NoError(t, err)
		require.Equal(t, owner, ow.UserID)
		require.Equal(t, "staff", ow.Role)
		require.Equal(t, 1, grants())
		require.Equal(t, 1, e.audited(ow.GrantID, connection.ActionApproved), "the approval is audited in its transaction")
		c, _, err := svc.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{e2eRedirect}})
		require.NoError(t, err)
		require.NotNil(t, c.LastUsedAt, "the approval and the exchange mark the client used")

		rotated, out, err := svc.Refresh(ctx, connection.RefreshInput{RefreshToken: pair.Refresh, ClientID: client.ClientID})
		require.NoError(t, err)
		require.Equal(t, connection.Issued, out)
		require.NotEqual(t, pair.Access, rotated.Access)
		_, err = svc.LookupToken(ctx, rotated.Access)
		require.NoError(t, err)

		_, out, err = svc.Refresh(ctx, connection.RefreshInput{RefreshToken: pair.Refresh, ClientID: client.ClientID})
		require.NoError(t, err)
		require.Equal(t, connection.InGrace, out, "the old refresh token, inside the grace window")
		require.Equal(t, 1, grants())

		_, out = e.exchange(code)
		require.Equal(t, connection.Replayed, out)
		require.Zero(t, grants(), "the replayed code deleted the connection")
		_, err = svc.LookupToken(ctx, rotated.Access)
		require.ErrorIs(t, err, connection.ErrNotFound, "and its tokens went with it")
		require.Equal(t, 1, e.audited(ow.GrantID, connection.ActionRevoked), "the deletion is audited")
	})

	t.Run("revoke by the app", func(t *testing.T) {
		pair, _, grantID := e.connect()
		require.Equal(t, 1, grants())

		require.NoError(t, svc.Revoke(ctx, "ghd_pc_"+strings.Repeat("0", 32), pair.Refresh), "another app's revoke says nothing")
		require.Equal(t, 1, grants())

		require.NoError(t, svc.Revoke(ctx, client.ClientID, pair.Refresh))
		require.Zero(t, grants())
		_, err := svc.LookupToken(ctx, pair.Access)
		require.ErrorIs(t, err, connection.ErrNotFound)
		require.Equal(t, 1, e.audited(grantID, connection.ActionRevoked))
	})

	t.Run("an owner disabled inside the code's minute gets no pair", func(t *testing.T) {
		before := e.count(`SELECT count(*) FROM oauth_tokens`)
		handle, binding := e.authorize()
		redirect, err := e.approve(svc, handle, binding, false)
		require.NoError(t, err)
		code := codeOf(t, redirect)
		_, err = db.SQL.ExecContext(ctx, `UPDATE users SET disabled = true WHERE id = $1`, owner)
		require.NoError(t, err)
		defer func() {
			_, err := db.SQL.ExecContext(ctx, `UPDATE users SET disabled = false WHERE id = $1`, owner)
			require.NoError(t, err)
		}()
		pair, out := e.exchange(code)
		require.Equal(t, connection.Refused, out)
		require.Empty(t, pair.Access)
		require.Equal(t, before, e.count(`SELECT count(*) FROM oauth_tokens`), "no token was issued")
		_, err = db.SQL.ExecContext(ctx, `DELETE FROM oauth_grants`) // the refused exchange left its connection to the cleanup
		require.NoError(t, err)
	})

	t.Run("a failed audit entry undoes the approval and what it replaced", func(t *testing.T) {
		_, _, older := e.connect()
		require.Equal(t, 1, grants())

		handle, binding := e.authorize()
		failing := connection.NewService(connectionstore.New(db.Queries),
			failingAtomic{Runner: runner, action: connection.ActionApproved}, connection.Config{Issuer: e2eIssuer}, clock)
		_, err := e.approve(failing, handle, binding, true)
		require.Error(t, err)

		require.Equal(t, 1, grants(), "the new connection was not made")
		require.Equal(t, 0, e.audited(older, connection.ActionRevoked), "the audit entry of the replaced connection rolled back")
		_, _, err = svc.Lookup(ctx, handle, binding, owner)
		require.NoError(t, err, "the request is still pending")

		// The same request, approved for real, replaces the older connection.
		redirect, err := e.approve(svc, handle, binding, true)
		require.NoError(t, err)
		require.NotEmpty(t, codeOf(t, redirect))
		require.Equal(t, 1, grants())
		require.Equal(t, 1, e.audited(older, connection.ActionRevoked))
	})
}

// A Service whose clock is an hour out, over the real store: the code, the
// tokens and the grace window all run on the database's clock, so nothing
// notices.
func TestService_AppClockIsIrrelevant(t *testing.T) {
	for _, skew := range []time.Duration{-time.Hour, time.Hour} {
		t.Run(skew.String(), func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			defer closeDB()
			ctx := context.Background()
			owner := uuid.New()
			_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Owner', 'staff')`,
				owner, owner.String()+"@example.com")
			require.NoError(t, err)
			svc := connection.NewService(connectionstore.New(db.Queries), connectionstore.NewRunner(db.SQL),
				connection.Config{Issuer: e2eIssuer}, func() time.Time { return time.Now().Add(skew) })
			name := "Skewed"
			client, _, err := svc.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{e2eRedirect}})
			require.NoError(t, err)
			e := &e2e{t: t, ctx: ctx, db: db.SQL, svc: svc, owner: owner, client: client, verifier: strings.Repeat("v", 43)}

			pair, _, _ := e.connect()
			require.Equal(t, 3600, pair.ExpiresIn)
			rotated, out, err := svc.Refresh(ctx, connection.RefreshInput{RefreshToken: pair.Refresh, ClientID: client.ClientID})
			require.NoError(t, err)
			require.Equal(t, connection.Issued, out)
			_, out, err = svc.Refresh(ctx, connection.RefreshInput{RefreshToken: pair.Refresh, ClientID: client.ClientID})
			require.NoError(t, err)
			require.Equal(t, connection.InGrace, out, "a parallel refresh is in grace by the database's clock, whatever the app's says")
			_, err = svc.LookupToken(ctx, rotated.Access)
			require.NoError(t, err)
		})
	}
}

// One address filling its share of pending requests for an app does not stop
// anybody else connecting to that app, over the real statements.
func TestService_OneOriginCannotLockOutAnother(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	svc := connection.NewService(connectionstore.New(db.Queries), connectionstore.NewRunner(db.SQL),
		connection.Config{Issuer: e2eIssuer}, func() time.Time { return time.Now().UTC() })
	name := "Popular app"
	client, _, err := svc.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{e2eRedirect}})
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(strings.Repeat("v", 43)))
	authorize := func(origin, responseType string) connection.AuthorizeResult {
		res, err := svc.Authorize(ctx, connection.AuthorizeInput{
			ClientID: client.ClientID, RedirectURI: e2eRedirect, ResponseType: responseType, OriginKey: origin,
			CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]), CodeChallengeMethod: "S256",
		})
		require.NoError(t, err)
		return res
	}
	for i := 0; i < connection.MaxPendingPerOriginClient; i++ {
		kind := "code"
		if i%2 == 1 {
			kind = "token" // an error request: it is a row too
		}
		require.NotEqual(t, connection.ResultPage, authorize("2001:db8::/64", kind).Kind)
	}
	res := authorize("2001:db8::/64", "code")
	require.Equal(t, connection.ResultPage, res.Kind)
	require.Equal(t, connection.PageRateLimited, res.PageError)

	require.Equal(t, connection.ResultPending, authorize("198.51.100.7", "code").Kind,
		"another origin connects to the same app")
}

// Text Postgres cannot take (a NUL, bytes that are not UTF-8) is an app error or
// an unknown app, never a fault: GET /oauth/authorize?state=%00 is not a 500.
func TestService_TextThePostgresCannotTakeIsNotAFault(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	svc := connection.NewService(connectionstore.New(db.Queries), connectionstore.NewRunner(db.SQL),
		connection.Config{Issuer: e2eIssuer}, func() time.Time { return time.Now().UTC() })
	name := "App"
	client, _, err := svc.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{e2eRedirect}})
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(strings.Repeat("v", 43)))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	for _, state := range []string{"\x00", "a\x00b", "a\xffb"} {
		res, err := svc.Authorize(ctx, connection.AuthorizeInput{
			ClientID: client.ClientID, RedirectURI: e2eRedirect, ResponseType: "code", State: state, OriginKey: "o",
			CodeChallenge: challenge, CodeChallengeMethod: "S256",
		})
		require.NoError(t, err, "state %q", state)
		require.Equal(t, connection.ResultErrorRequest, res.Kind)
	}
	for _, id := range []string{"ghd_pc_\x00" + strings.Repeat("a", 31), "ghd_pc_\xff" + strings.Repeat("a", 31)} {
		res, err := svc.Authorize(ctx, connection.AuthorizeInput{ClientID: id, RedirectURI: e2eRedirect, ResponseType: "code"})
		require.NoError(t, err)
		require.Equal(t, connection.PageUnknownApp, res.PageError)
		_, _, err = svc.Refresh(ctx, connection.RefreshInput{RefreshToken: "x", ClientID: id})
		require.ErrorIs(t, err, connection.ErrUnknownClient)
		require.NoError(t, svc.Revoke(ctx, id, "x"), "revoke always answers 200")
		_, err = svc.Client(ctx, id)
		require.ErrorIs(t, err, connection.ErrUnknownClient)
	}
}

// Every revoke path over the real store, with its audit entry in the same
// transaction, the entry for "every connection of everyone" included (it names no
// entity, so its entity id is the zero UUID).
func TestService_RevokePathsOverTheRealStore(t *testing.T) {
	r := newRaceEnv(t)
	svc, ctx := r.svc, r.ctx
	other := uuid.New()
	_, err := r.db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Other', 'staff')`, other, other.String()+"@example.com")
	require.NoError(t, err)
	grants := func() int { return r.count(`SELECT count(*) FROM oauth_grants`) }
	entries := func(entityType, action string) int {
		return r.count(`SELECT count(*) FROM audit_log WHERE entity_type = $1 AND action = $2`, entityType, action)
	}

	t.Run("one connection, by its owner", func(t *testing.T) {
		_, _, g := r.connect()
		require.ErrorIs(t, svc.RevokeOne(ctx, other, other, g, connection.ReasonOwner), connection.ErrNotFound, "somebody else's is not found")
		require.Equal(t, 1, grants())
		require.NoError(t, svc.RevokeOne(ctx, r.owner, r.owner, g, connection.ReasonOwner))
		require.Zero(t, grants())
		require.Equal(t, 1, r.audited(g, connection.ActionRevoked))
	})

	t.Run("everything one person holds", func(t *testing.T) {
		r.connect()
		r.connect()
		n, err := svc.RevokeAllForUser(ctx, r.owner, r.owner, connection.ReasonOwnerSignOut)
		require.NoError(t, err)
		require.EqualValues(t, 2, n)
		require.Zero(t, grants())
		require.Equal(t, 1, entries(connection.EntityUser, connection.ActionUserRevoked), "one entry for the lot")
		var reason string
		require.NoError(t, r.db.SQL.QueryRowContext(ctx,
			`SELECT after->>'connection_reason' FROM audit_log WHERE action = $1 ORDER BY created_at DESC LIMIT 1`, connection.ActionUserRevoked).Scan(&reason))
		require.Equal(t, connection.ReasonOwnerSignOut, reason)
	})

	t.Run("everyone's connections to one app", func(t *testing.T) {
		r.connect()
		r.connect()
		before := entries(connection.EntityGrant, connection.ActionRevoked)
		n, err := svc.RevokeAllForClient(ctx, r.owner, r.client.ID)
		require.NoError(t, err)
		require.EqualValues(t, 2, n)
		require.Zero(t, grants())
		require.Equal(t, before+2, entries(connection.EntityGrant, connection.ActionRevoked), "one entry per connection")
	})

	t.Run("every connection of everyone", func(t *testing.T) {
		r.connect()
		n, err := svc.RevokeAll(ctx, r.owner)
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
		require.Zero(t, grants())
		require.Equal(t, 1, r.count(`SELECT count(*) FROM audit_log WHERE entity_type = $1 AND action = $2 AND entity_id = $3`,
			connection.EntityConnections, connection.ActionAllRevoked, uuid.Nil))
		n, err = svc.RevokeAll(ctx, r.owner)
		require.NoError(t, err)
		require.Zero(t, n)
		require.Equal(t, 1, entries(connection.EntityConnections, connection.ActionAllRevoked), "nothing to revoke, nothing audited")
	})
}
