---
title: SAML administrator relink
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/federation.go
  - backend/internal/domain/user/service.go
  - backend/internal/server/handler_saml_relink.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/routes.go
  - backend/internal/domain/auth/session.go
  - backend/internal/database/userstore/userstore.go
  - backend/queries/users.sql
  - frontend/src/pages/LoginPage.tsx
  - frontend/src/api/auth.ts
design_sections:
  - SAML (Optional, Off by Default)
migrations: ["000001"]
openapi_tags: ["Single sign-on"]
aliases: [saml relink, saml_relink, NameID relink, relink proof]
---
# SAML administrator relink

A SAML NameID is the permanent key of a SAML-bound account. When an identity provider (IdP) sends a NameID the account does not know, but the address belongs to a SAML-bound account, the help desk normally treats it as the same person under a new NameID and replaces the stored one (a relink). For an administrator who also has a help desk password, that would let anyone who can make the IdP assert the address take over the most powerful account. So for that one kind of account the relink waits: nothing is written and nobody is signed in until the person signs in once with the local password (and the second step, if the account owes one), and then confirms the new NameID. A SAML-only administrator, with no password, has no local proof to give and is relinked as before.

**Spec:** `DESIGN.md`, section "SAML (Optional, Off by Default)", provisioning step 2. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: when a relink waits (the test), what is parked and where, the prompt audit, the redirect to the login page, the ordinary local sign-in that proves the person, `POST /api/v1/auth/saml/relink`, `ConfirmSAMLRelink`, the one guarded statement that writes, the session-store behaviours that keep the proof honest, the error codes, the login-page step.

Out: how an assertion is validated and how a SAML sign-in becomes a session ([[saml]]); the shared link and recreate rules for both providers ([[sso-shared-signin]]); the allowed-domain list ([[allowed-email-domains]]); the local sign-in form, the password budgets and the second step ([[local-auth-and-passwords]], [[mfa-totp]], [[passkeys]]).

## Concepts

- **Relink**: replacing `users.saml_subject` of a live SAML-bound account with a new NameID that arrived with the account's address. (src: backend/queries/users.sql:1002)
- **Parked relink** (`PendingSAMLRelink`): the account id, the NameID the account held (`OldSubject`), the new NameID, the display name from the assertion and a deadline `Until`. It lives in the browser's session and nowhere else. (src: backend/internal/domain/user/federation.go#PendingSAMLRelink)
- **Local proof**: a session whose `ProvedWith` is `password`, begins `totp:` or begins `passkey:`, which the sign-in form and its second step set. `sso` and `none` are not local proof. (src: backend/internal/domain/auth/session.go#ProvedLocally)
- **Relink window** (`auth.SAMLRelinkWindow`): 25 minutes, derived as the 10-minute pre-login window plus the 15-minute enrolment window. (src: backend/internal/domain/auth/session.go#SAMLRelinkWindow)

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | reads `role`, `password_hash`, `saml_subject`, `disabled`, `deleted_at`, `service_account`, `email`; the confirmation writes `saml_subject`, `display_name` (only when the assertion's name is not blank) and `updated_at`, and nothing else | [[data-identity-and-sessions#users]] |
| `sessions` | the parked relink is a string under the key `saml_relink` in the gob-encoded session values of the browser's pre-login session, which becomes the signed-in session when the person signs in locally | [[data-identity-and-sessions#sessions]] |
| `audit_log` | writes `saml_relink_prompted` (at the prompt) and `saml_relinked` (at the confirmation), entity type `user` | [[data-audit]] |
| `settings` | reads `allowed_email_domains` at the prompt and again at the confirmation | [[settings-keys]] |

(src: backend/internal/server/handler_saml_relink.go#samlRelinkKey) (src: backend/internal/database/sessionstore/sessionstore.go#Store.rowFor)

## Rules

### When a relink waits

1. A SAML sign-in reaches the relink step when no account holds the NameID and the address belongs to a live account whose `saml_subject` is not empty (an account SAML created, or one that was linked to SAML). The account is first refused if it is disabled (`account_disabled`) and if the allowed-domain list does not admit the address (`domain_not_allowed`); only then is the relink decided. (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestSAMLSignIn_RelinkProofDecidedAfterDisabledAndDomain)
2. The relink waits for a local proof exactly when the account is an administrator and has a password hash. Staff and user accounts with a password, and administrators with no password (SAML-only), are relinked straight away, with a `saml_relinked` entry that carries no `local_proof` flag. The test does not look at a second factor: whether one is owed is decided by the local sign-in. (src: backend/internal/domain/user/federation.go#relinkNeedsLocalProof) (test: backend/internal/domain/user/relink_proof_internal_test.go#TestRelinkNeedsLocalProof) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestSAMLSignIn_RelinkUnchangedForOthers) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_RelinkUnchangedForOthers)
3. When it waits, `UpsertSAMLUser` writes nothing to the account, writes one `saml_relink_prompted` audit entry, and returns the matched account with `ErrSAMLRelinkNeedsProof`. The entry is on the account (entity type `user`), has no actor (nobody is signed in) and an empty `after`; neither the NameID nor the address is written. Every prompt writes its own entry. (src: backend/internal/domain/user/federation.go#Service.writeRelinkPromptAudit) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestSAMLSignIn_AdminWithPasswordRelinkNeedsLocalProof) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn)
4. The SAML completion handler answers `ErrSAMLRelinkNeedsProof` by parking the relink and redirecting. It parks `UserID` (the matched account), `OldSubject` (the subject the account holds now), `NewSubject` (the NameID as the assertion carried it), `DisplayName` (the name read from the assertion) and `Until` (now plus `SAMLRelinkWindow`). It writes one `INFO` line, "SAML relink waits for the administrator's password", with the account id, then answers `303` to `/login?sso_step=saml_relink`. (src: backend/internal/server/handler_saml_relink.go#Server.promptSAMLRelink) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn)
5. Parking replaces the browser's session. The parked value is stored under the session key `saml_relink` as a JSON string (a string, so gob needs nothing registered), and the session's own data is reset to the empty `SessionData`, so nobody is signed in; the session is then re-minted under a new id, which also ends whatever session the browser held (any account's). That reset is what guarantees the only way from here to a signed-in session is a new sign-in. A second prompt in the same browser replaces the first. (src: backend/internal/server/handler_saml_relink.go#Server.parkSAMLRelink) (src: backend/internal/server/handler_auth.go#Server.mintSession) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn)
6. A session with no user is the pre-login state and its row lives `PreLoginWindow` (10 minutes), not the session lifetime. Once the person signs in with the form, the session becomes a user session and keeps the parked value; `Until` (25 minutes after the prompt) is what then bounds the confirmation. The 25 minutes is derived, not chosen: the pre-login row lives until the password is typed, and the longest second step after it (enrolling a factor) gets the enrolment window. (src: backend/internal/server/handler_auth.go#Server.mintSession) (src: backend/internal/domain/auth/session.go#PreLoginWindow)

### The local sign-in is the ordinary one

7. The person proves themselves with the ordinary `POST /api/v1/auth/local/login` and, when owed, the second step (an authenticator code, a passkey, an enrolment, a new password). The same per-address budget, tarpit, `login_throttled` entry, authenticator-code budget, passkey requirement and enrolment apply, so a guess made here counts exactly as one made on the sign-in page. The relink route takes no password. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: docs/api/openapi.yaml#samlRelink) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_GuessesShareTheSignInBudget) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_WrongCodesSpendTheSharedMFABudget)
8. The password step re-mints the session through `startSession` and the second step through `writeSession`; both carry the session values over, so the parked value survives them. A passkey sign-in or a code verification re-writes `ProvedWith` to `passkey:<id>` or `totp:<fingerprint>`. (src: backend/internal/server/handler_auth.go#Server.startSession) (src: backend/internal/server/handler_auth.go#Server.writeSession) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_TOTPAdminMustVerifyFirst) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_PasskeyRequiredAdminMustUseKey)
9. A single sign-on sign-in, SAML or OIDC, drops any parked relink the browser held: `signInSSO` deletes the key before it writes the new session. Otherwise a passkey step an SSO sign-in owes could rewrite `ProvedWith` to a passkey and pass as the local proof the parked value waits for, without the password being typed, for an account that holds both a SAML and an OIDC subject. A SAML sign-in that is refused does not reach `signInSSO` and leaves the parked value. (src: backend/internal/server/handler_auth.go#Server.signInSSO) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_OIDCSignInThenPasskeyIsNotAProof) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_SuccessDropsAStalePrompt)
10. Signing out (`POST /api/v1/auth/local/logout`, which the page's **Start over** calls) deletes the session row and with it the parked value. (src: backend/internal/server/handler_auth.go#Server.handleLogout) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_LogoutDropsThePrompt)

### The confirmation

11. `POST /api/v1/auth/saml/relink` takes no body and answers `204` when the relink is written. It is registered under the auth routes with `DenyMachineCredentials` and `RequireMFA`, so a caller must have a session: no session is `401`; an API key or OAuth client is `403 session_required`; a session that owes a password change is `403 password_change_required`; a session that owes a second step is `403 mfa_required` before the handler runs, and the parked value is not spent. The origin guard applies, so a cross-origin POST is `403 origin_not_allowed` and nothing is spent. (src: backend/internal/server/routes.go#Server.authRouter) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_Doors) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_TOTPAdminMustVerifyFirst)
12. The handler decides in this order. (1) Nothing parked in the session: `409 saml_relink_not_pending`, and nothing is spent. (2) The parked value is deleted from the session and the session is re-written under a new id before anything else is decided, so the value is single use whatever the outcome. (3) A value that does not parse as JSON: `409 saml_relink_not_pending`. (4) A session whose proof is not local (`ProvedLocally` false): `403 saml_relink_needs_password`. (5) The allowed-domain list is read (a read fault is an error response and the value is already spent). (6) `ConfirmSAMLRelink`. (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_SSOSessionIsNotAProof) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_Doors)
13. `ConfirmSAMLRelink` decides in this order. (1) The prompt is expired (`now` is not before `Until`): `ErrSAMLRelinkStale`. (2) The signed-in account is not the parked one: `ErrSAMLRelinkWrongAccount`. (3) The account is not found, or is deleted, disabled or a service account: `ErrSAMLRelinkStale`. (4) The allowed-domain list does not admit the account's address, with the exemption for administrators honoured (it is asked again because the setting can change in the window): `ErrDomainNotAllowed`. (5) The guarded write matches no row: `ErrSAMLRelinkStale`. Expiry is therefore reported before a wrong account. The role is not asked again: an account demoted in the window would have relinked without proof, so requiring it would only be stricter, and a demoted account is relinked. (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestConfirmSAMLRelink) (test: backend/internal/domain/user/relink_proof_internal_test.go#TestPendingSAMLRelinkExpired)
14. The write is one guarded statement, `RelinkSAMLSubjectFrom`: it sets the new subject, and the name only when the assertion's is not blank, where the account still holds exactly the subject it held when the prompt was made, still has a non-empty subject, is live, enabled and not a service account, and no other account holds the new subject. Among live accounts the unique index `users_saml_subject_idx` (migration `000093`) holds that too: a write it refuses reads as "not applied". It writes the subject, the name and `updated_at`, and nothing else. (src: backend/queries/users.sql:1021) (src: backend/internal/database/userstore/userstore.go#Store.RelinkSAMLSubjectFrom) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestRelinkSAMLSubjectFrom)
15. The handler maps the outcomes to: `204`; `403 saml_relink_wrong_account` for `ErrSAMLRelinkWrongAccount`; `409 saml_relink_not_pending` for `ErrSAMLRelinkStale`; `403 domain_not_allowed` for `ErrDomainNotAllowed`; any other error through the common error mapper. (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_WrongAccount) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_Expired) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_AccountChangedMeanwhile)
16. A successful confirmation writes `saml_relinked` on the account: actor the account itself, `after` `{"saml_subject_changed": true, "local_proof": true}`, no NameID and no address. No session ends and the security epoch does not move, as for every link. The session the person is signed in with carries on as the ordinary local session it is. (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_PasswordOnlyAdmin) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestConfirmSAMLRelink)
17. After a confirmation, the new NameID signs straight in: its next SAML sign-in finds the account by subject. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_PasswordOnlyAdmin)

### What the login page does

18. `/login?sso_step=saml_relink` is one entry of the page's allowlist of steps (`SSO_STEPS`): it shows the ordinary credentials form with a line saying why ("Confirm it is you with your help desk password to link your new single sign-on identity", then a paragraph explaining that the IdP signed the person in with an identity this help desk has not seen for the account, that one sign-in with the password and the second step links it, and "If you did not just sign in with single sign-on, choose Start over"), hides the single sign-on buttons and shows **Start over**. An unknown `sso_step` value is ignored. (src: frontend/src/pages/LoginPage.tsx#SSO_STEPS) (test: frontend/src/pages/login-saml-relink.test.tsx#"says why, hides the single sign-on buttons and offers Start over") (test: frontend/src/pages/login-saml-relink.test.tsx#"an unknown sso_step is still ignored")
19. Every finished sign-in on the page ends in one function, `landAfterSignIn`. When the page was opened with the relink step it calls `POST /api/v1/auth/saml/relink` there, after the password, and after the code, the passkey, the enrolment or the new password the account owes, and only then navigates. A refusal shows a card titled "Single sign-on not linked" with fixed text and a **Continue** button, because the person is signed in anyway. The fixed text is keyed by code: `saml_relink_not_pending` (the request expired or changed; sign in with single sign-on again), `saml_relink_wrong_account` (signed in as a different account; nothing was linked), `domain_not_allowed`; any other code shows a generic "not linked" text. The server's own words are never shown. (src: frontend/src/pages/LoginPage.tsx#LoginPage) (src: frontend/src/pages/LoginPage.tsx#RELINK_ERRORS) (src: frontend/src/api/auth.ts#confirmSAMLRelink) (test: frontend/src/pages/login-saml-relink.test.tsx#"links before navigating when the password owes nothing") (test: frontend/src/pages/login-saml-relink.test.tsx#"verifies the code first, and links after it") (test: frontend/src/pages/login-saml-relink.test.tsx#"links after the new password")
20. **Start over** calls the sign-out route, removes `sso_step` from the address and shows the ordinary form; a sign-in from there is an ordinary one and nothing is linked. (src: frontend/src/pages/LoginPage.tsx#LoginPage) (test: frontend/src/pages/login-saml-relink.test.tsx#"Start over signs out and returns the ordinary form")

## Edge cases

1. A browser that already holds somebody's signed-in session is replaced by the pre-login session when the prompt is parked; the session it held no longer authenticates. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn)
2. An administrator with a password and an authenticator: the sign-in answers that a code is owed, the relink call is `403 mfa_required` and does not spend the parked value, and after the code is verified the call is `204`. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_TOTPAdminMustVerifyFirst)
3. An administrator whose role needs a passkey: an authenticator code alone does not pass; the call is `403 mfa_required` until a registered key has been used. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_PasskeyRequiredAdminMustUseKey)
4. The person signs in locally as a different account: `403 saml_relink_wrong_account`, nothing is written, and a second call is `409 saml_relink_not_pending` because the value was spent. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_WrongAccount)
5. The prompt has expired: `409 saml_relink_not_pending` and the old subject is kept. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_Expired)
6. The account was cleared and re-bound to another subject after the prompt: `409 saml_relink_not_pending` and the other subject is kept. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_AccountChangedMeanwhile)
7. The new NameID is held by another account by the time of the confirmation, or the account was disabled or deleted: the statement writes nothing and the call is `409`. (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestConfirmSAMLRelink)
8. The allowed-domain list no longer admits the address at the confirmation: `403 domain_not_allowed`, nothing written. (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestConfirmSAMLRelink)
9. A session an IdP signed in (`ProvedWith` `sso`) with a relink planted in it is not a proof: `403 saml_relink_needs_password`, the value is spent, and the account is unchanged. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_SSOSessionIsNotAProof)
10. Not signed in, an API key, or a cross-origin POST are refused before the handler spends anything; a signed-in session with nothing parked is `409 saml_relink_not_pending`. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_Doors)
11. A SAML-only administrator, and staff with a password, are relinked at once with no prompt entry. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_RelinkUnchangedForOthers)
12. An IdP that sends a different NameID at every sign-in asks such an administrator for the password at every SAML sign-in; the fix is to request a persistent NameID, which the authentication request already does. (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
> [!question] No test pins edge case 12; it follows from rule 2.
13. The parked `NewSubject` is the NameID as the assertion carried it, while the sign-in's own matching trims the NameID first. A NameID with leading or trailing whitespace would be written untrimmed by the confirmation and would not match the trimmed lookup at the next sign-in. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/server/handler_saml_relink.go#Server.promptSAMLRelink)
> [!question] No test pins this. It is a reading of the code (the NameID is passed to `promptSAMLRelink` as `claims.Subject`); whether the SAML library ever returns a NameID with surrounding whitespace was not checked.

## Flows

```mermaid
sequenceDiagram
  participant B as Browser
  participant S as Server
  participant I as Identity provider
  B->>I: SAML sign-in
  I-->>S: assertion, new NameID, address of an administrator with a password
  S->>S: UpsertSAMLUser returns ErrSAMLRelinkNeedsProof, writes saml_relink_prompted
  S-->>B: 303 /login?sso_step=saml_relink (pre-login session holds the parked relink)
  B->>S: POST /auth/local/login (password)
  S-->>B: session for the account, second step if owed
  B->>S: POST /auth/local/mfa/verify or passkey finish (if owed)
  B->>S: POST /auth/saml/relink
  S->>S: spend parked value, ProvedLocally, ConfirmSAMLRelink, saml_relinked
  S-->>B: 204
```

Caption: A SAML relink of an administrator with a password, from the assertion to the confirmation. (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| POST | `/api/v1/auth/saml/relink` | `samlRelink` | a signed-in session of any role that has passed its second factor and owes no password change; no API key or OAuth client; no body |

(src: docs/api/openapi.yaml#samlRelink)

### MCP tools

Not applicable: relink is a browser sign-in step and has no MCP twin.

### UI

`frontend/src/pages/LoginPage.tsx` (the `saml_relink` step, the relink line, **Start over**, the "Single sign-on not linked" card) and `frontend/src/api/auth.ts#confirmSAMLRelink`. (src: frontend/src/pages/LoginPage.tsx#LoginPage) (src: frontend/src/api/auth.ts#confirmSAMLRelink)

## Configuration

`allowed_email_domains` ([[settings-keys]]), read at the prompt and at the confirmation. The window is a constant, not a setting: `SAMLRelinkWindow` is 25 minutes. (src: backend/internal/domain/auth/session.go#SAMLRelinkWindow)

## Events and audit

`saml_relink_prompted` (no actor, empty `after`) at every prompt; `saml_relinked` with `saml_subject_changed` and `local_proof` at a confirmation. A relink that needed no proof writes `saml_relinked` with `saml_subject_changed` only. All are written best effort and detached from the request ([[adr-0005-account-audit-best-effort]]). An administrator reading the audit log can see that someone at the IdP asserted their address even when nobody ever typed the password. (src: backend/internal/domain/user/federation.go#Service.writeLinkAudit)

## Security notes

- The IdP's address attribute is the identity for a relink. Binding an administrator with a password to a new NameID on the IdP's word alone would let anyone who can make the IdP assert the address sign in as that administrator, so the relink waits for a local proof. A SAML-only administrator has nothing local to prove and keeps the documented trust. (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
- The route takes no password. The password and second step are checked by the ordinary sign-in with its budgets, so there is no second place to guess one. (src: docs/api/openapi.yaml#samlRelink)
- `ProvedLocally` is checked where the write happens, so a later change to the session lifecycle cannot quietly turn a single sign-on session into a proof. The route also refuses an `sso` session today. (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_SSOSessionIsNotAProof)
- A prompt is spent by the call, whatever the outcome, so a stolen pre-login session cannot be used twice; a session still owing a step is refused first and keeps it. (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink)

## Tests that pin it

- `backend/internal/server/handler_saml_relink_test.go`: the prompt, the confirmation for each kind of second step, the budgets, every refusal, the doors, the OIDC passkey case, logout.
- `backend/internal/database/userstore/saml_relink_proof_test.go`: the store-level decision (prompt, others unchanged, disabled and domain first), the guarded statement and `ConfirmSAMLRelink`.
- `backend/internal/domain/user/relink_proof_internal_test.go`: who needs the proof; the prompt's expiry boundary.
- `frontend/src/pages/login-saml-relink.test.tsx`: the login-page step.

## Rebuild checklist

- [ ] C1 tables listed and linked
- [ ] C2 route listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings key linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit actions listed
- [ ] C7 UI named
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0005-account-audit-best-effort]] linked
- [ ] C10 open questions flagged
- [ ] C11 facts stated, not only cited
- [ ] An administrator with a password, arriving under a new NameID, is not signed in and nothing is written but the prompt entry
- [ ] The parked value survives the local sign-in and its second step and is dropped by any SSO sign-in and by sign-out
- [ ] The confirmation spends the value whatever the outcome, requires a local proof, and writes with the guarded statement

## Open questions

> [!question] See edge case 13 (the untrimmed NameID in the parked value).
