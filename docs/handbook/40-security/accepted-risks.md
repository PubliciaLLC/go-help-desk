---
title: Accepted risks
type: note
area: security
owner_area: security
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_attachments.go
  - backend/internal/domain/auth/jwtsecret.go
  - backend/internal/safehttp/safehttp.go
  - backend/internal/middleware/auth.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/database/userstore/factor_change.go
design_sections:
  - Attachment scanning
  - Authentication Methods
  - Other protections
  - Identity provider lockout guard (#300)
  - Credential Scopes
  - A credential's life follows its owner's (C-03, F5)
  - Endpoints
  - Connections die with the owner's authority, and with recovery
  - Guest Submission (Optional, Off by Default)
  - Notifications (v1)
  - The bus
  - 5. How each consumer matches
  - User Management (Admin)
  - "Routes: one table of who may call what"
  - MCP Interface
  - OIDC (Optional, Off by Default)
  - Restricted sessions and own factor changes
migrations: []
openapi_tags: []
aliases: [risk register, accepted risk]
---
# Accepted risks

This is the register of risks Go Help Desk takes on purpose. Each row is a weakness the
sources state plainly and decide to keep, with the reason, where the decision is recorded,
and the ADR that holds it. A reviewer reads this note to tell a known, accepted gap from a
defect; a rebuilder reads it so as not to "fix" a trade-off that was made deliberately, and not
to widen one by accident.

**Spec:** the passages of `DESIGN.md` that say a behaviour "is accepted", "remains accepted",
is "recorded rather than claimed closed", or is deliberately not done. This note collects them;
DESIGN.md wins on conflict.

> [!warning] Skeleton. This register was started by work package B3 from DESIGN.md and the
> existing ADRs. Work package E3 completes it and the ADR writers (K1 to K3) add ADRs. An ADR link
> is given only when that ADR records the risk; a row without one says "none yet". A row with
> "ADR: none yet" is a gap against the security checklist ("every accepted risk has an ADR").

## Scope

In: risks a source explicitly accepts, with their reason and their ADR.

Out: defects not yet fixed (those follow `SECURITY.md` and are never written here); threats the
model answers ([[threat-model]]); product non-goals that carry no risk ([[product-and-scope]]).

## Concepts

- **Accepted risk**: a weakness a source names and decides to keep, with a reason. It differs from a non-goal (something not built) and from a defect (something wrong).
- **ADR**: the decision record that holds the reason. See [[moc-decisions]].

## Data

Not applicable: this note is a register. Each row names its code.

## How to add a row

1. The source must say the risk is accepted (or "remains accepted", or "recorded rather than
   claimed closed", or that the behaviour is deliberately not done, or a deliberate choice that
   leaves the gap, such as "on purpose" or "deliberately not"). A risk the author thinks is acceptable is not a row; write a
   `> [!question]` in the feature chapter instead.
2. Give the risk, the reason in the source's terms, who decided (owner, issue, review id) when
   recorded, the ADR, and a test if one pins the edge.
3. Keep the row id stable. A risk that is later closed keeps its row, marked closed, with the
   change that closed it.
4. Do not describe an unfixed vulnerability. (doc: SECURITY.md, section "Reporting a Vulnerability")

## The register

| Id | Risk | Why it is accepted | Source | ADR | Pinned by |
|---|---|---|---|---|---|
| AR-01 | An attachment download that carries no `Sec-Fetch-Dest` header is served, so for curl and for browsers older than Chrome 80, Firefox 90 and Safari 16.4 the render-refusal does not apply. | Refusing an absent header breaks curl and older clients; the blob type and `Content-Disposition: attachment` still apply. | code comment on the download handler (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) | [[adr-0004-attachments-download-only]] | `handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered` |
| AR-02 | Script already running on the help desk origin can fetch an attachment's bytes (`Sec-Fetch-Dest: empty` must be allowed) and render them itself. | Nothing on the server can tell that apart from a download; the answer is not writing rendering code, held by a frontend tripwire test. | (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") (spec: DESIGN.md, section "Attachment scanning") | [[adr-0004-attachments-download-only]] | `frontend/src/pages/attachments-download-only.test.tsx` |
| AR-03 | A generated JWT signing key (when `JWT_SECRET` is unset or under 32 bytes) is stored unencrypted in `instance_secrets`. | It sits beside session rows, which are more sensitive; encrypting it with `SESSION_SECRET` would lock it out whenever that secret changed and silently invalidate every OAuth client's token (#454). | (spec: DESIGN.md, section "Authentication Methods") (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) | [[adr-0012-jwt-key-stored-unencrypted]] | `jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore` |
| AR-04 | The SAML metadata URL and the OIDC issuer URL are not address-checked; the server will fetch an internal address there. | A self-hosted identity provider on a private network is a normal topology; the URLs are restricted by who may set them (an administrator session with step-up). | (spec: DESIGN.md, section "Other protections") | [[adr-0027-outbound-address-checks]] | none named |
| AR-05 | The webhook address check uses a closed range list that cannot be complete (an operator's own NAT64 `/96`, ISATAP), does not refuse all of `2001::/23`, and does not restrict ports. | The list cannot name an operator's private prefixes; `2001::/23` holds globally reachable assignments. | (spec: DESIGN.md, section "Other protections") (src: backend/internal/safehttp/safehttp.go#checkIP) | [[adr-0027-outbound-address-checks]] | nearest test: `safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges` (it pins the ranges that are refused, not the gap) |
| AR-06 | A failed webhook delivery stores an error class (`timeout`, `connection`, `tls`) that tells the administrator whether a host and port answered. | Only an administrator can configure a hook, and the class is all they see. | (spec: DESIGN.md, section "Other protections") | [[adr-0027-outbound-address-checks]] | none named |
| AR-07 | The identity-provider lockout guard reads the active-administrator list, decides, then writes the setting; a concurrent role change or second save can slip between. | A deliberate, infrequent action from the settings page, not drivable by an unauthenticated attacker; closing it needs a transaction spanning users and settings. | (spec: DESIGN.md, section "Identity provider lockout guard (#300)") (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) | none yet | none named |
| AR-08 | Promotion revokes nothing: a key issued to a staff member who is then promoted leaves an administrator holding a key another administrator issued. | Recorded as remaining accepted when demotion was made to revoke. | (spec: DESIGN.md, section "Credential Scopes") | none yet | none named |
| AR-09 | The 25-keys-per-account cap is counted in the insert, so two creates at the same instant can pass 25. | It is a tidiness cap, not a control. | (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") (src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount) | none yet | none named |
| AR-10 | The consent page address `/connect?request=<handle>` can appear in a reverse proxy's access log. | The handle is useless without the binding cookie of the browser that started the request; the API paths never carry it. | (spec: DESIGN.md, section "Endpoints") | none yet | none named |
| AR-11 | A stale request learns which kind of recovery happened (`400 invalid_current_password` against `401 session_ended`). | It learns nothing it can use, and its session is dead either way. | (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery") | [[adr-0007-security-epoch]] | none named |
| AR-12 | Send-time timing: one outbox worker per process sends in order, so someone who queues a probe (guest link resend, or signup for another address) and then a mail of their own could time their own mail to learn whether the probe matched. | Needs their own mailbox, crosses a queue shared with every other notification, and is tens to hundreds of milliseconds against seconds of delivery jitter. "Recorded rather than claimed closed." | (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)") | none yet | none named |
| AR-13 | Mail delivery is at least once: a worker that dies between sending and settling sends again, and email has no delivery id, so a duplicate mail can arrive. | Webhooks carry `X-GHD-Delivery` for de-duplication; for email a duplicate is accepted. | (spec: DESIGN.md, section "The bus") | none yet | none named |
| AR-14 | The bounded pattern that hides addresses in an SMTP relay's reply still costs about 0.4 s of worker CPU per megabyte of reply for the worst shapes, on an Apple M4 reference machine (about three times that on a slower server), per attempt. | Bounded to stay linear (#358); the remaining cost is accepted (#389). | (spec: DESIGN.md, section "Notifications (v1)") | none yet | none named |
| AR-15 | A send-time entitlement check can drop a staff mail that was kept at the split if the person stops being entitled between the split and the send. | Outbox rows know nothing of each other. | (spec: DESIGN.md, section "5. How each consumer matches") | none yet | none named |
| AR-16 | In a Teams card a category or group name that contains ` > ` or ` · Assignee: ` reads as an extra level or a second part. | Names are written by administrators; escaping list markers was not done because the subject behaves the same. | (spec: DESIGN.md, section "5. How each consumer matches") | none yet | none named |
| AR-17 | Creating an account over a deleted one checks for a live mixed-case twin with a query that cannot see an uncommitted row, so a mixed-case live row inserted at that instant could slip past. | Nothing writes a mixed-case address, so only legacy, already committed rows exist. "The residual race, stated plainly." | (spec: DESIGN.md, section "User Management (Admin)") | none yet | `database/userstore/admin_create_replaces_deleted_test.go#TestUsersEmail_TwoRowsCannotHoldTheSameAddress` (named in DESIGN; it pins the unique constraint that stops two rows, not the race) |
| AR-18 | Route admission is not deny by default: a route admits machine credentials unless it carries `DenyMachineCredentials`. | Inverting the default would touch every route group; a test now makes every route's class a recorded decision instead. | (spec: DESIGN.md, section "Routes: one table of who may call what") (src: backend/internal/middleware/auth.go#DenyMachineCredentials) | [[adr-0017-route-policy-table]] | `route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed` |
| AR-19 | A no-cors stream `GET /mcp/sse` from a page on a sibling site carries no `Origin`, carries the `SameSite=Lax` cookie and passes authentication. | It is harmless only because the response is opaque to that page; a DNS-rebound page holds no credential. | (spec: DESIGN.md, section "MCP Interface") | none yet | `protect_mcp_origin_test.go#TestMCPOrigin_SSEIsChecked` (the cross-origin case only) |
| AR-20 | OIDC sign-in adopts an existing local account by a verified email address, whatever its password, when the account is active, not a service account, not an administrator, not SAML-federated and not bound to another subject. | It is how a locally provisioned account joins an identity provider; gated by the provider verifying the address and by `allowed_email_domains`. DESIGN says it is "not a hole this rule closes". | (spec: DESIGN.md, section "Credential Scopes") (src: backend/internal/domain/user/service.go#canAdoptByEmail) | none yet | `handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere` |
| AR-21 | Turning on "Require SAML for staff and users" does not revoke sessions already issued by password or OIDC; it applies at the next sign-in. | Same behaviour as for passwords; the check is made at sign-in only. | (spec: DESIGN.md, section "OIDC (Optional, Off by Default)") | none yet | none named |
| AR-22 | An OAuth client token issued before the secret-version claim existed is accepted until it expires (at most one hour), even after the secret is rotated. | Refusing those would log every integration out on upgrade (owner decision D16). | (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/domain/auth/oauth.go#Claims) | none yet | none named |
| AR-23 | `GET /api/v1/site` (public, no session) says whether guest attachment uploads are on and the effective upload limit, which the guest upload route does not disclose (it answers the same 404 whether the setting or the token failed). | Low sensitivity, and the guest ticket's allow-list is left untouched; the guest page needs the value to show or hide an attach button. "Accepted" in the handler's comment. | (src: backend/internal/server/server.go#Server.handleGetSiteConfig) | none yet | none named |
| AR-24 | When `password_rehash_started_at` is missing or does not parse, no hash below the current bcrypt cost is ever refused at sign-in. | "Failing open is deliberate: the alternative is locking everyone out over a damaged row" (code comment); DESIGN: "No deadline recorded, or one that cannot be read, means no refusal." | (src: backend/internal/domain/admin/service.go#Service.PasswordRehashDeadline) (spec: DESIGN.md, section "Local Auth (Default)") | none yet | `domain/admin/password_rehash_test.go#TestAdminService_PasswordRehashDeadline` |
| AR-25 | An administrator whose hash is below cost 12 is never refused after the grace period; the old hash keeps working until that administrator signs in (which upgrades it) or sets a new password. | Administrators are who reset everyone else, setup does not reopen, and email may be off; the owner widened the exemption from the last administrator to all of them. | (spec: DESIGN.md, section "Local Auth (Default)") (src: backend/internal/domain/user/service.go#Service.resetRequired) | none yet | `domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AllAdministratorsAreExempt` |
| AR-26 | `POST /api/v1/auth/oauth/token` has no failure limit and no per-actor limit. | Client secrets are 256 random bits compared through SHA-256, so guessing is not the threat; a bucket keyed on the address or on the client id would let one caller stop every integration's token refresh. | (spec: DESIGN.md, section "OAuth token endpoint (C-09)") (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) | none yet | none named |
| AR-27 | Client-credentials JWTs carry no `iss`, `aud` or `jti`. | The key never leaves the server and only it verifies the token; a second service sharing `JWT_SECRET` is not a supported topology; revocation is the client lookup plus the `sv` claim. | (spec: DESIGN.md, section "OAuth token endpoint (C-09)") (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) | none yet | none named |
| AR-28 | A `SESSION_SECRET` of 32 bytes or more that is a published example or looks like a placeholder does not stop the server (a shorter one does, from `DeriveSessionKeys`): it is logged at ERROR at start and named in `GET /admin/security-warnings`. The same holds for a `JWT_SECRET` of 32 bytes or more that looks like a placeholder without being an exact example: it signs, and it is flagged. | "Refusing to boot would be hostile to anyone kicking the tyres, so this is loud instead" (code comment); DESIGN: `SESSION_SECRET` "is still flagged, not discarded". | (src: backend/cmd/server/main.go#run) (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (spec: DESIGN.md, section "Authentication Methods") | none yet | `config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues` (pins the flag, not the start) |
| AR-29 | A signed webhook delivery still carries the body-only signatures `X-GHD-Signature` and `X-OHD-Signature`, which a captured request can replay; a signing secret stored before the 16-character floor keeps working. | Dropping the headers would silently break receivers that verify them; they are deprecated and removed no earlier than 2.0. A short stored secret is named in the security warnings instead of being refused. | (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)") (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/handler_admin_credentials.go#minWebhookSecretRunes) | none yet | `server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_BodyOnlyHeadersAreUnchanged` |
| AR-30 | A restricted session may still reach three sign-in endpoints (`POST /auth/local/mfa/verify`, `/auth/local/passkey/start`, `/auth/local/passkey/finish`), so a later change to those handlers is reachable by it. | They are how a restricted session proves the factor the account holds now; the allow-list is pinned by a test and every other route is walked. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) | none yet | `server/cleanup_gate_routes_test.go#TestCleanupOnlyAllow_IsPinned` |
| AR-31 | A correct code from a restricted session in a passkey-required role whose account holds no passkey starts a 15-minute enrolment window; a person who walks away is signed out when it ends. | Owner decision: the window is the state a password-and-code sign-in in that role reaches. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) | none yet | `domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode` |
| AR-32 | Someone holding a session, a restricted one included, can spend the account's TOTP attempts and lock TOTP verification for `MFALockDuration`; in a passkey-required role with no passkey yet the owner has no fallback for that time. | The same property held before (an alarm, not a denial of service); the verify route must stay open to a restricted session. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) | none yet | none named |
| AR-33 | Removing the passkey a session signed in with, while another factor remains, restricts that session: the caller loses full access until it verifies. | The dialog warns, and the caller can verify with another factor. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) | none yet | `database/userstore/factor_change_test.go#TestRemoveOwnPasskey_Case3_TiedSessionsAreDeletedCallerRestricted` |
| AR-34 | The TOTP fingerprint is taken over the stored secret, so encrypting the secret at rest later would restrict every TOTP-proved session once; a legacy session (no `ProvedWith`) is trusted at load until the person's first own replacement or removal, so a factor replaced by a direct database edit does not restrict it. | Administrator resets through the application end every session anyway. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/domain/auth/session.go#TOTPFingerprint) (src: backend/internal/domain/auth/session.go#ProofLost) | none yet | `database/userstore/factor_change_test.go#TestRemoveOwnPasskey_LegacySessionsEndOnFirstOwnRemoval` |
| AR-35 | The "Sign out my other sessions" and "Also disconnect connected apps" boxes are unticked by default, so connections survive a restriction and a first factor ends no connection. | Connections are not sessions; the owner ticks the box to end them. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/domain/user/factor_change.go#FactorChangeEnds) | none yet | none named |
| AR-36 | Adding or replacing a factor is two transactions (the factor, then the re-minted session). A recovery that lands between them leaves the factor written and answers the re-mint `401 session_ended`. | No session is minted for a row that is gone; the factor the first write made stands. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/handler_auth.go#Server.mintSession) | none yet | `database/sessionstore/rotate_test.go#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow` |
| AR-37 | The first factor moves no security epoch: it deletes the unproven sessions by id, so a request authenticated before the change and still in flight completes after it. An API key creation (`POST /me/api-keys`) from such a session is written; a connection approval is refused (it checks its session under the account's lock). Connections approved earlier survive the enrolment unless the owner ticks the apps box. | Recorded as a residual risk (Opus S4), accepted for now; the fix would be for the key writer to recheck the restriction under the account's lock, as the passkey add does. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/authstore/authstore.go#Store.CreateAPIKeyFromSession) | none yet | none named |

Test paths in the "Pinned by" column are under `backend/internal/` unless shown in full.

## Rules

Not applicable: this note is a register of decisions, each cited in its row. The rules that
create the risks are in the notes the rows name.

## Edge cases

Not applicable: see each row's "Pinned by" column.

## Flows

Not applicable: a register has no flow.

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

Rows AR-03, AR-04, AR-07 and AR-21 depend on `JWT_SECRET`, the `saml_*` and `oidc_*`
settings and `saml_enabled`. Rows AR-24 and AR-25 depend on `password_rehash_started_at`
and `password_rehash_grace_days`. Row AR-28 depends on `SESSION_SECRET` and `JWT_SECRET`.
See [[env-vars]] and [[settings-keys]].

## Events and audit

Not applicable.

## Security notes

This note is itself the security note. The threats these risks sit beside are in
[[threat-model]].

## Sources still to harvest (for E3 and the ADR writers)

- Each ADR from ADR-0005 to ADR-0028 whose Consequences names a risk: link the ADR in its
  row, or add the row. The ADRs are listed in [[moc-decisions]].
- [[secrets-and-crypto]] (harvested: AR-24 to AR-29; it also explains AR-03 and AR-22), [[ssrf-and-outbound]], [[xss-and-content]], [[request-policy]],
  [[fresh-proof-reauth]], [[credential-lifecycle]]: each E-package note adds the accepted
  risks it finds, with this register's row format.
- DESIGN.md "Threats and what answers each" (MCP connections) and the attachment sections
  ("Attachment scanning", "Reputation lookup", "What an upload actually is") were read only
  for the rows above; E3 reads them in full.

## Tests that pin it

See the "Pinned by" column. Most rows have no test, because an accepted risk is usually the
absence of a control.

## Rebuild checklist

- [x] C1 tables: n/a
- [x] C2 routes: n/a
- [x] C3 MCP: n/a
- [x] C4 settings and env vars linked
- [x] C5 every row cites its source
- [x] C6 events and audit: n/a
- [x] C7 UI: n/a
- [x] C8 pinning tests named where they exist
- [ ] C9 every row links an ADR that records it (open: rows marked "none yet")
- [x] C10 open questions flagged
- [x] C11 each risk and its reason stated in the row
- [ ] Security: every accepted risk has an ADR (E3 and K1 to K3)

## Open questions

> [!question] The B3 brief asked for rows from DESIGN.md passages titled "Accepted risk", "Known gaps" and "Decisions you may want to overrule". DESIGN.md at `verified_at` has no headings or passages with those titles; the phrases occur only in pull-request bodies outside the repository. The rows above come from DESIGN.md's inline "is accepted" and "recorded rather than claimed closed" statements, the existing ADRs and code comments.

> [!question] Rows AR-07 to AR-10, AR-12 to AR-17 and AR-19 to AR-37 have no ADR that records the risk: their ADR column says "none yet", and for AR-08, AR-10 and AR-19 the nearest ADR does not record it. Either an ADR is added for each, or the owner rules that a DESIGN.md sentence is enough for a minor risk. The security checklist currently requires an ADR for every row.
