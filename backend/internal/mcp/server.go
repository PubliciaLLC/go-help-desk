// Package mcp exposes help desk operations as an MCP (Model Context Protocol)
// server for AI tool integration, on top of the existing service layer.
//
// It serves two transports from one handler: Streamable HTTP at /mcp and
// HTTP+SSE at /mcp/sse and /mcp/message.
//
// This package does NOT authenticate anything itself. The handler it returns
// must be wrapped by Server.ProtectMCP in internal/server, which applies the
// same middleware chain as /api/. Mounting Handler() bare leaves every tool
// reachable with no credentials.
//
// ProtectMCP authenticates but does not authorise: every signed-in role reaches
// these tools, including RoleUser. Authorisation is each tool's own job — write
// tools gate on requireStaff, and reads go through the Authorizer supplied by
// the server, which is the same rule the REST API applies rather than a second
// copy of it. A nil Authorizer denies rather than permits.
//
// Every tool takes the acting identity from the authenticated request, never
// from its arguments. An earlier version accepted actor_user_id and
// author_user_id as tool parameters and hardcoded RoleStaff, so a caller
// declared who they were and the server believed it.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"sync"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/version"
)

// actorCtxKey carries the authenticated actor into tool handlers.
type actorCtxKey struct{}

// ErrNoActor is returned to a tool caller whose request carried no
// authenticated identity. Reaching it means ProtectMCP was not applied, since
// the chain rejects such requests before they get here — so it is a
// defence-in-depth check, not an expected path.
const noActorMessage = "unauthenticated: this server must be mounted behind ProtectMCP"

// actorFrom returns the authenticated actor for a tool call.
func actorFrom(ctx context.Context) *authmw.Actor {
	a, _ := ctx.Value(actorCtxKey{}).(*authmw.Actor)
	return a
}

// staffOnlyMessage is returned to a reporting user attempting a write.
const staffOnlyMessage = "this tool requires a staff or administrator account"

// requireStaff gates the tools that change something. Reporting users may read
// through MCP — their own tickets, subject to the same visibility rule the REST
// API applies — but creating, replying, assigning and moving a ticket through
// its lifecycle stay with staff.
// scoped wraps a tool handler in a scope check.
//
// ProtectMCP authenticates and checks the role; until 1.2.0 nothing on this
// surface read scopes at all, so a credential carrying none — or carrying only
// users:read — could read every ticket and create, reply, assign and re-status
// through MCP while the same credential got 403 on the REST equivalents.
// DESIGN.md said "MCP … same auth applies"; it did not.
//
// Applied at registration rather than inside each handler, for the reason the
// REST routes use group middleware: a tool added later cannot forget it.
//
// Every MCP message is a POST, so the action cannot be derived from the method
// the way RequireResource does it; each tool declares what it needs.
func scoped(required auth.Scope, h toolHandler) toolHandler {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		a := actorFrom(ctx)
		if a == nil {
			return errResult(noActorMessage)
		}
		// Sessions are not scoped: a session is the person, and scopes exist to
		// give a machine credential less than its owner.
		if a.Machine && !auth.Allows(a.Scopes, required) {
			return errResult("this credential does not carry the " + required.String() + " scope")
		}
		return h(ctx, req)
	}
}

type toolHandler = func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)

// The MCP surface is a ticket surface. list_categories and list_statuses are
// reference data for composing a ticket and are available to every role, unlike
// the administrative category and status endpoints, so they sit under
// tickets:read rather than categories:read and settings:read.
var (
	mcpRead  = auth.Scope{Resource: auth.ResourceTickets, Action: auth.ActionRead}
	mcpWrite = auth.Scope{Resource: auth.ResourceTickets, Action: auth.ActionWrite}
)

func requireStaff(a *authmw.Actor) bool {
	return a != nil && (a.Role == user.RoleAdmin || a.Role == user.RoleStaff)
}

// assignArgumentProblem reports what is wrong with an assign_ticket argument
// set, or false when there is nothing wrong.
//
// Split out so the rules can be tested without a transport and a database:
// the failure they prevent is a ticket quietly leaving somebody's queue, and
// that is decided entirely here.
func assignArgumentProblem(args map[string]any) (string, bool) {
	id := func(name string) (string, string) {
		v, present := args[name]
		if !present {
			return "", ""
		}
		str, isString := v.(string)
		if !isString || str == "" {
			return "", name + " must be an id; to take the ticket off whoever has it, " +
				"pass clear_assignee: true"
		}
		return str, ""
	}

	userArg, problem := id("assignee_user_id")
	if problem != "" {
		return problem, true
	}
	groupArg, problem := id("assignee_group_id")
	if problem != "" {
		return problem, true
	}

	clear, _ := args["clear_assignee"].(bool)
	switch {
	case clear && (userArg != "" || groupArg != ""):
		return "clear_assignee cannot be combined with an assignee id", true
	case !clear && userArg == "" && groupArg == "":
		return "give assignee_user_id or assignee_group_id, or clear_assignee: true to " +
			"take the ticket off whoever has it", true
	}
	return "", false
}

// hasUserIdentity reports whether this caller is somebody, rather than merely
// something.
//
// Every write tool records who acted — a ticket's reporter, a reply's author,
// an audit entry, a status-history row — and all of those are foreign keys to
// users, so an actor with a nil id reached the insert and came back as a
// constraint violation: the caller was told "create ticket failed" and the
// operator's log filled with table and column names. create_ticket also took a
// tracking number from the sequence first, so every attempt left a hole in the
// numbering.
//
// An OAuth client used to be that actor. Since #420 it acts as its service
// user and carries that user's id, so this passes for it; it stays as the
// refusal for any credential that still arrives without one.
//
// The REST API refuses the same thing plainly. This is that rule on the other
// surface, which is the point of there being one rule — the transport does not
// decide what a caller may do.
func hasUserIdentity(a *authmw.Actor) bool {
	return a != nil && a.UserID != uuid.Nil
}

// noUserIdentityMessage is what a machine credential is told instead.
const noUserIdentityMessage = "this credential has no user identity, so it cannot be recorded as having acted on a ticket"

// visible reports whether the caller may see this ticket, and is the check
// every read path funnels through.
func (s *Server) visible(ctx context.Context, t ticket.Ticket) bool {
	ok, err := s.authz.CanViewTicket(ctx, actorFrom(ctx), t)
	return err == nil && ok
}

// linkEndVisible is the question ticket.LinksFor asks about the other end of a
// link: may this caller open it. The ticket itself is always yes (the caller
// already holds it); an end that is not there is no. A fault, reading the end or
// deciding, is returned and never read as "no": an outage must not look like a
// ticket with fewer links, which is how REST answers it too.
func linkEndVisible(self uuid.UUID, load func(uuid.UUID) (ticket.Ticket, error), canView func(ticket.Ticket) (bool, error)) func(uuid.UUID) (bool, error) {
	return func(id uuid.UUID) (bool, error) {
		if id == self {
			return true, nil
		}
		other, err := load(id)
		if errors.Is(err, ticket.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return canView(other)
	}
}

// notFoundFor produces the refusal used when the caller may not see a ticket.
//
// It reproduces the store's own not-found text (ticketstore.wrapNotFound)
// character for character, so "this ticket does not exist" and "you may not see
// this ticket" are indistinguishable to the caller. Distinguishing them turns
// get_ticket into an oracle for which tracking numbers are real.
//
// The duplicated format string is the price of internal/mcp not importing a
// database package. TestNotFoundFor_MatchesStoreWording pins the two together.
func notFoundFor(id string) string {
	return fmt.Sprintf("not found: ticket %s", id)
}

// ticketLookupErr answers a failed ticket lookup. A ticket that does not exist
// gets the same refusal as one the caller may not see (notFoundFor); anything
// else is an infrastructure failure and goes through storeErr. Without this a
// real miss said "get ticket failed" while a hidden ticket said "not found:
// ticket <id>", so the two were told apart. See #174.
//
// ident is the identifier as notFoundFor echoes it, and must be the same value
// the hidden path uses.
func ticketLookupErr(ctx context.Context, op, ident string, err error) (*mcpgo.CallToolResult, error) {
	if errors.Is(err, ticket.ErrNotFound) {
		return errResult(notFoundFor(ident))
	}
	return storeErr(ctx, op, err)
}

// Server wraps the MCP server and wires up help desk tools.
type Server struct {
	mcp     *mcpserver.MCPServer
	tickets *ticket.Service

	// prefix returns the instance's tracking-number prefix. A function rather
	// than the admin service itself: this package needs one string, and taking
	// the whole service to get it would couple an integration surface to
	// settings management.
	prefix func(context.Context) string

	// authz decides what the caller may see. Supplied by the server rather
	// than reimplemented here — two surfaces deciding ticket visibility
	// independently is what produced GHSA-2x4f-j4jv-m2cm.
	authz Authorizer

	// categories serves the Category/Type/Item catalogue. create_ticket needs a
	// category UUID and accepts a type and item; without a way to list them an
	// assistant has no way to discover any of the three. Statuses come from the
	// ticket service this server already holds.
	categories CategoryLister

	// onBehalf resolves reporter_email. An explicit constructor argument, not
	// something sniffed from the Authorizer; nil means reporter_email is
	// refused rather than guessed at.
	onBehalf OnBehalfResolver

	// router decides who a new ticket is routed to, so create_ticket and
	// create_follow_up route as every other door does. Nil routes nothing.
	// A required argument of New, so forgetting it is a compile error; nil
	// (unit tests only) routes nothing.
	router Router

	// reopenWindowDays is the configured reopen window, read per call like the
	// REST reply handler does. A function for the same reason as prefix.
	reopenWindowDays func(context.Context) int

	// customFields serves create_ticket's custom_fields, get_ticket's values and
	// list_ticket_fields. Set with WithCustomFields; nil (unit tests only) makes
	// create_ticket refuse custom_fields rather than skip the required check
	// quietly.
	customFields CustomFields

	// slaEnabled reads the SLA tracking setting for list_tickets' sla filter and
	// sort. Set with WithSLAEnabled; nil reads as off.
	slaEnabled func(context.Context) (bool, error)
}

// CustomFields is the slice of the custom field service MCP needs: the same
// rules REST applies when a ticket is created, from the same code.
//
// Every method takes the caller's viewer, which decides what it is shown and
// what it may file (1.3.0, H3): the rules are customfield.Service's, here and on
// REST.
type CustomFields interface {
	FormFieldsFor(ctx context.Context, v viewer.Viewer, categoryID uuid.UUID, typeID, itemID *uuid.UUID, archived bool) ([]customfield.FormField, error)
	CheckCreation(ctx context.Context, v viewer.Viewer, categoryID uuid.UUID, typeID, itemID *uuid.UUID, raw map[string]string) (hasRequired bool, err error)
	SetCreationValues(ctx context.Context, v viewer.Viewer, ticketID, categoryID uuid.UUID, typeID, itemID *uuid.UUID, raw map[string]string) ([]customfield.Warning, error)
	ValuesFor(ctx context.Context, v viewer.Viewer, t customfield.Facts) ([]customfield.ValueView, error)
}

// WithCustomFields supplies the custom field service. A method rather than a
// constructor argument for the reason WithReopenWindowDays is one: most callers
// of New are tests that never reach it, and New's signature has already changed
// for other work.
func (s *Server) WithCustomFields(f CustomFields) *Server {
	s.customFields = f
	return s
}

// defaultReopenWindowDays is what the setting reads as when nothing is stored
// (admin.Service.ReopenWindowDays). Only a Server built without WithReopenWindowDays
// uses it, which is a test.
const defaultReopenWindowDays = 7

// WithReopenWindowDays supplies the reopen window setting. A method rather than
// a constructor argument because most callers of New are tests that never reach
// a code path that reads it.
func (s *Server) WithReopenWindowDays(f func(context.Context) int) *Server {
	s.reopenWindowDays = f
	return s
}

// OnBehalfResolver is the REST handler's rule for filing a ticket for someone
// else, exposed so create_ticket applies the same one (#290): the address
// resolves to an account if one exists, otherwise to a guest ticket, under the
// same hourly budget, which is never refunded. It sets the reporter, guest
// fields and FiledBy on in. A refusal carries its message in Refusal(); any
// other error is ours.
type OnBehalfResolver interface {
	ResolveOnBehalf(ctx context.Context, actorID uuid.UUID, in *ticket.CreateInput,
		id *uuid.UUID, email *string, guestName, guestPhone string) error
}

// Router is the server's routing rule (the CTI group, else the auto-assign
// group, else the round-robin users), exposed so a ticket created over MCP is
// routed by the same rule as one created over REST. It only names candidates;
// ticket.Service assigns the first acceptable one inside the create.
type Router interface {
	Routing(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) []ticket.Assignment
}

// CategoryLister is the slice of the category service MCP needs. Narrow on
// purpose: this package reads the catalogue and never edits it.
type CategoryLister interface {
	ListCategories(ctx context.Context, activeOnly bool) ([]category.Category, error)
	ListTypes(ctx context.Context, categoryID uuid.UUID, activeOnly bool) ([]category.Type, error)
	ListItems(ctx context.Context, typeID uuid.UUID, activeOnly bool) ([]category.Item, error)
}

// New creates a Server and registers all MCP tools.
// Authorizer answers both visibility questions this package asks: whether one
// ticket may be shown, and which tickets a listing may return. One interface
// because the two answers must agree.
type Authorizer interface {
	CanViewTicket(ctx context.Context, a *authmw.Actor, t ticket.Ticket) (bool, error)
	TicketVisibility(ctx context.Context, a *authmw.Actor) (ticket.Visibility, error)
	// AvailableQueueAllowed is whether the actor may open the Available queue
	// (scope=unassigned): the one answer REST and /me give (#676).
	AvailableQueueAllowed(ctx context.Context, a *authmw.Actor) bool
	// VisibleLevels is which levels of the Category > Type > Item tree the actor
	// may see (#711): catalogue.VisibleLevels for the actor's role, the same
	// answer REST gives the same person. Every tool that returns or accepts a
	// type or an item asks it and decides nothing itself.
	VisibleLevels(ctx context.Context, a *authmw.Actor) catalogue.Levels
	// ViewerOf is the viewer of the actor: the request's own when the context
	// carries one built for this account, else a fresh build. It is the one way a
	// tool in this package gets a viewer, so the packages that move tools onto the
	// viewer (B, C, E) compile against one hook, and a package test's fake builds
	// the literal it needs. Removed with the rest of the interface (F1).
	ViewerOf(ctx context.Context, a *authmw.Actor) (viewer.Viewer, error)
}

// deniedAuthorizer is the fallback when no Authorizer is supplied. Closed, not
// open: a missing authorizer must not mean "everything is visible" — that is
// the defect this package already shipped once.
type deniedAuthorizer struct{}

func (deniedAuthorizer) CanViewTicket(context.Context, *authmw.Actor, ticket.Ticket) (bool, error) {
	return false, nil
}

func (deniedAuthorizer) TicketVisibility(context.Context, *authmw.Actor) (ticket.Visibility, error) {
	return ticket.VisibilityReporter, nil
}

func (deniedAuthorizer) AvailableQueueAllowed(context.Context, *authmw.Actor) bool {
	return false
}

// Closed, like the rest: nobody.
func (deniedAuthorizer) ViewerOf(context.Context, *authmw.Actor) (v viewer.Viewer, err error) {
	return // the zero Viewer is Anonymous; named so no literal is written here (the static scan)
}

// Closed, like the rest: nothing below the category.
func (deniedAuthorizer) VisibleLevels(context.Context, *authmw.Actor) catalogue.Levels {
	return catalogue.Levels{}
}

func New(
	tickets *ticket.Service,
	prefix func(context.Context) string,
	authz Authorizer,
	categories CategoryLister,
	onBehalf OnBehalfResolver,
	router Router,
) *Server {
	if prefix == nil {
		// Tests and any caller that does not care still mint well-formed
		// numbers rather than an empty prefix.
		prefix = func(context.Context) string { return ticket.DefaultTrackingPrefix }
	}
	if authz == nil {
		authz = deniedAuthorizer{}
	}
	s := &Server{
		mcp:        mcpserver.NewMCPServer("go-help-desk", version.Version),
		tickets:    tickets,
		prefix:     prefix,
		authz:      authz,
		categories: categories,
		onBehalf:   onBehalf,
		router:     router,
	}
	s.registerTools()
	return s
}

// requestActor copies the actor ProtectMCP authenticated, and the viewer it
// built, onto the context the tools read them from. Both transports run it for every POST, so each tool call
// sees the actor of the request that made it.
func requestActor(ctx context.Context, r *http.Request) context.Context {
	if a := authmw.GetActor(r); a != nil {
		ctx = context.WithValue(ctx, actorCtxKey{}, a)
	}
	// The viewer ProtectMCP built, arriving through this surface: the same
	// person with the same credential and scopes, and the door set to mcp.
	if v, ok := authmw.ViewerFrom(r.Context()); ok {
		v.Via = viewer.ViaMCP
		ctx = authmw.WithViewer(ctx, v)
	}
	// The audit provenance ProtectMCP stamped: the same credential, and the door
	// is MCP. A session keeps no credential.
	if p, ok := audit.ProvenanceFrom(r.Context()); ok {
		p.Via = audit.ViaMCP
		ctx = audit.WithProvenance(ctx, p)
	}
	return ctx
}

// noSessions is mcp-go's stateless session manager (no id issued, any id
// accepted and ignored) that also refuses to terminate a session, so DELETE
// /mcp answers 405. There is nothing to terminate, and terminating is not a
// no-op: mcp-go unregisters the given id from the MCP server both transports
// share, so any signed-in caller could unregister an SSE stream that is not
// theirs (the stream stays open but stops receiving server notifications).
type noSessions struct {
	mcpserver.StatelessSessionIdManager
}

func (*noSessions) Terminate(string) (isNotAllowed bool, err error) { return true, nil }

// Handler returns the MCP HTTP handler: Streamable HTTP at /mcp (and /mcp/,
// the URL the 1.2 documentation gave), HTTP+SSE at /mcp/sse and /mcp/message.
//
// Must be wrapped by Server.ProtectMCP; see the package comment.
//
// Every POST body is capped at MaxRequestBody (413 over it), and an SSE stream
// belongs to the actor and credential that opened it: a /mcp/message POST for
// its sessionId from anyone else is refused with 403 before the body is read.
//
// The context func runs on every POST of both transports, not only when a
// stream opens, so each tool call sees the actor of the request that made it
// rather than the actor that happened to open the stream or initialize.
//
// Streamable HTTP is stateless with its GET stream disabled. Every POST is one
// complete JSON-RPC exchange answered with application/json, no Mcp-Session-Id
// is issued, and GET and DELETE answer 405 (see noSessions). Nothing here
// needs a session: the tools are request/response and the server sends
// nothing unprompted. mcp-go's session-issuing mode keeps every initialized
// session in memory until the client deletes it, so a caller looping on
// initialize would grow the heap without bound; and in its stateless mode an
// enabled GET stream shares one session between every caller. Do not add WithSessionIdleTTL or
// WithHeartbeatInterval either: the first starts a goroutine nothing stops,
// the second applies to the GET stream that is off.
func (s *Server) Handler() http.Handler {
	sessionIDs := &sseSessionIDs{owners: map[string]sessionOwner{}}
	sse := mcpserver.NewSSEServer(s.mcp,
		mcpserver.WithStaticBasePath("/mcp"),
		mcpserver.WithSSEContextFunc(requestActor),
		mcpserver.WithSessionIDGenerator(sessionIDs.generate),
	)
	streamable := mcpserver.NewStreamableHTTPServer(s.mcp,
		mcpserver.WithSessionIdManager(&noSessions{}),
		mcpserver.WithDisableStreaming(true),
		mcpserver.WithHTTPContextFunc(requestActor),
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mcp", "/mcp/":
			if !limitBody(w, r) {
				return
			}
			streamable.ServeHTTP(w, r)
		case "/mcp/message":
			if r.Method == http.MethodPost {
				if !sessionIDs.ownedBy(r) {
					writeSessionRefused(w)
					return
				}
				if !limitBody(w, r) {
					return
				}
			}
			sse.ServeHTTP(w, r)
		case "/mcp/sse":
			// Blocks for the life of the stream; the id is forgotten when it ends.
			sessionIDs.serveStream(w, r, sse)
		default:
			sse.ServeHTTP(w, r)
		}
	})
}

// MaxRequestBody caps an MCP request body on both transports (#481). 1 MiB is
// the REST API's cap (server.maxJSONBody) and is far above the largest
// legitimate MCP request: a request is one JSON-RPC call, and the biggest
// arguments any tool takes are a ticket description or reply body. No MCP
// tool takes a file upload. Without a cap the body was read whole: a 100 MB POST
// allocated 340 to 712 MB.
const MaxRequestBody = 1 << 20

// limitBody reads at most MaxRequestBody+1 bytes of the request body and puts
// them back, or answers 413 and returns false. Doing it here rather than with
// http.MaxBytesReader means an oversize body is refused with the server's JSON
// error envelope on both transports: mcp-go turns a failed read into its own
// 400 "parse error", which would hide the cause.
func limitBody(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength > MaxRequestBody {
		writeTooLarge(w)
		return false
	}
	// Sized from the declared length so a normal request is one allocation
	// rather than io.ReadAll's repeated growth (the +512 is ReadFrom's own
	// minimum free space).
	var buf bytes.Buffer
	if r.ContentLength > 0 {
		buf.Grow(int(r.ContentLength) + 512)
	}
	_, err := buf.ReadFrom(io.LimitReader(r.Body, MaxRequestBody+1))
	body := buf.Bytes()
	if err != nil {
		// A client that hung up mid-body is unlikely to read this, but the
		// answer is still the envelope: nothing under /mcp is plain text.
		apierr.Write(w, http.StatusBadRequest, "bad_request", "the request body could not be read")
		return false
	}
	if len(body) > MaxRequestBody {
		writeTooLarge(w)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return true
}

func writeTooLarge(w http.ResponseWriter) {
	// The body is not drained; closing the connection is how the client learns
	// to stop sending it.
	w.Header().Set("Connection", "close")
	apierr.Write(w, http.StatusRequestEntityTooLarge, "request_too_large",
		"MCP request body exceeds the 1 MiB limit")
}

// writeSessionRefused is the one answer for an unknown, closed, missing or
// someone else's sessionId, so it cannot be used to learn which ids exist.
func writeSessionRefused(w http.ResponseWriter) {
	apierr.Write(w, http.StatusForbidden, "forbidden", "session not available to this caller")
}

// sessionOwner is who opened an SSE stream: the account and the credential it
// came in on. Comparable, so it can be checked with ==.
type sessionOwner struct {
	userID   uuid.UUID
	apiKeyID uuid.UUID
	clientID string
	machine  bool
}

// ownerOf is the zero sessionOwner for a nil actor, which no real actor equals
// (every real one has a user id).
func ownerOf(a *authmw.Actor) sessionOwner {
	if a == nil {
		return sessionOwner{}
	}
	return sessionOwner{userID: a.UserID, apiKeyID: a.APIKeyID, clientID: a.ClientID, machine: a.Machine}
}

// sseSessionIDs records who opened each SSE stream (#495). mcp-go keys a
// message POST by sessionId alone and authenticates nothing about it, so
// without this any signed-in caller who learns an id can drive another
// person's stream.
type sseSessionIDs struct {
	mu     sync.Mutex
	owners map[string]sessionOwner
}

type pendingSession struct{ id string }
type pendingSessionKey struct{}

// generate is mcp-go's session id hook; it runs on the stream's own GET, so
// the request still carries the actor ProtectMCP authenticated. Without one
// (Handler mounted bare, which ProtectMCP exists to prevent) the stream opens
// as before but is owned by nobody, so no message can ever be posted to it.
func (ids *sseSessionIDs) generate(ctx context.Context, r *http.Request) (string, error) {
	id := uuid.NewString()
	ids.mu.Lock()
	ids.owners[id] = ownerOf(authmw.GetActor(r))
	ids.mu.Unlock()
	if p, ok := ctx.Value(pendingSessionKey{}).(*pendingSession); ok {
		p.id = id
	}
	return id, nil
}

func (ids *sseSessionIDs) serveStream(w http.ResponseWriter, r *http.Request, sse *mcpserver.SSEServer) {
	p := &pendingSession{}
	defer func() {
		if p.id != "" {
			ids.mu.Lock()
			delete(ids.owners, p.id)
			ids.mu.Unlock()
		}
	}()
	sse.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), pendingSessionKey{}, p)))
}

// ownedBy reports whether the request's actor is the one who opened the
// stream named by its sessionId. An unknown, missing or closed id is false.
func (ids *sseSessionIDs) ownedBy(r *http.Request) bool {
	a := authmw.GetActor(r)
	if a == nil {
		return false
	}
	ids.mu.Lock()
	owner, ok := ids.owners[r.URL.Query().Get("sessionId")]
	ids.mu.Unlock()
	return ok && owner == ownerOf(a)
}

// maxListLimit bounds list_tickets. The documented ceiling is 100; requests
// above it are clamped rather than rejected so a caller asking for more still
// gets a full page, and offset still walks the whole result set.
const maxListLimit = 100

func (s *Server) registerTools() {
	s.mcp.AddTool(mcpgo.NewTool(
		"get_ticket",
		mcpgo.WithDescription("Get a ticket by its UUID or tracking number (e.g. GHD-2026-000001), including its replies and linked tickets"),
		mcpgo.WithString("id", mcpgo.Required(), mcpgo.Description("Ticket UUID or tracking number")),
		mcpgo.WithBoolean("include_replies", mcpgo.Description("Include the reply thread and linked tickets (default true)")),
	), scoped(mcpRead, s.handleGetTicket))

	s.mcp.AddTool(mcpgo.NewTool(
		"list_attachments",
		mcpgo.WithDescription("List the files attached to a ticket: name, type, size, hash, and the scan result. "+
			"quarantined is true when the scanner identified the file as malicious (virus_name says what it found); "+
			"mismatch is true when the content contradicts the file's name, and null when the file was never inspected. "+
			"Metadata only: file contents are download-only in the web interface, and no reputation lookup is made."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID or tracking number")),
	), scoped(mcpRead, s.handleListAttachments))

	s.mcp.AddTool(mcpgo.NewTool(
		"create_ticket",
		mcpgo.WithDescription("Open a new help desk ticket"),
		mcpgo.WithString("subject", mcpgo.Required(), mcpgo.Description("Short summary")),
		mcpgo.WithString("description", mcpgo.Description("Full description. Rendered as Markdown (CommonMark plus GitHub tables, strikethrough and autolinks; no images, no raw HTML). Escape characters you mean literally (\\*, \\#, \\_). Pass format: \"plain\" to store plain text instead.")),
		mcpgo.WithString("format", mcpgo.Description("How description is shown: markdown (default) or plain"), mcpgo.Enum("plain", "markdown")),
		// Category is required; Type and Item are the optional lower tiers of
		// the CTI hierarchy. list_categories returns all three.
		mcpgo.WithString("category_id", mcpgo.Required(), mcpgo.Description("Category UUID")),
		mcpgo.WithString("type_id", mcpgo.Description("Type UUID (optional; must belong to the category)")),
		mcpgo.WithString("item_id", mcpgo.Description("Item UUID (optional; must belong to the type)")),
		mcpgo.WithString("priority", mcpgo.Description("critical|high|medium|low (default: medium)")),
		// reporter_user_id is the SUBJECT of the ticket, not the caller —
		// staff legitimately open tickets on someone's behalf (the caller is
		// then the actor, #444). It defaults to the caller when omitted.
		mcpgo.WithString("reporter_user_id", mcpgo.Description("Reporter user UUID (defaults to the authenticated caller). Not with reporter_email.")),
		// reporter_email is how a key files for someone it cannot look up
		// (#290): there is no user lookup for machine credentials. The server
		// resolves it, the same way REST's reporter_email does.
		mcpgo.WithString("reporter_email", mcpgo.Description("Email address of the person the ticket is for. Files for their account if one exists, otherwise as a guest ticket (guest submission must be on, and the guest is emailed a link). guest_name is always required with reporter_email, whether or not the address has an account. Each attempt that passes validation uses one of 40 an hour per staff member. Not with reporter_user_id.")),
		mcpgo.WithString("guest_name", mcpgo.Description("With reporter_email: the name. Required, whether or not the address has an account (ignored for an account).")),
		mcpgo.WithString("guest_phone", mcpgo.Description("With reporter_email and no account behind it: the guest's phone (optional).")),
		mcpgo.WithObject("custom_fields", mcpgo.Description("Custom field values: an object of field id to a string value, the ids and the options from list_ticket_fields. A field the category requires must have a value, or the ticket is refused and nothing is created. For any other field, a value that is not accepted is dropped and listed under warnings in the result.")),
	), scoped(mcpWrite, s.handleCreateTicket))

	s.mcp.AddTool(mcpgo.NewTool(
		"add_reply",
		mcpgo.WithDescription("Add a reply to a ticket. A public reply emails the requester; an internal note does not."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID")),
		mcpgo.WithString("body", mcpgo.Required(), mcpgo.Description("Reply body. Rendered as Markdown (CommonMark plus GitHub tables, strikethrough and autolinks; no images, no raw HTML). Escape characters you mean literally (\\*, \\#, \\_). Pass format: \"plain\" to store plain text instead.")),
		mcpgo.WithString("format", mcpgo.Description("How body is shown: markdown (default) or plain"), mcpgo.Enum("plain", "markdown")),
		mcpgo.WithBoolean("internal", mcpgo.Description("Internal note, not visible to the reporter (default false)")),
		// No author parameter: the author is the authenticated caller.
	), scoped(mcpWrite, s.handleAddReply))

	s.mcp.AddTool(mcpgo.NewTool(
		"list_tickets",
		mcpgo.WithDescription("List tickets the caller may see, with optional filters. Filters combine with AND and can only narrow what the caller may already see; "+
			"the values of one list-valued filter are ORed. scope picks a queue (default visible, every ticket the caller may see) and held_by who holds the ticket. An argument of the wrong type, an unknown value, or an unknown sort or order is refused, not ignored. "+
			"A requester may use only the filters marked as open to them, and is refused the others. "+
			"Without sort, a search with q is ranked by relevance and everything else is newest first."),
		mcpgo.WithString("assignee_user_id", mcpgo.Description("Only tickets assigned to this user UUID (staff and administrators)")),
		mcpgo.WithString("assignee_group_id", mcpgo.Description("Only tickets assigned to this group UUID (staff and administrators)")),
		mcpgo.WithString("status_id", mcpgo.Description("Only tickets in this status UUID (see list_statuses). Kept for existing callers; status_ids takes several")),
		mcpgo.WithArray("status_ids", mcpgo.WithStringItems(), mcpgo.MaxItems(ticket.MaxRepeated), mcpgo.Description("Only tickets in any of these status UUIDs, at most 20 (see list_statuses). May be combined with status_id")),
		mcpgo.WithBoolean("include_closed", mcpgo.Description("false leaves out the Closed status. Ignored when a status is named (default true)")),
		mcpgo.WithBoolean("awaiting_reply", mcpgo.Description("true: only tickets that are not Resolved or Closed and whose newest public message is from the requester's side (the requester, a guest, or a follower who is a requester), so they are waiting for the help desk. Internal notes are not counted. false is the same as leaving it out. Staff and administrators only: a requester sending true is refused")),
		mcpgo.WithAny("priority", mcpgo.Description("Only tickets at this priority, or at any of these in a JSON array (at most 20): critical|high|medium|low"), stringOrStringArray(ticket.MaxRepeated)),
		mcpgo.WithString("category_id", mcpgo.Description("Only tickets in this category UUID, including every type and item under it (see list_categories)")),
		mcpgo.WithString("type_id", mcpgo.Description("Only tickets of this type UUID")),
		mcpgo.WithString("item_id", mcpgo.Description("Only tickets of this item UUID")),
		mcpgo.WithString("reporter_id", mcpgo.Description("Only tickets this account reported, by user UUID (staff and administrators)")),
		mcpgo.WithString("requester", mcpgo.Description("Free text, 2 to 254 characters: only tickets whose reporter's name or email, or whose guest name or email, contains it (staff and administrators). An API key or OAuth client needs the requester_search:read scope for this; without it the call is refused. reporter_id does not need it")),
		mcpgo.WithString("created_after", mcpgo.Description("Only tickets created at or after this RFC 3339 time")),
		mcpgo.WithString("created_before", mcpgo.Description("Only tickets created before this RFC 3339 time")),
		mcpgo.WithString("updated_after", mcpgo.Description("Only tickets updated at or after this RFC 3339 time (staff and administrators)")),
		mcpgo.WithString("updated_before", mcpgo.Description("Only tickets updated before this RFC 3339 time (staff and administrators)")),
		mcpgo.WithArray("source_channel", mcpgo.WithStringEnumItems([]string{"web", "api", "mcp", "guest", "phone"}), mcpgo.MaxItems(ticket.MaxRepeated), mcpgo.Description("Only tickets opened through any of these channels (staff and administrators)")),
		mcpgo.WithString("scope", mcpgo.Description("Which queue to list; absent means visible, which is what this tool listed before scope existed. visible is every ticket the caller may see; mine is tickets assigned to the caller or to one of their groups; assigned_to_me is tickets whose assignee is the caller; my_groups is tickets assigned to one of the caller's groups; unassigned is tickets with no assignee user or group (the Available queue), for administrators and for staff while the instance allows it; all is every ticket, for administrators only. An unknown value is refused. A requester has no queues and always gets their own tickets. reporter_id, requester and assignee_group_id name which tickets, so with them mine, unassigned, all and visible are not applied; assigned_to_me and my_groups always are"), mcpgo.Enum("mine", "assigned_to_me", "my_groups", "unassigned", "all", "visible")),
		mcpgo.WithString("held_by", mcpgo.Description("Who personally holds the ticket, relative to the caller: nobody (no assignee user), me (the caller is the assignee) or others (an assignee who is not the caller). Applies on every scope (staff and administrators)"), mcpgo.Enum("nobody", "me", "others")),
		mcpgo.WithString("sla", mcpgo.Description("breached|at_risk: only tickets the SLA indicator shows in that state (staff and administrators). Refused while SLA tracking is off"), mcpgo.Enum("breached", "at_risk")),
		mcpgo.WithString("sort", mcpgo.Description("Order by number|subject|status|priority|sla|created|updated. A requester may sort by number, subject, status, priority and created. Ties keep a stable order. Refused for sla while SLA tracking is off"), mcpgo.Enum("number", "subject", "status", "priority", "sla", "created", "updated")),
		mcpgo.WithString("order", mcpgo.Description("asc|desc. Without it a sort uses its natural order: created and updated newest first, the rest first to last (priority and sla most urgent first). Has no effect without sort"), mcpgo.Enum("asc", "desc")),
		mcpgo.WithString("q", mcpgo.Description("Full-text search over subject, description and tracking number")),
		mcpgo.WithBoolean("search_replies", mcpgo.Description("With q, also match the replies: a ticket matches when one reply holds every word. Staff and administrators search internal notes too; a requester searches public replies only. A ticket found this way carries a reply_match with an excerpt. If the replies could not be searched (still being prepared after an upgrade, or too slow), a second text block says so (default false)")),
		mcpgo.WithNumber("limit", mcpgo.Description("Max results, 1-100 (default 20)")),
		mcpgo.WithNumber("offset", mcpgo.Description("Pagination offset")),
	), scoped(mcpRead, s.handleListTickets))

	s.mcp.AddTool(mcpgo.NewTool(
		"assign_ticket",
		mcpgo.WithDescription("Assign a ticket to a user or group, or take it off whoever has it"),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID")),
		mcpgo.WithString("assignee_user_id", mcpgo.Description("User UUID to assign to")),
		mcpgo.WithString("assignee_group_id", mcpgo.Description("Group UUID to assign to")),
		mcpgo.WithBoolean("clear_assignee", mcpgo.Description(
			"Take the ticket off whoever has it. Required to unassign: omitting "+
				"both ids is refused rather than treated as unassigning, because "+
				"that silently took tickets off the people working them.")),
		// No actor parameter: the actor is the authenticated caller.
	), scoped(mcpWrite, s.handleAssignTicket))

	s.mcp.AddTool(mcpgo.NewTool(
		"update_ticket_status",
		mcpgo.WithDescription("Move a ticket to a different status. Moving a ticket OUT of Closed depends on the instance setting closed_reopen_policy (off by default, so refused; it can allow admins, or staff and admins): the result says whether reopening is disabled or restricted. A requester can never. To continue the work on a closed ticket either way, use create_follow_up"),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID")),
		mcpgo.WithString("status_id", mcpgo.Required(), mcpgo.Description("Target status UUID (see list_statuses)")),
	), scoped(mcpWrite, s.handleUpdateTicketStatus))

	s.mcp.AddTool(mcpgo.NewTool(
		"create_follow_up",
		mcpgo.WithDescription("Open a NEW ticket that continues a closed one, linked back to it. "+
			"A closed ticket is terminal by default (an instance setting can let admins, or staff and admins, reopen it), so this is the way forward from one in every mode. "+
			"Copies the subject, description, category/type/item, priority, requester and custom field values (every field that still accepts its value; best-effort, after the ticket is filed); "+
			"not the replies, attachments or history. The new ticket starts open; "+
			"the closed one is left as it was. Only works on a closed ticket."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("UUID of the CLOSED ticket to continue")),
	), scoped(mcpWrite, s.handleCreateFollowUp))

	s.mcp.AddTool(mcpgo.NewTool(
		"list_categories",
		mcpgo.WithDescription("List the Category/Type/Item catalogue used when opening a ticket. Each entry has a description (plain text, empty when none) saying what belongs under it."),
		mcpgo.WithBoolean("include_inactive", mcpgo.Description("Include retired entries (default false)")),
	), scoped(mcpRead, s.handleListCategories))

	s.mcp.AddTool(mcpgo.NewTool(
		"list_ticket_fields",
		mcpgo.WithDescription("List the custom fields the new-ticket form shows for a category, and a type and item under it: the fields create_ticket's custom_fields takes. Each has an id, a name, a type (text, textarea, number or select), its options for a select, and whether it is required."),
		mcpgo.WithString("category_id", mcpgo.Required(), mcpgo.Description("Category UUID (see list_categories)")),
		mcpgo.WithString("type_id", mcpgo.Description("Type UUID, to include the fields attached to the type")),
		mcpgo.WithString("item_id", mcpgo.Description("Item UUID, to include the fields attached to the item")),
	), scoped(mcpRead, s.handleListTicketFields))

	s.mcp.AddTool(mcpgo.NewTool(
		"list_statuses",
		mcpgo.WithDescription("List the ticket statuses this instance defines"),
	), scoped(mcpRead, s.handleListStatuses))
}

// ticketWithReplies is get_ticket's response shape. The ticket's own fields are
// inlined so a caller that ignores replies sees exactly the old response.
type ticketWithReplies struct {
	ticket.Ticket
	// Replies is shaped for the caller (ticket.RepliesFor); left out when the
	// thread is empty, as it always was.
	Replies any                 `json:"replies,omitempty"`
	Links   []ticket.TicketLink `json:"links,omitempty"`
	// CustomFields is the ticket's field values, for staff and administrators
	// only. A requester's answer is cut to the allowed list (ticketResult), which
	// does not carry it, so the lookup is not made for one either.
	CustomFields []customfield.ValueView `json:"custom_fields,omitempty"`
}

func (s *Server) handleGetTicket(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}
	args := req.GetArguments()
	id, _ := args["id"].(string)
	if id == "" {
		return errResult("id is required")
	}
	var t ticket.Ticket
	var err error
	ident := id
	if uid, parseErr := uuid.Parse(id); parseErr == nil {
		ident = uid.String()
		t, err = s.tickets.GetByID(ctx, uid)
	} else {
		t, err = s.tickets.GetByTrackingNumber(ctx, ticket.TrackingNumber(id))
	}
	if err != nil {
		return ticketLookupErr(ctx, "get ticket", ident, err)
	}
	if !s.visible(ctx, t) {
		return errResult(notFoundFor(ident))
	}

	out := ticketWithReplies{Ticket: t}
	includeReplies := true
	if v, ok := args["include_replies"].(bool); ok {
		includeReplies = v
	}
	if includeReplies {
		vw, err := s.authz.ViewerOf(ctx, caller)
		if err != nil {
			return storeErr(ctx, "get ticket", err)
		}
		replies, err := s.tickets.ListReplies(ctx, t.ID)
		if err != nil {
			return storeErr(ctx, "get ticket", err)
		}
		if shaped := ticket.RepliesFor(vw, replies); !emptyList(shaped) {
			out.Replies = shaped
		}

		// Links are staff data on every surface: LinksFor gives anybody else
		// none, and staff in scope only the links whose other end they may see.
		links, err := s.tickets.ListLinks(ctx, t.ID)
		if err != nil {
			return storeErr(ctx, "get ticket", err)
		}
		out.Links, err = ticket.LinksFor(vw, links, linkEndVisible(t.ID,
			func(id uuid.UUID) (ticket.Ticket, error) { return s.tickets.GetByID(ctx, id) },
			func(other ticket.Ticket) (bool, error) { return s.authz.CanViewTicket(ctx, actorFrom(ctx), other) }))
		if err != nil {
			return storeErr(ctx, "get ticket", err)
		}
	}
	if s.customFields != nil && requireStaff(caller) {
		v, err := s.authz.ViewerOf(ctx, caller)
		if err != nil {
			return storeErr(ctx, "get ticket", err)
		}
		values, err := s.customFields.ValuesFor(ctx, v, customfield.Facts{TicketID: t.ID, CategoryID: t.CategoryID, TypeID: t.TypeID, ItemID: t.ItemID})
		if err != nil {
			return storeErr(ctx, "get ticket", err)
		}
		out.CustomFields = values
	}
	return s.ticketResult(ctx, caller, out)
}

func (s *Server) handleListAttachments(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}
	id, _ := req.GetArguments()["ticket_id"].(string)
	if id == "" {
		return errResult("ticket_id is required")
	}
	var t ticket.Ticket
	var err error
	ident := id
	if uid, parseErr := uuid.Parse(id); parseErr == nil {
		ident = uid.String()
		t, err = s.tickets.GetByID(ctx, uid)
	} else {
		t, err = s.tickets.GetByTrackingNumber(ctx, ticket.TrackingNumber(id))
	}
	if err != nil {
		return ticketLookupErr(ctx, "list attachments", ident, err)
	}
	if !s.visible(ctx, t) {
		return errResult(notFoundFor(ident))
	}

	atts, err := s.tickets.ListAttachments(ctx, t.ID)
	if err != nil {
		return storeErr(ctx, "list attachments", err)
	}
	vw, err := s.authz.ViewerOf(ctx, caller)
	if err != nil {
		return storeErr(ctx, "list attachments", err)
	}
	// The same keys as GET /tickets/{id}/attachments, from the one function
	// (ticket.AttachmentsFor): StoragePath is never on the wire, and a requester
	// is not sent the paid verdict or the ticket id.
	return jsonResult(ticket.AttachmentsFor(vw, atts))
}

func (s *Server) handleCreateTicket(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	actor := actorFrom(ctx)
	if actor == nil {
		return errResult(noActorMessage)
	}
	if !requireStaff(actor) {
		return errResult(staffOnlyMessage)
	}
	if !hasUserIdentity(actor) {
		return errResult(noUserIdentityMessage)
	}
	args := req.GetArguments()
	// The channel is recorded from the entry point; this tool has no argument
	// for it, and one that is sent is refused rather than ignored (#130).
	if _, sent := args["source_channel"]; sent {
		return errResult("source_channel cannot be set: it is recorded from how the ticket arrived")
	}
	subject, _ := args["subject"].(string)
	catIDStr, _ := args["category_id"].(string)
	catID, err := uuid.Parse(catIDStr)
	if err != nil {
		return errResult("invalid category_id")
	}
	priority := ticket.Priority("")
	if p, ok := args["priority"].(string); ok {
		priority = ticket.Priority(p)
	}
	if priority == "" {
		priority = ticket.PriorityMedium
	}

	desc, _ := args["description"].(string)
	format, err := mcpTextFormat(args)
	if err != nil {
		return errResult(err.Error())
	}
	in := ticket.CreateInput{
		Subject:           subject,
		Description:       desc,
		DescriptionFormat: format,
		SourceChannel:     ticket.ChannelMCP,
		CategoryID:        catID,
		Priority:          priority,
	}

	// Type and Item are the optional lower tiers of CTI. Only Category is
	// required, matching the REST API. A malformed UUID is an error rather
	// than a silent drop — quietly filing the ticket in the wrong place is
	// worse than saying so.
	if v, ok := args["type_id"].(string); ok && v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return errResult("invalid type_id")
		}
		in.TypeID = &id
	}
	if v, ok := args["item_id"].(string); ok && v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return errResult("invalid item_id")
		}
		in.ItemID = &id
	}

	// The same rule REST applies, from the same code (#626): a field the
	// category requires needs a value, and nothing is created otherwise. Here,
	// before reporter_email is resolved, because that spends a unit of the
	// staff member's hourly budget which a refusal would waste.
	customFields, err := customFieldArgs(args)
	if err != nil {
		return errResult(err.Error())
	}
	hasRequired := false
	// The caller's viewer decides which fields they are judged over and may fill
	// (customfield.Service): the same rule REST applies.
	if s.customFields != nil {
		cv, err := s.authz.ViewerOf(ctx, actor)
		if err != nil {
			return storeErr(ctx, "create ticket", err)
		}
		hasRequired, err = s.customFields.CheckCreation(ctx, cv, in.CategoryID, in.TypeID, in.ItemID, customFields)
		if err != nil {
			if errors.Is(err, customfield.ErrValidation) {
				return errResult(err.Error())
			}
			return storeErr(ctx, "check custom fields", err)
		}
	} else if len(customFields) > 0 {
		return errResult("custom fields are not available on this server")
	}

	var reporterID *uuid.UUID
	if reporterIDStr, ok := args["reporter_user_id"].(string); ok && reporterIDStr != "" {
		rid, err := uuid.Parse(reporterIDStr)
		if err != nil {
			return errResult("invalid reporter_user_id")
		}
		reporterID = &rid
	}
	var reporterEmail *string
	if v, present := args["reporter_email"]; present {
		str, isString := v.(string)
		if !isString {
			return errResult("reporter_email must be a string")
		}
		reporterEmail = &str
	}

	switch {
	case reporterEmail != nil:
		// The REST rule, from the REST code (#290): an account if there is one,
		// otherwise a guest ticket, with the same cap and the same mail.
		if s.onBehalf == nil {
			return errResult("reporter_email is not available on this server")
		}
		guestName, _ := args["guest_name"].(string)
		guestPhone, _ := args["guest_phone"].(string)
		if err := s.onBehalf.ResolveOnBehalf(ctx, actor.UserID, &in, reporterID, reporterEmail, guestName, guestPhone); err != nil {
			var refusal interface{ Refusal() string }
			if errors.As(err, &refusal) {
				return errResult(refusal.Refusal())
			}
			return storeErr(ctx, "resolve reporter_email", err)
		}
	case reporterID != nil:
		in.ReporterUserID = reporterID
		// Filing for somebody else: the caller is the actor, as on REST (#444).
		// Naming yourself is filing your own ticket.
		if *reporterID != actor.UserID {
			filer := actor.UserID
			in.FiledBy = &filer
		}
	default:
		// Default the subject of the ticket to the caller rather than refusing.
		reporter := actor.UserID
		in.ReporterUserID = &reporter
	}

	in.TrackingPrefix = s.prefix(ctx)
	in.AutoAssign = s.routing(ctx, in.CategoryID, in.TypeID)

	t, err := s.tickets.Create(ctx, in)
	if err != nil {
		// No refund of the reporter_email unit, whatever failed: see
		// Server.ResolveOnBehalf.
		return storeErr(ctx, "create ticket", err)
	}

	// Best-effort once the ticket exists, as on REST: what was dropped comes
	// back as warnings, and a failure to save is logged and reported the same way.
	var warnings []customfield.Warning
	if s.customFields != nil {
		cv, err := s.authz.ViewerOf(ctx, actor)
		if err == nil {
			warnings, err = s.customFields.SetCreationValues(ctx, cv, t.ID, t.CategoryID, t.TypeID, t.ItemID, customFields)
		}
		if err != nil {
			slog.ErrorContext(ctx, "saving custom field values on a new ticket failed; the ticket was created without them",
				"ticket_id", t.ID, "error", err)
			// As on REST: a ticket that was to hold a required value is not
			// answered as filed without it.
			if hasRequired {
				return errResult("the ticket " + string(t.TrackingNumber) + " was filed but its custom field values could not be saved; check it before filing again")
			}
		}
	}
	return s.ticketResult(ctx, actor, createdTicket{Ticket: t, Warnings: warnings})
}

// createdTicket is create_ticket's answer: the ticket, plus the custom field
// values that were not written. The ticket's own keys are exactly what they were.
type createdTicket struct {
	ticket.Ticket
	Warnings []customfield.Warning `json:"warnings,omitempty"`
}

// customFieldArgs reads create_ticket's custom_fields: an object of field id to
// string. Anything else is refused rather than coerced, because a number sent
// for a text field and quietly stored as "12" or "1.2e1" is a value nobody typed.
func customFieldArgs(args map[string]any) (map[string]string, error) {
	raw, present := args["custom_fields"]
	if !present {
		return nil, nil
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("custom_fields must be an object of field id to string value")
	}
	out := make(map[string]string, len(obj))
	for k, v := range obj {
		s, ok := v.(string)
		if !ok {
			return nil, errors.New("custom_fields values must be strings")
		}
		out[k] = s
	}
	return out, nil
}

// ticketField is one entry of list_ticket_fields. Narrower than the REST
// assignment on purpose: the id and name to send and read, what the field takes,
// whether it is required, and the level it is attached at.
type ticketField struct {
	ID        uuid.UUID             `json:"id"`
	Name      string                `json:"name"`
	FieldType customfield.FieldType `json:"field_type"`
	Options   []string              `json:"options,omitempty"`
	Required  bool                  `json:"required"`
	// The longest value create_ticket accepts for it, in characters.
	MaxLength int                   `json:"max_length"`
	Level     customfield.ScopeType `json:"level"`
}

// handleListTicketFields answers with what the new-ticket form would show: the
// fields shown on the form and active, at the most specific attachment, in the
// form's order. A field hidden from the form, or deactivated, is not offered for
// writing here either.
func (s *Server) handleListTicketFields(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	if s.customFields == nil {
		return errResult("custom fields are not available on this server")
	}
	args := req.GetArguments()
	catIDStr, _ := args["category_id"].(string)
	catID, err := uuid.Parse(catIDStr)
	if err != nil {
		return errResult("invalid category_id")
	}
	optionalID := func(name string) (*uuid.UUID, error) {
		v, ok := args[name].(string)
		if !ok || v == "" {
			return nil, nil
		}
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, fmt.Errorf("invalid %s", name)
		}
		return &id, nil
	}
	typeID, err := optionalID("type_id")
	if err != nil {
		return errResult(err.Error())
	}
	itemID, err := optionalID("item_id")
	if err != nil {
		return errResult(err.Error())
	}
	// What the new-ticket form offers this caller (customfield.FormFieldsFor: the
	// levels they see, nothing under an archived node for a requester). The
	// archived question is the ticket service's, as on REST.
	v, err := s.authz.ViewerOf(ctx, actorFrom(ctx))
	if err != nil {
		return storeErr(ctx, "list ticket fields", err)
	}
	typeID, itemID = customfield.CutLevels(v, typeID, itemID)
	archived, err := s.tickets.ArchivedLevel(ctx, catID, typeID, itemID)
	if err != nil {
		return storeErr(ctx, "list ticket fields", err)
	}
	fields, err := s.customFields.FormFieldsFor(ctx, v, catID, typeID, itemID, archived != "")
	if err != nil {
		return storeErr(ctx, "list ticket fields", err)
	}
	out := make([]ticketField, 0, len(fields))
	for _, a := range fields {
		// Not redundant: FormFieldsFor already did this for a requester, but staff
		// are given every resolved assignment (the editor reads the hidden and the
		// deactivated), and this tool is the new-ticket form's list. This is what
		// keeps MCP narrower than REST for staff; deleting it changes staff output.
		if !a.VisibleOnNew || a.FieldDef == nil || !a.FieldDef.Active {
			continue
		}
		out = append(out, ticketField{
			ID: a.FieldDefID, Name: a.FieldDef.Name, FieldType: a.FieldDef.FieldType,
			Options: a.FieldDef.Options, Required: a.RequiredOnNew, MaxLength: a.FieldDef.EffectiveMaxLength(), Level: a.ScopeType,
		})
	}
	return jsonResult(out)
}

// mcpTextFormat reads the optional "format" argument. Absent means markdown
// (#443): an agent is told its text renders as Markdown, and the REST default
// of plain would make that description false. Present but not exactly "plain"
// or "markdown" is a tool error and nothing is written.
func mcpTextFormat(args map[string]any) (ticket.TextFormat, error) {
	v, present := args["format"]
	if !present {
		return ticket.TextFormatMarkdown, nil
	}
	s, _ := v.(string)
	return ticket.ParseTextFormat(s)
}

func (s *Server) handleAddReply(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}
	if !requireStaff(caller) {
		return errResult(staffOnlyMessage)
	}
	if !hasUserIdentity(caller) {
		return errResult(noUserIdentityMessage)
	}
	args := req.GetArguments()
	tidStr, _ := args["ticket_id"].(string)
	tid, err := uuid.Parse(tidStr)
	if err != nil {
		return errResult("invalid ticket_id")
	}
	body, _ := args["body"].(string)
	format, err := mcpTextFormat(args)
	if err != nil {
		return errResult(err.Error())
	}

	t, err := s.tickets.GetByID(ctx, tid)
	if err != nil {
		return ticketLookupErr(ctx, "add reply", tid.String(), err)
	}
	if !s.visible(ctx, t) {
		return errResult(notFoundFor(tid.String()))
	}

	// The author is the authenticated caller, at the caller's real role.
	authorID := caller.UserID
	actor := ticket.Actor{UserID: &authorID, Role: caller.Role}

	isInternal, _ := args["internal"].(bool)

	reopenWindowDays := defaultReopenWindowDays
	if s.reopenWindowDays != nil {
		reopenWindowDays = s.reopenWindowDays(ctx)
	}
	// An internal note is a note to colleagues, so it never notifies the
	// reporter; a public reply does, to the same address the REST reply uses.
	notifyRequester := !isInternal
	var reporterEmail string
	if notifyRequester {
		reporterEmail = s.tickets.ReplyRecipient(ctx, t, actor)
	}

	// reopenTargetStatusID is only consulted when a RoleUser replies to a
	// Resolved ticket, and add_reply is staff-and-admin only — so the
	// auto-reopen branch is unreachable from here. Passing uuid.Nil is safe
	// today and would become a bug the moment that changes, hence the comment.
	reopenTargetStatusID := uuid.Nil

	reply, err := s.tickets.AddReply(ctx, tid, body, format, isInternal, notifyRequester, reporterEmail, actor, reopenWindowDays, reopenTargetStatusID)
	if err != nil {
		return storeErr(ctx, "add reply", err)
	}
	vw, err := s.authz.ViewerOf(ctx, caller)
	if err != nil {
		return storeErr(ctx, "add reply", err)
	}
	// The reply as REST answers it for this caller (ticket.ReplyFor): staff get
	// it as built. A requester's add_reply arrives with F1.
	return jsonResult(ticket.ReplyFor(vw, reply))
}

// stringOrStringArray is the schema of an argument that takes one string, as it
// always has, or a JSON array of them. mcp-go has no option for it, and a client
// that validates against the schema could not send the array form otherwise.
func stringOrStringArray(maxItems int) mcpgo.PropertyOption {
	return func(schema map[string]any) {
		schema["oneOf"] = []any{
			map[string]any{"type": "string"},
			map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": maxItems},
		}
	}
}

// listFilterParams are the string arguments that are one filter parameter each,
// with the name GET /tickets calls it. Everything else list_tickets reads is
// handled in listQuery by its shape.
var listFilterParams = []string{
	"q", "reporter_id", "requester", "category_id", "type_id", "item_id",
	"assignee_user_id", "assignee_group_id",
	"created_after", "created_before", "updated_after", "updated_before",
	"sla", "held_by", "sort", "order",
}

func badListArg(key string) error {
	return fmt.Errorf("%w: invalid %s", ticket.ErrValidation, key)
}

// listScope reads the `scope` argument. Absent or JSON null is visible, which is
// what this tool listed before scope existed, so an existing caller's answer is
// unchanged. REST reads an unknown scope as mine; this tool never skips an
// argument, so an unknown value, an empty string or any other type is refused.
func listScope(args map[string]any) (ticket.Scope, error) {
	v, ok := args["scope"]
	if !ok || v == nil {
		return ticket.ScopeVisible, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", badListArg("scope")
	}
	sc, ok := ticket.ParseScope(s)
	if !ok {
		return "", badListArg("scope")
	}
	return sc, nil
}

// listArgString reads an argument that must be a string. Absent and JSON null
// are the same as not given. Any other type is refused: skipping a filter the
// caller meant would return more than they asked to narrow to.
func listArgString(args map[string]any, key string) (string, error) {
	switch v := args[key].(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	}
	return "", badListArg(key)
}

// listArgStrings reads an argument that is a JSON array of strings, or one
// string for the parameters that predate arrays (status_id, priority).
func listArgStrings(args map[string]any, key string) ([]string, error) {
	switch v := args[key].(type) {
	case nil:
		return nil, nil
	case string:
		return []string{v}, nil
	case []any:
		// Before anything is done per value. mcp-go does not enforce the schema's
		// maxItems and the body limit admits ~100,000 values, so a check made
		// later (the parser's) comes after work that grows with the length.
		if len(v) > ticket.MaxRepeated {
			return nil, fmt.Errorf("%w: too many %s values (max %d)", ticket.ErrValidation, key, ticket.MaxRepeated)
		}
		out := make([]string, 0, len(v))
		for _, e := range v {
			s, ok := e.(string)
			if !ok {
				return nil, badListArg(key)
			}
			out = append(out, s)
		}
		return out, nil
	}
	return nil, badListArg(key)
}

func listArgBool(args map[string]any, key string) (string, error) {
	switch v := args[key].(type) {
	case nil:
		return "", nil
	case bool:
		return strconv.FormatBool(v), nil
	}
	return "", badListArg(key)
}

// listQuery turns list_tickets arguments into the query string GET /tickets
// takes, so that one parser, ticket.ParseListFilter, reads both and the two
// cannot disagree about what a filter means.
//
// status_id (one) is older than status_ids and is kept: both name the same
// parameter, and their values are ORed.
func listQuery(args map[string]any) (url.Values, error) {
	q := url.Values{}
	for _, key := range listFilterParams {
		v, err := listArgString(args, key)
		if err != nil {
			return nil, err
		}
		if v != "" {
			q.Set(key, v)
		}
	}
	for _, key := range []string{"search_replies", "include_closed", "awaiting_reply"} {
		v, err := listArgBool(args, key)
		if err != nil {
			return nil, err
		}
		if v != "" {
			q.Set(key, v)
		}
	}
	type value struct{ param, v string }
	seen := map[value]struct{}{}
	for _, p := range []struct{ arg, param string }{
		{"status_id", "status_id"}, {"status_ids", "status_id"},
		{"priority", "priority"}, {"source_channel", "source_channel"},
	} {
		vals, err := listArgStrings(args, p.arg)
		if err != nil {
			return nil, err
		}
		for _, v := range vals {
			if _, dup := seen[value{p.param, v}]; !dup {
				seen[value{p.param, v}] = struct{}{}
				q[p.param] = append(q[p.param], v)
			}
		}
	}
	return q, nil
}

// buildListFilter turns list_tickets arguments into a ticket.Filter. Pure and
// separate from the handler so the clamping and filter-parsing rules can be
// tested without a database or a ticket service behind them.
//
// vis and actorID come from the Authorizer and the request, never from the
// arguments: a caller cannot widen its own visibility by asking. This parses;
// it does not check the filter against the caller (see listFilterFor).
func buildListFilter(args map[string]any, vis ticket.Visibility, actorID uuid.UUID) (ticket.Filter, error) {
	// The wording this tool has always used for a priority it does not know.
	priorities, err := listArgStrings(args, "priority")
	if err != nil {
		return ticket.Filter{}, err
	}
	for _, p := range priorities {
		if p != "" && !ticket.Priority(p).Valid() {
			return ticket.Filter{}, fmt.Errorf("%w: priority must be one of: critical, high, medium, low", ticket.ErrValidation)
		}
	}

	q, err := listQuery(args)
	if err != nil {
		return ticket.Filter{}, err
	}
	f, err := ticket.ParseListFilter(q)
	if err != nil {
		return ticket.Filter{}, err
	}
	f.ActorID, f.Visibility = actorID, vis

	// A single status_id or priority was always held in these fields, and the
	// parser has put it in StatusIDs and Priorities too; the store reads both
	// through AllStatusIDs and AllPriorities, which count it once.
	if v, _ := args["status_id"].(string); v != "" {
		id, _ := uuid.Parse(v) // checked by the parser above
		f.StatusID = &id
	}
	if v, _ := args["priority"].(string); v != "" {
		p := ticket.Priority(v)
		f.Priority = &p
	}

	// Clamped, not rejected: a caller asking for 500 gets 100 rather than an
	// error, and offset still walks the whole result set.
	limit, err := listArgNumber(args, "limit")
	if err != nil {
		return ticket.Filter{}, err
	}
	offset, err := listArgNumber(args, "offset")
	if err != nil {
		return ticket.Filter{}, err
	}
	f.Limit = 20
	if limit != nil {
		f.Limit = int(*limit)
	}
	if f.Limit > maxListLimit {
		f.Limit = maxListLimit
	}
	if f.Limit < 1 {
		f.Limit = 1
	}
	if offset != nil && *offset > 0 {
		f.Offset = int(*offset)
	}
	return f, nil
}

// listArgNumber reads limit or offset: a JSON number, or absent or null. Any
// other type is refused like every other argument, not silently replaced by the
// default.
func listArgNumber(args map[string]any, key string) (*float64, error) {
	switch v := args[key].(type) {
	case nil:
		return nil, nil
	case float64:
		return &v, nil
	}
	return nil, badListArg(key)
}

// canSearchRequesters says whether the caller may send the free-text
// `requester` filter: a person at a session always, and an API key or OAuth
// client only if it holds requester_search:read. The same rule as the REST
// handler's, for the same reason: the scope gates a parameter, and no route
// check can express that.
func canSearchRequesters(a *authmw.Actor) bool {
	return !a.Machine || auth.Allows(a.Scopes, auth.Scope{Resource: auth.ResourceRequesterSearch, Action: auth.ActionRead})
}

// listFilterFor is everything list_tickets decides before it touches the store:
// the arguments parsed by the domain, the filter checked against who is asking
// (the same Filter.AllowedFor REST uses), the queue the scope names, and the one
// field that comes from the caller's role. availableOK is whether the caller may
// open the Available queue (Authorizer.AvailableQueueAllowed). Pure so the refusals can be tested without a database.
func listFilterFor(a *authmw.Actor, vis ticket.Visibility, availableOK bool, args map[string]any) (ticket.Filter, error) {
	f, err := buildListFilter(args, vis, a.UserID)
	if err != nil {
		return ticket.Filter{}, err
	}
	if err := f.AllowedFor(a.Role, canSearchRequesters(a)); err != nil {
		return ticket.Filter{}, err
	}
	// The queue, by the rule GET /tickets uses (ticket.ResolveQueue), so the same
	// callers are refused in the same words. Not checked against the caller's
	// groups: assignee_group_id is not refused to a staff member outside the
	// group, because it can only narrow what their scope already admits.
	scope, err := listScope(args)
	if err != nil {
		return ticket.Filter{}, err
	}
	if f.Queue, err = ticket.ResolveQueue(scope, f, a.Role, availableOK); err != nil {
		return ticket.Filter{}, err
	}
	// From the role and nothing else, for the match and for the snippet alike. A
	// requester, or any role this does not recognise, never searches an internal
	// note: searching one would let them test, a word at a time, what staff wrote
	// about them. There is no argument for it.
	f.IncludeInternal = ticket.IncludeInternalFor(a.Role)
	return f, nil
}

// WithSLAEnabled supplies the SLA tracking setting. A method for the reason
// WithCustomFields is one. Without it list_tickets answers as if tracking were
// off, which refuses the sla filter and sort rather than serving a list whose
// SLA order means nothing.
func (s *Server) WithSLAEnabled(read func(context.Context) (bool, error)) *Server {
	s.slaEnabled = read
	return s
}

func (s *Server) handleListTickets(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}

	vis, err := s.authz.TicketVisibility(ctx, caller)
	if err != nil {
		return storeErr(ctx, "list tickets", err)
	}
	f, err := listFilterFor(caller, vis, s.authz.AvailableQueueAllowed(ctx, caller), req.GetArguments())
	if err != nil {
		return storeErr(ctx, "list tickets", err)
	}
	// A filter on a level of the classification the caller may not see is
	// refused as REST refuses it (#711).
	lv := s.authz.VisibleLevels(ctx, caller) // once for this call
	if err := f.AllowedForLevels(caller.Role, lv, canSearchRequesters(caller)); err != nil {
		return storeErr(ctx, "list tickets", err)
	}

	// After the role check, so a requester asking for sla is told it is not
	// theirs to use, and not that the feature is off. An empty list would read as
	// "nothing is breached".
	if f.SLA != "" || f.Sort == ticket.SortSLA {
		on := false
		if s.slaEnabled != nil {
			if on, err = s.slaEnabled(ctx); err != nil {
				return storeErr(ctx, "list tickets", err)
			}
		}
		if !on {
			return errResult("SLA tracking is off")
		}
	}

	res, err := s.tickets.ListFilteredWithMeta(ctx, f)
	if err != nil {
		return storeErr(ctx, "list tickets", err)
	}
	tickets := res.Tickets
	if !f.SearchReplies {
		return s.ticketResult(ctx, caller, tickets)
	}

	// Excerpts only when the replies were searched: a page chosen without them
	// must not look as if it had been.
	var matches map[uuid.UUID]ticket.ReplyMatch
	if res.Replies.ExcerptsApply() {
		ids := make([]uuid.UUID, len(tickets))
		for i, tk := range tickets {
			ids[i] = tk.ID
		}
		if matches, err = s.tickets.ReplyMatches(ctx, f, ids); err != nil {
			return storeErr(ctx, "list tickets", err)
		}
	}
	type listed struct {
		ticket.Ticket
		ReplyMatch *ticket.ReplyMatch `json:"reply_match,omitempty"`
	}
	out := make([]listed, len(tickets))
	for i, tk := range tickets {
		out[i].Ticket = tk
		if m, ok := matches[tk.ID]; ok {
			out[i].ReplyMatch = &m
		}
	}
	result, err := s.ticketResult(ctx, caller, out)
	if err != nil || result.IsError {
		return result, err
	}
	// A second block, not a new shape for the first: the list stays the JSON
	// array every client already reads.
	if note := repliesNote(res.Replies); note != "" {
		result.Content = append(result.Content, mcpgo.NewTextContent(note))
	}
	return result, nil
}

// repliesNote says, for a search that asked for replies and did not get them
// searched, why the list may be shorter than the caller expects.
func repliesNote(m ticket.ReplySearchMeta) string {
	switch {
	case m.Searched == nil || *m.Searched:
		return ""
	case m.IndexBuilding:
		return "Replies were not searched: reply search is still being prepared after an upgrade. The tickets listed match on subject, description or number only. Try again later."
	default:
		return "Replies were not searched: the search took too long. The tickets listed match on subject, description or number only. A more specific search may finish in time."
	}
}

func (s *Server) handleAssignTicket(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}
	if !requireStaff(caller) {
		return errResult(staffOnlyMessage)
	}
	if !hasUserIdentity(caller) {
		return errResult(noUserIdentityMessage)
	}
	args := req.GetArguments()
	tidStr, _ := args["ticket_id"].(string)
	tid, err := uuid.Parse(tidStr)
	if err != nil {
		return errResult("invalid ticket_id")
	}

	existing, err := s.tickets.GetByID(ctx, tid)
	if err != nil {
		return ticketLookupErr(ctx, "assign ticket", tid.String(), err)
	}
	if !s.visible(ctx, existing) {
		return errResult(notFoundFor(tid.String()))
	}

	// Assigning to nobody has to be asked for explicitly.
	//
	// Refusing an unparseable STRING was not enough: a number, a boolean, a
	// JSON null and an omitted argument all fell through the type assertion,
	// left the pointer nil, and nil means "to nobody" — so the tool answered
	// success and took the ticket off whoever was working it. An agent
	// sending null to mean "leave this alone" did exactly that. The REST API
	// makes it explicit with clear_assignee; this is the same rule.
	// An id has to BE an id. A key that is present but null, an empty string,
	// a number or a boolean is refused rather than read as "to nobody" — see
	// assignArgumentProblem, where the rules live and are tested.
	if problem, bad := assignArgumentProblem(args); bad {
		return errResult(problem)
	}

	// An id that will not parse is refused, not ignored.
	//
	// Swallowing the error left the pointer nil, and a nil assignee means
	// "to nobody" — so a single mistyped character took the ticket off the
	// person working it and answered success. An agent driving this makes
	// exactly that kind of typo, and nothing in the reply said anything had
	// gone wrong. The REST API refuses the same input when it decodes the
	// body; this is that rule, on the other surface.
	var assigneeUserID, assigneeGroupID *uuid.UUID
	if v, _ := args["assignee_user_id"].(string); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return errResult("assignee_user_id is not a valid id")
		}
		assigneeUserID = &id
	}
	if v, _ := args["assignee_group_id"].(string); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return errResult("assignee_group_id is not a valid id")
		}
		assigneeGroupID = &id
	}

	actorID := caller.UserID
	actor := ticket.Actor{UserID: &actorID, Role: caller.Role}
	t, err := s.tickets.Assign(ctx, tid, assigneeUserID, assigneeGroupID, actor)
	if err != nil {
		return storeErr(ctx, "assign ticket", err)
	}
	return s.ticketResult(ctx, caller, t)
}

func (s *Server) handleUpdateTicketStatus(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}
	if !requireStaff(caller) {
		return errResult(staffOnlyMessage)
	}
	if !hasUserIdentity(caller) {
		return errResult(noUserIdentityMessage)
	}
	args := req.GetArguments()
	tid, err := uuid.Parse(str(args, "ticket_id"))
	if err != nil {
		return errResult("invalid ticket_id")
	}
	statusID, err := uuid.Parse(str(args, "status_id"))
	if err != nil {
		return errResult("invalid status_id")
	}

	existing, err := s.tickets.GetByID(ctx, tid)
	if err != nil {
		return ticketLookupErr(ctx, "update ticket status", tid.String(), err)
	}
	if !s.visible(ctx, existing) {
		return errResult(notFoundFor(tid.String()))
	}

	actorID := caller.UserID
	// UpdateStatus enforces which transitions the role may make; passing the
	// caller's real role is what makes that check mean anything.
	t, err := s.tickets.UpdateStatus(ctx, tid, statusID, ticket.Actor{UserID: &actorID, Role: caller.Role})
	if err != nil {
		return storeErr(ctx, "update ticket status", err)
	}
	return s.ticketResult(ctx, caller, t)
}

// routing is the candidates for a new ticket, or none when no Router was given.
func (s *Server) routing(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) []ticket.Assignment {
	if s.router == nil {
		return nil
	}
	return s.router.Routing(ctx, categoryID, typeID)
}

// handleCreateFollowUp is create_follow_up (#349). The rule — staff and admin
// only, closed tickets only, what is copied, the link back — is
// ticket.Service.CreateFollowUp's, shared with POST /tickets/{id}/follow-up;
// this handler only identifies the caller and the ticket.
func (s *Server) handleCreateFollowUp(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}
	if !requireStaff(caller) {
		return errResult(staffOnlyMessage)
	}
	if !hasUserIdentity(caller) {
		return errResult(noUserIdentityMessage)
	}
	tid, err := uuid.Parse(str(req.GetArguments(), "ticket_id"))
	if err != nil {
		return errResult("invalid ticket_id")
	}
	existing, err := s.tickets.GetByID(ctx, tid)
	if err != nil {
		return ticketLookupErr(ctx, "create follow-up", tid.String(), err)
	}
	if !s.visible(ctx, existing) {
		return errResult(notFoundFor(tid.String()))
	}
	actorID := caller.UserID
	t, err := s.tickets.CreateFollowUp(ctx, tid, s.prefix(ctx), ticket.ChannelMCP, ticket.Actor{UserID: &actorID, Role: caller.Role},
		s.routing(ctx, existing.CategoryID, existing.TypeID)...)
	if err != nil {
		return storeErr(ctx, "create follow-up", err)
	}
	return s.ticketResult(ctx, caller, t)
}

// handleListCategories returns the Category/Type/Item tree as the caller sees
// it: nested rather than three separate tools because a caller opening a ticket
// needs all three tiers, and one round trip beats N. The tree is
// catalogue.TreeFor, the function the REST catalogue calls with the same
// viewer's levels.
func (s *Server) handleListCategories(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	actor := actorFrom(ctx)
	if actor == nil {
		return errResult(noActorMessage)
	}
	if s.categories == nil {
		return errResult("category catalogue is not available")
	}
	v, err := s.authz.ViewerOf(ctx, actor)
	if err != nil {
		return storeErr(ctx, "list categories", err)
	}
	// Retired entries are for staff and admin only, as on REST: anyone else gets
	// active entries whatever they ask for, rather than an error that would say
	// there is something to see. Only the levels this caller may see (#711): a
	// requester gets categories and types, and items only while registered users
	// are shown them.
	includeInactive, _ := req.GetArguments()["include_inactive"].(bool)
	out, err := catalogue.TreeFor(ctx, s.categories, v.Levels, v.IsStaff(), catalogue.TreeOpts{IncludeInactive: includeInactive})
	if err != nil {
		return storeErr(ctx, "list categories", err)
	}
	return jsonResult(out)
}

func (s *Server) handleListStatuses(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	caller := actorFrom(ctx)
	if caller == nil {
		return errResult(noActorMessage)
	}
	vw, err := s.authz.ViewerOf(ctx, caller)
	if err != nil {
		return storeErr(ctx, "list statuses", err)
	}
	// Counted for the caller exactly as GET /statuses counts (it was always 0
	// here before 1.3.0).
	statuses, err := s.tickets.StatusesWithCounts(ctx, vw)
	if err != nil {
		return storeErr(ctx, "list statuses", err)
	}
	return jsonResult(statuses)
}

// str reads a string argument, returning "" when absent or the wrong type.
func str(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

// ticketResult is the exit point for every tool that returns tickets: the same
// allowed list as the HTTP views (ticket.FilterForViewer), so a requester over
// MCP is shown what a requester over HTTP is shown.
func (s *Server) ticketResult(ctx context.Context, a *authmw.Actor, v any) (*mcpgo.CallToolResult, error) {
	vw, err := s.authz.ViewerOf(ctx, a)
	if err != nil {
		return storeErr(ctx, "build the viewer", err)
	}
	filtered, err := ticket.FilterForViewer(vw, v)
	if err != nil {
		return errResult("could not encode the ticket")
	}
	return jsonResult(filtered)
}

// emptyList reports whether v is a list with nothing in it (or nothing at all).
func emptyList(v any) bool {
	rv := reflect.ValueOf(v)
	return !rv.IsValid() || (rv.Kind() == reflect.Slice && rv.Len() == 0)
}

func jsonResult(v any) (*mcpgo.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return errResult(fmt.Sprintf("serialisation error: %v", err))
	}
	return mcpgo.NewToolResultText(string(b)), nil
}

func errResult(msg string) (*mcpgo.CallToolResult, error) {
	return mcpgo.NewToolResultError(msg), nil
}

// storeErr turns a failure from below into something a tool caller can be
// told, and logs the rest.
//
// The raw error text was handed straight to the caller, and store errors carry
// the database's own words: create_ticket with an unknown reporter id
// answered `violates foreign key constraint "tickets_reporter_user_id_fkey"
// (SQLSTATE 23503)`. That names a table, a column and a constraint to anyone
// with a staff MCP client, and it is the sort of detail that makes the next
// probe cheaper.
//
// Validation refusals are different and pass through unchanged: they are
// about what the caller sent, the caller can act on them, and a tool that
// answers "something went wrong" to a bad argument is a tool nobody can use.
func storeErr(ctx context.Context, op string, err error) (*mcpgo.CallToolResult, error) {
	if errors.Is(err, ticket.ErrValidation) {
		return errResult(err.Error())
	}
	// A listing the caller may not ask for (a filter outside a requester's
	// view, free-text requester search without the scope). Its text is the
	// wording REST answers with, and like a validation refusal it is about what
	// the caller sent.
	var fe *ticket.FilterError
	if errors.As(err, &fe) {
		return errResult(fe.Msg)
	}
	// A closed ticket's refusals say so, and say where to go instead (#349).
	// Like a validation refusal they are about the ticket the caller already
	// holds and can act on, and "update ticket status failed" sends an agent
	// retrying a move that can never succeed.
	if errors.Is(err, ticket.ErrClosed) || errors.Is(err, ticket.ErrNotClosed) {
		return errResult(err.Error())
	}
	// A follow-up of a ticket whose reporter was deleted (#625): REST answers
	// 409 reporter_deleted with the same advice.
	if errors.Is(err, ticket.ErrReporterDeleted) {
		return errResult(err.Error() + ": restore the account, or open a new ticket")
	}
	// A move into a retired or nonexistent status is about the status the
	// caller named, and REST answers it with a 409 or 404 for the same reason.
	if errors.Is(err, ticket.ErrStatusInactive) || errors.Is(err, ticket.ErrStatusNotFound) {
		return errResult(err.Error())
	}
	// A role boundary working as designed. The wrapped text names internals
	// ("status transition not allowed"), so the sentence is REST's own.
	if errors.Is(err, ticket.ErrForbidden) {
		return errResult("you do not have permission to perform this action")
	}
	slog.ErrorContext(ctx, "mcp tool failed", "op", op, "error", err)
	return errResult(op + " failed")
}
