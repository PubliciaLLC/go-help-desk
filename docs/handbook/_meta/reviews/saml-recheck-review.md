---
title: SAML single sign-on recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# SAML single sign-on recheck review

Second-pass accuracy review of [[saml]] at the pinned commit, after the note failed the first review ([[saml-review]]) and a fixer applied its findings. Reviewer: Fable. Zero-tolerance note (authentication and identity). Every first-round finding was traced to the code again, not to the first review. A new sample of 26 claims was drawn, weighted to the text the fixer added. Library claims were read in the module cache (`github.com/crewjam/saml@v0.5.1`). No Go test was run (another agent uses the shared database); test bodies were read. The note was not edited.

## Summary verdict

**FAIL (second time).** New sample: 26 claims checked, 21 true, 2 wrong, 3 imprecise, 0 unverifiable.

All three first-round wrong claims are fixed and are now true in the code. Twelve of the thirteen first-round imprecise items are fixed and true. The fix for rule 39 added one sentence that is false, and a route row that the first review passed is false. A zero-tolerance note passes with 0 wrong, so the note fails. Under the review protocol a second fail sends the whole note to a full re-verification by Opus.

For the coordinator: both wrong claims are short. Fix 1 is one word. Fix 2 is one table cell. The rest of the note held up well under this pass.

The two wrong claims:

1. Rule 39, new text: "The last two are recorded in memory." Three of the four codes are recorded in memory. `entity_id_changed` is recorded too.
2. Interfaces, the `GET /api/v1/admin/saml` row: "an administrator's session". The route also accepts an administrator's machine credential that holds `settings:read`. The first review marked this row true; it is not.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full. "lib" is `github.com/crewjam/saml@v0.5.1`.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 19: tombstone re-creation not checked against the domain list | WRONG | "A re-creation over a deleted SAML-created account (step d) creates an account, so it is checked." | FIXED, TRUE | `domain/user/service.go#Service.upsertSAMLOnce`: a deleted SAML-created holder falls out of the inner switch to `newUser`, then `IsEmailDomainAllowed`, then `CreateReleasingDeleted`. The step letters (e, a, c, d) match rule 17 |
| Edge case 7: a re-authentication with no `AuthnInstant` passes | WRONG | "is refused as `reauth_not_proved`, because the freshness check runs on the absent time before it is replaced with now" | FIXED, TRUE | `server/handler_auth.go#Server.handleSAMLSession`: `auth.SSOFresh(authnAt, time.Now())` runs inside the `reauth=1` branch; `if authnAt.IsZero() { authnAt = time.Now() }` comes after the upsert. `domain/auth/session.go#SSOFresh` starts with `!asserted.IsZero()` |
| Open question 1: same false premise | WRONG | Narrowed to the ordinary sign-in | FIXED, real | as above |
| Rule 7: `/login?reauth=1` | IMPRECISE | Full path `GET /api/v1/auth/saml/login?reauth=1` | FIXED, TRUE | `Server.handleSAMLLogin`: `forced := *mw`, `ForceAuthn` set on the copy |
| Rule 14: no `RequireAccount` step | IMPRECISE | States the branch and what an absent or unverifiable cookie gets | FIXED, TRUE | lib `samlsp/middleware.go#RequireAccount`: `ErrNoSession` calls `HandleStartAuthFlow`; lib `samlsp/session_cookie.go#GetSession` returns `ErrNoSession` for no cookie and for a decode error |
| Rule 17: order | IMPRECISE | Steps (a) to (e) in the code's order | FIXED, TRUE | `upsertSAMLOnce`: subject; then, when the address validates, the holder in any state (`SAMLSubject == "" or ServiceAccount` is `ErrEmailTaken`; live is relink, disabled is `ErrUserDisabled`; deleted falls through); then `newUser`, the domain check, the insert |
| Rule 20: create path only | IMPRECISE | Says "on the create path", gives the known-subject behaviour, explains the blank address | FIXED, TRUE | `upsertSAMLOnce` known-subject branch: `ValidateEmail(email)` error keeps `u.Email`; `strings.EqualFold` keeps the stored spelling |
| Rule 22: attribute and value | IMPRECISE | Both full strings | FIXED, TRUE (but see "numbering" below) | `domain/auth/ssofactor.go`: `samlAuthnMethodsAttr`, `samlMultipleAuthn`, `samlAuthnMethodsKeys`, `samlPasskeyMethods` |
| Rule 23: pending session | IMPRECISE | Third sentence added | FIXED, TRUE | `Server.signInSSO`: `sd.ProvedAt = now` inside `if !owed.Passed()` |
| Rule 25: only when a session holds a user | IMPRECISE | Condition added | FIXED, TRUE | `held.UserID != uuid.Nil` |
| Rule 31: "never over a stored pair" | IMPRECISE | "except when `regenerate_cert` is true (rule 33)" | FIXED, TRUE | `Server.generateSPPair` passes `!regenerate` as `ifAbsent`; `database/adminstore/adminstore.go#Store.SetSAMLSPPair` |
| Rule 32: validity | IMPRECISE | `NotBefore` one hour before, `NotAfter` ten years after generation | FIXED, TRUE | `domain/auth/saml_spcert.go#GenerateSPCertificate`: `now.Add(-spCertSkew)`, `now.AddDate(spCertYears, 0, 0)` |
| Rule 36: four points | IMPRECISE | All four added | FIXED, TRUE | `Server.handleSaveSAMLConfig`: the `regenerate_cert` refusal precedes `samlReloadMu.Lock()`; `generateSPPair` stores before `buildSAMLMiddleware` and `refuseIfOrphaning`; `joinWarnings(..., s.samlRequiredButNotLoadedWarning(ctx))` on both answer paths; with both pair fields empty and metadata present `generateSPPair(..., false)` runs, `SetSAMLSPPair` yields (`errYield`), and `c` takes the stored pair |
| Rule 39: three codes | IMPRECISE | Four codes named, the `live == nil` case added | PARTLY FIXED, one new WRONG sentence | see new sample, item 17 |
| Edge case 14: citation | IMPRECISE | Says the cited test is the OIDC case and that no SAML test pins it | FIXED, TRUE | `server/handler_admin_sso_guard_test.go`: the SAML saves there are `...WarnsWithoutRefusing...`, `...WarnsEven...` and `...GoesLive...`; no SAML save is refused by the guard in a test |
| Open question 3: "rule 21" | wrong pointer | "edge case 21" | FIXED | `samlSignInAttempts = 3` |
| Gap 10: migration `"000073"` | wrong | Removed; frontmatter is `["000002", "000035"]` | FIXED | 000002 seeds three SAML settings; 000035 creates `spent_saml_handovers` |

## New sample

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 5: the tracking cookie is `saml_` plus the RelayState, `MaxAge` 90 seconds | TRUE | lib `samlsp/new.go#DefaultRequestTracker`: `NamePrefix: "saml_"`, `MaxAge: saml.MaxIssueDelay`; lib `request_tracker_cookie.go#TrackRequest`: the name is the prefix plus the index, and the index is the returned RelayState | none |
| 2 | Rule 8: the library checks the status before the signature, so an unsigned error response reaches `onACSError`; the target is a constant | TRUE | `domain/auth/saml.go#onACSError` and its comment; the redirect string is a literal | none |
| 3 | Rule 10: the ledger write runs on a detached context with a 5-second timeout | TRUE | `server/saml_assertion_spender.go`: `samlAssertionTimeout = 5 * time.Second`, `context.WithTimeout(context.Background(), ...)` | none |
| 4 | Rule 14: order on `/complete` (clear, read, spend `header.payload`, `303 sso_session_used`, then the user) | TRUE | `Server.handleSAMLComplete` | none |
| 5 | Rule 16: given name and surname attribute names | TRUE | `server/saml_identity.go#samlIdentity` and its constants | none |
| 6 | Rule 17 (e): the address is validated, then the domain list, then the insert; an address that does not validate skips the holder lookup | TRUE | `upsertSAMLOnce`: the holder lookup sits inside `if addr, addrErr := ValidateEmail(email); addrErr == nil` | none |
| 7 | Rule 18: "The relink step (b) does not check the account's role"; Security notes: "Relink (rule 17b)"; Open question 2: "Relink (rule 17b)" | IMPRECISE | After the reorder, step (b) of rule 17 is the `email_taken` refusal. Relink is step (c). Rule 19 uses (c) correctly. Three stale pointers | "(b)" to "(c)" in rule 18; "rule 17b" to "rule 17c" twice |
| 8 | Rule 18: the relink statement excludes disabled, deleted and service accounts and has no role condition | TRUE | `queries/users.sql` line 901, `RelinkSAMLSubject`: `saml_subject <> ''`, `deleted_at IS NULL`, `disabled = FALSE`, `NOT service_account` | none |
| 9 | Rule 20: known subject keeps the stored address when the new one does not validate; a blank display name keeps the stored one | TRUE | `upsertSAMLOnce`. The rule's only `src:` citation is `Server.handleSAMLSession`, which does not hold these two facts; rule 17 cites the right function | add `(src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce)` |
| 10 | Rule 22 is numbered `88.` in the source text | IMPRECISE | The list runs 21, 88, 23. Obsidian renumbers a list on display, but other notes refer to "rule 22" and the raw text and any plain-text reader show 88 | `88.` to `22.` |
| 11 | Rule 23: a pending passkey session gets `ProvedAt` = now | TRUE | `Server.signInSSO` | none |
| 12 | Rule 25: with no session user the check is skipped and the return signs in as an ordinary sign-in | TRUE | `handleSAMLSession` | none |
| 13 | Rule 35: how `cert_generated` is derived | TRUE | `domain/auth/saml_spcert.go#madeByGenerateSPCertificate`: one organisation equal to `spCertOrganization`, `BasicConstraintsValid && !IsCA`, key usage exactly the two bits, `CheckSignature` on itself | none |
| 14 | Rule 36: the pair is stored at once, so a save refused later leaves it stored | TRUE | `generateSPPair` comment and call order | none |
| 15 | Rule 36: the four settings are stored in two separate writes | TRUE | `SetSAMLConfig` then `SetSAMLMetadataXML`, each with its own error return | none |
| 16 | Rule 36: `200` with a warning in three cases | TRUE | the `buildErr` branch and the final `joinWarnings` | none |
| 17 | Rule 39: "The last two are recorded in memory." | **WRONG** | `server/server.go#Server.RefreshSAML` calls `s.setSAMLRefresh` for three codes: `samlRefreshInvalid`, `samlRefreshEntityChanged` and `samlRefreshNewCert`. Only `http_url` is not recorded. `handler_saml_refresh_rules_test.go#TestRefreshSAML_RefusesAChangedEntityID` requires `refreshProblem` to be `entity_id_changed`. A rebuilder who does not record it never shows that warning | "The last two are recorded in memory." to "The last three are recorded in memory (`setSAMLRefresh`); a later commit of a middleware clears the record." |
| 18 | Rule 39: an http URL is not fetched; the warning comes from the stored URL | TRUE | `RefreshSAML` returns before the build; `Server.samlMetadataRefreshWarning` reads `storedSAMLSettings`. The rule says this twice; the note should say it once, and add that the warning shows only while SAML is loaded (`if !live { return nil }`) | drop the repeat |
| 19 | Rule 40: the `new_certificate` warning lists `sha256` and `expires_at` | TRUE | `samlNewCert` JSON tags; `samlMetadataRefreshWarning` | none |
| 20 | Rule 41: the latest `NotAfter` is used | TRUE | `samlIdPCertStatus.ExpiresAt` comment; `samlIdPCertificateWarning` | none |
| 21 | Edge case 7 (both sentences) | TRUE | see the first table | none |
| 22 | Diagram: the `RequireAccount` branch and the `303 saml_nameid_format` branch | TRUE | as rules 14 and 8 | none |
| 23 | Interfaces: `GET /api/v1/admin/saml` may be called by "an administrator's session" | **WRONG** | `server/routes.go#Server.adminRouter`: the `/saml` group has `RequireResource(settings)`; the `GET` has no `DenyMachineCredentials` (comment: "Writes only: reading the configuration is ordinary automation"). `domain/capability/table.go`: `AdminSettingsRead` has the cell `y` for the administrator, not `sess`. The OIDC twin has a test: `handler_me_machine_test.go`, sub-test "reading the configuration is still allowed", `GET /api/v1/admin/oidc` with an administrator's key is `200`. So an administrator's API key or OAuth client that holds `settings:read` reads the SAML configuration (metadata URL or XML, SP certificate; never the key) | "an administrator's session (`AdminSettingsRead`: the administrator persona only); the route sits behind `RequireResource(settings)`" to "an administrator: a session, or a machine credential that holds `settings:read` (`AdminSettingsRead`: the administrator persona only; the route sits behind `RequireResource(settings)` and does not refuse machine credentials). The answer never holds the key (rule 35)" |
| 24 | Interfaces: `PUT /api/v1/admin/saml` is a session behind a fresh proof; a machine credential is refused | TRUE | `DenyMachineCredentials`, `RequireRecentAuth` on the `Put` | none |
| 25 | Interfaces, response codes: `saml_nameid_format` is listed among the redirects "on the complete route" | IMPRECISE | That code is sent by `onACSError` at the ACS, not by `/complete` (rule 8 says so). The same paragraph omits two JSON answers of the complete route: `401 saml_session_missing` and `500 saml_session_invalid` (`handleSAMLSession`, defensive) | say the code comes from the ACS; add the two answers |
| 26 | Data: `spent_saml_handovers` rows older than one day are purged on each spend | TRUE | `database/sessionstore/sessionstore.go#Store.SpendSAMLHandover` calls `DeleteStaleSAMLHandovers` first; `queries/sessions.sql` line 106, `interval '1 day'` | none |

## Gap list

1. Rule 36 does not give the status of a save the guard refuses. It sends the reader to [[idp-lockout-guard]]; one clause here would do.
2. Frontmatter `migrations` omits `"000001"`, which creates `users.saml_subject` and seeds `saml_enabled`.
3. Edge case 21 still carries its `> [!question]` callout on the same line as the item. A callout must start a line to render.
4. Rule 28 says the redirect limit is "the Go client's default of 10". On the https-only path the code sets its own `CheckRedirect` with the limit 10; the number is right, the source is not the default.
5. The first review's gaps 5 to 9 are now in the note (rules 35, 39, 40, 10, 8 and 36). Gap 2 is in rule 5, gap 3 in rule 16, gap 4 in rule 20.

## Diagram check

The sequence diagram matches the code, with both branches the first review asked for.

## Required fixes

1. Rule 39. Old: "The last two are recorded in memory." New: "The last three are recorded in memory (`setSAMLRefresh`); a later commit of a middleware clears the record."
2. Interfaces, `GET /api/v1/admin/saml` row. Old: "an administrator's session (`AdminSettingsRead`: the administrator persona only); the route sits behind `RequireResource(settings)`". New: "an administrator: a session, or a machine credential that holds `settings:read` (`AdminSettingsRead`: the administrator persona only; the route sits behind `RequireResource(settings)` and does not refuse machine credentials). The answer never holds the key (rule 35)".
3. Rule 18. Old: "The relink step (b)". New: "The relink step (c)". Security notes and open question 2. Old: "Relink (rule 17b)". New: "Relink (rule 17c)".
4. Rule 22. Old: the list marker `88.`. New: `22.`.
5. Interfaces, response codes: move `saml_nameid_format` to the ACS sentence; add `401 saml_session_missing` and `500 saml_session_invalid`.
6. Rule 20: add the `upsertSAMLOnce` citation. Rule 39: drop the repeated http sentence. Edge case 21: put the callout on its own line.

## What I could not check

No test was run. The claim in rule 36 about both pair fields sent empty rests on reading `generateSPPair` and `SetSAMLSPPair`; the note says no test pins it, and I found none. The `GET /api/v1/admin/saml` finding rests on the route line, the capability cell and the OIDC twin's test; there is no test that reads `/admin/saml` with a key.
