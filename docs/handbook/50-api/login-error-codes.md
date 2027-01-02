---
title: Login page error and step codes
type: note
area: api
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/server/sso_signin.go
  - backend/internal/server/handler_oidc.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/handler_saml_relink.go
  - backend/internal/domain/auth/saml.go
  - frontend/src/pages/LoginPage.tsx
  - frontend/src/lib/enrolNow.ts
design_sections:
  - "SAML (Optional, Off by Default)"
  - "OIDC (Optional, Off by Default)"
migrations: []
openapi_tags: []
aliases: [login error codes, login?error, sso_step, ssoRefusalCode, SSO_ERRORS, account_link_refused]
---
# Login page error and step codes

When a person comes back from an identity provider, the server cannot answer with JSON: a browser is following a redirect. It sends the browser to the login page with a code in the address, `/login?error=<code>` for a refusal and `/login?sso_step=<code>` for a second step the sign-in still owes. The page turns the code into fixed text. This note lists every code, which provider writes it, what it means, where the server decides it, and the text the page shows. The JSON error codes of the API are in [[error-codes]]; the sign-in flows are in [[saml]] and [[oidc]].

**Spec:** `DESIGN.md`, sections "SAML (Optional, Off by Default)" and "OIDC (Optional, Off by Default)". This note maps the spec to the code. DESIGN.md wins on conflict.

## Scope

In: the codes written into `/login?error=` and `/login?sso_step=` by the SAML and OIDC callbacks, the SAML slo landing and the SPA itself; the table that maps an account refusal to a code; the order in which each callback decides; the text map on the login page; the refusal codes of the SAML relink confirmation, which the page maps too.

Out: the JSON codes of the same routes when called by a script ([[error-codes]]); the consent page's `/connect?error=` codes ([[oauth-and-well-known]]); the account-link rule itself and the relink flow ([[saml]], [[oidc]]); the fetch rules that decide whether SAML or OIDC loads at all ([[idp-outbound-fetch]]).

## Concepts

- **Refusal code**: a fixed lower-case word written by `loginRefused` into `/login?error=`. It never carries text from the request or from the identity provider. (src: backend/internal/server/sso_signin.go#loginRefused)
- **Fault**: a failure that is not the person's, such as a store error. `ssoFault` logs one ERROR line and answers `internal_error`. (src: backend/internal/server/sso_signin.go#ssoFault)
- **Step code**: a word in `/login?sso_step=` that names which second step to show. It only chooses a screen; the server enforces the step whatever the address says. (src: frontend/src/pages/LoginPage.tsx#SSO_STEPS)
- **Account refusal**: an error the user service returns from `UpsertOIDCUser` or `UpsertSAMLUser` that means the sign-in is not allowed for this account. (src: backend/internal/server/sso_signin.go#ssoRefusalCode)

## Data

Not applicable: no table. The codes live in the address and in two Go tables and one TypeScript map.

## Rules

### How a code gets into the address

1. Every refusal after a return from an identity provider is a `303 See Other` to `/login?error=<code>`, where `<code>` is one of the server's own fixed strings, URL-escaped. A refusal never answers JSON, because a browser is following the provider and would show it raw (#401). (src: backend/internal/server/sso_signin.go#loginRefused)
2. The refusals of an upsert go through one table, `ssoRefusalCode`, for both providers. It tests in this order: `ErrUserDisabled` gives `account_disabled`; `ErrAccountLinkRefused` gives `account_link_refused`; `ErrSubjectRequired` gives the caller's malformed code; `ErrEmailRequired` gives `email_not_verified`; `ErrValidation` gives `invalid_email`; `ErrDomainNotAllowed` gives `domain_not_allowed`; `ErrEmailTaken` gives `email_taken`. An error that is none of these is not a refusal: the caller logs it and answers `internal_error`. (src: backend/internal/server/sso_signin.go#ssoRefusalCode) (test: backend/internal/server/sso_signin_test.go#TestSSORefusalCode)
3. The only thing the two providers disagree on in that table is the code for a sign-in with no subject: `invalid_id_token` for OIDC (the token's fault) and `invalid_assertion` for SAML (the assertion's). The caller passes it in. (src: backend/internal/server/sso_signin.go#ssoRefusalCode) (test: backend/internal/server/sso_signin_test.go#TestSSORefusalCode)
4. A refusal that wraps two of these errors is answered by the first the table lists, so the answer does not depend on which provider asked. (test: backend/internal/server/sso_signin_test.go#TestSSORefusalCode_AnErrorThatWrapsTwoSentinels)
5. A fault is one ERROR line ("SAML sign-in failed" or "OIDC sign-in failed") with the error text cut to 200 bytes (`capLogText`), then `/login?error=internal_error`. An OIDC refusal is one WARN line, `OIDC sign-in refused`, with its code. A SAML refusal by the upsert is redirected with no log line; a refusal at the ACS is one WARN line, `SAML sign-in refused`, with the path and a reason and no code, except a failure to record the assertion in the ledger, which is one ERROR line, `SAML sign-in failed`, and is still answered `saml_refused`; a refused SAML re-authentication is redirected with no log line; a spent hand-over cookie is one WARN line with no code. A fault is never also logged as a refusal. (src: backend/internal/server/sso_signin.go#ssoFault) (src: backend/internal/server/sso_signin.go#capLogText) (src: backend/internal/server/saml_refusal_log.go#logSAMLRefusals) (src: backend/internal/server/saml_assertion_spender.go#errSAMLLedgerFailed) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCCallback_OtherTokenRefusalsAreOneErrorLine)
6. A fixed code carries no details of the person. The text the identity provider sent (an `error_description`, an exception message) goes to the log only, capped, and never into the redirect. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/auth/saml.go#onACSError)

### The OIDC callback, in the order it decides

`GET /api/v1/auth/oidc/callback` tests, in this order, and the first that fails ends the sign-in with its code. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)

7. No session data on the browser's session: `invalid_session`. A state parameter that is missing or is not the session's stored state: `invalid_state`. These two leave the stored state as it was. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_NoSessionCookie) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_StateMismatch) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_MissingStateParamIsReportedAsInvalidState)
8. From here the state is spent: every later refusal first clears the state, nonce and code verifier from the session, so a state left behind by a failed callback cannot be completed later with another code. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_StateIsNotReplayable)
9. An `iss` parameter that names an issuer other than the one this login started with: `invalid_id_token` (RFC 9207). The provider's own `error` parameter (`access_denied`, `consent_required` and others): `idp_error`. No `code`: `missing_code`. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_IdPErrorResponse) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_MissingCode)
10. The token endpoint refuses the code with `invalid_grant`: `code_rejected`, as a refusal at WARN. Any other refusal at the token endpoint (a wrong client secret, an unauthorised client, a token endpoint that is down) is a fault: `internal_error`, one ERROR line with the provider's error code and the HTTP status but not the body. (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCCallback_InvalidGrantHasItsOwnCode) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCCallback_OtherTokenRefusalsAreOneErrorLine)
11. A token response with no `id_token`: `missing_id_token`. An ID token that does not verify, or carries the wrong nonce: `invalid_id_token`. A token with a claim the help desk cannot store: `invalid_id_token`. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_WrongNonceIsRejected) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_TokenValidation)
12. A sign-in that was started as a re-authentication (`?reauth=1`) is held to what it is for before anything is provisioned: the provider must say it asked the person just now (`reauth_not_proved`) and the subject must be the account the browser is already signed in as (`reauth_wrong_account`). A refusal writes nothing and leaves the session the person holds as it was. (src: backend/internal/server/sso_signin.go#reauthRefusal) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_RefusedBeforeAnythingIsProvisioned) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_AnotherAccountIsRefused)
13. An address the provider did not verify is dropped before the domain check and before any lookup by address; a first sign-in with no address left is refused `email_not_verified` later, by the upsert (rule 15), so when Require SAML (rule 14) is on it is `saml_required` instead. An address whose domain is not on the allowed list, for an account that is not exempt, is `domain_not_allowed`, decided before the upsert. A token with a blank subject is `invalid_id_token`, decided here: after the re-authentication check and the allowed-domain check and before Require SAML, so a blank-subject token whose verified address is off the list is `domain_not_allowed`. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCCallback_EmailVerifiedAsAString) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DomainNotAllowed)
14. When "Require SAML for staff and users" is on and the account the subject is bound to is not an administrator (or the subject is new, which is a plain user), the sign-in is `saml_required`. The check is made before the upsert and again on the row the upsert returns, because an administrator demoted in between would otherwise sign in once more as the staff account they now are. The WARN line carries the role and the first six bytes of the subject's SHA-256, never the address. (src: backend/internal/server/handler_oidc.go#samlRequiredRefused) (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_ADemotedAdminIsRefusedNextTime) (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_DoesNotAdoptALocalAccount)
15. The upsert's refusals go through `ssoRefusalCode` (rule 2) with `invalid_id_token` as the malformed code; anything else is a fault. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere)
16. A sign-in that passes ends in `signInSSO`, which redirects to `/` or, when a role must use a passkey and the provider did not assert a passkey-grade sign-in, to `/login?sso_step=<code>` (rule 28). (src: backend/internal/server/handler_auth.go#Server.signInSSO)

### The SAML endpoints, in the order they decide

17. The assertion consumer service (`POST /api/v1/auth/saml/acs`) answers every refusal with a `303` to one of two constant codes: `saml_refused` for anything (a response that does not verify, an IdP-initiated one, a missing tracking cookie, a replayed assertion, a body over 256 KiB, a request carrying `SAMLart`), and `saml_nameid_format` only when the response is refused for its status and its nested status code is `InvalidNameIDPolicy`. Nothing from the response or the error reaches the browser. The same XML under another failure is `saml_refused`. (src: backend/internal/domain/auth/saml.go#onACSError) (src: backend/internal/server/handler_auth.go#Server.handleSAMLACS) (test: backend/internal/domain/auth/saml_nameid_test.go#TestACSError_NameIDPolicyRefusalRedirectsToTheLoginPage) (test: backend/internal/server/handler_saml_artifact_test.go#TestSAMLACS_RefusesAnArtifactBeforeTheLibraryCanResolveIt)
18. The single-logout landing (`POST /api/v1/auth/saml/slo`) reads no body and no cookie, ends no session, and redirects to `/login?error=saml_logout_unsupported`. It does not depend on SAML being loaded. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSLO) (test: backend/internal/server/handler_saml_slo_test.go#TestSAMLSLO_LandsOnTheLoginPage) (test: backend/internal/server/handler_saml_slo_test.go#TestSAMLSLO_EndsNoSession)
19. After a good assertion the library redirects to `GET /api/v1/auth/saml/complete`, which turns the hand-over cookie into an application session. A hand-over cookie that has been spent (its signed input is recorded; a respelled copy is refused too) is `sso_session_used`. This check comes before the account is looked up, so a refused sign-in spends the cookie as well. Cookie faults (it cannot be cleared or read, or has the wrong shape) are `internal_error`. (src: backend/internal/server/handler_auth.go#Server.handleSAMLComplete) (test: backend/internal/server/handler_saml_cookie_test.go#TestSAMLComplete_RefusesARespelledSpentCookie) (test: backend/internal/server/handler_saml_cookie_test.go#TestSAMLComplete_RefusedSignInStillSpendsTheCookie)
20. A SAML re-authentication (the assertion answers a `reauth=1` request) is held to the same two refusals as OIDC, `reauth_not_proved` and `reauth_wrong_account`, before the account is provisioned. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_RefusedBeforeAnythingIsProvisioned) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_AnotherAccountIsRefused)
21. The SAML upsert's refusals go through `ssoRefusalCode` with `invalid_assertion` as the malformed code. Any other error is `ssoFault`, `internal_error`. SAML has no `saml_required` code: the setting restricts password and OIDC sign-in, not SAML. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (test: backend/internal/server/handler_saml_link_local_test.go#TestSAMLSignIn_LocalAccountsThatCannotBeLinkedAreRefusedByReason)
22. An administrator with a password whose address matches an account but whose NameID is new is not signed in and not refused: the new NameID is parked and the browser goes to `/login?sso_step=saml_relink` (rules 29 to 32). (src: backend/internal/server/handler_saml_relink.go#Server.promptSAMLRelink) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn)

### What each account refusal means

23. `account_link_refused`: an existing account holds the address the provider sent and the new subject may not be bound to it. The rule is one for both providers (`linkRefusal`): binding is allowed only for a live, enabled, non-administrator account with no subject of either provider yet. An administrator, an account bound to the other provider, and an account already bound to another subject of this provider are `account_link_refused`. Clearing a binding is an administrator's action, never a provider's. (src: backend/internal/domain/user/federation.go#linkRefusal) (test: backend/internal/server/handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere) (test: backend/internal/server/handler_saml_link_local_test.go#TestSAMLSignIn_RequireSAML_AdministratorIsNotLinkedAndKeepsPassword)
24. `email_taken`: the address is simply not available. A service account, or a deleted account that the provider did not itself create, keeps its address; a sign-in that is still changing under the server after three passes is answered the same. A deleted account that this provider created is recreated instead, not refused. (src: backend/internal/domain/user/federation.go#linkRefusal) (src: backend/internal/domain/user/federation.go#recreatesAfterDelete) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_EmailTakenRedirects)
25. `account_disabled`: the account the subject or the address leads to is disabled. (src: backend/internal/domain/user/federation.go#linkRefusal) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DisabledUserGetsNoSession)
26. `domain_not_allowed`: the address's domain is not on the allowed-domain list and the account is not exempt (an administrator can be exempted per account). `invalid_email`: the address does not parse. `email_not_verified`: an OIDC sign-in with no subject match and no verified address left (the provider did not verify it, or sent none); when Require SAML is on, `saml_required` is answered first (rule 14). SAML never answers it: it falls back to the NameID and an unusable address is `invalid_email`. (src: backend/internal/domain/user/service.go#ErrDomainNotAllowed) (test: backend/internal/server/sso_signin_test.go#TestSSORefusalCode)
27. `invalid_assertion` and `invalid_id_token` are the "malformed" pair of rule 3, but `invalid_id_token` is also the code of every OIDC token fault (rules 9 and 11). (src: backend/internal/server/sso_signin.go#ssoRefusalCode)

### Step codes

28. `/login?sso_step=<code>` is written by the server for three second steps: `passkey` (a registered key must be used), `passkey_enroll` (a key must be registered, and no authenticator code comes first) and `verify_then_passkey_enroll` (an authenticator code first, then a key). The choice is `ssoStepCode`: the key is held gives `passkey`; else, when an authenticator code is owed (the account holds an authenticator and the provider did not assert a factor), `verify_then_passkey_enroll`; else `passkey_enroll`. The session is then pending. (src: backend/internal/server/handler_auth.go#ssoStepCode) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_PasskeyRequired_AClassNeverMakesAPasskey) (test: backend/internal/server/handler_passkey_required_sidedoor_test.go#TestOIDCCallback_PasskeyRequired_HeldKey_MFAAssertionDoesNotOpenKeyRegistration)
29. `saml_relink` is the fourth server-written step. It means a new NameID waits for the administrator it belongs to. The server parks `{account, old subject, new subject, name, until}` in a new pre-login session for this browser (replacing any session the browser held), writes an audit entry (`saml_relink_prompted`, with no actor), and redirects. The parked value lives 25 minutes (`SAMLRelinkWindow`, the 10-minute pre-login window plus the 15-minute enrolment window). (src: backend/internal/server/handler_saml_relink.go#Server.promptSAMLRelink) (src: backend/internal/server/handler_saml_relink.go#Server.parkSAMLRelink) (src: backend/internal/domain/auth/session.go#SAMLRelinkWindow) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn)
30. On `saml_relink` the login page shows the ordinary form with a line saying the person must confirm it is them with their help desk password to link the new single sign-on identity, hides the SAML and OIDC buttons, and offers Start over (which signs out and returns the plain form). After the sign-in, including any code or password change it owes, the page calls `POST /api/v1/auth/saml/relink` before it navigates. (src: frontend/src/pages/LoginPage.tsx#LoginPage) (test: frontend/src/pages/login-saml-relink.test.tsx#"says why, hides the single sign-on buttons and offers Start over") (test: frontend/src/pages/login-saml-relink.test.tsx#"Start over signs out and returns the ordinary form") (test: frontend/src/pages/login-saml-relink.test.tsx#"verifies the code first, and links after it")
31. The relink confirmation is single use, whatever its outcome, and answers: `204` linked; `409 saml_relink_not_pending` (nothing parked, expired, malformed, or the account changed since); `403 saml_relink_wrong_account` (the person signed in as another account); `403 saml_relink_needs_password` (the session did not prove itself locally, for example it came from single sign-on); `403 domain_not_allowed`. The page maps these to fixed text: `saml_relink_not_pending` and `saml_relink_wrong_account` and `domain_not_allowed` have their own lines, and every other code, `saml_relink_needs_password` and a `500` included, shows one fallback line ("The new single sign-on identity was not linked. Sign in with single sign-on again to retry."). The person is signed in at that point, so the page offers Continue. (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (src: frontend/src/pages/LoginPage.tsx#RELINK_ERRORS) (test: frontend/src/pages/login-saml-relink.test.tsx#"links before navigating when the password owes nothing") (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_WrongAccount) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_Expired) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_SSOSessionIsNotAProof)
32. A sign-in by single sign-on of either kind drops a relink the browser had parked, so a second step that sign-in owes cannot pass as the local proof the parked value waits for. (src: backend/internal/server/handler_auth.go#Server.signInSSO) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_OIDCSignInThenPasskeyIsNotAProof)
33. The single-page app writes three step codes itself, never the server: `enrol_now` and `enrol_now_passkey` (a session that removed its last factor and owes a new one: the account page sends it there after clearing its stored user and remembering `/account` as the place to return to) and `passkey_enroll` (a session that has just verified its code on the cleanup screen and now owes a first key). (src: frontend/src/lib/enrolNow.ts#openEnrolNow) (src: frontend/src/lib/enrolNow.ts#openPasskeyEnrolAfterCode)

### What the login page does with a code

34. The page reads `?error=` once, at start, and shows only text from its own map, `SSO_ERRORS`. A code the map does not hold, including a script, an HTML fragment and the names on `Object.prototype` (`constructor`, `__proto__`, `toString`, `hasOwnProperty`), shows one fallback line, "Single sign-on did not finish. Please try again, or ask an administrator." The map is a `Map`, so no prototype name can find a value, and the query string is never rendered. (src: frontend/src/pages/LoginPage.tsx#SSO_ERRORS) (src: frontend/src/pages/LoginPage.tsx#ssoErrorMessage) (test: frontend/src/pages/login-sso.test.tsx#"an unknown code shows the generic message") (test: frontend/src/pages/login-sso.test.tsx#"a script-looking code renders nothing from the query string")
35. `?sso_step=` is read through the map `SSO_STEPS`; an unknown value is ignored and the ordinary form shows. The set is `passkey`, `passkey_enroll`, `verify_then_passkey_enroll`, `enrol_now`, `enrol_now_passkey` and `saml_relink`. A step needs a live pending session; with none (a bookmark, an expired window) it carries a way back to the ordinary form. (src: frontend/src/pages/LoginPage.tsx#SSO_STEPS) (test: frontend/src/pages/login-saml-relink.test.tsx#"an unknown sso_step is still ignored") (test: frontend/src/pages/login-passkey-required.test.tsx#"shows the passkey sign-in for ?sso_step=passkey")
36. Two codes leave the session the person already holds untouched, so the page also offers the way back to what they were doing: `reauth_not_proved` and `reauth_wrong_account`. The link goes to the remembered return address when it is a path on this site, else the dashboard. No other refusal offers it. (src: frontend/src/pages/LoginPage.tsx#REAUTH_ERRORS) (test: frontend/src/pages/login-reauth-origin.test.tsx#"links to the dashboard when nothing was remembered") (test: frontend/src/pages/login-reauth-origin.test.tsx#"no other refusal offers the link")
37. `passkey_suspect` is written by the SPA, not the server: when the API answers `401 passkey_suspect` (a passkey's counter went backwards, which ends every session and disconnects the person's connected apps) the client sends the browser to `/login?error=passkey_suspect`, but only when the current page is not already under `/login`. (src: frontend/src/api/client.ts#api) (test: frontend/src/pages/login-reauth-origin.test.tsx#"says why every session ended, in fixed words")

## The table of refusal codes

Every code `loginRefused` can write, and `passkey_suspect`. The text is what the page shows (`SSO_ERRORS`); `-` means the code has no text of its own and shows the fallback.

| Code | Written by | Meaning | Text shown (start) |
|---|---|---|---|
| `account_disabled` | both (upsert) | The account is disabled. | "This account is disabled. Ask an administrator if you need access." |
| `account_link_refused` | both (upsert) | The address belongs to an account that may not be linked (rule 23). | "Your single sign-on identity could not be linked to the existing account with that email address. Ask an administrator." |
| `email_taken` | both (upsert) | The address is held by an account not created by this provider, a service account or a removed account. | "An account with the email address your identity provider sent already exists here and was not created by single sign-on, or is held by a removed account. Ask an administrator." |
| `domain_not_allowed` | both (upsert); OIDC also before the upsert | The domain is not on the allowed list. | "Accounts from your email domain cannot sign in here." |
| `invalid_email` | both (upsert) | The address does not parse. | "Your identity provider sent an email address this help desk cannot use. Ask an administrator." |
| `email_not_verified` | OIDC (upsert) | No usable address (OIDC: not verified). | "Your identity provider did not send a verified email address, so you could not be signed in." |
| `invalid_assertion` | SAML | The assertion has no subject. | "Your identity provider did not send the details this help desk needs. Ask an administrator to check the single sign-on setup." |
| `invalid_id_token` | OIDC | The token is malformed, fails verification, carries the wrong nonce or issuer, has no subject, or holds an unstorable claim. | "The response from your identity provider could not be checked. Please try again." |
| `missing_id_token` | OIDC | The token response had no ID token. | same as `invalid_id_token` |
| `missing_code` | OIDC | The callback carried no code. | same as `invalid_id_token` |
| `idp_error` | OIDC | The provider answered with an error (`access_denied` and the like). | "Your identity provider did not allow the sign-in." |
| `code_rejected` | OIDC | The token endpoint refused the code (`invalid_grant`). | "Your identity provider did not accept this sign-in. Please start again." |
| `invalid_session` | OIDC | The browser has no sign-in in progress. | "Your sign-in expired or was started in another window. Please try again." |
| `invalid_state` | OIDC | The state parameter is missing or is not this sign-in's. | same as `invalid_session` |
| `saml_required` | OIDC | "Require SAML for staff and users" is on and the account may not sign in without SAML. | "Staff and users must sign in with SAML here. Sign in with SAML if it is offered, or ask an administrator." |
| `saml_refused` | SAML ACS | Any refusal of the response. | "The answer from your identity provider could not be accepted, so you were not signed in. Try again, and if it happens again, ask an administrator to check the single sign-on setup." |
| `saml_nameid_format` | SAML ACS | The provider cannot issue a persistent NameID (`InvalidNameIDPolicy`). | "Your identity provider cannot issue the persistent identifier this help desk asks for. Ask an administrator to check the single sign-on setup." |
| `sso_session_used` | SAML complete | The hand-over cookie was already spent. | "That sign-in has already been used. Please sign in again." |
| `saml_logout_unsupported` | SAML SLO landing | Single logout is not supported. | "Signing out at your identity provider does not sign you out of this help desk. If you are still signed in here, use Sign out in the help desk." |
| `reauth_not_proved` | both | A re-authentication the provider did not confirm as fresh. | "Your identity provider did not confirm a fresh sign-in." |
| `reauth_wrong_account` | both | A re-authentication as another account. | "That is a different account from the one you are signed in with." |
| `internal_error` | both | A fault of the server's. | "Something went wrong while signing you in. Please try again." |
| `passkey_suspect` | the SPA | A passkey counter went backwards. | "A passkey's signature counter did not advance, which can mean it has been copied. You have been signed out everywhere, and your connected apps were disconnected. Sign in another way, or ask an administrator to remove the key." |

(src: frontend/src/pages/LoginPage.tsx#SSO_ERRORS) (test: frontend/src/pages/login-sso.test.tsx#"shows the message for code %s") (test: frontend/src/pages/login-sso-oidc-codes.test.tsx#"code_rejected has a message of its own")

The map holds 23 entries, counted at the pinned commit: the 22 codes above from `account_disabled` to `internal_error`, and `passkey_suspect`. `missing_id_token` is covered by no backend test that names it. (src: frontend/src/pages/LoginPage.tsx#SSO_ERRORS)

## Edge cases

1. `?error=constructor`, `?error=__proto__`, `?error=toString` and `?error=hasOwnProperty` each show the fallback line, not a function or an empty string. (test: frontend/src/pages/login-sso.test.tsx#"codes that are names on Object.prototype show the generic message: %s")
2. A `?error=` with a script in it renders nothing from the query: no image is created and no handler runs. (test: frontend/src/pages/login-sso.test.tsx#"a script-looking code renders nothing from the query string")
3. No `error` parameter: no alert. (test: frontend/src/pages/login-sso.test.tsx#"no error parameter, no alert")
4. Starting a password sign-in clears the message the code showed. (test: frontend/src/pages/login-sso.test.tsx#"starting a password sign-in clears the message")
5. A state that is missing from the callback is `invalid_state`, the same as a mismatched one. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_MissingStateParamIsReportedAsInvalidState)
6. A callback that carries a state that was already used is refused, because the first callback cleared the state. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_StateIsNotReplayable)
7. A SAML POST with `SAMLart` is `saml_refused`, with the artifact check before anything else, and the identity provider's artifact endpoint is never called. (test: backend/internal/server/handler_saml_artifact_test.go#TestSAMLACS_RefusesAnArtifactBeforeTheLibraryCanResolveIt)
8. An administrator who is not linked under "Require SAML" is `account_link_refused` and keeps their password. (test: backend/internal/server/handler_saml_link_local_test.go#TestSAMLSignIn_RequireSAML_AdministratorIsNotLinkedAndKeepsPassword)
9. A parked relink that has expired answers `409 saml_relink_not_pending` and changes nothing. (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLRelink_Expired)

## Flows

```mermaid
flowchart TD
    A[browser returns from the provider] --> B{which endpoint}
    B -- OIDC callback --> C[session, state, iss, idp error, code, token, id token, reauth, domain, saml_required, upsert]
    B -- SAML ACS --> D[saml_refused or saml_nameid_format]
    B -- SAML complete --> E[cookie spent? reauth, upsert, relink prompt]
    C --> F{refused?}
    E --> F
    F -- refusal --> G[303 /login?error=code]
    F -- fault --> H[303 /login?error=internal_error]
    F -- relink --> I[303 /login?sso_step=saml_relink]
    F -- passkey owed --> J[303 /login?sso_step=passkey or passkey_enroll or verify_then_passkey_enroll]
    F -- ok --> K[303 /]
```

Caption: where each code comes from. The OIDC callback and SAML complete share the upsert table (`ssoRefusalCode`); the ACS has its own two constant codes. (src: backend/internal/server/sso_signin.go#ssoRefusalCode) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/auth/oidc/callback` | oidcCallback | Public; the state binds it to the session. (src: docs/api/openapi.yaml#oidcCallback) |
| POST | `/api/v1/auth/saml/acs` | samlAcs | Public; the identity provider's browser post. (src: docs/api/openapi.yaml#samlAcs) |
| GET | `/api/v1/auth/saml/complete` | samlComplete | The SAML hand-over cookie. (src: docs/api/openapi.yaml#samlComplete) |
| POST | `/api/v1/auth/saml/slo` | samlSlo | Public; ends no session. (src: docs/api/openapi.yaml#samlSlo) |
| POST | `/api/v1/auth/saml/relink` | samlRelink | A signed-in session that proved itself locally. (src: docs/api/openapi.yaml#samlRelink) |

These routes answer with redirects, except the relink confirmation, which answers the JSON envelope. Their route-policy rows are in [[route-map]].

### MCP tools

Not applicable.

### UI

The login page `frontend/src/pages/LoginPage.tsx` holds `SSO_ERRORS`, `RELINK_ERRORS`, `SSO_STEPS` and `REAUTH_ERRORS`; the enrolment helpers are `frontend/src/lib/enrolNow.ts`. See [[fe-pages]].

## Configuration

None of its own. The settings that change which code appears: `saml_enabled` ("Require SAML for staff and users", gives `saml_required` on OIDC), the allowed email domains (`domain_not_allowed`), `passkey_required_roles` (the step codes) and `mfa_enforced_roles`. See [[settings-keys]].

## Events and audit

A refusal writes a log line, not an audit entry. A SAML relink prompt writes `saml_relink_prompted`, and a confirmed relink writes `saml_relinked`; the rest of the audit trail of single sign-on is in [[saml]] and [[oidc]]. (src: backend/internal/server/handler_saml_relink.go#Server.promptSAMLRelink)

## Security notes

- The code is a key into a fixed list and never text: the query string is attacker-controlled, so the login page never renders it, and a code it does not know shows one fallback sentence. (src: frontend/src/pages/LoginPage.tsx#ssoErrorMessage)
- A refusal says which rule applied, not why for this person: nothing from the identity provider's answer, the token or the assertion reaches the address, and the logs cap what a provider sent at 200 bytes. (src: backend/internal/server/sso_signin.go#capLogText)
- Some codes do tell a person something about the instance (for example `account_link_refused` says an account with that address exists). The codes are reached only after the identity provider has vouched for the person's address, so the person is who the provider says owns it.
- A step code does not grant anything. The session is pending until the step is done; the server enforces the step whatever the address says. (src: backend/internal/server/handler_auth.go#Server.signInSSO)

## Tests that pin it

- `backend/internal/server/sso_signin_test.go`: `TestSSORefusalCode` (the whole table, for both providers), `TestSSORefusalCode_AnErrorThatWrapsTwoSentinels`, `TestReauthRefusal`.
- `backend/internal/server/handler_oidc_test.go` and `sso_oidc_decisions_test.go`: the OIDC callback codes and the log lines.
- `backend/internal/server/sso_parity_test.go` (`TestSSOParity_SignIn`): one scenario table run through SAML and OIDC with the code each must answer.
- `backend/internal/domain/auth/saml_nameid_test.go`, `backend/internal/server/handler_saml_artifact_test.go`, `handler_saml_cookie_test.go`, `handler_saml_slo_test.go`: the SAML endpoints' codes.
- `backend/internal/server/handler_saml_relink_test.go`: the relink prompt, the confirmation and its refusals.
- `frontend/src/pages/login-sso.test.tsx`, `login-sso-oidc-codes.test.tsx`, `login-reauth-origin.test.tsx`, `login-saml-relink.test.tsx`, `login-passkey-required.test.tsx`: the text for each code, the fallback, the step map, the relink screen.

## Rebuild checklist

- [ ] C1 tables: n/a
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: n/a
- [ ] C4 settings keys named
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit named
- [ ] C7 UI named by path
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: none
- [ ] C10 open questions flagged
- [ ] C11 facts stated here: the table of codes, the order in each callback, the step codes and who writes each
- [ ] Feature-specific: every refusal is a `303` to a constant code; the account refusals go through one table for both providers; the page shows text only from its own map and a fallback otherwise; step codes only choose a screen

## Open questions

> [!question] The DESIGN.md sections for SAML and OIDC name some of these codes (`saml_refused`, `saml_nameid_format`, `email_taken`, `account_link_refused`) and describe the redirect; they do not list the OIDC-only codes (`invalid_session`, `invalid_state`, `idp_error`, `missing_code`, `missing_id_token`, `code_rejected`, `saml_required`) in one place. This note derives them from the code. No test names `missing_id_token`.

> [!question] A refusal of the SAML ACS is one of two codes whatever the cause, so an `idp`-side status such as `AuthnFailed` reads as `saml_refused` to the person. DESIGN.md says the same; whether a third code for a user cancelling at the provider is wanted is not decided here. (src: backend/internal/domain/auth/saml.go#onACSError)
