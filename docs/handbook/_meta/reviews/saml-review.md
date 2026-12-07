---
title: SAML single sign-on review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# SAML single sign-on review

Accuracy review of [[saml]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication and identity): all 42 numbered rules and all 21 edge cases were traced to the code, and the library claims were read in the module cache (`github.com/crewjam/saml@v0.5.1`). No Go test was run this round (the shared database was in use); test bodies were read where a claim rests on one. The note was not edited.

## Summary verdict

**FAIL.** 76 claims checked (42 rules, 21 edge cases, 6 route rows, 3 audit rows, 4 open questions): 61 true, 3 wrong, 12 imprecise, 0 unverifiable.

The three wrong claims:

1. Rule 19 says a tombstone re-creation is not checked against `allowed_email_domains`. It is checked, and the test the rule itself cites proves it.
2. Edge case 7 says an assertion with no `AuthnInstant` makes a re-authentication pass. The `reauth=1` path refuses it.
3. Open question 1 repeats the same false premise.

The writer's four riskiest claims: rule 8 (library refusals are `403` text `Forbidden`) is true; rules 17 and 18 (matching and relink with no role check) are true in outcome but rule 17 gives an order the code does not run; rule 23 is true for a sign-in; rule 36 is incomplete on the `200`-with-warning cases.

## Claims table

Paths are under `backend/internal/` unless shown in full. "lib" is `github.com/crewjam/saml@v0.5.1`.

### Rules

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `server/handler_admin_sso_guard.go#samlFieldsLookConfigured`: URL or XML, and cert, and key; `server/server.go#Server.buildSAMLMiddlewareWith` takes no enabled flag | none |
| 2 | TRUE | `domain/auth/saml.go#NewSAMLMiddleware` parses `BaseURL + "/api/v1/auth/"`; lib `service_provider.go` uses `firstSet(sp.EntityID, sp.MetadataURL.String())` | none |
| 3 | TRUE | `mw.ServiceProvider.AuthnNameIDFormat = saml.PersistentNameIDFormat` | none |
| 4 | TRUE | `samlsp.Options` is built with `URL`, `Key`, `Certificate`, `IDPMetadata` only | none |
| 5 | TRUE | `AllowIDPInitiated` is never set; lib `samlsp/middleware.go#ServeACS` adds the empty request id only when it is true | none |
| 6 | TRUE | `server/handler_auth.go#Server.handleSAMLLogin` calls `HandleStartAuthFlow` directly on a clone whose URL is `/api/v1/auth/saml/complete` | none |
| 7 | IMPRECISE | The route is `GET /api/v1/auth/saml/login?reauth=1`. The note writes "`GET /login?reauth=1` on the login route", and `/login` is the SPA page. The copy and `ForceAuthn` are true | Write the full path |
| 8 | TRUE | lib `samlsp/error.go#DefaultOnError`: `http.Error(w, "Forbidden", 403)`; every failure in `ServeACS` and `CreateSessionFromAssertion` goes through `m.OnError`; `domain/auth/saml.go#onACSError` redirects only the nested `InvalidNameIDPolicy` status with `303`. The header is `text/plain; charset=utf-8` and the body ends with a newline | none (optional: give the exact header) |
| 9 | TRUE | lib `service_provider.go`: `MaxIssueDelay = 90s`, `MaxClockSkew = 180s` | none |
| 10 | TRUE | `server/saml_assertion_spender.go#samlAssertionSpender.HandleAssertion`: key `"saml-assertion\x00" + issuer + "\x00" + ID`; empty ID, a ledger error and a second use all return the same error; `database/sessionstore/sessionstore.go#Store.SpendSAMLHandover` hashes with SHA-256 | none |
| 11 | TRUE | lib `CreateSessionFromAssertion` ends with `http.Redirect(..., http.StatusFound)`; `HandoverCodec.New` sets a 16-byte random `jti` | none |
| 12 | TRUE | `SAMLHandoverMaxAge = 5 * time.Minute`, set on the codec and on the session provider | none |
| 13 | TRUE | `session.SameSite = http.SameSiteLaxMode`; the tracker gets `SameSiteNoneMode` only when the scheme is https | none |
| 14 | IMPRECISE | The handler body runs inside `mw.RequireAccount`, which decodes and verifies the JWT first. With no cookie, or one that does not verify or has expired, lib `CookieSessionProvider.GetSession` returns `ErrNoSession` and `RequireAccount` calls `HandleStartAuthFlow`: the browser is sent to the IdP again. Only a valid cookie reaches "clear, read, spend". The rest of the rule is true | Add the first step and what an absent or expired cookie gets |
| 15 | TRUE | `handleError(w, err)` on the spend error, before `handleSAMLSession` | none |
| 16 | TRUE | `server/saml_identity.go#samlIdentity`, in the order given | none (gap: the given-name and surname attribute names, see gaps) |
| 17 | IMPRECISE | Outcomes are right; the order is not the code's. `domain/user/service.go#Service.upsertSAMLOnce` runs: by subject; then the holder of the address (`GetUserByEmailAnyState`): a holder with no SAML subject, or a service account, is `email_taken` **first**; a live SAML-created holder is relinked (a disabled one is `account_disabled`); a deleted SAML-created holder falls through; then create (validate the address, then the domain list, then insert). The note puts `email_taken` last, after the create | Reorder (e) before (b), and say the create path validates the address before the domain |
| 18 | TRUE | `queries/users.sql` `RelinkSAMLSubject`: `saml_subject <> ''`, `deleted_at IS NULL`, `disabled = FALSE`, `NOT service_account`; no role condition; it writes the subject and the display name only | none |
| 19 | **WRONG** | "A tombstone re-creation [is] not checked against it" is false. A deleted SAML-created holder falls through to the create path, where `IsEmailDomainAllowed(u.Email, allowedDomains)` runs before `CreateReleasingDeleted`. `database/userstore/saml_signin_test.go#TestSAMLSignIn_DeletedSAMLAccountRespectsTheDomainAllowlist`, which the rule cites, requires `ErrDomainNotAllowed` and an unchanged old row | "A known subject (step a) and a relink (step b) are not checked against it. A tombstone re-creation is a creation and is checked." |
| 20 | IMPRECISE | An address that does not validate is refused only on the create path. For a known subject, `upsertSAMLOnce` keeps the stored address and signs the person in. "A blank one" cannot reach the upsert with a non-blank subject, because `samlIdentity` falls back to the NameID | Say "on the create path"; add the known-subject behaviour; drop "blank" or explain it |
| 21 | TRUE | the `default` arm of the switch in `Server.handleSAMLSession` | none |
| 22 | IMPRECISE | The attribute is `http://schemas.microsoft.com/claims/authnmethodsreferences` (or the friendly name `authnmethodsreferences`), and the value that counts is the full URI `http://schemas.microsoft.com/claims/multipleauthn` (`domain/auth/ssofactor.go`). A rebuilder who matches the bare word `multipleauthn` never sets the flag | Give both full strings |
| 23 | IMPRECISE | True for a completed sign-in: `setSAMLAuthnInstant` takes the oldest instant; `handleSAMLSession` replaces a zero time with now. Not stated: a session left pending for a passkey step gets `ProvedAt = now` whatever the assertion said (`Server.signInSSO`) | Add the pending-session case |
| 24 | TRUE | `domain/auth/session.go#SSOFresh`: present, at most `SSOFreshProofWindow` (5 minutes) old, at most `ProofClockSkew` (1 minute) ahead | none |
| 25 | IMPRECISE | The same-person check runs only when the browser holds a session with a user (`held.UserID != uuid.Nil`). With no session, a `reauth=1` return that passes the freshness check is an ordinary sign-in | Add the condition |
| 26 | TRUE | `Server.signInSSO` | none |
| 27 | TRUE | `domain/user/user.go#MaySignInWithoutSAML`; `handleLocalLogin` answers `403 saml_required` | none |
| 28 | TRUE | `metadataFetchTimeout = 15s`, `maxMetadataBytes = 4 << 20`; the https-only path sets its own redirect check with a limit of 10 | none |
| 29 | TRUE | `domain/auth/saml_metadata.go`: `MaxIdPMetadataXMLBytes = 256 << 10`, the `IDPSSODescriptor` check, `checkIdPSigningCerts` | none |
| 30 | TRUE | `samlSettings.metadataRefusal` | none |
| 31 | IMPRECISE | "Never over a stored pair" is contradicted by `regenerate_cert`, which replaces the stored pair (`SetSAMLSPPair` with `ifAbsent` false). Rule 33 says so; rule 31 does not | Add "except `regenerate_cert: true`" |
| 32 | IMPRECISE | `NotBefore = now - 1h`, `NotAfter = now + 10 years`. The certificate is valid from one hour before generation until ten years after generation, not for ten years counted from one hour before | Reword |
| 33 | TRUE | `Server.generateSPPair`, `database/adminstore/adminstore.go#Store.SetSAMLSPPair`: both settings and the audit entry in one transaction | none |
| 34 | TRUE | the first check in `Server.handleSaveSAMLConfig` | none |
| 35 | TRUE | `Server.handleGetSAMLConfig` returns exactly the nine fields listed | none |
| 36 | IMPRECISE | Four points. (a) The `regenerate_cert` refusal (rule 34) runs before the lock is taken. (b) The pair is **stored** when it is generated, before the build and the guard, so a save the guard then refuses leaves the pair stored. (c) "`200` with a `warning` when the build failed or the guard warned" omits a third cause: `samlRequiredButNotLoadedWarning` (`saml_enabled` is on and SAML is not loaded after the save), so clearing SAML while Require SAML is on answers `200` with a warning. (d) "An explicit empty string clears it" does not hold for `cert_pem` and `key_pem` when metadata remains: the merged pair is empty with metadata present, `generateSPPair` runs with `ifAbsent` true, writes nothing, and puts the stored pair back (read from the code; no test pins it) | Add the four points |
| 37 | TRUE | the `buildErr != nil` branch; the warning text is a constant | none |
| 38 | TRUE | `Server.reloadSSOAfterSettings` | none |
| 39 | IMPRECISE | There are four refusal reasons, not three: `http_url`, `entity_id_changed`, `new_certificate` and `metadata_invalid` (fetched metadata whose signing certificates do not parse, or with none). "A failed fetch records nothing" is true only for the other fetch failures. The first branch also runs when nothing is loaded (`live == nil`). The http case records nothing in memory; the warning is derived from the stored URL | Name the four codes and the `live == nil` case |
| 40 | TRUE | `domain/auth/saml_metadata.go#AddedSigningCerts`, compared on the DER bytes | none |
| 41 | TRUE | `samlCertWarnWindow = 30 days`; the expiry used is the **latest** `NotAfter` among the signing certificates | Say "latest" |
| 42 | TRUE | `server/origin_guard.go#originGuard.refuses`: `POST` and the exact path | none |

### Edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1 to 3 | TRUE | rules 5, 8 and 10 |
| 4 to 6 | TRUE | rule 11 and `Server.handleSAMLComplete` (the spend key is `header.payload`); test bodies not read |
| 7 | **WRONG** | First sentence true (`TestProvedAt_SAMLSignIn`, case "none is now", is an ordinary sign-in). Second sentence false: `handleSAMLSession` reads `authnAt` and, when the query is `reauth=1`, calls `SSOFresh(authnAt, now)` **before** the zero time is replaced with now; `SSOFresh` requires `!asserted.IsZero()`. The re-authentication is refused with `reauth_not_proved`. What is true: an **ordinary** SAML sign-in by such an assertion leaves a session with `ProvedAt = now`, and that session passes the fresh-proof check |
| 8 to 10 | TRUE | rule 17; `TestSAMLSignIn_DeletedLocalAccountStillBlocks` read |
| 11 to 13 | TRUE | rules 20, 6 and 24 |
| 14 | IMPRECISE (citation) | The behaviour is true, but `TestUpdateSettings_RefusesWhenItWouldOrphanTheInstance` sends `{"oidc_enabled": false}` to `PATCH /admin/settings` for an OIDC-only administrator. It is not a SAML save |
| 15 to 18 | TRUE | `generateSPPair` and `Server.RefreshSAML`; test bodies not read |
| 19, 20 | TRUE | rule 18; `TestSAMLSignIn_RelinkIgnoresTheDomainAllowlist` read |
| 21 | TRUE | `samlSignInAttempts = 3`. The `> [!question]` callout is written on the same line as the item; it should be a line of its own |

### Interfaces, audit and open questions

| Item | Verdict | Evidence |
|---|---|---|
| Six route rows | TRUE | `server/routes.go`, `domain/capability/routes.go#RouteCaps` (`AuthSignIn`, `AdminSettingsRead`, `AdminSSOWrite`), operation ids in `docs/api/openapi.yaml`; the PUT carries `DenyMachineCredentials` and `RequireRecentAuth` |
| Three audit rows | TRUE | `generateSPPair`; `upsertSAMLOnce` writes `saml_relinked` detached |
| Open question 1 | **WRONG** premise | see edge case 7. The question to ask is narrower: an ordinary SAML sign-in from an IdP that omits `AuthnInstant` yields a fresh `ProvedAt` without `ForceAuthn` |
| Open questions 2 and 4 | real | `canAdoptByEmail` refuses administrators; no warning reads `saml_cert_pem` |
| Open question 3 | real | it points at "rule 21"; the retry is edge case 21 |

## Gap list

A rebuilder would have to guess these.

1. `GET /complete` with no hand-over cookie, or an expired one, starts a new request at the IdP (rule 14).
2. The request-tracking cookie is named `saml_` plus the RelayState and lives 90 seconds (lib `DefaultRequestTracker`, `MaxAge: saml.MaxIssueDelay`).
3. The given name is the first of `givenName`, `firstName` and the claims `givenname` URI; the surname is the first of `sn`, `lastName` and the claims `surname` URI.
4. A known subject's address is refreshed only when the new one validates and differs by more than case; a blank or invalid one keeps the stored address.
5. How `cert_generated` is derived: O is `Go Help Desk`, basic constraints valid and not a CA, key usage exactly the two bits, and the self-signature verifies (`saml_spcert.go#madeByGenerateSPCertificate`).
6. The refresh warning codes and the shape of `saml_metadata_refresh` (`problem`, `new_certificates` with `sha256` and `expires_at`).
7. The assertion spender bounds its ledger write to 5 seconds.
8. `onACSError` can be reached by an unsigned error response: the library checks the status before the signature. The redirect target is a constant, so nothing is steerable, but the note's rule 8 does not say it.
9. The two settings writes of the PUT (`SetSAMLConfig`, then `SetSAMLMetadataXML`) are separate and not one transaction.
10. Frontmatter lists migration `"000073"`, which is the pending-registration token hash and not a SAML migration.

## Diagram check

The sequence diagram matches the code for the path it draws. Two omissions: the `RequireAccount` branch on `/complete` (gap 1), and the `303` to `/login?error=saml_nameid_format` at the ACS (rule 8).

## Required fixes

1. Rule 19: old text "A known subject (step a), a relink (step b) and a tombstone re-creation are not checked against it." New text: "A known subject (step a) and a relink (step b) are not checked against it. A tombstone re-creation creates an account and is checked."
2. Edge case 7: old text "This makes a re-authentication by such an assertion pass." New text: "A re-authentication (`reauth=1`) by such an assertion is refused as `reauth_not_proved`, because the freshness check runs on the absent time. An ordinary sign-in by such an assertion leaves a session whose `ProvedAt` is now."
3. Open question 1: rewrite to the narrower question above.
4. Rule 17: give the code's order.
5. Rules 7, 14, 20, 22, 23, 25, 31, 32, 36, 39: apply the fixes in the table.
6. Edge case 14: cite a SAML test or say the cited test is the OIDC twin.

## What I could not check

No test was run. Claims that rest on a test were checked by reading the handler and, for rules 19, 23 and edge cases 7, 10 and 20, the test body. Rule 36 point (d) is from reading `generateSPPair` and `SetSAMLSPPair`; no test covers a save that clears only the pair.
