package connectionstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// store is the method set WP-1b's connection.Store must contain for this
// package to satisfy it (the contract's section 2.1 names the Service methods,
// not the store's, so this is the agreement: one method per statement of
// section 3.2). The check is the compile-time one below.
type store interface {
	ClientByMetadataHash(ctx context.Context, hash string) (connectionstore.Client, bool, error)
	ClientByClientID(ctx context.Context, clientID string) (connectionstore.Client, bool, error)
	InsertClient(ctx context.Context, c connectionstore.NewClient, maxUnused int) (bool, error)
	MarkClientUsed(ctx context.Context, clientRowID uuid.UUID) error
	MarkClientRedeemed(ctx context.Context, clientRowID uuid.UUID) error
	ClientFirstSeen(ctx context.Context, clientRowID uuid.UUID) (bool, error)

	InsertRequest(ctx context.Context, r connectionstore.NewRequest, maxPerClient, maxTotal int) (bool, error)
	ConnectRequest(ctx context.Context, handleHash, bindingHash string) (connectionstore.ConnectRequest, bool, error)
	RequestHandleExists(ctx context.Context, handleHash string) (bool, error)
	DeleteConnectRequest(ctx context.Context, handleHash, bindingHash string) (connectionstore.ReturnTarget, bool, error)
	ApproveRequest(ctx context.Context, a connectionstore.Approval) (bool, error)

	LockUser(ctx context.Context, userID uuid.UUID) (connectionstore.LockedUser, bool, error)
	CountGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) (int, error)
	DeleteGrantsForUserClient(ctx context.Context, userID, clientRowID uuid.UUID) ([]connectionstore.DeletedGrant, error)
	InsertGrant(ctx context.Context, g connectionstore.NewGrant, maxGrants int) (bool, error)

	SpendCode(ctx context.Context, codeHash string) (connectionstore.SpentCode, bool, error)
	ReplayedCodeGrant(ctx context.Context, codeHash string) (uuid.UUID, bool, error)
	InsertToken(ctx context.Context, t connectionstore.NewToken) error
	SpendRefresh(ctx context.Context, tokenHash, publicClientID string) (connectionstore.SpentRefresh, bool, error)
	SpentRefresh(ctx context.Context, tokenHash string) (connectionstore.PriorRefresh, bool, error)
	LookupToken(ctx context.Context, tokenHash string) (connectionstore.TokenOwner, bool, error)
	TouchGrant(ctx context.Context, grantID uuid.UUID) error
	GrantByTokenAndClient(ctx context.Context, tokenHash, publicClientID string) (uuid.UUID, bool, error)

	GrantWithClient(ctx context.Context, grantID uuid.UUID) (connectionstore.GrantRow, bool, error)
	ListGrantsForUser(ctx context.Context, userID uuid.UUID) ([]connectionstore.GrantRow, error)
	ListGrants(ctx context.Context, clientRowID *uuid.UUID, limit, offset int) ([]connectionstore.GrantRow, int, error)
	DeleteGrant(ctx context.Context, grantID uuid.UUID) (connectionstore.DeletedGrant, bool, error)
	DeleteGrantForUser(ctx context.Context, grantID, userID uuid.UUID) (connectionstore.DeletedGrant, bool, error)
	DeleteGrantsForUser(ctx context.Context, userID uuid.UUID) ([]connectionstore.DeletedGrant, error)
	DeleteGrantsForClient(ctx context.Context, clientRowID uuid.UUID) ([]connectionstore.DeletedGrant, error)
	DeleteAllGrants(ctx context.Context) (int64, error)

	CleanupRequests(ctx context.Context) (int64, error)
	CleanupTokens(ctx context.Context) (int64, error)
	CleanupGrants(ctx context.Context) (int64, error)
	CleanupClients(ctx context.Context) (int64, error)
}

var _ store = (*connectionstore.Store)(nil)

// fx is a store over a transaction that is rolled back at the end of the test,
// and a handle on that transaction for the raw SQL a test seeds with.
type fx struct {
	t   *testing.T
	ctx context.Context
	s   *connectionstore.Store
	tx  *sql.Tx
}

func newFx(t *testing.T) *fx {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	return &fx{t: t, ctx: context.Background(), s: connectionstore.New(q), tx: tx}
}

func (f *fx) exec(stmt string, args ...any) {
	f.t.Helper()
	_, err := f.tx.ExecContext(f.ctx, stmt, args...)
	require.NoError(f.t, err, stmt)
}

func (f *fx) count(table string) (n int) {
	f.t.Helper()
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT count(*) FROM `+table).Scan(&n))
	return n
}

func (f *fx) user(role string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.exec(`INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'U', $3)`, id, id.String()+"@example.com", role)
	return id
}

func hex(n int, c string) string { return strings.Repeat(c, n) }

var seq int

// client inserts a registered app through the store and returns its row.
func (f *fx) client(name string) connectionstore.Client {
	f.t.Helper()
	seq++
	cid := fmt.Sprintf("ghd_pc_%032x", seq+int(time.Now().UnixNano()%1e9))
	hash := fmt.Sprintf("%064x", uuid.New().ID())
	n := name
	ok, err := f.s.InsertClient(f.ctx, connectionstore.NewClient{
		ID: uuid.New(), ClientID: cid, MetadataHash: hash, Name: &n,
		RedirectURIs: []string{"https://app.example/cb"},
	}, 1_000_000)
	require.NoError(f.t, err)
	require.True(f.t, ok)
	c, found, err := f.s.ClientByMetadataHash(f.ctx, hash)
	require.NoError(f.t, err)
	require.True(f.t, found)
	return c
}

// grant inserts a connection through the store.
func (f *fx) grant(userID, clientRow uuid.UUID, scopes ...string) uuid.UUID {
	f.t.Helper()
	if len(scopes) == 0 {
		scopes = []string{"tickets:read"}
	}
	id := uuid.New()
	ok, err := f.s.InsertGrant(f.ctx, connectionstore.NewGrant{
		ID: id, UserID: userID, ClientRowID: clientRow, Scopes: scopes,
		Resource: "https://h.example/mcp", ExpiresAt: time.Now().Add(90 * 24 * time.Hour),
	}, 1000)
	require.NoError(f.t, err)
	require.True(f.t, ok)
	return id
}

func (f *fx) token(grant uuid.UUID, kind string, hash string, expires time.Time) {
	f.t.Helper()
	require.NoError(f.t, f.s.InsertToken(f.ctx, connectionstore.NewToken{
		TokenHash: hash, GrantID: grant, Kind: kind, Scopes: []string{"tickets:read"}, ExpiresAt: expires,
	}))
}

func newReq(clientRow uuid.UUID, handle string) connectionstore.NewRequest {
	return connectionstore.NewRequest{
		ID: uuid.New(), HandleHash: handle, BindingHash: "bind-" + handle, ClientRowID: clientRow,
		RedirectURI: "https://app.example/cb", RedirectSent: true,
		CodeChallenge: ptr(hex(43, "c")), Scopes: []string{"tickets:read"}, Resource: ptr("https://h.example/mcp"),
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}
}

func ptr[T any](v T) *T { return &v }

func TestClients_InsertLookupAndCap(t *testing.T) {
	f := newFx(t)
	c := f.client("Claude")
	require.Equal(t, "Claude", *c.Name)
	require.Nil(t, c.LastUsedAt, "a new client has never been used")
	require.Nil(t, c.RedeemedAt)
	require.Equal(t, []string{"https://app.example/cb"}, c.RedirectURIs)

	byID, found, err := f.s.ClientByClientID(f.ctx, c.ClientID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, c.ID, byID.ID)

	_, found, err = f.s.ClientByClientID(f.ctx, "ghd_pc_"+hex(32, "0"))
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = f.s.ClientByMetadataHash(f.ctx, hex(64, "0"))
	require.NoError(t, err)
	require.False(t, found)

	t.Run("the cap counts never-used clients only", func(t *testing.T) {
		unused := 0
		require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT count(*) FROM oauth_public_clients WHERE last_used_at IS NULL`).Scan(&unused))
		ins := func(max int) bool {
			ok, err := f.s.InsertClient(f.ctx, connectionstore.NewClient{
				ID: uuid.New(), ClientID: "ghd_pc_" + strings.ReplaceAll(uuid.NewString(), "-", ""),
				MetadataHash: strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")[:64],
				RedirectURIs: []string{"https://x.example/cb"},
			}, max)
			require.NoError(t, err)
			return ok
		}
		require.False(t, ins(unused), "max_unused clients exist: nothing is inserted")
		require.True(t, ins(unused+1))
		require.False(t, ins(unused+1), "and now the cap is reached")

		require.NoError(t, f.s.MarkClientUsed(f.ctx, c.ID))
		require.True(t, ins(unused+1), "a used client no longer counts")
	})

	t.Run("an identical registration is reported, not inserted", func(t *testing.T) {
		_, err := f.s.InsertClient(f.ctx, connectionstore.NewClient{
			ID: uuid.New(), ClientID: "ghd_pc_" + hex(32, "1"), MetadataHash: hashOf(f, c.ID),
			RedirectURIs: []string{"https://app.example/cb"},
		}, 1_000_000)
		require.ErrorIs(t, err, connectionstore.ErrClientExists)
	})
}

// hashOf reads a client's metadata hash back, for the duplicate test.
func hashOf(f *fx, id uuid.UUID) (h string) {
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT metadata_hash FROM oauth_public_clients WHERE id = $1`, id).Scan(&h))
	return h
}

func TestClients_UsedAndRedeemed(t *testing.T) {
	f := newFx(t)
	c := f.client("A")

	require.NoError(t, f.s.MarkClientUsed(f.ctx, c.ID))
	got, _, _ := f.s.ClientByClientID(f.ctx, c.ClientID)
	require.NotNil(t, got.LastUsedAt)
	require.Nil(t, got.RedeemedAt, "an approval is not a redemption")

	require.NoError(t, f.s.MarkClientRedeemed(f.ctx, c.ID))
	got, _, _ = f.s.ClientByClientID(f.ctx, c.ClientID)
	require.NotNil(t, got.RedeemedAt)
	first := *got.RedeemedAt

	f.exec(`UPDATE oauth_public_clients SET redeemed_at = redeemed_at - interval '1 hour' WHERE id = $1`, c.ID)
	require.NoError(t, f.s.MarkClientRedeemed(f.ctx, c.ID))
	got, _, _ = f.s.ClientByClientID(f.ctx, c.ClientID)
	require.True(t, got.RedeemedAt.Before(first), "the first redemption stands")
}

func TestClientFirstSeen(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	first, err := f.s.ClientFirstSeen(f.ctx, c.ID)
	require.NoError(t, err)
	require.True(t, first)
	f.grant(f.user("user"), c.ID)
	first, err = f.s.ClientFirstSeen(f.ctx, c.ID)
	require.NoError(t, err)
	require.False(t, first, "somebody has connected to it")
}

func TestRequests_InsertCaps(t *testing.T) {
	f := newFx(t)
	a, b := f.client("A"), f.client("B")

	liveA, liveAll := 0, 0
	require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT count(*) FROM oauth_authorization_requests WHERE expires_at > now()`).Scan(&liveAll))
	require.Zero(t, liveAll, "a clean database")
	_ = liveA

	ins := func(c connectionstore.Client, h string, perClient, total int) bool {
		ok, err := f.s.InsertRequest(f.ctx, newReq(c.ID, h), perClient, total)
		require.NoError(t, err)
		return ok
	}
	require.True(t, ins(a, "h1", 2, 10))
	require.True(t, ins(a, "h2", 2, 10))
	require.False(t, ins(a, "h3", 2, 10), "a third live request for one client")
	require.True(t, ins(b, "h4", 2, 10), "another client has its own count")

	require.False(t, ins(b, "h5", 2, 3), "three live in all")
	require.True(t, ins(b, "h5", 2, 4))

	t.Run("an expired request is not counted", func(t *testing.T) {
		f.exec(`UPDATE oauth_authorization_requests SET expires_at = now() - interval '1 second' WHERE handle_hash IN ('h1', 'h2')`)
		require.True(t, ins(a, "h6", 2, 4))
	})

	t.Run("an error request is stored without a challenge", func(t *testing.T) {
		r := connectionstore.NewRequest{
			ID: uuid.New(), HandleHash: "e1", BindingHash: "b", ClientRowID: a.ID, RedirectURI: "https://app.example/cb",
			ErrorCode: ptr("invalid_scope"), ExpiresAt: time.Now().Add(time.Minute),
		}
		ok, err := f.s.InsertRequest(f.ctx, r, 100, 100)
		require.NoError(t, err)
		require.True(t, ok)
		got, found, err := f.s.ConnectRequest(f.ctx, "e1", "b")
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, "invalid_scope", *got.ErrorCode)
		require.Nil(t, got.CodeChallenge)
		require.Nil(t, got.Scopes)
		require.Nil(t, got.Resource)
	})
}

func TestConnectRequest_ByHandleAndBinding(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	r := newReq(c.ID, "h1")
	r.State = ptr("st")
	ok, err := f.s.InsertRequest(f.ctx, r, 100, 100)
	require.NoError(t, err)
	require.True(t, ok)

	got, found, err := f.s.ConnectRequest(f.ctx, "h1", "bind-h1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, r.ID, got.ID)
	require.Equal(t, c.ID, got.ClientRowID)
	require.Equal(t, c.ClientID, got.PublicClientID)
	require.Equal(t, "A", *got.ClientName)
	require.Equal(t, []string{"https://app.example/cb"}, got.RedirectURIs)
	require.Equal(t, "https://app.example/cb", got.RedirectURI)
	require.True(t, got.RedirectSent)
	require.Equal(t, "st", *got.State)
	require.Equal(t, hex(43, "c"), *got.CodeChallenge)
	require.Equal(t, []string{"tickets:read"}, got.Scopes)
	require.Equal(t, "https://h.example/mcp", *got.Resource)
	require.Nil(t, got.ErrorCode)

	_, found, err = f.s.ConnectRequest(f.ctx, "h1", "someone-else")
	require.NoError(t, err)
	require.False(t, found, "the wrong binding")

	exists, err := f.s.RequestHandleExists(f.ctx, "h1")
	require.NoError(t, err)
	require.True(t, exists, "the handle is live, which is what tells 'other browser' from 'not found'")
	exists, err = f.s.RequestHandleExists(f.ctx, "nope")
	require.NoError(t, err)
	require.False(t, exists)

	f.exec(`UPDATE oauth_authorization_requests SET expires_at = now() - interval '1 second'`)
	_, found, _ = f.s.ConnectRequest(f.ctx, "h1", "bind-h1")
	require.False(t, found, "expired")
	exists, _ = f.s.RequestHandleExists(f.ctx, "h1")
	require.False(t, exists)
}

func TestDeleteConnectRequest_ReturnsTheRedirectAndOnlyOnce(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	r := newReq(c.ID, "h1")
	r.State = ptr("st")
	_, err := f.s.InsertRequest(f.ctx, r, 100, 100)
	require.NoError(t, err)

	_, found, err := f.s.DeleteConnectRequest(f.ctx, "h1", "wrong")
	require.NoError(t, err)
	require.False(t, found)
	require.Equal(t, 1, f.count("oauth_authorization_requests"), "a wrong binding deletes nothing")

	got, found, err := f.s.DeleteConnectRequest(f.ctx, "h1", "bind-h1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "https://app.example/cb", got.RedirectURI)
	require.Equal(t, "st", *got.State)
	require.Zero(t, f.count("oauth_authorization_requests"))

	_, found, _ = f.s.DeleteConnectRequest(f.ctx, "h1", "bind-h1")
	require.False(t, found)
}

func TestApprove_Transaction(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	uid := f.user("staff")
	_, err := f.s.InsertRequest(f.ctx, newReq(c.ID, "h1"), 100, 100)
	require.NoError(t, err)

	t.Run("lock user", func(t *testing.T) {
		u, found, err := f.s.LockUser(f.ctx, uid)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, uid, u.ID)
		require.Equal(t, "staff", u.Role)

		_, found, _ = f.s.LockUser(f.ctx, uuid.New())
		require.False(t, found, "no such person")
		for _, set := range []string{"disabled = true", "deleted_at = now()"} {
			other := f.user("user")
			f.exec(`UPDATE users SET `+set+` WHERE id = $1`, other)
			_, found, _ = f.s.LockUser(f.ctx, other)
			require.False(t, found, set)
		}
		svc := uuid.New()
		f.exec(`INSERT INTO users (id, email, display_name, role, service_account) VALUES ($1, 's@service-account.invalid', 'S', 'staff', true)`, svc)
		_, found, _ = f.s.LockUser(f.ctx, svc)
		require.False(t, found, "a service account approves nothing")
	})

	t.Run("grant cap, count and disconnect older", func(t *testing.T) {
		g1 := f.grant(uid, c.ID)
		n, err := f.s.CountGrantsForUserClient(f.ctx, uid, c.ID)
		require.NoError(t, err)
		require.Equal(t, 1, n)

		ok, err := f.s.InsertGrant(f.ctx, connectionstore.NewGrant{
			ID: uuid.New(), UserID: uid, ClientRowID: c.ID, Scopes: []string{"tickets:read"},
			Resource: "r", ExpiresAt: time.Now().Add(time.Hour),
		}, 1)
		require.NoError(t, err)
		require.False(t, ok, "the person holds the maximum")

		gone, err := f.s.DeleteGrantsForUserClient(f.ctx, uid, c.ID)
		require.NoError(t, err)
		require.Len(t, gone, 1)
		require.Equal(t, g1, gone[0].ID)
		require.Equal(t, uid, gone[0].UserID)
		require.Equal(t, c.ID, gone[0].ClientRowID)
		require.Equal(t, []string{"tickets:read"}, gone[0].Scopes)

		ok, err = f.s.InsertGrant(f.ctx, connectionstore.NewGrant{
			ID: uuid.New(), UserID: uid, ClientRowID: c.ID, Scopes: []string{"tickets:read"},
			Resource: "r", ExpiresAt: time.Now().Add(time.Hour),
		}, 1)
		require.NoError(t, err)
		require.True(t, ok, "room again after the older one went")
	})

	t.Run("approve once, with the right binding, only a pending request", func(t *testing.T) {
		grant := f.grant(uid, c.ID, "tickets:read", "tickets:write")
		a := connectionstore.Approval{
			HandleHash: "h1", BindingHash: "wrong", UserID: uid, GrantID: grant,
			Scopes: []string{"tickets:read"}, CodeHash: "code1", CodeExpiresAt: time.Now().Add(time.Minute),
		}
		ok, err := f.s.ApproveRequest(f.ctx, a)
		require.NoError(t, err)
		require.False(t, ok, "wrong binding")

		a.BindingHash = "bind-h1"
		ok, err = f.s.ApproveRequest(f.ctx, a)
		require.NoError(t, err)
		require.True(t, ok)

		ok, err = f.s.ApproveRequest(f.ctx, a)
		require.NoError(t, err)
		require.False(t, ok, "the second approval finds it already approved")
		_, found, _ := f.s.ConnectRequest(f.ctx, "h1", "bind-h1")
		require.False(t, found, "an approved request is no longer a consent request")

		_, err = f.s.InsertRequest(f.ctx, connectionstore.NewRequest{
			ID: uuid.New(), HandleHash: "e1", BindingHash: "b", ClientRowID: c.ID, RedirectURI: "https://app.example/cb",
			ErrorCode: ptr("invalid_scope"), ExpiresAt: time.Now().Add(time.Minute),
		}, 100, 100)
		require.NoError(t, err)
		ok, err = f.s.ApproveRequest(f.ctx, connectionstore.Approval{
			HandleHash: "e1", BindingHash: "b", UserID: uid, GrantID: grant, Scopes: []string{"tickets:read"},
			CodeHash: "code2", CodeExpiresAt: time.Now().Add(time.Minute),
		})
		require.NoError(t, err)
		require.False(t, ok, "an error request cannot be approved")
	})
}

func TestCode_SpendOnceThenReplayed(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	uid := f.user("user")
	grant := f.grant(uid, c.ID, "tickets:read", "tickets:write")
	_, err := f.s.InsertRequest(f.ctx, newReq(c.ID, "h1"), 100, 100)
	require.NoError(t, err)
	ok, err := f.s.ApproveRequest(f.ctx, connectionstore.Approval{
		HandleHash: "h1", BindingHash: "bind-h1", UserID: uid, GrantID: grant,
		Scopes: []string{"tickets:read"}, CodeHash: "code", CodeExpiresAt: time.Now().Add(time.Minute),
	})
	require.NoError(t, err)
	require.True(t, ok)

	_, found, err := f.s.ReplayedCodeGrant(f.ctx, "code")
	require.NoError(t, err)
	require.False(t, found, "an unspent code has not been replayed")
	_, found, _ = f.s.SpendCode(f.ctx, "other")
	require.False(t, found)

	got, found, err := f.s.SpendCode(f.ctx, "code")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, grant, got.GrantID)
	require.Equal(t, uid, got.UserID)
	require.Equal(t, "https://app.example/cb", got.RedirectURI)
	require.True(t, got.RedirectSent)
	require.Equal(t, hex(43, "c"), got.CodeChallenge)
	require.Equal(t, "https://h.example/mcp", got.Resource)
	require.Equal(t, []string{"tickets:read"}, got.Scopes, "the approved scopes, not the requested")
	require.Equal(t, c.ClientID, got.PublicClientID)
	require.Equal(t, c.ID, got.ClientRowID)

	_, found, _ = f.s.SpendCode(f.ctx, "code")
	require.False(t, found, "the second spend finds nothing")
	replayed, found, err := f.s.ReplayedCodeGrant(f.ctx, "code")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, grant, replayed)

	t.Run("an expired code is not spent", func(t *testing.T) {
		_, err := f.s.InsertRequest(f.ctx, newReq(c.ID, "h2"), 100, 100)
		require.NoError(t, err)
		_, err = f.s.ApproveRequest(f.ctx, connectionstore.Approval{
			HandleHash: "h2", BindingHash: "bind-h2", UserID: uid, GrantID: grant,
			Scopes: []string{"tickets:read"}, CodeHash: "late", CodeExpiresAt: time.Now().Add(-time.Second),
		})
		require.NoError(t, err)
		_, found, _ := f.s.SpendCode(f.ctx, "late")
		require.False(t, found)
	})

	t.Run("a code whose connection is gone is refused", func(t *testing.T) {
		g2 := f.grant(uid, c.ID)
		_, err := f.s.InsertRequest(f.ctx, newReq(c.ID, "h3"), 100, 100)
		require.NoError(t, err)
		_, err = f.s.ApproveRequest(f.ctx, connectionstore.Approval{
			HandleHash: "h3", BindingHash: "bind-h3", UserID: uid, GrantID: g2,
			Scopes: []string{"tickets:read"}, CodeHash: "orphan", CodeExpiresAt: time.Now().Add(time.Minute),
		})
		require.NoError(t, err)
		_, found, err := f.s.DeleteGrant(f.ctx, g2)
		require.NoError(t, err)
		require.True(t, found)
		_, found, _ = f.s.SpendCode(f.ctx, "orphan")
		require.False(t, found, "the connection was deleted: grant_id went null and nothing spends")
		_, found, _ = f.s.ReplayedCodeGrant(f.ctx, "orphan")
		require.False(t, found)
	})
}

func TestInsertToken_ConnectionGoneIsErrGrantGone(t *testing.T) {
	f := newFx(t)
	err := f.s.InsertToken(f.ctx, connectionstore.NewToken{
		TokenHash: hex(64, "a"), GrantID: uuid.New(), Kind: "access", Scopes: []string{"tickets:read"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.ErrorIs(t, err, connectionstore.ErrGrantGone, "SQLSTATE 23503 on the grant")
}

func TestRefresh_SpendThenSpent(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	uid := f.user("staff")
	g := f.grant(uid, c.ID, "tickets:read", "tickets:write")
	rt := hex(64, "1")
	f.token(g, "refresh", rt, time.Now().Add(time.Hour))

	_, found, _ := f.s.SpendRefresh(f.ctx, rt, "ghd_pc_"+hex(32, "9"))
	require.False(t, found, "another client")
	_, found, _ = f.s.SpendRefresh(f.ctx, hex(64, "2"), c.ClientID)
	require.False(t, found, "unknown token")
	_, found, _ = f.s.SpentRefresh(f.ctx, rt)
	require.False(t, found, "not spent yet")

	got, found, err := f.s.SpendRefresh(f.ctx, rt, c.ClientID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, g, got.GrantID)
	require.Equal(t, uid, got.UserID)
	require.Equal(t, []string{"tickets:read", "tickets:write"}, got.Scopes, "the connection's scopes")
	require.Equal(t, "https://h.example/mcp", got.Resource)
	require.True(t, got.ExpiresAt.After(time.Now().Add(80*24*time.Hour)), "the connection's expiry")
	require.False(t, got.Disabled)
	require.False(t, got.Deleted)
	require.False(t, got.ServiceAccount)

	_, found, _ = f.s.SpendRefresh(f.ctx, rt, c.ClientID)
	require.False(t, found, "spent")
	prior, found, err := f.s.SpentRefresh(f.ctx, rt)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, g, prior.GrantID)
	require.WithinDuration(t, time.Now(), prior.UsedAt, time.Minute)

	t.Run("owner state is reported, not filtered", func(t *testing.T) {
		rt2 := hex(64, "3")
		f.token(g, "refresh", rt2, time.Now().Add(time.Hour))
		f.exec(`UPDATE users SET disabled = true, deleted_at = now() WHERE id = $1`, uid)
		got, found, err := f.s.SpendRefresh(f.ctx, rt2, c.ClientID)
		require.NoError(t, err)
		require.True(t, found)
		require.True(t, got.Disabled)
		require.True(t, got.Deleted)
	})

	t.Run("expired token, expired connection, access token", func(t *testing.T) {
		old := hex(64, "4")
		f.token(g, "refresh", old, time.Now().Add(-time.Second))
		_, found, _ := f.s.SpendRefresh(f.ctx, old, c.ClientID)
		require.False(t, found, "expired token")

		acc := hex(64, "5")
		f.token(g, "access", acc, time.Now().Add(time.Hour))
		_, found, _ = f.s.SpendRefresh(f.ctx, acc, c.ClientID)
		require.False(t, found, "an access token is not a refresh token")

		live := hex(64, "6")
		f.token(g, "refresh", live, time.Now().Add(time.Hour))
		f.exec(`UPDATE oauth_grants SET expires_at = now() - interval '1 second' WHERE id = $1`, g)
		_, found, _ = f.s.SpendRefresh(f.ctx, live, c.ClientID)
		require.False(t, found, "expired connection")
	})
}

func TestLookupToken(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	uid := f.user("admin")
	g := f.grant(uid, c.ID, "tickets:read", "tickets:write")
	at, rt := hex(64, "a"), hex(64, "b")
	f.token(g, "access", at, time.Now().Add(time.Hour))
	f.token(g, "refresh", rt, time.Now().Add(time.Hour))

	got, found, err := f.s.LookupToken(f.ctx, at)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, g, got.GrantID)
	require.Equal(t, uid, got.UserID)
	require.Equal(t, "admin", got.Role)
	require.Equal(t, []string{"tickets:read"}, got.Scopes, "the token's scopes")
	require.Equal(t, "https://h.example/mcp", got.Resource)
	require.Nil(t, got.LastUsedAt)
	require.False(t, got.Disabled || got.Deleted || got.ServiceAccount)

	_, found, _ = f.s.LookupToken(f.ctx, rt)
	require.False(t, found, "a refresh token is not an access token")
	_, found, _ = f.s.LookupToken(f.ctx, hex(64, "c"))
	require.False(t, found)

	require.NoError(t, f.s.TouchGrant(f.ctx, g))
	got, _, _ = f.s.LookupToken(f.ctx, at)
	require.NotNil(t, got.LastUsedAt)

	f.exec(`UPDATE users SET disabled = true WHERE id = $1`, uid)
	got, found, _ = f.s.LookupToken(f.ctx, at)
	require.True(t, found, "the owner's state is the caller's decision")
	require.True(t, got.Disabled)

	f.exec(`UPDATE oauth_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1`, at)
	_, found, _ = f.s.LookupToken(f.ctx, at)
	require.False(t, found, "expired token")

	f.exec(`UPDATE oauth_tokens SET expires_at = now() + interval '1 hour' WHERE token_hash = $1`, at)
	f.exec(`UPDATE oauth_grants SET expires_at = now() - interval '1 second' WHERE id = $1`, g)
	_, found, _ = f.s.LookupToken(f.ctx, at)
	require.False(t, found, "expired connection")
}

func TestGrantByTokenAndClient(t *testing.T) {
	f := newFx(t)
	c, other := f.client("A"), f.client("B")
	g := f.grant(f.user("user"), c.ID)
	rt := hex(64, "a")
	f.token(g, "refresh", rt, time.Now().Add(time.Hour))

	got, found, err := f.s.GrantByTokenAndClient(f.ctx, rt, c.ClientID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, g, got)
	_, found, _ = f.s.GrantByTokenAndClient(f.ctx, rt, other.ClientID)
	require.False(t, found, "another app's token is a no-op")
	_, found, _ = f.s.GrantByTokenAndClient(f.ctx, hex(64, "z"), c.ClientID)
	require.False(t, found)
}

func TestGrants_ListAndDelete(t *testing.T) {
	f := newFx(t)
	a, b := f.client("Alpha"), f.client("Beta")
	u1, u2 := f.user("user"), f.user("staff")
	g1 := f.grant(u1, a.ID)
	g2 := f.grant(u1, b.ID, "tickets:read", "tickets:write")
	g3 := f.grant(u2, a.ID)
	f.exec(`UPDATE oauth_grants SET created_at = now() - interval '2 hours' WHERE id = $1`, g1)
	f.exec(`UPDATE oauth_grants SET created_at = now() - interval '1 hour' WHERE id = $1`, g2)
	f.exec(`UPDATE oauth_grants SET created_at = now() - interval '3 hours' WHERE id = $1`, g3)

	t.Run("one grant with its client", func(t *testing.T) {
		got, found, err := f.s.GrantWithClient(f.ctx, g2)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, g2, got.ID)
		require.Equal(t, u1, got.UserID)
		require.Equal(t, b.ID, got.ClientRowID)
		require.Equal(t, "Beta", *got.ClientName)
		require.Equal(t, []string{"tickets:read", "tickets:write"}, got.Scopes)
		require.Equal(t, "https://h.example/mcp", got.Resource)
		_, found, _ = f.s.GrantWithClient(f.ctx, uuid.New())
		require.False(t, found)
	})

	t.Run("a person's list, newest first", func(t *testing.T) {
		got, err := f.s.ListGrantsForUser(f.ctx, u1)
		require.NoError(t, err)
		require.Len(t, got, 2)
		require.Equal(t, g2, got[0].ID)
		require.Equal(t, g1, got[1].ID)
		require.Equal(t, u1, got[0].UserID)
	})

	t.Run("the admin view, by app and paged", func(t *testing.T) {
		all, total, err := f.s.ListGrants(f.ctx, nil, 50, 0)
		require.NoError(t, err)
		require.Equal(t, 3, total)
		require.Len(t, all, 3)
		require.Equal(t, g1, all[0].ID, "Alpha before Beta, newest first inside an app")
		require.Equal(t, g3, all[1].ID)
		require.Equal(t, g2, all[2].ID)
		require.Equal(t, "staff", all[1].OwnerRole)
		require.Equal(t, u2, all[1].UserID)
		require.NotEmpty(t, all[1].OwnerEmail)
		require.Equal(t, "U", all[1].OwnerDisplayName)

		byApp, total, err := f.s.ListGrants(f.ctx, &b.ID, 50, 0)
		require.NoError(t, err)
		require.Equal(t, 1, total)
		require.Len(t, byApp, 1)
		require.Equal(t, g2, byApp[0].ID)

		page, total, err := f.s.ListGrants(f.ctx, nil, 1, 1)
		require.NoError(t, err)
		require.Equal(t, 3, total, "the total is of the whole, not the page")
		require.Len(t, page, 1)
		require.Equal(t, g3, page[0].ID)
	})

	t.Run("deletes", func(t *testing.T) {
		at := hex(64, "a")
		f.token(g1, "access", at, time.Now().Add(time.Hour))

		_, found, err := f.s.DeleteGrantForUser(f.ctx, g1, u2)
		require.NoError(t, err)
		require.False(t, found, "somebody else's connection")
		d, found, err := f.s.DeleteGrantForUser(f.ctx, g1, u1)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, g1, d.ID)
		require.Equal(t, u1, d.UserID)
		require.Equal(t, a.ID, d.ClientRowID)
		require.Zero(t, f.count("oauth_tokens"), "its tokens go with it")

		d, found, err = f.s.DeleteGrant(f.ctx, g2)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, g2, d.ID)
		require.Equal(t, u1, d.UserID)
		require.Equal(t, b.ID, d.ClientRowID)
		require.Equal(t, []string{"tickets:read", "tickets:write"}, d.Scopes)
		_, found, _ = f.s.DeleteGrant(f.ctx, g2)
		require.False(t, found)

		g4 := f.grant(u1, a.ID)
		g5 := f.grant(u1, b.ID)
		forUser, err := f.s.DeleteGrantsForUser(f.ctx, u1)
		require.NoError(t, err)
		require.Len(t, forUser, 2)
		ids := []uuid.UUID{forUser[0].ID, forUser[1].ID}
		require.ElementsMatch(t, []uuid.UUID{g4, g5}, ids)
		require.Equal(t, u1, forUser[0].UserID)
		require.Equal(t, 1, f.count("oauth_grants"), "only u2's is left")

		g6 := f.grant(u1, a.ID)
		forClient, err := f.s.DeleteGrantsForClient(f.ctx, a.ID)
		require.NoError(t, err)
		require.Len(t, forClient, 2)
		require.ElementsMatch(t, []uuid.UUID{g3, g6}, []uuid.UUID{forClient[0].ID, forClient[1].ID})
		require.Equal(t, a.ID, forClient[0].ClientRowID)
		require.Zero(t, f.count("oauth_grants"))

		f.grant(u1, a.ID)
		f.grant(u2, b.ID)
		n, err := f.s.DeleteAllGrants(f.ctx)
		require.NoError(t, err)
		require.EqualValues(t, 2, n)
		require.Zero(t, f.count("oauth_grants"))
	})
}

// The cleanup statements, one test each, with rows on both sides of every
// boundary the contract names (section 3.2, 4.9).
func TestCleanup_Requests(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	for _, h := range []string{"old", "fresh"} {
		_, err := f.s.InsertRequest(f.ctx, newReq(c.ID, h), 100, 100)
		require.NoError(t, err)
	}
	f.exec(`UPDATE oauth_authorization_requests SET created_at = now() - interval '1 day 1 minute' WHERE handle_hash = 'old'`)
	f.exec(`UPDATE oauth_authorization_requests SET created_at = now() - interval '23 hours' WHERE handle_hash = 'fresh'`)
	n, err := f.s.CleanupRequests(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	_, found, _ := f.s.ConnectRequest(f.ctx, "fresh", "bind-fresh")
	require.True(t, found)
	require.Equal(t, 1, f.count("oauth_authorization_requests"))
}

func TestCleanup_Tokens(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	g := f.grant(f.user("user"), c.ID)
	f.token(g, "access", hex(64, "a"), time.Now().Add(-time.Second))
	f.token(g, "refresh", hex(64, "b"), time.Now().Add(-time.Hour))
	f.token(g, "access", hex(64, "c"), time.Now().Add(time.Minute))
	f.token(g, "refresh", hex(64, "d"), time.Now().Add(time.Minute))
	n, err := f.s.CleanupTokens(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	require.Equal(t, 2, f.count("oauth_tokens"))
}

func TestCleanup_Grants(t *testing.T) {
	f := newFx(t)
	c := f.client("A")
	u := f.user("user")
	live := time.Now().Add(time.Hour)

	expired := f.grant(u, c.ID)
	f.exec(`UPDATE oauth_grants SET expires_at = now() - interval '1 second' WHERE id = $1`, expired)

	youngNoRefresh := f.grant(u, c.ID) // under an hour old: the exchange may still be coming
	oldNoRefresh := f.grant(u, c.ID)
	oldLiveRefresh := f.grant(u, c.ID)
	oldSpentRefresh := f.grant(u, c.ID)
	oldExpiredRefresh := f.grant(u, c.ID)
	oldAccessOnly := f.grant(u, c.ID)
	for _, g := range []uuid.UUID{oldNoRefresh, oldLiveRefresh, oldSpentRefresh, oldExpiredRefresh, oldAccessOnly} {
		f.exec(`UPDATE oauth_grants SET created_at = now() - interval '1 hour 1 minute' WHERE id = $1`, g)
	}
	f.token(oldLiveRefresh, "refresh", hex(64, "1"), live)
	f.token(oldSpentRefresh, "refresh", hex(64, "2"), live)
	f.exec(`UPDATE oauth_tokens SET used_at = now() WHERE token_hash = $1`, hex(64, "2"))
	f.token(oldExpiredRefresh, "refresh", hex(64, "3"), time.Now().Add(-time.Second))
	f.token(oldAccessOnly, "access", hex(64, "4"), live)

	n, err := f.s.CleanupGrants(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 5, n, "expired, and the old ones with no live unspent refresh token")

	left := map[uuid.UUID]bool{}
	rows, err := f.tx.QueryContext(f.ctx, `SELECT id FROM oauth_grants`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		require.NoError(t, rows.Scan(&id))
		left[id] = true
	}
	require.Equal(t, map[uuid.UUID]bool{youngNoRefresh: true, oldLiveRefresh: true}, left)
}

func TestCleanup_Clients(t *testing.T) {
	f := newFx(t)
	mk := func(name, lastUsed, created string) uuid.UUID {
		c := f.client(name)
		lu := "NULL"
		if lastUsed != "" {
			lu = "now() - interval '" + lastUsed + "'"
		}
		f.exec(`UPDATE oauth_public_clients SET created_at = now() - interval '`+created+`', last_used_at = `+lu+` WHERE id = $1`, c.ID)
		return c.ID
	}
	unusedOld := mk("unused-old", "", "25 hours")
	unusedYoung := mk("unused-young", "", "23 hours")
	idleOld := mk("idle-old", "31 days", "40 days")
	idleYoung := mk("idle-young", "29 days", "40 days")
	withGrant := mk("with-grant", "", "48 hours")
	f.grant(f.user("user"), withGrant)
	withRequest := mk("with-request", "", "48 hours")
	_, err := f.s.InsertRequest(f.ctx, newReq(withRequest, "h1"), 100, 100)
	require.NoError(t, err)
	expiredRequest := mk("with-expired-request", "", "48 hours")
	_, err = f.s.InsertRequest(f.ctx, newReq(expiredRequest, "h2"), 100, 100)
	require.NoError(t, err)
	f.exec(`UPDATE oauth_authorization_requests SET expires_at = now() - interval '1 second' WHERE handle_hash = 'h2'`)

	_ = idleYoung
	n, err := f.s.CleanupClients(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 3, n)

	left := map[uuid.UUID]bool{}
	rows, err := f.tx.QueryContext(f.ctx, `SELECT id FROM oauth_public_clients`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		require.NoError(t, rows.Scan(&id))
		left[id] = true
	}
	require.Equal(t, map[uuid.UUID]bool{unusedYoung: true, idleYoung: true, withGrant: true, withRequest: true}, left)
	require.False(t, left[unusedOld] || left[idleOld] || left[expiredRequest])
}

func TestRunner_CommitsAndRollsBack(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	r := connectionstore.NewRunner(db.SQL)

	err := r.InTx(ctx, func(s *connectionstore.Store, _ audit.Store) error {
		ok, err := s.InsertClient(ctx, connectionstore.NewClient{
			ID: uuid.New(), ClientID: "ghd_pc_" + hex(32, "a"), MetadataHash: hex(64, "a"), RedirectURIs: []string{"https://a.example/cb"},
		}, 100)
		require.True(t, ok)
		return err
	})
	require.NoError(t, err)
	_, found, err := connectionstore.New(db.Queries).ClientByMetadataHash(ctx, hex(64, "a"))
	require.NoError(t, err)
	require.True(t, found, "committed")

	boom := fmt.Errorf("boom")
	err = r.InTx(ctx, func(s *connectionstore.Store, _ audit.Store) error {
		_, err := s.InsertClient(ctx, connectionstore.NewClient{
			ID: uuid.New(), ClientID: "ghd_pc_" + hex(32, "b"), MetadataHash: hex(64, "b"), RedirectURIs: []string{"https://b.example/cb"},
		}, 100)
		require.NoError(t, err)
		return boom
	})
	require.ErrorIs(t, err, boom)
	_, found, _ = connectionstore.New(db.Queries).ClientByMetadataHash(ctx, hex(64, "b"))
	require.False(t, found, "rolled back: a store fault undoes everything")
}

// The audit entry and the change it describes commit together or not at all.
func TestRunner_AuditEntryRollsBackWithTheChange(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	r := connectionstore.NewRunner(db.SQL)

	entry := func() audit.Entry {
		return audit.Entry{ID: uuid.New(), EntityType: "oauth_connection", EntityID: uuid.New(), Action: "client", CreatedAt: time.Now()}
	}
	audited := func() (n int) {
		require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE entity_type = 'oauth_connection'`).Scan(&n))
		return n
	}

	require.Error(t, r.InTx(ctx, func(s *connectionstore.Store, a audit.Store) error {
		require.NoError(t, a.Create(ctx, entry()))
		return fmt.Errorf("the change failed")
	}))
	require.Zero(t, audited(), "no entry for a change that did not happen")

	require.NoError(t, r.InTx(ctx, func(s *connectionstore.Store, a audit.Store) error {
		return a.Create(ctx, entry())
	}))
	require.Equal(t, 1, audited())
}
