---
title: OIDC single sign-on recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# OIDC single sign-on recheck review

Second-pass accuracy review of [[oidc]] at the pinned commit, after the first review ([[oidc-review]]) passed it with fixes at an imprecise rate above 10% and a fixer applied the findings. Reviewer: Fable. Zero-tolerance note (authentication and identity). Every first-round finding was traced to the code again. A new sample of 20 claims was drawn, weighted to the text the fixer added. No Go test was run (another agent uses the shared database); test bodies were read. The note was not edited.

## Summary verdict

**FAIL (first fail).** New sample: 20 claims checked, 17 true, 1 wrong, 2 imprecise, 0 unverifiable.

Every first-round finding is fixed, and the fixes are true in the code. The fixer introduced no wrong claim. The one wrong claim is a route row that the first review passed: `GET /api/v1/admin/oidc` is described as an administrator's session, and the code also accepts an administrator's machine credential, with a test that pins it. A zero-tolerance note passes with 0 wrong. This is the note's first fail, so it goes back to its writer for the fixes below and a new sample; it does not go to the Opus rewrite.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 3: what the 15 seconds bounds | IMPRECISE | "an HTTP client whose timeout is 15 seconds (`oidc.ClientContext`), so the bound applies to each request it makes" | FIXED, TRUE | as the first review traced in `domain/auth/oidc.go#NewOIDCProvider` |
| Rule 15: only when the session holds a user | IMPRECISE | Condition added | FIXED, TRUE | `server/handler_oidc.go#Server.handleOIDCCallback`: `sd.ReauthRequested && sd.UserID != uuid.Nil` |
| Rule 20: which session `fail` rewrites; the second check | IMPRECISE | Both added | FIXED, with one loose sentence | see new sample, item 5 |
| Rule 22: refusal code of an inactive account | IMPRECISE (material) | The order of `canAdoptByEmail` with both codes | FIXED, TRUE | `domain/user/service.go#canAdoptByEmail`: service account, then `!IsActive()` returning `ErrUserDisabled`, then administrator, SAML subject, other OIDC subject; the callback maps `ErrUserDisabled` to `account_disabled` |
| Rule 25: when `email_taken` happens | IMPRECISE (material) | The two cases | FIXED, TRUE | `database/userstore/userstore.go#Store.SyncFederated` maps `23505` to `ErrEmailTaken`; `Service.Create` maps a unique violation to `ErrEmailTaken` and calls `store.Create`, not `CreateReleasingDeleted` |
| Rule 28: pending session | IMPRECISE | Third sentence added | FIXED, TRUE | `server/handler_auth.go#Server.signInSSO`: `sd.ProvedAt = now` when a step is owed |
| Edge case 13: "No test pins this" | IMPRECISE | Cites the test and the case | FIXED, TRUE | `server/handler_passkey_required_sso_test.go#TestOIDCCallback_PasskeyRequired`, case "mfa alone is not a passkey": `amr` of `pwd`, `mfa`, `/login?sso_step=passkey_enroll`, pending |
| Open question 1 | NOT REAL | Removed | FIXED | two open questions remain, both real |
| Gaps 1, 2, 3, 5, 6, 7 | missing | Rules 2, 31, 31, 17, 27, 32 | FIXED, TRUE | see new sample |
| Diagram: blank-subject step | missing | "email_verified, allowed domains, blank subject, Require SAML" | FIXED, TRUE | order in `handleOIDCCallback` |

## New sample

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 2: the `PUT` body has no redirect URL field; the redirect URL changes only through `PATCH /admin/settings` | TRUE | `server/handler_admin_sso.go#Server.handleSaveOIDCConfig`: the body struct has `enabled`, `issuer_url`, `client_id`, `client_secret`; `redirectURL := existing.RedirectURL` | none |
| 2 | Rule 15: a subject bound to no account is `reauth_wrong_account`; so is a different account | TRUE | the `ErrNotFound` case and the `known.ID != sd.UserID` case | none |
| 3 | Rule 17: a known subject with an unverified or blank address skips the domain check and keeps its stored address | TRUE | `email = ""` when `!claims.EmailVerified`; the domain check is `email != "" && ...`; `UpsertOIDCUser` skips the address when it is empty | none |
| 4 | Rule 20: the first check writes no account; the second runs after the upsert | TRUE | the two `MaySignInWithoutSAML` calls on either side of `UpsertOIDCUser` | none |
| 5 | Rule 20: "No new session is created." | IMPRECISE | `fail` calls `writeSession`, which goes to `mintSession`: the row the cookie pointed at is deleted and the same content is saved under a newly minted id. No signed-in session is created for the refused identity; a new session row and id are | "No signed-in session is created for the refused sign-in. The rewrite gives the session a new id (`writeSession` rotates it)." |
| 6 | Rule 22: the address lookup hides deleted rows and service accounts, so for those the create path runs | TRUE | `queries/users.sql` line 29, `GetUserByEmail`: `deleted_at IS NULL AND NOT service_account`. The service-account arm of `canAdoptByEmail` is therefore not reachable through this lookup; the note keeps it because the code does | none |
| 7 | Rule 22: citation `queries/users.sql:844` | TRUE | line 844 is `-- name: AdoptUserByOIDCSubject :one`; its conditions are live, not disabled, not administrator, not a service account | none |
| 8 | Rule 22: an adoption the statement does not apply is `account_link_refused` | TRUE | `if !applied { return ... ErrAccountLinkRefused }` | none |
| 9 | Rule 25 (b): a deleted account still holds its address and the OIDC create path does not release it | TRUE | `Service.UpsertOIDCUser` ends in `s.Create`; only `CreateByAdmin` and `upsertSAMLOnce` call `CreateReleasingDeleted` | none |
| 10 | Rule 27: `fido` and `hwk` are documented for Entra ID only | TRUE | `domain/auth/ssofactor.go`, file comment and `oidcPasskeyAMR` | none |
| 11 | Rule 31: a failed build answers `200` with a warning that includes the build error; a save that succeeds answers `200` with `{"ok": true}` and not `204` | TRUE | `handleSaveOIDCConfig`: `fmt.Sprintf("OIDC config saved, but the identity provider could not be reached: %s", buildErr)`; `resp := map[string]any{"ok": true}` | none |
| 12 | Rule 31: a blank issuer, client ID or secret with `enabled: true` is `400 bad_request` before the build | TRUE | `oidcConfigComplete`; `errIncompleteOIDCConfig` wraps `user.ErrValidation`. "Blank secret" means blank after the stored one is kept | none |
| 13 | Rule 32: a `PATCH` naming only `oidc_redirect_url` reloads the provider and skips the guard | TRUE | `server/handler_admin_settings.go#Server.ssoSettingsWarning` lists four OIDC keys; `touchesOIDCProvider` lists five | none |
| 14 | Data: migration `000015` adds `users.oidc_subject` with default `''` | TRUE | `ADD COLUMN oidc_subject TEXT NOT NULL DEFAULT ''` | none |
| 15 | Data: `000016` seeds five `oidc_*` settings without `ON CONFLICT` | TRUE | a plain `INSERT INTO settings(key,value) VALUES` of five rows | none |
| 16 | Data: `000017` makes `users_oidc_subject_idx` unique over non-empty subjects | TRUE | `CREATE UNIQUE INDEX users_oidc_subject_idx ON users (oidc_subject) WHERE oidc_subject != ''` | none |
| 17 | Edge case 13 | TRUE | see the first table | none |
| 18 | Interfaces: `GET /api/v1/admin/oidc` may be called by "an administrator's session (`AdminSettingsRead`)" | **WRONG** | `server/routes.go#Server.adminRouter`: the `/oidc` group has `RequireResource(settings)`; the `GET` has no `DenyMachineCredentials`. `domain/capability/table.go`: `AdminSettingsRead` has the cell `y` for the administrator, not `sess`. `server/handler_me_machine_test.go`, sub-test "reading the configuration is still allowed": `GET /api/v1/admin/oidc` with an administrator's key is `200` ("Monitoring and backup tooling legitimately reads this, and the handler already blanks the secrets") | "an administrator's session (`AdminSettingsRead`)" to "an administrator: a session, or a machine credential that holds `settings:read` (`AdminSettingsRead`). The secret is always blank (rule 30)" |
| 19 | Interfaces: `PUT /api/v1/admin/oidc` is a session behind a fresh proof; a machine credential is refused | TRUE | `DenyMachineCredentials`, `RequireRecentAuth` | none |
| 20 | Security notes, Require SAML: "It runs before any write." | IMPRECISE | True of the first check. The second check runs after the upsert, which by then may have refreshed or created the account; rule 20 now says so, and this line contradicts it. The pre-login session is also written before either check | "The first check runs before any account write; the check is made again on the account that gets the session (rule 20)." |

## Gap list

1. Rule 31 does not say that a failed build is unreachable, so with every active administrator on OIDC the guard refuses the save (`400`) instead of the `200` with a warning. The cited test `TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive` is that case. The first review listed this as gap 4; it is still open.
2. Interfaces: "its `fail` helper sends the code and clears the spent state" is not true of the first two codes. `invalid_session` and `invalid_state` are sent by `loginRefused` directly and clear nothing.
3. Data, `users` row: "reads ... `password_hash`" has no source in the OIDC path that I could find. `UpsertOIDCUser` and `canAdoptByEmail` do not read it. Drop it or cite it.
4. The callback answers `500` through `handleError` when the session store fails on read and when `signInSSO` fails; the note lists only the redirect codes.

## Diagram check

The sequence diagram matches `handleOIDCLogin` and `handleOIDCCallback` in order, with the blank-subject step now present.

## Required fixes

1. Interfaces, `GET /api/v1/admin/oidc` row. Old: "an administrator's session (`AdminSettingsRead`)". New: "an administrator: a session, or a machine credential that holds `settings:read` (`AdminSettingsRead`). The secret is always blank (rule 30)".
2. Rule 20. Old: "No new session is created." New: "No signed-in session is created for the refused sign-in. The rewrite gives the session a new id (`writeSession` rotates it)."
3. Security notes, Require SAML. Old: "It runs before any write." New: "The first check runs before any account write; the check is made again on the account that gets the session (rule 20)."
4. Gaps 1 to 3.

## What I could not check

No test was run. The go-oidc verifier's own checks (signature, issuer, audience, expiry) were not re-read in the module cache, as in the first review.
