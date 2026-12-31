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
// these tools, including RoleUser. What the caller may do is decided by the
// viewer ProtectMCP built for the request (the same one the web interface
// reads, with the door set to mcp) and by the doors the server supplies: the
// create, reply, follow-up, list and view doors REST calls too, so one rule has
// two callers instead of two rules. A nil Doors denies rather than permits.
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
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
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

// scoped wraps a tool handler in the checks every tool makes before its own: an
// authenticated actor, the scope a machine credential must carry for it, and the
// arguments the tool declares.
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
//
// An argument the tool does not declare is refused, first in sorted order, and
// the handler never runs: a client need not validate against the schema (which
// forbids additional properties too), and an argument nobody declared used to be
// accepted and ignored, which is how a caller's "actor_user_id" read as honoured.
//
// It is also the one place a tool's panic is caught. Over Streamable HTTP net/http
// recovers a panic, but over SSE mcp-go runs the call in a goroutine of its own,
// outside every recovery, and an uncaught panic there ends the process. The
// panic is answered "internal error" and nothing else (the caller is told none of
// its text), logged at ERROR with the tool's name and what the panic was, and
// counted as a fault in the line every call leaves. mcp-go's WithRecovery is not
// used: it turns the panic into a Go error, which the protocol answers with the
// panic's text.
func scoped(tool mcpgo.Tool, required auth.Scope, h toolHandler) toolHandler {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (res *mcpgo.CallToolResult, err error) {
		start := time.Now()
		fault := &faultMark{}
		ctx = context.WithValue(ctx, faultKey{}, fault)
		defer func() {
			if p := recover(); p != nil {
				slog.ErrorContext(ctx, "mcp tool panicked", "tool", tool.Name, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
				fault.set()
				res, err = errResult("internal error")
			}
			logCall(ctx, tool, req, res, err, fault.marked(), time.Since(start))
		}()
		return checked(ctx, req, tool, required, h)
	}
}

// faultKey carries the faultMark of the call in progress.
type faultKey struct{}

// faultMark records that the call in progress ended in a fault of the server's
// (not a refusal of what the caller asked): something below failed and the
// caller was told no more than "<op> failed", or the answer could not be made.
// scoped plants one per call, and whatever answers with a fault marks it.
type faultMark struct{ b atomic.Bool }

func (m *faultMark) set()         { m.b.Store(true) }
func (m *faultMark) marked() bool { return m.b.Load() }

// markFault says that the call ctx belongs to ended in a fault. A ctx that did
// not come through scoped has no call to mark, and that is not an error.
func markFault(ctx context.Context) {
	if m, ok := ctx.Value(faultKey{}).(*faultMark); ok {
		m.set()
	}
}

// checked is what scoped runs around a tool handler: the checks, then the
// handler. It is split out so that logCall sees every way a call can end,
// including the refusals that return before the handler runs.
func checked(ctx context.Context, req mcpgo.CallToolRequest, tool mcpgo.Tool, required auth.Scope, h toolHandler) (*mcpgo.CallToolResult, error) {
	a := actorFrom(ctx)
	if a == nil {
		return errResult(noActorMessage)
	}
	// Sessions are not scoped: a session is the person, and scopes exist to
	// give a machine credential less than its owner.
	if a.Machine && !auth.Allows(a.Scopes, required) {
		return errResult("this credential does not carry the " + required.String() + " scope")
	}
	// Arguments that are not an object are not "none": a list tool would run
	// with its defaults.
	if raw := req.GetRawArguments(); raw != nil {
		if _, isObject := raw.(map[string]any); !isObject {
			return errResult("arguments must be an object")
		}
	}
	if name := unknownArgument(tool, req.GetArguments()); name != "" {
		return errResult(fmt.Sprintf("unknown argument: %q", cut(name, maxIdentifier)))
	}
	return h(ctx, req)
}

// logCall writes the one line every tool call leaves: the tool, who called (the
// account, what kind of viewer it is, and the credential it came in on), the
// ticket the call named, how it ended and how long it took. Before it a refused
// call left only "POST /mcp 200", the same as one that worked.
//
// outcome is "ok", "refused" (an answer that says no: a tool's own refusal and
// the checks before it) or "error" (the server's own fault: a failure from below
// that storeErr answered "<op> failed", an answer that could not be serialised, a
// panic, or a Go error from the handler). A fault also has its own line, from
// storeErr or scoped, naming the operation or the panic.
//
// The only argument logged is the one that names the ticket, and only when it is
// a string: it is the caller's text, up to the request's 1 MiB and of any JSON
// type, so it is cut to maxIdentifier and anything else is not logged. The log
// handler quotes the value, so a newline in it stays inside the one line. No
// other argument, and none of a result, is logged.
func logCall(ctx context.Context, tool mcpgo.Tool, req mcpgo.CallToolRequest, res *mcpgo.CallToolResult, err error, fault bool, took time.Duration) {
	outcome := "ok"
	switch {
	case err != nil || fault:
		outcome = "error"
	case res == nil || res.IsError:
		outcome = "refused"
	}
	var actorID string
	if a := actorFrom(ctx); a != nil {
		actorID = a.UserID.String()
	}
	v := viewerOf(ctx)
	var credentialID string
	if v.CredentialID != uuid.Nil {
		credentialID = v.CredentialID.String()
	}
	slog.InfoContext(ctx, "mcp tool",
		"tool", tool.Name,
		"actor_id", actorID,
		"kind", v.Kind.String(),
		"credential", string(v.Credential),
		"credential_id", credentialID,
		"ticket", ticketArgument(tool, req),
		"outcome", outcome,
		"ms", took.Milliseconds(),
	)
}

// ticketArgument is what the caller sent as the ticket this tool takes
// (ticket_id, or id for get_ticket), when it is a string, cut to maxIdentifier;
// otherwise "".
func ticketArgument(tool mcpgo.Tool, req mcpgo.CallToolRequest) string {
	for _, name := range []string{"ticket_id", "id"} {
		if _, declared := tool.InputSchema.Properties[name]; !declared {
			continue
		}
		if s, ok := req.GetArguments()[name].(string); ok {
			return cut(s, maxIdentifier)
		}
		return ""
	}
	return ""
}

// cut is s, or its first n characters. It walks at most n of them: s is what a
// caller sent, up to a megabyte, and counting its characters by converting it
// to []rune would cost four times its size on every call.
func cut(s string, n int) string {
	if len(s) <= n { // n characters take at least n bytes
		return s
	}
	end := 0
	for i := 0; i < n && end < len(s); i++ {
		_, w := utf8.DecodeRuneInString(s[end:])
		end += w
	}
	return s[:end]
}

// unknownArgument is the first, in sorted order, of the arguments that the tool
// does not declare, or "" when there is none.
func unknownArgument(tool mcpgo.Tool, args map[string]any) string {
	var unknown []string
	for name := range args {
		if _, ok := tool.InputSchema.Properties[name]; !ok {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return ""
	}
	sort.Strings(unknown)
	return unknown[0]
}

type toolHandler = func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)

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

	clear, err := optionalBool(args, "clear_assignee")
	if err != nil {
		return err.Error(), true
	}
	switch {
	case clear && (userArg != "" || groupArg != ""):
		return "clear_assignee cannot be combined with an assignee id", true
	case !clear && userArg == "" && groupArg == "":
		return "give assignee_user_id or assignee_group_id, or clear_assignee: true to " +
			"take the ticket off whoever has it", true
	}
	return "", false
}

// noUserIdentityMessage is what a machine credential is told instead.
const noUserIdentityMessage = "this credential has no user identity, so it cannot be recorded as having acted on a ticket"

// viewerOf is the viewer of this call: the one ProtectMCP built for the request
// and requestActor planted, with the door set to mcp. It is never rebuilt here,
// so a request builds one viewer however many checks its tool makes, and what
// the doors record (source channel, audit provenance, page limits) is the door
// this call came through. A context that carries none, which ProtectMCP never
// produces, is the zero Viewer, Anonymous, which may do and see the least.
func viewerOf(ctx context.Context) viewer.Viewer {
	v, _ := authmw.ViewerFrom(ctx)
	return v
}

// resolveTicket is the ticket a tool was told to act on (the argument arg), named by UUID or by
// tracking number in any case, and one the caller may open: the one rule every
// tool that takes a ticket asks (ticket.Service.ByIdentifier and ticket.CanView,
// as REST's requireTicketAccess does). A ticket that is not there and one the
// caller may not open are the same refusal (notFoundFor), or the tool would be
// an oracle for which tracking numbers are real; the error returned is the
// result to give the caller, or a fault for storeErr.
//
// The viewer returned is the one the ticket is reached by: a staff member copied
// on the ticket out of their scope comes back as a requester, with the copy row
// attached (P1). Every tool reads that viewer after the lookup, not the caller's.
func (s *Server) resolveTicket(ctx context.Context, v viewer.Viewer, op string, args map[string]any, arg string) (ticket.Ticket, viewer.Viewer, *mcpgo.CallToolResult, error) {
	raw := str(args, arg)
	if strings.TrimSpace(raw) == "" {
		res, rerr := errResult(arg + " is required")
		return ticket.Ticket{}, v, res, rerr
	}
	// Echoed in "not found: ticket ...", which is plain server text, so what is
	// echoed is bounded: no tracking number or UUID is longer.
	if len(strings.TrimSpace(raw)) > maxIdentifier {
		res, rerr := errResult("invalid " + arg)
		return ticket.Ticket{}, v, res, rerr
	}
	ident := ticket.CanonicalIdentifier(raw)
	t, err := s.tickets.ByIdentifier(ctx, ident)
	if err != nil {
		res, rerr := ticketLookupErr(ctx, op, ident, err)
		return ticket.Ticket{}, v, res, rerr
	}
	acc, err := s.tickets.Access(ctx, v, t)
	if err != nil {
		res, rerr := storeErr(ctx, op, err)
		return ticket.Ticket{}, v, res, rerr
	}
	if !acc.Open {
		res, rerr := errResult(notFoundFor(ident))
		return ticket.Ticket{}, v, res, rerr
	}
	return t, s.tickets.CopyViewer(ctx, v, acc), nil, nil
}

// maxIdentifier is the longest ticket identifier a tool takes (a UUID is 36,
// a tracking number about 15).
const maxIdentifier = 64

// notFoundFor produces the refusal used when the caller may not see a ticket.
//
// It reproduces the store's own not-found text (ticketstore.wrapNotFound)
// character for character, so "this ticket does not exist" and "you may not see
// this ticket" are indistinguishable to the caller. Distinguishing them turns
// get_ticket into an oracle for which tracking numbers are real.
//
// The duplicated format string is the price of internal/mcp not importing a
// database package. TestNotFoundFor_MatchesStoreWording pins the two together.
//
// The identifier is the caller's text in a sentence that is not marked as
// untrusted, so it is echoed only when it has the shape of one (a UUID or a
// tracking number, at most maxIdentifier long); any other text is not repeated.
// A ticket the caller may not see and one that does not exist stay the same
// words either way.
func notFoundFor(id string) string {
	if len(id) > maxIdentifier || !identifierShape.MatchString(id) {
		return "not found: ticket"
	}
	return fmt.Sprintf("not found: ticket %s", id)
}

// identifierShape is a UUID or a tracking number: runs of letters and digits
// joined by single hyphens.
var identifierShape = regexp.MustCompile(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`)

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

	// doors are the doors REST calls too: filing a ticket, replying, following
	// up, listing and viewing. Supplied by the server rather than reimplemented
	// here, because two surfaces deciding the same thing independently is what
	// produced GHSA-2x4f-j4jv-m2cm.
	doors Doors

	// categories serves the Category/Type/Item catalogue. create_ticket needs a
	// category UUID and accepts a type and item; without a way to list them an
	// assistant has no way to discover any of the three. Statuses come from the
	// ticket service this server already holds.
	categories CategoryLister

	// customFields serves list_ticket_fields. Set with WithCustomFields; nil
	// (unit tests only) makes it refuse. create_ticket's custom_fields and
	// get_ticket's values are the doors'.
	customFields CustomFields

	// streamWriteTimeout bounds each write to an SSE stream. A field so tests
	// need not wait it out.
	streamWriteTimeout time.Duration
}

// CustomFields is the slice of the custom field service list_ticket_fields needs.
//
// Every method takes the caller's viewer, which decides what it is shown
// (1.3.0, H3): the rules are customfield.Service's, here and on REST.
type CustomFields interface {
	FormFieldsFor(ctx context.Context, v viewer.Viewer, categoryID uuid.UUID, typeID, itemID *uuid.UUID, archived bool) ([]customfield.FormField, error)
}

// WithCustomFields supplies the custom field service. A method rather than a
// constructor argument for the reason it always was: most callers of New are
// tests that never reach it.
func (s *Server) WithCustomFields(f CustomFields) *Server {
	s.customFields = f
	return s
}

// CategoryLister is the slice of the category service MCP needs. Narrow on
// purpose: this package reads the catalogue and never edits it.
type CategoryLister interface {
	ListCategories(ctx context.Context, activeOnly bool) ([]category.Category, error)
	ListTypes(ctx context.Context, categoryID uuid.UUID, activeOnly bool) ([]category.Type, error)
	ListItems(ctx context.Context, typeID uuid.UUID, activeOnly bool) ([]category.Item, error)
}

// Doors are the doors the tools that file, answer, follow up, list and show
// tickets go through: server.Server's methods of the same names, which REST's
// handlers call too. Each takes the viewer, the one the request carried (see
// viewerOf), and answers already shaped for it. The door decides what the viewer
// may do and say; a tool parses its arguments, calls the door and writes the
// answer.
//
// A ticket passed to AddReply, CreateFollowUp or TicketView is one the tool
// resolved with resolveTicket: the viewer may open it.
type Doors interface {
	CreateTicket(ctx context.Context, v viewer.Viewer, req ticket.CreateRequest) (ticket.CreatedTicket, error)
	AddReply(ctx context.Context, v viewer.Viewer, t ticket.Ticket, req ticket.ReplyRequest) (ticket.ReplyResult, error)
	CreateFollowUp(ctx context.Context, v viewer.Viewer, orig ticket.Ticket) (any, error)
	ListTickets(ctx context.Context, v viewer.Viewer, q url.Values, def ticket.Scope) (ticket.Listing, error)
	TicketView(ctx context.Context, v viewer.Viewer, t ticket.Ticket, withThread bool) (any, error)
}

// deniedDoors is the fallback when no Doors is supplied. Closed, not open: a
// missing door must not mean "everything is allowed" — that is the defect this
// package already shipped once. Every call is a refusal.
type deniedDoors struct{}

func (deniedDoors) CreateTicket(context.Context, viewer.Viewer, ticket.CreateRequest) (ticket.CreatedTicket, error) {
	return ticket.CreatedTicket{}, ticket.ErrForbidden
}

func (deniedDoors) AddReply(context.Context, viewer.Viewer, ticket.Ticket, ticket.ReplyRequest) (ticket.ReplyResult, error) {
	return ticket.ReplyResult{}, ticket.ErrForbidden
}

func (deniedDoors) CreateFollowUp(context.Context, viewer.Viewer, ticket.Ticket) (any, error) {
	return nil, ticket.ErrForbidden
}

func (deniedDoors) ListTickets(context.Context, viewer.Viewer, url.Values, ticket.Scope) (ticket.Listing, error) {
	return ticket.Listing{}, ticket.ErrForbidden
}

func (deniedDoors) TicketView(context.Context, viewer.Viewer, ticket.Ticket, bool) (any, error) {
	return nil, ticket.ErrForbidden
}

// New creates a Server and registers all MCP tools.
//
// The second argument is the doors (a nil one denies everything): they own the
// tracking prefix, the reporter rule, routing and every decision about what the
// caller may do. What a tool list shows a caller, and the instructions an
// initialize answers with, are set here too.
func New(tickets *ticket.Service, doors Doors, categories CategoryLister) *Server {
	if doors == nil {
		doors = deniedDoors{}
	}
	s := &Server{
		tickets:    tickets,
		doors:      doors,
		categories: categories,

		streamWriteTimeout: 30 * time.Second,
	}
	// The tool filter is a method of the server, so the server exists before the
	// MCP server that holds it.
	s.mcp = mcpserver.NewMCPServer("go-help-desk", version.Version,
		mcpserver.WithToolFilter(s.toolFilter),
		mcpserver.WithInstructions(instructions),
	)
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
	sessionIDs := &sseSessionIDs{owners: map[string]sessionOwner{}, open: map[sessionOwner]int{}}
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
			sessionIDs.serveStream(withWriteDeadlines(w, s.streamWriteTimeout), r, sse)
		default:
			sse.ServeHTTP(w, r)
		}
	})
}

// streamWriter gives each write to an SSE stream its own deadline. The server's
// WriteTimeout counts from the request, so it would cut the stream, which carries
// every later answer, 30 seconds after it opened; no deadline at all would let a
// client that stops reading hold it for ever. A failed write cancels the
// request, which ends the stream. SetWriteDeadline errors are ignored: a writer
// that cannot set one keeps the deadline it has.
type streamWriter struct {
	http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
}

// withWriteDeadlines wraps only a writer that can flush: mcp-go refuses to
// stream on one that cannot, and the wrapper must not hide that from it.
func withWriteDeadlines(w http.ResponseWriter, timeout time.Duration) http.ResponseWriter {
	if _, ok := w.(http.Flusher); !ok {
		return w
	}
	return &streamWriter{ResponseWriter: w, rc: http.NewResponseController(w), timeout: timeout}
}

// deadline arms the write deadline and returns the func that clears it again, so
// that none is running while the stream is idle.
func (w *streamWriter) deadline() func() {
	_ = w.rc.SetWriteDeadline(time.Now().Add(w.timeout))
	return func() { _ = w.rc.SetWriteDeadline(time.Time{}) }
}

func (w *streamWriter) Write(b []byte) (int, error) {
	defer w.deadline()()
	return w.ResponseWriter.Write(b)
}

// Flush is what mcp-go requires of a stream's writer.
func (w *streamWriter) Flush() {
	defer w.deadline()()
	_ = w.rc.Flush()
}

func (w *streamWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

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
	// grantID is the MCP connection (zero for every other credential). It is the
	// connection, not the token: two devices of one person are two connections
	// and so two owners with a cap each, and one connection's tokens, which
	// rotate every hour, are one owner and keep the one count.
	grantID uuid.UUID
}

// ownerOf is the zero sessionOwner for a nil actor, which no real actor equals
// (every real one has a user id).
func ownerOf(a *authmw.Actor) sessionOwner {
	if a == nil {
		return sessionOwner{}
	}
	return sessionOwner{userID: a.UserID, apiKeyID: a.APIKeyID, clientID: a.ClientID, machine: a.Machine, grantID: a.ConnectionGrantID}
}

// sseSessionIDs records who opened each SSE stream (#495). mcp-go keys a
// message POST by sessionId alone and authenticates nothing about it, so
// without this any signed-in caller who learns an id can drive another
// person's stream.
//
// It also counts the streams each owner has open, because a stream holds a
// connection, a goroutine and a session until the client hangs up: reserve takes a
// slot and release gives it back.
type sseSessionIDs struct {
	mu     sync.Mutex
	owners map[string]sessionOwner // session id -> who opened it
	open   map[sessionOwner]int    // streams each owner has open, or is opening
}

// MaxSSEStreamsPerActor is how many /mcp/sse streams one actor and credential
// may have open at once, counted per process. A person with an assistant in
// several windows needs a handful; a client that never hangs up needs refusing.
const MaxSSEStreamsPerActor = 5

// reserve takes one of the owner's slots, or reports that there is none. The
// count is read and raised under the same lock, so opens that arrive together
// cannot all find room.
func (ids *sseSessionIDs) reserve(o sessionOwner) bool {
	ids.mu.Lock()
	defer ids.mu.Unlock()
	if ids.open[o] >= MaxSSEStreamsPerActor {
		return false
	}
	ids.open[o]++
	return true
}

// release gives back a slot reserve took. An owner with none open has no entry.
func (ids *sseSessionIDs) release(o sessionOwner) {
	ids.mu.Lock()
	defer ids.mu.Unlock()
	if ids.open[o] <= 1 {
		delete(ids.open, o)
		return
	}
	ids.open[o]--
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

// serveStream runs one stream for as long as it lasts. The slot is taken before
// anything else, so that a refused open costs nothing, and is given back by its
// own defer: generate may never have run (a client that cannot be streamed to,
// a registration that failed), and then there is no session id to delete.
func (ids *sseSessionIDs) serveStream(w http.ResponseWriter, r *http.Request, sse *mcpserver.SSEServer) {
	owner := ownerOf(authmw.GetActor(r))
	if !ids.reserve(owner) {
		apierr.Write(w, http.StatusTooManyRequests, "too_many_streams",
			fmt.Sprintf("this credential already has %d MCP streams open; close one and try again", MaxSSEStreamsPerActor))
		return
	}
	defer ids.release(owner)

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

// newTool is a tool with what every tool carries: its annotations (toolHints) and
// a schema that forbids an argument it does not declare.
func newTool(name string, opts ...mcpgo.ToolOption) mcpgo.Tool {
	if h, ok := toolHints[name]; ok {
		opts = append(opts,
			mcpgo.WithReadOnlyHintAnnotation(h.readOnly),
			mcpgo.WithDestructiveHintAnnotation(h.destructive),
			mcpgo.WithIdempotentHintAnnotation(h.idempotent),
			mcpgo.WithOpenWorldHintAnnotation(h.openWorld),
		)
	}
	return mcpgo.NewTool(name, append(opts, mcpgo.WithSchemaAdditionalProperties(false))...)
}

// addTool registers a tool behind scoped, with the scope the capability package
// names for it (a tool with none is one no machine credential may call).
func (s *Server) addTool(tool mcpgo.Tool, h toolHandler) {
	s.mcp.AddTool(tool, scoped(tool, capability.ToolScopes[tool.Name], h))
}

func (s *Server) registerTools() {
	s.addTool(newTool(
		"get_ticket",
		mcpgo.WithDescription("Get a ticket by its UUID or tracking number (e.g. GHD-2026-000001), including its replies and linked tickets. Who may call it: any signed-in user, for a ticket they may open."),
		mcpgo.WithString("id", mcpgo.Required(), mcpgo.Description("Ticket UUID or tracking number")),
		mcpgo.WithBoolean("include_replies", mcpgo.Description("Include the reply thread and linked tickets (default true)")),
	), s.handleGetTicket)

	s.addTool(newTool(
		"list_attachments",
		mcpgo.WithDescription("List the files attached to a ticket: name, type, size, hash, and the scan result. "+
			"quarantined is true when the scanner identified the file as malicious (virus_name says what it found); "+
			"mismatch is true when the content contradicts the file's name, and null when the file was never inspected. "+
			"Metadata only: file contents are download-only in the web interface, and no reputation lookup is made. "+
			"Who may call it: any signed-in user, for a ticket they may open."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID or tracking number")),
	), s.handleListAttachments)

	s.addTool(newTool(
		"create_ticket",
		mcpgo.WithDescription("Open a new help desk ticket. A requester files for themselves, and anything their form does not offer (a priority other than medium, a type or item they are not shown) is left out and listed under warnings. Who may call it: any signed-in user. Who is mailed: you are sent no receipt when you file your own ticket; the person you file it for is mailed a receipt (a guest is mailed a link to the ticket while email is set up; with email off nobody is mailed and the result lists the warning reporter_email no_link_sent); and when routing assigns the new ticket, the group or person it goes to is mailed under the usual notification rules."),
		mcpgo.WithString("subject", mcpgo.Required(), mcpgo.Description("Short summary")),
		mcpgo.WithString("description", mcpgo.Required(), mcpgo.Description("Full description. Rendered as Markdown (CommonMark plus GitHub tables, strikethrough and autolinks; no images, no raw HTML). Escape characters you mean literally (\\*, \\#, \\_). Pass format: \"plain\" to store plain text instead.")),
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
		mcpgo.WithString("reporter_user_id", mcpgo.Description("Staff and administrators only: reporter user UUID (defaults to the authenticated caller). Not with reporter_email.")),
		// reporter_email is how a key files for someone it cannot look up
		// (#290): there is no user lookup for machine credentials. The server
		// resolves it, the same way REST's reporter_email does.
		mcpgo.WithString("reporter_email", mcpgo.Description("Staff and administrators only: email address of the person the ticket is for. Files for their account if one exists, otherwise as a guest ticket (while email is set up guest submission must be on and the guest is emailed a link; while email is off it is filed with no link and the result warns no_link_sent). guest_name is always required with reporter_email, whether or not the address has an account. Each attempt that passes validation uses one of 40 an hour per staff member. Not with reporter_user_id.")),
		mcpgo.WithString("guest_name", mcpgo.Description("With reporter_email: the name. Required, whether or not the address has an account (ignored for an account).")),
		mcpgo.WithString("guest_phone", mcpgo.Description("With reporter_email and no account behind it: the guest's phone (optional).")),
		mcpgo.WithObject("custom_fields", mcpgo.Description("Custom field values: an object of field id to a string value, the ids and the options from list_ticket_fields. A field the category requires must have a value, or the ticket is refused and nothing is created. For any other field, a value that is not accepted is dropped and listed under warnings in the result.")),
		mcpgo.WithString("idempotency_key", mcpgo.Description("Optional. A value you choose (1 to 128 visible ASCII characters; a random UUID will do) that makes a retry of this call safe: a second call with the same key and the same arguments, within 24 hours, returns what the first one made (with replayed: true) and files nothing. The same key with different arguments is refused.")),
	), s.handleCreateTicket)

	s.addTool(newTool(
		"add_reply",
		mcpgo.WithDescription("Add a reply to a ticket the caller can open. A public reply emails the requester (a requester's own reply emails them a receipt); an internal note does not. A requester's reply on a Resolved ticket reopens it. Who may call it: any signed-in user, on a ticket they may open (a requester may post public replies only)."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID or tracking number")),
		mcpgo.WithString("body", mcpgo.Required(), mcpgo.Description("Reply body. Rendered as Markdown (CommonMark plus GitHub tables, strikethrough and autolinks; no images, no raw HTML). Escape characters you mean literally (\\*, \\#, \\_). Pass format: \"plain\" to store plain text instead.")),
		mcpgo.WithString("format", mcpgo.Description("How body is shown: markdown (default) or plain"), mcpgo.Enum("plain", "markdown")),
		mcpgo.WithBoolean("internal", mcpgo.Description("Internal note, not visible to the reporter (staff and administrators only; default false)")),
		mcpgo.WithString("idempotency_key", mcpgo.Description("Optional. A value you choose (1 to 128 visible ASCII characters; a random UUID will do) that makes a retry of this call safe: a second call with the same key and the same arguments, within 24 hours, returns what the first one made (with replayed: true) and sends nothing. The same key with different arguments is refused.")),
		// No author parameter: the author is the authenticated caller.
	), s.handleAddReply)

	s.addTool(newTool(
		"list_tickets",
		mcpgo.WithDescription("List tickets the caller may see, with optional filters. Filters combine with AND and can only narrow what the caller may already see; "+
			"the values of one list-valued filter are ORed. scope picks a queue (default visible, every ticket the caller may see) and held_by who holds the ticket. An argument of the wrong type, an unknown value, or an unknown sort or order is refused, not ignored. "+
			"A requester may use only the filters marked as open to them, and is refused the others. "+
			"Without sort, a search with q is ranked by relevance and everything else is newest first. "+
			"Each ticket is a summary without its description unless include_description is true. "+
			"Who may call it: any signed-in user (a requester is listed their own tickets only)."),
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
		mcpgo.WithBoolean("include_description", mcpgo.Description("Include each ticket's description, which can be long (default false: a summary without it; get_ticket always has it)")),
		mcpgo.WithNumber("limit", mcpgo.Description("Max results, 1-100 (default 20)")),
		mcpgo.WithNumber("offset", mcpgo.Description("Pagination offset")),
	), s.handleListTickets)

	s.addTool(newTool(
		"assign_ticket",
		mcpgo.WithDescription("Assign a ticket to a user or group, or take it off whoever has it. Who may call it: staff and administrators only; a requester is refused. Who is mailed is decided by the help desk's notification rules, as for the same change in the web interface."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID or tracking number")),
		mcpgo.WithString("assignee_user_id", mcpgo.Description("User UUID to assign to")),
		mcpgo.WithString("assignee_group_id", mcpgo.Description("Group UUID to assign to. An archived group cannot be given a ticket")),
		mcpgo.WithBoolean("clear_assignee", mcpgo.Description(
			"Take the ticket off whoever has it. Required to unassign: omitting "+
				"both ids is refused rather than treated as unassigning, because "+
				"that silently took tickets off the people working them.")),
		// No actor parameter: the actor is the authenticated caller.
	), s.handleAssignTicket)

	s.addTool(newTool(
		"update_ticket_status",
		mcpgo.WithDescription("Move a ticket to a different status. Moving a ticket OUT of Closed depends on the instance setting closed_reopen_policy (off by default, so refused; it can allow admins, or staff and admins): the result says whether reopening is disabled or restricted. A requester can never. To continue the work on a closed ticket either way, use create_follow_up. Who may call it: staff and administrators only; a requester is refused. Who is mailed is decided by the help desk's notification rules, as for the same change in the web interface."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("Ticket UUID or tracking number")),
		mcpgo.WithString("status_id", mcpgo.Required(), mcpgo.Description("Target status UUID (see list_statuses)")),
	), s.handleUpdateTicketStatus)

	s.addTool(newTool(
		"create_follow_up",
		mcpgo.WithDescription("Open a NEW ticket that continues a closed one, linked back to it. "+
			"A closed ticket is terminal by default (an instance setting can let admins, or staff and admins, reopen it), so this is the way forward from one in every mode. "+
			"Copies the subject, description, category/type/item, priority, requester and custom field values (every field that still accepts its value; best-effort, after the ticket is filed); "+
			"not the replies, attachments or history. The new ticket starts open; "+
			"the closed one is left as it was. Only works on a closed ticket. A requester may continue their own closed ticket, once. "+
			"Who may call it: any signed-in user (staff and administrators for any closed ticket they may open). Who is mailed is decided by the help desk's notification rules, as for a ticket opened in the web interface."),
		mcpgo.WithString("ticket_id", mcpgo.Required(), mcpgo.Description("UUID or tracking number of the CLOSED ticket to continue")),
	), s.handleCreateFollowUp)

	s.addTool(newTool(
		"list_categories",
		mcpgo.WithDescription("List the Category/Type/Item catalogue used when opening a ticket. Each entry has a description (plain text, empty when none) saying what belongs under it. Who may call it: any signed-in user."),
		mcpgo.WithBoolean("include_inactive", mcpgo.Description("Include retired entries (default false)")),
	), s.handleListCategories)

	s.addTool(newTool(
		"list_ticket_fields",
		mcpgo.WithDescription("List the custom fields the new-ticket form shows for a category, and a type and item under it: the fields create_ticket's custom_fields takes. Each has an id, a name, a type (text, textarea, number or select), its options for a select, and whether it is required. Who may call it: any signed-in user."),
		mcpgo.WithString("category_id", mcpgo.Required(), mcpgo.Description("Category UUID (see list_categories)")),
		mcpgo.WithString("type_id", mcpgo.Description("Type UUID, to include the fields attached to the type")),
		mcpgo.WithString("item_id", mcpgo.Description("Item UUID, to include the fields attached to the item")),
	), s.handleListTicketFields)

	s.addTool(newTool(
		"list_statuses",
		mcpgo.WithDescription("List the ticket statuses this instance defines, each with the number of tickets in it that the caller may see. Who may call it: any signed-in user."),
	), s.handleListStatuses)
}

func (s *Server) handleGetTicket(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	args := req.GetArguments()
	include, err := optionalBool(args, "include_replies")
	if err != nil {
		return errResult(err.Error())
	}
	v := viewerOf(ctx)
	t, v, refused, err := s.resolveTicket(ctx, v, "get ticket", args, "id")
	if refused != nil || err != nil {
		return refused, err
	}

	// The view door with its thread, always: the custom field values are the
	// caller's whether or not the replies are asked for (as they always were for
	// staff), and the thread is cut afterwards.
	out, err := s.doors.TicketView(ctx, v, t, true)
	if err != nil {
		return storeErr(ctx, "get ticket", err)
	}
	if _, given := args["include_replies"].(bool); given && !include {
		if out, err = without(out, "replies", "links"); err != nil {
			return storeErr(ctx, "get ticket", err)
		}
	}
	return jsonResult(ctx, out)
}

// without is x, which must encode as a JSON object, less the named members.
func without(x any, members ...string) (any, error) {
	b, err := json.Marshal(x)
	if err != nil {
		return nil, fmt.Errorf("encoding the ticket: %w", err)
	}
	var o map[string]json.RawMessage
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, fmt.Errorf("decoding the ticket: %w", err)
	}
	for _, m := range members {
		delete(o, m)
	}
	return o, nil
}

func (s *Server) handleListAttachments(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	v := viewerOf(ctx)
	// The capability table first, as the REST attachment list asks it.
	if err := capability.Require(v, capability.TicketAttachmentsRead); err != nil {
		return storeErr(ctx, "list attachments", err)
	}
	t, v, refused, err := s.resolveTicket(ctx, v, "list attachments", req.GetArguments(), "ticket_id")
	if refused != nil || err != nil {
		return refused, err
	}
	if err := capability.Require(v, capability.TicketAttachmentsRead); err != nil {
		return storeErr(ctx, "list attachments", err)
	}
	atts, err := s.tickets.ListAttachments(ctx, t.ID)
	if err != nil {
		return storeErr(ctx, "list attachments", err)
	}
	// The same keys as GET /tickets/{id}/attachments, from the one function
	// (ticket.AttachmentsFor): StoragePath is never on the wire, and a requester
	// is not sent the paid verdict or the ticket id.
	return jsonResult(ctx, ticket.AttachmentsFor(v, atts))
}

// optionalBool reads an argument that is a boolean or is left out (absent and
// JSON null are the same). A value of any other type is refused: `"internal":
// "true"` read as absent is a public reply, mailed to the requester.
func optionalBool(args map[string]any, name string) (bool, error) {
	switch v := args[name].(type) {
	case nil:
		return false, nil
	case bool:
		return v, nil
	}
	return false, fmt.Errorf("invalid %s", name)
}

// optionalStrings is optionalString for several arguments, in the order named; it
// stops at the first one that is not a string.
func optionalStrings(args map[string]any, names ...string) ([]string, error) {
	out := make([]string, len(names))
	for i, name := range names {
		var err error
		if out[i], err = optionalString(args, name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// optionalString reads an argument that is a string or is left out. Any other
// type is refused rather than read as absent.
func optionalString(args map[string]any, name string) (string, error) {
	switch v := args[name].(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	}
	return "", fmt.Errorf("invalid %s", name)
}

// optionalID reads an argument that is a UUID or is left out. A value that is
// not one is refused rather than dropped: quietly filing the ticket in the wrong
// place is worse than saying so.
func optionalID(args map[string]any, name string) (*uuid.UUID, error) {
	raw, present := args[name]
	if !present || raw == nil {
		return nil, nil
	}
	str, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("invalid %s", name)
	}
	if str == "" {
		return nil, nil
	}
	id, err := uuid.Parse(str)
	if err != nil {
		return nil, fmt.Errorf("invalid %s", name)
	}
	return &id, nil
}

// handleCreateTicket parses the arguments into a ticket.CreateRequest and calls
// the create door. What the caller may set, who the ticket may be for, the
// custom field rules, the routing and the answer's shape are the door's, the
// same as REST's.
func (s *Server) handleCreateTicket(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	args := req.GetArguments()
	format, err := mcpTextFormat(args)
	if err != nil {
		return errResult(err.Error())
	}
	// A priority that is not a string is refused, not read as the default: the
	// caller asked for something and would be told nothing.
	priority, err := optionalString(args, "priority")
	if err != nil {
		return errResult(err.Error())
	}
	text, err := optionalStrings(args, "subject", "description", "guest_name", "guest_phone")
	if err != nil {
		return errResult(err.Error())
	}
	cr := ticket.CreateRequest{
		Subject:           text[0],
		Description:       text[1],
		DescriptionFormat: format,
		Priority:          priority,
		GuestName:         text[2],
		GuestPhone:        text[3],
	}
	// A channel is recorded from how the ticket arrived (#130), never chosen:
	// source_channel is not a property of this tool, so one that is sent is the
	// unknown argument scoped refuses before this handler runs.
	// A missing category is the door's refusal ("category_id is required"); one
	// that is not an id is this tool's.
	cat, err := optionalID(args, "category_id")
	if err != nil {
		return errResult(err.Error())
	}
	if cat != nil {
		cr.CategoryID = *cat
	}
	for _, p := range []struct {
		name string
		dst  **uuid.UUID
	}{{"type_id", &cr.TypeID}, {"item_id", &cr.ItemID}, {"reporter_user_id", &cr.ReporterUserID}} {
		if *p.dst, err = optionalID(args, p.name); err != nil {
			return errResult(err.Error())
		}
	}
	if v, present := args["reporter_email"]; present {
		email, isString := v.(string)
		if !isString {
			return errResult("reporter_email must be a string")
		}
		cr.ReporterEmail = &email
	}
	if cr.CustomFields, err = customFieldArgs(args); err != nil {
		return errResult(err.Error())
	}
	if cr.Key, err = idempotencyKeyArg(args, ticket.ScopeMCPCreate, uuid.Nil); err != nil {
		return errResult(err.Error())
	}

	created, err := s.doors.CreateTicket(ctx, viewerOf(ctx), cr)
	if errors.Is(err, ticket.ErrNotFound) {
		// A replayed key whose ticket the caller may no longer see: REST's 404.
		return errResult(notFoundFor(""))
	}
	if err != nil {
		// No refund of the reporter_email unit, whatever failed: see
		// Server.ResolveOnBehalf.
		return storeErr(ctx, "create ticket", err)
	}
	return jsonResult(ctx, replayedAnswer(created, created.Replayed))
}

// idempotencyKeyArg reads the idempotency_key argument of create_ticket and
// add_reply and hashes the call: nil when the argument is absent or null. A value
// that is not a string is refused as every argument of the wrong type is, and a
// string that is not 1 to 128 visible ASCII characters in the words REST answers
// with (ticket.ErrInvalidIdempotencyKey). The hash covers the other arguments as
// they were sent, and ticketID for a reply (the ticket the call resolved; its
// ticket_id argument is left out, since a UUID and a tracking number name one
// ticket), and not the key.
func idempotencyKeyArg(args map[string]any, scope string, ticketID uuid.UUID) (*ticket.RequestKey, error) {
	key, err := optionalString(args, "idempotency_key")
	if err != nil {
		return nil, err
	}
	if _, given := args["idempotency_key"]; !given || args["idempotency_key"] == nil {
		return nil, nil
	}
	if !ticket.ValidIdempotencyKey(key) {
		return nil, ticket.ErrInvalidIdempotencyKey
	}
	rest := make(map[string]any, len(args))
	for k, v := range args {
		if k != "idempotency_key" && !(ticketID != uuid.Nil && k == "ticket_id") {
			rest[k] = v
		}
	}
	rk, err := ticket.NewRequestKey(scope, key, ticketID, rest)
	if err != nil {
		return nil, fmt.Errorf("hashing the arguments: %w", err)
	}
	return &rk, nil
}

// replayedAnswer is v, with "replayed": true among its members when the answer
// is a replay of an earlier call with the same idempotency_key, and v itself
// when it is not. A v that does not encode as an object is left as it is: the
// answer's own encoding reports that.
func replayedAnswer(v any, replayed bool) any {
	if !replayed {
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var members map[string]json.RawMessage
	if json.Unmarshal(b, &members) != nil {
		return v
	}
	members["replayed"] = json.RawMessage("true")
	return members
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
	typeID, err := optionalID(args, "type_id")
	if err != nil {
		return errResult(err.Error())
	}
	itemID, err := optionalID(args, "item_id")
	if err != nil {
		return errResult(err.Error())
	}
	// What the new-ticket form offers this caller (customfield.FormFieldsFor: the
	// levels they see, nothing under an archived node for a requester). The
	// archived question is the ticket service's, as on REST.
	v := viewerOf(ctx)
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
	return jsonResult(ctx, out)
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
	// null is refused as it always was; any other type is not a format at all.
	if v == nil {
		return ticket.ParseTextFormat("")
	}
	s, ok := v.(string)
	if !ok {
		return "", errors.New("invalid format")
	}
	return ticket.ParseTextFormat(s)
}

// handleAddReply parses a ticket.ReplyRequest and calls the reply door with the
// ticket the caller resolved. Saying it as an internal note is asked of the
// capability table before the lookup (a requester gets the same refusal for any
// id). Who may reply, whom it mails, the reopen of a Resolved ticket and the
// answer's shape are the door's.
// There is no notify_customer argument: a reply over MCP is a public reply, which
// mails the requester, or an internal note, which mails nobody.
func (s *Server) handleAddReply(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	args := req.GetArguments()
	internal, err := optionalBool(args, "internal")
	if err != nil {
		return errResult(err.Error())
	}
	v := viewerOf(ctx)
	// An internal note is staff's, asked before the ticket is looked up, as
	// assign_ticket and update_ticket_status ask theirs: the answer depends on the
	// caller alone, so it names no ticket. The reply door asks again.
	if internal {
		if err := capability.Require(v, capability.TicketReplyInternal); err != nil {
			return storeErr(ctx, "add reply", err)
		}
	}
	format, err := mcpTextFormat(args)
	if err != nil {
		return errResult(err.Error())
	}
	body, err := optionalString(args, "body")
	if err != nil {
		return errResult(err.Error())
	}
	// The key's form is refused before the ticket is looked up, as a malformed
	// argument is.
	if _, err := idempotencyKeyArg(args, ticket.ScopeMCPReply, uuid.Nil); err != nil {
		return errResult(err.Error())
	}
	// The viewer the ticket is reached by replaces the caller's (a copy row, P1),
	// as HEAD's resolveTicket returns it; the internal check above stays first (#730).
	t, v, refused, err := s.resolveTicket(ctx, v, "add reply", args, "ticket_id")
	if refused != nil || err != nil {
		return refused, err
	}
	// Hashed once the ticket is known: its id, not the spelling the caller used.
	key, err := idempotencyKeyArg(args, ticket.ScopeMCPReply, t.ID)
	if err != nil {
		return errResult(err.Error())
	}
	res, err := s.doors.AddReply(ctx, v, t, ticket.ReplyRequest{Body: body, Format: format, Internal: internal, Key: key})
	if err != nil {
		return storeErr(ctx, "add reply", err)
	}
	return jsonResult(ctx, replayedAnswer(res, res.Replayed))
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
// takes, so that the one parser the list door runs (ticket.ParseListFilter, and
// pageValues for the page) reads both surfaces and the two cannot disagree about
// what a filter means. Which of them the caller may use, the queue, the SLA
// setting and the page limits are the door's.
//
// The checks made here are of an argument's type, which has no query-string
// form: a value of the wrong type is refused, never skipped, because skipping a
// filter the caller meant would return more than they asked to narrow to.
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
	// A scope that is not a string, or is empty, is refused in this tool's words
	// (an empty one is the owner's decision: this tool never skips an argument).
	// An unknown one is the door's.
	if v, present := args["scope"]; present && v != nil {
		sc, ok := v.(string)
		if !ok || strings.TrimSpace(sc) == "" {
			return nil, badListArg("scope")
		}
		q.Set("scope", sc)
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
	// limit and offset are numbers, written as the integer they are so that the
	// page parser REST uses refuses what it refuses (20.5, 0, -1) in its words.
	for _, key := range []string{"limit", "offset"} {
		switch n := args[key].(type) {
		case nil:
		case float64:
			q.Set(key, strconv.FormatFloat(n, 'f', -1, 64))
		default:
			return nil, badListArg(key)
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
			// The wording this tool has always used for a priority it does not know.
			if p.arg == "priority" && v != "" && !ticket.Priority(v).Valid() {
				return nil, fmt.Errorf("%w: priority must be one of: critical, high, medium, low", ticket.ErrValidation)
			}
			if _, dup := seen[value{p.param, v}]; !dup {
				seen[value{p.param, v}] = struct{}{}
				q[p.param] = append(q[p.param], v)
			}
		}
	}
	return q, nil
}

// handleListTickets turns the arguments into a query and calls the list door,
// which refuses what the caller may not ask for, resolves the queue and pages by
// this surface's limits (20 by default, 100 at most: the viewer's door is mcp).
// An absent scope is visible, which is what this tool has always listed.
func (s *Server) handleListTickets(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	args := req.GetArguments()
	q, err := listQuery(args)
	if err != nil {
		return storeErr(ctx, "list tickets", err)
	}
	// Each ticket is a summary unless the description is asked for: it can run to
	// 50,000 bytes, a hundred a page. A tool-level cut after the door, not a
	// filter the door knows.
	withDescription, err := optionalBool(args, "include_description")
	if err != nil {
		return errResult(err.Error())
	}
	v := viewerOf(ctx)
	list, err := s.doors.ListTickets(ctx, v, q, ticket.ScopeVisible)
	if err != nil {
		return storeErr(ctx, "list tickets", err)
	}
	tickets := list.Tickets
	if !withDescription {
		tickets = summaries(tickets)
	}
	if !list.Filter.SearchReplies {
		return shapedList(ctx, v, tickets, withDescription)
	}

	// Excerpts only when the replies were searched: a page chosen without them
	// must not look as if it had been.
	type listed struct {
		ticket.Ticket
		ReplyMatch *ticket.ReplyMatch `json:"reply_match,omitempty"`
	}
	out := make([]listed, len(tickets))
	for i, tk := range tickets {
		out[i].Ticket = tk
		if m, ok := list.Matches[tk.ID]; ok {
			out[i].ReplyMatch = &m
		}
	}
	result, err := shapedList(ctx, v, out, withDescription)
	if err != nil || result.IsError {
		return result, err
	}
	// A second block, not a new shape for the first: the list stays the JSON
	// array every client already reads.
	if note := repliesNote(list.Replies); note != "" {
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
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	v := viewerOf(ctx)
	// Whether the caller may assign at all is the capability table's, asked before
	// anything of the request is read: a requester is refused whatever they send.
	if err := capability.Require(v, capability.TicketAssign); err != nil {
		return storeErr(ctx, "assign ticket", err)
	}
	if _, ok := ticket.ActorOf(v); !ok {
		return errResult(noUserIdentityMessage)
	}
	args := req.GetArguments()
	existing, v, refused, err := s.resolveTicket(ctx, v, "assign ticket", args, "ticket_id")
	if refused != nil || err != nil {
		return refused, err
	}
	// The table again, as the viewer the ticket is reached by: a copy is a requester.
	if err := capability.Require(v, capability.TicketAssign); err != nil {
		return storeErr(ctx, "assign ticket", err)
	}
	actor, ok := ticket.ActorOf(v)
	if !ok {
		return errResult(noUserIdentityMessage)
	}
	tid := existing.ID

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
	if raw, _ := args["assignee_user_id"].(string); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return errResult("assignee_user_id is not a valid id")
		}
		assigneeUserID = &id
	}
	if raw, _ := args["assignee_group_id"].(string); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return errResult("assignee_group_id is not a valid id")
		}
		assigneeGroupID = &id
	}

	t, err := s.tickets.Assign(ctx, tid, assigneeUserID, assigneeGroupID, actor)
	if err != nil {
		return storeErr(ctx, "assign ticket", err)
	}
	return shaped(ctx, v, t)
}

func (s *Server) handleUpdateTicketStatus(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	v := viewerOf(ctx)
	if err := capability.Require(v, capability.TicketStatus); err != nil {
		return storeErr(ctx, "update ticket status", err)
	}
	if _, ok := ticket.ActorOf(v); !ok {
		return errResult(noUserIdentityMessage)
	}
	args := req.GetArguments()
	statusID, err := uuid.Parse(str(args, "status_id"))
	if err != nil {
		return errResult("invalid status_id")
	}
	existing, v, refused, err := s.resolveTicket(ctx, v, "update ticket status", args, "ticket_id")
	if refused != nil || err != nil {
		return refused, err
	}
	if err := capability.Require(v, capability.TicketStatus); err != nil {
		return storeErr(ctx, "update ticket status", err)
	}
	actor, ok := ticket.ActorOf(v)
	if !ok {
		return errResult(noUserIdentityMessage)
	}

	// UpdateStatus enforces which transitions the role may make; passing the
	// caller's real role is what makes that check mean anything.
	t, err := s.tickets.UpdateStatus(ctx, existing.ID, statusID, actor)
	if err != nil {
		return storeErr(ctx, "update ticket status", err)
	}
	return shaped(ctx, v, t)
}

// handleCreateFollowUp is create_follow_up (#349): the follow-up door, for the
// closed ticket the caller resolved. Who may (staff and administrators, and a
// requester for their own ticket), what is copied and the link back are the
// door's and the ticket service's, shared with POST /tickets/{id}/follow-up.
func (s *Server) handleCreateFollowUp(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	v := viewerOf(ctx)
	orig, v, refused, err := s.resolveTicket(ctx, v, "create follow-up", req.GetArguments(), "ticket_id")
	if refused != nil || err != nil {
		return refused, err
	}
	out, err := s.doors.CreateFollowUp(ctx, v, orig)
	if errors.Is(err, ticket.ErrNotFound) {
		// The door's answer for a caller the copy view may not follow up: REST's 404.
		return errResult(notFoundFor(orig.ID.String()))
	}
	if err != nil {
		return storeErr(ctx, "create follow-up", err)
	}
	return jsonResult(ctx, out)
}

// handleListCategories returns the Category/Type/Item tree as the caller sees
// it: nested rather than three separate tools because a caller opening a ticket
// needs all three tiers, and one round trip beats N. The tree is
// catalogue.TreeFor, the function the REST catalogue calls with the same
// viewer's levels.
func (s *Server) handleListCategories(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	includeInactive, err := optionalBool(req.GetArguments(), "include_inactive")
	if err != nil {
		return errResult(err.Error())
	}
	if s.categories == nil {
		return errResult("category catalogue is not available")
	}
	v := viewerOf(ctx)
	// Retired entries are for staff and admin only, as on REST: anyone else gets
	// active entries whatever they ask for, rather than an error that would say
	// there is something to see. Only the levels this caller may see (#711): a
	// requester gets categories and types, and items only while registered users
	// are shown them.
	out, err := catalogue.TreeFor(ctx, s.categories, v.Levels, v.IsStaff(), catalogue.TreeOpts{IncludeInactive: includeInactive})
	if err != nil {
		return storeErr(ctx, "list categories", err)
	}
	return jsonResult(ctx, out)
}

func (s *Server) handleListStatuses(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if actorFrom(ctx) == nil {
		return errResult(noActorMessage)
	}
	// Counted for the caller exactly as GET /statuses counts (it was always 0
	// here before 1.3.0).
	statuses, err := s.tickets.StatusesWithCounts(ctx, viewerOf(ctx))
	if err != nil {
		return storeErr(ctx, "list statuses", err)
	}
	return jsonResult(ctx, statuses)
}

// str reads a string argument, returning "" when absent or the wrong type.
func str(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

// summaries is the page without its descriptions, as a copy. A summary is never
// given the description, so it is not carried through the marshalling just to be
// dropped (50,000 bytes a row, a hundred rows).
func summaries(in []ticket.Ticket) []ticket.Ticket {
	out := make([]ticket.Ticket, len(in))
	copy(out, in)
	for i := range out {
		out[i].Description = ""
	}
	return out
}

// shaped is the exit point for a tool that returns tickets the doors did not
// shape: the same allowed list as the HTTP views (ticket.FilterForViewer), so a
// requester over MCP is shown what a requester over HTTP is shown.
func shaped(ctx context.Context, v viewer.Viewer, x any) (*mcpgo.CallToolResult, error) {
	filtered, err := ticket.FilterForViewer(v, x)
	if err != nil {
		slog.ErrorContext(ctx, "mcp ticket could not be encoded", "error", err)
		markFault(ctx)
		return errResult("could not encode the ticket")
	}
	return jsonResult(ctx, filtered)
}

// shapedList is shaped for a list of tickets, as summaries unless
// withDescription: the description is left out of each row, after the viewer's
// keys are applied. The caller has already blanked it (summaries), so none is
// marshalled to be thrown away; leaving the member out is the safeguard.
func shapedList(ctx context.Context, v viewer.Viewer, x any, withDescription bool) (*mcpgo.CallToolResult, error) {
	filtered, err := ticket.FilterForViewer(v, x)
	if err != nil {
		slog.ErrorContext(ctx, "mcp ticket could not be encoded", "error", err)
		markFault(ctx)
		return errResult("could not encode the ticket")
	}
	var drop map[string]bool
	if !withDescription {
		drop = map[string]bool{"description": true}
	}
	return answer(ctx, filtered, drop)
}

// jsonResult is an answer: the value as JSON, with the text people wrote marked
// as untrusted (see untrusted.go). A refusal is not one: errResult is a plain
// sentence the server wrote.
func jsonResult(ctx context.Context, v any) (*mcpgo.CallToolResult, error) {
	return answer(ctx, v, nil)
}

// answer marshals v, marks the text in it and leaves out the members drop names
// from each row of a list (see rewrite). A failure here is the server's, and
// the caller is told no more than that: the detail is logged, as storeErr does.
func answer(ctx context.Context, v any, drop map[string]bool) (*mcpgo.CallToolResult, error) {
	b, err := json.Marshal(v)
	var text string
	if err == nil {
		text, err = rewriteText(b, drop)
	}
	if err != nil {
		slog.ErrorContext(ctx, "mcp answer could not be serialised", "error", err)
		markFault(ctx)
		return errResult("internal error")
	}
	return mcpgo.NewToolResultText(text), nil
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
	if errors.Is(err, ticket.ErrValidation) || errors.Is(err, customfield.ErrValidation) {
		return errResult(err.Error())
	}
	// What the capability table refuses (a requester assigning, a viewer the
	// table does not let through): the cell's own words, ours and written for the
	// caller, or the sentence REST answers a refusal without words with.
	if errors.Is(err, capability.ErrSessionRequired) || errors.Is(err, capability.ErrForbidden) {
		msg := forbiddenMessage
		if errors.Is(err, capability.ErrSessionRequired) {
			msg = authmw.SessionRequiredMessage
		}
		var r capability.Refusal
		if errors.As(err, &r) && r.Msg != "" {
			msg = r.Msg
		}
		return errResult(msg)
	}
	// What the field rules refuse the caller (customfield.Forbidden): its words
	// were written for the caller.
	if errors.Is(err, customfield.ErrForbidden) {
		return errResult(err.Error())
	}
	// A refusal that carries its own words: filing for somebody the picker will
	// not offer or past the hourly budget (*server.OnBehalfError), a credential
	// with no account behind it (server.ErrNoUserIdentity), a ticket filed without
	// a required value (*server.FiledIncompleteError). The package names none of
	// them, so it does not import server.
	var refusal interface{ Refusal() string }
	if errors.As(err, &refusal) {
		return errResult(refusal.Refusal())
	}
	// A listing the caller may not ask for (a filter outside a requester's
	// view, free-text requester search without the scope, a group they are not
	// in). Its text is the wording REST answers with, and like a validation
	// refusal it is about what the caller sent. Whether REST says 400, 403 or
	// insufficient_scope is its Kind; a tool has the words only.
	var fe *ticket.FilterError
	if errors.As(err, &fe) {
		return errResult(fe.Msg)
	}
	// A list stopped at its time limit: REST's 503 list_timeout, in its words.
	if errors.Is(err, ticket.ErrListTimeout) {
		return errResult(ticket.ErrListTimeout.Error())
	}
	// A closed ticket's refusals say so, and say where to go instead (#349).
	// Like a validation refusal they are about the ticket the caller already
	// holds and can act on, and "update ticket status failed" sends an agent
	// retrying a move that can never succeed.
	if errors.Is(err, ticket.ErrClosed) || errors.Is(err, ticket.ErrNotClosed) {
		return errResult(err.Error())
	}
	// A requester's second follow-up of one closed ticket, in REST's words (a
	// 409 there).
	if errors.Is(err, ticket.ErrFollowUpExists) {
		return errResult("this ticket already has a follow-up")
	}
	// A requester's reply on a Resolved ticket past the reopen window: the
	// ticket's state, not the caller's permissions.
	if errors.Is(err, ticket.ErrReopenWindowClosed) {
		return errResult(ticket.ErrReopenWindowClosed.Error())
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
		return errResult(forbiddenMessage)
	}
	// A COMMIT that failed may have saved the change: the words say look before
	// repeating, as REST's outcome_unknown does (handleError; the two change
	// together). It stays a fault, so the call's log line says "error".
	if errors.Is(err, ticket.ErrCommitUnknown) {
		slog.ErrorContext(ctx, "mcp tool commit outcome unknown", "op", op, "error", err)
		markFault(ctx)
		return errResult(op + ": the change may have been saved; check before trying again")
	}
	slog.ErrorContext(ctx, "mcp tool failed", "op", op, "error", err)
	markFault(ctx)
	return errResult(op + " failed")
}

// forbiddenMessage is REST's sentence for a refusal that has no words of its own.
const forbiddenMessage = "you do not have permission to perform this action"
