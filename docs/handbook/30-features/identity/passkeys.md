---
title: Passkeys
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/domain/webauthn/**
  - backend/internal/database/webauthnstore/**
  - backend/internal/server/handler_passkeys.go
  - backend/internal/server/handler_admin_passkeys.go
  - backend/internal/server/routes.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/connection_reasons.go
  - backend/internal/database/userstore/factor_change.go
  - backend/cmd/server/passkeys.go
  - backend/queries/webauthn.sql
  - frontend/src/pages/AccountPage.tsx
  - frontend/src/api/passkeys.ts
migrations: ["000029", "000066", "000076"]
design_sections:
  - Passkeys (WebAuthn)
  - Restricted sessions and own factor changes
openapi_tags: ["Authentication", "Account", "Admin: Users"]
aliases: [WebAuthn, passkey, security key, passkey sign-in, clone detection, passkey removal]
---
# Passkeys

A passkey is a WebAuthn credential that a person registers on a device. This server uses it as a
second factor only: the person types the password first, then proves the passkey. Passwordless sign-in
is not built. A passkey is bound to the origin it was registered on, so a fake login page cannot
use it. The server checks a signature counter on every sign-in and refuses a key whose counter did
not advance. This chapter covers registration, the sign-in step, clone detection, removal by the
owner and by an administrator, the availability rule for `BASE_URL`, and the fact that attestation is
not checked. The TOTP factor is [[mfa-totp]]. The role rule that makes a passkey mandatory is
[[passkey-required-roles]].

**Spec:** `DESIGN.md`, section "Passkeys (WebAuthn)", and its sub-points for `BASE_URL`, attestation
and the lockout case, and section "Restricted sessions and own factor changes" for what an owner's
add or removal ends. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md
wins on conflict.

## Scope

In: the `webauthn_credentials` rows; the library and its relying-party settings; registration and
its guards; what a registration ends; the sign-in step; the signature counter and the clone refusal;
removal by the owner (the cases, the refusals and the owner's two boxes) and by an administrator; the
availability rule; the counts that decide whether an account holds a key.

Out: TOTP ([[mfa-totp]]); the role policy ([[passkey-required-roles]]); the password step ([[local-auth-and-passwords]]);
the session row, the restricted session and the cleanup gate ([[sessions-and-jwt]]); the fresh-proof window ([[fresh-proof-reauth]]); the users page ([[users-and-user-management]]).

## Concepts

- **Credential**: one registered passkey, a row in `webauthn_credentials`. An account may hold several. See [[glossary#Passkey]].
- **Staged challenge**: the registration or sign-in challenge kept in the session (`PendingPasskey`) until the ceremony answers. It expires five minutes after it was made, and it does not slide.
- **Relying party**: the server's identity in WebAuthn, the hostname of `BASE_URL`. A credential is bound to it.
- **Signature counter**: a counter the authenticator increments on each use. A key whose counter does not rise may be a copy. See rule 13.
- **Tied session**: a session whose proof (`ProvedWith`) is `passkey:<id>` for the key being removed.
- **The owner's two boxes**: `disconnect_other_sessions` and `disconnect_apps`, sent as query parameters on the passkey routes. Absent is false; a value `strconv.ParseBool` refuses is `400 bad_request`.
- **Synced passkey**: a passkey copied between devices by a cloud keychain. The server cannot tell it from a hardware key, except through `backup_eligible` and `backup_state`.

## Data

| Table | What this chapter reads or writes | Data note |
|---|---|---|
| `webauthn_credentials` | `user_id`, `credential_id` (unique), `public_key`, `sign_count`, `transports`, `aaguid`, `backup_eligible`, `backup_state`, `name`, `created_at`, `last_used_at` | [[data-identity-and-sessions#webauthn_credentials]] |
| `users` | `session_epoch` (read under the account lock for a write; moved by an administrator's removal and by the owner's sessions box), `mfa_enabled` and `mfa_fp` (the stored TOTP fingerprint, read to decide which factors the account holds; the sealed secret is not read here) | [[data-identity-and-sessions#users]] |
| `sessions` | locked and decoded under the account lock by an owner's first key or removal; ended by those, by an administrator's removal, and by a clone refusal | [[data-identity-and-sessions#sessions]] |
| `oauth_grants`, `oauth_authorization_requests` | ended by an administrator's removal, by a clone refusal, and by the owner's `disconnect_apps` box | [[data-mcp-connections]] |

## Rules

1. A credential is stored as its id, its public key, its signature counter and its transports, with its
   attestation identifier (AAGUID) and the two backup flags. The owner's label is kept as `name`, at most
   128 bytes, cut on a rune boundary. (src: backend/internal/domain/webauthn/credential.go#Credential) (src: backend/internal/server/handler_passkeys.go#capPasskeyName) (test: backend/internal/server/passkey_name_test.go#TestCapPasskeyName) (test: backend/internal/domain/webauthn/service_test.go#TestCredentialRoundTrip_KeepsTransportsAndBackupFlags)
2. `credential_id` is unique in the schema, so two rows cannot hold the same id. (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:30) (src: backend/queries/webauthn.sql:20) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
3. The library is `go-webauthn/webauthn` at v0.18.2. Nothing is hand-rolled. The relying-party id is the hostname of `BASE_URL`, and the only allowed origin is its scheme and host. A `BASE_URL` the library refuses turns passkeys off. The server still starts, logs a warning, and answers `503 passkeys_unavailable` on the passkey routes. (src: backend/internal/domain/webauthn/service.go#NewService) (src: backend/cmd/server/passkeys.go#configurePasskeys) (src: backend/internal/server/handler_passkeys.go#Server.requirePasskeys) (test: backend/internal/domain/webauthn/service_test.go#TestNewService_BindsToTheInstancesOwnOrigin) (test: backend/internal/domain/webauthn/service_test.go#TestNewService_WhichHostsTheLibraryAccepts) (test: backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_RoutesAnswer503)
4. Registration has two steps. `POST /api/v1/me/passkeys/register/start` makes the creation options and stages the challenge in the session. Nothing is written to the account. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterStart) (src: backend/internal/server/handler_passkeys.go#Server.stagePasskey) (src: backend/internal/domain/webauthn/service.go#Service.BeginRegistration)
5. The finish step is `POST /api/v1/me/passkeys/register/finish?name=`, with the optional query flag `disconnect_apps`. After the guards (rule 7) and before the challenge is taken, it refuses any `disconnect_other_sessions` parameter, whatever its value, and a `disconnect_apps` that is not a boolean, and a `name` that Postgres cannot store (a NUL, or bytes that are not UTF-8), with `400 bad_request`, so the ceremony can still be answered; with `disconnect_apps` set on a server that has no connection service it answers `500` and writes nothing. It then refuses a body over 64 KiB with `413`, takes the staged challenge (`400 no_challenge` when there is none), checks the ceremony (`400 challenge_expired` after five minutes, `400 registration_refused` for a bad attestation or origin), and writes the row. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish) (src: backend/internal/server/handler_passkeys.go#capPasskeyBody) (src: backend/internal/server/handler_passkeys.go#Server.takePasskeyChallenge) (src: backend/internal/domain/webauthn/service.go#Service.FinishRegistration) (test: backend/internal/server/passkey_finish_faults_test.go#TestPasskeyFinish_NoChallengeStaysA400) (test: backend/internal/server/passkey_finish_faults_test.go#TestPasskeyFinish_BodyCapIs64KiB) (test: backend/internal/domain/webauthn/service_test.go#TestStagedChallenge_ExpiresAndDoesNotSlide) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_LaterPasskeyAdd_SessionsBoxIs400AndTheChallengeSurvives) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_PasskeyFinishRefusesAnUnparseableFlagBeforeTheChallenge) (test: backend/internal/server/handler_passkey_apps_box_test.go#TestPasskeyRegister_AppsBoxWithoutTheConnectionServiceWritesNothing)
6. Both registration routes sit in the group that refuses machine credentials, and outside `RequireMFA`, so a person told to enrol can finish enrolling. Both need fresh proof. Both answer `503` while passkeys are off. The whole group, which also holds the list and the removal routes, applies `RequirePasswordCurrent` as well: a session that still owes the console's forced password change is refused `403 password_change_required` before any passkey route runs. (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/middleware/auth.go#RequirePasswordCurrent) (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/passkey_routes_test.go#TestPasskeyRoutes_SitWhereTheyMust)
7. The guards before a registration are `requireFactorOrFirstEnrolment` (a session that proved a factor may add one; one that proved none may add only the account's first, and only when it holds no factor) and `requirePasskeyNotHeld` (a session owed a key the account already holds may not register or delete one). (src: backend/internal/server/handler_passkeys.go#Server.requireFactorOrFirstEnrolment) (src: backend/internal/server/handler_passkeys.go#requirePasskeyNotHeld) (test: backend/internal/server/passkey_first_factor_test.go#TestPasskeyRegister_FirstFactorOnAnUnprotectedAccountIsWritten) (test: backend/internal/server/passkey_first_factor_test.go#TestPasskeyRegister_ASessionThatProvedAFactorMayAddAnother) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestPasskeys_ASessionThatProvedNoFactorCannotAddOne)
8. The write is `CreateFromSession`, one transaction. It locks the account row and checks the session epoch (`401 session_ended` on a mismatch). For a session that proved no factor it refuses with `403 mfa_required` when the account already holds a TOTP or a passkey. It then locks and decodes the account's session rows and refuses with `401 session_ended`, writing nothing, when the asking session's row (the one `takePasskeyChallenge` has just re-minted) is gone, does not decode, is restricted, or proved a factor the account no longer holds (`CallerMayAddPasskey`). A duplicate id answers `409 credential_exists`. When the account held no factor before the write, the key is its first factor, and the same transaction ends every other session that is neither single sign-on nor proving a factor the account holds after the write (`EndOthersOnFirstFactor`), and writes `sessions_revoked_by_owner` with `{scope: "first_factor", count, caller_ended: false}` when it ended any. A later key ends no session. (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession) (src: backend/internal/database/userstore/factor_change.go#CallerMayAddPasskey) (src: backend/internal/database/userstore/factor_change.go#EndOthersOnFirstFactor) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish) (test: backend/internal/server/passkey_first_factor_test.go#TestPasskeyRegister_LosesTheRaceToATOTPAndWritesNothing) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_FirstPasskey_EndsThePasswordOnlySessionKeepsSSO) (test: backend/internal/database/userstore/factor_change_test.go#TestCreateFromSession_LaterPasskey_EndsNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestCreateFromSession_RestrictedCallerWritesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestCreateFromSession_CallerEndedInFlightWritesNothing) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
9. A successful registration sets `MFAPassed` and `FactorVerified` on the session, sets `ProvedWith` to `passkey:` and the new credential's row id (read back by its credential id), and clears `PasskeyOwed` and `PasskeyHeld`. If that read fails the key stays registered and the session keeps its earlier `ProvedWith`. When that proof names no factor the account holds (a first key registered by a session that proved only its password), the session is restricted from its next load until it verifies with the key: the failure fails closed. A session whose earlier proof is still current (a later key added after a TOTP code) keeps that proof and is not restricted. The session is re-minted under its own epoch (`writeSession`). A registration ends no MCP connection unless `disconnect_apps` is set: then, after the re-mint, the connections end in a transaction of their own (reason `owner_factor_change`, the owner as actor), and if that fails the answer is `500`, the key stays and the connections stay. The answer is `200 {"sessions_ended": n}`. (src: backend/internal/server/handler_passkeys.go#markPasskeyRegistrationSatisfiesMFA) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish) (src: backend/internal/server/handler_passkeys.go#Server.disconnectAppsForFactor) (test: backend/internal/server/passkey_mfa_gate_test.go#TestMarkPasskeyRegistrationSatisfiesMFA_ClearsPasskeyOwed) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestFirstPasskey_LeavesConnectionsAlone_AndALaterKeyEndsNoneEither) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_PasskeyRegistration) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_PasskeyRegistrationSurvivesFailedLookup) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_FirstPasskeyAnswers200WithSessionsEnded)
10. Sign-in is `POST /api/v1/auth/local/passkey/start`, then `/finish`. Both are behind `DenyMachineCredentials` and `requirePasskeys`, and need a session with a user (`401 unauthorized` otherwise). The start answers `400 no_passkey` when the account holds none. The route does not check that the session is half-signed-in. Both routes are on the cleanup gate's allow-list, so a restricted session can use them to prove a key the account still holds and lift its restriction (see [[sessions-and-jwt]]). (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginStart) (src: backend/internal/server/routes.go#Server.authRouter) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (test: backend/internal/server/handler_passkey_required_restricted_test.go#TestPasskeyRequiredRole_ARestrictedSessionCannotLiftWithTOTPAlone) (test: backend/internal/server/passkey_routes_test.go#TestLogin_AsksForThePasskeyWhenThatIsTheOnlyFactor)
11. A successful assertion rewrites the session under a new id, with `MFAPassed` and `FactorVerified` true, `ProvedWith` `passkey:` and the id of the credential that answered, `PasskeyOwed` and `PasskeyHeld` false, and `ProvedAt` now. It is a proof for fresh-proof purposes. (src: backend/internal/server/handler_passkeys.go#passkeyLoginSession) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (test: backend/internal/server/stepup_passkey_handler_test.go#TestProvedAt_PasskeySignInHandlerIsAProof) (test: backend/internal/server/handler_passkey_required_test.go#TestPasskeyLoginFinish_ClearsPasskeyOwed) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_PasskeySignIn)
12. The assertion is checked against the account's own credentials. A refused assertion answers `401 assertion_refused`. A challenge older than five minutes answers `400 challenge_expired`. An account with no credentials answers `400 no_passkey`. The library's own reason is not sent to the caller. (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin) (test: backend/internal/server/passkey_finish_faults_test.go#TestPasskeyFinish_NoChallengeStaysA400)
13. Clone detection. The library's rule is that an asserted counter at or below the stored one is a warning, unless both are zero. The server refuses a warning with `401 passkey_suspect`, ends every session of the account (including the one that asked) and every MCP connection in one transaction with reason `passkey_suspect`. Ending the sessions goes through `EndSessionsOfUser`, which also adds one to `users.session_epoch`, so a session that a request in flight re-mints afterwards is dead too (rule 18 gives the same effect for an administrator's removal), and writes a `passkey_clone_suspected` entry with no actor. It does not write the counter. Zero forever is accepted. A key that later asserts a higher count signs in again; no test in the paths read pins that. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin) (src: backend/internal/server/handler_passkeys.go#Server.refuseSuspectedClone) (src: backend/internal/domain/user/service.go#Service.RecordPasskeyCloneSuspected) (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_CounterThatDidNotAdvanceIsRefusedAndAudited) (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_ZeroCounterForeverStillSignsIn) (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_SuspectedCloneEndsConnections) (test: backend/internal/domain/webauthn/clone_test.go#TestFinishLogin_RefusesACounterThatDidNotAdvance) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
14. A clone refusal survives the client hanging up: its work is detached from the request. (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_CloneRefusalSurvivesTheClientHangingUp)
15. A good assertion writes `last_used_at` and raises the stored counter with `GREATEST`, in a goroutine that does not hold up the response. The goroutine is started as the sign-in handler returns (`recordPasskeyUse`, deferred), has a 10-second timeout, and is counted by the server's background group so that tests can wait for it. A late write cannot lower the counter. (src: backend/queries/webauthn.sql:33) (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.Touch) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (src: backend/internal/server/handler_passkeys.go#Server.recordPasskeyUse) (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_AdvancingCounterStillSignsIn)
16. The owner removes their own key with `DELETE /api/v1/me/passkeys/{id}`, with the optional query flags `disconnect_other_sessions` and `disconnect_apps`. The guards are fresh proof, `requireFactorOrFirstEnrolment` and `requirePasskeyNotHeld`. The removal is one transaction in `userstore.Store.RemoveOwnPasskey` (the administrator's `RemoveUserPasskey` statement is not used): it locks the account row and checks the session epoch, locks and decodes the account's session rows, refuses a caller that is not live (the check rule 8 describes, `401 session_ended`), and deletes the credential only when it belongs to the caller. A credential that is not the caller's answers `404 not_found`, and nothing ends. The sessions that no longer prove a factor the account holds end (rule 26). Without the sessions box it moves no epoch, and without the apps box it touches no connection. The audit entry `passkey_removed` is written in the same transaction, with the user as actor and `{passkey_id, sessions_ended, caller_restricted, enrolment_required}`, and never the key's label. (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) (src: backend/internal/domain/user/service.go#Service.RemoveOwnPasskey) (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (test: backend/internal/server/handler_me_passkey_remove_test.go#TestDeleteOwnPasskey_RemovesAnotherKey) (test: backend/internal/server/handler_me_passkey_remove_test.go#TestDeleteOwnPasskey_RemovesTheKeyThisSessionUsed) (test: backend/internal/server/passkey_routes_test.go#TestDeletePasskey_IsScopedToItsOwner) (test: backend/internal/server/handler_me_passkey_remove_test.go#TestDeleteOwnPasskey_AnotherUsersKeyEndsNoSessionAndIsNotRecorded)
17. The owner's removal is not refused by the availability rule. It works with passkeys off, and then the passkey requirement of a role is suspended for it (rule 27). (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) (test: backend/internal/server/handler_passkey_remove_policy_test.go#TestDeletePasskey_PasskeysOffSuspendsTheRoleRequirement)
18. An administrator removes one key of another person with `DELETE /api/v1/admin/users/{id}/passkeys/{credId}`. The route asks for fresh proof and refuses a machine credential. An administrator's own account is refused with `409 own_account`. The statement ends every session of the account, bumps the epoch, and ends the account's MCP connections and approvals with reason `passkey_removed_by_admin`. It writes `passkey_removed_by_admin` with the administrator as actor and the key's id. A credential that is not the target's answers `404 not_found` and changes nothing. (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminDeletePasskey) (src: backend/internal/domain/user/service.go#Service.AdminRemovePasskey) (src: backend/queries/webauthn.sql:57) (src: backend/internal/domain/user/connection_reasons.go#ConnReasonPasskeyRemoved) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_RemovesOneEndsSessionsAndAudits) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_CredentialOfAnotherUserIsNotFoundAndNothingHappens) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_OwnKeyIsRefusedAndPointsToTheAccountPage) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_RefusedToKeysAndToNonAdministrators)
19. An administrator lists another person's keys with `GET /api/v1/admin/users/{id}/passkeys`. The list works while passkeys are off. (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminListPasskeys) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminPasskeys_WorkWhilePasskeysAreUnavailable) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminListPasskeys_ShowsTheUsersKeys)
20. A key counts toward "the account holds a second factor" for every purpose: the factor guard, the first-factor check at write time, the sign-in choice and the enrolment guard. There is no cap on the number of keys per account. (src: backend/internal/database/webauthnstore/webauthnstore.go#accountHoldsAFactor) (src: backend/queries/webauthn.sql:25) (src: backend/internal/server/handler_passkeys.go#Server.alreadyProtected) (test: backend/internal/server/passkey_first_factor_test.go#TestPasskeyRegister_LosesTheRaceToATOTPAndWritesNothing)
21. A machine credential cannot reach the owner's passkey routes. `DenyMachineCredentials` sits on the group that holds the list, the registration and the removal routes, and an API key or an OAuth client token is answered `403 session_required`. (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/factor_routes_session_only_test.go#TestFactorRoutes_AreSessionOnly_RefusedToMachineCredentials)
22. With passkeys unavailable (`BASE_URL` refused), `GET /api/v1/auth/providers` reports `passkeys: false`. The password step refuses an account whose only second factor is a passkey with `403 passkey_unavailable`, and creates no session and no failed attempt. An account that also holds TOTP uses TOTP. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (test: backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_PasskeyOnlyNonAdminIsRefused) (test: backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_RefusalIsNotACountedFailure) (test: backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_PasskeyPlusTOTPUsesTOTP) (test: backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_ProvidersSaysSo)
23. The server does not ask for an attestation statement. The code sets no attestation preference, so the library's default applies. Attestation is not verified against a metadata service. (src: backend/internal/domain/webauthn/service.go#NewService) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
24. No passwordless sign-in exists. A passkey is asserted after the password, never instead of it. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginStart) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
25. Happy-path status codes. Register start and sign-in start answer `200` with the library's options object. Register finish answers `200 {"sessions_ended"}` (rule 9). The owner's delete answers `200` with `{sessions_ended, caller_restricted}`, plus `mfa_enrollment_needed`, `passkey_enrollment_needed` or `second_step_at_next_sign_in` when true (rule 28). Sign-in finish answers `204`. The list answers `200`. A body over 64 KiB answers `413 too_large`. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterStart) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish) (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (src: backend/internal/server/handler_passkeys.go#factorChangeAnswer)
26. What the owner's removal ends. Without the sessions box, every other session of the account that is neither single sign-on nor proving a factor the account holds after the removal ends: the sessions tied to the removed key, the ones that proved nothing, and sessions saved before proofs were recorded (`ProvedWith` empty); a session that proved a key or the TOTP the account keeps stays. A row whose payload does not decode is left alone. With `disconnect_other_sessions`, the account's security epoch moves on and every other session ends, and `sessions_revoked_by_owner` with `scope: "other"` is written. With `disconnect_apps`, the account's connections and unspent approvals end in the same transaction (reason `owner_factor_change`). (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (src: backend/internal/database/userstore/factor_change.go#endOnFactorChange) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_KeepsSessionsThatProvedARemainingFactor) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_LegacySessionsEndOnFirstOwnRemoval) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_OtherSessionsBoxBumpsEpochAndEndsOthers) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_AppsBoxDisconnectsWithReason) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
27. The owner's removal is refused `409 last_passkey_required`, and nothing changes, when the role's passkey requirement applies (`passkeyRequiredFor`, which is false while passkeys are unavailable), the removal would leave no passkey, and the account still holds a TOTP. With no TOTP left it is not refused: it is the last-factor case (rule 28). (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) (test: backend/internal/server/handler_factor_change_test.go#TestDeleteOwnPasskey_LastPasskeyUnderAPasskeyRoleIs409AndNothingChanges) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_LastPasskeyUnderAPasskeyRole_NoTOTP_OwesAPasskeyEnrolment) (test: backend/internal/server/handler_factor_change_test.go#TestDeleteOwnPasskey_LastPasskeyIsAllowedWhenTheRoleDoesNotRequireOne)
28. The caller's own session after a removal. When the caller proved the removed key (or has no recorded proof) and another factor remains, the caller is restricted: its row is replaced by a new session with `ProvedWith` `none` (`caller_restricted: true`), and it must verify with a remaining factor. When the removal takes the account's last factor under a role that requires one (`MFARequiredFor`) and the caller is not single sign-on, its row is replaced by a half-signed-in session that owes an enrolment (`OwingEnrolment`: a passkey when the role requires one, else TOTP; a 15-minute window that never outlasts the 15-minute recent-proof window), and the answer carries `passkey_enrollment_needed` or `mfa_enrollment_needed`. A single sign-on caller in that case keeps its session and the answer carries `second_step_at_next_sign_in: true`. In any other case, when the sessions box was set the caller is re-minted under the new epoch, and when it was not, its cookie is not touched. (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) (test: backend/internal/server/handler_me_passkey_remove_test.go#TestDeleteOwnPasskey_RemovesTheKeyThisSessionUsed) (test: backend/internal/server/handler_factor_change_test.go#TestDeleteOwnPasskey_LastFactorUnderAnEnforcedRole_CallerMustEnrol) (test: backend/internal/server/handler_factor_change_test.go#TestDeleteOwnPasskey_LastFactorSSOCaller_AnswerSaysSecondStepAtNextSignIn) (test: backend/internal/server/handler_factor_change_test.go#TestDeleteOwnPasskey_APreUpgradeCallerIsRestrictedAndRemadeAsNone) (test: backend/internal/domain/auth/owingenrolment_test.go#TestOwingEnrolment)
29. When the removal takes the account's last factor and the role does not require one, it is allowed: every other session that is not single sign-on ends, the caller keeps its session, and the account is password-only. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_LastFactorAllowedWhenRoleDoesNotRequireMFA)
30. Adding a passkey after a step-up waits for a click of its own (#632). After the Account page's verify panel has proved the factor, the page fetches the registration options once (`POST /api/v1/me/passkeys/register/start`, which the proof just made fresh) and shows **Verified, add the passkey**. Its click calls `navigator.credentials.create` with those options before anything is awaited, because Safari refuses a prompt that is not started from a gesture. Nothing is fetched on page load or on a timer, so a session whose proof is older than 15 minutes sees no reauthentication dialog until it clicks. The options are held only in the page's memory. They are not used once they are three minutes old (the server keeps a staged challenge for five minutes from minting), or once any session-rotating call in the same tab has settled since they were fetched: removing or adding a key, a password change, another step-up or an authenticator enrolment. The check runs at the click. Then the click fetches new options without creating, so the next click creates; the button reads **Prepare again** once its section next re-renders. A refusal by the browser on the click shows "The browser didn't create the passkey. Try again." and keeps the button and its options, since finish was not sent. Once finish has been sent, the options are spent and discarded. A factor lost before the click or before Prepare again brings the verify panel back. Cancel closes the panel with no request. Each fetch rotates the session. A plain add with no proof needed is unchanged: the start runs inside the click, `create` follows it, and a dismissed prompt shows nothing. A plain add whose start is refused for an old proof is different: the interceptor asks for the "Confirm it's you" proof once (`api/client.ts`; a refusal of a request that was sent before a proof landed is resent without asking first), and once the person answers it, the start is sent again and its options are held, so the page's `addPlain` sees `proved` and shows the panel. `create` is not called in that gesture, because the browser would refuse it there. The same **Verified, add the passkey** panel shows, with focus on its button, and the next click creates the key with the held options. A refusal on that click shows the same message as above and keeps the button. A cancelled dialog creates nothing, opens no panel and leaves the add button usable. (src: frontend/src/pages/AccountPage.tsx#PasskeySection) (src: frontend/src/api/passkeys.ts#addPasskey)

## Edge cases

1. A key whose counter reads zero every time signs in every time. (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_ZeroCounterForeverStillSignsIn)
2. A key whose counter advances from the stored value signs in normally, and no audit entry is written. (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_AdvancingCounterStillSignsIn)
3. A staged challenge answered after five minutes is refused. (test: backend/internal/domain/webauthn/service_test.go#TestStagedChallenge_ExpiresAndDoesNotSlide)
4. The owner removes a key that somebody else is signed in with, from a session that proved another key: the other session ends, the caller's session stays and its cookie is not touched. (test: backend/internal/server/handler_me_passkey_remove_test.go#TestDeleteOwnPasskey_RemovesAnotherKey)
5. An account that holds both TOTP and a passkey, while passkeys are unavailable, is asked for the TOTP code. (test: backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_PasskeyPlusTOTPUsesTOTP)
6. A passkey label longer than 128 bytes is cut at a rune boundary, not refused. (test: backend/internal/server/passkey_name_test.go#TestCapPasskeyName)
7. Two concurrent removals of an account's last two passkeys under a role that requires a passkey (with a TOTP kept): exactly one goes. (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_ConcurrentLastTwoPasskeysExactlyOneGoes)
8. A restricted session that sends its registration body slowly, while the owner restricts it: nothing is written. (test: backend/internal/server/passkey_caller_lock_test.go#TestPasskeyRegister_ARestrictedSessionThatDribblesItsBodyWritesNothing)

## Flows

```mermaid
sequenceDiagram
    participant B as Browser
    participant S as Server
    participant L as go-webauthn
    participant DB as Postgres
    B->>S: POST /auth/local/passkey/start (pending session)
    S->>L: BeginLogin (account's credentials)
    S->>S: stage challenge in session, 5 min
    S-->>B: assertion options
    B->>S: POST /auth/local/passkey/finish
    S->>S: take staged challenge, clear it
    S->>L: FinishLogin
    alt counter did not advance
        L-->>S: clone warning
        S->>DB: end sessions and connections, audit
        S-->>B: 401 passkey_suspect
    else good assertion
        S-->>B: 204, session rewritten, MFAPassed true
        S->>DB: Touch (last_used, counter up only), off the response path
    end
```

Passkey sign-in and the clone refusal. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)

```mermaid
stateDiagram-v2
    [*] --> Unregistered
    Unregistered --> Staged: register start (session only)
    Staged --> Unregistered: challenge expires or session ends
    Staged --> Registered: register finish, first factor or a proved factor (first ends unproven sessions)
    Registered --> Registered: sign-in, counter rises
    Registered --> Suspect: counter did not advance
    Suspect --> Registered: a later assertion with a higher counter
    Registered --> Removed: owner or administrator removes it
    Removed --> [*]
```

Life of one key. A suspect key is refused per assertion and is not disabled. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin) (src: backend/queries/webauthn.sql:57) is the administrator's removal (`RemoveUserPasskey`); the owner's removal deletes the key with `DeleteWebAuthnCredential` (src: backend/queries/webauthn.sql:46) inside `userstore.Store.RemoveOwnPasskey`.

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/me/passkeys` | listPasskeys | a session; `DenyMachineCredentials`; `503` while passkeys are off |
| POST | `/api/v1/me/passkeys/register/start` | passkeyRegisterStart | a session; fresh proof; `503` while passkeys are off |
| POST | `/api/v1/me/passkeys/register/finish` | passkeyRegisterFinish | as start; `?name=`, `?disconnect_apps` |
| DELETE | `/api/v1/me/passkeys/{id}` | deletePasskey | a session; fresh proof; not refused while passkeys are off; `?disconnect_other_sessions`, `?disconnect_apps` |
| POST | `/api/v1/auth/local/passkey/start` | passkeyLoginStart | the pending session, or a restricted one (cleanup allow-list); `DenyMachineCredentials`; `503` while off |
| POST | `/api/v1/auth/local/passkey/finish` | passkeyLoginFinish | as start |
| GET | `/api/v1/admin/users/{id}/passkeys` | adminListPasskeys | administrator, session only |
| DELETE | `/api/v1/admin/users/{id}/passkeys/{credId}` | adminDeletePasskey | administrator, session only; fresh proof |

The owner's list, registration and removal routes are refused to a restricted session by the cleanup gate (`403 mfa_cleanup_required`). The route matrix is in [[route-map]]. The capability row for each is in [[capability-table]].

### MCP tools

None. No MCP tool lists, registers, asserts or removes a passkey.

### UI

`frontend/src/components/PasskeyEnrollForm.tsx` (registration), `frontend/src/pages/AccountPage.tsx` (the list, adding after a step-up, removal and the step-up), `frontend/src/pages/LoginPage.tsx` (the sign-in step), `frontend/src/pages/admin/UserDetailPage.tsx` (an administrator's list and removal), `frontend/src/components/InsecureConfigBanner.tsx` (shows why passkeys are off). See [[fe-pages]].

![Your account page for a staff member, with the appearance, email preference, password, passkey, authenticator app, sign out everywhere, API keys and connected apps sections](../../assets/screenshots/22-account-passkeys.png)

*Screen: your account, signed in as Sam Okafor (staff), extras seed. Shot 22-account-passkeys.png, captured at 886631b18f9b.*

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| `BASE_URL` | required | the relying-party id and the only origin; a value the library refuses turns passkeys off |
| [[settings-keys#passkey_required_roles]] | `[]` | see [[passkey-required-roles]] |

## Events and audit

| Entry | Entity | Actor | Written by |
|---|---|---|---|
| `passkey_removed` (`passkey_id`, `sessions_ended`, `caller_restricted`, `enrolment_required`) | user | the owner | `userstore.Store.RemoveOwnPasskey`, in the removal's transaction |
| `sessions_revoked_by_owner` (`scope` `first_factor` or `other`, `count`, `caller_ended`) | user | the owner | a first key that ended a session (`EndOthersOnFirstFactor`), or a removal with the sessions box, in the write's transaction |
| `passkey_removed_by_admin` (names the key's id) | user | the administrator | `Service.AdminRemovePasskey`; best effort |
| `passkey_clone_suspected` (names the key's id) | user | none | `Service.RecordPasskeyCloneSuspected`; best effort |
| `connections_revoked` (reason `passkey_suspect`) | user | none | `refuseSuspectedClone`, same transaction as the session end |
| `connections_revoked` (reason `owner_factor_change`) | user | the owner | the removal's transaction, or the registration's own apps-box transaction, when `disconnect_apps` is set and at least one connection was deleted. Entries with reason `factor_enrolled` are from before 1.3.0's S1 change; no code writes them now |
| `connections_revoked` (reason `passkey_removed_by_admin`) | user | the administrator | `RemovePasskey`, same transaction |

The key's label is never written to an entry (rules 16 and 18). See [[audit]].

## Security notes

- Phishing resistance: a credential is bound to the origin it was registered on. That is the property passkeys add over TOTP.
- A synced passkey and a hardware key look the same to the server. `backup_eligible` and `backup_state` are kept, and they are the only way an administrator can tell them apart afterwards. See [[threat-model]].
- The server does not verify attestation. It cannot tell an authenticator model, so an operator cannot require a hardware key. DESIGN explains the reasons.
- A cloned key is refused, and the owner's other sessions end with it (rule 13). A real person whose authenticator reports a bad counter is refused too.
- The clone refusal does not ban the key. It refuses each assertion that does not advance the counter. The remedy is to remove the key and register another.
- A passkey-only account that cannot use its key is refused at sign-in, not let in on its password (rule 22). See [[accepted-risks]].
- Removal of someone else's key ends that person's sessions and connections (rule 18). DESIGN describes this as incident response.

## Tests that pin it

- `backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_CounterThatDidNotAdvanceIsRefusedAndAudited`: a non-advancing counter is refused and audited.
- `backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_SuspectedCloneEndsConnections`: the refusal ends sessions and connections.
- `backend/internal/domain/webauthn/clone_test.go#TestFinishLogin_RefusesACounterThatDidNotAdvance`: the domain rule.
- `backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_RemovesOneEndsSessionsAndAudits`: an administrator's removal ends every session and writes the entry.
- `backend/internal/server/handler_me_passkey_remove_test.go#TestDeleteOwnPasskey_RemovesTheKeyThisSessionUsed`: removing the key the caller proved restricts the caller and ends the tied session.
- `backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_KeepsSessionsThatProvedARemainingFactor`: a removal keeps the sessions that prove a factor the account keeps.
- `backend/internal/server/passkey_first_factor_test.go#TestPasskeyRegister_LosesTheRaceToATOTPAndWritesNothing`: a racing first factor writes nothing.
- `backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_RoutesAnswer503`: the passkey routes answer `503` when passkeys are off.
- `backend/internal/domain/webauthn/service_test.go#TestNewService_WhichHostsTheLibraryAccepts`: which hosts the library accepts.

## Rebuild checklist

- [ ] C1 tables listed and linked (`webauthn_credentials`, `users`, `sessions`)
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings keys and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit actions listed
- [ ] C7 UI pages and components named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs linked ([[adr-0010-fresh-proof-for-credentials]])
- [ ] C10 open questions flagged
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] Feature-specific: the credential columns; the relying-party rule and its refusal; the five-minute challenge; the clone rule and what it ends; removal by the owner (the ending rule, the caller's restriction or enrolment, `409 last_passkey_required`, the two boxes, no epoch bump without the sessions box) and by an administrator (ends all sessions, bumps the epoch); what a first key ends; `ProvedWith` `passkey:<id>`; the availability rule; no attestation.

## Open questions

> [!question] DESIGN's "Passkeys (WebAuthn)" section calls a passkey a second factor and says passwordless sign-in is not built; the code agrees (a passkey is asserted after the password). An earlier DESIGN wording ("later an alternative to the password itself") is gone. Owner: confirm this question can be closed.

> [!question] DESIGN says "actions that only remove someone else's access never ask". The administrator's removal of a passkey asks for fresh proof (`RequireRecentAuth` on the route). The code asks, and the spec says it should not. Which is intended? (See [[adr-0010-fresh-proof-for-credentials]].)

> [!question] The owner's own passkey removal ends the owner's MCP connections only when the owner ticks "Also disconnect connected apps", and the administrator's removal always ends them. DESIGN.md's section "Restricted sessions and own factor changes" describes the box as unticked by default and lists surviving connections as accepted. Confirm that the difference is intended.

> [!question] No limit on the number of passkeys per account is enforced, and none is documented.

> [!question] The handler tests read pin `sessions_ended` and `caller_restricted` in the `passkey_removed` entry; no test in the paths read pins `passkey_id` or `enrolment_required` in it.
