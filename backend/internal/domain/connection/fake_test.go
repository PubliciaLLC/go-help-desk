package connection

import (
	"context"
	"errors"
	"maps"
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
// Service's decisions; the SQL itself is WP-1a's, against Postgres.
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
	maps.Copy(c.users, s.users)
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

func (f *fake) GetPublicClientByMetadataHash(_ context.Context, hash string) (Client, error) {
	if err := f.enter("GetPublicClientByMetadataHash"); err != nil {
		return Client{}, err
	}
	for _, c := range f.s.clients {
		if c.metadataHash == hash {
			return c.Client, nil
		}
	}
	return Client{}, ErrNotFound
}

func (f *fake) GetPublicClientByClientID(_ context.Context, clientID string) (Client, error) {
	if err := f.enter("GetPublicClientByClientID"); err != nil {
		return Client{}, err
	}
	for _, c := range f.s.clients {
		if c.ClientID == clientID {
			return c.Client, nil
		}
	}
	return Client{}, ErrNotFound
}

func (f *fake) InsertPublicClientUnderCap(_ context.Context, c NewClient, maxUnused int) (bool, error) {
	if err := f.enter("InsertPublicClientUnderCap"); err != nil {
		return false, err
	}
	unused := 0
	for _, x := range f.s.clients {
		if x.metadataHash == c.MetadataHash {
			return false, ErrClientExists
		}
		if x.LastUsedAt == nil {
			unused++
		}
	}
	if unused >= maxUnused {
		return false, nil
	}
	f.s.clients[c.ID] = &fakeClient{metadataHash: c.MetadataHash, Client: Client{
		ID: c.ID, ClientID: c.ClientID, Name: c.Name, RedirectURIs: c.RedirectURIs,
		SoftwareID: c.SoftwareID, SoftwareVersion: c.SoftwareVersion, CreatedAt: f.now,
	}}
	return true, nil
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

func (f *fake) MarkClientRedeemed(_ context.Context, id uuid.UUID) error {
	if err := f.enter("MarkClientRedeemed"); err != nil {
		return err
	}
	if c := f.s.clients[id]; c != nil {
		t := f.now
		c.LastUsedAt = &t
		if c.RedeemedAt == nil {
			c.RedeemedAt = &t
		}
	}
	return nil
}

func (f *fake) InsertAuthorizationRequestUnderCaps(_ context.Context, r NewRequest, maxPerClient, maxTotal int) (bool, error) {
	if err := f.enter("InsertAuthorizationRequestUnderCaps"); err != nil {
		return false, err
	}
	perClient, total := 0, 0
	for _, x := range f.s.requests {
		if f.live(x.expiresAt) {
			total++
			if x.clientID == r.ClientRowID {
				perClient++
			}
		}
	}
	if perClient >= maxPerClient || total >= maxTotal {
		return false, nil
	}
	f.s.requests[r.ID] = &fakeRequest{
		id: r.ID, handleHash: r.HandleHash, bindingHash: r.BindingHash, clientID: r.ClientRowID,
		redirectURI: r.RedirectURI, redirectSent: r.RedirectSent, state: r.State, errorCode: r.ErrorCode,
		challenge: r.CodeChallenge, scopes: r.Scopes, resource: r.Resource, createdAt: f.now, expiresAt: r.ExpiresAt,
	}
	return true, nil
}

func (f *fake) GetConnectRequest(_ context.Context, handleHash, bindingHash string) (Request, error) {
	if err := f.enter("GetConnectRequest"); err != nil {
		return Request{}, err
	}
	for _, r := range f.s.requests {
		if r.handleHash == handleHash && r.bindingHash == bindingHash && r.userID == nil && f.live(r.expiresAt) {
			c := f.s.clients[r.clientID].Client
			out := Request{
				ID: r.id, Client: Client{ID: c.ID, ClientID: c.ClientID, Name: c.Name, RedirectURIs: c.RedirectURIs},
				RedirectURI: r.redirectURI, State: r.state, RedirectSent: r.redirectSent,
				Scopes: r.scopes, ErrorCode: r.errorCode, ExpiresAt: r.expiresAt,
			}
			if r.challenge != nil {
				out.CodeChallenge = *r.challenge
			}
			if r.resource != nil {
				out.Resource = *r.resource
			}
			return out, nil
		}
	}
	return Request{}, ErrNotFound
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

func (f *fake) CountGrantsForUserClient(_ context.Context, userID, clientRowID uuid.UUID) (int64, error) {
	if err := f.enter("CountGrantsForUserClient"); err != nil {
		return 0, err
	}
	var n int64
	for _, g := range f.s.grants {
		if g.userID == userID && g.clientID == clientRowID {
			n++
		}
	}
	return n, nil
}

func (f *fake) LockUserForGrant(_ context.Context, id uuid.UUID) (user.Role, error) {
	if err := f.enter("LockUserForGrant"); err != nil {
		return "", err
	}
	u := f.s.users[id]
	if u == nil || u.deleted != nil || u.disabled || u.service {
		return "", ErrNotFound
	}
	return u.role, nil
}

func (f *fake) deleteWhere(match func(*fakeGrant) bool) []DeletedGrant {
	var out []DeletedGrant
	for id, g := range f.s.grants {
		if match(g) {
			out = append(out, DeletedGrant{ID: g.id, UserID: g.userID, ClientRowID: g.clientID, Scopes: g.scopes})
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

func (f *fake) InsertGrantUnderCap(_ context.Context, g NewGrant, maxGrants int) (bool, error) {
	if err := f.enter("InsertGrantUnderCap"); err != nil {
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
		resource: g.Resource, createdAt: f.now, expiresAt: g.ExpiresAt,
	}
	return true, nil
}

func (f *fake) ApproveAuthorizationRequest(_ context.Context, a Approval) (bool, error) {
	if err := f.enter("ApproveAuthorizationRequest"); err != nil {
		return false, err
	}
	for _, r := range f.s.requests {
		if r.handleHash == a.HandleHash && r.bindingHash == a.BindingHash && r.userID == nil &&
			r.errorCode == nil && f.live(r.expiresAt) {
			uid, gid, ch, ce := a.UserID, a.GrantID, a.CodeHash, a.CodeExpiresAt
			r.userID, r.grantID, r.scopes, r.codeHash, r.codeExpires = &uid, &gid, a.Scopes, &ch, &ce
			return true, nil
		}
	}
	return false, nil
}

func (f *fake) DeleteConnectRequest(_ context.Context, handleHash, bindingHash string) (DeniedRequest, error) {
	if err := f.enter("DeleteConnectRequest"); err != nil {
		return DeniedRequest{}, err
	}
	for id, r := range f.s.requests {
		if r.handleHash == handleHash && r.bindingHash == bindingHash && r.userID == nil && f.live(r.expiresAt) {
			delete(f.s.requests, id)
			return DeniedRequest{RedirectURI: r.redirectURI, State: r.state}, nil
		}
	}
	return DeniedRequest{}, ErrNotFound
}

func (f *fake) SpendAuthorizationCode(_ context.Context, codeHash string) (SpentCode, error) {
	if err := f.enter("SpendAuthorizationCode"); err != nil {
		return SpentCode{}, err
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
		return SpentCode{
			GrantID: g.id, UserID: *r.userID, RedirectURI: r.redirectURI, RedirectSent: r.redirectSent,
			CodeChallenge: *r.challenge, Resource: *r.resource, Scopes: r.scopes,
			PublicClientID: c.ClientID, ClientRowID: c.ID,
		}, nil
	}
	return SpentCode{}, ErrNotFound
}

func (f *fake) ReplayedCodeGrant(_ context.Context, codeHash string) (uuid.UUID, error) {
	if err := f.enter("ReplayedCodeGrant"); err != nil {
		return uuid.Nil, err
	}
	for _, r := range f.s.requests {
		if r.codeHash != nil && *r.codeHash == codeHash && r.codeUsed != nil && r.grantID != nil {
			return *r.grantID, nil
		}
	}
	return uuid.Nil, ErrNotFound
}

func (f *fake) InsertToken(_ context.Context, t NewToken) error {
	if err := f.enter("InsertToken"); err != nil {
		return err
	}
	if f.s.grants[t.GrantID] == nil {
		return ErrGrantGone
	}
	f.s.tokens[t.Hash] = &fakeToken{hash: t.Hash, grantID: t.GrantID, kind: t.Kind, scopes: t.Scopes, expiresAt: t.ExpiresAt}
	return nil
}

func (f *fake) SpendRefreshToken(_ context.Context, tokenHash, publicClientID string) (SpentRefresh, error) {
	if err := f.enter("SpendRefreshToken"); err != nil {
		return SpentRefresh{}, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil || t.kind != KindRefresh || t.usedAt != nil || !f.live(t.expiresAt) {
		return SpentRefresh{}, ErrNotFound
	}
	g := f.s.grants[t.grantID]
	if g == nil || !f.live(g.expiresAt) || f.s.clients[g.clientID].ClientID != publicClientID {
		return SpentRefresh{}, ErrNotFound
	}
	u := f.s.users[g.userID]
	now := f.now
	t.usedAt = &now
	return SpentRefresh{
		GrantID: g.id, UserID: g.userID, Scopes: g.scopes, Resource: g.resource, ExpiresAt: g.expiresAt,
		Disabled: u.disabled, DeletedAt: u.deleted, ServiceAccount: u.service,
	}, nil
}

func (f *fake) SpentRefreshToken(_ context.Context, tokenHash string) (uuid.UUID, time.Time, error) {
	if err := f.enter("SpentRefreshToken"); err != nil {
		return uuid.Nil, time.Time{}, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil || t.kind != KindRefresh || t.usedAt == nil {
		return uuid.Nil, time.Time{}, ErrNotFound
	}
	return t.grantID, *t.usedAt, nil
}

func (f *fake) LookupConnectionToken(_ context.Context, tokenHash string) (TokenInfo, error) {
	if err := f.enter("LookupConnectionToken"); err != nil {
		return TokenInfo{}, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil || t.kind != KindAccess || !f.live(t.expiresAt) {
		return TokenInfo{}, ErrNotFound
	}
	g := f.s.grants[t.grantID]
	if g == nil || !f.live(g.expiresAt) {
		return TokenInfo{}, ErrNotFound
	}
	u := f.s.users[g.userID]
	return TokenInfo{
		GrantID: g.id, Scopes: t.scopes, Resource: g.resource, LastUsedAt: g.lastUsedAt, UserID: u.id,
		Role: u.role, Disabled: u.disabled, DeletedAt: u.deleted, ServiceAccount: u.service,
	}, nil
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

func (f *fake) GrantByTokenAndClient(_ context.Context, tokenHash, publicClientID string) (uuid.UUID, error) {
	if err := f.enter("GrantByTokenAndClient"); err != nil {
		return uuid.Nil, err
	}
	t := f.s.tokens[tokenHash]
	if t == nil {
		return uuid.Nil, ErrNotFound
	}
	g := f.s.grants[t.grantID]
	if g == nil || f.s.clients[g.clientID].ClientID != publicClientID {
		return uuid.Nil, ErrNotFound
	}
	return g.id, nil
}

func (f *fake) grantOut(g *fakeGrant) Grant {
	c := f.s.clients[g.clientID].Client
	return Grant{
		ID: g.id, UserID: g.userID, Scopes: g.scopes, Resource: g.resource, CreatedAt: g.createdAt,
		ExpiresAt: g.expiresAt, LastUsedAt: g.lastUsedAt,
		Client: Client{ID: c.ID, Name: c.Name, RedirectURIs: c.RedirectURIs, SoftwareID: c.SoftwareID, SoftwareVersion: c.SoftwareVersion},
	}
}

func (f *fake) GetGrantWithClient(_ context.Context, id uuid.UUID) (Grant, error) {
	if err := f.enter("GetGrantWithClient"); err != nil {
		return Grant{}, err
	}
	g := f.s.grants[id]
	if g == nil {
		return Grant{}, ErrNotFound
	}
	return f.grantOut(g), nil
}

func (f *fake) DeleteGrant(_ context.Context, id uuid.UUID) (DeletedGrant, error) {
	if err := f.enter("DeleteGrant"); err != nil {
		return DeletedGrant{}, err
	}
	d := f.deleteWhere(func(g *fakeGrant) bool { return g.id == id })
	if len(d) == 0 {
		return DeletedGrant{}, ErrNotFound
	}
	return d[0], nil
}

func (f *fake) DeleteGrantForUser(_ context.Context, id, userID uuid.UUID) (DeletedGrant, error) {
	if err := f.enter("DeleteGrantForUser"); err != nil {
		return DeletedGrant{}, err
	}
	d := f.deleteWhere(func(g *fakeGrant) bool { return g.id == id && g.userID == userID })
	if len(d) == 0 {
		return DeletedGrant{}, ErrNotFound
	}
	return d[0], nil
}

func (f *fake) DeleteGrantsForUser(_ context.Context, userID uuid.UUID) ([]DeletedGrant, error) {
	if err := f.enter("DeleteGrantsForUser"); err != nil {
		return nil, err
	}
	return f.deleteWhere(func(g *fakeGrant) bool { return g.userID == userID }), nil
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

func (f *fake) sortedGrants(match func(*fakeGrant) bool) []*fakeGrant {
	var gs []*fakeGrant
	for _, g := range f.s.grants {
		if match(g) {
			gs = append(gs, g)
		}
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i].createdAt.After(gs[j].createdAt) })
	return gs
}

func (f *fake) ListGrantsForUser(_ context.Context, userID uuid.UUID) ([]Grant, error) {
	if err := f.enter("ListGrantsForUser"); err != nil {
		return nil, err
	}
	var out []Grant
	for _, g := range f.sortedGrants(func(g *fakeGrant) bool { return g.userID == userID }) {
		out = append(out, f.grantOut(g))
	}
	return out, nil
}

func (f *fake) ListGrants(_ context.Context, clientRowID *uuid.UUID, limit, offset int) ([]GrantWithOwner, int, error) {
	if err := f.enter("ListGrants"); err != nil {
		return nil, 0, err
	}
	gs := f.sortedGrants(func(g *fakeGrant) bool { return clientRowID == nil || g.clientID == *clientRowID })
	total := len(gs)
	if offset > len(gs) {
		offset = len(gs)
	}
	gs = gs[offset:]
	if limit < len(gs) {
		gs = gs[:limit]
	}
	var out []GrantWithOwner
	for _, g := range gs {
		u := f.s.users[g.userID]
		out = append(out, GrantWithOwner{Grant: f.grantOut(g), Owner: Owner{ID: u.id, DisplayName: u.name, Email: u.email, Role: u.role}})
	}
	return out, total, nil
}

func (f *fake) cleanup(name string) (int64, error) {
	if err := f.enter(name); err != nil {
		return 0, err
	}
	return 0, nil
}

func (f *fake) CleanupAuthorizationRequests(context.Context) (int64, error) {
	return f.cleanup("CleanupAuthorizationRequests")
}
func (f *fake) CleanupTokens(context.Context) (int64, error) { return f.cleanup("CleanupTokens") }
func (f *fake) CleanupGrants(context.Context) (int64, error) { return f.cleanup("CleanupGrants") }
func (f *fake) CleanupPublicClients(context.Context) (int64, error) {
	return f.cleanup("CleanupPublicClients")
}

var (
	_ Store  = (*fake)(nil)
	_ Atomic = (*fake)(nil)
)

// errFault is the fault tests inject.
var errFault = errors.New("injected fault")
