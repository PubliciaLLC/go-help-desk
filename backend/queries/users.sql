-- name: CreateUser :execrows
-- No row means a unique index already holds the address (or an SSO subject).
-- ON CONFLICT, so that a taken address is an answer and not an error, which
-- would abort the transaction the create runs in.
INSERT INTO users (
    id,
    email,
    display_name,
    role,
    password_hash,
    mfa_secret,
    mfa_enabled,
    saml_subject,
    oidc_subject,
    created_at,
    updated_at,
    mfa_fp,
    saml_provider,
    oidc_provider,
    first_password_allowed
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT DO NOTHING;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1 AND deleted_at IS NULL;

-- name: GetUsersByIDs :many
SELECT * FROM users WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL;

-- name: GetServiceAccountNameByEmail :one
-- Only for go-help-desk unlock (#497), which must say WHY it refuses a service
-- account rather than report "no such account" (GetUserByEmail below hides
-- them on purpose). Returns the display name, which is the OAuth client's.
SELECT display_name FROM users WHERE email = lower($1) AND deleted_at IS NULL AND service_account;

-- name: GetUserByEmail :one
-- The lookup behind password login, OIDC adoption by address and password reset:
-- service accounts (#420) are simply not found, and a miss still spends the dummy
-- hash. The subject lookups below carry the same filter. Addresses are stored lower
-- case (migration 000090), so the parameter is lowered and the unique index serves
-- (TestServiceUser_LoginLookupsDoNotSeeIt, TestUserEmailDoors_LookupsUseTheIndex).
SELECT * FROM users WHERE email = lower($1) AND deleted_at IS NULL AND NOT service_account;

-- name: EmailIsTaken :one
-- Whether any row holds this address, INCLUDING a deleted one: the unique
-- constraint covers every row. Do not use GetUserByEmail for this, or a signup
-- for a deleted account's address fails only at the verification link.
SELECT EXISTS (SELECT 1 FROM users WHERE email = lower($1));

-- name: GetUserBySAMLSubject :one
SELECT * FROM users WHERE saml_provider = sqlc.arg('saml_provider') AND saml_subject = sqlc.arg('saml_subject') AND saml_subject != '' AND deleted_at IS NULL AND NOT service_account;

-- name: GetUserByOIDCSubject :one
SELECT * FROM users WHERE oidc_provider = sqlc.arg('oidc_provider') AND oidc_subject = sqlc.arg('oidc_subject') AND oidc_subject != '' AND deleted_at IS NULL AND NOT service_account;

-- name: EnableUser :exec
UPDATE users SET disabled = FALSE, updated_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: ListUsers :many
SELECT * FROM users WHERE deleted_at IS NULL AND disabled = FALSE AND NOT service_account ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: SetUserPasswordHash :one
-- The account holder's own change. Writes only the hash, never the whole row (that
-- undid a demotion or MFA reset made while bcrypt ran), and clears
-- must_change_password (#497). Compare-and-swap on verified_hash and session_epoch:
-- no row means one moved or the account is deleted. disconnect_apps also deletes
-- MCP connections. Returns the count and the new epoch
-- (TestEpoch_AnOwnPasswordChangeWritesOnlyOverWhatItProved).
WITH upd AS (
    UPDATE users
    SET password_hash = sqlc.arg(password_hash), must_change_password = false,
        first_password_allowed = false, temporary_password_expires_at = NULL,
        session_epoch = session_epoch + 1, updated_at = now()
    WHERE users.id = sqlc.arg(id) AND users.deleted_at IS NULL
      AND users.password_hash = sqlc.arg(verified_hash)
      AND users.session_epoch = sqlc.arg(session_epoch)
    RETURNING users.id, users.session_epoch
), ended AS (
    -- Every session of the account, the box ticked or not (the caller is given
    -- a new one): in this statement, so an approval queued behind it finds the
    -- session it came from gone.
    DELETE FROM sessions s USING upd WHERE s.user_id = upd.id RETURNING s.id
), connections AS (
    DELETE FROM oauth_grants g USING upd
    WHERE g.user_id = upd.id AND sqlc.arg(disconnect_apps)::bool
    RETURNING g.id
), pending AS (
    DELETE FROM oauth_authorization_requests r USING upd
    WHERE r.user_id = upd.id AND sqlc.arg(disconnect_apps)::bool
    RETURNING r.id
)
SELECT upd.id, upd.session_epoch, (SELECT count(*) FROM connections)::bigint AS connections_revoked FROM upd;

-- name: SetTemporaryPassword :execrows
-- The emailed password of a generate import (#876), written after the mail has
-- gone. Only while the account is still waiting for its first password, is live
-- and enabled, and still has the address the mail went to: anything else means
-- somebody has acted since, and theirs wins. The epoch does not move: there was
-- no password, so nothing to end.
UPDATE users
SET password_hash = sqlc.arg(password_hash), must_change_password = true,
    first_password_allowed = false,
    temporary_password_expires_at = sqlc.arg(expires_at)::timestamptz, updated_at = now()
WHERE id = sqlc.arg(id)
  AND first_password_allowed
  AND NOT disabled
  AND deleted_at IS NULL
  AND email = lower(sqlc.arg(sent_to));

-- name: UnlockUser :one
-- The account half of /app/server unlock (#497), in ClearFactors' transaction:
-- re-enable, clear the TOTP lockout, install the generated password and require
-- a change; also end MCP connections. No row for a deleted account. The sign-in
-- throttle only delays and ends within a minute, so it is not cleared.
WITH upd AS (
    UPDATE users
    SET disabled = false,
        mfa_failed_attempts = 0,
        mfa_locked_until = NULL,
        mfa_lock_count = 0,
        password_hash = $2,
        first_password_allowed = false,
        temporary_password_expires_at = NULL,
        must_change_password = true,
        session_epoch = session_epoch + 1,
        updated_at = now()
    WHERE users.id = $1 AND users.deleted_at IS NULL
    RETURNING users.id
), ended AS (
    -- Every session, in this statement: see DisableUserUnlessLastAdmin.
    DELETE FROM sessions s USING upd WHERE s.user_id = upd.id RETURNING s.id
), connections AS (
    -- MCP connections: see DisableUserUnlessLastAdmin.
    DELETE FROM oauth_grants g USING upd WHERE g.user_id = upd.id RETURNING g.id
), pending AS (
    DELETE FROM oauth_authorization_requests r USING upd WHERE r.user_id = upd.id RETURNING r.id
)
SELECT upd.id, (SELECT count(*) FROM connections)::bigint AS connections_revoked FROM upd;

-- name: RehashUserPassword :execrows
-- Sign-in upgrade of a hash made at a lower bcrypt cost (#453). The new hash
-- was computed from the old one's password, so it is written only while the
-- row still holds that old hash: a password changed during the ~250 ms of
-- hashing wins, and zero rows means exactly that. updated_at is left alone;
-- the account did not change.
UPDATE users
SET password_hash = $3
WHERE id = $1 AND password_hash = $2 AND deleted_at IS NULL;

-- name: SetUserMFA :exec
-- Writes only the TOTP secret, its fingerprint, whether it is enabled, and the
-- step the code that confirmed it matched (S-21). Same reason: the enrolment
-- confirmation read the whole row, checked a code, and wrote every column back
-- over whatever had happened in between.
UPDATE users
SET mfa_secret = $2, mfa_enabled = $3, mfa_fp = $4, totp_last_step = $5, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: SetUserMFASecret :execrows
-- Replaces only the stored secret, with the sealed value of the same plaintext.
-- The start-time seal (atreststore) uses it: it must not touch the fingerprint,
-- which was taken over the plaintext, nor the account's timestamps.
UPDATE users SET mfa_secret = $2 WHERE id = $1 AND mfa_secret <> '';

-- name: GetUserMFASecretsForUpdate :many
-- Every stored TOTP secret, under a row lock, for the start-time seal.
SELECT id, mfa_secret FROM users WHERE mfa_secret <> '' ORDER BY id FOR UPDATE;

-- name: GetUserMFASecretsPeek :many
-- The verdict of the start guard reads the stored TOTP secrets without a row
-- lock (atreststore.Check runs read-only).
SELECT id, mfa_secret FROM users WHERE mfa_secret <> '' ORDER BY id;

-- name: ClearUnreadableMFA :execrows
-- Adoption, for an account whose TOTP secret cannot be opened. The secret and its
-- fingerprint go together (users_mfa_fp_matches keeps them matched). The epoch
-- bump refuses the account's sessions from now on, as the other factor clears do.
UPDATE users
SET mfa_secret = '', mfa_fp = '', mfa_enabled = false, session_epoch = session_epoch + 1, updated_at = now()
WHERE id = $1 AND mfa_secret <> '';

-- name: SyncFederatedUser :exec
-- All a federated login may change on an account it recognises: address and name.
-- Do not write the whole row: a sign-in is triggered at will by the holder and would
-- write back a demotion or password reset made since the read.
UPDATE users
SET email = $2, display_name = $3, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: RevokeTemporaryPassword :one
-- A new address takes away an emailed temporary password not yet changed
-- (#876), with the account's sessions: it went to the old address. An account
-- with no single sign-on link goes back to waiting for its first password. Run
-- before the address is written, in the same transaction, after
-- LockUserForConnectionEnd: without the lock a password being stored at that
-- moment would not be seen. Returns no row when there was nothing to revoke.
WITH revoked AS (
    UPDATE users SET password_hash = '', temporary_password_expires_at = NULL, must_change_password = false,
        first_password_allowed = (saml_subject = '' AND oidc_subject = '' AND NOT service_account),
        session_epoch = session_epoch + 1
    WHERE users.id = sqlc.arg(id) AND users.deleted_at IS NULL
      AND users.temporary_password_expires_at IS NOT NULL AND users.email <> lower(sqlc.arg(new_email))
    RETURNING users.id, users.first_password_allowed
), ended AS (
    DELETE FROM sessions s USING revoked WHERE s.user_id = revoked.id RETURNING s.id
)
SELECT revoked.first_password_allowed FROM revoked;

-- name: UpdateUserProfile :execrows
-- Only the address and name an administrator edits. A whole-row write from an
-- earlier read reverted password changes, MFA enrolment and role changes. Renaming a
-- service user (#420) renames its OAuth client in the same statement
-- (TestUpdateProfile_WritesOnlyTheAddressAndTheName).
WITH renamed AS (
    UPDATE oauth_clients SET name = $3 WHERE user_id = $1
)
UPDATE users
SET email = $2, display_name = $3, updated_at = now()
WHERE users.id = $1 AND users.deleted_at IS NULL;

-- name: SetUserTheme :execrows
-- The person's own appearance choice (#709): light, dark or device.
-- Narrow for the reason SetUserEmailPreferences is: a whole-row write carries
-- an earlier read. updated_at is left alone; the account did not change.
UPDATE users SET theme = sqlc.arg('theme')
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- name: SetUserEmailPreferences :exec
-- The person's staff-email switches (#441, and the SLA-alerts switch of #670),
-- each changed only when given.
-- Narrow for the reason UpdateUserProfile is: a whole-row write carries an
-- earlier read, and must not be the way a choice made a moment ago is
-- put back. updated_at is left alone; the account itself did not change.
UPDATE users
SET email_notify_assigned = COALESCE(sqlc.narg('assigned'), email_notify_assigned),
    email_notify_activity = COALESCE(sqlc.narg('activity'), email_notify_activity),
    email_notify_group    = COALESCE(sqlc.narg('grp'), email_notify_group),
    email_notify_sla      = COALESCE(sqlc.narg('sla'), email_notify_sla)
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- name: ListAssignableStaff :many
-- The staff directory: id, name and whether work can be given to them (a flag, so a
-- disabled colleague is still named). Staff and admins, plus anyone who currently
-- holds a ticket. Do not widen to other requesters (#290), include service users
-- (#420), or add email, role or login state.
SELECT u.id, u.display_name,
       (u.disabled = FALSE AND u.role IN ('staff', 'admin')) AS assignable
FROM users u
WHERE u.deleted_at IS NULL
  AND NOT u.service_account
  AND (u.role IN ('staff', 'admin')
       OR u.id IN (SELECT assignee_user_id FROM tickets WHERE assignee_user_id IS NOT NULL))
ORDER BY u.display_name;

-- name: DisableUserUnlessLastAdmin :one
-- Disables a user unless no active administrator would remain, deleting their
-- keys and MCP connections in the same statement (C-03).
-- userstore.lifecycleWrite then sweeps both in the same transaction, for creates
-- that were in flight, and audits. The sweep works only because every create
-- path locks the user row (a key create reads it FOR SHARE), which this UPDATE
-- waits for.
--
-- Count and write in ONE statement, locking ALL active administrator rows (ORDER
-- BY id, so two of these cannot deadlock): split, or locking only the others,
-- racing removals left none (TestLastAdminGuard_SerialisesTwoRemovals).
-- can_sign_in (user.StrandedAdmins) only narrows the count. The target has its
-- own deleted_at IS NULL, not disabled.
--
-- BEFORE ADDING PASSWORDLESS SIGN-IN, READ THIS. This guard says nothing about
-- removing an administrator's last credential. That is safe only while a password is
-- always a way in (TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor). The
-- change that introduces passwordless adds the fourth case here and in
-- user.StrandedAdmins: docs/DESIGN.md (Authentication, Passkeys) and
-- .claude/CLAUDE.md (Recorded architecture decisions).
WITH admins AS (
    SELECT u.id AS admin_id FROM users u
    WHERE u.role = 'admin' AND u.deleted_at IS NULL AND u.disabled = FALSE
    ORDER BY u.id
    FOR UPDATE
), upd AS (
    UPDATE users AS t
    SET disabled = TRUE, session_epoch = t.session_epoch + 1, updated_at = now()
    WHERE t.id = sqlc.arg(id)
      AND t.deleted_at IS NULL
      AND (SELECT count(*) FROM admins WHERE admins.admin_id <> sqlc.arg(id)
           AND (sqlc.arg(id) <> ALL(sqlc.arg(can_sign_in)::uuid[])
                OR admins.admin_id = ANY(sqlc.arg(can_sign_in)::uuid[]))) > 0
    RETURNING t.id
), revoked AS (
    DELETE FROM api_keys k USING upd WHERE k.user_id = upd.id RETURNING k.id
), ended AS (
    -- Every session of the account, in this statement: an approval queued
    -- behind it on the account's row finds the session it came from gone (the
    -- approval checks), so no connection can be made after this change.
    DELETE FROM sessions s USING upd WHERE s.user_id = upd.id RETURNING s.id
), connections AS (
    -- MCP connections: the person approved "exactly your access"; this
    -- change (role, state, or how the account proves itself) ends them.
    DELETE FROM oauth_grants g USING upd WHERE g.user_id = upd.id RETURNING g.id
), pending AS (
    -- An approval whose code has not been spent must not become a token later.
    DELETE FROM oauth_authorization_requests r USING upd WHERE r.user_id = upd.id RETURNING r.id
)
SELECT upd.id, (SELECT count(*) FROM revoked)::bigint AS keys_revoked,
       (SELECT count(*) FROM connections)::bigint AS connections_revoked
FROM upd;

-- name: SoftDeleteUserUnlessLastAdmin :one
-- The same guard for deletion. See DisableUserUnlessLastAdmin.
--
-- Never a service user (#420): it goes when its OAuth client does, in
-- DeleteOAuthClient. Deleting it alone would leave the client listed and dead.
WITH admins AS (
    SELECT u.id AS admin_id FROM users u
    WHERE u.role = 'admin' AND u.deleted_at IS NULL AND u.disabled = FALSE
    ORDER BY u.id
    FOR UPDATE
), upd AS (
    UPDATE users AS t
    SET deleted_at = now(), session_epoch = t.session_epoch + 1, updated_at = now()
    WHERE t.id = sqlc.arg(id)
      AND t.deleted_at IS NULL
      AND NOT t.service_account
      AND (SELECT count(*) FROM admins WHERE admins.admin_id <> sqlc.arg(id)
           AND (sqlc.arg(id) <> ALL(sqlc.arg(can_sign_in)::uuid[])
                OR admins.admin_id = ANY(sqlc.arg(can_sign_in)::uuid[]))) > 0
    RETURNING t.id
), revoked AS (
    DELETE FROM api_keys k USING upd WHERE k.user_id = upd.id RETURNING k.id
), ended AS (
    -- Every session of the account, in this statement: an approval queued
    -- behind it on the account's row finds the session it came from gone (the
    -- approval checks), so no connection can be made after this change.
    DELETE FROM sessions s USING upd WHERE s.user_id = upd.id RETURNING s.id
), connections AS (
    -- MCP connections: the person approved "exactly your access"; this
    -- change (role, state, or how the account proves itself) ends them.
    DELETE FROM oauth_grants g USING upd WHERE g.user_id = upd.id RETURNING g.id
), pending AS (
    -- An approval whose code has not been spent must not become a token later.
    DELETE FROM oauth_authorization_requests r USING upd WHERE r.user_id = upd.id RETURNING r.id
)
SELECT upd.id, (SELECT count(*) FROM revoked)::bigint AS keys_revoked,
       (SELECT count(*) FROM connections)::bigint AS connections_revoked
FROM upd;

-- name: SetUserRoleUnlessLastAdmin :one
-- The DisableUserUnlessLastAdmin guard for a role change. Deletes every key with a
-- scope outside keep_scopes (auth.KeyCeiling of the new role; empty deletes all).
-- A key with no scopes stays. RevokeAPIKeysOutsideScopes is the sweep (C-03).
-- The same role is not a change: no session or connection ends, out-of-ceiling keys
-- still go. No row if another request set it first: a no-op, not a refusal
-- (TestSetRole_DemotionRevokesKeysOutsideTheRole, TestRoleChange_ToTheSameRoleIsANoOp).
WITH admins AS (
    SELECT u.id AS admin_id FROM users u
    WHERE u.role = 'admin' AND u.deleted_at IS NULL AND u.disabled = FALSE
    ORDER BY u.id
    FOR UPDATE
), upd AS (
    UPDATE users AS t
    -- domain_exempt = FALSE: only an administrator can be exempt from the
    -- allowed-domain list (users_domain_exempt_admin_only), and a later
    -- promotion starts without it. Without this the CHECK would refuse a demotion.
    SET role = sqlc.arg(role), domain_exempt = FALSE, session_epoch = t.session_epoch + 1, updated_at = now()
    WHERE t.id = sqlc.arg(id)
      AND t.deleted_at IS NULL
      -- Only a change. Here and not only in the handler's earlier read: a
      -- second identical request that waited for this row re-checks it after
      -- the first commits, finds the role already set, and changes nothing.
      AND t.role IS DISTINCT FROM sqlc.arg(role)
      AND (sqlc.arg(role) = 'admin' OR (SELECT count(*) FROM admins WHERE admins.admin_id <> sqlc.arg(id)
           AND (sqlc.arg(id) <> ALL(sqlc.arg(can_sign_in)::uuid[])
                OR admins.admin_id = ANY(sqlc.arg(can_sign_in)::uuid[]))) > 0)
    RETURNING t.id
), held AS (
    -- The account already holds the role (as this statement sees it): nothing
    -- changes and nothing ends, but a key outside the role's ceiling still goes.
    SELECT u.id FROM users u
    WHERE u.id = sqlc.arg(id) AND u.deleted_at IS NULL AND u.role = sqlc.arg(role)
), target AS (
    SELECT upd.id FROM upd UNION ALL SELECT held.id FROM held
), revoked AS (
    DELETE FROM api_keys k
    USING target
    WHERE k.user_id = target.id
      AND (cardinality(sqlc.arg(keep_scopes)::text[]) = 0
           OR NOT (k.scopes <@ sqlc.arg(keep_scopes)::text[]))
    RETURNING k.id
), ended AS (
    -- Every session of the account, in this statement: an approval queued
    -- behind it on the account's row finds the session it came from gone (the
    -- approval checks), so no connection can be made after this change.
    DELETE FROM sessions s USING upd WHERE s.user_id = upd.id RETURNING s.id
), connections AS (
    -- MCP connections: the person approved "exactly your access"; this
    -- change (role, state, or how the account proves itself) ends them.
    DELETE FROM oauth_grants g USING upd WHERE g.user_id = upd.id RETURNING g.id
), pending AS (
    -- An approval whose code has not been spent must not become a token later.
    DELETE FROM oauth_authorization_requests r USING upd WHERE r.user_id = upd.id RETURNING r.id
), prior AS (
    -- The role the account held when this statement began. A plain read: it
    -- takes no lock, so the lock order above is unchanged. The statement's
    -- snapshot is what it is, so two role changes racing on one account can
    -- leave this one behind; the entry records what this statement saw.
    SELECT u.role AS role, u.domain_exempt AS domain_exempt FROM users u WHERE u.id = sqlc.arg(id)
), granted AS (
    -- The copy rows that name the account and hold a staff grant: the rows a
    -- crossing of the staff line moves (T4). Counts only.
    SELECT count(*)::bigint AS n FROM ticket_ccs c
    WHERE c.user_id = sqlc.arg(id) AND c.staff_grant
)
SELECT target.id, (SELECT count(*) FROM revoked)::bigint AS keys_revoked,
       (SELECT count(*) FROM connections)::bigint AS connections_revoked,
       EXISTS (SELECT 1 FROM upd) AS role_changed,
       (SELECT role FROM prior) AS role_before,
       (SELECT domain_exempt FROM prior) AS exempt_before,
       (SELECT n FROM granted) AS granted_rows
FROM target;

-- name: SetDomainExemption :one
-- Sets the allowed-domain exemption of a live administrator. No row when the
-- account is not a live administrator or already holds the value: the service
-- reads the account to say which. No session ends and the epoch does not move:
-- the list is asked at sign-in. The role test duplicates the CHECK so the
-- answer is "no row", not a constraint error.
UPDATE users
SET domain_exempt = sqlc.arg(exempt), updated_at = now()
WHERE id = sqlc.arg(id)
  AND deleted_at IS NULL
  AND role = 'admin'
  AND domain_exempt IS DISTINCT FROM sqlc.arg(exempt)
RETURNING id;

-- name: RevokeAPIKeysOutsideScopes :execrows
-- Step 2 of SetUserRoleUnlessLastAdmin: the keys of the account that hold a
-- scope outside keep_scopes (all of them when it is empty), as that statement's
-- own CTE deletes them, but with the snapshot of a statement that starts after
-- the account's row is held. See DisableUserUnlessLastAdmin. Returns how many.
DELETE FROM api_keys k
WHERE k.user_id = sqlc.arg(user_id)
  AND (cardinality(sqlc.arg(keep_scopes)::text[]) = 0
       OR NOT (k.scopes <@ sqlc.arg(keep_scopes)::text[]));

-- name: CountOtherActiveAdmins :one
-- How many administrators would remain if $1 stopped being one. The last one must
-- not be removable: setup does not reopen, so there would be no way in.
SELECT COUNT(*) FROM users
WHERE role = 'admin'
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND id <> $1;

-- name: ListActiveAdmins :many
-- Every active administrator, in full — not a count, because #300's guard has
-- to know WHICH of them still has a way to authenticate after an SSO
-- settings change, not just how many there are. See handler_admin_sso_guard.go.
SELECT * FROM users
WHERE role = 'admin'
  AND deleted_at IS NULL
  AND disabled = FALSE;

-- name: CountAllUsers :one
-- Every row, disabled and soft-deleted included. It gates /setup, which must stay
-- closed for good: a count of live accounts reaches zero when the sole
-- administrator removes themselves, and anyone could then claim the instance.
-- Nothing hard-deletes a user.
SELECT COUNT(*) FROM users;

-- name: GetUserByIDAdmin :one
SELECT * FROM users WHERE id = $1;

-- name: SearchUsersAdmin :many
-- The paged admin list (#449). role = '' means any role; q is already
-- LIKE-escaped by the caller (backslash is the escape character), and an empty
-- q matches everyone. id breaks created_at ties so a page boundary never
-- repeats or drops an account.
SELECT * FROM users
WHERE deleted_at IS NULL
  AND (sqlc.arg(role)::text = '' OR role = sqlc.arg(role)::text)
  AND (sqlc.narg(service_account)::boolean IS NULL OR service_account = sqlc.narg(service_account)::boolean)
  AND (sqlc.narg(disabled)::boolean IS NULL OR disabled = sqlc.narg(disabled)::boolean)
  AND (sqlc.arg(q)::text = ''
       OR email ILIKE '%' || sqlc.arg(q)::text || '%'
       OR display_name ILIKE '%' || sqlc.arg(q)::text || '%')
ORDER BY created_at DESC, id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountSearchUsersAdmin :one
SELECT count(*) FROM users
WHERE deleted_at IS NULL
  AND (sqlc.arg(role)::text = '' OR role = sqlc.arg(role)::text)
  AND (sqlc.narg(service_account)::boolean IS NULL OR service_account = sqlc.narg(service_account)::boolean)
  AND (sqlc.narg(disabled)::boolean IS NULL OR disabled = sqlc.narg(disabled)::boolean)
  AND (sqlc.arg(q)::text = ''
       OR email ILIKE '%' || sqlc.arg(q)::text || '%'
       OR display_name ILIKE '%' || sqlc.arg(q)::text || '%');

-- name: LookupRequesters :many
-- The requester picker (#444): at most ten accounts whose name or address contains
-- q (already LIKE-escaped, backslash). Disabled, deleted and service accounts are
-- excluded here so the read stays bounded. display_name, id is a total order
-- (TestLookupRequesters_OneQueryTenEnabledAccounts).
SELECT * FROM users
WHERE deleted_at IS NULL
  AND disabled = FALSE
  AND NOT service_account
  AND (email ILIKE '%' || sqlc.arg(q)::text || '%'
       OR display_name ILIKE '%' || sqlc.arg(q)::text || '%')
ORDER BY display_name, id
LIMIT 10;

-- name: LookupRequesterByID :one
-- The same lookup by id (the ticket list's requester chip after a reload).
-- Carries the same three exclusions as LookupRequesters, in the query, so an
-- id that names a disabled, deleted or service account is no different from
-- one that names nobody.
SELECT * FROM users
WHERE id = $1
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND NOT service_account;

-- name: LookupRequesterByEmail :one
-- The picker's rule for a typed address (owner, 1.3.0): a deleted, disabled or
-- service account is not one to file for, so the address is a guest's. Addresses are
-- lower case and unique (migration 000090), so at most one row
-- (TestLookupRequesterByEmail_ExcludesWhatTheSearchExcludes).
SELECT * FROM users
WHERE email = lower(sqlc.arg(email)) AND deleted_at IS NULL AND disabled = FALSE AND NOT service_account;

-- name: SetFirstUserMFA :execrows
-- First enrolment only: writes only if the account still has no TOTP (#338). A
-- concurrent UPDATE re-evaluates this WHERE, so exactly one confirm wins
-- (TestConfirmFirstMFAEnrollment_OnlyOneConcurrentConfirmWins); zero rows means
-- someone else enrolled. Rotation uses SetUserMFA. The step is the one the code
-- matched (S-21).
UPDATE users
SET mfa_secret = $2, mfa_fp = $3, mfa_enabled = true, totp_last_step = sqlc.arg(totp_last_step)::bigint, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL AND NOT mfa_enabled;

-- name: LockUserForFactorWrite :one
-- Every factor a session writes takes this row lock (#617), then asks "any factor?"
-- in a NEW statement: a waiting statement keeps its old snapshot, so do not fold
-- the two together. Lock order is users then credentials, as ClearFactors. current
-- is false if a recovery moved the epoch, so an in-flight request writes nothing; no
-- row for a deleted account (TestFactorWrite_QueuedBehindAnMFAResetWritesNothing,
-- TestFirstFactor_PasskeyLosesToATOTPCommittedWhileItWaited).
SELECT session_epoch = sqlc.arg(session_epoch)::bigint AS current
FROM users WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: LockUserForCredentialWrite :one
-- For a credential a session mints that is not a factor (an OAuth client or
-- secret): is the session's epoch still current? FOR SHARE on purpose: FOR KEY
-- SHARE does not wait for an epoch UPDATE, and FOR UPDATE would block audit entries
-- naming the account. Take it first, user rows before credential rows. No row for a
-- deleted account
-- (TestEpoch_AnOAuthClientSecretMintedFromASessionEndedInFlightIsNotWritten).
SELECT session_epoch = sqlc.arg(session_epoch)::bigint AS current
FROM users WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR SHARE;

-- name: ClearFactors :one
-- Clears EVERY second factor (TOTP and passkeys, #307) and ends every session, in
-- one statement: a partial reset left live MFA-passed sessions that could register a
-- factor. Also clears the TOTP failure count and lock, which would block
-- re-enrolment (S-34). Works on a disabled or deleted account. Returns users matched
-- and passkeys removed (TestClearFactors).
WITH gone AS (
    DELETE FROM webauthn_credentials WHERE webauthn_credentials.user_id = $1 RETURNING webauthn_credentials.id
), ended AS (
    DELETE FROM sessions WHERE sessions.user_id = $1 RETURNING sessions.id
), cleared AS (
    UPDATE users
    SET mfa_secret = '', mfa_fp = '', mfa_enabled = false, totp_last_step = NULL, mfa_failed_attempts = 0, mfa_locked_until = NULL, mfa_lock_count = 0, session_epoch = session_epoch + 1, updated_at = now()
    WHERE id = $1
    RETURNING id
), connections AS (
    -- MCP connections: see DisableUserUnlessLastAdmin. Recovery ends
    -- them, so an attacker who held the account briefly cannot keep a
    -- 90-day connection through the owner's reset.
    DELETE FROM oauth_grants g USING cleared WHERE g.user_id = cleared.id RETURNING g.id
), pending AS (
    DELETE FROM oauth_authorization_requests r USING cleared WHERE r.user_id = cleared.id RETURNING r.id
)
SELECT
    (SELECT count(*) FROM cleared)::int AS users_cleared,
    (SELECT count(*) FROM gone)::int    AS passkeys_removed,
    (SELECT count(*) FROM connections)::bigint AS connections_revoked;

-- name: AdminSetPassword :one
-- Returns a row only when an account matched: a nonexistent id otherwise
-- reports success (204, no error) and still writes an audit entry. Ends the account's MCP connections in the same statement.
-- Sets must_change_password: a password an administrator chose is known to the
-- administrator, so the account must change it at its next sign-in.
WITH upd AS (
    UPDATE users SET password_hash = $2, first_password_allowed = false, temporary_password_expires_at = NULL, must_change_password = true, session_epoch = session_epoch + 1, updated_at = now()
    WHERE users.id = $1 AND users.deleted_at IS NULL
    RETURNING users.id
), ended AS (
    -- Every session, in this statement: see DisableUserUnlessLastAdmin.
    DELETE FROM sessions s USING upd WHERE s.user_id = upd.id RETURNING s.id
), connections AS (
    -- MCP connections: see DisableUserUnlessLastAdmin.
    DELETE FROM oauth_grants g USING upd WHERE g.user_id = upd.id RETURNING g.id
), pending AS (
    DELETE FROM oauth_authorization_requests r USING upd WHERE r.user_id = upd.id RETURNING r.id
)
SELECT upd.id, (SELECT count(*) FROM connections)::bigint AS connections_revoked FROM upd;

-- name: BumpSessionEpoch :one
-- Moves the account's security epoch on, and nothing else. Used by a factor
-- change that signs out the owner's other sessions: the caller's own session is
-- kept and re-minted by the handler under the epoch returned here, the others
-- are deleted by id (DeleteSessionsByID) under the same lock.
UPDATE users SET session_epoch = session_epoch + 1
WHERE users.id = $1
RETURNING session_epoch;

-- name: LockUserForConnectionEnd :exec
-- First statement of a change that ends an account's MCP connections without
-- updating the account's row (RemoveUserPasskey): the same lock as an approval
-- (LockUserForGrant, FOR NO KEY UPDATE), so the two are ordered, and the
-- statement that follows sees every approval committed before it. Matches no row
-- for an unknown id, which is not an error.
SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE;

-- name: DeleteUserConnections :one
-- Step 2 for every statement above that ends an account's MCP connections,
-- run in the same transaction after it. The statement's own CTEs share its
-- snapshot, so a connection approved while it waited for the account's row
-- (LockUserForGrant holds that row) is not in it; this one starts after the
-- row is held, so after that approval has committed, and sees it.
WITH connections AS (
    DELETE FROM oauth_grants g WHERE g.user_id = $1 RETURNING g.id
), pending AS (
    DELETE FROM oauth_authorization_requests r WHERE r.user_id = $1 RETURNING r.id
)
SELECT (SELECT count(*) FROM connections)::bigint AS connections_revoked;

-- name: AcceptTOTPStep :execrows
-- Accepts a TOTP code (S-21): records its step and clears the attempt count, only if
-- the account still holds the enabled secret checked (by mfa_fp, since the stored
-- secret is sealed) and the step is newer. Zero rows: already used, reset or
-- rotated. Of two concurrent requests exactly one matches
-- (TestAcceptTOTPStep_OnlyOneOfTwoConcurrentAcceptsWins).
UPDATE users
SET totp_last_step = sqlc.arg(step)::bigint,
    mfa_failed_attempts = 0,
    mfa_locked_until = NULL,
    mfa_lock_count = 0,
    updated_at = now()
WHERE id = sqlc.arg(id)
  AND deleted_at IS NULL
  AND mfa_enabled
  AND mfa_fp = sqlc.arg(fp)
  AND (totp_last_step IS NULL OR totp_last_step < sqlc.arg(step)::bigint);

-- name: ClaimMFAAttempt :one
-- Spends one TOTP attempt BEFORE the code is checked, in one UPDATE so parallel
-- requests serialise. Still locked: count rises, deadline does NOT move.
-- Expired: reset to one. Otherwise count, and lock at the budget, each lock
-- twice the last up to max_lock_seconds; mfa_lock_count is the locks since a
-- correct code; an expired lock does not clear it.
-- (TestClaimMFAAttempt_HoldsTheBudgetUnderConcurrentAttempts,
-- TestClaimMFAAttempt_TheLockExpiresAndDoesNotSlideAway).
UPDATE users
SET mfa_failed_attempts = CASE
        WHEN mfa_locked_until IS NOT NULL AND mfa_locked_until <= now() THEN 1
        ELSE mfa_failed_attempts + 1
    END,
    mfa_locked_until = CASE
        WHEN mfa_locked_until IS NOT NULL AND mfa_locked_until <= now() THEN NULL
        WHEN mfa_locked_until IS NOT NULL THEN mfa_locked_until
        WHEN mfa_failed_attempts + 1 >= sqlc.arg(max_attempts)::int
            THEN now() + make_interval(secs => LEAST(
                sqlc.arg(lock_seconds)::int * (1 << LEAST(mfa_lock_count, 10)),
                sqlc.arg(max_lock_seconds)::int))
        ELSE mfa_locked_until
    END,
    mfa_lock_count = CASE
        WHEN mfa_locked_until IS NULL AND mfa_failed_attempts + 1 >= sqlc.arg(max_attempts)::int
            THEN mfa_lock_count + 1
        ELSE mfa_lock_count
    END,
    updated_at = now()
WHERE id = $1
RETURNING mfa_failed_attempts, mfa_locked_until;

-- name: ClearMFAFailures :exec
-- Called after a correct code. NIST SP 800-63B has the verifier disregard
-- prior failed attempts once the user authenticates successfully.
UPDATE users
SET mfa_failed_attempts = 0, mfa_locked_until = NULL, mfa_lock_count = 0, updated_at = now()
WHERE id = $1;

-- name: AdoptUserByOIDCSubject :one
-- Binds an OIDC subject to a local account found by address. The takeover rule
-- (user.linkRefusal) is asked again at the write: same address, live, enabled, not
-- admin or service account, no subject yet. Keep it in step with
-- LinkLocalUserToSAMLSubject (TestLinkWritesAskTheSameRules). Writes only the
-- subject and name, and ends any right to choose a first password; an empty
-- name keeps the stored one.
UPDATE users
SET oidc_provider = sqlc.arg('oidc_provider'),
    oidc_subject = sqlc.arg('oidc_subject'),
    first_password_allowed = false,
    display_name = COALESCE(sqlc.narg('display_name'), display_name),
    updated_at   = now()
WHERE id = sqlc.arg('id')
  AND email = lower(sqlc.arg('email'))
  AND saml_subject = ''
  AND oidc_subject = ''
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND role <> 'admin'
  AND NOT service_account
RETURNING id;

-- name: GetUserByEmailAnyState :one
-- The row holding this address whatever it is, deleted or service account
-- included: SAML sign-in needs to know which holds it. Lower-cased and unique over
-- every row (migration 000090), so at most one.
SELECT * FROM users WHERE email = lower($1);

-- name: RelinkSAMLSubject :one
-- Replaces the SAML subject of a SAML-created account on a new NameID. Conditions
-- are re-asked at the write, and only the provider that holds the link may. Writes
-- subject and name only; an empty name keeps the stored one
-- (TestSAMLSignIn_NewSubjectSameAddressRelinks).
UPDATE users
SET saml_subject = sqlc.arg('saml_subject'),
    display_name = COALESCE(sqlc.narg('display_name'), display_name),
    updated_at   = now()
WHERE id = sqlc.arg('id')
  AND saml_subject <> ''
  AND saml_provider = sqlc.arg('saml_provider')
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND NOT service_account
RETURNING *;

-- name: RelinkSAMLSubjectFrom :one
-- The relink an administrator confirms with a password (DESIGN: SAML, step 2):
-- RelinkSAMLSubject plus a compare-and-swap on the subject held at the prompt,
-- so a stale prompt writes nothing (TestRelinkSAMLSubjectFrom). No other
-- account, deleted included, may hold the new subject. Writes subject and name
-- only.
UPDATE users
SET saml_subject = sqlc.arg('saml_subject'),
    display_name = COALESCE(sqlc.narg('display_name'), display_name),
    updated_at   = now()
WHERE users.id = sqlc.arg('id')
  AND users.saml_provider = sqlc.arg('saml_provider')
  AND users.saml_subject = sqlc.arg('old_subject')
  AND saml_subject <> ''
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND NOT service_account
  AND NOT EXISTS (
        SELECT 1 FROM users o
        WHERE o.saml_provider = sqlc.arg('saml_provider') AND o.saml_subject = sqlc.arg('saml_subject') AND o.id <> sqlc.arg('id'))
RETURNING *;

-- name: LinkLocalUserToSAMLSubject :one
-- Links a SAML subject to a live local account at first SAML sign-in (DESIGN: SAML,
-- step 5). Rules re-asked at the write: same address, enabled, not admin or service
-- account, no SAML or OIDC subject. Writes subject and name, and ends any right to
-- choose a first password: password, MFA, passkeys, role and epoch are untouched
-- (TestLinkWritesAskTheSameRules, TestSAMLSignIn_LinkReasksTheRulesAtTheWrite).
UPDATE users
SET saml_provider = sqlc.arg('saml_provider'),
    saml_subject = sqlc.arg('saml_subject'),
    first_password_allowed = false,
    display_name = COALESCE(sqlc.narg('display_name'), display_name),
    updated_at   = now()
WHERE id = sqlc.arg('id')
  AND email = lower(sqlc.arg('email'))
  AND saml_subject = ''
  AND oidc_subject = ''
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND role <> 'admin'
  AND NOT service_account
RETURNING *;

-- name: ClearSSOBinding :one
-- Clears both SSO subjects of a live account so the next sign-in relinks by
-- address, and returns which were there for the audit. Nothing else changes. Not
-- for an administrator with no password: it is their only way in and admins are
-- never linked; asked in the statement so it holds under a race. No row:
-- missing, deleted or refused.
UPDATE users u
SET saml_subject = '', oidc_subject = '', saml_provider = '', oidc_provider = '', updated_at = now()
FROM (SELECT o.id, o.saml_subject, o.oidc_subject FROM users o WHERE o.id = sqlc.arg('id') FOR UPDATE) old
WHERE u.id = old.id
  AND u.deleted_at IS NULL
  AND NOT (u.role = 'admin' AND u.password_hash = '')
RETURNING (old.saml_subject <> '')::boolean AS had_saml, (old.oidc_subject <> '')::boolean AS had_oidc;

-- name: NameSAMLProvider :execrows
-- Gives the links made under a metadata source (migration 000095) the entity ID
-- that source turned out to hold. Run whenever SAML loads; it finds nothing to
-- change after the first time, except a live link whose subject another live
-- account already holds at the entity ID. That one keeps the source's name, so
-- it is listed with the other links and can be cleared.
UPDATE users u SET saml_provider = sqlc.arg('entity_id')
WHERE u.saml_subject <> '' AND u.saml_provider = sqlc.arg('source')
  AND (u.deleted_at IS NOT NULL
       OR NOT EXISTS (SELECT 1 FROM users o
                      WHERE o.saml_provider = sqlc.arg('entity_id') AND o.saml_subject = u.saml_subject
                        AND o.deleted_at IS NULL));

-- name: ClearSAMLLinks :many
-- An administrator unlinks everybody linked at a provider that is no longer used.
-- An administrator with no password is left (see ClearSSOBinding), and so is a
-- deleted account, whose link says which provider created it. Returns whose went.
UPDATE users SET saml_subject = '', saml_provider = '', updated_at = now()
WHERE saml_subject <> '' AND saml_provider = sqlc.arg('provider')::text
  AND deleted_at IS NULL
  AND NOT (role = 'admin' AND password_hash = '')
RETURNING id;

-- name: ClearOIDCLinks :many
-- ClearSAMLLinks for OIDC.
UPDATE users SET oidc_subject = '', oidc_provider = '', updated_at = now()
WHERE oidc_subject <> '' AND oidc_provider = sqlc.arg('provider')::text
  AND deleted_at IS NULL
  AND NOT (role = 'admin' AND password_hash = '')
RETURNING id;

-- name: ListSAMLLinkedWithoutPassword :many
-- Whom ClearSAMLLinks leaves.
SELECT * FROM users
WHERE saml_subject <> '' AND saml_provider = sqlc.arg('provider')::text
  AND deleted_at IS NULL AND role = 'admin' AND password_hash = ''
ORDER BY email;

-- name: ListOIDCLinkedWithoutPassword :many
-- Whom ClearOIDCLinks leaves.
SELECT * FROM users
WHERE oidc_subject <> '' AND oidc_provider = sqlc.arg('provider')::text
  AND deleted_at IS NULL AND role = 'admin' AND password_hash = ''
ORDER BY email;

-- name: ListSSOLinks :many
-- How many people are linked, by protocol and provider. A disabled account is
-- counted: it can be enabled again.
SELECT 'saml'::text AS protocol, saml_provider AS provider, count(*) AS accounts
FROM users WHERE saml_subject <> '' AND deleted_at IS NULL GROUP BY saml_provider
UNION ALL
SELECT 'oidc'::text, oidc_provider, count(*)
FROM users WHERE oidc_subject <> '' AND deleted_at IS NULL GROUP BY oidc_provider
ORDER BY 1, 3 DESC, 2;

-- name: KeepSAMLLinks :execrows
-- An administrator says provider old is now called new: its links follow. A
-- subject somebody already holds at the new name stays where it was.
UPDATE users u SET saml_provider = sqlc.arg('new_provider')
WHERE u.saml_subject <> '' AND u.saml_provider = sqlc.arg('old_provider')
  AND NOT EXISTS (SELECT 1 FROM users o
                  WHERE o.saml_provider = sqlc.arg('new_provider') AND o.saml_subject = u.saml_subject);

-- name: KeepOIDCLinks :execrows
-- KeepSAMLLinks for OIDC.
UPDATE users u SET oidc_provider = sqlc.arg('new_provider')
WHERE u.oidc_subject <> '' AND u.oidc_provider = sqlc.arg('old_provider')
  AND NOT EXISTS (SELECT 1 FROM users o
                  WHERE o.oidc_provider = sqlc.arg('new_provider') AND o.oidc_subject = u.oidc_subject);

-- name: ListSAMLLinksNotKept :many
-- Whose link KeepSAMLLinks would leave at the old name. The condition is its
-- NOT EXISTS turned round; change the two together.
SELECT u.id FROM users u
WHERE u.saml_subject <> '' AND u.saml_provider = sqlc.arg('old_provider')
  AND EXISTS (SELECT 1 FROM users o
              WHERE o.saml_provider = sqlc.arg('new_provider') AND o.saml_subject = u.saml_subject);

-- name: ListOIDCLinksNotKept :many
-- ListSAMLLinksNotKept for KeepOIDCLinks.
SELECT u.id FROM users u
WHERE u.oidc_subject <> '' AND u.oidc_provider = sqlc.arg('old_provider')
  AND EXISTS (SELECT 1 FROM users o
              WHERE o.oidc_provider = sqlc.arg('new_provider') AND o.oidc_subject = u.oidc_subject);

-- name: ReleaseDeletedUserEmail :many
-- Frees a deleted account's address ('deleted-<id>@invalid') and clears its SSO
-- subjects (the OIDC one is unique per provider across every row, deleted
-- included); the row keeps its id and history. Only deleted rows. created_by
-- 'saml' or 'oidc' narrows to rows that provider created; empty (admin create)
-- frees any. A deleted row holding oidc_subject is freed whatever its address
-- (an empty subject frees none). Every id returns for audit
-- (TestAdminCreate_OverDeletedRowReleasesTheAddress).
UPDATE users
SET email = 'deleted-' || id::text || '@invalid',
    saml_subject = '',
    oidc_subject = '',
    saml_provider = '',
    oidc_provider = '',
    updated_at = now()
WHERE deleted_at IS NOT NULL
  AND (
    (email = lower(sqlc.arg('email'))
      AND (sqlc.arg('created_by')::text = ''
        OR (sqlc.arg('created_by')::text = 'saml' AND saml_subject <> '')
        OR (sqlc.arg('created_by')::text = 'oidc' AND oidc_subject <> '')))
    OR (sqlc.arg('oidc_subject')::text <> '' AND oidc_provider = sqlc.arg('oidc_provider')::text AND oidc_subject = sqlc.arg('oidc_subject')::text)
  )
RETURNING id;

-- name: ReleaseDeletedOIDCSubject :many
-- Retires the deleted account holding an OIDC subject, as ReleaseDeletedUserEmail
-- does, so a live account can take it (the subject is unique across deleted rows
-- too). Only deleted rows; an empty subject frees none; every id returns for audit
-- (TestOIDCSignIn_AdoptingRetiresADeletedHoldersSubject).
UPDATE users
SET email = 'deleted-' || id::text || '@invalid',
    saml_subject = '',
    oidc_subject = '',
    saml_provider = '',
    oidc_provider = '',
    updated_at = now()
WHERE deleted_at IS NOT NULL
  AND sqlc.arg('oidc_subject')::text <> ''
  AND oidc_provider = sqlc.arg('oidc_provider')::text
  AND oidc_subject = sqlc.arg('oidc_subject')::text
RETURNING id;

-- name: CountUsersWithOldPasswordHash :one
-- Accounts that would have to reset their password once the grace period
-- ends (#453): enabled, not an administrator (every administrator is exempt),
-- not a service account, and holding a bcrypt hash made below cost $1. An
-- empty hash (SSO-only) or one bcrypt cannot read does not match the pattern
-- and is not counted; the CASE keeps the cast from running on it.
SELECT count(*) FROM users
WHERE deleted_at IS NULL AND NOT disabled AND NOT service_account AND role <> 'admin'
  AND CASE WHEN password_hash ~ '^\$2[abxy]\$[0-9]{2}\$'
           THEN substring(password_hash FROM 5 FOR 2)::int < $1::int
           ELSE false END;

-- name: CountFactorHoldersByRole :many
-- Accounts that hold a second factor, an authenticator app or a passkey, by
-- role: the count the settings page shows. Deleted, disabled and service
-- accounts are not counted. An administrator is counted, unlike the old-hash
-- count above: this is a number to show, not a reset to wait for.
SELECT role, count(*) AS holders FROM users u
WHERE u.deleted_at IS NULL AND NOT u.disabled AND NOT u.service_account
  AND (u.mfa_enabled OR EXISTS (SELECT 1 FROM webauthn_credentials w WHERE w.user_id = u.id))
GROUP BY role;

-- name: ListAddressHolders :many
-- Which of these (lower-case) addresses are held, and by a deleted row or a live
-- one: the CSV import's preview (#876).
SELECT email, (deleted_at IS NOT NULL)::bool AS deleted
FROM users WHERE email = ANY(sqlc.arg(emails)::text[]);

-- name: SavepointImport :exec
-- One group of the CSV import's accounts (userstore.importGroup).
SAVEPOINT import_group;

-- name: RollbackImportGroup :exec
ROLLBACK TO SAVEPOINT import_group;

-- name: ReleaseImportGroup :exec
RELEASE SAVEPOINT import_group;

-- name: ReleaseDeletedUserEmails :many
-- ReleaseDeletedUserEmail for every address of an import at once. The rows are
-- locked in address order, so that two imports releasing the same ones wait
-- for each other. Returns the address each row gave up.
WITH gone AS (
    SELECT id, email FROM users
    WHERE deleted_at IS NOT NULL AND email = ANY(sqlc.arg(emails)::text[])
    ORDER BY email
    FOR UPDATE
)
UPDATE users u
SET email = 'deleted-' || u.id::text || '@invalid',
    saml_subject = '',
    oidc_subject = '',
    saml_provider = '',
    oidc_provider = '',
    updated_at = now()
FROM gone
WHERE u.id = gone.id
RETURNING u.id, gone.email;

-- name: CreateImportedUsers :many
-- The accounts of a CSV import (#876): no credential of any kind. The arrays are
-- parallel. A taken address is skipped; the ids returned are the accounts made.
INSERT INTO users (id, email, display_name, role, first_password_allowed, created_at, updated_at)
SELECT unnest(sqlc.arg(ids)::uuid[]),
       unnest(sqlc.arg(emails)::text[]),
       unnest(sqlc.arg(display_names)::text[]),
       unnest(sqlc.arg(roles)::text[]),
       unnest(sqlc.arg(first_password_allowed)::bool[]),
       sqlc.arg(created_at)::timestamptz,
       sqlc.arg(created_at)::timestamptz
ON CONFLICT (email) DO NOTHING
RETURNING id;
