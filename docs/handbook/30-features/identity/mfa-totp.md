---
title: MFA with TOTP
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/totp.go
  - backend/internal/database/userstore/totp_seal.go
  - backend/internal/domain/auth/secondstep.go
  - backend/internal/domain/auth/session.go
  - backend/internal/database/userstore/userstore.go
  - backend/internal/database/userstore/factor_change.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/handler_me.go
  - backend/internal/server/handler_passkeys.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/routes.go
  - backend/cmd/server/resetfactors.go
  - backend/queries/users.sql
migrations: ["000001", "000018", "000076", "000077", "000078"]
design_sections:
  - Passkeys (WebAuthn)
  - Passkey required for roles (#616 part c)
  - Authentication
  - Local Auth (Default)
  - Restricted sessions and own factor changes
  - Rate limits (#621)
  - Fresh proof for actions that make credentials (C-02)
openapi_tags: ["Authentication", "Account", "Admin: Users"]
aliases: [TOTP, authenticator app, second factor, MFA enrolment, MFA lockout, reset factors]
---
# MFA with TOTP

A TOTP authenticator app gives a six-digit code every 30 seconds. This chapter covers the TOTP
factor: how a person enrols one, how a sign-in checks a code, the attempt budget and its lock, when
a second factor may be replaced, what adding or replacing a factor does to other sessions and apps,
how a restricted session proves a code to carry on, and how an administrator or the server console
clears factors. Passkeys are the other second factor and
are in [[passkeys]]. The rule that makes some roles need a passkey is in
[[passkey-required-roles]]. The password that comes first is in [[local-auth-and-passwords]].

**Spec:** `DESIGN.md`, sections "Passkeys (WebAuthn)" (the TOTP text sits there; DESIGN has no
heading of its own for TOTP), "Local Auth (Default)", "Restricted sessions and own factor changes",
"Passkey required for roles (#616 part c)" and "Authentication". This
note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the setting and role rules that decide whether a sign-in owes a code; enrolment and its
confirmation, with the owner's two boxes; rotation (replacement) and the sessions it ends; the code
check at sign-in and mid-session, including a restricted session's verify escape; the attempt budget;
the lock; the first-factor effects; administrator and console clearing of factors.

Out: passkeys ([[passkeys]]); the passkey-only rule and role policy ([[passkey-required-roles]]);
the password step ([[local-auth-and-passwords]]); the session the factor step runs in, the
restricted session, the cleanup gate and `POST /me/sessions/end-unverified` ([[sessions-and-jwt]]);
the fresh-proof window that enrolment asks for ([[fresh-proof-reauth]]).

See also [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[sso-mfa-profiles]] for how single sign-on authentication claims are read as a second factor.

## Concepts

- **Second factor**: a TOTP authenticator or a registered passkey. Either one passes the factor step, except for a role that must use a passkey ([[passkey-required-roles]]).
- **Factor verified** (`FactorVerified`): the session has proved a factor the account holds, by a code, a passkey, or an identity provider's MFA assertion. Only this decides who may add or replace a factor. `MFAPassed` alone does not. See [[glossary#MFA]].
- **Proof** (`ProvedWith`): the factor a session last proved. A TOTP code records `totp:<fp>`, where `fp` is the first 16 hex characters of the SHA-256 of the secret the code was checked against (`auth.TOTPFingerprint`). The full list of values is in [[sessions-and-jwt]].
- **Replacement**: a TOTP confirm by a `FactorVerified` session on an account that already holds a TOTP. A confirm on an account that held no factor is the **first factor**; a confirm by a passkey-verified session on an account with a passkey and no TOTP is a **later add**.
- **The owner's two boxes**: `disconnect_other_sessions` ("Sign out my other sessions") and `disconnect_apps` ("Also disconnect connected apps"). Both are optional and false when absent.
- **Enrolment staging**: the new secret lives in the session (`PendingMFASecret`) until a code proves the person holds it. The account row is not written before then.
- **Lock**: a fixed 15-minute refusal of every code after five attempts with no accepted code between them. See rule 13.

## Data

| Table | What this chapter reads or writes | Data note |
|---|---|---|
| `users` | `mfa_enabled`, `mfa_secret` (sealed at rest), `mfa_fp` (the fingerprint of the plaintext secret), `totp_last_step` (the last accepted time step), `mfa_failed_attempts`, `mfa_locked_until`, `session_epoch`, `must_change_password` | [[data-identity-and-sessions#users]] |
| `sessions` | the factor state rides in the session payload; the row is rewritten at each factor step; every confirm that reaches the write locks and decodes every row of the account, and a first factor or a replacement deletes the ones it ends | [[data-identity-and-sessions#sessions]] |
| `webauthn_credentials` | read to decide whether the account holds a passkey; deleted by a reset | [[data-identity-and-sessions#webauthn_credentials]] |
| `oauth_grants`, `oauth_authorization_requests` | deleted when the owner sets `disconnect_apps` on a confirm, or a reset runs | [[data-mcp-connections]] |
| `settings` | `mfa_enabled`, `mfa_enforced_roles`, `passkey_required_roles` (read only) | [[settings-keys]] |

## Rules

1. Whether a sign-in owes a factor the account holds does not depend on the instance setting
   `mfa_enabled` (labelled **Require a second step** on the settings page). A password sign-in by an
   account that holds a TOTP enrolment or a passkey owes a factor whatever the setting says (rules 2
   and 3 say which) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting). The one exception is an account whose only factor is a passkey while passkeys
   cannot be used on the server: that sign-in is refused `403 passkey_unavailable` ([[passkeys]]). The
   setting only decides, with `mfa_enforced_roles` and `passkey_required_roles`, which roles must enrol
   one: `MFARequiredFor` and `PasskeyRequiredFor` answer false while it is off. The enrolment
   routes do not read the setting. The verify route reads it only through the passkey requirement, for a restricted session (rule 28). Those reads fail closed. At a password sign-in they run after the password was accepted; if the setting or a role list cannot be read, the sign-in is refused with `500 internal_error` and no session is written, so no code is asked for (see [[local-auth-and-passwords]] rule 17) (test: backend/internal/server/signin_policy_fault_test.go#TestSignIn_AnUnreadablePolicyRefusesThePasswordSignIn). A setting with no row reads as its default. Only a read that fails is refused: a stored value that does not parse reads as off, or as no roles (test: backend/internal/domain/admin/signin_policy_test.go#TestSignInPolicyReaders_AFailedReadIsAnError). On the verify route the same read is made only for a restricted session (`a.CleanupOnly`), and a failed read there answers `500 internal_error` before any attempt is claimed (test: backend/internal/server/signin_policy_fault_test.go#TestMFAVerify_CleanupWithAnUnreadablePasskeyPolicyIs500). (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/domain/admin/service.go#Service.readFlag) (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) (spec: DESIGN.md, section "Local Auth (Default)")
2. A password sign-in owes a code for an account with a TOTP enrolment, whatever its role, except
   where the role's passkey requirement applies and the account holds a passkey (rule 3). An account
   with no factor owes an enrolment only when its role is enforced: `mfa_enabled` is on and the role is
   in `mfa_enforced_roles` or `passkey_required_roles`. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) (spec: DESIGN.md, section "Local Auth (Default)")
3. Outside the passkey policy, TOTP wins when an account holds both a TOTP enrolment and a passkey. The
   sign-in asks for the code, and the passkey is not asked for. For a role whose passkey requirement
   applies (`mfa_enabled` is on, the role is in `passkey_required_roles`, and passkeys can be used on
   the server) the order is reversed: the passkey is owed and the code is not asked for
   ([[passkey-required-roles]] rule 6). (src: backend/internal/server/handler_passkeys.go#Server.passkeyRequiredFor) (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/domain/auth/secondstep.go#passkeyRequiredStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequiredRole_PasskeyAndTOTPOwesThePasskeyOnly)
4. Enrolment starts at `POST /api/v1/me/mfa/enroll`. The route requires the session to pass
   `requireFactorOrFirstEnrolment`, requires fresh proof, and sits outside `RequireMFA`; a restricted
   session is refused before it by the cleanup gate (`403 mfa_cleanup_required`). The service
   makes a 20-byte secret, and the handler stages it in the session, not in the account. The response
   answers `200` with `secret` (the base32 secret), `qr_url` (the `otpauth` URL) and `qr_data_url` (a PNG data URL, `data:image/png;base64,...`, a 256-pixel QR at medium error correction). The issuer in the URL is `BASE_URL`, and the account name is the account's email. (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollStart) (src: backend/internal/domain/user/service.go#Service.GenerateMFASecret) (test: backend/internal/server/handler_mfa_reenrol_test.go#TestMFA_AbandonedEnrolmentLeavesTheCurrentAuthenticatorWorking) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
5. A new secret is refused when the account already has TOTP, unless the session proved a factor (`FactorVerified`). A refused start answers `403 mfa_already_enrolled`. The handler's order makes this answer reachable only in a race: the factor guard answers `403 mfa_required` first for a session that proved no factor on a protected account. The service also refuses a service account with `user.ErrServiceAccount`, which the handler answers `409 service_account`. (src: backend/internal/domain/user/service.go#Service.GenerateMFASecret) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollStart) (test: backend/internal/domain/user/service_test.go#TestGenerateMFASecret_RefusesReEnrolmentWithoutProof) (test: backend/internal/domain/user/service_account_test.go#TestServiceAccount_RefusedEveryWayIn) (test: backend/internal/server/handler_mfa_reenrol_test.go#TestMFA_PasswordAloneCannotReEnrol) (test: backend/internal/server/handler_mfa_reenrol_test.go#TestMFA_HolderOfCurrentAuthenticatorCanRotate)
6. `requireFactorOrFirstEnrolment` answers `401 unauthorized` ("sign in first") when there is no actor or no account. It admits a session that has `FactorVerified`. Otherwise it refuses with `403 mfa_required` ("this account already has a second factor. Verify with it before adding or removing one, or ask an administrator to reset it.") when the account is protected, which means it holds TOTP or a passkey; passkeys are counted even while they cannot be used on the server. A session that proved nothing and an account with nothing enrolled is admitted. (src: backend/internal/server/handler_passkeys.go#Server.requireFactorOrFirstEnrolment) (src: backend/internal/server/handler_passkeys.go#Server.alreadyProtected) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_ASessionThatProvedNoFactorCannotReplaceOne) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_OptionalRole_AnOldSessionCannotReplaceTheFactorLater)
7. Confirmation is `POST /api/v1/me/mfa/enroll/confirm` with `code` and the two optional boxes, `disconnect_other_sessions` and `disconnect_apps` (JSON booleans; absent is false, a value that is not a boolean is `400 bad_request`, and a field the body does not declare is `400 unknown_field`). The order is: the factor guard (rule 6), run again here and not only at the start, so a secret staged while the account had no factor cannot be adopted once one appears; the body is read; when `disconnect_other_sessions` is true, a check that the change is a replacement (the session is `FactorVerified` and the account holds a TOTP), refused `400 bad_request` ("signing out other sessions applies only when you replace your authenticator app. Adding a second factor ends no other sessions.") before any attempt is spent or anything is written; the attempt is claimed (rule 12), so a wrong code costs one attempt, and a locked account answers `429 rate_limited` (rule 14); the staged secret and the code are checked; the secret is written (rule 8). A correct code also costs one attempt. Success clears the failure count (`ClearMFAFailures`) and answers `200` with `{"replaced", "sessions_ended", "caller_restricted"}`. `caller_restricted` is always false on this route: `SetSessionMFA` never sets it (only the own passkey removal, `RemoveOwnPasskey`, does), and a restricted caller is refused before the write by `liveCaller` (rule 8). (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) (src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentChange) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/server/handler_passkeys.go#factorChangeAnswer) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_ConfirmReChecksEvenWhenTheSessionSurvives) (test: backend/internal/server/handler_mfa_confirm_errors_test.go#TestMFAEnrollConfirm_SplitsMistakesFromFaults) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_FirstTOTP_EndsThePasswordOnlySessionKeepsSSO) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_ReplaceTOTP_BothBoxesEndTheOthersAndTheConnections) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_AnswersCarryNoSessionsRestricted) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_SessionsBoxOnAFirstFactorIs400AndNothingIsWritten) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_LaterTOTPAdd_SessionsBoxIs400AndNothingIsWritten) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_ANonBooleanBoxIs400) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
8. The confirmation writes the secret only if the session may replace a TOTP (`FactorVerified`), or the account
   holds no TOTP and no passkey at the moment of writing. The write takes the account row lock and checks
   the session epoch; a moved epoch is `401 session_ended` with nothing written. A confirm that loses to a rival enrolment answers `403 mfa_required`, with the guard's message. A bad code
   answers `400 invalid_code` ("invalid TOTP code"), and a missing staged secret `400 invalid_code` ("MFA enrollment not started"); both are checked after the attempt is claimed, so both cost one. Any other failure is a fault and goes to the shared error handler (`500` for a storage fault). Under the same lock the write then locks and
   decodes the account's session rows and refuses, with `401 session_ended` and nothing written, a
   caller whose own row is gone, does not decode, is restricted, or proved a factor the account no
   longer holds (`liveCaller`): the epoch alone cannot see a session ended by id. A first-factor write to an account that already holds a factor returns before `liveCaller` runs, so that case never reaches the caller check. (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/userstore/factor_change.go#liveCaller) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_CallerEndedInFlightWritesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_RestrictedCallerReplacesNothing) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) (test: backend/internal/server/handler_admin_reset_passkeys_test.go#TestEnrollConfirm_FirstEnrolmentLosesToARivalLandingAfterTheGuard) (test: backend/internal/server/handler_mfa_confirm_errors_test.go#TestMFAEnrollConfirm_SplitsMistakesFromFaults) (test: backend/internal/server/session_epoch_test.go#TestEpoch_AFirstSecondFactorFromAnEndedSessionIsRefused)
9. A rotation keeps the old secret until a new one is confirmed. An abandoned enrolment leaves the
   current authenticator working. (test: backend/internal/server/handler_mfa_reenrol_test.go#TestMFA_AbandonedEnrolmentLeavesTheCurrentAuthenticatorWorking) (test: backend/internal/server/handler_mfa_reenrol_test.go#TestMFA_ConfirmingCompletesTheRotation) (src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentChange) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm)
10. The first second factor (the account held none) ends, in the write's own transaction under the
    account's row lock, every other session of the account that is neither a single sign-on session
    (`ProvedWith` `sso`) nor proving a factor the account holds after the write (`auth.ProvesFactor`).
    The caller's own session stays, and a row whose payload does not decode is left alone. It moves no
    security epoch and ends no MCP connection: connections end only when the owner sets
    `disconnect_apps`, in the same transaction, with a `connections_revoked` entry of reason
    `owner_factor_change` naming the owner. When at least one session ended it writes
    `sessions_revoked_by_owner` with `{scope: "first_factor", count, caller_ended: false}`. A later add
    (a passkey-verified session adding the first TOTP) ends no session and writes no
    `sessions_revoked_by_owner` or `mfa_replaced` entry; `disconnect_apps` is the only thing that can
    end anything on a later add, and it then ends the connections as above. The answer's `sessions_ended` counts
    the sessions ended. (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/userstore/factor_change.go#endOnFactorChange) (src: backend/internal/domain/auth/session.go#ProvesFactor) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_FirstTOTP_EndsThePasswordOnlySessionKeepsSSO) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_FirstFactorSignsOutUnprovenSessions) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_FirstTOTP_AppsBoxEndsTheConnection) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestFirstSecondFactor_LeavesConnectionsAlone_AndALaterChangeEndsNoneEither) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_LaterTOTPAdd_EndsAndRestrictsNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_FirstFactor_WritesSessionsRevokedByOwnerFirstFactor) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
11. A session that proved a factor (a code, a passkey, or a provider's MFA assertion) may replace the TOTP. The confirm
    writes the new secret whatever it held before. A session that proved none can only write the first one.
    A replacement ends, in its transaction, every other session that is neither single sign-on nor proving
    a factor the account holds after the write: the sessions tied to the old secret's fingerprint, and the
    ones that proved nothing; a session that proved a passkey the account still holds stays. With
    `disconnect_other_sessions` it instead moves the account's security epoch on and ends every other
    session, and the caller is re-minted under the new epoch; that writes `sessions_revoked_by_owner` with
    `scope: "other"`. Every replacement writes `mfa_replaced` with `{sessions_ended}`, in the same
    transaction. (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/userstore/factor_change.go#signOutOthers) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_ProvingTheFactorAllowsRotation) (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_ASessionThatProvedNoFactorCannotReplaceOne) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_ReplaceTOTP_CallerProvedTheOldOne_DeletesTheTiedSession) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_Replace_EndsTiedAndUnprovenKeepsPasskeyProved) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_ReplaceTOTP_BothBoxesEndTheOthersAndTheConnections)
12. Every code that reaches the check is an attempt, on the verify route and on the enrolment confirm, which share one budget. `ClaimMFAAttempt` adds one to `mfa_failed_attempts` before the code is checked, in one `UPDATE`, so parallel requests take the numbers one by one. A correct code is counted too. A correct code that is accepted at verify clears the count in the statement that records its time step (`AcceptTOTPStep`, rule 16); a successful confirm clears it with `ClearMFAFailures`; a code refused as already used is counted and not cleared. The attempt that makes the fifth is still allowed to verify; the sixth is refused. A request refused before the claim spends nothing: a body that does not decode, an expired pending session (rule 20), the confirm's sessions-box refusal (rule 7), and a restricted session's passkey refusal (rule 28). (src: backend/internal/domain/user/service.go#Service.ClaimMFAAttempt) (src: backend/queries/users.sql:883) (test: backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_HoldsTheBudgetUnderConcurrentAttempts) (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable) (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_ClearedOnSuccess) (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_CodeEntry)
13. The fifth attempt since the count was last cleared sets `mfa_locked_until` to 15 minutes after that moment (`MFAMaxFailedAttempts` is 5, `MFALockDuration` is `15 * time.Minute`); when that fifth code is accepted, the accept clears the lock it set. The lock is fixed: attempts during the lock do not move the deadline, though the count keeps rising. A lock that has expired resets the count to one and clears the lock on the next attempt. (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (src: backend/internal/domain/user/service.go#MFALockDuration) (src: backend/queries/users.sql:883) (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable) (test: backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_TheLockExpiresAndDoesNotSlideAway) (spec: DESIGN.md, section "Rate limits (#621)")
    > [!question] DESIGN, "Rate limits (#621)", bullet "Not here.", reads in full: "The MFA failed-attempt count is on the user row with its own escalating lock. The sign-in tarpit's queue of waiting requests stays in memory: it is who is waiting in this process now, not a count. The attachment reputation lookup's daily budget stays in memory, a courtesy cap and not a control (see Reputation lookup)." The comment on `Server.loginLimiter` reads in full: "loginLimiter throttles password and signup attempts, keyed on the submitted email and the transport address respectively. TOTP attempts are NOT limited here: they are counted on the user row (user.ClaimMFAAttempt), a lock of its own with an escalating time, where this is a count in a one-minute window. Like every limiter below, it counts in the database (ratelimit.Store), so a restart does not clear it and N replicas share one budget (#621)." The code sets `MFALockDuration = 15 * time.Minute`, and the `ClaimMFAAttempt` statement sets every lock to `now()` plus that duration. See [[rate-limits]].
14. While the account is locked, the lock is checked before the code. A correct code during a lock answers
    `429 rate_limited` ("too many attempts; please wait and try again"). The lock lives in the database, so it survives a
    restart and is shared across replicas. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/respond.go#tooManyAttempts) (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable)
15. The TOTP check accepts a code from the current 30-second step and the step either side of it, tried in
    the order now, +1, -1, and reports the step it matched (`matchTOTPStep`, which calls `hotp.ValidateCustom`).
    The secret is 20 bytes, the code has six digits, and the hash is SHA-1. These are the defaults of the
    `pquerna/otp` library at v1.5.0. The sign-in check and the enrolment confirm both use it. (src: backend/internal/domain/user/totp.go#matchTOTPStep) (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentChange) (test: backend/internal/domain/user/totp_internal_test.go#TestMatchTOTPStep) (test: backend/internal/domain/user/totp_replay_test.go#TestConfirmMFAEnrollmentChange_RecordsTheStepItMatched)
16. A code is accepted once (S-21). The sign-in check records the step the code matched in `users.totp_last_step`, in the same `UPDATE` that clears the attempt count (`AcceptTOTPStep`). That `UPDATE` matches the row only while the account is not deleted, still has TOTP on (`mfa_enabled`), still holds the secret the code was checked against (compared by `mfa_fp`, because the stored secret is sealed), and this step is after the recorded one. A code whose step is at or before the recorded step is refused with `ErrMFACodeUsed`, and the handler answers `401 invalid_mfa_code` with the message "That code has already been used. Wait for your authenticator app to show a new code, then enter it." That refusal still costs the attempt, because rule 12 ran first. Once a step is accepted, that step and every earlier one are refused, while a later step in the window still passes. Two requests carrying the same code both validate, and the row update lets exactly one through. The enrolment confirm records its step too, so the code that enrolled the authenticator cannot be reused at sign-in. A rotation writes the new secret's step over the old one. Reset MFA sets it to NULL. (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/internal/database/userstore/userstore.go#Store.AcceptTOTPStep) (src: backend/queries/users.sql:860) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_AnEarlierStepAfterALaterOneIsRefused) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_TheNextStepIsAccepted) (test: backend/internal/domain/user/totp_replay_test.go#TestConfirmMFAEnrollmentChange_RecordsTheStepItMatched) (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce) (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_TheEnrolmentCodeCannotBeReused)
17. A correct code at sign-in (`POST /api/v1/auth/local/mfa/verify`) rewrites the session under a new id. It sets
    `MFAPassed` to the opposite of `PasskeyOwed`, sets `FactorVerified`, sets `ProvedWith` to `totp:` and the
    fingerprint of the secret the code was checked against, and sets `ProvedAt` to now. The epoch is unchanged. A
    session that still owes a passkey keeps its pending deadline; one that passes MFA has none. The answer is `204`.
    The route refuses an API key or OAuth client with `403 session_required`.
    A missing actor, or an actor with no account (a session that holds no user, which is what the OIDC login start and a passkey sign-in's challenge leave, and which the session middleware passes through as no actor at all), answers `401 unauthorized` ("not logged in"), and a wrong code, or an account with no TOTP, answers `401 invalid_mfa_code` ("invalid TOTP code"). (src: backend/internal/server/handler_auth.go#afterTOTPFields) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_auth.go#afterTOTPProof) (src: backend/internal/server/routes.go#Server.authRouter) (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_CodeEntry) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/server/handler_oidc_prelogin_session_test.go#TestMFAVerify_PreLoginSessionIsUnauthorized)
18. The verify route also works on a session that already passed MFA. A correct code then refreshes `ProvedAt`, which is a proof under C-02. (src: backend/internal/server/handler_auth.go#afterTOTPProof) (test: backend/internal/server/stepup_signin_test.go#TestReauth_MFAVerifyMidSessionRefreshesProvedAt) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
19. A TOTP confirm does not refresh `ProvedAt`. Enrolment carries the earlier proof. The caller is handed a new session (`reissueSession`, under the epoch the change left, with the same end) with `FactorVerified` and `ProvedWith` `totp:` and the new secret's fingerprint, and with `MFAPassed` unless it owes a passkey, so it keeps the access it had. If the caller's own row was ended between the write and the re-mint, the re-mint is refused `401 session_ended` and the factor stands. (test: backend/internal/server/session_epoch_test.go#TestEpoch_AFirstSecondFactorRecoveredBeforeTheRemintIsRefused) (src: backend/internal/server/handler_auth.go#afterTOTPEnrol) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_TOTPEnrolment) (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_EnrolmentNeverRefreshesIt)
20. A pending session's deadline is 5 minutes for a code (`MFACodeWindow`) and 15 minutes for enrolment (`MFAEnrolWindow`), set when the password is accepted, and the cookie and row get the same lifetime. Staging a secret does not extend it. An expired session, or a pending one with no deadline at all, carries no actor: the session middleware deletes its row, and verify answers `401` before any attempt is claimed. (src: backend/internal/domain/auth/session.go#PendingDeadline) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_LoginRecordsTheRightWindow) (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_Enrolment) (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_CodeEntry)
21. The administrator's Reset MFA clears the TOTP and every passkey, and ends every session and MCP connection of the account, in one transaction: the `ClearFactors` statement, then a second statement that deletes any connection approved while the first waited for the account's row, then a `connections_revoked` entry (reason `mfa_reset`) when any connection went. The transaction is retried on a deadlock. The statement also clears the TOTP failure count and the lock (rule 24). Afterwards it writes an `mfa_reset` entry with the actor, best effort (a failure is logged and the reset stands), detached from the request so a caller who hangs up cannot suppress it. An administrator who names their own account is refused with `409 own_account`, and a service-account target with `409 service_account`; both before anything is written. (src: backend/internal/domain/user/service.go#Service.ResetMFA) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (src: backend/queries/users.sql:760) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/handler_auth_hardening_test.go#TestAdminResetMFA) (test: backend/internal/server/handler_admin_users_audit_test.go#TestAdminResetMFA_WritesAnAuditEntryNamingTheAdmin) (test: backend/internal/server/handler_admin_users_audit_test.go#TestResetMFA_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected) (test: backend/internal/server/connection_lifecycle_http_test.go#TestDisableDeleteAndResets_DeleteConnections) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchRefusesEveryOtherField) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminUpdateUser_ResetMFAOnYourselfIsRefused) (test: backend/internal/server/handler_admin_reset_passkeys_test.go#TestAdminResetMFA_ClearsAPasskeyOnlyAccount)
22. Reset MFA on `PATCH /api/v1/admin/users/{id}` asks for fresh proof, through `RecentAuthOrRefuse`, when the body sets `reset_mfa` to true; `reset_mfa: false` asks for nothing. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_StepUp) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
23. The console command `server reset-factors <email>` trims and lowercases the address, finds the account by exact address (`GetByEmail`, which excludes deleted and service accounts, and finds a disabled one), and runs the same `ClearFactors` transaction as rule 21, with reason `mfa_reset` and no actor. It then writes an `mfa_reset` entry with no actor, provenance `cli`, and `{source: "cli", os_user, host, passkeys_removed, totp_cleared: true, sessions_revoked: true}`. The entry is best effort: a failure is logged, and the reset stands. (src: backend/cmd/server/resetfactors.go#resetFactors) (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_ClearsEveryFactorAndNothingElse) (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_WritesAnAuditEntryWithNoActorButNamingTheProcess) (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_RefusesAnAddressItCannotFind)
24. Reset factors does not touch the password or the must-change flag, and it does not re-enable a disabled account (that is the console `unlock`). (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_ClearsEveryFactorAndNothingElse) (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone)
    Reset MFA and reset-factors (rules 21 and 23) clear the TOTP failure count and the lock with the factors (S-34): `ClearFactors` sets `mfa_secret` to empty, `mfa_fp` to empty, `mfa_enabled` to false, `totp_last_step` to NULL, `mfa_failed_attempts` to 0, `mfa_locked_until` to NULL and `session_epoch` up by one on the user row. The count and the lock guard guesses against the secret the statement removes, and a kept lock would refuse the re-enrolment the reset exists for. The console `unlock` clears them too (`UnlockUser`); an accepted sign-in code clears the count (`AcceptTOTPStep`) and a successful enrolment confirm does (`ClearMFAFailures`). (src: backend/queries/users.sql:760) (src: backend/queries/users.sql:149) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) (test: backend/internal/database/userstore/factors_test.go#TestClearFactors) (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone) (test: backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo)
25. A sole administrator with no working factor, and no password change owed, signs in with the password alone, is
    shown the enrolment step, and can finish enrolling. Enrolment is outside `RequireMFA`. (test: backend/internal/server/sole_admin_self_recovery_test.go#TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
26. A wrong code, a used code, a refused enrolment confirm and a lock refusal write no audit entry and no log line:
    neither `handleMFAVerify` nor `handleMFAEnrollConfirm` logs or audits a refusal. The only entries the confirm
    leads to are the ones its write makes on success (rules 10 and 11). A fault is answered through the shared
    error handler, which logs it as an internal error. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm)
    > [!question] No test pins this.
27. A restricted session (see [[sessions-and-jwt]]) reaches the verify route through the cleanup gate. A
    correct code from the account's current secret records the current fingerprint, so the next load no
    longer restricts the session. A wrong code, or a code from a secret the account has replaced, leaves it
    restricted. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_OldSecretDoesNotEscape) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
28. In a role whose passkey requirement applies (`passkeyRequiredFor`, so not while passkeys are
    unavailable), a restricted session's code is refused `403 passkey_required` ("Your role requires a passkey. Verify with a passkey, or end the sessions that did not use MFA. If you no longer have your passkey, ask an administrator to remove it.") before the body is read
    and before an attempt is claimed, when the account holds a passkey. When the account holds none, the
    code is checked and counted as usual, and a correct one leaves the session owing a passkey
    (`OwingPasskeyAfterCode`): `MFAPassed` false, `FactorVerified`, `ProvedWith` `totp:<fp>`, `ProvedAt`
    now, `PasskeyOwed`, and a pending deadline of 15 minutes (`MFAEnrolWindow`) that never outlasts the
    15-minute recent-proof window. The answer is `200 {"passkey_enrollment_needed": true}`. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) (test: backend/internal/server/handler_passkey_required_restricted_test.go#TestPasskeyRequiredRole_ARestrictedSessionCannotLiftWithTOTPAlone) (test: backend/internal/server/handler_passkey_required_cleanup_enrol_test.go#TestPasskeyRequiredRole_RestrictedSessionWithOnlyTOTPVerifiesThenRegistersAKey) (test: backend/internal/domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode)
29. The TOTP secret is stored sealed: AES-256-GCM under a 32-byte key derived from `SESSION_SECRET` by HKDF-SHA-256 with the label "ghd secrets at rest v1" (`atrest.DeriveKey`, see [[secrets-and-crypto]]), with the associated data `users.mfa_secret/<account id>`, so a sealed value moved to another account does not open. `mfa_fp` is the fingerprint of the plaintext secret and is written in the same statement. A stored value that does not open reads as unset. The check then has no secret to verify against: the sign-in check refuses any code as `ErrMFAInvalidCode`, and the answer is `401 invalid_mfa_code`, so a code computed from the empty key does not pass. (src: backend/internal/database/userstore/totp_seal.go#revealMFA) (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (test: backend/internal/server/handler_mfa_unreadable_secret_test.go#TestMFA_UnreadableSecretRefusesTheEmptyKeyCode)
30. The `429` of a lock (rule 14, on the verify route and on the enrolment confirm) passes the whole of `MFALockDuration` to `tooManyAttempts`, not the time left in the lock, so it carries `Retry-After: 900`. (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm)
    > [!question] No test pins this.

## Edge cases

1. Five wrong codes, then a correct one: refused with `429` until the lock ends. (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable)
2. Four wrong codes, then a correct one: the code passes, no lock is in force, and the next four wrong codes are each `401`, not `429`, so the whole budget is back. (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_ClearedOnSuccess)
3. An API key tries to verify a code: `403 session_required`, and the owner's budget is not spent. (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget)
4. Two first-factor enrolments race: one writes, the other is refused, and the account holds one TOTP. (test: backend/internal/server/handler_admin_reset_passkeys_test.go#TestEnrollConfirm_FirstEnrolmentLosesToARivalLandingAfterTheGuard)
5. A passkey is registered while a TOTP confirm waits on the row. The confirm re-checks and writes nothing. (test: backend/internal/server/handler_mfa_confirm_passkey_race_test.go#TestMFA_ConfirmReChecksAgainstAPasskeyRegisteredAfterStaging)
6. A password-only session tries to replace an existing factor on a protected account: `403 mfa_required`. (test: backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_OptionalRole_AnOldSessionCannotReplaceTheFactorLater)
7. An administrator resets their own factor through the user page: `409 own_account`, and the account page is the way. (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminUpdateUser_ResetMFAOnYourselfIsRefused)
8. An abandoned enrolment leaves the account's current authenticator working. (test: backend/internal/server/handler_mfa_reenrol_test.go#TestMFA_AbandonedEnrolmentLeavesTheCurrentAuthenticatorWorking)
9. A session whose enrolment deadline has passed cannot finish enrolling. (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_Enrolment)
10. A holder signs in with the setting off: the sign-in still asks for the code, and the session cannot reach tickets until it answers. (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting)
11. A password-only session from before the account gained a TOTP by a write from elsewhere: restricted at its next request (`403 mfa_cleanup_required`), even with the setting off; a correct code restores it. (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHoldersPasswordSessionFromBeforeIsRestrictedOnce)
12. The sessions box on a first factor: `400`, the secret is not written and no session ends. (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_SessionsBoxOnAFirstFactorIs400AndNothingIsWritten)
13. A half-signed-in session (it owes a passkey) that proved the old TOTP, when the owner replaces it: the replacement ends that session, so it can neither stage nor confirm a secret (`401`), and the owner's secret stays. (test: backend/internal/server/handler_stale_proof_test.go#TestStaleProof_HalfSignedInSessionCannotReplaceAfterOwnerReplaces)
14. A code from the step a person has just used, sent again in the same 30-second step: `401 invalid_mfa_code` with "already been used", and the attempt is spent. (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce)

## Flows

```mermaid
stateDiagram-v2
    [*] --> NoTOTP
    NoTOTP --> StagedFirst: enroll start (secret in session only)
    StagedFirst --> NoTOTP: abandoned
    StagedFirst --> TOTP: confirm with a correct code (first factor, or a later add)
    TOTP --> StagedRotation: enroll start, needs FactorVerified
    StagedRotation --> TOTP: abandoned (the old secret stays) or confirmed (the new secret replaces it)
    TOTP --> Locked: fifth attempt with no accepted code
    Locked --> TOTP: 15 minutes pass
    TOTP --> NoTOTP: Reset MFA or reset-factors
```

The TOTP factor on an account. `NoTOTP` may still hold a passkey (then a confirm is a later add, rule 10). The staged secret lives in the session, so the account row changes only on a confirm or a reset. The lock is a column, not a session state, and a reset clears it with the factors (rule 24). (src: backend/internal/domain/user/service.go#Service.ClaimMFAAttempt) (src: backend/internal/domain/user/service.go#Service.ResetMFA)

```mermaid
sequenceDiagram
    participant B as Browser
    participant S as Server
    participant DB as Postgres
    B->>S: POST /auth/local/mfa/verify (code)
    S->>DB: ClaimMFAAttempt (count +1, lock on the fifth)
    alt locked, or count above five
        S-->>B: 429 rate_limited, Retry-After 15 min
    else allowed
        S->>S: matchTOTPStep against the decrypted mfa_secret
        alt wrong
            S-->>B: 401 invalid_mfa_code
        else right code
            S->>DB: AcceptTOTPStep (record step, clear count, match by mfa_fp)
            alt step already used, or the secret changed
                S-->>B: 401 invalid_mfa_code ("already been used")
            else accepted
                S->>S: rewrite session: new id, FactorVerified, ProvedWith totp, ProvedAt
                S-->>B: 204
            end
        end
    end
```

Sign-in code check. The attempt is charged before the code is compared. The step is recorded in the same statement that clears the count. The restricted-session branch of a passkey-required role (rule 28) is not drawn. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/queries/users.sql:883) (src: backend/queries/users.sql:860)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| POST | `/api/v1/auth/local/mfa/verify` | mfaVerify | the pending session, or a signed-in or restricted one (it is on the cleanup allow-list); `DenyMachineCredentials`; not behind `RequireMFA` |
| POST | `/api/v1/me/mfa/enroll` | mfaEnrollStart | a session of role admin, staff or user; `DenyMachineCredentials`; `RequirePasswordCurrent`; `RequireRecentAuth`; not behind `RequireMFA`; refused to a restricted session by the cleanup gate (`403 mfa_cleanup_required`) |
| POST | `/api/v1/me/mfa/enroll/confirm` | mfaEnrollConfirm | as enrol start |
| PATCH | `/api/v1/admin/users/{id}` with `reset_mfa: true` | updateUser | administrator, session only; the handler asks for fresh proof when `reset_mfa` is true |

The admin route is in [[users-and-user-management]]. The route matrix is [[route-map]]. The capability row for these routes is in [[capability-table]].

### MCP tools

None. No MCP tool enrols, confirms or verifies a factor.

### UI

`frontend/src/pages/LoginPage.tsx` (the code step), `frontend/src/pages/AccountPage.tsx` (enrol and confirm, and the Account-page step-up), `frontend/src/pages/admin/UserDetailPage.tsx` (Reset MFA), `frontend/src/pages/admin/settings/sections/MFASection.tsx` (the **Require a second step** toggle, the enforced roles, and the count of accounts that hold a factor, by role, from `GET /api/v1/admin/post-upgrade` `factor_holders`), `frontend/src/pages/MFACleanupPage.tsx` (the cleanup screen's code field). See [[fe-pages]].

## Configuration

| Key | Default | What it changes here |
|---|---|---|
| [[settings-keys#mfa_enabled]] | `false` | whether the enforced roles must enrol; it does not decide whether a holder is asked (rule 1) |
| [[settings-keys#mfa_enforced_roles]] | `[]` | roles that must enrol a factor at sign-in, while `mfa_enabled` is on; the PATCH refuses a role name it does not know unless it is already stored |
| [[settings-keys#passkey_required_roles]] | `[]` | roles that also count as enforced (see [[passkey-required-roles]]) |

No environment variable changes the TOTP behaviour. The lock and the window are constants. See [[env-vars]].

## Events and audit

| Entry | Entity | Actor | Written by |
|---|---|---|---|
| `mfa_reset` (`totp_cleared`, `passkeys_removed`, `sessions_revoked`) | user | the administrator, or none | `Service.ResetMFA`; best effort |
| `mfa_reset` (provenance `cli`) | user | none | `resetFactors`; best effort |
| `connections_revoked` (reason `owner_factor_change`) | user | the owner | the confirm's transaction, when `disconnect_apps` is set and at least one connection was deleted. Entries with reason `factor_enrolled` exist only from before 1.3.0's S1 change; no code writes them now |
| `sessions_revoked_by_owner` (`scope` `first_factor` or `other`, `count`, `caller_ended`) | user | the owner | the confirm's transaction, when a first factor ended a session or the sessions box was set (rules 10, 11) |
| `mfa_replaced` (`sessions_ended`) | user | the owner | the replacement's transaction (rule 11) |
| `connections_revoked` (reason `mfa_reset`) | user | the administrator, or none from the console | `userstore.Store.ClearFactors`, in the same transaction, when it removes connections |

A failed code and a lock write no audit entry (rule 26).

## Security notes

- The attempt budget is durable and per account. It is kept on the user row so a restart does not clear it. See [[adr-0011-rate-limits-in-database]].
- A leaked API key cannot spend the owner's budget, because the verify route refuses machine credentials (rule 17, edge 3).
- A password-only session cannot add or replace a factor on a protected account (rule 6). See [[threat-model]].
- The lock is time-based, so a locked person gets back in without an administrator. The same lock also stops the owner's correct code for 15 minutes.
- A TOTP secret is stored in `users.mfa_secret` sealed with AES-256-GCM under a key derived from `SESSION_SECRET` (rule 29). The column was plain text before 1.3.0 (src: backend/internal/database/migrations/000001_init.up.sql:16). Migration 000078 adds the key-check table and `mfa_fp` (filled from the plaintext secret, with a check that it is empty exactly when the secret is) and seals nothing; the server seals the plaintext rows at start (src: backend/internal/database/atreststore/open.go#Open). The `mfa_fp` column holds an unsealed fingerprint (the first 16 hex characters of the SHA-256 of the secret, rule 35 of [[sessions-and-jwt]]), so the database can match a session's proof without opening the secret. A reader of the database who holds `SESSION_SECRET` can open every secret.
- A shoulder-surfed code works once. After it is accepted, that step and every earlier one are refused (rule 16), and the owner's codes from later steps still work.
- The first factor moves no security epoch, and it ends a connection only when the owner sets `disconnect_apps` (rule 10). A request authenticated before the change and still in flight can complete after it where its writer does not re-check the session under the account's lock; DESIGN.md lists an API key creation as such a writer and accepts the gap. Connections approved before the first factor survive it unless the owner sets `disconnect_apps`. (spec: DESIGN.md, section "Restricted sessions and own factor changes")
- The console command works for anyone who can run it. The command needs the database and filesystem access that the operator already has (DESIGN, "reset-factors").

## Tests that pin it

- `backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable`: five wrong codes lock, a correct code is refused during the lock, the lock lives in the database.
- `backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_ASessionThatProvedNoFactorCannotReplaceOne`: a password-only session cannot replace a factor.
- `backend/internal/server/handler_mfa_factor_verified_test.go#TestMFA_FirstFactorSignsOutUnprovenSessions`: a first factor ends the session that signed in with the password alone, and the caller keeps working.
- `backend/internal/server/handler_factor_change_test.go#TestFactorChange_ReplaceTOTP_BothBoxesEndTheOthersAndTheConnections`: a replacement with both boxes ends every other session and the connections, and answers `caller_restricted: false`.
- `backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_TheLockExpiresAndDoesNotSlideAway`: the lock does not move while hammered, and an expired lock starts a fresh budget.
- `backend/internal/server/handler_mfa_reenrol_test.go#TestMFA_PasswordAloneCannotReEnrol`: re-enrolment needs the current authenticator.
- `backend/internal/server/handler_admin_reset_passkeys_test.go#TestEnrollConfirm_FirstEnrolmentLosesToARivalLandingAfterTheGuard`: a racing first enrolment loses.
- `backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_CodeEntry`: the code window, and an expired sign-in is refused.
- `backend/internal/server/sole_admin_self_recovery_test.go#TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor`: a sole administrator with no factor can recover.
- `backend/internal/server/handler_admin_reset_passkeys_test.go#TestAdminResetMFA_ClearsAPasskeyOnlyAccount`: Reset MFA clears passkeys as well as TOTP.
- `backend/cmd/server/resetfactors_test.go#TestResetFactors_ClearsEveryFactorAndNothingElse`: the console reset clears factors and nothing else.
- `backend/internal/server/respond_retryafter_test.go#TestTooManyAttempts_RetryAfterRoundsUpAndIsAtLeastOne`: `tooManyAttempts` turns 15 minutes into `Retry-After: 900`. It calls the helper directly; no test drives a locked verify or enrolment confirm and reads the header (rule 30).

## Rebuild checklist

- [ ] C1 tables listed and linked (`users`, `sessions`, `webauthn_credentials`)
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings keys and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit actions listed
- [ ] C7 UI pages named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs linked ([[adr-0010-fresh-proof-for-credentials]], [[adr-0011-rate-limits-in-database]])
- [ ] C10 open questions flagged
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] Feature-specific: the SecondStep table, with a holder asked whatever `mfa_enabled` says; the 20-byte secret and the TOTP parameters; the attempt budget of five and the 15-minute fixed lock; `FactorVerified` as the gate for replacement; the ending rule for a first factor and a replacement, and the two boxes; `ProvedWith` `totp:<fp>`; the restricted session's verify escape; the console reset.

## Open questions

The items that no test pins are marked with a callout in Rules (rules 26 and 30). The disagreement over an "escalating" lock is the callout under rule 13.
