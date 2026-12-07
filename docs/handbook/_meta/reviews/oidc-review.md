---
title: OIDC single sign-on review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# OIDC single sign-on review

Accuracy review of [[oidc]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication and identity): all 35 numbered rules (1 to 34 and 18a) and all 15 edge cases were traced to the code. No Go test was run this round; test bodies were read where a claim rests on one. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 57 claims checked (35 rules, 15 edge cases, 4 route rows, 3 open questions): 50 true, 0 wrong, 7 imprecise, 0 unverifiable. One open question is not real.

No behaviour rule is wrong. Two imprecisions are material and must be fixed before the note is marked reviewed: rule 25 (when `email_taken` happens) and rule 22 (which refusal an inactive account gets). The imprecise rate is 12%, above the 10% bar that fails an ordinary note, so a recheck after the fixes is recommended.

The writer's riskiest claims: rules 19 and 20 (position of the Require-SAML check and the session rewrite) are true, with one wording point on rule 20; rule 16 (`email_verified` gates known subjects too) is true.

## Claims table

Paths are under `backend/internal/` unless shown in full.

### Rules

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `server/server.go#Server.buildOIDCProvider`: disabled returns `(false, nil, commit true)`; `InitOIDC` commits the nil provider | none |
| 2 | TRUE | `buildOIDCProvider` and `server/handler_admin_sso.go#Server.handleSaveOIDCConfig` both fill `BaseURL + "/api/v1/auth/oidc/callback"` | none (gap: the PUT body has no `redirect_url` field) |
| 3 | IMPRECISE | The 15 seconds is the timeout of the HTTP client placed in the context (`oidc.ClientContext(ctx, &http.Client{Timeout: oidcFetchTimeout})`), so it bounds each request of discovery, not the context | "with an HTTP client whose timeout is 15 seconds" |
| 4 | TRUE | scopes `openid`, `profile`, `email` in `domain/auth/oidc.go#NewOIDCProvider`; no `access_type` option | none |
| 5 | TRUE | `server/handler_oidc.go#Server.handleOIDCLogin`: state and nonce are UUIDs, the verifier is `oauth2.GenerateVerifier()`, redirect `302` | none |
| 6 | TRUE | both the login and the callback answer `503 oidc_not_configured` | none |
| 7 | TRUE | `AuthorizationURLForReauth` adds `prompt=login` and `max_age=0`; `sd.ReauthRequested = reauth` is set either way | none |
| 8 | TRUE | no `SessionData` in the session is `invalid_session`; an empty stored state or a different one is `invalid_state`; `fail` clears the three values and the reauth flag | none (gap: a session-store error is `500`) |
| 9 | TRUE | the `error` branch logs and calls `fail("idp_error")`; no `code` is `missing_code` | none |
| 10 | TRUE | `failInternal` on the exchange error; `missing_id_token` | none |
| 11 | TRUE | `oidcFetchTimeout = 15s`, used by `exchangeTimeout` | none |
| 12 | TRUE | `OIDCProvider.VerifyIDToken`: verifier, then `nonce == ""` or a constant-time mismatch returns `ErrNonceMismatch` | none |
| 13 | TRUE | `OIDCClaims`, `authTime.UnmarshalJSON`, `amrList.UnmarshalJSON` | none |
| 14 | TRUE | `sd.ReauthRequested && !auth.SSOFresh(...)` before any lookup | none |
| 15 | IMPRECISE | The same-account check runs only when the browser's session holds a user (`sd.UserID != uuid.Nil`). A reauthentication started with no signed-in session is an ordinary sign-in once the freshness check passes | Add the condition |
| 16 | TRUE | `if !claims.EmailVerified { email = "" }` before the domain check, the name fallback and the upsert; `UpsertOIDCUser` returns `ErrEmailRequired` for an unknown subject with no address | none |
| 17 | TRUE | the domain check runs for every sign-in whose address survived rule 16, before the subject is looked up | none |
| 18 | TRUE | `firstNonEmpty(name, preferred_username, given + " " + family, email)` | none |
| 18a | TRUE | the blank-subject check sits after the domain check and before the Require-SAML check | none |
| 19 | TRUE | position confirmed: after the reauth checks, the `email_verified` drop, the domain check and the blank-subject check; before `UpsertOIDCUser`. Role defaults to `user` for an unknown subject. Repeated after the upsert on `u.Role`. `samlRequiredRefused` logs `hex(sum[:6])` | none |
| 20 | IMPRECISE | `fail` writes back the session the callback loaded, with the state cleared and a new session id (`writeSession` rotates it). That session is the pre-login one for an anonymous browser, but for a browser that was signed in when it started the login it is the existing signed-in session, which is kept. "No signed-in session is created" is true. "No account is written" is true for the first check; the second check (after the upsert) runs after the account write | "rewrites the session the browser came with"; note the second check |
| 21 | TRUE | `UpsertOIDCUser`, known-subject branch; `SyncFederated` writes address and name only | none |
| 22 | IMPRECISE | The five conditions are right and `AdoptUserByOIDCSubject` asks them again (`deleted_at IS NULL`, `disabled = FALSE`, `role <> 'admin'`, `NOT service_account`, `saml_subject = ''`, `oidc_subject IN ('', $subject)`). But "a refusal is `account_link_refused`" is not true for an inactive account: `canAdoptByEmail` returns `ErrUserDisabled`, which the callback maps to `account_disabled` | Name both refusal codes |
| 23 | TRUE | the lookup uses `ValidateEmail(email)`'s result | none |
| 24 | TRUE | `s.Create` with `Role: RoleUser` and the subject | none |
| 25 | IMPRECISE (material) | As written the rule contradicts rule 22: an unknown subject whose address a live account holds is adopted or refused as a link, never `email_taken`. `email_taken` happens in two places: a **known** subject whose refreshed address collides with another account (`SyncFederated`; this is what `TestOIDCCallback_EmailTakenRedirects` sets up), and a create that collides on the unique index, which is how a deleted account's address answers because `s.Create` does not release deleted addresses | State the two cases |
| 26 | TRUE | `signInSSO` builds `SessionData` from nothing; `AssertedMFA` matches the exact string `mfa` | none |
| 27 | TRUE | `signInSSO`, `OIDCClaims.AssertedPasskey` | none |
| 28 | IMPRECISE | True for a completed sign-in. A session left pending for a passkey step gets `ProvedAt = now` whatever `auth_time` said (`signInSSO`) | Add the pending case |
| 29 | TRUE | `http.StatusSeeOther` on both paths; `loginRefused` escapes the code | none |
| 30 | TRUE | `handleGetOIDCConfig` returns the seven fields, `client_secret` always empty | none |
| 31 | TRUE | `errIncompleteOIDCConfig` wraps `user.ErrValidation`, which `handleError` answers `400 bad_request`; order is refuse, build, guard, store, commit | none (gaps 2 and 3 below) |
| 32 | TRUE | `server/handler_admin_settings.go#Server.ssoSettingsWarning`, then `reloadSSOAfterSettings` after the write loop | none |
| 33 | TRUE | `server/routes.go`: `DenyMachineCredentials`, `RequireRecentAuth` on the PUT | none |
| 34 | TRUE | `oidcReloadMu` held across read, build and commit in `InitOIDC` and in the PUT | none |

### Edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1 to 12 | TRUE | rules 8, 12, 16, 19 to 22; tests named exist; bodies not read except where noted |
| 13 | IMPRECISE | The behaviour is true. The callout "No test pins this" is false: `server/handler_passkey_required_sso_test.go#TestOIDCCallback_PasskeyRequired` has the case "mfa alone is not a passkey" (`amr` of `pwd`, `mfa`), which expects `/login?sso_step=passkey_enroll` and a pending session |
| 14, 15 | TRUE | rule 13 |

### Interfaces and open questions

| Item | Verdict | Evidence |
|---|---|---|
| Four route rows | TRUE | `routes.go`, `capability/routes.go#RouteCaps`, operation ids in `docs/api/openapi.yaml` |
| Refusal code list | TRUE | all sixteen codes appear in the callback. `invalid_session` and `invalid_state` are sent by `loginRefused` directly and clear nothing; only the later ones go through `fail` |
| "Each is a step-up key" | TRUE | `domain/admin/settings.go`: the five `oidc_*` keys are `stepUp` (the secret is `secret(WriterStepUp)`) |
| Open question 1 | NOT REAL | see edge case 13: the `mfa`-only case is pinned |
| Open questions 2 and 3 | real | AR-21 is in [[accepted-risks]]; `fail` rewrites the session |

## Gap list

1. The PUT body is `enabled`, `issuer_url`, `client_id`, `client_secret`. There is no `redirect_url` field: the redirect URL can be changed only through `PATCH /admin/settings`.
2. The PUT's success answer is `200` with `{"ok": true}` and, when the guard warned, a `warning`. It is not `204` (the SAML PUT is). The note does not give the shape.
3. The OIDC build-failure warning includes the error text ("could not be reached: " plus the error). The SAML one does not. The PATCH path's warning does not either.
4. Rule 31's "a failed build ... answers `200` with a warning" holds only when the guard does not refuse; a failed build is unreachable, so with every administrator on OIDC the answer is `400` (the note's own cited test).
5. A known subject whose provider sends an unverified or blank address keeps its stored address and skips the domain check (follows from rules 16 and 17, worth one sentence).
6. The `amr` passkey values are documented for Entra ID only (`ssofactor.go`).
7. `PATCH /admin/settings` with only `oidc_redirect_url` reloads the provider but does not run the stranding guard.

## Diagram check

The sequence diagram matches `handleOIDCLogin` and `handleOIDCCallback` in order. The step "email_verified, allowed domains, Require SAML" omits the blank-subject check between the last two; minor.

## Required fixes

1. Rule 25: old text "An address that another account holds is refused as `email_taken`." New text: "`email_taken` is the answer in two cases: a known subject whose new address belongs to another account, and a new account whose address collides at the insert (for example a deleted account still holds it). An unknown subject whose address a live account holds goes to rule 22."
2. Rule 22: old text "A refusal is `account_link_refused`." New text: "An inactive account is refused as `account_disabled`; every other refusal, and an account that changed during the link, is `account_link_refused`."
3. Edge case 13: remove the callout and cite `TestOIDCCallback_PasskeyRequired`. Remove or rewrite open question 1.
4. Rules 3, 15, 20, 28: apply the fixes in the table.
5. Add gaps 1 and 2 to the Interfaces section.

## What I could not check

No test was run. The go-oidc verifier's checks (signature, issuer, audience, expiry) were taken from the library's documented behaviour, not re-read in the module cache.
