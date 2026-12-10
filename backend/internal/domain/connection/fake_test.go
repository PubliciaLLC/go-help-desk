package connection

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// fake is an in-memory Store and Atomic with the semantics of
// queries/oauth_connections.sql: what a statement matches, what it returns, and
// that "now" is a clock the test moves. InTx works on a snapshot and puts it
// back when fn fails, as a rolled-back transaction would. It is for the
// Service's decisions; the SQL itself is tested against Postgres.
type fake struct {
	s    *fakeState
	now  time.Time
	fail map[string]error // method name -> the fault it returns
	// calls records the Store methods called, in order, for ordering tests.
	calls []string
}

type fakeState struct {
	clients  map[uuid.UUID]*fakeClient
	requests map[uuid.UUID]*fakeRequest
	grants   map[uuid.UUID]*fakeGrant
	tokens   map[string]*fakeToken
	users    map[uuid.UUID]*fakeUser
	audit    []audit.Entry
}

type fakeClient struct {
	Client
	metadataHash string
}

type fakeRequest struct {
	id                      uuid.UUID
	handleHash, bindingHash string
	clientID                uuid.UUID
	redirectURI             string
	redirectSent            bool
	originKey               string
	state                   *string
	errorCode               *string
	challenge               *string
	scopes                  []string
	resource                *string
	createdAt, expiresAt    time.Time
	userID, grantID         *uuid.UUID
	codeHash                *string
	codeExpires, codeUsed   *time.Time
}

type fakeGrant struct {
	id, userID, clientID uuid.UUID
	scopes               []string
	resource             string
	redirectURI          string
	createdAt, expiresAt time.Time
	lastUsedAt           *time.Time
}

type fakeToken struct {
	hash      string
	grantID   uuid.UUID
	kind      TokenKind
	scopes    []string
	expiresAt time.Time
	usedAt    *time.Time
}

type fakeUser struct {
	id       uuid.UUID
	role     user.Role
	disabled bool
	deleted  *time.Time
	service  bool
	name     string
	email    string
	// sessionsEnded: every session of the person was ended (EndSessions, or a
	// test standing in for a recovery).
	sessionsEnded bool
	// epoch is the account's security epoch, which EndSessions adds one to.
	epoch int64
}

func newFake(now time.Time) *fake {
	return &fake{now: now, fail: map[string]error{}, s: &fakeState{
		clients: map[uuid.UUID]*fakeClient{}, requests: map[uuid.UUID]*fakeRequest{},
		grants: map[uuid.UUID]*fakeGrant{}, tokens: map[string]*fakeToken{}, users: map[uuid.UUID]*fakeUser{},
	}}
}

func (s *fakeState) clone() *fakeState {
	c := &fakeState{
		clients: map[uuid.UUID]*fakeClient{}, requests: map[uuid.UUID]*fakeRequest{},
		grants: map[uuid.UUID]*fakeGrant{}, tokens: map[string]*fakeToken{}, users: map[uuid.UUID]*fakeUser{},
		audit: append([]audit.Entry(nil), s.audit...),
	}
	for k, v := range s.clients {
		x := *v
		c.clients[k] = &x
	}
	for k, v := range s.requests {
		x := *v
		c.requests[k] = &x
	}
	for k, v := range s.grants {
		x := *v
		c.grants[k] = &x
	}
	for k, v := range s.tokens {
		x := *v
		c.tokens[k] = &x
	}
	for k, v := range s.users {
		x := *v
		c.users[k] = &x
	}
	return c
}

// InTx is Atomic.
func (f *fake) InTx(ctx context.Context, fn func(Store, audit.Store) error) error {
	saved := f.s.clone()
	if err := fn(f, fakeAudit{f}); err != nil {
		f.s = saved
		return err
	}
	return nil
}

type fakeAudit struct{ f *fake }

func (a fakeAudit) Create(_ context.Context, e audit.Entry) error {
	if err := a.f.fail["audit.Create"]; err != nil {
		return err
	}
	a.f.s.audit = append(a.f.s.audit, e)
	return nil
}
func (fakeAudit) ListByEntity(context.Context, string, uuid.UUID, int, int) ([]audit.Entry, error) {
	panic("not used")
}
func (fakeAudit) ListByEntityActions(context.Context, string, uuid.UUID, audit.ActionFilter, int, int) ([]audit.Entry, error) {
	panic("not used")
}
func (fakeAudit) Search(context.Context, audit.Filter, int, int) (audit.Page, error) {
	panic("not used")
}
func (fakeAudit) DeleteOlderThan(context.Context, time.Time) (int64, error) { panic("not used") }

// enter records a call and returns the fault injected for it.
func (f *fake) enter(name string) error {
	f.calls = append(f.calls, name)
	return f.fail[name]
}

func (f *fake) addUser(role user.Role) *fakeUser {
	u := &fakeUser{id: uuid.New(), role: role, name: "Pat", email: "pat@example.com"}
	f.s.users[u.id] = u
	return u
}

func (f *fake) live(t time.Time) bool { return t.After(f.now) }

func (f *fake) ClientByMetadataHash(_ context.Context, hash string) (Client, bool, error) {
	if err := f.enter("ClientByMetadataHash"); err != nil {
		return Client{}, false, err
	}
	for _, c := range f.s.clients {
		if c.metadataHash == hash {
			return c.Client, true, nil
		}
	}
	return Client{}, false, nil
}

func (f *fake) ClientByClientID(_ context.Context, clientID string) (Client, bool, error) {
	if err := f.enter("ClientByClientID"); err != nil {
		return Client{}, false, err
	}
	for _, c := range f.s.clients {
		if c.ClientID == clientID {
			return c.Client, true, nil
		}
	}
	return Client{}, false, nil
}

// InsertClient is EvictUnusedClients then InsertPublicClient: the duplicate is
// found by the insert, after the eviction, as in Postgres.
func (f *fake) InsertClient(_ context.Context, c NewClient, maxUnused int) error {
	if err := f.enter("InsertClient"); err != nil {
		return err
	}
	var evictable []*fakeClient
	unused := 0
	for _, x := range f.s.clients {
		if x.LastUsedAt != nil {
			continue
		}
		unused++
		if f.hasGrant(x.ID) || f.hasLiveRequest(x.ID) {
			continue
		}
		evictable = append(evictable, x)
	}
	sort.Slice(evictable, func(i, j int) bool {
		if !evictable[i].CreatedAt.Equal(evictable[j].CreatedAt) {
			return evictable[i].CreatedAt.Before(evictable[j].CreatedAt)
		}
		return evictable[i].ID.String() < evictable[j].ID.String()
	})
	for n := unused - (maxUnused - 1); n > 0 && len(evictable) > 0; n-- {
		delete(f.s.clients, evictable[0].ID)
		evictable = evictable[1:]
	}
	for _, x := range f.s.clients {
		if x.metadataHash == c.MetadataHash {
			return ErrClientExists
		}
	}
	f.s.clients[c.ID] = &fakeClient{metadataHash: c.MetadataHash, Client: Client{
		ID: c.ID, ClientID: c.ClientID, Name: c.Name, RedirectURIs: c.RedirectURIs,
		SoftwareID: c.SoftwareID, SoftwareVersion: c.SoftwareVersion, CreatedAt: f.now,
	}}
	return nil
}

func (f *fake) hasGrant(clientID uuid.UUID) bool {
	for _, g := range f.s.grants {
		if g.clientID == clientID {
			return true
		}
	}
	return false
}

func (f *fake) hasLiveRequest(clientID uuid.UUID) bool {
	for _, r := range f.s.requests {
		if r.clientID == clientID && f.live(r.expiresAt) {
			return true
		}
	}
	return false
}

func (f *fake) MarkClientUsed(_ context.Context, id uuid.UUID) error {
	if err := f.enter("MarkClientUsed"); err != nil {
		return err
	}
	if c := f.s.clients[id]; c != nil {
		t := f.now
		c.LastUsedAt = &t
	}
	return nil
}

func (f *fake) InsertRequest(_ context.Context, r NewRequest, caps RequestCaps) (bool, error) {
	if err := f.enter("InsertRequest"); err != nil {
		return false, err
	}
	if f.s.clients[r.ClientRowID] == nil {
		return false, ErrClientGone
	}
	perOriginClient, perOrigin, total := 0, 0, 0
	for _, x := range f.s.requests {
		if f.live(x.expiresAt) {
			total++
			if x.originKey == r.OriginKey && x.userID == nil {
				perOrigin++
				if x.clientID == r.ClientRowID {
					perOriginClient++
				}
			}
		}
	}
	if perOriginClient >= caps.PerOriginClient || perOrigin >= caps.PerOrigin || total >= caps.Total {
		return false, nil
	}
	f.s.requests[r.ID] = &fakeRequest{
		id: r.ID, handleHash: r.HandleHash, bindingHash: r.BindingHash, clientID: r.ClientRowID, originKey: r.OriginKey,
		redirectURI: r.RedirectURI, redirectSent: r.RedirectSent, state: r.State, errorCode: r.ErrorCode,
		challenge: r.CodeChallenge, scopes: r.Scopes, resource: r.Resource, createdAt: f.now, expiresAt: f.now.Add(r.TTL),
	}
	return true, nil
}

func (f *fake) ConnectRequest(_ context.Context, handleHash, bindingHash string) (ConnectRequest, bool, error) {
	if err := f.enter("ConnectRequest"); err != nil {
		return ConnectRequest{}, false, err
	}
	for _, r := range f.s.requests {
		if r.handleHash == handleHash && r.bindingHash == bindingHash && r.userID == nil && f.live(r.expiresAt) {
			c := f.s.clients[r.clientID].Client
			return ConnectRequest{
				ID: r.id, ClientRowID: c.ID, PublicClientID: c.ClientID, ClientName: c.Name, RedirectURIs: c.RedirectURIs,
				RedirectURI: r.redirectURI, RedirectSent: r.redirectSent, State: r.state, ErrorCode: r.errorCode,
				CodeChallenge: r.challenge, Resource: r.resource, Scopes: r.scopes, ExpiresAt: r.expiresAt,
			}, true, nil
		}
	}
	return ConnectRequest{}, false, nil
}

func (f *fake) RequestHandleExists(_ context.Context, handleHash string) (bool, error) {
	if err := f.enter("RequestHandleExists"); err != nil {
		return false, err
	}
	for _, r := range f.s.requests {
		if r.handleHash == handleHash && r.userID == nil && f.live(r.expiresAt) {
			return true, nil
		}
	}
	return false, nil
}

func (f *fake) ClientFirstSeen(_ context.Context, clientRowID uuid.UUID) (bool, error) {
	if err := f.enter("ClientFirstSeen"); err != nil {
		return false, err
	}
	for _, g := range f.s.grants {
		if g.clientID == clientRowID {
			return false, nil
		}
	}
	return true, nil
}

func (f *fake) CountGrantsForUserClient(_ context.Context, userID, clientRowID uuid.UUID) (int, error) {
	if err := f.enter("CountGrantsForUserClient"); err != nil {
		return 0, err
	}
	n := 0
	for _, g := range f.s.grants {
		if g.userID == userID && g.clientID == clientRowID {
			n++
		}
	}
	return n, nil
}

func (f *fake) LockUser(_ context.Context, id uuid.UUID) (LockedUser, bool, error) {
	if err := f.enter("LockUser"); err != nil {
		return LockedUser{}, false, err
	}
	u := f.s.users[id]
	if u == nil || u.deleted != nil || u.disabled || u.service {
		return LockedUser{}, false, nil
	}
	return LockedUser{ID: u.id, Role: string(u.role)}, true, nil
}

// SessionLive: a person's sessions are live until they are ended.
func (f *fake) SessionLive(_ context.Context, _ string, userID uuid.UUID) (bool, error) {
	if err := f.enter("SessionLive"); err != nil {
		return false, err
	}
	u := f.s.users[userID]
	return u != nil && !u.sessionsEnded, nil
}

func (f *fake) EndSessions(_ context.Context, userID uuid.UUID, from *int64) (int64, bool, error) {
	if err := f.enter("EndSessions"); err != nil {
		return 0, false, err
	}
	u := f.s.users[userID]
	if u == nil || (from != nil && *from != u.epoch) {
		return 0, false, nil
	}
	u.sessionsEnded = true
	u.epoch++
	return u.epoch, true, nil
}

func (f *fake) deleteWhere(match func(*fakeGrant) bool) []DeletedGrant {
	var out []DeletedGrant
	for id, g := range f.s.grants {
		if match(g) {
			out = append(out, DeletedGrant{ID: g.id, UserID: g.userID, ClientRowID: g.clientID, Scopes: g.scopes, RedirectURI: g.redirectURI})
			delete(f.s.grants, id)
			for h, t := range f.s.tokens {
				if t.grantID == id {
					delete(f.s.tokens, h)
				}
			}
			for _, r := range f.s.requests {
				if r.grantID != nil && *r.grantID == id {
					r.grantID = nil
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	return out
}

func (f *fake) DeleteGrantsForUserClient(_ context.Context, userID, clientRowID uuid.UUID) ([]DeletedGrant, error) {
	if err := f.enter("DeleteGrantsForUserClient"); err != nil {
		return nil, err
	}
	return f.deleteWhere(func(g *fakeGrant) bool { return g.userID == userID && g.clientID == clientRowID }), nil
}

func (f *fake) InsertGrant(_ context.Context, g NewGrant, maxGrants int) (bool, error) {
	if err := f.enter("InsertGrant"); err != nil {
		return false, err
	}
	n := 0
	for _, x := range f.s.grants {
		if x.userID == g.UserID {
			n++
		}
	}
	if n >= maxGrants {
		return false, nil
	}
	f.s.grants[g.ID] = &fakeGrant{
		id: g.ID, userID: g.UserID, clientID: g.ClientRowID, scopes: g.Scopes,
		resource: g.Resource, redirectURI: g.RedirectURI, createdAt: f.now, expiresAt: f.now.Add(g.TTL),
	}
	return true, nil
}

func (f *fake) ApproveRequest(_ context.Context, a Approval) (bool, error) {
	if err := f.enter("ApproveRequest"); err != nil {
		return false, err
	}
	for _, r := range f.s.requests {
		if r.handleHash == a.HandleHash && r.bindingHash == a.BindingHash && r.userID == nil &&
			r.errorCode == nil && f.live(r.expiresAt) {
			uid, gid, ch, ce := a.UserID, a.GrantID, a.CodeHash, f.now.Add(a.CodeTTL)
			r.userID, r.grantID, r.scopes, r.codeHash, r.codeExpires = &uid, &gid, a.Scopes, &ch, &ce
			return true, nil
		}
	}
	return false, nil
}

func (f *fake) DeleteConnectRequest(_ context.Context, handleHash, bindingHash string) (ReturnTarget, bool, error) {
	if err := f.enter("DeleteConnectRequest"); err != nil {
		return ReturnTarget{}, false, err
	}
	for id, r := range f.s.requests {
		if r.handleHash == handleHash && r.bindingHash == bindingHash && r.userID == nil && r.errorCode == nil && f.live(r.expiresAt) {
			delete(f.s.requests, id)
			return ReturnTarget{RedirectURI: r.redirectURI, State: r.state}, true, nil
		}
	}
	return ReturnTarget{}, false, nil
}

func (f *fake) SpendCode(_ context.Context, codeHash string) (SpentCode, bool, error) {
	if err := f.enter("SpendCode"); err != nil {
		return SpentCode{}, false, err
	}
	for _, r := range f.s.requests {
		if r.codeHash == nil || *r.codeHash != codeHash || r.codeUsed != nil || !f.live(*r.codeExpires) {
			continue
		}
		g := f.s.grants[*r.grantID]
		if g == nil {
			continue
		}
		t := f.now
		r.codeUsed = &t
		c := f.s.clients[r.clientID]
		u := f.s.users[*r.userID]
		return SpentCode{
			GrantID: g.id, UserID: *r.userID, RedirectURI: r.redirectURI, RedirectSent: r.redirectSent,
			CodeChallenge: *r.challenge, Resource: *r.resource, Scopes: r.scopes,
			PublicClientID: c.ClientID, ClientRowID: c.ID,
			Disabled: u.disabled, Deleted: u.deleted != nil, ServiceAccount: u.service,
		}, true, nil
	}
	return SpentCode{}, false, nil
}

func (f *fake) ReplayedCodeGrant(_ context.Context, codeHash string) (uuid.UUID, bool, error) {
	if err := f.enter("ReplayedCodeGrant"); err != nil {
		return uuid.Nil, false, err
	}
	for _, r := range f.s.requests {
		if r.codeHash != nil && *r.codeHash == codeHash && r.codeUsed != nil && r.grantID != nil {
			return *r.grantID, true, nil
		}
	}
	return uuid.Nil, false, nil
}

// InsertToken is the statement's LEAST(now + ttl, the connection's expiry), and
// its expires_in is the whole seconds left of that.
func (f *fake) InsertToken(_ context.Context, t NewToken) (int, error) {
	if err := f.enter("InsertToken"); err != nil {
		return 0, err
	}
	g := f.s.grants[t.GrantID]
	if g == nil {
		return 0, ErrGrantGone
	}
	exp := f.now.Add(t.TTL)
	if g.expiresAt.Before(exp) {
		exp = g.expiresAt
	}
	f.s.tokens[t.TokenHash] = &fakeToken{hash: t.TokenHash, grantID: t.GrantID, kind: TokenKind(t.Kind), scopes: t.Scopes, expiresAt: exp}
	return int(exp.Sub(f.now) / time.Second), nil
}

func (f *fake) SpendRefresh(_ context.Context, tokenHash, publicClientID string) (SpentRefresh, bool, error) {
	if err := f.enter("SpendRefresh"); err != nil {
		return SpentRefresh{}, false, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil || t.kind != KindRefresh || t.usedAt != nil || !f.live(t.expiresAt) {
		return SpentRefresh{}, false, nil
	}
	g := f.s.grants[t.grantID]
	if g == nil || !f.live(g.expiresAt) || f.s.clients[g.clientID].ClientID != publicClientID {
		return SpentRefresh{}, false, nil
	}
	u := f.s.users[g.userID]
	now := f.now
	t.usedAt = &now
	return SpentRefresh{
		GrantID: g.id, UserID: g.userID, Scopes: g.scopes, Resource: g.resource,
		Disabled: u.disabled, Deleted: u.deleted != nil, ServiceAccount: u.service,
	}, true, nil
}

// SpentRefresh decides the grace by the fake's clock, the one that wrote used_at.
func (f *fake) SpentRefresh(_ context.Context, tokenHash string, grace time.Duration) (PriorRefresh, bool, error) {
	if err := f.enter("SpentRefresh"); err != nil {
		return PriorRefresh{}, false, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil || t.kind != KindRefresh || t.usedAt == nil {
		return PriorRefresh{}, false, nil
	}
	return PriorRefresh{GrantID: t.grantID, InGrace: f.now.Sub(*t.usedAt) <= grace}, true, nil
}

func (f *fake) LookupToken(_ context.Context, tokenHash string) (TokenOwner, bool, error) {
	if err := f.enter("LookupToken"); err != nil {
		return TokenOwner{}, false, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil || t.kind != KindAccess || !f.live(t.expiresAt) {
		return TokenOwner{}, false, nil
	}
	g := f.s.grants[t.grantID]
	if g == nil || !f.live(g.expiresAt) {
		return TokenOwner{}, false, nil
	}
	u := f.s.users[g.userID]
	return TokenOwner{
		GrantID: g.id, Scopes: t.scopes, Resource: g.resource, LastUsedAt: g.lastUsedAt, UserID: u.id,
		Role: string(u.role), Disabled: u.disabled, Deleted: u.deleted != nil, ServiceAccount: u.service,
	}, true, nil
}

func (f *fake) TouchGrant(_ context.Context, id uuid.UUID) error {
	if err := f.enter("TouchGrant"); err != nil {
		return err
	}
	if g := f.s.grants[id]; g != nil {
		t := f.now
		g.lastUsedAt = &t
	}
	return nil
}

func (f *fake) GrantByTokenAndClient(_ context.Context, tokenHash, publicClientID string) (uuid.UUID, bool, error) {
	if err := f.enter("GrantByTokenAndClient"); err != nil {
		return uuid.Nil, false, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil {
		return uuid.Nil, false, nil
	}
	g := f.s.grants[t.grantID]
	if g == nil || f.s.clients[g.clientID].ClientID != publicClientID {
		return uuid.Nil, false, nil
	}
	return g.id, true, nil
}

func (f *fake) grantRow(g *fakeGrant) GrantRow {
	c := f.s.clients[g.clientID].Client
	return GrantRow{
		ID: g.id, UserID: g.userID, ClientRowID: c.ID, Scopes: g.scopes, Resource: g.resource, RedirectURI: g.redirectURI, CreatedAt: g.createdAt,
		ExpiresAt: g.expiresAt, LastUsedAt: g.lastUsedAt,
		ClientName: c.Name, RedirectURIs: c.RedirectURIs, SoftwareID: c.SoftwareID, SoftwareVersion: c.SoftwareVersion,
	}
}

func (f *fake) GrantWithClient(_ context.Context, id uuid.UUID) (GrantRow, bool, error) {
	if err := f.enter("GrantWithClient"); err != nil {
		return GrantRow{}, false, err
	}
	g := f.s.grants[id]
	if g == nil {
		return GrantRow{}, false, nil
	}
	return f.grantRow(g), true, nil
}

func (f *fake) DeleteGrant(_ context.Context, id uuid.UUID) (DeletedGrant, bool, error) {
	if err := f.enter("DeleteGrant"); err != nil {
		return DeletedGrant{}, false, err
	}
	d := f.deleteWhere(func(g *fakeGrant) bool { return g.id == id })
	if len(d) == 0 {
		return DeletedGrant{}, false, nil
	}
	return d[0], true, nil
}

func (f *fake) DeleteGrantForUser(_ context.Context, id, userID uuid.UUID) (DeletedGrant, bool, error) {
	if err := f.enter("DeleteGrantForUser"); err != nil {
		return DeletedGrant{}, false, err
	}
	d := f.deleteWhere(func(g *fakeGrant) bool { return g.id == id && g.userID == userID })
	if len(d) == 0 {
		return DeletedGrant{}, false, nil
	}
	return d[0], true, nil
}

func (f *fake) DeleteGrantsForUser(_ context.Context, userID uuid.UUID) ([]DeletedGrant, error) {
	if err := f.enter("DeleteGrantsForUser"); err != nil {
		return nil, err
	}
	out := f.deleteWhere(func(g *fakeGrant) bool { return g.userID == userID })
	for id, r := range f.s.requests {
		if r.userID != nil && *r.userID == userID {
			delete(f.s.requests, id)
		}
	}
	return out, nil
}

func (f *fake) LockAccountsForConnectionEnd(_ context.Context) error {
	return f.enter("LockAccountsForConnectionEnd")
}

func (f *fake) DeleteGrantsForClient(_ context.Context, clientRowID uuid.UUID) ([]DeletedGrant, error) {
	if err := f.enter("DeleteGrantsForClient"); err != nil {
		return nil, err
	}
	return f.deleteWhere(func(g *fakeGrant) bool { return g.clientID == clientRowID }), nil
}

func (f *fake) DeleteAllGrants(_ context.Context) (int64, error) {
	if err := f.enter("DeleteAllGrants"); err != nil {
		return 0, err
	}
	return int64(len(f.deleteWhere(func(*fakeGrant) bool { return true }))), nil
}

// sortedGrants is the SQL's order: newest first, then by id. byApp puts the
// admin list's client name first (a client without one last), as the SQL does.
func (f *fake) sortedGrants(match func(*fakeGrant) bool, byApp bool) []*fakeGrant {
	var gs []*fakeGrant
	for _, g := range f.s.grants {
		if match(g) {
			gs = append(gs, g)
		}
	}
	name := func(g *fakeGrant) (string, bool) {
		if n := f.s.clients[g.clientID].Name; n != nil {
			return *n, true
		}
		return "", false
	}
	sort.Slice(gs, func(i, j int) bool {
		if byApp {
			ni, oki := name(gs[i])
			nj, okj := name(gs[j])
			if oki != okj {
				return oki // NULLS LAST
			}
			if ni != nj {
				return ni < nj
			}
		}
		if !gs[i].createdAt.Equal(gs[j].createdAt) {
			return gs[i].createdAt.After(gs[j].createdAt)
		}
		return gs[i].id.String() < gs[j].id.String()
	})
	return gs
}

func (f *fake) ListGrantsForUser(_ context.Context, userID uuid.UUID) ([]GrantRow, error) {
	if err := f.enter("ListGrantsForUser"); err != nil {
		return nil, err
	}
	var out []GrantRow
	for _, g := range f.sortedGrants(func(g *fakeGrant) bool { return g.userID == userID }, false) {
		out = append(out, f.grantRow(g))
	}
	return out, nil
}

func (f *fake) ListGrants(_ context.Context, clientRowID *uuid.UUID, limit, offset int) ([]GrantRow, int, error) {
	if err := f.enter("ListGrants"); err != nil {
		return nil, 0, err
	}
	gs := f.sortedGrants(func(g *fakeGrant) bool { return clientRowID == nil || g.clientID == *clientRowID }, true)
	total := len(gs)
	if offset > len(gs) {
		offset = len(gs)
	}
	gs = gs[offset:]
	if limit < len(gs) {
		gs = gs[:limit]
	}
	var out []GrantRow
	for _, g := range gs {
		u := f.s.users[g.userID]
		r := f.grantRow(g)
		r.Resource = ""
		r.OwnerDisplayName, r.OwnerEmail, r.OwnerRole = u.name, u.email, string(u.role)
		out = append(out, r)
	}
	if len(out) == 0 {
		total = 0 // a page past the end reports no total, as the SQL's window does
	}
	return out, total, nil
}

func (f *fake) cleanup(name string) (int64, error) {
	if err := f.enter(name); err != nil {
		return 0, err
	}
	return 0, nil
}

func (f *fake) CleanupRequests(context.Context) (int64, error) { return f.cleanup("CleanupRequests") }
func (f *fake) CleanupTokens(context.Context) (int64, error)   { return f.cleanup("CleanupTokens") }
func (f *fake) CleanupGrants(context.Context) (int64, error)   { return f.cleanup("CleanupGrants") }
func (f *fake) CleanupClients(context.Context) (int64, error)  { return f.cleanup("CleanupClients") }

var (
	_ Store  = (*fake)(nil)
	_ Atomic = (*fake)(nil)
)

// errFault is the fault tests inject.
var errFault = errors.New("injected fault")
