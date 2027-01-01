// Package server implements the HTTP layer. It is a pure translation layer:
// parse request → call service → write response. No business logic lives here.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/crewjam/saml/samlsp"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/publiciallc/go-help-desk/backend/internal/antivirus"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/setupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/cannedresponse"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/emailtemplate"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/passwordreset"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/plugin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/report"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/siteicon"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/userimport"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
	"github.com/publiciallc/go-help-desk/backend/internal/reputation"
	"github.com/publiciallc/go-help-desk/backend/internal/version"
	"golang.org/x/sync/singleflight"
)

// Server holds its domain services as concrete types, not interfaces, and does
// so deliberately.
//
// Inverting them was raised as an architecture finding (#73) on the grounds
// that the HTTP tests cannot run without Postgres. That is true, but the cost
// and the benefit were both measured before deciding:
//
//   - When #73 was decided the handlers called 140 distinct methods across
//     eleven services, so the change meant ~140 interface declarations plus
//     ~140 fake methods. Both have grown since (fourteen services and about
//     260 methods called from this package at 1.3.0), which makes the trade
//     worse, not better.
//   - The pain it was meant to relieve was bcrypt at production cost (#68),
//     not the coupling: the suite went from 209s to ~15s in CI when that was
//     fixed (#67, #68). It has grown with the parity matrix since, and the
//     cost is test count, not coupling.
//   - CLAUDE.md is explicit: "Do not mock the DB. Mocks hide the bugs that
//     matter most." These tests earn that rule — they have caught a missing
//     claim producing a 500, unique-index behaviour, and foreign-key
//     violations that service-level fakes would have sailed past.
//
// The fields that ARE interfaces (the stores and lookups: AuthStoreIface,
// OAuthClientLookup, APIKeyAuthFunc, SessionStore, audit.Store and the
// like) exist for a different reason: they are narrow contracts consumed
// across a package boundary, not seams introduced for testing. That is the
// distinction, and it is why concrete services beside interface-typed
// stores is not an unfinished refactor.
//
// Revisit if the services grow behaviour worth testing at the HTTP layer
// without a database, or if the integration suite becomes slow again.

// ProtectMCP wraps an MCP handler in exactly the middleware chain that guards
// /api/, so every MCP call is authenticated.
//
// The MCP handler is mounted on the root ServeMux beside /api/ rather than
// inside this router, so it never passed through the chain below. It was
// reachable with no credentials at all: an unauthenticated caller could read
// any ticket by tracking number and post replies while naming any user as the
// author. The package comment claimed it "uses the same auth methods (API key,
// bearer token) as the REST API", which is presumably why nobody checked.
//
// On every MCP route (/mcp, /mcp/, /mcp/sse, /mcp/message) it first refuses any
// request that came from another origin: see originGuard.
//
// Next comes the mcp_enabled switch (mcpEnabled): while it is off every route
// answers 404 whatever the credential, before authentication is tried. The order is
// Origin, mcp_enabled, the authentication chain (session, API key, OAuth client,
// then ConnectionAuth: an MCP connection token), mcpChallenge, RequireRole,
// RequireMFA, ActorLimit, Provenance, BuildViewer. ConnectionAuth and the
// challenge are inside the switch, so a connection token meets the same plain 404
// as every credential while MCP is off.
//
// It authenticates; it does not authorise. Every signed-in role is admitted,
// including RoleUser, and what a caller may then DO is decided by the viewer the
// chain builds (ProtectMCP installs BuildViewer innermost) and by the doors
// internal/mcp calls: Server.CreateTicket, AddReply, CreateFollowUp, ListTickets
// and TicketView, the functions REST's handlers call too, and ticket.CanView for
// the tools that name one ticket. Nothing is duplicated, so there is one rule with
// two callers instead of two rules.
//
// RequireMFA is included for parity with ticketRouter — MCP must not be a way
// to bypass a TOTP challenge. Machine credentials are unaffected: the API-key
// and bearer paths set MFAPassed on the actor they attach.
func (s *Server) ProtectMCP(next http.Handler) http.Handler {
	// Order matches ticketRouter's r.Use sequence: RequireRole before
	// RequireMFA. Reversed, a caller with no credentials at all is told
	// "MFA verification required" (403) instead of "authentication required"
	// (401), which is both wrong and a confusing thing to debug.
	// Reporting users are admitted: they file, reply, follow up and read their own
	// tickets over MCP as they do on the web (1.3.0). The transport does not decide
	// what a caller may do: the tools ask the capability table and the doors, with
	// the viewer this chain built. Widening here without those checks would re-open
	// GHSA-2x4f-j4jv-m2cm to a lesser degree.
	//
	// ActorLimit is next to innermost: after RequireMFA, so a session that has
	// passed the password and owes a second factor never spends the account's
	// budget. Provenance and BuildViewer are innermost, once the request is
	// going to be served: requestActor hands the viewer and the provenance to the
	// tools (with the door set to mcp).
	chain := authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser)(
		authmw.RequireMFA(authmw.ActorLimit(s.actorLimiter)(authmw.Provenance()(authmw.BuildViewer(s.buildViewer)(next)))),
	)
	// The 401 a caller with no actor gets carries the challenge (mcpChallenge),
	// then the connection token is tried: it is the last authenticator, only
	// here and never on the /api chain (a connection token is an MCP-only
	// credential), and it is inside the mcp_enabled gate below like the rest.
	// The same gate as the /api chain, inside the authenticators (each wrap
	// below runs before the ones inside it) and outside the role and MFA checks.
	// Wrapping it outermost, after SessionAuth, would run it before any actor is
	// set and admit everything.
	chain = authmw.CleanupOnlyGate(cleanupOnlyAllow())(chain)
	chain = s.mcpChallenge(chain)
	chain = authmw.ConnectionAuth(s.connectionLookup, s.connectionsState, s.mcpAudience(), s.connectionUsed)(chain)
	chain = authmw.BearerAuth(s.cfg.JWTSecret, s.oauthClientLookup)(chain)
	chain = authmw.APIKeyAuth(s.apiKeyLookup, s.apiKeyUsedHook())(chain)
	chain = authmw.SessionAuth(s.sessions)(chain)

	// /mcp/ is mounted on the bare ServeMux, not on the chi router, so it never
	// reaches the r.Use stack that gives every /api/ request an id, a log line,
	// and a panic guard. GHSA-5g72-m483-3v63 named that gap alongside the auth
	// one ("bypasses the entire chi middleware chain, auth and logging alike");
	// the auth half was fixed and this half was not, so MCP traffic left no
	// request-log trace at all. GHSA-2x4f-j4jv-m2cm tells operators to review
	// recent activity for signs of exploitation — against a tool surface that
	// was not logging, that instruction could not be carried out.
	//
	// Outermost, so the log line records the status the client actually saw,
	// including the 401s and 403s the auth chain produces.
	//
	// securityHeaders is here for the same reason the logger is: this mux sits
	// outside the chi chain, so nothing else was setting them. DESIGN.md says
	// "security headers on every response", and /mcp/ was one of the two
	// places that was not true.
	//
	// The Origin check goes outside the auth chain and inside the logger, so a
	// refusal is logged and carries the security headers, and says the same
	// thing whatever credential came with it. See originGuard.
	//
	// ClientAddress is outermost, as in buildRouter: the address is decided
	// once, before anything that might key on it.
	return authmw.ClientAddress(s.cfg.TrustedProxies)(securityHeaders(s.cfg.BaseURL)(
		chimw.RequestID(jsonRecoverer(requestLogger(s.origin.wrap(s.mcpEnabled(chain)))))))
}

// mcpEnabled answers 404 to every MCP request while the mcp_enabled setting is
// off, and runs next otherwise. It sits after the Origin guard and before the
// authentication chain, so the answer does not depend on the credential: a
// request that would have been refused (no credential, a half-signed-in
// session, a key that is not one) is told the same thing as one that would
// have been served, and learns nothing about whether its credential was good.
// Turning the setting off revokes nothing; it only stops this surface answering.
//
// A setting that cannot be read is a fault (500), neither on nor off: an
// outage must not switch MCP on for a help desk that turned it off, and must
// not read as a decision to turn it off.
func (s *Server) mcpEnabled(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		on, err := s.adminSvc.MCPEnabled(r.Context())
		if err != nil {
			slog.ErrorContext(r.Context(), "reading mcp_enabled failed", "error", err)
			Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
			return
		}
		if !on {
			Error(w, http.StatusNotFound, "not_found", "MCP is turned off on this help desk")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// OAuthClientLookup fetches an OAuth client by client ID, with the service user
// it acts as, in one query: BearerAuth and the token endpoint both call it. A
// client that is not there is auth.ErrNotFound; any other error is a fault.
type OAuthClientLookup interface {
	GetWithUser(ctx context.Context, clientID string) (auth.OAuthClient, user.User, error)
}

// AuthStoreIface is the server-facing interface for auth key management.
type AuthStoreIface interface {
	// CreateAPIKeyFromSession writes a key made from a session of the given
	// security epoch, by k.CreatedBy, only while that account still has it
	// (user.ErrSessionStale otherwise, nothing written).
	CreateAPIKeyFromSession(ctx context.Context, k auth.APIKey, ownerRole user.Role, epoch int64) error
	// UpdateLastUsed records a key's use; APIKeyAuth calls it, throttled.
	UpdateLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error
	Delete(ctx context.Context, id uuid.UUID) error
	// DeleteForUser is Delete limited to a key the user owns (#450).
	DeleteForUser(ctx context.Context, id, userID uuid.UUID) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]auth.APIKey, error)
	// DeleteAllForUser revokes every key the user owns and returns how many.
	DeleteAllForUser(ctx context.Context, userID uuid.UUID) (int64, error)
	ListWithOwner(ctx context.Context, keyID *uuid.UUID) ([]auth.APIKeyWithOwner, error)
	CreateOAuthClient(ctx context.Context, c auth.OAuthClient) error
	DeleteOAuthClient(ctx context.Context, id uuid.UUID) error
	// The *Audited writes put an audit entry in the same transaction as the
	// change. The handlers use the *FromSession writes and DeleteOAuthClientAudited
	// (the two *Audited writes below are for the store's tests: no handler calls
	// them); the plain ones above and below are for fixtures and for paths with
	// nothing to audit.
	CreateOAuthClientAudited(ctx context.Context, c auth.OAuthClient, entry audit.Entry) error
	// CreateOAuthClientFromSession and RotateOAuthClientSecretFromSession are
	// the audited writes made from a session of the given security epoch, by
	// actor: refused with user.ErrSessionStale, nothing written, when that
	// account no longer has the epoch (a recovery landed in flight).
	CreateOAuthClientFromSession(ctx context.Context, c auth.OAuthClient, entry audit.Entry, actor uuid.UUID, epoch int64) error
	RotateOAuthClientSecretFromSession(ctx context.Context, id uuid.UUID, newHash string, actor uuid.UUID, epoch int64, entry func(before auth.OAuthClient) audit.Entry) error
	DeleteOAuthClientAudited(ctx context.Context, id uuid.UUID, entry func(before auth.OAuthClient) audit.Entry) error
	RotateOAuthClientSecretAudited(ctx context.Context, id uuid.UUID, newHash string, entry func(before auth.OAuthClient) audit.Entry) error
	ListOAuthClients(ctx context.Context) ([]auth.OAuthClient, error)
	// TouchOAuthClient stamps a client's last use; the token endpoint calls it.
	TouchOAuthClient(ctx context.Context, id uuid.UUID) error
	// OAuthClientNameForUser is the client a service user belongs to.
	OAuthClientNameForUser(ctx context.Context, userID uuid.UUID) (string, error)
	// ListOAuthClientGroups is every client's groups (its service user's), keyed
	// by the client row's id, in one query.
	ListOAuthClientGroups(ctx context.Context) (map[uuid.UUID][]auth.ClientGroup, error)
	// ListOAuthClientsWithoutGroups names the switched-on clients whose service
	// user is in no group.
	ListOAuthClientsWithoutGroups(ctx context.Context) ([]string, error)
	CreateWebhook(ctx context.Context, wh authstore.WebhookConfig) error
	GetWebhook(ctx context.Context, id uuid.UUID) (authstore.WebhookConfig, error)
	UpdateWebhook(ctx context.Context, wh authstore.WebhookConfig) error
	DeleteWebhook(ctx context.Context, id uuid.UUID) error
	CreateWebhookAudited(ctx context.Context, wh authstore.WebhookConfig, entry audit.Entry) error
	UpdateWebhookAudited(ctx context.Context, id uuid.UUID, mutate func(before authstore.WebhookConfig) (authstore.WebhookConfig, *audit.Entry, error)) error
	DeleteWebhookAudited(ctx context.Context, id uuid.UUID, entry func(before authstore.WebhookConfig) audit.Entry) error
	ReapproveWebhookAudited(ctx context.Context, id uuid.UUID, entry func(before authstore.WebhookConfig) audit.Entry) error
	// ReapproveWebhook clears the hook's link to the API key that made it.
	ReapproveWebhook(ctx context.Context, id uuid.UUID) error
	ListEnabledWebhooks(ctx context.Context) ([]authstore.WebhookConfig, error)
	ListWebhooks(ctx context.Context) ([]authstore.WebhookConfig, error)
	ListWebhookDeliveries(ctx context.Context, hookID uuid.UUID) ([]authstore.WebhookDeliveryRecord, error)
}

// Server is the top-level HTTP handler.
type Server struct {
	// loginLimiter throttles password and signup attempts, keyed on the
	// submitted email and the transport address respectively.
	//
	// TOTP attempts are NOT limited here: they are counted on the user row
	// (user.ClaimMFAAttempt), a fixed lock of its own, where this is a
	// count in a one-minute window.
	//
	// Like every limiter below, it counts in the database (ratelimit.Store), so
	// a restart does not clear it and N replicas share one budget (#621).
	loginLimiter *ratelimit.Limiter

	// guestUploadLimiter spends one unit per guest upload attempt, keyed by the
	// ticket the guest link names (#445). The key is the ticket and not the
	// address for the reason ratelimit.Limiter's comment gives, and because one guest
	// behind a shared address must not use up another's.
	guestUploadLimiter  *ratelimit.Limiter
	guestRefusalLimiter *ratelimit.Limiter

	// loginThrottleDelay is how long an over-budget login waits before the
	// password is checked. See config.AuthThrottleDelay.
	loginThrottleDelay time.Duration

	// No scanner field. It is built per use from the effective address,
	// because the address is an operator setting and a scanner constructed
	// once at startup would ignore it — the setting would validate, store,
	// return 204, and change nothing. That is the defect this file already
	// documents for the ticket prefix, and it is worse on a security control:
	// an operator moves ClamAV, saves the new address, and scanning silently
	// stops.
	//
	// Constructing is three struct fields and no I/O, so there is nothing to
	// cache and no invalidation to get wrong.

	// guestResendLimiter is per ticket, and much tighter than the credential
	// budget: a resend rotates an open ticket's link (a closed ticket's gets a
	// read-only link added instead, #349), so anyone who can guess a sequential tracking
	// number and knows the address could otherwise replace the link a customer
	// is holding ten times a minute, indefinitely, from one address. One every
	// five minutes still lets a customer who lost their link get another
	// straight away, and turns a sustained lockout into an inconvenience.
	guestResendLimiter *ratelimit.Limiter

	// ccMailLimiter and ccReplyLimiter bound what one copy recipient's row can
	// cause (S1), per copy row, keyed by the row's id: the mail a copy row is
	// sent for a change a copy made (charged at send in PrepareCCMail), and the
	// replies its link makes (charged at the guest reply door). ccStaffMailLimiter
	// is the mail budget for every other change (R2). Their figures are the
	// constants in cc_mail.go.
	ccMailLimiter      *ratelimit.Limiter
	ccStaffMailLimiter *ratelimit.Limiter
	ccReplyLimiter     *ratelimit.Limiter

	// guestReplyLimiter bounds the replies a guest's own link makes, per ticket
	// (the guest has no account to key on, as with guestUploadLimiter). A refused
	// reply is not stored. A copy's link is budgeted by its row instead, above.
	guestReplyLimiter *ratelimit.Limiter

	// requesterReplyLimiter bounds the replies a ticket's signed-in requester
	// makes on it, per ticket (#558), charged in the reply door (AddReply) so
	// REST and MCP share it. Staff and copies are not charged it (a copy has
	// ccReplyLimiter). A refused reply is not stored.
	requesterReplyLimiter *ratelimit.Limiter

	// uploadLimiter bounds the files one reporting account may upload in an hour
	// (uploadsPerHour). Staff are not charged it.
	uploadLimiter *ratelimit.Limiter

	// uploadTurns holds one uploader to uploadsAtOnce files at once, from before
	// the body is read until it is stored.
	uploadTurns *turns

	// imports is the CSV user import (#876); importHashTurns lets one of its
	// password-generating chunks run at a time, and importActorTurns gives each
	// administrator one place in that queue.
	imports          *userimport.Service
	importHashTurns  *turns
	importActorTurns *turns

	// diskHold is the disk space the uploads in progress may still take.
	diskHold diskHold
	// diskSpace reads the free space behind that and behind the storage probe.
	diskSpace spaceFunc

	// onBehalfMailLimiter caps how many times one member of staff can use
	// reporter_email in an hour (#290, #444): each one may mail a stranger the
	// "we have received your ticket" message with a link, and each answers
	// differently for an address with an account, so unbounded it is both a way
	// to send mail to anyone and a way to learn who has an account. Every
	// attempt that passes validation spends a unit, account or not; a picked
	// reporter_user_id does not. Keyed on the authenticated user, never on the
	// address of the request: a machine credential is its owner.
	//
	// The window is fixed, and each member of staff's opens at their first use,
	// so one can still file a full budget just before it ends and another just
	// after: "40 an hour" is a cap on the pace, not a promise about any
	// particular sixty minutes.
	onBehalfMailLimiter *ratelimit.Limiter

	// passwordResetLimiter is per account, charged when the reset mail is sent
	// and not when it is asked for (SendPasswordReset): one mail per account
	// per five minutes, however many requests arrive and from however many
	// addresses, so the endpoint cannot be used to fill an inbox. Charged off
	// the request, so it tells the requester nothing about the account.
	passwordResetLimiter *ratelimit.Limiter

	// The template editor (#158). Nil unless WithEmailTemplates gave them.
	emailTemplates emailtemplate.Store
	templateMailer TemplateMailer
	// The site icon (#708). Nil unless WithSiteIcons gave one: the icon routes
	// then answer 404, the manifest and the shell use the built-in icon, and
	// an administrator's write is refused.
	siteIcons siteicon.Store
	// recipientMailLimiter caps the mail the public forms (signup, a guest's new
	// ticket, a guest link resend) send to one address, whoever asks.
	recipientMailLimiter *ratelimit.Limiter

	// templateTestLimiter caps template test sends per administrator
	// (templateTestsPerWindow in templateTestWindow).
	templateTestLimiter *ratelimit.Limiter

	// smtpTestLimiter caps the outgoing-mail test sends per administrator
	// (smtpTestsPerWindow in smtpTestWindow, #872).
	smtpTestLimiter *ratelimit.Limiter

	// connections is the MCP connection service: OAuth clients,
	// authorization requests and approved connections. Nil unless
	// WithConnections gave one, in which case connections are off
	// (connectionsEffective).
	connections *connection.Service
	// The OAuth endpoints' limiters, built by buildOAuthLimiters. Each
	// endpoint has a bucket of its own, keyed by oauthLimitKey (register also by
	// client name).
	oauthRegisterLimiter     *ratelimit.Limiter
	oauthRegisterAddrLimiter *ratelimit.Limiter
	oauthAuthorizeLimiter    *ratelimit.Limiter
	oauthTokenLimiter        *ratelimit.Limiter
	oauthRevokeLimiter       *ratelimit.Limiter
	// connectPageLimiter is the consent page's public routes (request, deny),
	// per address (oauthLimitKey).
	connectPageLimiter *ratelimit.Limiter

	// trustedProxiesUnset is set by oauthLimitKey when OAuth requests come from a
	// private or loopback address with TRUSTED_PROXIES empty and BASE_URL a real
	// host (the security warning trusted_proxies_unset). Per process.
	trustedProxiesUnset atomic.Bool

	// secretsAtRest is what this process's start found about the stored secrets
	// (the secrets_at_rest security warning). Set once by main, before the
	// listener, and nil in a server that was not started that way (tests). Per
	// process: each replica reports the state it started with.
	secretsAtRest atomic.Pointer[atreststore.Report]

	// rateStore is where every limiter above counts. See WithRateLimitStore.
	rateStore ratelimit.Store

	// actorLimiter is the per-account write budget (ACTOR_RATE_LIMIT_PER_MINUTE,
	// 0 off), spent by authmw.ActorLimit in buildRouter and ProtectMCP.
	actorLimiter *ratelimit.Limiter

	// listTurns holds one account's browser to listsPerAccount ticket lists at
	// once, and machineListTurns what acts for the account, over REST and MCP, to
	// machineListsPerAccount. In memory and per process: they protect this
	// process's database connections, and are not counts.
	listTurns, machineListTurns *turns

	// ticketLookups is what wireTicketLookups gives the ticket service. See
	// WithTicketLookups.
	ticketLookups TicketLookups

	// The copy budgets (WP-11), read by the ticket service through ccDeps: a
	// requester's adds an hour, a staff member's adds an hour, and each
	// address's new requester-side copies a day. Keyed per account (a guest's
	// per ticket), so none is ever a count of one address across accounts.
	ccAddLimiter    *ratelimit.Limiter
	ccStaffLimiter  *ratelimit.Limiter
	ccTargetLimiter *ratelimit.Limiter
	ccGuestLimiter  *ratelimit.Limiter

	// origin refuses requests from another origin on /api/ and /mcp, and
	// remembers who it refused. A value of this server, not package state.
	origin *originGuard

	cfg      *config.Config
	router   *chi.Mux
	sessions SessionStore

	// reopenTargetCheck replaces reopenTargetInactive. Nil in production; a
	// test sets it to make the check fail after a status has been saved,
	// which cannot be done by breaking a table (see export_test.go).
	reopenTargetCheck func(context.Context) (reopenTargetStatus, error)

	users        *user.Service
	tickets      *ticket.Service
	registration *registration.Service
	// passwordReset is nil unless WithPasswordReset gave one; see
	// passwordResetAvailable.
	passwordReset *passwordreset.Service
	// setup is first-run setup's one transaction. cmd/server and every harness
	// give one (WithSetupStore); POST /setup does not run without it.
	setup      *setupstore.Store
	categories *category.Service
	// passkeys runs the two WebAuthn ceremonies; passkeyStore persists what
	// they produce. Two fields because the ceremony service owns no storage —
	// it is handed an account and returns a credential, and the caller decides
	// what to keep.
	//
	// passkeys is nil when BASE_URL cannot be a relying-party id (#494);
	// passkeysAvailable is the only way to ask, and every route that would
	// reach the service sits behind requirePasskeys.
	passkeys       *webauthn.Service
	passkeysReason string
	passkeyStore   webauthn.Store
	// bg counts the background writes handlers start (a passkey sign-in
	// records its key's last use off the response path). Nothing reads it in
	// production; tests wait on it so a write cannot outlive the request that
	// started it (WaitBackgroundForTest).
	bg              sync.WaitGroup
	groups          *group.Service
	tags            *tag.Service
	allowProbe      *chi.Mux // every route flat, for the Allow header of a 405 (see buildAllowProbe)
	adminSvc        *admin.Service
	customFields    *customfield.Service
	slaPolicies     *sla.Service
	plugins         plugin.Registry
	cannedResponses *cannedresponse.Service
	// reports computes the KPI reports (#131). It reads through the ticket
	// store; the handler reaches Today and KPI only through it.
	reports *report.Service

	apiKeyLookup     authmw.APIKeyAuthFunc
	oauthClientStore OAuthClientLookup
	authStore        AuthStoreIface

	// samlMu guards samlHandler. The handler is nil when SAML is not configured.
	samlMu      sync.RWMutex
	samlHandler *samlsp.Middleware
	// samlBuiltFrom is the stored configuration samlHandler was built from, and
	// samlRefresh why the hourly refresh declined to apply fresh metadata (the
	// zero value when it did not). Both under samlMu. See RefreshSAML.
	samlBuiltFrom      samlSettings
	samlRefresh        samlRefreshState
	samlMetadataClient *http.Client // nil outside tests
	// samlReloadMu serialises everything that reads the stored SAML settings,
	// builds from them and commits: a build can take 15 seconds on the network,
	// and an older reload that commits after a newer one puts the old
	// configuration back live. oidcReloadMu does the same for OIDC.
	//
	// It is held across that network fetch on purpose, which is also the hourly
	// refresh's: a save of the SAML settings (or a settings PATCH that reloads)
	// can wait up to the 15 second metadata fetch timeout, about once an hour.
	// Do not narrow the lock to the commit to avoid that wait: reading the
	// settings before the lock is what lets an older reload win.
	samlReloadMu sync.Mutex
	oidcReloadMu sync.Mutex

	// oidcMu guards oidcProvider because OIDC configuration can be
	// reloaded at runtime from the admin settings UI.
	oidcMu sync.RWMutex

	// oidcProvider contains the configured OpenID Connect provider.
	oidcProvider *auth.OIDCProvider

	// oidcBuiltFrom is the stored configuration oidcProvider was built from, so
	// "live" can say the loaded provider is the saved one (GET /admin/oidc), and
	// the sweep can tell settings another replica saved. oidcRetry is the
	// sweep's backoff while a provider that should be loaded is not. Both under
	// oidcMu.
	oidcBuiltFrom auth.OIDCConfig
	oidcRetry     oidcRetryState
	// oidcHTTPClient supplies the TLS roots for every OIDC fetch; nil outside
	// tests.
	oidcHTTPClient *http.Client

	// rrIdx is the round-robin counter for auto-assigning tickets to users.
	rrIdx atomic.Uint64

	// The attachment reputation lookup. See reputation.go for what each of
	// these is and, for repBudget, why it is a field here rather than built
	// per call like the provider beside it.
	repStore  reputation.Store
	repBudget *reputation.Budget
	repGroup  *singleflight.Group
	repOpts   []reputation.Option

	// auditStore backs the admin-wide audit view (#129). See WithAuditStore.
	auditStore audit.Store

	// emailHealth backs the email entry in the admin security warnings
	// (#456). Nil reports configuration only. See WithEmailHealth.
	emailHealth notification.HealthReader

	// webhookRedeliverer queues a past webhook delivery again (#448). See
	// WithWebhookRedeliverer.
	webhookRedeliverer WebhookRedeliverer
}

// Option adjusts a Server after its collaborators are in place.
//
// Variadic rather than a field of Deps: a Deps field is required, and these
// are what a caller may leave out. The shape matches user.NewService(store,
// user.WithBcryptCost(...)).
type Option func(*Server)

// WithReputationLookup turns the attachment reputation lookup on by giving the
// server somewhere to cache verdicts.
//
// Without it the server still builds the link an analyst clicks — that needs
// no key, no cache and no request — and simply never looks anything up.
//
// providerOpts are passed to whichever provider the operator has configured.
// Production passes none and gets the real endpoints; a test passes
// reputation.WithBaseURL to point at an httptest server.
func WithReputationLookup(store reputation.Store, providerOpts ...reputation.Option) Option {
	return func(s *Server) {
		s.repStore = store
		s.repOpts = providerOpts
	}
}

// WithPasskeysUnavailable records why New was given no passkey service, for
// the administrator's security warnings (#494). It does not switch anything
// off: a nil service is what does that. An empty reason is ignored, so main
// can pass whatever configuring passkeys returned.
func WithPasskeysUnavailable(reason string) Option {
	return func(s *Server) {
		s.passkeysReason = reason
	}
}

// WithAuditStore gives the server read access to the audit log for the
// admin-wide audit view (#129).
//
// Unlike WithReputationLookup, this is not optional in the sense of a
// feature some deployments genuinely lack — every deployment already has an
// audit.Store, because ticket.Service and user.Service both require one to
// write entries, so a caller can pass the same store it built for those.
func WithAuditStore(store audit.Store) Option {
	return func(s *Server) {
		s.auditStore = store
	}
}

// WithPasswordReset turns on "forgot password" (#451). Without it, or
// with email off, the feature reports itself unavailable (503 on the request,
// password_reset false on /auth/providers).
func WithPasswordReset(svc *passwordreset.Service) Option {
	return func(s *Server) {
		s.passwordReset = svc
	}
}

// WithSetupStore is where POST /setup writes the first administrator, the first
// category and the settings it makes, in one locked transaction (C-16).
// cmd/server always passes it.
func WithSetupStore(st *setupstore.Store) Option {
	return func(s *Server) {
		s.setup = st
	}
}

// WithRateLimitStore is where every rate limit counts. Counts are in the
// database so that a restart does not clear them and replicas share them
// (#621). cmd/server always passes it. Without it a limiter that is switched on
// refuses every request (see unconfiguredRateStore), so a missing store is loud
// and safe, and there is no in-memory fallback to drift back to.
func WithRateLimitStore(store ratelimit.Store) Option {
	return func(s *Server) {
		s.rateStore = store
	}
}

// TicketLookups is what the ticket service reads and spends while its own
// transaction is open: settings, accounts, groups and the copy budgets. They
// must be built on a pool that no transaction waits on. On the pool the
// transaction came from, each one holds a connection while it waits for another,
// and as many of them as the pool has connections stop the whole server.
type TicketLookups struct {
	Admin     *admin.Service
	Users     *user.Service
	Groups    *group.Service
	RateStore ratelimit.Store
}

// WithTicketLookups gives the ticket service's in-transaction reads their own
// connections. cmd/server always passes it. Without it they use the server's own
// services, which is right only for a test whose stores all share one transaction.
func WithTicketLookups(l TicketLookups) Option {
	return func(s *Server) {
		s.ticketLookups = l
	}
}

// unconfiguredRateStore is the store of a Server built without
// WithRateLimitStore. It fails closed: no count can be taken, so a limiter that
// is on refuses, which is loud in a deployment that forgot to wire it and
// harmless in a test that never reaches a limiter.
type unconfiguredRateStore struct{}

var errRateStoreMissing = errors.New("no rate limit store: server built without WithRateLimitStore")

func (unconfiguredRateStore) Take(context.Context, string, time.Duration, time.Time) (ratelimit.Count, error) {
	return ratelimit.Count{}, errRateStoreMissing
}
func (unconfiguredRateStore) Refund(context.Context, string, time.Time) error {
	return errRateStoreMissing
}
func (unconfiguredRateStore) Spent(context.Context, string, time.Time) (int, error) {
	return 0, errRateStoreMissing
}
func (unconfiguredRateStore) Reset(context.Context, string) error { return errRateStoreMissing }

// WithEmailHealth lets the admin security warnings say whether email is being
// delivered (#456). Without it the warning reports configuration only.
func WithEmailHealth(r notification.HealthReader) Option {
	return func(s *Server) {
		s.emailHealth = r
	}
}

// Deps is what New needs to build a Server. Every field is required except
// Passkeys; what a deployment may go without is an Option.
type Deps struct {
	Config          *config.Config
	Sessions        SessionStore
	Users           *user.Service
	Tickets         *ticket.Service
	Categories      *category.Service
	PasskeyStore    webauthn.Store
	Groups          *group.Service
	Tags            *tag.Service
	Admin           *admin.Service
	CustomFields    *customfield.Service
	SLAPolicies     *sla.Service
	Plugins         plugin.Registry
	APIKeyLookup    authmw.APIKeyAuthFunc
	OAuthClients    OAuthClientLookup
	AuthStore       AuthStoreIface
	Registration    *registration.Service
	CannedResponses *cannedresponse.Service
	Reports         *report.Service

	// Passkeys is nil when BASE_URL cannot be a relying party, which turns
	// passkeys off (see WithPasskeysUnavailable).
	Passkeys *webauthn.Service
}

// check names every required dependency that was left out. A nil pointer of a
// concrete type stored in an interface field is not seen.
func (d Deps) check() error {
	var missing []string
	for _, f := range []struct {
		name  string
		unset bool
	}{
		{"Config", d.Config == nil},
		{"Sessions", d.Sessions == nil},
		{"Users", d.Users == nil},
		{"Tickets", d.Tickets == nil},
		{"Categories", d.Categories == nil},
		{"PasskeyStore", d.PasskeyStore == nil},
		{"Groups", d.Groups == nil},
		{"Tags", d.Tags == nil},
		{"Admin", d.Admin == nil},
		{"CustomFields", d.CustomFields == nil},
		{"SLAPolicies", d.SLAPolicies == nil},
		{"Plugins", d.Plugins == nil},
		{"APIKeyLookup", d.APIKeyLookup == nil},
		{"OAuthClients", d.OAuthClients == nil},
		{"AuthStore", d.AuthStore == nil},
		{"Registration", d.Registration == nil},
		{"CannedResponses", d.CannedResponses == nil},
		{"Reports", d.Reports == nil},
	} {
		if f.unset {
			missing = append(missing, f.name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("server: missing dependencies: %s", strings.Join(missing, ", "))
	}
	return nil
}

// New constructs a Server and registers all routes. It refuses to build one
// with a required dependency missing.
func New(d Deps, opts ...Option) (*Server, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	return build(d, opts...), nil
}

// build is New without the check, for tests in this package that walk the
// router or reach one handler and have no database to give the rest.
func build(d Deps, opts ...Option) *Server {
	cfg, users, tickets, adminSvc := d.Config, d.Users, d.Tickets, d.Admin
	customFields, groups := d.CustomFields, d.Groups
	s := &Server{
		cfg:              d.Config,
		diskSpace:        diskSpace,
		sessions:         d.Sessions,
		users:            d.Users,
		tickets:          d.Tickets,
		registration:     d.Registration,
		categories:       d.Categories,
		passkeys:         d.Passkeys,
		passkeyStore:     d.PasskeyStore,
		groups:           d.Groups,
		tags:             d.Tags,
		adminSvc:         d.Admin,
		customFields:     d.CustomFields,
		slaPolicies:      d.SLAPolicies,
		plugins:          d.Plugins,
		apiKeyLookup:     d.APIKeyLookup,
		oauthClientStore: d.OAuthClients,
		authStore:        d.AuthStore,
		cannedResponses:  d.CannedResponses,
		reports:          d.Reports,
		// One Budget for the life of the process, always — even when no
		// lookup is wired, so that nothing has to check for nil later. A
		// Budget built per request is a fresh allowance per request, which is
		// no cap at all.
		repBudget: reputation.NewBudget(),
		// Same reasoning, for the same reason, one process-lifetime group: a
		// singleflight.Group built per request could never see two different
		// requests as the same call, which is the entire case it exists for.
		repGroup: new(singleflight.Group),
	}
	// A copy recipient sees the catalogue a requester sees, whatever the account's
	// role (P1): the levels for a copy are the requester's, read here.
	tickets.SetCopyLevels(func(ctx context.Context, who catalogue.Who) catalogue.Levels {
		return catalogue.VisibleLevels(ctx, adminSvc, who)
	})
	// A follow-up carries its original's custom field values (#625 item 8). Run by
	// the ticket service after the follow-up commits, from every door (REST, guest
	// link, MCP), so it is wired once, here. The ticket is already committed, so a
	// failure is logged and cannot undo it: the copy is not atomic with it.
	tickets.SetFollowUpValueCopier(func(ctx context.Context, from, to ticket.Ticket, requester bool) {
		warnings, err := customFields.CopyValues(ctx, from.ID, to.ID, to.CategoryID, to.TypeID, to.ItemID, requester)
		if err != nil {
			slog.ErrorContext(ctx, "copying custom field values to a follow-up failed; the follow-up was filed without them",
				"ticket_id", to.ID, "original_id", from.ID, "error", err)
			return
		}
		if len(warnings) > 0 {
			slog.WarnContext(ctx, "some custom field values were not copied to a follow-up: the field no longer accepts them",
				"ticket_id", to.ID, "original_id", from.ID, "values_left_out", len(warnings))
		}
	})
	// A ticket cannot be resolved by a person while a field its place requires to
	// resolve is empty (#603). One narrow function across the package boundary, as
	// the copy above: REST, MCP and Resolve all reach the ticket service, so it is
	// wired once, here. The refusal is the field rules' own words, a 400.
	if customFields != nil {
		tickets.SetResolveGate(func(ctx context.Context, t ticket.Ticket) error {
			return customFields.CheckToResolve(ctx, customfield.Facts{
				TicketID: t.ID, CategoryID: t.CategoryID, TypeID: t.TypeID, ItemID: t.ItemID,
			})
		})
	}
	// The last-administrator guard counts who can sign in, and the server is what
	// knows which providers are loaded.
	if users != nil {
		users.SetSSOReach(func(ctx context.Context) (p user.SSOProviders, domains []string, err error) {
			domains, err = adminSvc.ReadAllowedEmailDomains(ctx)
			return s.ssoProvidersNow(), domains, err
		})
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.rateStore == nil {
		s.rateStore = unconfiguredRateStore{}
	}
	if s.ticketLookups.Admin == nil {
		s.ticketLookups = TicketLookups{Admin: adminSvc, Users: users, Groups: groups, RateStore: s.rateStore}
	}
	// Built here, after the options, because they count in the store.
	s.loginThrottleDelay = cfg.AuthThrottleDelay
	s.loginLimiter = ratelimit.New(s.rateStore, "auth", cfg.AuthRateLimitPerMinute, time.Minute)
	s.guestResendLimiter = ratelimit.New(s.rateStore, "guest-resend", 1, 5*time.Minute)
	s.ccMailLimiter = ratelimit.New(s.rateStore, "cc-mail", ccMailPerHour, time.Hour)
	s.ccStaffMailLimiter = ratelimit.New(s.rateStore, "cc-mail-staff", ccStaffMailPerHour, time.Hour)
	s.ccReplyLimiter = ratelimit.New(s.rateStore, "cc-reply", ccReplyPerHour, time.Hour)
	s.guestReplyLimiter = ratelimit.New(s.rateStore, "guest-reply", guestReplyPerHour, time.Hour)
	s.requesterReplyLimiter = ratelimit.New(s.rateStore, "requester-reply", requesterReplyPerHour, time.Hour)
	s.uploadLimiter = ratelimit.New(s.rateStore, "upload", uploadsPerHour, time.Hour)
	// Keyed by ticket, with the figure read from the setting on each use
	// (TakeWithLimit): the constructor's limit is not consulted.
	s.guestUploadLimiter = ratelimit.New(s.rateStore, "guest-upload", 1, time.Hour)
	// Every REFUSED guest upload, refunded or not, against a fixed budget
	// (guestRefusalsPerHour): a refusal decided before the scan is free of the
	// hourly upload budget, so this is what stops a stream of them.
	s.guestRefusalLimiter = ratelimit.New(s.rateStore, "guest-refusal", guestRefusalsPerHour, time.Hour)
	// Not configurable: the figure is the ruling on #444, not a tuning knob.
	s.onBehalfMailLimiter = ratelimit.New(s.rateStore, "on-behalf", onBehalfMailPerHour, time.Hour)
	// The same shape and the same reasoning (#451).
	s.passwordResetLimiter = ratelimit.New(s.rateStore, "password-reset", 1, 5*time.Minute)
	s.recipientMailLimiter = ratelimit.New(s.rateStore, "recipient-mail", recipientMailPerHour, time.Hour)
	if s.registration != nil {
		s.registration.SetMailBudget(func(ctx context.Context, email string) (bool, error) {
			return s.recipientMailLimiter.Allow(ctx, recipientMailKey("signup", email))
		})
	}
	s.templateTestLimiter = ratelimit.New(s.rateStore, "template-test", templateTestsPerWindow, templateTestWindow)
	s.smtpTestLimiter = ratelimit.New(s.rateStore, "smtp-test", smtpTestsPerWindow, smtpTestWindow)
	// One budget per account: key "user:<id>", so the store key is
	// "actor:user:<id>". A limit of 0 allows everything without a store call.
	s.actorLimiter = ratelimit.New(s.rateStore, "actor", cfg.ActorRateLimitPerMinute, time.Minute)
	// The figures are read from the settings on each use (TakeWithLimit), so
	// the constructor's limit is only the nominal one Refund needs.
	s.ccAddLimiter = ratelimit.New(s.ticketLookups.RateStore, "cc-add", 1, time.Hour)
	s.ccStaffLimiter = ratelimit.New(s.ticketLookups.RateStore, "cc-add-staff", 1, time.Hour)
	s.ccTargetLimiter = ratelimit.New(s.ticketLookups.RateStore, "cc-target", 1, 24*time.Hour)
	s.ccGuestLimiter = ratelimit.New(s.ticketLookups.RateStore, "cc-add-guest", 1, 24*time.Hour)
	if s.tickets != nil {
		s.wireTicketLookups()
	}
	s.listTurns = newTurns(listsPerAccount, listsWaiting, listWait)
	s.machineListTurns = newTurns(machineListsPerAccount, listsWaiting, listWait)
	s.uploadTurns = newTurns(uploadsAtOnce, uploadsWaiting, uploadWait)
	s.importHashTurns = newTurns(1, importHashWaiting, importHashWait)
	s.importActorTurns = newTurns(1, 0, importHashWait)
	// After the options: WithAuditStore is one.
	s.imports = userimport.NewService(s.importDeps())
	s.origin = newOriginGuard(cfg.BaseURL)
	s.buildOAuthLimiters()
	s.router = s.buildRouter()
	return s
}

// wireTicketLookups gives the ticket service everything it reads or spends inside
// its own transactions, all of it from s.ticketLookups. A new one is wired here
// and nowhere else; the SLA toggle is the one exception, wired in cmd/server.
func (s *Server) wireTicketLookups() {
	l := s.ticketLookups
	// closed_reopen_policy, read when a force-reopen is decided (#349), on the
	// locked row. REST and MCP share the ticket service, so once is enough.
	s.tickets.SetClosedReopenPolicy(l.Admin.ClosedReopenPolicy)
	// REST and MCP both ask the ticket service who a reply is mailed to (#442).
	s.tickets.SetUserEmailLookup(func(ctx context.Context, id uuid.UUID) (string, error) {
		u, err := l.Users.GetByID(ctx, id)
		if err != nil {
			return "", err
		}
		// A service user (an OAuth client's identity) is never mailed: its
		// address is made up and cannot receive mail. No address means the
		// reply goes out without mail, on REST and MCP alike (#420).
		if u.ServiceAccount {
			return "", nil
		}
		return u.Email, nil
	})
	s.tickets.SetCCDeps(s.ccDeps())
}

// AcceptedOrigin is the one origin browser requests are accepted from (that of
// BASE_URL), or "" when BASE_URL has no usable origin and every request that
// carries an Origin header is refused. For the startup log line.
func (s *Server) AcceptedOrigin() string { return s.origin.accepted() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// statusRecorder wraps ResponseWriter to capture the written status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Flush forwards to the underlying writer. Embedding http.ResponseWriter gives
// this type that interface and nothing else, so without an explicit forward a
// `w.(http.Flusher)` assertion downstream fails even when the real writer
// flushes fine. mcp-go's SSE transport makes exactly that assertion and answers
// 500 "Streaming unsupported" when it misses, which killed MCP entirely the
// moment this logger was placed in front of it.
func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the writer underneath, which is the
// modern way past this whole class of wrapper problem — deadlines, and any
// optional interface added to net/http later.
func (sr *statusRecorder) Unwrap() http.ResponseWriter { return sr.ResponseWriter }

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// requestLogger logs each request at INFO level once it completes.
// It includes whether the session cookie was present on the request and
// whether a Set-Cookie header was written on the response, to make
// session/auth issues diagnosable without needing debug mode. Only whether: a
// Set-Cookie value is a live session, and a log is read by more people and for
// longer than the session lasts (DE-8).
func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, cookieErr := r.Cookie(auth.SessionName)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)
		setCookie := rec.Header().Get("Set-Cookie")
		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"ms", time.Since(start).Milliseconds(),
			"session_cookie_in", cookieErr == nil,
			"session_cookie_out", setCookie != "",
		)
	})
}

// SessionStore is the session contract this package needs: gorilla's Store for
// the ordinary read/write path, plus revocation.
//
// Revocation is the reason sessions moved server-side, so it belongs in the
// interface rather than behind a type assertion at each call site — a handler
// that forgets to revoke is the failure mode, and an interface method is
// harder to forget than an assertion.
type SessionStore interface {
	sessions.Store

	// EndForUser ends every session a user holds and moves the account's
	// security epoch, so a session a request in flight mints afterwards is
	// dead too. A change to the account (disable, role change, password, MFA
	// reset, delete) needs no call: its own statement does the same.
	EndForUser(ctx context.Context, userID uuid.UUID) error

	// Delete removes one session, which is how the id is rotated when a
	// session gains authority. It reports whether a row went: false when the
	// session had already ended, and a re-mint must not revive it.
	Delete(ctx context.Context, id string) (bool, error)

	// Rotate gives a session that gains authority a new id and row, replacing
	// the row it had, in one transaction. It reports false when that row had
	// already ended: the session is not changed and no cookie is written, and
	// the re-mint must not revive it.
	Rotate(r *http.Request, w http.ResponseWriter, session *sessions.Session) (bool, error)

	// SpendSAMLHandover makes the SAML library's hand-over cookie single-use.
	// signedInput is the cookie's header.payload, never the whole cookie: the
	// signature can be respelled and still verify. It reports true the first
	// time a given signed input is presented, false every time after.
	SpendSAMLHandover(ctx context.Context, signedInput string) (bool, error)
}

// apiNotFound is the router's 404. Its code is no_such_route, not not_found:
// not_found says a thing the caller named does not exist, and a client may act
// on that (the SPA treats not_found on a DELETE as "already gone"). A path that
// is not a route is a bug in the caller, and must not read as a row that is
// gone.
func apiNotFound(w http.ResponseWriter, _ *http.Request) {
	Error(w, http.StatusNotFound, "no_such_route", "no such route")
}

// allowedMethods are the methods methodNotAllowed looks for, in the order it
// lists them.
var allowedMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodOptions,
}

// buildAllowProbe lays every route of root flat in one router, so "which
// methods does this path answer" is one lookup per method. chi's own Find
// cannot be asked that of the real router: at a mount point itself (/tickets,
// /tickets/{id}) chi's exact and trailing-slash mount nodes carry no
// sub-routes, so Routes.Match reports every method there.
//
// The probe is a snapshot: a route added to root after this returns is not in
// it, so buildRouter calls it last.
func buildAllowProbe(root chi.Routes) *chi.Mux {
	probe := chi.NewRouter()
	noop := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	add := func(method, route string) { probe.Method(method, route, noop) }
	// A sub-router's root route is "/", which a mount also answers without the
	// slash (/api/v1/tickets and /api/v1/tickets/), so both are laid down.
	_ = chi.Walk(root, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		add(method, route)
		if len(route) > 1 && strings.HasSuffix(route, "/") {
			add(method, strings.TrimSuffix(route, "/"))
		}
		return nil
	})
	return probe
}

// allowedFor lists, in allowedMethods order, the methods allowProbe answers
// for r's path.
func (s *Server) allowedFor(r *http.Request) []string {
	var out []string
	path := authmw.RoutingPath(r)
	for _, m := range allowedMethods {
		if s.allowProbe.Match(chi.NewRouteContext(), m, path) {
			out = append(out, m)
		}
	}
	return out
}

// methodNotAllowed is the router's 405. chi's own handler writes an Allow
// header and an empty body; a custom handler is given neither the allowed
// methods nor a way to ask, so they are found by trying each method against
// allowProbe. One Allow line per method, as chi writes it, so a client reading
// every line sees what it saw before.
//
// allowProbe is set by buildRouter before the router is returned, and this
// handler is reachable only through that router.
func (s *Server) methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	for _, m := range s.allowedFor(r) {
		w.Header().Add("Allow", m)
	}
	Error(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
}

func (s *Server) buildRouter() *chi.Mux {
	r := chi.NewRouter()
	// chimw.RealIP is deliberately NOT installed. It overwrites RemoteAddr
	// from X-Forwarded-For, which is attacker controlled. ClientAddress is what
	// replaces it: it never touches RemoteAddr, reads X-Forwarded-For only from
	// a connecting address listed in TRUSTED_PROXIES, and hands the result to
	// authmw.ClientAddr, so getting the list wrong costs a rate-limit key
	// rather than anything that decides who a caller is.
	r.Use(authmw.ClientAddress(s.cfg.TrustedProxies))
	r.Use(chimw.RequestID)
	r.Use(jsonRecoverer)
	r.Use(requestLogger)
	r.Use(securityHeaders(s.cfg.BaseURL))
	// Before authentication and the same for every caller: a request from
	// another origin is refused whatever credential it carries, so the answer
	// does not say whether the credential was good.
	r.Use(s.origin.wrap)
	// Stamps the request with the instant after which no attachment
	// reputation lookup may start. Outermost of the handler-facing layers,
	// because the budget it carries is measured from the start of the
	// request; see reputationRequestBudget in reputation.go.
	r.Use(reputationDeadline)

	// Auth middleware chain: each layer runs only when no prior actor is set.
	r.Use(authmw.SessionAuth(s.sessions))
	r.Use(authmw.APIKeyAuth(s.apiKeyLookup, s.apiKeyUsedHook()))
	r.Use(authmw.BearerAuth(s.cfg.JWTSecret, s.oauthClientLookup))
	// After the three credentials, so the actor is set, and before routing and
	// before RequireMFA: a restricted session (S1) reaches only cleanupOnlyAllow,
	// whatever its role and whatever routes it names.
	r.Use(authmw.CleanupOnlyGate(cleanupOnlyAllow()))
	// After the credentials, so it knows who is asking. This chain has no
	// RequireMFA (the groups below choose their own), so ActorLimit itself skips
	// a session that has not finished signing in.
	r.Use(authmw.ActorLimit(s.actorLimiter))
	// After the credentials too: stamps the context with the door and the
	// credential, which the audit trail records with every entry the request
	// writes. A group that is a door of its own (the guest router) re-stamps it.
	r.Use(authmw.Provenance())

	// An unknown path and a wrong method answer in the API's JSON envelope,
	// not chi's plain-text "404 page not found" and empty 405. Set here, on the
	// root and before any Route or Mount, so a sub-router mounted below
	// inherits them. (chi also pushes a handler set later into sub-routers
	// already mounted, but only this order needs no reasoning about what was
	// mounted when.) main.go sends only /api/ and /health to this router, so
	// the SPA's own 404 handling is not affected.
	r.NotFound(apiNotFound)
	r.MethodNotAllowed(s.methodNotAllowed)

	// Health check — no auth required.
	r.Get("/health", s.handleHealth)

	r.Route("/api/v1", func(r chi.Router) {
		// Public endpoints — no auth required.
		r.Get("/site", s.handleGetSiteConfig)
		r.Get("/logo", s.handleServeLogo)
		// The site icon and the manifest that names it (#708). Public for the
		// reason the logo is: a browser asks for them with no credential, and
		// the sign-in page has a tab too.
		r.Get("/branding/icons/{file}", s.handleServeSiteIcon)
		r.Get("/branding/manifest.webmanifest", s.handleServeManifest)
		r.Get("/setup/status", s.handleSetupStatus)
		r.Post("/setup", s.handleSetup)

		r.Mount("/auth", s.authRouter())
		r.Mount("/tickets", s.ticketRouter())
		r.Mount("/guest", s.guestRouter())
		r.Mount("/connect", s.connectRouter())
		r.Mount("/groups", s.groupsRouter())
		// RequireMFA as well as RequireRole: without it a session that has
		// passed the password but not the second factor could still read
		// these. Small in isolation, but a half-authenticated session should
		// reach nothing but the challenge it still owes.
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser), authmw.RequireMFA).
			With(authmw.RequireResource(auth.ResourceTickets),
				authmw.RequireRole(user.RoleAdmin, user.RoleStaff)).
			Get("/tags", s.handleListActiveTags)
		// Category/type/item listing. Active only for a guest or a
		// reporting user; the whole tree for staff and administrators, per
		// DESIGN.md's role table — see the catalogue handlers.
		//
		// Open to anyone signed in, and to nobody else unless this instance
		// takes guest submissions. It used to be open to everyone outright:
		// an unauthenticated GET returned the whole catalogue, whatever the
		// guest setting said. That is an operator's own structure — team
		// names, service names, the shape of what they support — published to
		// the internet by a deployment that had deliberately switched guest
		// submission off.
		//
		// The guest form needs it, which is why it cannot simply require a
		// session; when guests are enabled, the operator has chosen to make
		// this list public, and that is the same choice.
		// The one group whose caller may have no credential, and there a nil actor
		// is the guest form (buildCatalogueViewer).
		r.With(s.requireSignedInOrGuestsEnabled, s.catalogueScope, authmw.BuildViewer(s.buildCatalogueViewer)).Group(func(r chi.Router) {
			r.Get("/categories", s.handleListPublicCategories)
			r.Get("/categories/{id}/types", s.handleListPublicTypes)
			r.Get("/categories/{id}/types/{typeId}/items", s.handleListPublicItems)
		})
		// Statuses are needed by all authenticated users for display (ticket list, detail, dashboard).
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser), authmw.RequireMFA).
			With(authmw.RequireResource(auth.ResourceTickets), authmw.BuildViewer(s.buildViewer)).Get("/statuses", s.handleListStatuses)

		// The dashboard's queue strip, needs-attention list and trend (#675),
		// behind the same middleware as the ticket router: an API key or OAuth
		// client needs tickets:read, as for GET /tickets.
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser), authmw.RequireMFA).
			With(authmw.RequireResource(auth.ResourceTickets), authmw.BuildViewer(s.buildViewer)).Get("/dashboard", s.handleGetDashboard)

		// The KPI reports (#131): staff and administrators, numbers counted
		// over what the caller can see (TicketVisibility), so a key or client
		// needs tickets:read as for GET /tickets.
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff), authmw.RequireMFA).
			With(authmw.RequireResource(auth.ResourceTickets), authmw.BuildViewer(s.buildViewer)).
			Get("/reports/kpi", s.handleGetKPI)

		// Who work can be given to: id and display name, for staff and
		// admins.
		//
		// Mounted here rather than on the ticket router, which is where it
		// first went — and that put it at /api/v1/tickets/staff while the
		// page asked for /api/v1/staff. Every assignee picker was empty and
		// every assigned ticket showed no name, for administrators as well as
		// staff, which was worse than the problem it was added to fix.
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff), authmw.RequireMFA).
			With(authmw.RequireResource(auth.ResourceTickets)).
			Get("/staff", s.handleListAssignableStaff)
		// Who a ticket can be filed for (#444): the New ticket page's
		// requester picker. Signed-in sessions only (#290, Erik 2026-10-14):
		// "there is no user lookup endpoint, so no enumeration surface". A key
		// or OAuth client files for someone with reporter_email and lets the
		// server resolve it; it gets no way to search the directory, however
		// many scopes it holds, so this is DenyMachineCredentials, not a
		// scope.
		r.With(authmw.RequireRole(user.RoleAdmin, user.RoleStaff), authmw.RequireMFA).
			With(authmw.DenyMachineCredentials).
			Get("/users/lookup", s.handleLookupUsers)
		r.Mount("/admin", s.adminRouter())
		r.Mount("/me", s.meRouter())
	})

	s.allowProbe = buildAllowProbe(r)
	return r
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// The catalogue handlers: the Category > Type > Item tree, answered according to
// who asked. One endpoint, not two for staff and for everyone else, because the
// form used to ask /admin/categories for staff, staff got 403, the pickers fell
// back to an empty list and a staff member could not file a ticket at all.
//
// Who asked is the request's viewer (buildCatalogueViewer, installed on this
// group): its Levels are what they see of the tree below the category (#711)
// and IsStaff whether the archived half is theirs too. DESIGN.md's "Ticket
// Submission by Role" table: a guest and a reporting user get active categories
// and types only; staff and administrators get all, because they need the
// archived ones to read the classification of tickets already filed under it,
// and to filter and report on it (the UI shows them greyed out). They are NOT
// for picking: nobody, staff and administrators included, may newly file or
// reclassify into an archived node (#421; the ticket service enforces it). A
// session that has not finished MFA or owes a password change is not staff
// here, and was refused before it got this far. The rules are catalogue.TreeFor,
// TypesOf and ItemsOf: this file restates none of them.

// handleListPublicCategories returns the categories the caller may see.
// Used by the ticket-creation form for regular users and guests.
func (s *Server) handleListPublicCategories(w http.ResponseWriter, r *http.Request) {
	v := authmw.GetViewer(r)
	tree, err := catalogue.TreeFor(r.Context(), s.categories, v.Levels, v.IsStaff(),
		catalogue.TreeOpts{IncludeInactive: true, Depth: catalogue.DepthCategories})
	if err != nil {
		handleError(w, err)
		return
	}
	cats := make([]category.Category, len(tree))
	for i, n := range tree {
		cats[i] = n.Category
	}
	JSON(w, http.StatusOK, cats)
}

// levelsOf is the one wrapper over the #711 policy for the two places that
// have no request viewer: GET /site (guest levels) and meView, which also
// answers PATCH /me/appearance and /me/email-preferences from a group where
// no viewer is built. Everything else reads Viewer.Levels.
func (s *Server) levelsOf(ctx context.Context, who catalogue.Who) catalogue.Levels {
	return catalogue.VisibleLevels(ctx, s.adminSvc, who)
}

// handleListPublicTypes returns the types of a category the caller may see.
func (s *Server) handleListPublicTypes(w http.ResponseWriter, r *http.Request) {
	catID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_id", "invalid category id")
		return
	}
	v := authmw.GetViewer(r)
	// A level the caller may not see is the empty answer of a category with no
	// children (#711), so a refusal is not a different answer to learn from.
	types, err := catalogue.TypesOf(r.Context(), s.categories, v.Levels, v.IsStaff(), catID)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, types)
}

// handleListPublicItems returns the items of a type the caller may see. The
// category in the path is not looked up (see the OpenAPI note): the type's own
// category is the one that counts.
func (s *Server) handleListPublicItems(w http.ResponseWriter, r *http.Request) {
	typeID, err := uuid.Parse(chi.URLParam(r, "typeId"))
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_id", "invalid type id")
		return
	}
	v := authmw.GetViewer(r)
	items, err := catalogue.ItemsOf(r.Context(), s.categories, v.Levels, v.IsStaff(), typeID)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, items)
}

// handleGetSiteConfig returns public-facing branding info and the app version.
// No authentication required — used by the SPA shell before login.
func (s *Server) handleGetSiteConfig(w http.ResponseWriter, r *http.Request) {
	// guest_submission_enabled is here rather than in a status endpoint of its
	// own because the login page needs it to decide whether to offer a link to
	// /submit, and offering a dead end is worse than offering nothing. It says
	// only whether the instance accepts guest tickets — the same thing an
	// unauthenticated POST to /guest/tickets would reveal by answering 404.
	//
	// guest_attachments_enabled and guest_attachment_max_bytes (#445) are here
	// for the same reason: the guest page has no session, and offering an
	// attach button that can only fail is worse than not offering one. Unlike
	// guest_submission_enabled this DOES disclose something the guest routes
	// do not: the upload route answers the same 404 whether the setting or the
	// token is what failed, so it never says whether uploads are on. Here
	// anyone can read it, with the effective limit. Accepted (low sensitivity,
	// and the guest ticket's allow-list stays untouched). The size is the EFFECTIVE limit (the lower of the setting and the
	// instance-wide maximum), omitted while uploads are off.
	guestLevels := s.levelsOf(r.Context(), catalogue.Guest)
	cfg := map[string]any{
		"name":                      s.adminSvc.SiteName(r.Context()),
		"logo_url":                  s.adminSvc.SiteLogoURL(r.Context()),
		"version":                   version.Version,
		"guest_submission_enabled":  s.adminSvc.GuestSubmissionEnabled(r.Context()),
		"guest_attachments_enabled": s.adminSvc.GuestAttachmentsEnabled(r.Context()),
		// Copy recipients (1.3.0). Public, as guest_submission_enabled is: a
		// page shows the copy field, and its limit, only when these are on.
		"guest_cc_enabled":         s.adminSvc.GuestCCEnabled(r.Context()),
		"ticket_cc_enabled":        s.adminSvc.TicketCCEnabled(r.Context()),
		"ticket_cc_max_per_ticket": s.adminSvc.TicketCCMaxPerTicket(r.Context()),
		// The link page offers its upload control only when this is on (S8).
		"ticket_cc_attachments_enabled": s.adminSvc.TicketCCAttachmentsEnabled(r.Context()),
		// The effective value (#711), so the guest form knows whether to offer
		// a Type and an Item. What opening /submit shows anyone anyway.
		"guests_show_types": guestLevels.Types,
		"guests_show_items": guestLevels.Items,
		// Whether the instance can mail (#1124): the change dialog offers "Notify the
		// new requester" only when it can. Public, as the switches above are.
		"email_enabled": s.siteEmailEnabled(r.Context()),
	}
	// A copy's link uploads on its own switch (S8), so the limits are offered
	// while either switch is on: a copy-only instance needs the size to show
	// its control.
	if cfg["guest_attachments_enabled"] == true || cfg["ticket_cc_attachments_enabled"] == true {
		cfg["guest_attachment_max_bytes"] = s.guestAttachmentMaxBytes(r.Context())
		cfg["guest_attachment_max_per_ticket"] = s.adminSvc.GuestAttachmentMaxPerTicket(r.Context())
		cfg["guest_attachment_uploads_per_hour"] = s.adminSvc.GuestAttachmentUploadsPerHour(r.Context())
		cfg["attachment_allowed_types"] = s.attachmentAllowedTypes(r.Context())
	}
	JSON(w, http.StatusOK, cfg)
}

// buildOIDCProvider constructs an OIDC provider from CANDIDATE settings
// without touching the live s.oidcProvider — split out of InitOIDC so the
// settings-save handler can learn what reachability will ACTUALLY be
// (including a real discovery attempt) BEFORE persisting anything, which is
// what #300's stranding guard needs: a guess based on "the fields look
// complete" can be wrong in exactly the direction that matters, letting a
// save through that silently orphans an administrator once discovery turns
// out to fail. See #300 (the PR that added this) and #297b for background.
//
// commit is InitOIDC's own fail-safe: it has never cleared a working
// provider over an incomplete edit or a transient discovery failure, and
// commit=false here is what lets a caller preserve that — the LIVE process
// keeps whatever provider is already running.
//
// reachable is a DIFFERENT question and must not be answered from the same
// fail-safe: it is what a caller uses to decide whether persisting cfg would
// strand anybody, and the row being persisted has no live process to fall
// back on — the next ordinary restart calls InitOIDC against exactly this
// cfg with no existing provider to keep, so whatever fails here fails there
// too. A review round on #304 found this returning s.oidcReachableNow() (the
// OLD, unrelated provider's live state) for both fail-safe branches below,
// which let a save through the guard as "reachable" purely because a
// DIFFERENT, still-working config happened to be loaded at the moment of
// saving — reachable is now unconditionally false whenever cfg itself would
// not build, live process notwithstanding.
func (s *Server) buildOIDCProvider(ctx context.Context, cfg auth.OIDCConfig) (reachable bool, provider *auth.OIDCProvider, commit bool, err error) {
	if !cfg.Enabled {
		return false, nil, true, nil
	}
	if cfg.IssuerURL == "" || cfg.ClientID == "" || cfg.ClientSecret == "" {
		// Both write paths (handleSaveOIDCConfig, ssoSettingsWarning) now
		// refuse an enabled-but-incomplete cfg outright before ever calling
		// this, so in practice only InitOIDC reaches this branch today — at
		// startup, with no provider loaded yet, for which false is simply
		// correct. Kept as its own branch (rather than falling into the
		// buildErr one below) because there is nothing to attempt: an empty
		// issuer URL is not a discovery failure, it is nothing to discover.
		return false, nil, false, fmt.Errorf("OIDC configuration is incomplete")
	}
	// The redirect URL is computed here, from BASE_URL as it is now, and never
	// stored: a default frozen at the first save would keep pointing at the old
	// address after the instance moves. A stored one is the administrator's (or an
	// earlier release's) and is used as it is; the security warnings say when it
	// differs from BASE_URL's.
	cfg.RedirectURL = s.oidcRedirectURL(cfg)
	cfg.HTTPClient = s.oidcHTTPClient
	// Discovery runs here, against the candidate config, before anything is
	// persisted. commit=false on failure is the same fail-safe as above: the
	// LIVE process keeps whatever provider is already running rather than
	// clearing it. reachable is false regardless — see the function's own
	// comment on why this cannot reuse the live process's state.
	provider, buildErr := auth.NewOIDCProvider(ctx, cfg)
	if buildErr != nil {
		return false, nil, false, fmt.Errorf("OIDC provider initialization failed: %w", buildErr)
	}
	return true, provider, true, nil
}

// oidcRedirectURL is the callback URL the provider is built with: the stored
// one, or the default from BASE_URL.
func (s *Server) oidcRedirectURL(cfg auth.OIDCConfig) string {
	if cfg.RedirectURL != "" {
		return cfg.RedirectURL
	}
	return s.cfg.BaseURL + oidcCallbackPath
}

const oidcCallbackPath = "/api/v1/auth/oidc/callback"

// commitOIDCProvider installs p as the live provider, built from the stored
// configuration cfg (as stored: the redirect URL is blank when it is the
// default). p is nil when OIDC is disabled. A commit is a configuration somebody
// chose or one that loaded, so the sweep's backoff starts over.
func (s *Server) commitOIDCProvider(p *auth.OIDCProvider, cfg auth.OIDCConfig) {
	s.oidcMu.Lock()
	s.oidcProvider = p
	s.oidcBuiltFrom = cfg
	s.oidcRetry = oidcRetryState{}
	s.oidcMu.Unlock()
}

// oidcLiveNow is GET /admin/oidc's "live": a provider is loaded AND it was built
// from the settings that are saved now. A saved issuer the running provider was
// not built from is not live, whatever else is running.
func (s *Server) oidcLiveNow(cfg auth.OIDCConfig) bool {
	s.oidcMu.RLock()
	defer s.oidcMu.RUnlock()
	return s.oidcProvider != nil && s.oidcBuiltFrom == cfg
}

// InitOIDC initializes the OpenID Connect provider.
// OIDC is optional; startup continues when it is not configured.
func (s *Server) InitOIDC(ctx context.Context) error {
	// One lock across read, build (discovery, up to 15 seconds) and commit, so an
	// older reload cannot commit after a newer one.
	s.oidcReloadMu.Lock()
	defer s.oidcReloadMu.Unlock()
	// The error matters here: a failed read taken as "off" would unload a
	// working provider.
	cfg, err := s.adminSvc.OIDCSettings(ctx)
	if err != nil {
		slog.Warn("OIDC settings not read; keeping existing provider", "error", err)
		return err
	}
	return s.initOIDCLocked(ctx, cfg)
}

// initOIDCLocked loads cfg, which the caller read while holding oidcReloadMu.
func (s *Server) initOIDCLocked(ctx context.Context, cfg auth.OIDCConfig) error {
	_, provider, commit, err := s.buildOIDCProvider(ctx, cfg)
	if !commit {
		if err != nil {
			slog.Warn("OIDC provider not loaded/reloaded; keeping existing provider", "error", err)
		}
		return err
	}
	s.commitOIDCProvider(provider, cfg)
	if provider != nil {
		slog.Info("OIDC provider loaded", "issuer", cfg.IssuerURL)
	}
	return nil
}

// oidcRetryState is the sweep's backoff while OIDC is enabled and not loaded:
// how many tries in a row failed, and how many sweeps to let pass before the
// next one.
type oidcRetryState struct {
	failures, skip int
}

// maxOIDCRetrySkip is the most sweeps (hours) a failing provider is left alone
// between tries.
const maxOIDCRetrySkip = 7

// RefreshOIDC is the sweep's OIDC half. An issuer that was down at start-up, or
// that was reachable at no save since, leaves OIDC off until somebody restarts or
// saves, and an administrator who saved while it was down has nothing that says
// it came back. So while OIDC is enabled and complete but the provider that is
// loaded is not the saved one (none, or built from other settings, as another
// replica's save leaves it), load the saved settings. A failure keeps what runs
// (as InitOIDC does) and the next tries come after 0, 1, 3, then 7 sweeps, so a
// provider that stays down is asked about once in eight hours, not every hour.
// A provider that is loaded is not fetched again: its key set keeps itself fresh.
// The sweep converges on "off" too: a provider still loaded while the saved settings
// have OIDC off (another replica's save) is unloaded. A read that fails changes nothing.
func (s *Server) RefreshOIDC(ctx context.Context) {
	s.oidcReloadMu.Lock()
	defer s.oidcReloadMu.Unlock()
	cfg, err := s.adminSvc.OIDCSettings(ctx)
	if err != nil {
		slog.Warn("OIDC sweep: the settings could not be read; keeping what runs", "error", err)
		return
	}
	if !cfg.Enabled || !oidcConfigComplete(cfg) {
		// Switched off (or emptied) on another replica: stop signing people in
		// with what was loaded, as a save here would.
		s.oidcMu.RLock()
		loaded := s.oidcProvider != nil
		s.oidcMu.RUnlock()
		if loaded {
			s.commitOIDCProvider(nil, cfg)
			slog.Info("OIDC provider unloaded: the saved settings have it off")
		}
		return
	}
	if s.oidcLiveNow(cfg) {
		return
	}
	s.oidcMu.Lock()
	if s.oidcRetry.skip > 0 {
		s.oidcRetry.skip--
		s.oidcMu.Unlock()
		return
	}
	s.oidcMu.Unlock()
	if err := s.initOIDCLocked(ctx, cfg); err != nil {
		s.oidcMu.Lock()
		s.oidcRetry.failures = min(s.oidcRetry.failures+1, 8) // 1<<7 already exceeds the cap
		s.oidcRetry.skip = min(1<<(s.oidcRetry.failures-1)-1, maxOIDCRetrySkip)
		s.oidcMu.Unlock()
	}
}

// RefreshSSO is main's hourly tick for single sign-on: SAML's metadata refresh
// and OIDC's retry. SAML first, as before.
func (s *Server) RefreshSSO(ctx context.Context) {
	s.RefreshSAML(ctx)
	s.RefreshOIDC(ctx)
}

// InitSAML reads SAML config from the database and initialises the SP
// middleware if the cert, the key and the IdP metadata (a URL or pasted XML) are present.
// It is called once at startup; a non-fatal error is logged and ignored so
// that the server starts even when SAML is not yet configured.
func (s *Server) InitSAML(ctx context.Context) {
	if err := s.reloadSAML(ctx, samlLoadStartup); err != nil {
		slog.Warn("SAML middleware not loaded at startup", "error", err)
	}
}

// samlLoad says why a SAML middleware is being built, which decides how the
// metadata URL may be fetched. Every load refuses an https URL that redirects
// to http, startup included. The hourly refresh also refuses any URL that is
// not https.
type samlLoad int

const (
	samlLoadStartup samlLoad = iota
	samlLoadSaved
	samlLoadRefreshed
)

// buildSAMLMiddleware is buildOIDCProvider's SAML counterpart: constructs a
// middleware from CANDIDATE settings without touching the live s.samlHandler.
// An incomplete config (no metadata, no cert or no key) has never had a
// fail-safe here — reloadSAML always cleared the handler outright for it,
// and that is unchanged.
//
// Deliberately takes no enabled flag. #304's first draft gave SAML one,
// reusing the existing saml_enabled setting — which turned out to already
// have a real, unrelated meaning (user.MaySignInWithoutSAML reads it to decide
// whether non-admins may still use a password, or OIDC, once SAML is configured), so
// wiring it into whether the middleware loads at all would have made
// flipping that switch — which many operators use purely to require SSO for
// staff while keeping SAML itself already running — also silently take SAML
// down until they flipped it back. Reverted before merge; see #304's PR
// thread. Field-completeness alone is what reloadSAML has always gated on,
// and it is enough: an incomplete config cannot be built regardless.
//
// commit=false on a construction/metadata-fetch failure is the same
// fail-safe InitSAML/reloadSAML have always had: the LIVE process keeps
// whatever middleware is already running rather than clearing it. reachable
// does NOT get the same treatment — see buildOIDCProvider's own comment for
// why (a review round on #304 found this exact confusion in both
// functions): the row being persisted has no live process to fall back on,
// so reachable is false whenever cfg itself fails to build, regardless of
// what a DIFFERENT, currently-live config says.
func (s *Server) buildSAMLMiddleware(ctx context.Context, c samlSettings, load samlLoad) (reachable bool, mw *samlsp.Middleware, commit bool, err error) {
	if !samlFieldsLookConfigured(c) {
		return false, nil, true, nil
	}
	mw, buildErr := auth.NewSAMLMiddleware(ctx, auth.SAMLConfig{
		BaseURL:      s.cfg.BaseURL,
		MetadataURL:  c.MetadataURL,
		MetadataXML:  []byte(c.MetadataXML),
		CertPEM:      []byte(c.CertPEM),
		KeyPEM:       []byte(c.KeyPEM),
		SignRequests: c.SignRequests,
		HTTPSOnly:    load == samlLoadRefreshed,
		HTTPClient:   s.samlMetadataClient,
	})
	if buildErr != nil {
		return false, nil, false, buildErr
	}
	// The domain handler redirects every refusal and logs nothing; the boundary
	// logs each one once, with a short reason and never the response, which
	// holds the person's details (F10).
	mw.OnError = logSAMLRefusals(mw.OnError)
	// Single-use assertions (#618). s.sessions is read at call time, not
	// captured, so the handler follows whatever store the server holds.
	mw.AssertionHandler = samlAssertionSpender{spend: func(ctx context.Context, key string) (bool, error) {
		return s.sessions.SpendSAMLHandover(ctx, key)
	}}
	return true, mw, true, nil
}

// commitSAMLMiddleware installs mw as the live SAML handler, built from c. mw is
// nil when SAML is not configured. A commit is a configuration somebody chose
// (a save, or a refresh that passed its tests), so any earlier "refresh
// declined" warning no longer applies.
func (s *Server) commitSAMLMiddleware(mw *samlsp.Middleware, c samlSettings) {
	s.samlMu.Lock()
	s.samlHandler = mw
	s.samlBuiltFrom = c
	s.samlRefresh = samlRefreshState{}
	s.samlMu.Unlock()
}

// reloadSAML reads the SAML settings from the database, (re)initialises
// the crewjam/saml middleware, and stores it for use by the request handlers.
// Serialised with every other reload, which holds the lock across read, build
// and commit.
func (s *Server) reloadSAML(ctx context.Context, load samlLoad) error {
	s.samlReloadMu.Lock()
	defer s.samlReloadMu.Unlock()
	c, err := s.readSAMLSettings(ctx)
	if err != nil {
		return err // keep what is running
	}
	return s.reloadSAMLLocked(ctx, c, load)
}

// reloadSAMLLocked loads c, which the caller read while holding samlReloadMu.
func (s *Server) reloadSAMLLocked(ctx context.Context, c samlSettings, load samlLoad) error {
	_, mw, commit, err := s.buildSAMLMiddleware(ctx, c, load)
	if !commit {
		return err
	}
	if err := s.nameSAMLProvider(ctx, c, mw); err != nil {
		return err // not loaded: the links it would be asked about have no name yet
	}
	s.commitSAMLMiddleware(mw, c)
	if mw != nil {
		slog.Info("SAML middleware loaded", "metadata_url", c.MetadataURL, "metadata_xml", c.MetadataXML != "")
	}
	return nil
}

// Why RefreshSAML declined to apply fresh metadata. Reported by
// GET /admin/security-warnings as saml_metadata_refresh.problem.
const (
	samlRefreshHTTPURL       = "http_url"
	samlRefreshEntityChanged = "entity_id_changed"
	samlRefreshInvalid       = "metadata_invalid"
	samlRefreshNewCert       = "new_certificate"
)

// samlRefreshState is a refresh that was declined: why, and for a new
// certificate which ones, so the warning can show their fingerprints.
type samlRefreshState struct {
	problem  string
	newCerts []auth.CertSummary
}

// RefreshSAML is main's hourly tick for SAML (#619). It does two different
// things, and the line between them is what makes it safe.
//
// 1. The stored settings differ from what the running middleware was built from
// (an administrator saved on another replica, or nothing has loaded yet): load
// them as a save does. That is the administrator's own choice, so it needs no
// further test.
//
// 2. They are the same: re-read the IdP's metadata URL. Nobody is watching this
// one, and it can change what the SP trusts to sign in anyone, so it is limited:
//   - Only https is fetched, and no redirect may leave https. With an http URL
//     the refresh does nothing; the security warnings say the URL must be https.
//   - The EntityID must be the one in use.
//   - The signing-certificate set must be a subset of the one in use:
//     certificates removed or unchanged. Removal applies, so a retired or
//     revoked certificate stops being trusted. Any ADDED certificate means
//     nothing is applied, whether or not a certificate in use is still published
//     beside it (an attacker serving the response would keep the real one and
//     add theirs). The warnings then show the new certificate's SHA-256
//     fingerprint and expiry, and an administrator re-saving the SAML settings
//     (which loads the full metadata as a save does) is what trusts it. So a
//     certificate rollover needs one re-save after the IdP publishes the new
//     certificate.
//   - Every signing certificate must parse, and there must be at least one (the
//     library fails every sign-in otherwise); this is the build's own check, the
//     one pasted XML passes at save. Metadata that fails it is not applied and the
//     warnings say so (metadata_invalid).
//
// Anything refused keeps the running middleware. A fetch that fails (the IdP is
// down) also keeps it and is not a warning: an outage is not a trust problem.
// Pasted XML has nothing to refetch.
func (s *Server) RefreshSAML(ctx context.Context) {
	s.samlReloadMu.Lock()
	defer s.samlReloadMu.Unlock()

	// A failed read is not "SAML is not configured": keep what is running, and
	// try again next hour.
	c, err := s.readSAMLSettings(ctx)
	if err != nil {
		slog.WarnContext(ctx, "SAML refresh skipped: the settings could not be read; keeping the running configuration", "error", err)
		return
	}
	s.samlMu.RLock()
	live, builtFrom := s.samlHandler, s.samlBuiltFrom
	s.samlMu.RUnlock()

	if live == nil || c != builtFrom {
		if err := s.reloadSAMLLocked(ctx, c, samlLoadSaved); err != nil {
			slog.WarnContext(ctx, "SAML reload failed; keeping the running configuration", "error", err)
		}
		return
	}
	if c.MetadataURL == "" || c.MetadataXML != "" {
		return
	}
	if u, err := url.Parse(c.MetadataURL); err != nil || u.Scheme != "https" {
		// Not recorded here: the warnings read the stored URL, so it shows the
		// moment the URL is saved and clears the moment it is fixed.
		slog.InfoContext(ctx, "SAML metadata is not refreshed automatically: the metadata URL is not https")
		return
	}

	_, mw, commit, err := s.buildSAMLMiddleware(ctx, c, samlLoadRefreshed)
	if !commit || mw == nil {
		if errors.Is(err, auth.ErrIdPMetadataInvalid) {
			// Reachable and answering, but with certificates the library could
			// not use: not an outage, so it is shown.
			s.setSAMLRefresh(samlRefreshState{problem: samlRefreshInvalid})
		}
		slog.WarnContext(ctx, "SAML metadata refresh failed; keeping the running configuration", "error", err)
		return
	}
	oldMD, newMD := live.ServiceProvider.IDPMetadata, mw.ServiceProvider.IDPMetadata
	switch {
	case oldMD == nil || newMD == nil || newMD.EntityID != oldMD.EntityID:
		s.setSAMLRefresh(samlRefreshState{problem: samlRefreshEntityChanged})
		slog.ErrorContext(ctx, "refreshed SAML metadata has a different EntityID; keeping the running configuration")
	case len(auth.AddedSigningCerts(oldMD, newMD)) > 0:
		added := auth.AddedSigningCerts(oldMD, newMD)
		s.setSAMLRefresh(samlRefreshState{problem: samlRefreshNewCert, newCerts: added})
		fingerprints := make([]string, len(added))
		for i, a := range added {
			fingerprints[i] = a.SHA256
		}
		slog.ErrorContext(ctx, "the identity provider published a new SAML signing certificate; keeping the running configuration until an administrator re-saves the SAML settings to trust it", "sha256", fingerprints)
	default:
		s.commitSAMLMiddleware(mw, c)
	}
}

func (s *Server) setSAMLRefresh(st samlRefreshState) {
	s.samlMu.Lock()
	s.samlRefresh = st
	s.samlMu.Unlock()
}

// samlMetadataRefreshWarning is the security warning for a refresh that was
// declined, or for a metadata URL the refresh will never fetch. Nil when there
// is nothing to say, or SAML is not loaded.
func (s *Server) samlMetadataRefreshWarning(ctx context.Context) *samlRefreshStatus {
	s.samlMu.RLock()
	live, pending := s.samlHandler != nil, s.samlRefresh
	s.samlMu.RUnlock()
	if !live {
		return nil
	}
	if pending.problem != "" {
		st := &samlRefreshStatus{Problem: pending.problem}
		for _, c := range pending.newCerts {
			st.NewCertificates = append(st.NewCertificates, samlNewCert{SHA256: c.SHA256, ExpiresAt: c.NotAfter.UTC()})
		}
		return st
	}
	c, _ := s.storedSAMLSettings(ctx) // only the metadata fields are read
	if c.MetadataURL != "" && c.MetadataXML == "" {
		if u, err := url.Parse(c.MetadataURL); err != nil || u.Scheme != "https" {
			return &samlRefreshStatus{Problem: samlRefreshHTTPURL}
		}
	}
	return nil
}

// samlHTTP returns the current SAML middleware under a read lock, or nil.
func (s *Server) samlHTTP() *samlsp.Middleware {
	s.samlMu.RLock()
	defer s.samlMu.RUnlock()
	return s.samlHandler
}

// Prevent unused import errors.
var (
	_ = time.Now
	_ = uuid.Nil
)

// scanner returns a Scanner for wherever the scanner currently lives. A saved
// address that cannot be read is an error, never "no address": with no address
// the default policy is off, and the upload would be stored unscanned.
//
// The saved setting wins over the environment, matching SAML and the rest: the
// environment is what the instance starts with, and an administrator can move
// it without a redeploy.
//
// The Scanner is never nil when the error is nil. An unconfigured one answers
// Unavailable to every scan, which the policy then decides about — rather than
// a nil check a caller can forget, turning "no scanner" into a dereference
// instead of a decision. When the saved address cannot be read the result is
// (nil, err) and the caller refuses the upload.
func (s *Server) scanner(ctx context.Context) (*antivirus.Scanner, error) {
	addr, err := s.adminSvc.ReadAttachmentScanAddress(ctx)
	if err != nil {
		return nil, err
	}
	return s.scannerAt(addr), nil
}

// scannerAt is the Scanner for a saved address, or for CLAMAV_ADDR when it is
// empty. Never nil.
func (s *Server) scannerAt(addr string) *antivirus.Scanner {
	if addr != "" {
		return antivirus.New(addr)
	}
	return antivirus.New(s.cfg.ClamAVAddr)
}

// SetLoginThrottleDelayForTest sets how long an over-budget login waits.
//
// Exported for tests only, and named so that is unmistakable. The suite runs
// with a delay of a millisecond — the queueing and the bound still apply, and
// nothing spends a second per login proving that time passes — while the two
// tests about the delay itself need one long enough to measure.
func (s *Server) SetLoginThrottleDelayForTest(d time.Duration) {
	s.loginThrottleDelay = d
}

// apiKeyUsedHook is APIKeyAuth's last_used_at hook, or nil (no recording) for a
// Server built without a store, as the route-only one the spec tests walk is.
func (s *Server) apiKeyUsedHook() authmw.APIKeyMarkUsedFunc {
	if s.authStore == nil {
		return nil
	}
	return s.authStore.UpdateLastUsed
}

// requireSignedInOrGuestsEnabled admits any authenticated caller, and an
// anonymous one only when this instance takes guest submissions.
//
// The catalogue is the one list both the signed-in ticket form and the public
// guest form need, so it cannot simply require a session. What it can do is
// stop being public on an instance that has turned guests off — which is an
// operator saying they do not want anonymous people filing tickets here, and
// therefore do not want the anonymous internet reading their category tree.
func (s *Server) requireSignedInOrGuestsEnabled(next http.Handler) http.Handler {
	signedIn := authmw.RequireMFA(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A session is not "signed in" until it has answered the second factor
		// and owes no password change; a half-signed-in one is refused the way
		// every other route refuses it, not waved through as an actor.
		if authmw.GetActor(r) != nil {
			signedIn.ServeHTTP(w, r)
			return
		}
		submission, err := s.adminSvc.ReadGuestSubmission(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		if submission {
			next.ServeHTTP(w, r)
			return
		}
		Error(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	})
}

// catalogueScope asks a key or OAuth client for tickets:read, and asks nobody
// else for anything (C-06). The catalogue is the list a ticket is filed
// against, so what narrows a credential to tickets narrows this too; until
// 1.3.0 the group asked for no scope, and a key issued for webhooks read the
// operator's whole category tree. A session is the person and a guest is
// anonymous, so neither has a scope to hold: with no actor the request passes
// on, and requireSignedInOrGuestsEnabled, which runs first, has already
// decided whether an anonymous caller may be here.
func (s *Server) catalogueScope(next http.Handler) http.Handler {
	scoped := authmw.RequireResource(auth.ResourceTickets)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authmw.GetActor(r) == nil {
			next.ServeHTTP(w, r)
			return
		}
		scoped.ServeHTTP(w, r)
	})
}

// SetGuestUploadClockForTest moves the guest upload limiter onto a clock the
// test controls, so the hourly window can pass without waiting an hour.
func (s *Server) SetGuestUploadClockForTest(now func() time.Time) {
	s.guestUploadLimiter.SetClock(now)
	s.guestRefusalLimiter.SetClock(now)
}

// SetGuestRefusalClockForTest moves only the refused-attempts limiter onto a
// clock the test controls, to model the two windows drifting apart.
func (s *Server) SetGuestRefusalClockForTest(now func() time.Time) {
	s.guestRefusalLimiter.SetClock(now)
}

// SetGuestHourlyClockForTest moves only the hourly upload limiter onto a clock
// the test controls (the mirror of SetGuestRefusalClockForTest).
func (s *Server) SetGuestHourlyClockForTest(now func() time.Time) {
	s.guestUploadLimiter.SetClock(now)
}
