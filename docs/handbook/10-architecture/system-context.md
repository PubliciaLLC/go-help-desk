---
title: System context
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/internal/config/config.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/origin_guard.go
  - backend/internal/server/mcp_origin.go
  - backend/internal/server/spa.go
  - backend/internal/server/oauth_server.go
  - backend/internal/server/security_headers.go
  - backend/internal/server/notify/email.go
  - backend/internal/safehttp/safehttp.go
  - backend/internal/antivirus/**
  - backend/internal/reputation/**
  - backend/internal/updatecheck/**
  - docker/docker-compose.yml
design_sections:
  - Tech Stack
  - REST API
  - MCP Interface
  - One request policy
migrations: []
openapi_tags: []
aliases: [C4 context, containers]
---
# System context

Go Help Desk is one Go process that serves a REST API, an MCP endpoint, the OAuth endpoints MCP clients use to connect, and the built React single-page application, all from one port. It keeps every piece of state in one PostgreSQL database plus one directory of attachment files, and it talks outward to a mail server, an optional virus scanner, optional hash-reputation services, webhook targets, identity providers and one release feed. This note names every party the system talks to, in which direction, over what, and who starts the conversation. It is the first note a rebuilder reads.

**Spec:** `DESIGN.md`, sections "Tech Stack", "REST API", "MCP Interface" and "One request policy". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the system boundary (C4 level 1) and the containers inside it (C4 level 2): the application process, the database, the attachment directory, the optional ClamAV container; every inbound surface and every outbound integration; the order in which the process becomes ready to answer; the rules every inbound surface shares (origin, security headers, error envelope).
Out: the numbered start-up steps and every goroutine ([[runtime-and-processes]], [[background-jobs]]); the path one request takes ([[request-lifecycle]]); the package structure ([[layering-and-dependencies]]); the error codes ([[errors-and-envelope]], [[error-codes]]); transactions ([[transactions-and-atomic]]); events and the outbox ([[events-and-outbox]]); environment loading ([[configuration-loading]]); the threat model ([[threat-model]]); the compose files in detail ([[docker-and-compose]]).

## Concepts

- [[glossary#MCP]]: the Model Context Protocol surface AI clients call at `/mcp`.
- [[glossary#MCP connection]]: an AI client connected by OAuth authorisation code with PKCE, through `/oauth/*` and `/.well-known/*`.
- [[glossary#Machine credential]]: an API key or an OAuth client; it reaches `/api/` and `/mcp`.
- [[glossary#Outbox]]: the table every notification is queued in before a worker sends it.
- [[glossary#Reputation]]: the optional outbound hash lookup on quarantined files. The scanner is the other optional check on uploads ([[attachment-scanning]]).
- [[glossary#SAML]] and [[glossary#OIDC]]: the two identity-provider protocols the server fetches metadata or discovery documents for and accepts sign-ins from.
- [[glossary#Webhook]]: an outbound HTTP POST to an administrator-configured URL.
- **Layering in one sentence.** `main` builds stores, then services, then the `Server`; the layers and the recorded departures from them (no domain package imports a package of the module outside `internal/domain`, which a test enforces) are in [[layering-and-dependencies]].

## Data

| Store | Role here | Data note |
|---|---|---|
| PostgreSQL database (all 50 tables, created by 95 up migrations numbered `000001` to `000097`; `000048` and `000086` do not exist) | every piece of durable state, including sessions, rate-limit counters, the notification outbox and settings | [[erd-overview]] |
| Attachment directory (`ATTACHMENT_DIR`, default `/data/attachments`) | uploaded file bytes; the rows that describe them are in the database | [[data-attachments]] |
| Files embedded in the binary | the SQL migrations (`migrations/*.sql`, 176 files: 88 up and 88 down), the built SPA (`dist`) and the email templates (`templates/*.tmpl`, 27 files); read only | [[runtime-and-processes]] |

The counts are of the files in the tree at the verified commit (counted by script); the table count is the number of distinct `CREATE TABLE` targets across the up migrations. (src: backend/internal/database/migrate.go#migrationsFS) (src: backend/internal/ui/ui.go#FS) (src: backend/internal/server/notify/email.go#templateFS)

## Rules

### One process, one port

1. One process serves everything on one TCP port (`HTTP_PORT`, default 8080). The root mux has exactly these registrations: `/mcp` and `/mcp/` go to the MCP handler already wrapped by `ProtectMCP`; `/api/` and `/health` go to the `Server` (the chi API router); `/.well-known/` and `/oauth/` go to the OAuth router; `/` (everything else) goes to the SPA handler. The mux sits outside the `Server`'s middleware chain, which is why the MCP handler is never mounted bare. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/config/config.go#Config.HTTPPort) (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths) (test: backend/internal/server/oauth_review_test.go#TestRootMux_AwkwardPathsNeverReachSPAOrAPI)
2. The process speaks plain HTTP only and never terminates TLS: `run` ends in `http.Server.ListenAndServe` on `:HTTP_PORT` with ReadTimeout 15 s, WriteTimeout 30 s and IdleTimeout 120 s and no other timeout field set. HTTPS is a reverse proxy's job. The server learns that it is behind HTTPS from `BASE_URL`'s scheme alone, never from a request header: `auth.SecureCookies` is true when `BASE_URL` starts with `https://` (case-insensitive, after trimming space), and that switches on the `Secure` flag of the session cookie and the `Strict-Transport-Security` header. No code reads `X-Forwarded-Proto`. (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: backend/internal/server/security_headers.go#securityHeaders)
3. The listening socket opens last. `run` goes, in this order: install the signal context, `config.Load`, install the JSON logger, probe `ATTACHMENT_DIR` (a failure is a WARN, uploads then answer 503, the server goes on), warn about example secrets, derive the secrets key from `SESSION_SECRET` (`secretsKey`; touches no database), run the migrations, open the pool, check the secrets at rest, resolve the JWT signing key, build the stores and services (email dispatcher, outbox dispatchers, transaction runner, ticket service, session store), build the `Server` (`server.New`), load SAML (`InitSAML`; a failure is a WARN) and OIDC (`InitOIDC`; a failure is a WARN), build the MCP handler and the root mux, check the outbox wiring, start the background goroutines, build `http.Server`, start the shutdown watcher and call `ListenAndServe`. A step that returns an error stops the start (`main` logs `fatal` and exits 1), so until the migrations and the wiring above have finished nothing answers on the port. The numbered steps S1 to S26 are in [[runtime-and-processes]]. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#secretsKey) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
4. The same binary is the operator's command line. `main` refuses a first argument that is not one of `reset-factors`, `unlock`, `prepare-reply-search`, `rotate-secrets`, `adopt-secrets-key`, `unseal-secrets` or `email-twins` (exit 2), runs a named command and exits without starting a server, and starts the server only when there is no argument. See [[cli-subcommands]]. (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/main.go#main) (test: backend/cmd/server/args_test.go#TestServerArgsProblem)
5. `Config.Load` reads 21 environment variables with `envconfig`. Three are required, `DATABASE_URL`, `BASE_URL` and `SESSION_SECRET`: a missing one stops the start. Every other setting an administrator can change lives in the database settings table, not the environment. (src: backend/internal/config/config.go#Load) (src: backend/internal/config/config.go#Config) (spec: DESIGN.md, section "Tech Stack")

### The database

6. PostgreSQL is the only database and holds all durable state. The schema is migrated at every start from SQL files embedded in the binary, before the connection pool opens (`database.MigrateReport`, then `database.New` with application name `go-help-desk`, which pings the server). A build that finds a schema version higher than its own highest up migration refuses to start and changes nothing. (src: backend/internal/database/migrate.go#MigrateReport) (src: backend/internal/database/db.go#New) (spec: DESIGN.md, section "Tech Stack") (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
7. The compose file pins `postgres:17-alpine` for the `db` service and publishes its port on the loopback interface only (`127.0.0.1`, port `${DB_PORT:-5432}`). (src: docker/docker-compose.yml:9) (src: docker/docker-compose.yml:22)

### Rules every inbound surface shares

8. The API router and every MCP route sit behind one origin guard, `originGuard`, installed before authentication and the same for every caller. A request is refused `403 origin_not_allowed` when it carries an `Origin` header that is not exactly the origin of `BASE_URL` (one header only; scheme, host and port compared with the default port filled in; `null`, a path, userinfo or an escape refused), whatever the method and whatever the credential. A request with no `Origin` passes, except that a method other than GET, HEAD and OPTIONS with no `Origin` and a `Sec-Fetch-Site` header must say `same-origin` or `none`, and is refused for any other value. Two exemptions, each `POST` and the exact path: `/api/v1/auth/saml/acs`, which the identity provider's form posts from its own origin, and `/api/v1/auth/saml/slo`, a landing that reads nothing and redirects. A `BASE_URL` with no usable origin refuses every request that carries an `Origin`. The SPA handler and the OAuth router are not behind it. (src: backend/internal/server/origin_guard.go#originGuard) (src: backend/internal/server/origin_guard.go#originGuard.refuses) (src: backend/internal/server/mcp_origin.go#originPolicy.allows) (src: backend/internal/server/origin_guard.go#samlACSPath) (src: backend/internal/server/origin_guard.go#samlSLOPath) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (test: backend/internal/server/mcp_origin_test.go#TestOriginPolicy_Allows)
9. The browser loads the SPA from the same origin as the API, so the SPA and the API must be served from the address in `BASE_URL`. At start the server logs the one origin it accepts, or a WARN when `BASE_URL` has none. (src: backend/cmd/server/main.go#emitOriginLine) (test: backend/cmd/server/originline_test.go#TestEmitOriginLine)
10. The API router, the MCP chain, the OAuth router and the SPA handler each set, before their handler runs, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin` and a `Content-Security-Policy` (the default policy unless the handler chooses its own); `Strict-Transport-Security: max-age=31536000` is added when `BASE_URL` is https, and `Cache-Control: no-store` on any path under `/api/`, `/oauth/` or `/mcp` (a handler may set its own value over it). The mux's own path-cleaning redirects are not written by one of the four and carry none of these. See [[headers-and-csp]]. (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/spa.go#NewSPAHandler) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet) (test: backend/internal/server/oauth_server_test.go#TestOAuthHandler_OuterStack)
11. Every refusal the API router writes is the JSON envelope `{"error":{"code":"...","message":"..."}}` served as `application/json` (`apierr.Write`), with these exceptions on the API router: `GET /api/v1/logo` and `GET /api/v1/branding/icons/{file}` answer a missing file with plain-text `http.NotFound`; the attachment download answers an unsatisfiable `Range` with `http.ServeContent`'s plain-text `416` and a failed `If-Match` or `If-Unmodified-Since` with its `412` and no body (see [[errors-and-envelope]] rules 1 and 20); the SAML and OIDC browser routes answer a refusal as a `303` redirect to `/login?error=<code>`, not as JSON (rule 19 and rule 32 there). Under `/mcp` the MCP library also writes a few plain-text or JSON-RPC answers of its own (rule 13). The handlers, the authentication middleware and the router's 404 and 405 otherwise all write the envelope. A fault that no handler classified is `500 internal_error` "an internal error occurred", and a panic in a handler before the response has started is the same answer (`jsonRecoverer`). A transaction whose COMMIT returns an error may have been saved, so it is answered `500 outcome_unknown` "the change may have been saved; check before trying again", and an MCP tool returns a tool error with the same sentence (prefixed with the operation name). Two whole surfaces do not use the envelope: the OAuth router answers `{"error": code, "error_description": text}` (RFC 6749), and the SPA handler's refusals are Go's plain-text `404 page not found`. See [[errors-and-envelope]]. (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/recover.go#jsonRecoverer) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/mcp/server.go#storeErr) (src: backend/internal/server/connections.go#oauthError) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved) (test: backend/internal/server/recover_test.go#TestJSONRecoverer_PanicAnswersTheErrorEnvelope) (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters)
12. Every change to a ticket is one transaction: `Runner.InTx` runs the change, writes the outbox rows for the events it raised in the same transaction just before the COMMIT, retries up to three attempts in all when Postgres aborts it for a deadlock or a serialization failure, and wakes the outbox worker after a commit that wrote rows. A rollback therefore leaves no notification row, and a commit cannot leave a change unannounced. See [[transactions-and-atomic]] and [[events-and-outbox]]. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/dbretry/dbretry.go#Attempts) (src: backend/internal/database/dbretry/dbretry.go#IsRetryable)

### MCP

13. AI clients reach `/mcp` (Streamable HTTP) or `/mcp/sse` plus `/mcp/message` (HTTP+SSE); `/mcp/` answers as `/mcp`. Streamable HTTP is stateless: no `Mcp-Session-Id` is issued, every POST is one complete JSON-RPC exchange answered as `application/json`, and GET and DELETE answer `405` in the MCP library's plain text ("Streaming is disabled on this server", "Session termination not allowed"; see [[errors-and-envelope]] rule 21). The SSE transport does keep a session id per stream, in memory, and refuses a `/mcp/message` post whose session id is unknown, closed or was opened by another caller. One actor and credential may hold at most 5 open `/mcp/sse` streams per process (`MaxSSEStreamsPerActor`); the sixth is `429 too_many_streams`. A request body is capped at 1 MiB (`MaxRequestBody`), larger is `413` in the JSON envelope. (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/internal/mcp/server.go#MaxSSEStreamsPerActor) (src: backend/internal/mcp/server.go#MaxRequestBody) (spec: DESIGN.md, section "MCP Interface") (test: backend/internal/mcp/transport_test.go#TestHandler_RoutesBothTransports) (test: backend/internal/mcp/sse_cap_test.go#TestSSEReserve_ConcurrentCallsCannotPassTheCap) (test: backend/internal/mcp/body_limit_test.go#TestHandler_OversizeBodyIs413WithJSONEnvelope)
14. Every MCP route runs, in this order: the origin guard, the `mcp_enabled` switch, the authenticators (session, API key, OAuth client bearer token, then an MCP connection token, which is accepted only here and never on `/api/`), the 401 challenge, the cleanup-only gate, then the role, MFA, per-actor rate limit, provenance and viewer steps. While `mcp_enabled` is off every MCP request is `404 not_found` "MCP is turned off on this help desk", whatever the credential, and turning it off revokes nothing. A setting that cannot be read is `500 internal_error`, neither on nor off. The setting is on when it has no row. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (spec: DESIGN.md, section "MCP Interface") (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_OffIs404ForEveryCredential) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_AnUnreadableSwitchIs500)
15. MCP clients connect through the OAuth endpoints at the root: `GET /.well-known/oauth-protected-resource` (also served at `/.well-known/oauth-protected-resource/mcp`, `/.well-known/oauth-protected-resource/mcp/` and `/.well-known/oauth-protected-resource/mcp/sse`), `GET /.well-known/oauth-authorization-server`, `POST /oauth/register`, `GET /oauth/authorize`, `POST /oauth/token` and `POST /oauth/revoke`. They read no session; `/oauth/authorize` only sets a short-lived binding cookie (`__Host-ghd_connect` on https, `ghd_connect` otherwise) for the consent page and answers with a 302 to the help desk's own `/connect` page (a server fault is `500 server_error` in the OAuth shape). The router answers any origin by CORS (`Access-Control-Allow-Origin: *`, never with credentials) on every route except authorize. The client-credentials token endpoint is not at the root: it is `POST /api/v1/auth/oauth/token` on the API router. (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/oauth_server.go#oauthCORS) (src: backend/internal/server/oauth_authorize.go#connectCookie) (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) (spec: DESIGN.md, section "REST API") (test: backend/internal/server/oauth_server_test.go#TestOAuthCORS) (test: backend/internal/server/oauth_server_test.go#TestOAuthHandler_IgnoresCookies)
16. The OAuth endpoints exist only while MCP connections are effective: the `mcp_connections_enabled` setting is on (off when it has no row), the `mcp_enabled` setting is on, and `BASE_URL` can be an issuer (https, or http on a loopback host; no path other than `/`, no query, no fragment). Otherwise discovery, registration and the token endpoint answer `404 not_found` in the OAuth shape (a path that does not exist answers the same bytes), authorize answers 302 to `/connect?error=unavailable`, and a revoke still succeeds because removing access is always allowed. A fault reading the switches is `500 server_error`. (src: backend/internal/server/mcp_challenge.go#Server.connectionsState) (src: backend/internal/server/connections.go#usableBaseURL) (src: backend/internal/server/oauth_server.go#oauthNotFound) (src: backend/internal/domain/admin/service.go#Service.ReadMCPConnectionsEnabled) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_OffIs404) (test: backend/internal/server/oauth_register_test.go#TestRegister_OffIs404) (test: backend/internal/server/oauth_token_test.go#TestToken_OffIs404) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_OffShowsUnavailablePage) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_WorksWhileOff)

### Outbound parties

17. Outbound mail goes to one SMTP server: `SMTP_HOST` on `SMTP_PORT` (default 587) when the environment sets one, otherwise the server saved on System → Email → Sending. When the environment sets `SMTP_HOST` or `SMTP_FROM`, it wins and the saved server is not used; email is on only when both are set, and with exactly one set the server logs a WARN at start and sends nothing. Otherwise email is on when the saved server is complete and the Send email switch is on. Port 465 speaks TLS from the first byte; every other port uses STARTTLS when the server offers it. A credential is never sent in the clear: if STARTTLS is not offered the send fails when `SMTP_PASSWORD` or `SMTP_USER` is set, and with neither set plain SMTP is allowed only to a peer address that is loopback, RFC 1918 or `fc00::/7`. One delivery is bounded twice by `smtpTimeout` (20 seconds): the dial times out after 20 seconds, and the conversation after the dial has a 20-second deadline, so a delivery can take about 40 seconds. (src: backend/internal/config/config.go#Config.EmailStatus) (src: backend/internal/server/notify/email.go#usesImplicitTLS) (src: backend/internal/server/notify/email.go#sendMail) (src: backend/internal/server/notify/email.go#isPrivateIP) (src: backend/internal/server/notify/email.go#smtpTimeout) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule) (test: backend/internal/server/notify/smtp_tls_test.go#TestSMTPOptionsFor_PortDecidesImplicitTLS) (test: backend/internal/server/notify/smtp_timeout_test.go#TestSendMailWithTimeout_GivesUpOnASilentServer)
18. Notification mail is never sent on the request. The outbox worker sends it, and the verification and password-reset mails are sent by the worker's send-time steps too. The exceptions are the administrator's server test, `POST /api/v1/admin/email/smtp/test`, which sends one short message through the server in force whatever the switch says and answers with the stage it reached, and the administrator's template test, `POST /api/v1/admin/email-templates/{name}/test`, which sends one mail, subject prefixed `[Test] `, synchronously to the signed-in administrator's own address (the request has no recipient field); it answers `503 email_not_configured` when email is off and `502 send_failed` with the SMTP error when the send fails. (src: backend/internal/server/notify/email.go#EmailDispatcher.SendTest) (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/cmd/server/main.go#run) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendGoesOnlyToTheSignedInAdmin) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendWithEmailOffIs503)
19. Uploaded files are scanned by a ClamAV daemon only when a scanner address is set. The saved `attachment_scan_address` setting wins over `CLAMAV_ADDR`, and the address is read on every scan, so moving the scanner needs no restart. The address is `tcp://host:port` or `unix:///path` (an address with neither prefix is dialled as TCP `host:port`). A saved address that cannot be read is an error and never "no address": the upload is answered `500` and nothing is stored. The server dials per scan: it sends `zINSTREAM`, the file in 4,096-byte chunks each with a 4-byte big-endian length, and a zero length, then reads to the NUL that ends every `z`-command reply; the dial times out after 5 seconds and the whole scan after one minute per 25 MiB of file, never less than one minute. A reply ending `FOUND` is infected and one ending `OK` is clean; any other reply, a reply cut off before its NUL, or any failure is `Unavailable`, never clean. (src: backend/internal/antivirus/antivirus.go#New) (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (src: backend/internal/antivirus/antivirus.go#scanTimeoutFor) (src: backend/internal/server/server.go#Server.scanner) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_TheSavedAddressWinsOverTheEnvironment) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning) (test: backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict)
20. With no scanner address and no saved scan policy the effective policy is `off`; with an address and no saved policy it is `required`, which refuses what it cannot scan. The scanner state shown to administrators comes from a `zPING` that must be answered exactly `PONG`. See [[attachment-scanning]]. (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (src: backend/internal/antivirus/antivirus.go#Scanner.Ping) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_DefaultsOnWhetherAScannerIsConfigured) (test: backend/internal/antivirus/antivirus_test.go#TestPing_RequiresAnActualPong)
21. Hash-reputation lookups go to up to four public services, each switched on by its own setting and all off by default: CIRCL hashlookup (`https://hashlookup.circl.lu`, no key), VirusTotal (`https://www.virustotal.com`), MetaDefender (`https://api.metadefender.com`) and PolySwarm (`https://api.polyswarm.network`), each by `GET`. Only the SHA-256 hash is sent, never the file. A lookup is made lazily, only for an attachment that has a hash and a virus name (a quarantined file), while the server lists a ticket's attachments for a staff caller or when staff ask for a re-check; never at upload time and by no background job. See [[attachment-reputation]]. (src: backend/internal/reputation/circl.go#clBaseURL) (src: backend/internal/reputation/virustotal.go#vtBaseURL) (src: backend/internal/reputation/metadefender.go#mdBaseURL) (src: backend/internal/reputation/polyswarm.go#psBaseURL) (src: backend/internal/server/reputation.go#Server.addReputation) (src: backend/internal/server/handler_attachments.go#Server.handleListAttachments) (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (src: backend/internal/server/handler_attachments.go#Server.newReputationProvider)
22. Webhooks are outbound HTTP POSTs to administrator-configured `http://` or `https://` URLs. In the production wiring every subscribed hook gets its own queued delivery that the outbox worker sends through the SSRF-guarded HTTP client (`safehttp.Client`, 10 seconds); a redelivery queues a new row and sends nothing itself. `safehttp.ValidateURL` checks the URL when a webhook is created, and when an update names a URL. See [[webhooks]] and [[ssrf-and-outbound]]. (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver) (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/safehttp/safehttp.go#ValidateURL) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook)
23. The server fetches SAML IdP metadata (at start, when an administrator saves the SAML settings, and on an hourly tick), fetches OIDC discovery documents and key sets (at start, on save, on the hourly tick while an enabled provider is not loaded, and the key set when it needs it), and sends the OIDC authorisation code to the provider's token endpoint to exchange it. A save whose metadata URL cannot be loaded is refused and nothing is stored. Every one of those fetches goes through one client (`idpClient`): a 15-second timeout, a cap on each response body (4 MiB for SAML metadata, 1 MiB for an OIDC discovery document or key set), and an https start URL is never redirected to anything but https, with a refusal that names the host. An OIDC provider whose issuer is https is also refused when its discovery document names an authorisation, token or key-set endpoint that is not https. When the stored SAML settings are unchanged since the middleware was built, the hourly refresh re-reads the metadata URL under limits: it fetches only an https URL, keeps the running middleware when the EntityID changed or the signing-certificate set gained a certificate, and applies a removal of certificates. When the stored settings differ (an administrator saved on another replica) it loads them as a save does. The browser, not the server, reaches the identity provider for sign-in and comes back to `POST /api/v1/auth/saml/acs` or `GET /api/v1/auth/oidc/callback`. (src: backend/internal/server/server.go#Server.InitSAML) (src: backend/internal/server/server.go#Server.InitOIDC) (src: backend/internal/server/server.go#Server.RefreshSSO) (src: backend/internal/server/server.go#Server.RefreshSAML) (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.Exchange) (src: backend/internal/server/routes.go#Server.authRouter) (spec: DESIGN.md, section "REST API") (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_RefusesEndpointsThatAreNotHTTPSOnAnHTTPSIssuer) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_RedirectPolicy)
24. The opt-in update check asks the GitHub releases API (`https://api.github.com/repos/PubliciaLLC/go-help-desk/releases/latest`) with one `GET` carrying only `User-Agent: go-help-desk` and `Accept: application/vnd.github+json`: no version, identifier, query string, cookie or body. A goroutine checks once at start and then every hour, and a request is made only while `update_check_enabled` is on (off when it has no row) and at least 7 days (`Interval`) have passed since the last recorded attempt; it records the attempt before asking, so a restart does not ask again. See [[update-check]]. (src: backend/internal/updatecheck/updatecheck.go#Checker.Run) (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (src: backend/internal/updatecheck/updatecheck.go#Interval) (src: backend/internal/updatecheck/updatecheck.go#ReleasesURL) (spec: DESIGN.md, section "Update check (opt-in, #170)") (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_RequestIsExactlyTheFixedOne)

### The compose stack

25. The compose file has four services and two bridge networks. `db` is on `backend`; `clamav` (profile `antivirus`, so it starts only when that profile is enabled; image `clamav/clamav:stable` on `linux/amd64`) is on `antivirus` only; `attachments-init` (no network, runs once as root to make `./data/attachments` owned by 100:101) must finish before `app`; `app` publishes `${HTTP_BIND:-8080}:8080` and is on both networks. ClamAV therefore cannot reach the database. See [[docker-and-compose]]. (src: docker/docker-compose.yml:1) (src: docker/docker-compose.yml:39) (src: docker/docker-compose.yml:47) (src: docker/docker-compose.yml:58) (src: docker/docker-compose.yml:100) (src: docker/docker-compose.yml:134) (src: docker/docker-compose.yml:136) (src: docker/docker-compose.yml:191)

## Edge cases

1. `/mcp` without a trailing slash: it is registered as well as `/mcp/`, so the mux does not answer 307 before the MCP chain runs. A `POST /mcp` with no credential and no `Origin` is `401 unauthorized` from the MCP chain. The Go tests pin the first through the real root mux and the second through `ProtectMCP`; the CI smoke step checks both against the built image. (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication) (src: .github/workflows/ci.yml:647)
2. A path under `/api/`, `/mcp/`, `/oauth/` or `/.well-known/` that reaches the SPA handler is answered 404 and never with `index.html`. The 404 is Go's plain-text `404 page not found`, not the JSON envelope. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths) (test: backend/internal/server/oauth_review_test.go#TestRootMux_AwkwardPathsNeverReachSPAOrAPI)
3. No scanner address is configured: the server logs a WARN `attachment scanning is OFF: no scanner address is configured` (with the `impact` and `fix` attributes) at every start, and with no saved policy uploads are accepted unscanned. The warning looks at the address only: a saved policy of `required` with no address still refuses every upload. (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_DefaultsOnWhetherAScannerIsConfigured)
4. `BASE_URL` has no usable origin (for example `ftp://helpdesk.example.com`): the server still starts, passkeys turn off, and every request that carries an `Origin` is refused `403 origin_not_allowed`; a request with no `Origin` goes on to authentication. (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed) (test: backend/cmd/server/originline_test.go#TestEmitOriginLine)
5. The identity provider's `POST /api/v1/auth/saml/acs` with a foreign `Origin`, `Origin: null` or a cross-site `Sec-Fetch-Site` passes the origin guard; the same `Origin` on `GET` of that path, on a longer path, or on a sibling route is refused. `POST /api/v1/auth/saml/slo` passes in the same way. (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLSLOIsExempt)
6. A browser form post from a sibling subdomain or another port of the same host carries an `Origin` that differs from `BASE_URL`'s, and is refused before authentication whatever cookie it carries. (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication)
7. A ClamAV reply that stops before its NUL terminator (`stream: OK` cut short, a half-written signature name, `FOUND` without the terminator) is not a verdict: the scan is `Unavailable`, and the policy decides whether the upload is refused. (test: backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable)
8. An SMTP server with `SMTP_PASSWORD` set that does not offer STARTTLS: the send fails and no credential goes out. (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule)
9. A database already migrated by a newer release than this build: the process refuses to start with "database is at schema N, newer than the M this build knows: refusing to start on a schema from a newer release" and applies nothing. (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)

## Flows

```mermaid
flowchart LR
    browser["Browser: staff, requesters, guests"]
    ai["AI client: MCP"]
    script["Script or integration: API key, OAuth client"]
    proxy["Reverse proxy, TLS (operator's)"]
    app["Go Help Desk process: one binary, one port"]
    db[("PostgreSQL")]
    files[("Attachment directory")]
    clam["ClamAV daemon (optional)"]
    smtp["SMTP server"]
    rep["Reputation APIs: CIRCL, VirusTotal, MetaDefender, PolySwarm (optional)"]
    hooks["Webhook targets"]
    idp["SAML / OIDC identity providers"]
    gh["GitHub releases API (opt-in)"]
    browser -->|HTTPS| proxy
    ai -->|HTTPS| proxy
    script -->|HTTPS| proxy
    proxy -->|HTTP| app
    app -->|SQL| db
    app -->|file I/O| files
    app -->|clamd INSTREAM over TCP or unix socket| clam
    app -->|"SMTP (also the admin test mail, sent from a request)"| smtp
    app -->|HTTPS GET| rep
    app -->|"HTTP or HTTPS POST"| hooks
    app -->|"HTTPS: metadata, discovery, keys, code exchange"| idp
    idp -.->|browser redirect or POST back| browser
    app -->|HTTPS GET| gh
```

System context (C4 level 1): who calls the process and whom it calls. The reverse proxy is optional and outside the product. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/cmd/server/main.go#run)

```mermaid
flowchart TB
    subgraph process["Go Help Desk process"]
        mux["Root ServeMux"]
        api["/api/ and /health: chi router + middleware"]
        mcp["/mcp, /mcp/: ProtectMCP + MCP handler"]
        oauth["/.well-known/, /oauth/: OAuth router"]
        spa["Everything else: SPA handler (embedded files)"]
        svc["Domain services"]
        stores["Database stores (sqlc)"]
        workers["Background goroutines: outbox worker, sweeps"]
        mux --> api
        mux --> mcp
        mux --> oauth
        mux --> spa
        api --> svc
        mcp --> svc
        oauth --> svc
        svc --> stores
        workers --> stores
    end
    stores --> pg[("PostgreSQL")]
```

Containers inside the process (C4 level 2). The MCP tools call the same `Server` doors the REST handlers call. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/cmd/server/main.go#run)

## Interfaces

### REST

All REST routes live under `/api/v1/` plus `GET /health`; the route list is in [[route-map]]. `GET /health` answers `200 {"status":"ok"}` and is the liveness check. Its handler touches no database, but `/health` sits on the `/api/` chain, so a session cookie or key on the request is still looked up before the handler (see [[request-lifecycle]] rule 2), and the origin guard applies to it. (src: backend/internal/server/server.go#Server.handleHealth) (src: backend/internal/server/server.go#Server.buildRouter) (spec: DESIGN.md, section "REST API") (test: backend/internal/server/server_test.go#TestHealth)

### MCP tools

Served at `/mcp` (Streamable HTTP), `/mcp/sse` and `/mcp/message` (SSE). The tool list is in [[mcp-tools]].

### UI

The SPA is built from `frontend/` and embedded in the binary; see [[frontend-architecture]].

### Every party, direction and protocol

| Party | Direction | Protocol and address | Who starts it | Bound |
|---|---|---|---|---|
| Browser (staff, requesters, guests) | in | HTTP to the one port (HTTPS at the proxy); the SPA and `/api/v1/` | the browser | `http.Server` ReadTimeout 15 s, WriteTimeout 30 s, IdleTimeout 120 s |
| AI client | in | `/mcp`, `/mcp/sse`, `/mcp/message`; connects through `/.well-known/*` and `/oauth/*` | the client | 1 MiB request body; 5 SSE streams per actor and credential |
| Script or integration | in | `/api/v1/` with an API key, or an OAuth client's bearer token from `POST /api/v1/auth/oauth/token` | the script | as the browser |
| Reverse proxy | in, intermediary | plain HTTP to the port; its `X-Forwarded-For` is believed only from an address in `TRUSTED_PROXIES` | the proxy | none in the product |
| PostgreSQL | out | SQL over `DATABASE_URL`, through a `pgxpool` pool | this process, at start (migrations, then the pool) and on every request or job | the pool's defaults, apart from the application name `go-help-desk` and the ping at start; a second pool of 2 connections serves what a ticket transaction reads outside itself ([[transactions-and-atomic]], rule 26) |
| Attachment directory | out | file I/O under `ATTACHMENT_DIR` | the upload and download handlers | the transfer deadlines of those handlers |
| ClamAV | out | clamd `INSTREAM` over `tcp://host:port` or `unix:///path`, per scan; `PING` for the administrator's scanner state | the upload handler, the settings page | dial 5 s; scan one minute per 25 MiB, at least one minute |
| SMTP server | out | SMTP on the server in force (`SMTP_HOST:SMTP_PORT`, or the saved one), TLS by port as in rule 17 | the outbox worker; the template test and the server test from a request | one 20 s budget for the dial and the conversation together (the server test: 10 s) |
| Reputation services | out | HTTPS `GET` of the hash to each enabled provider | the server, while rendering a quarantined attachment | CIRCL 3 s; the others 15 s; one request-wide deadline |
| Webhook targets | out | HTTP or HTTPS `POST`, through the SSRF-guarded client | the outbox worker | 10 s; a redirect is not followed |
| SAML identity provider | out and in | `GET` of the metadata URL; the browser posts the assertion to `/api/v1/auth/saml/acs` | the server (start, save, hourly); the browser for sign-in | 15 s; body at most 4 MiB |
| OIDC identity provider | out and in | `GET` of discovery and key set, `POST` of the code to the token endpoint; the browser returns to `/api/v1/auth/oidc/callback` | the server (start, save, the hourly retry, sign-in); the browser for sign-in | 15 s; a discovery document or key set at most 1 MiB |
| GitHub releases API | out | HTTPS `GET`, once a week at most | the update-check goroutine | 10 s |

(src: backend/cmd/server/main.go#run) (src: backend/internal/antivirus/antivirus.go#New) (src: backend/internal/server/notify/email.go#smtpTimeout) (src: backend/internal/reputation/circl.go#clTimeout) (src: backend/internal/reputation/client.go#newClient) (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/domain/auth/saml.go#metadataFetchTimeout) (src: backend/internal/domain/auth/oidc.go#oidcFetchTimeout) (src: backend/internal/domain/auth/oidc.go#oidcMaxResponseBytes) (src: backend/internal/updatecheck/updatecheck.go#DefaultTimeout)

## Configuration

| Variable | Effect on the system context | Note |
|---|---|---|
| `HTTP_PORT` | the one listening port, default 8080 | [[env-vars#HTTP_PORT]] |
| `BASE_URL` (required) | the one accepted browser origin, the link host in mail, cookie `Secure` and HSTS, the passkey relying party, the MCP issuer | [[env-vars#BASE_URL]] |
| `DATABASE_URL` (required) | the PostgreSQL server | [[env-vars#DATABASE_URL]] |
| `SESSION_SECRET` (required) | the session keys and the key that seals stored secrets; under 32 bytes stops the start before the migrations | [[env-vars#SESSION_SECRET]] |
| `ATTACHMENT_DIR` | the attachment directory, default `/data/attachments` | [[env-vars#ATTACHMENT_DIR]] |
| `CLAMAV_ADDR` | the scanner, unless the saved setting overrides it | [[env-vars#CLAMAV_ADDR]] |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | the mail server, or the one saved on System → Email → Sending when the environment sets neither; with the environment, email is on only with both `SMTP_HOST` and `SMTP_FROM` | [[env-vars#SMTP_HOST]] |
| `TRUSTED_PROXIES` | which connecting addresses are proxies whose `X-Forwarded-For` is believed | [[env-vars#TRUSTED_PROXIES]] |

The other 9 of the 21 variables (the rate limits, `SETUP_TOKEN`, `JWT_SECRET`, `SLA_ENABLED`, `APP_ENV`, `LOG_LEVEL` and the rest) do not shape the boundary; see [[env-vars]].

Settings that switch an integration on or off at run time: [[settings-keys#mcp_enabled]], [[settings-keys#mcp_connections_enabled]], [[settings-keys#update_check_enabled]], [[settings-keys#attachment_scan_address]], [[settings-keys#attachment_scan_policy]] and the reputation provider switches and keys ([[attachment-reputation]]).

## Events and audit

Not applicable: this note describes the boundary. Events leave the process only through the outbox worker (mail and webhooks); see [[events-and-outbox]].

## Security notes

- The API router and the MCP chain sit behind the origin guard. The OAuth router does not: it reads no session cookie, so a foreign origin can borrow nothing there. The SPA handler does not either; it serves embedded files and the `index.html` shell, whose head block carries the site name and icon. (src: backend/internal/server/handler_site_icon.go#Server.ShellHead) See [[request-policy]] and [[adr-0018-one-request-policy]].
- Outbound webhook calls go through the SSRF guard; see [[ssrf-and-outbound]] and [[adr-0027-outbound-address-checks]]. No other outbound call does: the SAML metadata fetch, the OIDC calls, the reputation lookups and the release feed use ordinary HTTP clients, and the SAML and OIDC fetches are deliberately not address-guarded because a self-hosted identity provider is commonly on the private network. [[ssrf-and-outbound]] records where the `safehttp` package comment and the SAML and OIDC code comments differ. (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider)
- In the compose stack ClamAV sits on its own network, so it cannot reach the database. (src: docker/docker-compose.yml:5) (src: docker/docker-compose.yml:58)
- A password or user name is never sent to an SMTP server in the clear (rule 17).
- The trust boundaries and threats are in [[threat-model]].

## Tests that pin it

- `backend/internal/server/oauth_server_test.go#TestRootMux_Paths`: each root path reaches the handler named above.
- `backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths`: the SPA never answers an API, MCP or OAuth path.
- `backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows`: the origin guard, case by case, including the SAML exemption.
- `backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_OffIs404ForEveryCredential`: the `mcp_enabled` switch.
- `backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication`: the MCP origin check runs before any credential is tried.
- `backend/cmd/server/scanwarning_test.go#TestScanningOffWarning`: the start-up warning when no scanner is set.
- `backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating`: a short `SESSION_SECRET` stops the start before the migrations.
- `backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule`: every row of the SMTP TLS rule.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_RequestIsExactlyTheFixedOne`: the one request the release check makes.

## Rebuild checklist

- [ ] C1 n/a: no single table; the data store is listed with a link to [[erd-overview]]
- [ ] C2 the root paths are listed (rule 1 and rule 15); the full route list is [[route-map]]
- [ ] C3 the MCP surface is named (rules 13 and 14); tools are [[mcp-tools]]
- [ ] C4 the environment variables that shape the boundary are listed; settings that switch an integration are linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: events are [[events-and-outbox]]
- [ ] C7 n/a: the UI is [[frontend-architecture]]
- [ ] C8 pinning tests named
- [ ] C9 related ADRs linked: [[adr-0018-one-request-policy]], [[adr-0027-outbound-address-checks]], [[adr-0021-mcp-connections-oauth-pkce]], [[adr-0024-one-event-transactional-outbox]]
- [ ] C10 open questions flagged
- [ ] C11 every party, direction, protocol and bound is stated here (Interfaces table and rules 17 to 24)
- [ ] Architecture: a rebuild produces one binary that answers `/api/`, `/health`, `/mcp`, `/mcp/`, `/.well-known/`, `/oauth/` and the SPA on one port, opens the port only after the migrations and the wiring have finished (or, while the stored secrets wait for a migration, serves the maintenance answer on that port, `GET /health` answering 503 `{"status":"maintenance"}`), and refuses to start on a `SESSION_SECRET` under 32 bytes before it touches the schema; `curl -i -X POST http://host:8080/mcp` answers 401 (not 307); `GET /health` answers `{"status":"ok"}`; a request with a foreign `Origin` on `/api/` or `/mcp` answers 403 `origin_not_allowed`.

## Open questions

None open. `GET /health` is a liveness check that touches no database, which is what DESIGN.md calls it (spec: DESIGN.md, section "REST API"); nothing in the compose file or the Dockerfile runs it as a container health check.
