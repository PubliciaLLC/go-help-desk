package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/sessions"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/userimport"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// failingGroupLookup makes GetByID fail with something other than "no such
// row". The embedded Store is left nil: no other call is made on the path it
// is used for.
type failingGroupLookup struct{ group.Store }

func (failingGroupLookup) GetByID(context.Context, uuid.UUID) (group.Group, error) {
	return group.Group{}, errors.New("injected group lookup failure")
}

// failingUserLookup is the same for user lookups.
type failingUserLookup struct{ user.Store }

func (failingUserLookup) GetByID(context.Context, uuid.UUID) (user.User, error) {
	return user.User{}, errors.New("injected user lookup failure")
}

// WaitBackgroundForTest blocks until the background writes the handlers have
// started so far (a passkey sign-in's last-use record) have finished. A test
// that shares its one connection with the server must call it before using
// that connection again.
func (s *Server) WaitBackgroundForTest() { s.bg.Wait() }

// SAMLRelinkKeyForTest is where a parked SAML relink lives in the browser's
// session, so a test can read it and plant one.
const SAMLRelinkKeyForTest = samlRelinkKey

// PasskeyStartHandlersForTest returns the two passkey handlers that look the
// account up before doing anything else, so a test can drive them with an
// actor the router never produces (a service user, whose session cannot load).
func (s *Server) PasskeyStartHandlersForTest() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"login start":    s.handlePasskeyLoginStart,
		"register start": s.handlePasskeyRegisterStart,
	}
}

// TicketAuditHandlerForTest is the per-ticket audit feed with its route's ticket
// and ticket id planted, so a test can run it as a caller the route's role gate never lets
// through (a reporting user), which is the case the handler's second safeguard
// is for.
func (s *Server) TicketAuditHandlerForTest(id uuid.UUID) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := s.tickets.GetByID(r.Context(), id)
		if err != nil {
			handleError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), ticketIDKey{}, id)
		s.handleListTicketAudit(w, r.WithContext(context.WithValue(ctx, ticketKey{}, t)))
	}
}

// failingUserBatchLookup makes the many-ids lookup fail and leaves every other
// call to the real store, so a handler's other reads still work.
type failingUserBatchLookup struct{ user.Store }

func (failingUserBatchLookup) GetByIDs(context.Context, []uuid.UUID) ([]user.User, error) {
	return nil, errors.New("injected batch user lookup failure")
}

// FailUserBatchLookupForTest makes the one-query lookup of many accounts fail as
// a database outage would, in front of the store the harness built.
func (s *Server) FailUserBatchLookupForTest(real user.Store) {
	s.SetUsersForTest(user.NewService(failingUserBatchLookup{real}, auth.KeyCeiling))
}

// FailUserLookupForTest makes user lookups fail as a database outage would.
func (s *Server) FailUserLookupForTest() {
	s.SetUsersForTest(user.NewService(failingUserLookup{}, auth.KeyCeiling))
}

// FailGroupLookupForTest makes group lookups fail as a database outage would,
// injected for the reason given on FailSAMLSpendForTest.
func (s *Server) FailGroupLookupForTest() {
	s.SetGroupsForTest(group.NewService(failingGroupLookup{}))
}

// failingCategoryLookup makes the single-row category and type reads fail with
// something other than "no such row" and leaves every other call to the real
// store, so a handler that wrongly carried on would be served real lists.
type failingCategoryLookup struct{ category.Store }

func (failingCategoryLookup) GetCategory(context.Context, uuid.UUID) (category.Category, error) {
	return category.Category{}, errors.New("injected category lookup failure")
}

func (failingCategoryLookup) GetType(context.Context, uuid.UUID) (category.Type, error) {
	return category.Type{}, errors.New("injected type lookup failure")
}

// FailCategoryLookupForTest makes category and type reads fail as a database
// outage would, for the public catalogue's check that a parent is active.
func (s *Server) FailCategoryLookupForTest(real category.Store) {
	s.categories = category.NewService(failingCategoryLookup{real})
}

// failingCategoryList makes the list of active categories fail as an outage
// would, which is what a requester's classification check reads.
type failingCategoryList struct{ category.Store }

func (failingCategoryList) ListCategories(context.Context, bool) ([]category.Category, error) {
	return nil, errors.New("injected category list failure: SQLSTATE 57P01")
}

// FailCategoryListForTest makes the category list fail as a database outage
// would, for the follow-up's check that the classification is still open.
func (s *Server) FailCategoryListForTest(real category.Store) {
	s.categories = category.NewService(failingCategoryList{real})
}

// failingReadAfterFirst lets the first read of a type and of an item through and
// fails every later one as an outage would: the follow-up looks at the closed
// ticket's classification once to decide what to carry, and asks again, as the
// requester's creation rule.
type failingReadAfterFirst struct {
	category.Store
	types, items *int
	failTypes    bool
	failItems    bool
}

func (f failingReadAfterFirst) GetType(ctx context.Context, id uuid.UUID) (category.Type, error) {
	*f.types++
	if f.failTypes && *f.types > 1 {
		return category.Type{}, errors.New("injected type read failure: SQLSTATE 57P01")
	}
	return f.Store.GetType(ctx, id)
}

func (f failingReadAfterFirst) GetItem(ctx context.Context, id uuid.UUID) (category.Item, error) {
	*f.items++
	if f.failItems && *f.items > 1 {
		return category.Item{}, errors.New("injected item read failure: SQLSTATE 57P01")
	}
	return f.Store.GetItem(ctx, id)
}

// FailSecondTypeReadForTest and FailSecondItemReadForTest: see failingReadAfterFirst.
func (s *Server) FailSecondTypeReadForTest(real category.Store) {
	s.categories = category.NewService(failingReadAfterFirst{Store: real, types: new(int), items: new(int), failTypes: true})
}

func (s *Server) FailSecondItemReadForTest(real category.Store) {
	s.categories = category.NewService(failingReadAfterFirst{Store: real, types: new(int), items: new(int), failItems: true})
}

// failingSpend makes the SAML hand-over ledger write fail and leaves every
// other session call alone.
type failingSpend struct{ SessionStore }

func (failingSpend) SpendSAMLHandover(context.Context, string) (bool, error) {
	return false, errors.New("injected ledger failure")
}

// SetUsersForTest swaps the user service the handlers call, so a test can put
// a store that fails one write in front of the real one. The authentication
// middleware keeps the lookup it was built with.
func (s *Server) SetUsersForTest(u *user.Service) { s.users, s.ticketLookups.Users = u, u }

// SetPasskeyStoreForTest swaps the credential store the handlers call, so a test
// can put a second factor on the account between a handler's guard and its write.
func (s *Server) SetPasskeyStoreForTest(st webauthn.Store) { s.passkeyStore = st }

// failingDelete makes the session row delete fail, which is the first thing a
// session rewrite does for a session that already has an id, and the rotation
// that a re-mint now does in one step.
type failingDelete struct{ SessionStore }

func (failingDelete) Delete(context.Context, string) (bool, error) {
	return false, errors.New("injected session store failure")
}

func (failingDelete) Rotate(*http.Request, http.ResponseWriter, *sessions.Session) (bool, error) {
	return false, errors.New("injected session store failure")
}

// FailSessionWritesForTest makes a handler's rewrite of the signed-in session
// fail. The authentication middleware keeps the store it was built with, so
// the request still authenticates and only the handler's own write breaks.
func (s *Server) FailSessionWritesForTest() { s.sessions = failingDelete{s.sessions} }

// afterLoad runs fn once, at the handler's first read of the signed-in
// session: after the authentication middleware loaded it (with the store it
// was built with) and before the handler rewrites it.
type afterLoad struct {
	SessionStore
	fn func()
}

func (a *afterLoad) Get(r *http.Request, name string) (*sessions.Session, error) {
	if fn := a.fn; fn != nil {
		a.fn = nil
		fn()
	}
	return a.SessionStore.Get(r, name)
}

// WrapAuthStoreForTest replaces the handlers' auth store with f of it, so a
// test can run something at the moment a key is written.
func (s *Server) WrapAuthStoreForTest(f func(AuthStoreIface) AuthStoreIface) {
	s.authStore = f(s.authStore)
}

// SetReputationClockForTest gives the lookup budget a clock of the test's.
func (s *Server) SetReputationClockForTest(now func() time.Time) { s.repBudget.Now = now }

// AfterSessionLoadForTest runs fn inside the next request that reads the
// signed-in session from its handler: between the authentication
// middleware's load and the handler's rewrite of the session, the gap a
// change to the account can land in while that request is in flight.
func (s *Server) AfterSessionLoadForTest(fn func()) {
	s.sessions = &afterLoad{SessionStore: s.sessions, fn: fn}
}

// FailSAMLSpendForTest makes the single-use ledger write fail. It is injected
// here rather than by breaking the table: a SQL error aborts the harness's one
// shared transaction, so every later query would fail too and a handler that
// wrongly ignored the error would still end in a 500.
func (s *Server) FailSAMLSpendForTest() { s.sessions = failingSpend{s.sessions} }

// FailReopenTargetCheckForTest makes the reopen-target check fail, as a status
// list that cannot be read would. Injected, not provoked: breaking the table
// aborts the harness's shared transaction and the status save before it.
func (s *Server) FailReopenTargetCheckForTest() {
	s.reopenTargetCheck = func(context.Context) (reopenTargetStatus, error) {
		return reopenTargetStatus{}, errors.New("injected status list failure")
	}
}

// RouteForTest is one registered route: its method and full path pattern.
type RouteForTest struct{ Method, Pattern string }

// RoutesForTest lists every route the router serves, so a test can drive them
// all instead of a hand-kept list that a new route would skip.
func (s *Server) RoutesForTest() []RouteForTest {
	var out []RouteForTest
	_ = chi.Walk(s.router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		out = append(out, RouteForTest{Method: method, Pattern: route})
		return nil
	})
	return out
}

// RoundRobinFirst is who the next round-robin create is offered first, for a
// test that takes turns concurrently.
func (s *Server) RoundRobinFirst(uids []uuid.UUID) uuid.UUID {
	return *s.roundRobin(uids)[0].UserID
}

// AuditAPIKeyForTest writes a key audit entry with the context it is given, so
// a test can hand it one that is already cancelled.
func (s *Server) AuditAPIKeyForTest(ctx context.Context, actor uuid.UUID, action string, keyID, ownerID uuid.UUID) {
	s.auditAPIKey(ctx, actor, action, keyID, ownerID, []string{"tickets:read"}, nil)
}

// RequesterForTest is the Requester line the ticket read builds for this
// viewer, before any field filter sees it.
func (s *Server) RequesterForTest(ctx context.Context, a *authmw.Actor, t ticket.Ticket) any {
	if r := s.requesterFor(ctx, a, t); r != nil {
		return r
	}
	return nil
}

// SetSAMLMetadataClientForTest gives the SAML metadata fetch a client that
// trusts the test's TLS server.
func (s *Server) SetSAMLMetadataClientForTest(c *http.Client) { s.samlMetadataClient = c }

// SetAdminServiceForTest swaps the settings service, so a test can make the
// settings reads fail as a database hiccup would.
func (s *Server) SetAdminServiceForTest(a *admin.Service) { s.adminSvc, s.ticketLookups.Admin = a, a }

// ReloadSAMLForTest runs the reload startup and the settings PATCH use.
func (s *Server) ReloadSAMLForTest(ctx context.Context) error {
	return s.reloadSAML(ctx, samlLoadSaved)
}

// SaveAuditMaskForTest is the settings save for the mask setting alone, which the
// handler runs on the request's context, so a test can hand it one that is
// already cancelled: the router would never let such a request reach the
// handler to begin with.
func (s *Server) SaveAuditMaskForTest(ctx context.Context, actor uuid.UUID, raw []byte, before string) error {
	return s.saveSettings(ctx, actor, map[string]json.RawMessage{admin.KeyAuditMaskRequesterNames: raw}, before)
}

// RefuseSuspectedCloneForTest runs the clone refusal on a request whose
// context a test has already cancelled: the refusal sits after the ceremony,
// which needs the live context, so there is no way to hang up at exactly that
// point through the router.
func (s *Server) RefuseSuspectedCloneForTest(w http.ResponseWriter, r *http.Request, userID, passkeyID uuid.UUID) {
	s.refuseSuspectedClone(w, r, userID, passkeyID)
}

// RouterForTest is the router buildRouter made, for a test that walks it.
func (s *Server) RouterForTest() chi.Routes { return s.router }

// MethodNotAllowedForTest runs the router's 405 handler directly, past the
// authentication layers that would answer first on some sub-routers.
func (s *Server) MethodNotAllowedForTest(w http.ResponseWriter, r *http.Request) {
	s.methodNotAllowed(w, r)
}

// RoutePolicyRow is one row of routePolicy for package server_test (the
// H3-H5 parity matrix, which needs the database harness and so cannot live in
// package server). Class is "public", "guest", "session" or "machine"; StepUp
// is "none", "always" or "conditional". OAuthScopes is nil where an OAuth
// client's role is refused and the empty non-nil slice where it needs no scope.
type RoutePolicyRow struct {
	Key         string // "METHOD /api/v1/path"
	Class       string
	KeyScopes   []string
	OAuthScopes []string
	StepUp      string
}

// RoutePolicyForTest returns every row of routePolicy, sorted by Key, with the
// slices copied so a caller cannot edit the table.
func RoutePolicyForTest() []RoutePolicyRow {
	out := make([]RoutePolicyRow, 0, len(routePolicy))
	for key, r := range routePolicy {
		out = append(out, RoutePolicyRow{
			Key: key, Class: r.class.String(), StepUp: r.stepUp.String(),
			KeyScopes: slices.Clone(r.keyScopes), OAuthScopes: slices.Clone(r.oauthScopes),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// ViewerOf is the viewer of an actor, for the tests that need one outside a
// request: the context's own when it carries one built for this account, else a
// fresh build. Production code no longer asks (the MCP tools read the viewer
// ProtectMCP planted; every other caller reads the request's).
func (s *Server) ViewerOf(ctx context.Context, a *authmw.Actor) (viewer.Viewer, error) {
	if a == nil {
		return s.buildViewer(ctx, nil)
	}
	if v, ok := authmw.ViewerFrom(ctx); ok && v.UserID == a.UserID &&
		v.Kind == viewer.KindOfRole(a.Role, a.MFAPassed && !a.MustChangePassword) {
		return v, nil
	}
	return s.buildViewer(ctx, a)
}

// CanViewTicket and TicketVisibility are the two questions a viewer answers about
// tickets, asked of an actor's viewer, so a test can hold them to each other.
func (s *Server) CanViewTicket(ctx context.Context, a *authmw.Actor, t ticket.Ticket) (bool, error) {
	v, err := s.ViewerOf(ctx, a)
	if err != nil {
		return false, err
	}
	return ticket.CanView(t, v), nil
}

func (s *Server) TicketVisibility(ctx context.Context, a *authmw.Actor) (ticket.Visibility, error) {
	v, err := s.ViewerOf(ctx, a)
	if err != nil {
		return ticket.VisibilityReporter, err
	}
	return ticket.TicketVisibility(v), nil
}

// SSOProvidersForTest is the provider loaded for each protocol.
func (s *Server) SSOProvidersForTest() user.SSOProviders { return s.ssoProvidersNow() }

// OIDCReachableForTest reports whether any OIDC provider is loaded, whatever it
// was built from (GET /admin/oidc's "live" is stricter).
func (s *Server) OIDCReachableForTest() bool { return s.oidcReachableNow() }

// SetOIDCHTTPClientForTest gives every OIDC fetch a client that trusts the
// test's TLS server.
func (s *Server) SetOIDCHTTPClientForTest(c *http.Client) { s.oidcHTTPClient = c }

// HoldListTurns takes every ticket list turn id has, as a browser and as a
// machine, and leaves no queue, so the next list is refused at once.
func (s *Server) HoldListTurns(id uuid.UUID) {
	s.listTurns = newTurns(listsPerAccount, 0, time.Millisecond)
	s.machineListTurns = newTurns(machineListsPerAccount, 0, time.Millisecond)
	for _, t := range []*turns{s.listTurns, s.machineListTurns} {
		for range t.max {
			// An empty set of turns cannot refuse or wait.
			_, _ = t.take(context.Background(), id)
		}
	}
}

// SetDiskSpaceForTest replaces what the upload path reads as free disk space.
func (s *Server) SetDiskSpaceForTest(f func(dir string) (free, total uint64)) { s.diskSpace = f }

// SetImportClockForTest gives the CSV import's time budget a clock of the
// test's.
func (s *Server) SetImportClockForTest(now func() time.Time) {
	d := s.importDeps()
	d.Now = now
	s.imports = userimport.NewService(d)
}

// HoldImportTurnForTest takes the one turn a generate chunk needs, and makes a
// caller that waits for it give up after wait.
func (s *Server) HoldImportTurnForTest(wait time.Duration) (release func(), err error) {
	s.importHashTurns = newTurns(1, importHashWaiting, wait)
	return s.importHashTurns.take(context.Background(), uuid.Nil)
}
