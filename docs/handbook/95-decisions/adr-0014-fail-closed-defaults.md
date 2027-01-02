---
title: "ADR-0014: What the code does not recognise, or cannot read, refuses"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/middleware/viewer.go
  - backend/internal/server/viewer.go
  - backend/internal/domain/capability/capability.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/connection/allowlist.go
design_sections:
  - "One rule per question: the viewer layer (1.3.0)"
  - The capability table and the parity matrix (1.3.0)
  - Redirect URIs
migrations: []
openapi_tags: []
aliases: [ADR-0014, fail closed defaults]
---
# ADR-0014: What the code does not recognise, or cannot read, refuses

- **Decision status:** Proposed
- **Date:** 2026-11-29 (the viewer type first appears in source in commit 00e61550; the fail-closed read of the scope setting first appears in commit 1725fb8e, the same day; the date the decision was taken is not recorded)
- **Decided by:** not recorded. The specification gives the 1.3.0 viewer principle to the owner (see [[adr-0013-viewer-layer]]), but does not say who decided the fail-closed rules.

## Context

Before 1.3.0, a failed read of `ticket_scope_enforced` read as off, so staff saw every ticket for as long as the read failed. An unrecognised role with enforcement off also saw every ticket. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

The specification adds that "refused" is the value an unfilled capability cell has, so a forgotten cell refuses. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") The redirect allow-list fails closed. (spec: DESIGN.md, section "Redirect URIs")

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

## Decision

Where the code meets a value it does not know, or a read it cannot complete, the answer is the narrowest one. The rules are:

1. **An unknown role is a requester.** `KindOfRole` returns Requester for any role other than `admin` and `staff`. (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
2. **A session not fully signed in is a requester.** `KindOfRole` takes a `fullySignedIn` flag. The server sets it only when MFA has passed and no password change is owed. (src: backend/internal/server/viewer.go#Server.buildViewer) The viewer of another account, built by `viewerForUser`, passes `true` because it reads the stored role, not a session. (src: backend/internal/server/viewer.go#Server.viewerForUser)
3. **No viewer means Anonymous.** The zero `viewer.Viewer` is Anonymous and sees the least. A route that forgot its `BuildViewer` gets Anonymous, not a viewer with more power. (src: backend/internal/middleware/viewer.go#GetViewer)
4. **A failed read answers 500 and the handler does not run.** A failed read of the settings or of a staff member's scope, on a route that builds a viewer, answers `500 internal_error`. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/server/viewer.go#Server.finish)
5. **A stored `ticket_scope_enforced` that is not a boolean reads as on**, on the snapshot path and on the service path. An absent row reads as off, which is the upgrade default. (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom) (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced) (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ValidValuesAndAbsence)
   The code calls `ticket_scope_enforced` the one setting where a damaged value fails closed; other boolean settings do not read a damaged value as on. Four readers on `admin.Service` return an error for a stored value that is not a boolean, and the caller decides what the error answers: `MCPEnabled` (absent is on), `ReadMCPConnectionsEnabled` (absent is off), `SLAEnabled` and `SLAAlertsEnabled`. (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (src: backend/internal/domain/admin/service.go#Service.ReadMCPConnectionsEnabled) (src: backend/internal/domain/admin/service.go#Service.SLAEnabled) (src: backend/internal/domain/admin/service.go#Service.SLAAlertsEnabled) Read through the snapshot, a damaged `guests_show_items` or `users_show_items` reads as off. (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_OtherDamagedValuesStayOff)
6. **An unfilled capability cell refuses.** `Refused` is the zero value of `Cell`. (src: backend/internal/domain/capability/capability.go#Cell)
7. **A capability the table does not hold is refused.** `Require` returns a refusal for a capability with no row. `Require` does not read a cell's gate: a Gated cell answers nil and the door's own setting reader decides, as the parity matrix expects. (An earlier `RequireWith`, which took a reader for the gate, was removed in 1.3.0 because no door called it.) (src: backend/internal/domain/capability/capability.go#Require)
8. **An unusable redirect allow-list answers "unavailable", and one that cannot be read answers a server fault.** A stored value that does not parse makes `ParseAllowList` return an error, which the authorise page turns into "unavailable", never into "no restriction". A read of the setting that fails is not that: `redirectAllowList` returns the read error, logged at `ERROR`. The OAuth authorise and register endpoints answer `500 server_error` (`oauthConnectionsFault`); the consent page routes, request, approve and deny, answer `500 internal_error` (`connectOpen`). (src: backend/internal/server/handler_connect.go#Server.connectOpen) Either way an unreadable restriction never becomes no restriction. (src: backend/internal/domain/connection/allowlist.go#ParseAllowList) (src: backend/internal/server/oauth_register.go#Server.redirectAllowList) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableAllowListIs500) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_ADamagedAllowListStaysUnavailable)
9. **A rate counter that cannot be used refuses.** The request is not let through, and it is not answered `429`. On the three REST routes the cited test calls (a ticket filed with `reporter_email`, a guest submission and a sign-in with a wrong password), the answer is `500`. The first case also checks the code `internal_error` and that no `Retry-After` is sent. (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed) The OAuth token and revoke endpoints answer `500` with the OAuth error `server_error` (`oauthAllow`); the authorize and register endpoints answer the same. (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) There is one exception. The sign-in tarpit only delays. When it cannot read the count, it logs the fault and skips the delay. The attempt then goes on to its count, which refuses if that count fails too. (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) The rate-limit decision is recorded in [[adr-0011-rate-limits-in-database]].

10. **A sign-in policy that cannot be read refuses the sign-in (#741).** `saml_enabled`, `mfa_enabled`, `mfa_enforced_roles`, `passkey_required_roles` and `allowed_email_domains` are read, when a password, SSO, OIDC or SAML sign-in, a signup, the TOTP cleanup step, the removal of one's own passkey or `POST /me/reauth` decides, through readers that return the error: `ReadSAMLEnabled`, `MFARequiredFor`, `PasskeyRequiredFor` and `ReadAllowedEmailDomains`. No row is the default (off, no roles, no domains). A stored switch that does not parse reads as off. A stored list that does not parse is not an empty list: `ReadAllowedEmailDomains` returns an error, and while `mfa_enabled` is on an unreadable role list makes `MFARequiredFor` require a second factor of every role (`PasskeyRequiredFor` answers no for an unreadable passkey list). (test: backend/internal/domain/admin/unreadable_list_test.go#TestUnreadableDomainListIsAnError) (test: backend/internal/domain/admin/unreadable_list_test.go#TestUnreadableMFAListRequiresASecondFactorFromEveryRole) A read that fails answers `500 internal_error` (the OIDC callback redirects to `/login?error=internal_error`), is logged at `ERROR` with the setting's name, and happens before any session is written or any verification link is spent. The older reader `SAMLEnabled` keeps answering off on a fault. Their callers display (the sign-in providers, the signup status, the `/me` re-auth methods, a security warning, the unlock command's notice to the operator). `handleChangePassword`, which used to be an exception, now reads `saml_enabled` with `ReadSAMLEnabled` before it checks the password: a failed read answers 500 `internal_error` and changes nothing (#755). (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (test: backend/internal/server/signin_policy_fault_test.go#TestChangePassword_AnUnreadableSAMLSwitchIs500AndChangesNothing) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredFor) (src: backend/internal/domain/admin/service.go#Service.ReadAllowedEmailDomains) (test: backend/internal/server/signin_policy_fault_test.go#TestSignIn_AnUnreadablePolicyRefusesThePasswordSignIn) (test: backend/internal/server/allowed_domains_fault_test.go#TestSignup_AnUnreadableDomainListIs500)

11. **A fault is a 500, never a refusal (#742).** A session row, an API key, an OAuth client, a guest or copy link token, a ticket, a guest or copy switch, a connections switch, a routing lookup or a file that cannot be read or opened is answered `500 internal_error` (OAuth endpoints `500 server_error`) and logged, and never as "signed out", a bad credential, `404` or "turned off". A fault does not depend on whether the thing asked for is real, so it is no oracle; answering it as a refusal would send a guest to ask for a new link, which rotates the link they hold. The refusals stay what they were: a key, client or token that is not there is the `401` or `404` it was. Each lookup reports `found` apart from `err` (`GuestTokenResolver`, `APIKeyAuthFunc`, `OAuthClientLookupFunc`), `Service.ReadGuestSwitches` and `Service.ReadGuestSubmission` return the read error for the guest and copy switches, and a send-time step that cannot read a switch returns the error so the outbox retries the mail instead of settling it. (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/guestauth.go#GuestTokenResolver) (src: backend/internal/domain/admin/service.go#Service.ReadGuestSwitches) (src: backend/internal/domain/admin/service.go#Service.ReadGuestSubmission) (src: backend/internal/server/mcp_challenge.go#Server.connectionsState) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnAPIKeyLookupFaultIs500) (test: backend/internal/server/guest_door_faults_test.go#TestGuestDoor_ATokenLookupFaultIs500) (test: backend/internal/server/send_time_faults_test.go#TestPrepareCCMail_AnUnreadableSwitchIsRetried) (test: backend/internal/server/routing_faults_test.go#TestRouting_AGroupLookupFaultFailsTheCreate)

12. **A decision's setting that cannot be read is an error, not the default (#755).** Four more decisions read their setting with an erroring twin of a quiet reader, so a database fault cannot read as the permissive default. (a) The password-reset mail's send step reads `saml_enabled` with `ReadSAMLEnabled` after the account-active check; a failed read is returned, so the outbox retries the row, before the budget is charged and before a token is stored (`Service.Send` in the password-reset domain). (b) Key creation reads `api_key_max_lifetime_years` with `ReadAPIKeyMaxLifetimeYears`: no row, a value that does not parse and one out of range still read as the default of 2 years, but a read that fails is `500 internal_error` and makes no key, because the default can be longer than the limit an administrator set. (c) and (d) An upload reads the scanner address with `ReadAttachmentScanAddress` and the scan policy with `ReadAttachmentScanPolicy`: with no address the derived default policy is off, so a fault would store the file unscanned; a failed read refuses the upload (`500`) with nothing stored (`Server.scanner` returns `(nil, err)`). The quiet readers (`SAMLEnabled`, `MFAEnabled`, `PasskeyRequiredRoles`, `APIKeyMaxLifetimeYears`, `AttachmentScanAddress`, `AttachmentScanPolicy`) remain for display, and a static test fails when a function outside a short allow-list of display code and one stricter guard calls one. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (src: backend/internal/domain/admin/service.go#Service.ReadAPIKeyMaxLifetimeYears) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (src: backend/internal/server/server.go#Server.scanner) (test: backend/internal/server/quiet_readers_static_test.go#TestQuietSettingReaders_DecideNothing) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_AnUnreadableSAMLSwitchIsRetriedNotSent) (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyLifetime_AnUnreadableLimitIs500AndMakesNoKey) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScanPolicyIs500NotUnscanned)
13. **An OIDC provider is unloaded only on a successful read of "off".** The hourly sweep reads the OIDC settings with `Service.OIDCSettings`, which returns an error for a failed read (unlike a dropped error, which cannot be told from unset), so a database fault never unloads a working provider; the sweep keeps what runs and tries again next hour. (src: backend/internal/domain/admin/service.go#Service.OIDCSettings) (src: backend/internal/server/server.go#Server.RefreshOIDC)
14. **An unrecognised MFA profile recognises nothing.** `saml_mfa_profile` and `oidc_mfa_profile` read as `none` when unset or damaged, and also when the read itself fails (the quiet reader discards the error), the direction that counts fewer sign-ins as two-factor, and a save of any other value is refused by name (`invalid_saml_mfa_profile`, `invalid_oidc_mfa_profile`). (src: backend/internal/domain/admin/service.go#Service.SAMLMFAProfile) (src: backend/internal/domain/admin/service.go#Service.OIDCMFAProfile) (src: backend/internal/server/handler_admin_settings.go#choiceSettings)

**Since then (#729).** A secret setting is stored sealed under `SESSION_SECRET` (see [[adr-0031-secrets-sealed-under-session-secret]]). A sealed value that does not open is a fault, not a value. `adminstore` `Store.Get` returns an error that wraps `admin.ErrSecretUnreadable`, and its listing (`revealAll`) leaves that row out, so a list reads it as unset. The start-time check logs a warning that names the unreadable locations. (src: backend/cmd/server/main.go#run) The service comment says a caller reads the error as unset, but what a given caller answers is that caller's own decision, and no test in this note pins it. (src: backend/internal/database/adminstore/adminstore.go#Store.Get) (src: backend/internal/database/adminstore/adminstore.go#Store.revealAll) (src: backend/internal/domain/admin/service.go#ErrSecretUnreadable)

The one place where the runtime default is not deny is route admission for machine credentials. A route admits a key or an OAuth client unless it carries `DenyMachineCredentials`. That gap is closed by a test that records a class for every route, not by the router. (spec: DESIGN.md, section "Routes: one table of who may call what") See [[adr-0017-route-policy-table]].

> [!question] Two warning reads are not fail-closed. `Service.TicketScopeEnforced` returns false when its store read fails. (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) Two admin warning paths use it: the warning a PATCH gives when it turns scope enforcement on (src: backend/internal/server/handler_admin_settings.go#Server.scopeEnforcementWarning), and the security-warnings list (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings). On a failed read, the first treats enforcement as off, so it gives the warning even when enforcement was already on (a repeated warning, not a missed one), and the second omits the unscoped-client list, which hides a real warning. (src: backend/internal/server/handler_admin_settings.go#Server.scopeEnforcementWarning) Neither decides access: the viewer path reads the setting through the snapshot, which fails with a 500. The specification's fail-closed rule is stated for routes that build a viewer, so these two are not a breach of it, but they read a fault as off. The owner should decide whether a warning read should fail closed too.

## Consequences

- A role added later, or a stored value that was never written by this code, gives the least power until a rule names it.
- A forgotten capability cell refuses, so the parity matrix will show a `403` for it rather than a silent allow. (see [[adr-0016-parity-matrix-contract]])
- A settings or scope read that fails makes every route that builds a viewer answer `500` until the read works again. A fault is visible to the caller, and no request acts on a half-built viewer.
- Staff lose visibility during a fault rather than gaining it. That is the trade the specification chose.

## Alternatives rejected

- **A failed read means off.** This was the behaviour before 1.3.0, and the specification records the exposure it caused. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
- **An unknown role keeps staff visibility.** The specification records that an unrecognised role with enforcement off saw every ticket. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

## Code that enforces it

- Unknown role and unfinished sign-in: (src: backend/internal/domain/viewer/viewer.go#KindOfRole).
- Failed reads answer 500: (src: backend/internal/middleware/viewer.go#BuildViewer), (src: backend/internal/server/viewer.go#Server.finish).
- Non-boolean scope setting reads as on: (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom).
- Unfilled cell and unknown capability refuse: (src: backend/internal/domain/capability/capability.go#Cell), (src: backend/internal/domain/capability/capability.go#Require).
- Unreadable redirect allow-list: (src: backend/internal/domain/connection/allowlist.go#ParseAllowList), (src: backend/internal/server/oauth_register.go#Server.redirectAllowList).
- Unreadable sign-in policy and lookup faults: (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor), (src: backend/internal/middleware/auth.go#SessionAuth).

## Tests that pin it

- `backend/internal/domain/viewer/viewer_test.go#TestKindOfRole`: the kind for each role, and for a session not fully signed in.
- `backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced`: a damaged stored `ticket_scope_enforced` (`"yes"`, `1`, `null`, `{` and the empty string) reads as on, on both snapshot paths and in the service.
- `backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ValidValuesAndAbsence`: an absent row reads as off.
- `backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter`: an unknown role sees only what a requester sees.
- `backend/internal/server/oauth_authorize_test.go#TestAuthorize_AllowListUnreadableFailsClosed`: an unreadable allow-list shows the "unavailable" page for each malformed value the test sends.
- `backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed`: a rate-limited route refuses when its counter fails.

## Do not "fix"

Do not make an unknown role a staff or administrator role so that a new role "just works". Do not read a failed settings or scope read as off. Do not treat a missing cell as allowed. Do not return a redirect allow-list as unrestricted when it cannot be parsed.

## What would reverse it

A fail-open default would reverse it: a decision that a failed read is "off", or that an unknown role has staff power. That needs a new ADR that supersedes this one, and the tests above would change with it.

## Sources

- (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
- (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- (spec: DESIGN.md, section "Redirect URIs")
- (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
- (src: backend/internal/middleware/viewer.go#BuildViewer)
- (src: backend/internal/server/viewer.go#Server.finish)
- (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom)
- (src: backend/internal/domain/capability/capability.go#Cell)
- (src: backend/internal/domain/connection/allowlist.go#ParseAllowList)
- (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole)
- (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced)
- (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter)
- (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_AllowListUnreadableFailsClosed)
- (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
