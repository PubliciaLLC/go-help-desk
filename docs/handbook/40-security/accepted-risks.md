---
title: Accepted risks
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_attachments.go
  - backend/internal/domain/auth/jwtsecret.go
  - backend/internal/safehttp/safehttp.go
  - backend/internal/middleware/auth.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/domain/auth/idpfetch.go
  - backend/internal/domain/user/federation.go
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/server/notify/format.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/database/userstore/factor_change.go
  - backend/internal/database/atreststore/open.go
design_sections:
  - Attachment scanning
  - Authentication Methods
  - Secrets at rest (1.3.0)
  - Local Auth (Default)
  - Other protections
  - Identity provider lockout guard (#300)
  - Credential Scopes
  - A credential's life follows its owner's (C-03, F5)
  - OAuth token endpoint (C-09)
  - Webhooks (C-08, DE-7, C-15)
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
  - Who may be linked to a single sign-on identity
  - Idempotency-Key (1.3.0)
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
is "recorded rather than claimed closed", or is deliberately not done, the `.claude/CLAUDE.md`
section "Recorded architecture decisions", code comments that say "Accepted", and the ADRs.
This note collects them; DESIGN.md wins on conflict. DESIGN.md itself names two rows of this
register by id (AR-38 and AR-39, in "Secrets at rest (1.3.0)"), and
[[adr-0031-secrets-sealed-under-session-secret]] names AR-38 to AR-42, so those ids must not move.

A row whose ADR column says "none yet" has no ADR that records the risk. Each such row is a gap
against the security checklist item "every accepted risk has an ADR".

## Scope

In: risks a source explicitly accepts, with their reason and their ADR.

Out: defects not yet fixed (those follow `SECURITY.md` and are never written here); threats the
model answers ([[threat-model]]); product non-goals that carry no risk ([[product-and-scope]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Concepts

- **Accepted risk**: a weakness a source names and decides to keep, with a reason. It differs from a non-goal (something not built) and from a defect (something wrong).
- **ADR**: the decision record that holds the reason. See [[moc-decisions]].
- **Pinned by**: the test that holds the edge of the risk in place. Most rows have none, because an accepted risk is usually the absence of a control; a row that names a nearby test says what that test pins and what it does not.

## Data

Not applicable: this note is a register. Each row names its code.

## How to add a row

1. The source must say the risk is accepted (or "remains accepted", or "recorded rather than
   claimed closed", or that the behaviour is deliberately not done, or a deliberate choice that
   leaves the gap, such as "on purpose" or "deliberately not"). A risk the author thinks is
   acceptable is not a row; it goes to the owner as a question.
2. Give the risk, the reason in the source's terms, who decided (owner, issue, review id) when
   recorded, the ADR, and a test if one pins the edge.
3. Keep the row id stable. A risk that is later closed keeps its row, marked closed, with the
   change that closed it.
4. Do not describe an unfixed vulnerability. (doc: SECURITY.md, section "Reporting a Vulnerability")

## The register

| Id | Risk | Why it is accepted | Source | ADR | Pinned by |
|---|---|---|---|---|---|
| AR-01 | An attachment download that carries no `Sec-Fetch-Dest` header is served, so for command-line clients and for browsers older than Chrome 80, Firefox 90 and Safari 16.4 the render refusal does not apply. | Refusing an absent header would break curl and every older client, "which is worse, so the check protects what it can reach"; the blob type and `Content-Disposition: attachment` still apply. | code comment on the download handler (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (spec: DESIGN.md, section "Attachment scanning") | [[adr-0004-attachments-download-only]] | (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered) (its "allowed for no header at all" subtest) |
| AR-02 | Script already running on the help desk origin can fetch an attachment's bytes (`Sec-Fetch-Dest: empty` must be allowed, because an `<a download>` click sends it too) and render them itself. | Nothing on the server can tell that apart from a download; what stops it is not writing that code, held by a frontend tripwire test that matches source text. | (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") (spec: DESIGN.md, section "Attachment scanning") | [[adr-0004-attachments-download-only]] | (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL") |
| AR-03 | A generated JWT signing key (when `JWT_SECRET` is unset or under 32 bytes) is stored unencrypted in `instance_secrets` (row `jwt_signing`). | It sits in the same database as session rows, which are more sensitive; encrypting it with `SESSION_SECRET` would lock it out whenever that secret changed, the key would silently regenerate, and every OAuth client would hold a token the server no longer accepts (#454). | (spec: DESIGN.md, section "Authentication Methods") (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/internal/database/secretstore.go#SecretStore.InsertIfAbsent) | [[adr-0012-jwt-key-stored-unencrypted]] | (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore) (pins that a missing key is generated and stored; no test reads the raw column) |
| AR-04 | The SAML metadata URL and the OIDC issuer URL are not address-checked; the server will fetch an internal address there. Every fetch from an identity provider (SAML metadata, OIDC discovery, the key set and the token exchange) goes through one client that is bounded in time and size (15 seconds for each fetch, a 1 MiB body cap for OIDC and 4 MiB for SAML metadata) and never follows a redirect from https to http, but it does not refuse a private, loopback or link-local address. A save that sets a metadata URL or an issuer fetches it first, and a URL that does not load is refused with a fixed sentence that does not echo the fetch error. | A self-hosted identity provider on a private network is a normal topology, so refusing private addresses would break working installs (code comment); the URLs are restricted by who may set them instead: an administrator session with a fresh proof (`PUT /api/v1/admin/saml`, `PUT /api/v1/admin/oidc` and the `saml_*` and `oidc_*` settings keys are all session-only and step-up). | (spec: DESIGN.md, section "Other protections") (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/server/handler_admin_sso_guard.go#Server.metadataURLLoadRefusal) | [[adr-0027-outbound-address-checks]] | (test: backend/internal/server/handler_admin_saml_spcert_test.go#TestSaveSAMLConfig_MetadataFailureIsNotEchoed) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_DiscoveryFailureIsNotEchoed) (they pin that the fetch error is not echoed, not that an internal address is fetched) |
| AR-05 | The webhook address check uses a closed range list that cannot be complete (an operator's own NAT64 `/96`, an ISATAP address), does not refuse all of `2001::/23`, and does not restrict ports. | The list cannot name an operator's private prefixes; `2001::/23` holds globally reachable assignments. | (spec: DESIGN.md, section "Other protections") (src: backend/internal/safehttp/safehttp.go#checkIP) (src: backend/internal/safehttp/safehttp.go#extraInternalRanges) | [[adr-0027-outbound-address-checks]] | (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_C15RangesDoNotSwallowPublicNeighbours) (pins that `2001:1::1` and `2001:3::1` are allowed; nothing pins ports or operator prefixes) |
| AR-06 | A failed webhook delivery stores an error class on the hook. Of the seven classes (`http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other`), `timeout`, `connection` and `tls` tell the administrator who configured the hook whether a host and port answered. | Only an administrator can configure a hook, and the class is all they see. | (spec: DESIGN.md, section "Other protections") (src: backend/internal/server/notify/webhook.go#DeliveryErrors) | [[adr-0027-outbound-address-checks]] | (test: backend/internal/server/notify/webhook_test.go#TestClassifyDeliveryError) (pins the classification, not the disclosure) |
| AR-07 | The identity-provider lockout guard reads the active-administrator list, decides, then writes the setting; a concurrent role change or second settings save can slip between. The same holds for the guard on saving a non-empty `allowed_email_domains` list and on clearing an administrator's exemption from it (`domainListGuard`). | A deliberate, infrequent action from the settings page, not a path an unauthenticated attacker can drive; closing it would need a transaction spanning the users and settings tables. The code comment on the domain-list guard says it is "not atomic with the write, as refuseIfOrphaning is not: the race is accepted for the same reasons, and the way back is `server unlock`". | (spec: DESIGN.md, section "Identity provider lockout guard (#300)") (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (src: backend/internal/server/handler_admin_sso_guard.go#domainListGuard) | none yet | none |
| AR-08 | A promotion deletes no key whose scopes are all known scopes, so "issue a key for a staff member, then promote them" leaves an administrator holding a key another administrator issued. (A key holding a scope outside every role's ceiling goes on any role change, a promotion included.) | Recorded as remaining accepted when demotion was made to revoke (C-03). | (spec: DESIGN.md, section "Credential Scopes") (src: backend/queries/users.sql:453) | none yet | (test: backend/internal/server/handler_key_lifecycle_test.go#TestKeyLifecycle_PromotionKeepsKeys) |
| AR-09 | The 25-keys-per-account cap is counted in the insert, so two creates at the same instant can both pass 25. | "It is a tidiness cap", "a tidiness limit, not a security boundary" (DESIGN and the comment on `ErrTooManyKeys`). | (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") (src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount) (src: backend/internal/domain/auth/apikey.go#ErrTooManyKeys) | none yet | (test: backend/internal/server/handler_key_lifecycle_test.go#TestCreateAPIKey_26thIs409) (pins the cap, not the race) |
| AR-10 | The consent page address `/connect?request=<handle>` can appear in a reverse proxy's access log. | The handle is useless without the binding cookie of the browser that started the request; the three `/api/v1/connect/*` routes carry it in the JSON body, so the request log never holds one. | (spec: DESIGN.md, section "Endpoints") | none yet | none |
| AR-11 | On the own password change (`PATCH /api/v1/me/password`), a stale request learns which kind of recovery happened: a reset that landed meanwhile answers `400 invalid_current_password`, a stale session `401 session_ended`. | "It learns nothing it can use, and its session is dead either way." | (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery") (src: backend/internal/server/handler_me.go#Server.handleChangePassword) | [[adr-0007-security-epoch]] | (test: backend/internal/server/session_epoch_test.go#TestEpoch_AnOwnPasswordChangeInFlightAcrossAResetChangesNothing) (test: backend/internal/server/password_change_test.go#TestChangePassword_FromSessionEndedInFlightWritesNothing) |
| AR-12 | Send-time timing: each server process sends an outbox channel's rows in order, so someone who queues a probe (a guest link resend, or a signup for another address) and then a mail of their own could time their own mail's arrival to learn whether the probe matched. | It needs their own mailbox, crosses a queue shared with other people's mail on the same channel, and is tens to hundreds of milliseconds against seconds of mail-delivery jitter. "Recorded rather than claimed closed." | (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)") (src: backend/internal/server/notify/outbox.go#Worker) | none yet | none |
| AR-13 | Mail delivery is at least once: a worker that dies between sending and settling sends again after the lease, and email has no delivery id, so a duplicate mail can arrive. | Webhooks carry `X-GHD-Delivery` for de-duplication; "for email there is no such id, and a duplicate mail is accepted." | (spec: DESIGN.md, section "The bus") | none yet | none |
| AR-14 | The bounded pattern that hides addresses in an SMTP relay's reply still costs about 0.4 s of worker CPU per megabyte of reply for the worst shapes on an Apple M4, and about three times that on a slower server, per attempt. | Bounded to stay linear (#358); the remaining cost "is accepted (#389)". | (spec: DESIGN.md, section "Notifications (v1)") | none yet | none |
| AR-15 | The send-time entitlement check can drop a staff mail that was kept at the split if the person stops being entitled between the split and the send. | Rows know nothing of each other. "That is accepted." | (spec: DESIGN.md, section "5. How each consumer matches") | none yet | none |
| AR-16 | In a chat message (Slack, Teams or Discord; the classification and holder lines show wherever the hook's layout asks for them), a category, type, item, group or assignee name that itself contains ` > ` or ` · Assignee: ` reads as an extra level or a second part. | Names are written by administrators, "and this is accepted". Escaping list markers and backslashes in Teams text is not done, because the subject behaves the same. | (spec: DESIGN.md, section "5. How each consumer matches") (src: backend/internal/server/notify/format.go#placementLines) | none yet | none |
| AR-17 | CLOSED by migration 000090 (email addresses ignore case). The row recorded that creating an account over a deleted one (`CreateReleasingDeleted`) checked for a live twin in other capitals with a query that could not see an uncommitted row, so a mixed-case live row inserted at that instant could slip past. Now every address is stored in lower case, the schema refuses any other spelling (`users_email_lower`, `CHECK (email = lower(email))`) and the unique index on `users.email` sees one address in any capitals, over every row. A create that races another for one address meets the index and is refused as taken; `CreateReleasingDeleted` no longer runs a separate live-twin query. | Closed, not accepted: the row keeps its id so that the register's ids stay stable. | (spec: DESIGN.md, section "User Management (Admin)") (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) | none yet | (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_SchemaRefusesAMixedCaseAddress) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_UniqueIgnoringCaseOverDeletedRows) |
| AR-18 | Route admission is not deny by default: a route admits machine credentials unless it carries `DenyMachineCredentials`. | Inverting the runtime default would touch every route group; instead a test makes every route's class a recorded decision. | (spec: DESIGN.md, section "Routes: one table of who may call what") (src: backend/internal/middleware/auth.go#DenyMachineCredentials) | [[adr-0017-route-policy-table]] | (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) |
| AR-19 | A no-cors stream `GET /mcp/sse` from a page on a sibling site carries no `Origin`, carries the `SameSite=Lax` cookie and passes authentication. | It is harmless only because the response is opaque to that page; a DNS-rebound page holds no credential. | (spec: DESIGN.md, section "MCP Interface") | none yet | (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_SSEIsChecked) (the cross-origin case only) |
| AR-20 | A first single sign-on sign-in (OIDC, and since #806 SAML too) adopts an existing local account by the address the identity provider sends, whatever the account's password, when the account is a live, enabled person who is not an administrator and holds no SAML subject and no OIDC subject (`linkRefusal`). For OIDC the provider must also have verified the address (`email_verified`). The link is one guarded statement per provider that asks the same rules again at the write. | It is how a locally provisioned account joins an identity provider; gated by the provider vouching for the address and by `allowed_email_domains`. DESIGN says it is "not a hole this rule closes". Refused answers: a disabled account `account_disabled`, an administrator or an account bound to either provider `account_link_refused`, a service account or a deleted account this provider did not create `email_taken`. | (spec: DESIGN.md, section "Credential Scopes") (spec: DESIGN.md, section "Who may be linked to a single sign-on identity") (src: backend/internal/domain/user/federation.go#linkRefusal) | none yet | (test: backend/internal/server/handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere) (one refusal) |

> [!question] DESIGN "Credential Scopes" still says an OIDC adoption applies to an account that is "not federated through SAML and not bound to another OIDC subject"; the code (`linkRefusal`) and DESIGN "Who may be linked to a single sign-on identity" refuse an account bound to either provider at all, and both providers now link by address. This row follows the code. Which text is meant for "Credential Scopes"?

| AR-21 | Turning on "Require SAML for staff and users" (`saml_enabled`) does not revoke sessions already issued by password or OIDC; it applies at the next sign-in. | "The check is made at sign-in only", the same for passwords. | (spec: DESIGN.md, section "OIDC (Optional, Off by Default)") (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) | none yet | none |
| AR-22 | An OAuth client token issued before the secret-version claim (`sv`) existed is accepted until it expires (at most one hour), even after the secret is rotated. | "Refusing those would log every integration out on upgrade" (owner decision D16, in the code comment). | (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/domain/auth/oauth.go#Claims.SecretVersion) | none yet | (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion) (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_ReplacesTheSecretAndRevokesTokens) |
| AR-23 | `GET /api/v1/site` (public, no session) says whether guest attachment uploads are on (`guest_attachments_enabled`) and, while those or copy-link uploads (`ticket_cc_attachments_enabled`, see [[copy-recipients]]) are on, the effective size limit, the per-ticket count and the hourly upload figure. The guest upload route does not disclose this: it answers the same 404 whether the setting or the token failed. | "Accepted (low sensitivity, and the guest ticket's allow-list stays untouched)" (handler comment); the guest page has no session and needs the values to show or hide an attach control. | (src: backend/internal/server/server.go#Server.handleGetSiteConfig) | none yet | (test: backend/internal/server/handler_guest_attachments_setting_test.go#TestSiteConfig_SaysWhetherGuestsMayAttachAndTheEffectiveLimit) |
| AR-24 | When `password_rehash_started_at` is missing or its read fails, no hash below the current bcrypt cost is refused at sign-in. (A stored value that cannot be decoded is not part of this: it counts as long past.) | "a database fault must not lock everyone out" (code comment); DESIGN: "No deadline recorded, or a read that fails, means no refusal". | (src: backend/internal/domain/admin/service.go#Service.PasswordRehashDeadline) (spec: DESIGN.md, section "Local Auth (Default)") | none yet | (test: backend/internal/domain/admin/password_rehash_test.go#TestAdminService_PasswordRehashDeadline) |
| AR-25 | An administrator whose hash is below cost 12 is never refused after the grace period; the old hash keeps working until that administrator signs in (which upgrades it) or sets a new password. | Administrators are who reset everyone else, setup does not reopen, and email may be off; the owner widened the exemption from the last administrator to all of them. | (spec: DESIGN.md, section "Local Auth (Default)") (src: backend/internal/domain/user/service.go#Service.resetRequired) | none yet | (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AllAdministratorsAreExempt) |
| AR-26 | `POST /api/v1/auth/oauth/token` has no failure limit and no per-actor limit. | Client secrets are 256 random bits compared through SHA-256, so guessing is not the threat; a bucket keyed on the address, or on the client id, which anyone can send, would let one caller stop every integration's token refresh. There is no actor yet for the per-actor limit. | (spec: DESIGN.md, section "OAuth token endpoint (C-09)") (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) | none yet | none |
| AR-27 | Client-credentials JWTs carry no `iss`, `aud` or `jti`. | The key never leaves the server and only it verifies the token; a second service sharing `JWT_SECRET` is not a supported topology; revocation is the client lookup plus the `sv` claim on every request. | (spec: DESIGN.md, section "OAuth token endpoint (C-09)") (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) | none yet | none |
| AR-28 | A `SESSION_SECRET` of 32 bytes or more that is a published example or looks like a placeholder does not stop the server: it is logged at ERROR at start and named in `GET /api/v1/admin/security-warnings`. (A shorter one does stop it, at `secretsKey`, before the database is touched.) The same holds for a `JWT_SECRET` of 32 bytes or more that looks like a placeholder without being an exact example: it signs, and it is flagged. | "Refusing to boot would be hostile to anyone kicking the tyres, so this is loud instead" (code comment); DESIGN: `SESSION_SECRET` "is still flagged, not discarded". | (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (spec: DESIGN.md, section "Authentication Methods") | none yet | (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues) (pins the flag, not the start) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating) (the short case) |
| AR-29 | A signed webhook delivery still carries the body-only signatures `X-GHD-Signature` and `X-OHD-Signature`, which a captured request can replay; a signing secret stored before the 16-character floor keeps working. | Dropping the headers would break receivers that verify them; they are deprecated and "removed no earlier than 2.0". A short stored secret is named in the security warnings instead of being refused. | (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)") (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/handler_admin_credentials.go#minWebhookSecretRunes) | none yet | (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_BodyOnlyHeadersAreUnchanged) |
| AR-30 | A restricted session may still reach three sign-in endpoints (`POST /api/v1/auth/local/mfa/verify`, `/api/v1/auth/local/passkey/start`, `/api/v1/auth/local/passkey/finish`), so a later change to those handlers is reachable by it. | They are how a restricted session proves the factor the account holds now; "the pin test and the route walk must stay strict". | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) | none yet | (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyAllow_IsPinned) |
| AR-31 | A correct code from a restricted session in a passkey-required role whose account holds no passkey starts a 15-minute enrolment window (`MFAEnrolWindow`); a person who walks away is signed out when it ends, where the restricted session would have lived on. | "The owner accepted a 15-minute window": it is the state a password-and-code sign-in in that role reaches. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) | none yet | (test: backend/internal/domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode) |
| AR-32 | Someone holding a session, a restricted one included, can spend the account's TOTP attempts and lock TOTP verification for up to `MFAMaxLockDuration` (an hour) at a time; in a passkey-required role with no passkey yet the owner has no fallback for that time. | The same property held before ("an alarm, not a denial of service"); the verify route must stay open to a restricted session. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/domain/user/service.go#MFALockDuration) | none yet | none |
| AR-33 | Removing the passkey a session signed in with, while another factor remains, restricts that session: the caller loses full access until it verifies. | The dialog warns, and the caller can verify with another factor. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) | none yet | (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_Case3_TiedSessionsAreDeletedCallerRestricted) |
| AR-34 | A legacy session (`FactorVerified` set, no `ProvedWith`) is trusted at load until the person's first own replacement or removal, so a factor that an administrator replaced by a direct database edit does not restrict it. | "Administrator resets through the app end everything anyway." | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/domain/auth/session.go#ProofLost) | none yet | (test: backend/internal/domain/auth/restricted_test.go#TestRestricted) (the "legacy empty ProvedWith" rows) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_LegacySessionsEndOnFirstOwnRemoval) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_Replace_LegacySessionsDeleted) |
| AR-35 | The "Sign out my other sessions" and "Also disconnect connected apps" boxes are unticked by default, so connections survive a restriction and a first factor ends no connection. | Connections are not sessions; the owner ticks the box to end them. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/domain/user/factor_change.go#FactorChangeEnds) | none yet | none |
| AR-36 | Adding or replacing a factor is two transactions (the factor, then the re-minted session). A recovery that lands between them leaves the factor written and answers the re-mint `401 session_ended`. | No session is minted for a row that is gone; the factor the first write made stands. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/handler_auth.go#Server.mintSession) | none yet | (test: backend/internal/server/session_epoch_test.go#TestEpoch_AFirstSecondFactorRecoveredBeforeTheRemintIsRefused) (test: backend/internal/database/sessionstore/rotate_test.go#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow) |
| AR-37 | The first factor moves no security epoch: it deletes the unproven sessions by id, so a request authenticated before the change and still in flight completes after it. An API key creation (`POST /api/v1/me/api-keys`) from such a session is written (the insert checks only the epoch); a connection approval is refused (it checks its session under the account's lock). Connections approved earlier survive the enrolment unless the owner ticks the apps box. | Recorded as a residual risk (Opus S4), "accepted for now, not closed"; the fix would be for the key writer to recheck the restriction under the account's lock, as the passkey add does. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/authstore/authstore.go#Store.CreateAPIKeyFromSession) | none yet | none |
| AR-38 | Webhook URLs are not sealed at rest, and for Slack, Teams and Discord the URL is the credential. | A random nonce would break the SQL match on `url` (DESIGN). | (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (src: backend/internal/database/atreststore/open.go#webhookLocations) (src: backend/queries/auth.sql:242) | [[adr-0031-secrets-sealed-under-session-secret]] | none |
| AR-39 | `sessions.data` holds staged values in clear: the TOTP secret shown at enrolment and not yet confirmed (`PendingMFASecret`) and a staged passkey challenge (`PendingPasskey`). The row is gob-encoded, not sealed. | DESIGN lists it under "Not sealed, and why" and points to this row; neither DESIGN nor the ADR states the reason. | (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (src: backend/internal/domain/auth/session.go#SessionData.PendingMFASecret) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) | [[adr-0031-secrets-sealed-under-session-secret]] | none |
| AR-40 | A stored value with no `enc:v1:` prefix is legacy plaintext: it is accepted on read and sealed only at the next start. | DESIGN states the behaviour; no reason is stated beyond the upgrade path it serves. | (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (src: backend/internal/atrest/atrest.go#Reveal) (src: backend/internal/database/atreststore/open.go#Open) | [[adr-0031-secrets-sealed-under-session-secret]] | (test: backend/internal/atrest/atrest_test.go#TestReveal_PlaintextPassesThrough) (test: backend/internal/database/atreststore/open_test.go#TestOpen_PlaintextWrittenLaterIsSealedAtNextStart) |
| AR-41 | One environment secret, `SESSION_SECRET`, now keys both the session cookies and the at-rest key, so changing it to sign everyone out also needs `server rotate-secrets` once any secret is stored, or the server waits in maintenance mode until it runs. | ADR-0031 records it as a deliberate operator-facing change; no further reason is stated. | (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) | [[adr-0031-secrets-sealed-under-session-secret]] | none |
| AR-42 | Unreadable and plaintext stored values are reported in `GET /api/v1/admin/security-warnings` (`secrets_at_rest`) from the report each replica took at its own start, so a fix made through the API shows only after the next restart. | DESIGN: "The report is a snapshot"; no further reason is stated. | (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (src: backend/internal/server/handler_admin_settings.go#Server.SetSecretsAtRest) | [[adr-0031-secrets-sealed-under-session-secret]] | (test: backend/internal/database/atreststore/open_test.go#TestOpen_ReportCountsUnreadableAndPlaintext) (pins the counts at start, not the snapshot) |
| AR-43 | Several account audit entries written through `user.Service.writeAuditEntry` (an administrator's MFA reset, passkey removal and password reset among them) are written after the change commits; a failed write is logged and the change stands, so a crash or database outage between the two writes loses the entry. | "A visibility gap, not a security control": whoever can clear a factor or reset a password already holds the capability, and failing the reset over a logging hiccup would be the wrong trade (#306). The write is detached from the request, so the caller cannot suppress it by hanging up. | (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) | [[adr-0005-account-audit-best-effort]] | (test: backend/internal/domain/user/audit_test.go#TestResetMFA_AuditWriteFailureDoesNotFailTheReset) |
| AR-44 | A route missing from the restricted-session allow-list gives a restricted session a broken screen. | "An allow-list gap gives a broken screen, never a hole": the list is an allow list, so a gap refuses rather than admits. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) | none yet | none |
| AR-45 | A first factor signs out every session that did not use a second step, a sign-in still in progress on another device included. Removing the factor later does not bring those sessions back, and a device-bound passkey added as the first factor signs the owner's other devices out. | Listed as accepted: the pending session's owner signs in again, and a device with no copy of the key signs in with a cross-device sign-in or another factor. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession) | none yet | (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_FirstFactor_EndsEveryOtherUnprovenSessionKeepsSSO) (test: backend/internal/database/userstore/factor_change_test.go#TestCreateFromSession_FirstPasskey_EndsEveryOtherUnprovenSessionKeepsSSO) |
| AR-46 | Two removals of the owner's own factors at once can sign out the first remover: the second, decided under the account's lock, may leave the first remover's session without the proof it used. | Listed as accepted in DESIGN; no further reason is stated. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) | none yet | none |
| AR-47 | Refusing the removal of a last passkey in a passkey-required role (`409 last_passkey_required`) guards removal only: adding a role to `passkey_required_roles` changes nothing for current sessions of an account with no passkey, and the policy is read outside the account's lock, so a policy change that lands mid-removal is decided by whichever value the handler read. | "Policy changes revoke nobody"; the account's next sign-in owes a passkey enrolment. | (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) | none yet | none |
| AR-48 | After a `500 outcome_unknown` on a ticket create or reply that carried an `Idempotency-Key`, a retry with the same key replays the ticket as it is now: a first request that committed but never wrote the ticket's custom field values or SLA clock leaves a ticket without them, and the replay returns `201` for that ticket without repairing or re-checking it, required values included. | The key's purpose is that nothing is made twice; DESIGN says this "is accepted on the same ground" as the failed-values case and records it as an owner ruling. The answer does not mention it, and the `outcome_unknown` wording already tells the person to check. | (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) | none yet | none |
| AR-49 | An administrator can use the outgoing-mail test send to learn whether a private address accepts connections: the stage a test reports tells a closed port from an open one and an unresolvable name from both. | The test is a person's act in a fresh session, at most five per ten minutes per administrator, and audited (`email_smtp_test_sent`, which names no address). The dial guard still refuses the addresses no SMTP server lives on, and the private addresses it does reach are the operator's own relay. | The outgoing-email part of DESIGN (1.3.0) | none yet | none |
| AR-50 | An instance that waits for a secrets rotation answers anyone who reaches it, with no sign-in, that it is in maintenance: the page, `503 maintenance` for the API and MCP, and `/health` answers `503 {"status":"maintenance"}`. Nothing else is shown, and no key id, reason or command. | The answer is fixed text that reads nothing from the database, which may be the reason for the wait, and an unauthenticated visitor already learns that a site is down. | (spec: DESIGN.md, section "Secrets at rest (1.3.0)") | [[adr-0031-secrets-sealed-under-session-secret]] | none yet |

## Rules

Not applicable: this note is a register of decisions, each cited in its row. The rules that
create the risks are in the notes the rows name.

## Edge cases

Not applicable: see each row's "Pinned by" column.

## Flows

Not applicable: a register has no flow.

## Interfaces

### REST

Not applicable: the routes a row names are described in their feature notes.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

- AR-01, AR-02: no setting.
- AR-03, AR-22, AR-27, AR-28: `JWT_SECRET`. AR-28 and AR-41: `SESSION_SECRET`.
- AR-04: the `saml_*` and `oidc_*` settings. AR-07: the `saml_*` and `oidc_*` settings and `allowed_email_domains`. AR-21: `saml_enabled`.
- AR-20: `allowed_email_domains`.
- AR-48: no setting; the key lifetime is the constant `ticket.IdempotencyKeyTTL`.
- AR-23: `guest_attachments_enabled`, `ticket_cc_attachments_enabled` and the guest attachment limits.
- AR-24, AR-25: `password_rehash_started_at` and `password_rehash_grace_days`.
- AR-31, AR-32, AR-47: `passkey_required_roles`.

See [[env-vars]] and [[settings-keys]].

## Events and audit

Not applicable: AR-43 is about the audit trail itself and names its writer.

## Security notes

This note is itself the security note. The threats these risks sit beside are in
[[threat-model]].

## Sources not yet harvested

- Each ADR whose Consequences names a risk: link the ADR in its row, or add the row. The ADRs
  are listed in [[moc-decisions]].
- [[secrets-and-crypto]] (harvested: AR-24 to AR-29 and AR-38 to AR-42; it also explains AR-03
  and AR-22), [[ssrf-and-outbound]], [[xss-and-content]], [[request-policy]],
  [[fresh-proof-reauth]], [[credential-lifecycle]]: each adds the accepted risks it finds, with
  this register's row format.
- DESIGN.md "Threats and what answers each" (MCP connections) and the attachment sections
  ("Attachment scanning", "Reputation lookup", "What an upload actually is") were read only
  for the rows above.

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
- [ ] Security: every accepted risk has an ADR

## Open questions

- The rows come from DESIGN.md's inline "is accepted" and "recorded rather than claimed closed" statements, the `.claude/CLAUDE.md` decisions, the ADRs and code comments. DESIGN.md at `verified_at` has no headings with the titles "Accepted risk", "Known gaps" or "Decisions you may want to overrule".
- Rows whose ADR column says "none yet" have no ADR that records the risk, and checklist item C9 stays open until each has one.
- AR-39, AR-41, AR-42 and AR-46 state no reason beyond the source's statement that the behaviour stands; the owner decides whether a reason is to be recorded.
- AR-17 is closed and stays in the register so that ids do not move.
- DESIGN's SAML relink step 2 records as "Trust" that anyone who can make the identity provider assert an address can sign in as the SAML-created account that holds it, including an administrator who has no help desk password (SAML-only), who is relinked on the provider's word. It is not a row here: the source states the trust without saying it is accepted, so the owner decides whether it becomes one.
- DESIGN's list "What could still go wrong (accepted)" ends with an item it calls "a separate finding" (changes made by an attacker who holds a session can outlive the owner's action); it is not a row here, because the source does not accept it.
- [[adr-0021-mcp-connections-oauth-pkce]] asks whether the bare-host behaviour of the connection allow-list belongs in this register; the owner decides.
