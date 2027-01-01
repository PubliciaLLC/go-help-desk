---
title: Shared single sign-on sign-in code
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/federation.go
  - backend/internal/domain/user/service.go
  - backend/internal/server/sso_signin.go
  - backend/internal/server/handler_admin_sso_binding.go
  - backend/internal/server/handler_oidc.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/server.go
  - backend/internal/server/handler_admin_sso.go
  - backend/internal/domain/auth/idpfetch.go
  - backend/internal/domain/auth/saml.go
  - backend/internal/domain/auth/session.go
  - backend/internal/database/userstore/userstore.go
  - backend/queries/users.sql
  - frontend/src/pages/LoginPage.tsx
  - frontend/src/pages/admin/UserDetailPage.tsx
design_sections:
  - Who may be linked to a single sign-on identity
  - SAML (Optional, Off by Default)
  - OIDC (Optional, Off by Default)
migrations: ["000015", "000017", "000090"]
openapi_tags: ["Admin: Users", "Single sign-on"]
aliases: [sso-shared-signin, account-link rule, linkRefusal, shared SSO code]
---
# Shared single sign-on sign-in code

SAML and OIDC are two protocols that ask the same questions when a person arrives from an identity provider (IdP): which account is this, may this IdP take over the account that holds the address, is the person who was deleted a new person, which refusal does the login page show, and was a re-authentication really answered just now. This note records the code that answers those questions once for both providers, and the places where the two protocols still differ. It also covers the administrator action that clears a binding and the OIDC provider's loaded, live and redirect-URL rules, because those complete the picture of how an OIDC sign-in is started and reached.

**Spec:** `DESIGN.md`, sections "Who may be linked to a single sign-on identity", "SAML (Optional, Off by Default)" and "OIDC (Optional, Off by Default)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: `federation.go` (the one link rule, the recreate rule, what a known subject's sign-in updates, the link audit, the guarded writes it asks for); `sso_signin.go` (the refusal redirect, the fault answer, the refusal-code table, the re-authentication check, the log-text cap); `idpfetch.go` (the one client every IdP document fetch uses); the administrator action `DELETE /api/v1/admin/users/{id}/sso-binding`; the `/login?error=` codes the two callbacks produce; the OIDC provider's loaded and live flag, its hourly sweep and its computed redirect URL.

Out: the SAML protocol half (assertion checks, hand-over cookie, metadata, certificates) is [[saml]]. The OIDC protocol half (PKCE, ID-token checks, the settings page) is [[oidc]]. The SAML administrator relink with a password is [[saml-admin-relink]]. The allowed-email-domain list and the administrator exemption are [[allowed-email-domains]]. What a recognised second factor does is [[sso-mfa-profiles]]. Why every address is lower case is [[email-case]]. The guard that refuses an SSO setting that locks every administrator out is [[idp-lockout-guard]].

See also [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents; [[login-error-codes]] for the codes carried on the login page address.

## Concepts

- **Subject**: the stable key an IdP gives a person. SAML calls it the NameID and stores it in `users.saml_subject`; OIDC calls it `sub` and stores it in `users.oidc_subject`. A subject is unique only within its provider, which is stored beside it (`saml_provider`, `oidc_provider`; see [[sso-shared-signin#A link belongs to its provider]]). An account with an empty subject is not bound to that provider. See [[glossary#SSO]].
- **Holder**: the account that holds the address a new subject arrives with. It is found ignoring case, whatever state it is in (live, disabled, deleted, service account). (src: backend/queries/users.sql:991)
- **Link** (also adopt): binding a new subject to an existing local account at its owner's first sign-in. **Relink**: replacing the subject of an account the same provider created. **Recreate**: making a new account over the address of a deleted account the same provider created.
- **Binding**: the pair of subjects an account holds. **Clearing** it is an administrator's action, never an IdP's.
- **idp**: the unexported type that names which provider a rule is being asked for (`oidc` or `saml`), so one function serves both. (src: backend/internal/domain/user/federation.go#idp)

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | reads `email`, `role`, `disabled`, `deleted_at`, `service_account`, `saml_subject`, `oidc_subject`, `saml_provider`, `oidc_provider`, `password_hash`, `domain_exempt`; a sign-in writes `saml_subject` or `oidc_subject` (link, relink, adopt), `email` and `display_name` (known subject), whole new rows (create) and retires deleted rows (`email` becomes `deleted-<id>@invalid`, both subjects cleared); the clear action sets both subjects to the empty string. `users_oidc_subject_idx` is unique over `(oidc_provider, oidc_subject)` for non-empty subjects, deleted rows included; `users_saml_subject_idx` is unique over `(saml_provider, saml_subject)` among live accounts. | [[data-identity-and-sessions#users]] |
| `settings` | reads `saml_enabled`, `allowed_email_domains`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url` | [[settings-keys]] |
| `audit_log` | writes `saml_linked`, `oidc_linked`, `saml_relinked`, `saml_relink_prompted`, `email_released`, `replaced_deleted_user` and `sso_binding_cleared` (entity type `user`), and `sso_links_kept` and `sso_links_cleared` (entity type `setting`) | [[data-audit]] |

(src: backend/internal/database/migrations/000017_oidc_subject_unique.up.sql:4) (src: backend/internal/database/migrations/000001_init.up.sql:25)

## Rules

### The one account-link rule

1. `linkRefusal(holder, provider, subject)` is the only function that decides whether the holder of an address may be bound to a new subject. It returns nil when the holder may be linked and one of four refusals otherwise, tested in this order. (1) A service account or a deleted account: `ErrEmailTaken`, because the address is not available. (2) A disabled account: `ErrUserDisabled`. (3) An administrator: `ErrAccountLinkRefused`. (4) An account that already holds the other provider's subject, or a subject of this provider (another one or this very one): `ErrAccountLinkRefused`. The role of an enabled, live, non-service account is the only thing it asks besides those; a user or staff account with no subject of either provider is linkable, including one that has a password and a second factor. (src: backend/internal/domain/user/federation.go#linkRefusal) (test: backend/internal/domain/user/federation_internal_test.go#TestLinkRefusal) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
2. An administrator is never linked, whatever the provider and whatever the administrator's other credentials. A disabled administrator is refused as disabled, not as an administrator, because the disabled test comes first. (src: backend/internal/domain/user/federation.go#linkRefusal) (test: backend/internal/domain/user/federation_internal_test.go#TestLinkRefusal)
3. The SAML sign-in asks the rule when its NameID is unknown and the holder has an empty `saml_subject` (a local account, or an account only OIDC created): it calls `linkLocalAccount`, which calls `linkRefusal`, then asks the allowed-domain list for the holder (exempt administrators are never reached, because they are refused first), then writes through `LinkLocalUserToSAMLSubject`. A holder that already has a SAML subject is not linked: it is a relink (rule 16) or, if deleted, a recreate (rules 12 and 13). (src: backend/internal/domain/user/service.go#Service.linkLocalAccount) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/queries/users.sql:1044) (test: backend/internal/database/userstore/saml_link_local_test.go#TestSAMLSignIn_FirstSignInLinksALocalAccount)
4. The OIDC sign-in asks the rule when its `sub` is unknown and its verified address has a holder: it calls `linkRefusal`, then writes through `AdoptOIDCSubject`. When the holder already holds this very subject and is live, the subject lookup missed only because another request linked it in between: the pass answers `errLostRace` and is decided again, instead of refusing. A deleted holder that holds this subject is not that case either: unless it is a service account it is a deleted account OIDC created, so `recreatesAfterDelete` is true and the sign-in makes a new account (rule 13); a deleted service account goes to `linkRefusal` and is `email_taken`. (src: backend/internal/domain/user/service.go#Service.upsertOIDCOnce) (src: backend/internal/domain/user/federation.go#recreatesAfterDelete) (src: backend/internal/database/userstore/userstore.go#Store.AdoptOIDCSubject) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_FirstSignInLinksALocalAccount) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ADeletedOIDCAccountIsRecreated)
5. The link write is one guarded statement per provider that asks every rule again at the write: the account still holds the address (compared lower case), is live and enabled, is not an administrator or a service account, and holds neither subject. A statement that matches no row means the account changed since it was read; the sign-in is decided again from the start. The OIDC statement writes the subject and the name and nothing else; an empty name leaves the stored one. (src: backend/queries/users.sql:952) (src: backend/queries/users.sql:1044) (test: backend/internal/database/userstore/sso_link_writes_test.go#TestLinkWritesAskTheSameRules)
6. Every pass of a sign-in that loses a race returns `errLostRace`, and the sign-in runs at most three passes (`signInAttempts`); a third lost pass answers `ErrEmailTaken`. This is the same for both providers and is why two first sign-ins of one person end with one account and no error for either. (src: backend/internal/domain/user/federation.go#retryLostRace) (src: backend/internal/domain/user/federation.go#signInAttempts) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_ConcurrentFirstSignInsMakeOneAccount) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ConcurrentFirstSignInsLinkOneAccount)
7. A link writes one audit entry, `saml_linked` or `oidc_linked`, and a SAML relink writes `saml_relinked`: entity type `user`, entity the account, actor the account itself (the owner signing in is the thing that happened), and `after` holding one flag, `saml_subject_changed` or `oidc_subject_changed`, set to true. Neither the subject nor the address is written. The entry is written detached from the request and best effort, as every account audit entry is. (src: backend/internal/domain/user/federation.go#Service.writeLinkAudit) (test: backend/internal/database/userstore/saml_link_local_test.go#TestSAMLSignIn_LinkIsAudited) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_LinkIsAudited) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
8. A link leaves the account's password, second factors, role, groups, sessions and security epoch untouched; only the subject and (when the IdP sent one) the display name are written. (src: backend/queries/users.sql:952) (src: backend/queries/users.sql:1044) (test: backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn)
9. The allowed-domain list is asked of a link before it is written and the answer is `domain_not_allowed`; the list, and the administrator exemption it honours, are in [[allowed-email-domains]]. (src: backend/internal/domain/user/service.go#Service.linkLocalAccount)

### A known subject

10. A sign-in whose subject an account already holds is not linked again. `syncKnownIdentity` runs for both providers, in this order: an inactive account (disabled or deleted) is refused `ErrUserDisabled`; an address the provider sent that parses and is not already the stored one replaces the stored one (an address that differs only in case, or that does not parse, changes nothing); the address the account will hold must be admitted by the allowed-domain list (`ErrDomainNotAllowed`); a name the provider sent replaces the stored name; then `SyncFederated` writes the address and the name, and nothing else. A unique-index collision on the address is `ErrEmailTaken`. (src: backend/internal/domain/user/federation.go#Service.syncKnownIdentity) (src: backend/internal/database/userstore/userstore.go#Store.SyncFederated) (src: backend/queries/users.sql:219) (test: backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_KnownSubjectOntoAnotherAccountsAddressInOtherCapitals)
    - The statement writes only the address and the name so that a role change or a password reset that lands between the read and the write is never written back by a sign-in. (src: backend/queries/users.sql:219)
    - An address that does not parse leaves the stored one alone, so an IdP that starts sending something that cannot be mailed does not lock out or overwrite an existing account. A blank name or address never blanks what is stored. (src: backend/internal/domain/user/federation.go#Service.syncKnownIdentity)
11. A subject lookup finds only a live, non-service account (`deleted_at IS NULL AND NOT service_account`, subject not empty). An empty subject is refused before any lookup (`ErrSubjectRequired`) so that a login with no subject cannot fall through to the create path and mint an account with an empty subject. (src: backend/queries/users.sql:55) (src: backend/queries/users.sql:58) (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce)

### A deleted account's person comes back

12. `recreatesAfterDelete(holder, provider)` is true when the holder is deleted, is not a service account and has a subject of this provider (the provider created it). A deleted local account, a deleted account only the other provider created and a deleted service account are false, and their address stays taken (`ErrEmailTaken` from rule 1). A live holder is false here. (src: backend/internal/domain/user/federation.go#recreatesAfterDelete) (test: backend/internal/domain/user/federation_internal_test.go#TestRecreatesAfterDelete)
13. When the rule is true, the sign-in creates a new account (role `user`, the subject, the name) and the create retires the old row in the same transaction: the old row's address becomes `deleted-<its id>@invalid` and both its subjects are cleared. The old row keeps its id and everything that points at it (tickets, replies, audit entries); the new row has none of it. If the create fails, the retirement is rolled back with it. The create is the same store call for both providers, scoped by provider so that it frees only the deleted rows that provider created. (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (src: backend/internal/domain/user/federation.go#idp.releaseScope) (src: backend/queries/users.sql:1088) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_DeletedSAMLAccountIsTombstonedAndRecreated) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ADeletedOIDCAccountIsRecreated)
    - The retirement query also frees any deleted row that holds the new account's OIDC subject, whatever its address is. That is what lets a person whose address changed at the IdP since they were deleted sign in again, because `oidc_subject` is unique across deleted rows too. A SAML create has no OIDC subject, so only its address arm applies. (src: backend/queries/users.sql:1088) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ADeletedOIDCAccountIsRecreated)
    - What the new account may be is asked as for any first sign-in: the allowed-domain list, and for OIDC a verified address. A deleted account off the list is not recreated. (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_DeletedSAMLAccountRespectsTheDomainAllowlist)
14. An OIDC sign-in that adopts a live local account (the returning person's address is now held by that account) retires the deleted row that still holds its subject in the same transaction: `AdoptOIDCSubject` first runs `ReleaseDeletedOIDCSubject`, then the guarded adoption. A statement that adopts nothing rolls the retirement back. A live account that already holds the subject is `ErrAccountLinkRefused` (the unique index refuses, and the store maps it). SAML needs no equivalent, because its subject index is not unique. (src: backend/internal/database/userstore/userstore.go#Store.AdoptOIDCSubject) (src: backend/queries/users.sql:1119) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_AdoptingRetiresADeletedHoldersSubject) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_AdoptingRefusesALiveHoldersSubject)
15. Each retirement writes two audit entries, ids only: `email_released` on the old row (`after.replaced_by_user_id` is the new row's id) and `replaced_deleted_user` on the new row (`after.previous_user_id` is the old row's id). The actor is the person signing in. Neither address nor subject is written. (src: backend/internal/domain/user/service.go#Service.releaseAudit) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_RecreateIsAudited) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_RelinkAndTombstoneAreAudited)
16. A SAML sign-in whose NameID is new and whose address belongs to a live account SAML created (a non-empty `saml_subject`) is a relink, not a link: a disabled account is refused, the allowed-domain list is asked, an administrator with a password is parked for a password confirmation ([[saml-admin-relink]]), and every other account has its subject replaced by `RelinkSAMLSubject` and `saml_relinked` written. An OIDC subject is stable, so another subject on an OIDC-bound address is `account_link_refused`, not a relink. (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/queries/users.sql:1002) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_NewSubjectSameAddressRelinks) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestSAMLSignIn_RelinkUnchangedForOthers)

### Refusal codes, the fault answer and the log

17. `ssoRefusalCode` is the one table that turns a refusal from the upsert into the code the login page shows, for both providers. It tests in this order and the first match wins: `ErrUserDisabled` gives `account_disabled`; `ErrAccountLinkRefused` gives `account_link_refused`; `ErrSubjectRequired` gives the caller's own code for a sign-in with no subject (`invalid_id_token` for OIDC, `invalid_assertion` for SAML); `ErrEmailRequired` gives `email_not_verified`; any `ErrValidation` gives `invalid_email` (name claims are refused where they are read, so a validation refusal that gets here is the address); `ErrDomainNotAllowed` gives `domain_not_allowed`; `ErrEmailTaken` gives `email_taken`. Anything else is not a refusal. An error that wraps two sentinels is answered by the first the table lists. (src: backend/internal/server/sso_signin.go#ssoRefusalCode) (test: backend/internal/server/sso_signin_test.go#TestSSORefusalCode) (test: backend/internal/server/sso_signin_test.go#TestSSORefusalCode_AnErrorThatWrapsTwoSentinels)
18. `loginRefused` answers a browser that came back from an IdP with `303 See Other` to `/login?error=<code>`, the code URL-escaped. The code is always one of our own fixed strings, never text from the request, and the page turns it into a fixed message (JSON here would be shown raw). (src: backend/internal/server/sso_signin.go#loginRefused) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)
19. `ssoFault` ends a sign-in that failed for a reason that is not the person's: one `ERROR` line (`SAML sign-in failed` or `OIDC sign-in failed`) with the error text capped, then `loginRefused` with `internal_error`. The OIDC callback has its own `failInternal`, which writes the same line and also clears the spent OIDC state. (src: backend/internal/server/sso_signin.go#ssoFault) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)
20. `capLogText` makes text that somebody else chose safe for a log line: invalid UTF-8 is replaced with `?`, every control character with a space, and text longer than 200 bytes (`logTextMax`) is cut at 200 bytes (never inside a character) and followed by `…`, so the result is at most 203 bytes. The OIDC callback applies it to the IdP's `error` and `error_description`, to a token's verification error and to a fault's text; the SAML wrapper applies it to a refusal's reason (an XML parser message or a status value) and `ssoFault` applies it to the fault text. (src: backend/internal/server/sso_signin.go#capLogText) (src: backend/internal/server/sso_signin.go#logTextMax) (test: backend/internal/server/sso_signin_test.go#TestCapLogText) (test: backend/internal/server/sso_signin_test.go#TestCapLogText_NeverMoreThanTheLimitPlusTheEllipsis)
21. Every OIDC refusal is one `WARN` line, `OIDC sign-in refused`, with a `code` and, when there is something to say, a `reason` (capped). An account refusal logs the code alone, because the error text can carry the address. A fault of the server's own is one `ERROR` line and never also a `WARN`. SAML's application-level refusals (a disabled account, a taken address) are redirected with no log line; SAML's library-level refusals at the ACS are logged by their own wrapper. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/saml_refusal_log.go#logSAMLRefusals) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCCallback_EveryRefusalLogsItsCode) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCCallback_RefusalLogIsBounded)

### Re-authentication

22. A sign-in started as a re-authentication (the "Confirm it is you" dialog sends the browser to the IdP with `reauth=1`) is held to what it is for before any account is provisioned or changed. `reauthRefusal` answers `reauth_not_proved` unless the provider's authentication time is present, at most 5 minutes old (`SSOFreshProofWindow`) and at most 1 minute ahead of the server clock (`ProofClockSkew`). When the browser holds a signed-in session, the account the provider's subject is bound to must be that session's account: another account, or a subject nobody holds, is `reauth_wrong_account`; a lookup that fails is a fault, not a refusal. When the browser holds no signed-in account the sign-in goes on. The freshness test runs first, so a stale proof is `reauth_not_proved` whatever the account. (src: backend/internal/server/sso_signin.go#reauthRefusal) (src: backend/internal/domain/auth/session.go#SSOFresh) (src: backend/internal/domain/auth/session.go#SSOFreshProofWindow) (src: backend/internal/domain/auth/session.go#ProofClockSkew) (test: backend/internal/server/sso_signin_test.go#TestReauthRefusal)
23. A refused re-authentication provisions and updates nothing and leaves the session the person holds as it was. For SAML the browser keeps its cookie and no new one is set. For OIDC the callback rewrites the held session under a new id with only the spent OIDC state and the re-authentication flag cleared, so the user, the passed second factor and `ProvedAt` are unchanged. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_StaleAuthnInstantRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_StaleAuthTimeRefused)
24. The SAML side marks a re-authentication when the signed assertion answers a request the browser started with `reauth=1` (see [[saml]] rule 7); the OIDC side by `?reauth=1` on `/api/v1/auth/oidc/login`, which makes the provider prompt and records `ReauthRequested` in the browser's session for the callback. The flag is set to false for an ordinary login so that one request's flag never carries to the next. (src: backend/internal/server/handler_auth.go#samlReauthQuery) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin)

### Where the two providers still differ, on purpose

25. SAML relinks a changed NameID of an account SAML created; OIDC refuses a changed `sub` on a bound address. SAML's NameID can change (an IdP that sends a different one each time, an account made before persistent NameIDs were requested); OIDC's `sub` is stable. (src: backend/internal/domain/user/federation.go#linkRefusal) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce)
26. OIDC drops an unverified address before the domain check and before anything is looked up by address, so a first-time login with no verified address is refused `email_not_verified` (unless Require SAML refuses it first with `saml_required`); SAML has no such flag and reads the address from the assertion with the NameID as a fallback. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/user/service.go#Service.upsertOIDCOnce)
27. OIDC asks the allowed-domain list of the token's address in the callback, before the upsert, with the account the subject is bound to (so an exempt administrator passes); SAML hands the list to the upsert, because the assertion's address is only read there. Both judge a known subject by the address the account will hold. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/user/federation.go#AdmitsDomain)
28. After the upsert, both providers convert the copy-recipient rows the address holds ([[copy-recipients]]) and finish through `signInSSO`, which writes the session. A single sign-on sign-in also drops any SAML relink parked in the browser's session, so that a passkey step the sign-in owes cannot be passed off as the password proof a relink waits for ([[saml-admin-relink]]). (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)

### The login-page codes the callbacks produce

29. The OIDC callback ends in `/login?error=` with these codes and no others: `invalid_session` (no session data), `invalid_state` (no state in the session, or the `state` parameter differs), `invalid_id_token` (an `iss` parameter naming another issuer; a token that fails verification; a claim Postgres cannot store; a token with a blank subject; `ErrSubjectRequired`), `idp_error` (the provider's own `error` parameter), `missing_code`, `code_rejected` (the token endpoint answered `invalid_grant`), `missing_id_token`, `reauth_not_proved`, `reauth_wrong_account`, `domain_not_allowed`, `saml_required`, `account_disabled`, `account_link_refused`, `email_not_verified`, `invalid_email`, `email_taken` and `internal_error`. `invalid_session` and `invalid_state` redirect without touching the session; every other code first clears the spent OIDC state (the callback's `end`), so a state left behind by a failed callback cannot be completed later with another code. A callback with no provider loaded answers `503 oidc_not_configured` as JSON. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCCallback_EveryRefusalLogsItsCode)
30. The SAML completion ends in `/login?error=` with: `sso_session_used` (a spent hand-over cookie presented again), `reauth_not_proved`, `reauth_wrong_account`, `account_disabled`, `account_link_refused`, `invalid_assertion` (no NameID), `invalid_email`, `domain_not_allowed`, `email_taken` and `internal_error`. The ACS adds `saml_refused` and `saml_nameid_format` (the IdP's status named `InvalidNameIDPolicy`), and the single-logout landing adds `saml_logout_unsupported`. An administrator with a password whose NameID is new is sent to `/login?sso_step=saml_relink`, which is a step, not an error. `email_not_verified` and `saml_required` are produced only by the OIDC upsert and the OIDC callback respectively. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/server/handler_auth.go#Server.handleSAMLComplete) (src: backend/internal/domain/auth/saml.go#onACSError) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSLO)
31. The login page turns a code into a fixed message through an allowlist (`SSO_ERRORS`) and shows a generic message for any other value; it never prints text from the query string. (src: frontend/src/pages/LoginPage.tsx#SSO_ERRORS) (src: frontend/src/pages/LoginPage.tsx#ssoErrorMessage) (test: frontend/src/pages/login-sso.test.tsx#"an unknown code shows the generic message") (test: frontend/src/pages/login-sso.test.tsx#"a script-looking code renders nothing from the query string")

### Every IdP document goes through one client

32. Every document the app fetches from an IdP (SAML metadata, OIDC discovery, the OIDC key set and the OIDC token exchange) goes through `idpClient`: the caller's TLS roots and proxy settings (the transport of the client it is given, or the default), a timeout, a cap on every response body, and a redirect rule. A client the caller supplies keeps a shorter timeout of its own; otherwise the timeout given is used. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_TimeoutCapAndTheCallersClient)
33. The timeouts and caps at the call sites are 15 seconds for SAML metadata and 4 MiB (`4 << 20` bytes) of body, and 15 seconds for OIDC discovery, key set and token exchange and 1 MiB (`1 << 20` bytes) of body. A body that passes the cap fails the read with an error that names the cap. (src: backend/internal/domain/auth/saml.go#maxMetadataBytes) (src: backend/internal/domain/auth/saml.go#metadataFetchTimeout) (src: backend/internal/domain/auth/oidc.go#oidcMaxResponseBytes) (src: backend/internal/domain/auth/oidc.go#oidcFetchTimeout) (src: backend/internal/domain/auth/idpfetch.go#cappedBody)
34. When the URL a fetch starts at is https, no redirect may leave https and no more than 10 redirects are followed (`maxIdPRedirects`); a refusal for leaving https names the host and says to change the saved URL, and the stop at 10 redirects says "stopped after 10 redirects". A start URL that is not https (a stored legacy http URL) keeps the redirect policy of the client it was given (net/http's default when none is passed). (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/idpfetch.go#maxIdPRedirects) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_RedirectPolicy) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_DoesNotFollowAnHTTPSToHTTPRedirect)
35. The client is deliberately not address-guarded and does not use `safehttp`: an IdP on a private network is a normal topology, and refusing private addresses would break working installs. The exposure is bounded by the timeout, the cap and by not echoing a fetch error back to the caller (handlers answer with fixed sentences). Webhook targets are guarded because they are external by definition. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")

### The OIDC provider: loaded, live, swept and its redirect URL

36. `GET /api/v1/admin/oidc` reports `configured` (the saved settings are complete) and `live` (a provider is loaded and was built from exactly the settings saved now). A saved issuer the running provider was not built from, as another replica's save leaves it, is `live: false`. The client secret is never returned (the field is an empty string). (src: backend/internal/server/handler_admin_sso.go#Server.handleGetOIDCConfig) (src: backend/internal/server/server.go#Server.oidcLiveNow) (test: backend/internal/server/sso_oidc_decisions_test.go#TestGetOIDCConfig_LiveIsHonest)
37. The redirect URL is computed, not stored. The provider is built with the stored `oidc_redirect_url` when one is set, otherwise `{BASE_URL}/api/v1/auth/oidc/callback` computed at build time, so moving the instance moves the default. `PUT /admin/oidc` takes no redirect URL; it keeps the stored value, except that a stored value equal to today's default is cleared, so an install whose earlier save froze the default stops being frozen at its next save. `GET /admin/oidc` returns the URL in use as `redirect_url`. (src: backend/internal/server/server.go#Server.oidcRedirectURL) (src: backend/internal/server/server.go#oidcCallbackPath) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (test: backend/internal/server/sso_oidc_decisions_test.go#TestSaveOIDCConfig_DoesNotFreezeTheRedirectURL) (test: backend/internal/server/sso_oidc_fetch_test.go#TestSaveOIDCConfig_UnfreezesAStoredRedirectURLThatIsTheDefault) (test: backend/internal/server/sso_oidc_fetch_test.go#TestGetOIDCConfig_ShowsTheRedirectURLInUse)
38. The hourly tick that refreshes SAML metadata (`Server.RefreshSSO`) also runs `RefreshOIDC`. While OIDC is enabled and complete but the loaded provider is not the saved one (none, or built from other settings), it loads the saved settings. A failed try keeps the running provider and the next tries come after 0, 1, 3 and then 7 sweeps (`maxOIDCRetrySkip` is 7), so a provider that stays down is tried about every eight hours; any load, a save included, starts the count again. A provider that is loaded and live is not fetched again, and a disabled or incomplete configuration is never fetched. A settings read that fails changes nothing. (src: backend/internal/server/server.go#Server.RefreshSSO) (src: backend/internal/server/server.go#Server.RefreshOIDC) (src: backend/internal/server/server.go#maxOIDCRetrySkip) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_BacksOffWhileTheProviderStaysDown) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_ASuccessfulLoadForgetsTheBackoff) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_DoesNotRefetchALoadedProvider) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCSweep_LoadsAConfigThatIsNotLive)
39. The sweep also converges on off: while a provider is loaded and the saved settings have OIDC off or incomplete (another replica's save), the sweep unloads it, so switching OIDC off on one replica stops sign-in on the others within the hour. (src: backend/internal/server/server.go#Server.RefreshOIDC) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_UnloadsAProviderThatWasSwitchedOffElsewhere)
40. `GET /api/v1/auth/oidc/login` and the callback answer `503 oidc_not_configured` while no provider is loaded. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)

### The administrator action that clears a binding

41. `DELETE /api/v1/admin/users/{id}/sso-binding` clears both the SAML and the OIDC subject of an account, so that its next sign-in through either provider links it by address again. It is the way out of an account bound to the wrong identity; for a provider the organisation has left, all of its links can also be cleared together (rule 50). A sign-in never moves a bound account from one provider to another. (src: backend/internal/server/handler_admin_sso_binding.go#Server.handleAdminClearSSOBinding) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)
42. Who may call it: an administrator, in a signed-in session that passed its second factor (the admin router applies `RequireRole(admin)` and `RequireMFA`), with a fresh proof (`RequireRecentAuth`, 15 minutes). An OAuth client is refused `403 forbidden` by `RequireRole` (its service user is never an administrator), and so is a staff member's API key; an administrator's API key is refused `403 insufficient_scope` by the `users` scope check (`RequireResource`), or `403 session_required` by `DenyMachineCredentials` if it is stored with the legacy `users:write` scope. A key that could clear a binding could hand an account to whoever signs in next. A session whose last proof is older than 15 minutes is refused `403 reauth_required` before anything is read or changed. When a link to be cleared is at a provider that is not in use, the handler also asks for a local proof ([[fresh-proof-reauth#Routes that always ask]] rule 9a). A staff member is refused `403`. (src: backend/internal/server/routes.go#Server.adminRouter) (src: docs/api/openapi.yaml#adminClearSSOBinding) (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)
43. The answers are: `204` whether or not a subject was there; `400 bad_request` ("invalid user ID") for a path id that is not a UUID; `401 unauthorized` with no signed-in actor; `404 not_found` for an account that does not exist or is deleted; `400 bad_request` for an administrator with no password, because the binding is that account's only way in and an administrator is never linked, so a sign-in could not put it back. (src: backend/internal/server/handler_admin_sso_binding.go#Server.handleAdminClearSSOBinding) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (src: backend/queries/users.sql:1068) (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)
44. The clear is one statement that locks the row, reads which subjects were set and clears both, and writes nothing else: role, password, second factors, API keys, sessions and the security epoch are untouched, and no session ends. The statement itself refuses an administrator with an empty password hash, so the refusal holds when two requests meet. An administrator with a password can have the binding cleared. (src: backend/queries/users.sql:1068) (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)
45. The audit entry is `sso_binding_cleared` on the account (entity type `user`), actor the administrator, with `after` holding `saml_subject_changed` and/or `oidc_subject_changed` set to true for exactly the providers that were bound. When nothing was bound the call is a no-op and writes no entry. The subject is never in the trail. The entry is written detached and best effort, after the clear. (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)
46. After a clear, the next sign-in through either provider links the account by address again, subject to the link rule (rule 1): a staff or user account links, an administrator does not. (src: backend/internal/domain/user/federation.go#linkRefusal) (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)

### A link belongs to its provider

47. `users.saml_provider` (the entity ID, taken from the signed assertion) and `users.oidc_provider` (the issuer) record the identity provider each subject came from, compared exactly. A subject is looked up with its provider, so a sign-in never uses a link made with another one. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
48. After an administrator changes the provider, links made with the earlier one are kept and not used. Such an account is neither linked nor relinked at the new provider: the sign-in is refused `account_link_refused`, until the link is cleared. The next sign-in is then a first one (rule 1): a user or staff account links by address, an administrator does not. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
49. A save that changes the provider (`PUT /admin/saml`, `PUT /admin/oidc`, `PATCH /admin/settings`) warns with the number of accounts linked elsewhere. The stranding guard counts a link only at the provider being saved ([[idp-lockout-guard]]). (spec: DESIGN.md, section "Who may be linked to a single sign-on identity") (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
50. `DELETE /api/v1/admin/saml/links?provider=…` and `DELETE /api/v1/admin/oidc/links?provider=…` unlink every account linked at one earlier provider. Session only, with a proof given here ([[fresh-proof-reauth#Routes that always ask]] rule 9a). The provider in use is refused (`409 provider_in_use`; `409 provider_unknown` while the saved SAML configuration is not the one running). An administrator with no password is left linked and named: `200 {"cleared", "kept"}`. Audited in the same transaction, `sso_binding_cleared` on each account and one `sso_links_cleared`. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
51. `keep_links_from` on either `PUT` says the same provider has a new name: its links move to the one being saved, in the same transaction as the settings, audited as `sso_links_kept`. A subject already linked at the new name stays where it was, and the stranding guard does not count it as a way in. A save that sends it asks for the proof clearing asks for (rule 50), before anything is built or saved. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
52. Links from before 1.3.0 belong to the provider configured when migration `000095` ran. A SAML link carries the metadata's source until the server first loads that metadata, and then the entity ID; one whose subject another live account already holds at that entity ID keeps the source's name. The database refuses a subject with an empty provider (migration `000096`). (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")

## Edge cases

1. A user account bound to OIDC signs in through SAML with the same address: `account_link_refused`, nothing is written. The administrator clears the binding and the next SAML sign-in links it. (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)
2. A deleted account that only the other provider created, a deleted local account and a service account keep their address: the sign-in is `email_taken` and the row is unchanged. (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_OtherDeletedAccountsKeepTheirAddress) (test: backend/internal/domain/user/federation_internal_test.go#TestRecreatesAfterDelete)
3. A returning OIDC person comes back with a new address, the same subject: the old row is retired (its OIDC subject too) and a new account is created. (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ADeletedOIDCAccountIsRecreated)
4. Sixteen concurrent sign-ins of a returning person after deletion end with one live account and one retired row, and no error for any of them. (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ConcurrentSignInsAfterDeleteMakeOneAccount) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_ConcurrentSignInsAfterDeleteMakeOneAccount)
5. A known subject whose provider now sends another account's address in other capitals is `email_taken`, and nothing is written. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_KnownSubjectOntoAnotherAccountsAddressInOtherCapitals) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_KnownSubjectOntoAnotherAccountsAddressInOtherCapitals)
6. A known subject whose address differs from the stored one only in capitals changes nothing. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_KnownSubjectAddressInOtherCapitalsIsNoChange) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_KnownSubjectAddressInOtherCapitalsIsNoChange)
7. A re-authentication with no provider authentication time at all is `reauth_not_proved`; a signed-in account that differs from the provider's subject is `reauth_wrong_account`; with no signed-in account the sign-in goes on. (test: backend/internal/server/sso_signin_test.go#TestReauthRefusal)
8. A sign-in refused as `saml_required` is OIDC only and is decided before the upsert, so nothing is provisioned or adopted for it. (test: backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn)
9. Clearing the binding of an administrator that has no password is refused `400` and the subject is kept. (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)
10. Clearing a binding that is already empty answers `204` and writes no second audit entry. (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)

## Flows

```mermaid
flowchart TD
  A[Subject arrives with an address] --> B{An account holds this subject?}
  B -- yes --> C[syncKnownIdentity: inactive refused, domain list, write address and name]
  B -- no --> D{Who holds the address?}
  D -- nobody --> E[Create a user account]
  D -- deleted, same provider created it --> F[Retire old row, create new account, audit both]
  D -- service account, deleted otherwise --> G[email_taken]
  D -- live account --> H{linkRefusal}
  H -- disabled --> I[account_disabled]
  H -- administrator, other provider bound, other subject --> J[account_link_refused]
  H -- linkable --> K[Guarded write, audit saml_linked or oidc_linked]
  D -- live, SAML created it, new NameID --> L[Relink, or park for an administrator with a password]
```

Caption: How one sign-in with an unknown subject is decided, the same for SAML and OIDC except the relink branch (SAML only). (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/internal/domain/user/service.go#Service.upsertOIDCOnce) (src: backend/internal/domain/user/federation.go#linkRefusal)

```mermaid
sequenceDiagram
  participant B as Browser
  participant S as Server
  participant D as Database
  B->>S: callback (assertion completed, or OIDC code)
  S->>S: reauthRefusal when started as a re-authentication
  S->>D: allowed-domain list, subject lookup
  S->>D: UpsertSAMLUser or UpsertOIDCUser (up to 3 passes)
  alt refusal
    S-->>B: 303 /login?error=code (ssoRefusalCode)
  else fault
    S-->>B: ERROR line, 303 /login?error=internal_error
  else accepted
    S->>S: convert copies, factor profile, signInSSO
    S-->>B: 303 / or /login?sso_step=...
  end
```

Caption: The shared tail of both callbacks. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| DELETE | `/api/v1/admin/users/{id}/sso-binding` | `adminClearSSOBinding` | administrator, signed-in session with a fresh proof; no API key or OAuth client |
| GET | `/api/v1/admin/oidc` | `getOIDCConfig` | administrator; session only for the SSO configuration reads (see [[oidc]]) |
| GET | `/api/v1/auth/oidc/login`, `/api/v1/auth/oidc/callback` | see [[oidc]] | anyone (unauthenticated browser flow) |
| GET, POST | `/api/v1/auth/saml/login`, `/api/v1/auth/saml/acs`, `/api/v1/auth/saml/complete` | see [[saml]] | anyone (unauthenticated browser flow) |

(src: docs/api/openapi.yaml#adminClearSSOBinding) (src: docs/api/openapi.yaml#getOIDCConfig)

### MCP tools

Not applicable: no MCP tool signs a person in or clears a binding.

### UI

- Login page (`frontend/src/pages/LoginPage.tsx`): reads `?error=` through the `SSO_ERRORS` allowlist and `?sso_step=` through `SSO_STEPS`. (src: frontend/src/pages/LoginPage.tsx#SSO_ERRORS) (src: frontend/src/pages/LoginPage.tsx#SSO_STEPS)
- User detail page (`frontend/src/pages/admin/UserDetailPage.tsx`): a **Single sign-on binding** row with a **Clear binding** button, shown when the account is not a service account and its `auth_type` lists SAML or OIDC. It opens a confirmation (title "Clear the single sign-on binding of ..."; the text says password, authenticator, role and tickets are not touched and nobody is signed out). The row and the confirmation say the next single sign-on links the account again, except for an administrator, whom they tell to sign in with their password, because single sign-on is not linked to an administrator by email address. The API client is `clearSSOBinding`. (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage) (src: frontend/src/api/admin.ts#clearSSOBinding)

## Configuration

- `saml_enabled`, `allowed_email_domains`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret` and `oidc_redirect_url` ([[settings-keys]]).
- `BASE_URL`, which the default OIDC redirect URL and the SAML URLs are computed from ([[env-vars]]).

## Events and audit

`saml_linked`, `oidc_linked`, `saml_relinked`, `saml_relink_prompted`, `email_released`, `replaced_deleted_user` and `sso_binding_cleared`, all on entity type `user`, written best effort and detached from the request (see [[adr-0005-account-audit-best-effort]]). The domain exemption entry is [[allowed-email-domains]]. No event is raised for the outbox.

## Security notes

- Binding hands an account to whoever the IdP says owns an address, so the rule is one function with one table of tests and the write asks again. An administrator is never bound, so an IdP cannot take over an administrator by address. (src: backend/internal/domain/user/federation.go#linkRefusal)
- A new NameID or `sub` is never taken from the IdP's word for an account the provider did not create; clearing a binding needs an administrator with a fresh proof and a session. (src: backend/internal/server/routes.go#Server.adminRouter)
- The refusal redirect never carries text from the request; the log cap bounds what an unauthenticated caller can make the log hold. (src: backend/internal/server/sso_signin.go#loginRefused) (src: backend/internal/server/sso_signin.go#capLogText)
- Trust: the IdP's address attribute is the identity for a link or relink. Check which attribute is mapped to the address and that users cannot edit it at the provider. (spec: DESIGN.md, section "SAML (Optional, Off by Default)")

## Tests that pin it

- `backend/internal/domain/user/federation_internal_test.go#TestLinkRefusal`, `#TestRecreatesAfterDelete`: the two rules, one table each, run for both providers.
- `backend/internal/database/userstore/sso_link_writes_test.go#TestLinkWritesAskTheSameRules`: the two guarded writes mean the same as the Go rule.
- `backend/internal/database/userstore/saml_signin_test.go` and `oidc_signin_test.go`: the store-level sign-ins for each provider, including races and audit.
- `backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn`: one scenario table run through SAML and OIDC by one driver; a difference between them is written into its row with the reason.
- `backend/internal/server/sso_signin_test.go`: the refusal table, the log cap and the re-authentication check.
- `backend/internal/server/sso_oidc_decisions_test.go` and `sso_oidc_fetch_test.go`: OIDC refusals and log lines, the live flag, the sweep, the redirect URL and the clear-binding action.
- `backend/internal/domain/auth/idpfetch_internal_test.go`: the client's redirect, timeout and cap rules.

## Rebuild checklist

- [ ] C1 tables listed and linked
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings keys and `BASE_URL` linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit actions listed
- [ ] C7 UI pages named
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0005-account-audit-best-effort]] linked
- [ ] C10 open questions flagged
- [ ] C11 facts stated, not only cited
- [ ] One link function and one recreate function used by both providers; one test table per rule run against both providers
- [ ] The guarded link statements re-ask every rule at the write
- [ ] One refusal-code table; one fixed redirect; one capped log helper
- [ ] One IdP fetch client with timeout, body cap and an https-only redirect rule

## Open questions

> [!question] The doc comment of `syncKnownIdentity` says the OIDC callback "passes nil" for `allowedDomains`. The code passes the list read in the callback (`UpsertOIDCUser(..., domains)`), and `UpsertOIDCUser`'s own comment says the list is asked of a known subject on every sign-in. This note states what the code does. (src: backend/internal/domain/user/federation.go#Service.syncKnownIdentity) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)
