-- name: CreateUser :exec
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
    oidc_provider
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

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
-- This is the lookup behind password login, OIDC adoption by address and
-- password reset, so it is where a service account (an OAuth client's
-- identity, #420) is kept from ever signing in: it simply is not found. A miss
-- already spends the dummy bcrypt hash, so there is no timing difference to
-- tell it from an unknown address. The two subject lookups below carry the
-- same filter; the database already refuses a service account a subject, so
-- that one is belt and braces.
--
-- Addresses ignore case (migration 000090): every row holds its address in lower
-- case, so the parameter is lowered here and the unique index on users.email
-- serves the lookup, whatever the caller passes.
SELECT * FROM users WHERE email = lower($1) AND deleted_at IS NULL AND NOT service_account;

-- name: EmailIsTaken :one
-- Whether any row holds this address, INCLUDING a deleted one.
--
-- GetUserByEmail hides deleted rows, which is right for logging in and wrong
-- for this: the unique constraint is on every row, so a deleted account still
-- owns its address. Checking with the login query meant a signup for a
-- deleted account's address was accepted, a verification email went out, and
-- the link failed at the end with "invalid or already used token" — which is
-- exactly the dead end that check was added to prevent.
SELECT EXISTS (SELECT 1 FROM users WHERE email = lower($1));

-- name: GetUserBySAMLSubject :one
SELECT * FROM users WHERE saml_provider = sqlc.arg('saml_provider') AND saml_subject = sqlc.arg('saml_subject') AND saml_subject != '' AND deleted_at IS NULL AND NOT service_account;

-- name: GetUserByOIDCSubject :one
SELECT * FROM users WHERE oidc_provider = sqlc.arg('oidc_provider') AND oidc_subject = sqlc.arg('oidc_subject') AND oidc_subject != '' AND deleted_at IS NULL AND NOT service_account;

-- name: UpdateUser :exec
-- Writes role among the rest and deletes no API key (C-03) and no MCP
-- connection: a role change goes through SetUserRoleUnlessLastAdmin, which
-- does both. The same holds for SoftDeleteUser and DisableUser below: nothing in
-- the server calls them for a person's account, and one that did would leave
-- the connections standing.
UPDATE users
SET email = $2, display_name = $3, role = $4, password_hash = $5,
    mfa_secret = $6,
    mfa_enabled = $7,
    saml_subject = $8,
    oidc_subject = $9,
    updated_at = $10,
    mfa_fp = $11,
    saml_provider = $12,
    oidc_provider = $13
WHERE id = $1 AND deleted_at IS NULL;

-- name: SoftDeleteUser :exec
UPDATE users SET deleted_at = now() WHERE id = $1;

-- name: DisableUser :exec
UPDATE users SET disabled = TRUE, updated_at = now() WHERE id = $1;

-- name: EnableUser :exec
UPDATE users SET disabled = FALSE, updated_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: ListUsers :many
SELECT * FROM users WHERE deleted_at IS NULL AND disabled = FALSE AND NOT service_account ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: CountUsers :one
SELECT COUNT(*) FROM users WHERE deleted_at IS NULL AND disabled = FALSE AND NOT service_account;

-- name: SetUserPasswordHash :one
-- Writes only the password hash.
--
-- SetPassword used to read the whole row, spend 45 to 66 milliseconds on
-- bcrypt, and then write every column back — so anything committed during
-- that window was undone. The window is controlled by the account holder,
-- which is what makes it serious: demote a compromised account, and a
-- password change already in flight writes `admin` back over the demotion.
-- The attacker then signs in, with their new password, as an administrator.
-- The same window undoes an administrator's MFA reset and reverts a
-- corrected email address.
--
-- AdminSetPassword has always been a narrow statement. This is the same thing
-- for the self-service path, which is the one an attacker can drive.
--
-- Also clears must_change_password (#497): this is the account holder choosing
-- a password, which is what that flag is waiting for.
--
-- disconnect_apps: the person's own "Also disconnect connected apps" box.
-- When true, the account's MCP connections and unspent approvals are deleted in
-- this statement; when false the two CTEs delete nothing. Returns how many
-- connections went (0 when the box was not ticked), and the account's new
-- security epoch, which the caller's new session carries.
--
-- Compare-and-swap on what the caller proved: the row changes only while it
-- still holds verified_hash (the hash the current password was checked
-- against) and session_epoch (the epoch of the session the change is made
-- from). Without the first, a change in flight across an administrator's reset
-- wrote the caller's password over the administrator's; without the second, a
-- session a recovery ended could set a password and be handed a new session.
-- No row: the hash or the epoch moved, or the account is deleted (the store
-- tells them apart).
WITH upd AS (
    UPDATE users
    SET password_hash = sqlc.arg(password_hash), must_change_password = false,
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

-- name: UnlockUser :one
-- The account half of /app/server unlock (#497), run in the same transaction
-- as ClearFactors: re-enable, clear the TOTP lockout, install the generated
-- password and require it to be changed. Not for a deleted account. The
-- sign-in throttle (rate_limit_counters) only ever delays, never refuses the
-- right password, and ends within a minute, so there is nothing of it to clear
-- here.
--
-- Ends the account's MCP connections, as ClearFactors does: whoever held
-- the account must not keep an assistant connected through the recovery. No
-- row for a deleted account, which is what zero rows meant before.
WITH upd AS (
    UPDATE users
    SET disabled = false,
        mfa_failed_attempts = 0,
        mfa_locked_until = NULL,
        mfa_lock_count = 0,
        password_hash = $2,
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
-- What a federated login is allowed to change about an account it recognises:
-- the address, the name, and nothing else.
--
-- The known-identity paths of the SAML and OIDC upserts wrote the whole row
-- on every sign-in, carrying role, password hash and MFA state from a read a
-- few statements earlier. A login is something the account holder triggers at
-- will, so a demotion or a password reset landing in that window was written
-- back by the next sign-in.
UPDATE users
SET email = $2, display_name = $3, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateUserProfile :execrows
-- The parts of a user an administrator edits: the address and the name.
--
-- Its own statement because UpdateUser writes the WHOLE row from a struct
-- read earlier in the request — role, password hash, MFA secret, federated
-- subjects — so anything that changed in between was silently written back.
-- Measured: read a user for a rename, have them change their password, let
-- the rename land, and the new password is refused while the old one works
-- again. The same shape undoes an MFA enrolment and another administrator's
-- role change.
--
-- A rename should rename. Everything else has its own path, and the role has
-- a guarded one.
--
-- Renaming a service user (#420) renames its OAuth client in the same
-- statement, so the two names cannot drift. For anyone else no client has
-- user_id = $1 and the first part touches nothing.
WITH renamed AS (
    UPDATE oauth_clients SET name = $3 WHERE user_id = $1
)
UPDATE users
SET email = $2, display_name = $3, updated_at = now()
WHERE users.id = $1 AND users.deleted_at IS NULL;

-- name: SetUserTheme :execrows
-- The person's own appearance choice (#709): light, dark or device.
-- Narrow for the reason SetUserEmailPreferences is: UpdateUser writes a whole
-- row from an earlier read. updated_at is left alone; the account did not change.
UPDATE users SET theme = sqlc.arg('theme')
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- name: SetUserEmailPreferences :exec
-- The person's staff-email switches (#441, and the SLA-alerts switch of #670),
-- each changed only when given.
-- Narrow for the reason UpdateUserProfile is: UpdateUser writes a whole row
-- from an earlier read, and must not be the way a choice made a moment ago is
-- put back. updated_at is left alone; the account itself did not change.
UPDATE users
SET email_notify_assigned = COALESCE(sqlc.narg('assigned'), email_notify_assigned),
    email_notify_activity = COALESCE(sqlc.narg('activity'), email_notify_activity),
    email_notify_group    = COALESCE(sqlc.narg('grp'), email_notify_group),
    email_notify_sla      = COALESCE(sqlc.narg('sla'), email_notify_sla)
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- name: ListAssignableStaff :many
-- The staff directory: the names of the people work can be given to, and of the
-- people it already has been. Name and id only.
--
-- Staff had no way to read a list of users at all (/admin/users is
-- administrator-only), so the assignee picker on the ticket page was empty for
-- every staff member, and no name could be resolved for anybody.
--
-- Staff and administrators, disabled ones included, with a flag for whether work
-- can be given to them. The flag rather than a filter, because the page needs
-- both answers: who can be picked, and whose name to show on a ticket that is
-- already assigned. Filtering to the assignable ones made a suspended colleague
-- render as "Former staff member", which is a statement about somebody having
-- left, and it was not true.
--
-- Plus anyone who currently holds a ticket: a former colleague now in the user
-- role is still the assignee of what they held, and the ticket must be able to
-- name them. Nobody else in the user role: until 1.3.0 this listed every account
-- that was not deleted, so any credential that could read tickets could read the
-- name of every requester, a directory #290 had taken away from keys. A
-- requester's name reaches staff on the ticket that is about them.
--
-- Not the service users (#420): an OAuth client's identity is not a colleague
-- and cannot be given work.
--
-- Deliberately narrow: an id, a display name and that flag. No email, no
-- role, no login state: that is the administrator's view.
SELECT u.id, u.display_name,
       (u.disabled = FALSE AND u.role IN ('staff', 'admin')) AS assignable
FROM users u
WHERE u.deleted_at IS NULL
  AND NOT u.service_account
  AND (u.role IN ('staff', 'admin')
       OR u.id IN (SELECT assignee_user_id FROM tickets WHERE assignee_user_id IS NOT NULL))
ORDER BY u.display_name;

-- name: DisableUserUnlessLastAdmin :one
-- Disables a user, refusing if that would leave the instance with no active
-- administrator. Returns the id and how many keys went when it applied,
-- nothing when it did not.
--
-- Keys (1.3.0 hardening, C-03): every key of the account is deleted with it.
-- Re-enabling an account is "this person may sign in again", not "and every
-- credential they had is good again": keys are cheap to re-issue and dangerous
-- to resurrect. The same holds for SoftDeleteUserUnlessLastAdmin below, and for
-- SetUserRoleUnlessLastAdmin where the new role may not hold the key.
--
-- In two steps, which the store (userstore.lifecycleWrite) runs in ONE
-- transaction:
--   1. This statement. The data-modifying CTE shares the statement's snapshot
--      and runs whether or not it is referenced, so the account cannot change
--      without the keys it can see going too, and a refusal (no row from upd)
--      deletes nothing. It also holds the account's row until commit.
--   2. A DELETE of the same keys, run only when step 1 applied (DeleteAllAPIKeysForUser,
--      RevokeAPIKeysOutsideScopes), in a statement of its own. A key whose
--      create was mid-flight when this statement began is not in step 1's
--      snapshot; step 2 starts after step 1 has the row, so after that create
--      has committed (it held the row FOR SHARE, which step 1's UPDATE waited
--      for), and sees it. Without step 2 that key would outlive the account's
--      disable and be revived by the next enable.
-- The counts of both go to the audit entry, written in the same transaction.
-- A user's MCP connections go the same way: CTEs beside revoked, each
-- adding its count to the final SELECT, and a sweep of their own as step 2
-- (DeleteUserConnections), for the key's reason: an approval that was waiting
-- for the account's row when this statement began is not in its snapshot.
--
-- Count and write in one statement, locking every active administrator row
-- first. Counting in Go and then writing was two statements with nothing
-- between them, and it lost: two parallel requests both counted before either
-- wrote. Measured, twenty-eight rounds in thirty ended with zero
-- administrators — and it did not need two people. One administrator sending
-- "remove Bob" and "remove me" together did it every time.
--
-- can_sign_in is the administrators who have a way in (user.StrandedAdmins
-- decides, before this statement). Removing one of them needs another of them to
-- remain: an administrator nobody can sign in as does not count. Removing an
-- administrator who is not in it takes no way in away, so any other active
-- administrator is enough, as before. The list only narrows the count: role,
-- deleted and disabled are still read here, under the lock.
--
-- BEFORE ADDING PASSWORDLESS SIGN-IN, READ THIS.
--
-- This guard covers three ways to remove an administrator — disable, delete,
-- demote — and says nothing about removing an administrator's last credential.
-- That is correct while no route removes a password: MFA enrolment
-- sits outside RequireMFA in meRouter, so an administrator
-- with no working factor signs in with their password, reaches enrolment and
-- recovers without anyone's help. TestSoleAdministrator_CanSelfRecoverWith-
-- NoSecondFactor fails if that stops being true.
--
-- Passkeys as a password REPLACEMENT break it. With no password there is no
-- self-recovery, and an administrator whose last credential is removed is
-- locked out permanently — setup does not reopen. The fourth case belongs in
-- the change that introduces passwordless, in these statements, not in a
-- follow-up issue, and user.StrandedAdmins learns the new way in with it.
-- See docs/DESIGN.md → Authentication → Passkeys, and the
-- entry in .claude/CLAUDE.md under Recorded architecture decisions.
--
-- The target carries `deleted_at IS NULL` of its own. The guard counted the
-- OTHER administrators as live ones, but the row it wrote was matched on id
-- alone — so an administrator holding a soft-deleted account's id could still
-- act on it, and SetUserRoleUnlessLastAdmin would happily mark a deleted row
-- `admin`. It could not tip the live-administrator count either way, since a
-- deleted row was never counted, and nothing restores such a row today. It is
-- closed anyway: a guarantee that holds only because no restore path happens
-- to exist is one that breaks the day somebody writes one.
--
-- deleted_at and not disabled: a suspended account is still an account, and
-- demoting, deleting or re-disabling one is ordinary administration. A
-- deleted account is gone.
--
-- FOR UPDATE over ALL of them, not just the others, because the lock sets
-- have to overlap: locking only the other administrators means two requests
-- lock different rows and neither waits. ORDER BY id so two of these cannot
-- deadlock. When the second one unblocks, Postgres re-checks the locked rows
-- against the WHERE, so a row the first request just demoted is no longer
-- counted.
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
-- The same guard for a role change. See DisableUserUnlessLastAdmin.
--
-- A separate statement from UpdateUser because a role change is a different
-- operation from renaming somebody: it revokes sessions, it is refused to
-- machine credentials, and it is the one that can leave an instance with no
-- administrator.
--
-- Keys (1.3.0 hardening, C-03): every key of the account whose scopes are not
-- all in keep_scopes is deleted in this statement, and every key when
-- keep_scopes is empty (the requester role). keep_scopes is what the NEW role
-- may hold (auth.KeyCeiling), so a promotion deletes nothing of a key whose
-- scopes are all in the vocabulary. A key holding a scope string the ceiling
-- does not list at all (a retired or unknown one, such as a legacy `*`) goes on
-- ANY role change, a promotion included: it is outside every ceiling. A key
-- with no scopes holds nothing outside any list and stays: it is refused on
-- every route already, and the creation form never makes one.
--
-- Step 2 of the pair described at DisableUserUnlessLastAdmin is
-- RevokeAPIKeysOutsideScopes, with the same keep_scopes.
--
-- The role it already holds is not a change: no row from upd, so no session,
-- connection or pending approval ends (role_changed false, and the store skips
-- its connection sweep), and the keys outside the role's ceiling still go. No
-- row at all when the role was set by another request while this one waited
-- (this statement's snapshot is older): the Service reads the account again and
-- answers that as the no-op it is, not as a refusal.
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
-- How many administrators this instance would still have if $1 stopped being
-- one.
--
-- Nothing stopped an administrator disabling, demoting or deleting their own
-- sole admin account: all three answered 200 or 204, the next request was 401,
-- and setup does not reopen (HasUsers counts every row, deliberately). The
-- instance was then left with no way in at all short of editing the database.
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
-- Every row, including disabled and soft-deleted accounts.
--
-- This is what gates /setup, and the filtered count above is why it had to
-- exist. Soft-delete or disable every account -- which an administrator can do
-- to their own, sole, admin account, since nothing stops them -- and the
-- filtered count returns zero, /setup/status answers {"needed": true}, and
-- anyone on the internet can POST /setup and be handed an administrator over
-- the existing data: every ticket, every customer, every attachment.
--
-- "Setup is permanently blocked once complete" is what the design says. A
-- count of live accounts cannot express "permanently"; a count of rows can,
-- because nothing in this system hard-deletes a user.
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
-- The requester picker's lookup (#444): the accounts a ticket can be filed
-- for whose name or address contains q, at most ten. Matches the way
-- SearchUsersAdmin does (q is already LIKE-escaped by the caller; backslash is
-- the escape character) but leaves out, in the query itself, the accounts that
-- cannot be requesters: disabled, deleted and service identities. Filtering
-- here is what keeps it one bounded read however many matches are disabled; the
-- admin search had to be paged and filtered in the caller. display_name, id is
-- a total order, so an account is neither repeated nor missed.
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
-- The requester picker's rule for a typed address (owner, 1.3.0): a deleted,
-- disabled or service account is not an account to file for, so the address is
-- filed as a guest's.
--
-- Addresses ignore case: the column is lower case (migration 000090) and the
-- unique index sees one address, so at most one row matches and nothing needs
-- to choose between rows.
SELECT * FROM users
WHERE email = lower(sqlc.arg(email)) AND deleted_at IS NULL AND disabled = FALSE AND NOT service_account;

-- name: RestoreUser :exec
UPDATE users SET deleted_at = NULL, updated_at = now() WHERE id = $1;

-- name: SetFirstUserMFA :execrows
-- First enrolment only: adopts the secret if, and only if, the account still
-- has no TOTP when the row is written (#338). The handler's "no factor yet"
-- check and the write used to be two statements, so concurrent first
-- confirms all passed the check, all wrote, and all answered success while
-- only the last held the account. Under READ COMMITTED a second UPDATE waits
-- on the first's row lock and re-evaluates this WHERE against the committed
-- row, so exactly one confirm matches. Zero rows means somebody else enrolled
-- first. Rotation of an existing secret uses SetUserMFA. The step is the one
-- the confirming code matched (S-21).
UPDATE users
SET mfa_secret = $2, mfa_fp = $3, mfa_enabled = true, totp_last_step = sqlc.arg(totp_last_step)::bigint, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL AND NOT mfa_enabled;

-- name: LockUserForFactorWrite :one
-- Takes the user row so that two writers of a first factor are ordered (#617).
--
-- A first TOTP confirm and a first passkey registration each ask "does this
-- account hold any factor?" and then write. Without an order, both can pass the
-- question before either writes, and a session that only knows the password
-- ends up adding a factor beside the owner's first one. Both take this lock,
-- then ask in a NEW statement: under READ COMMITTED a statement waiting on this
-- row keeps the snapshot it started with, so the question cannot be folded into
-- one statement with the lock. The lock order is users, then credentials, the
-- same as ClearFactors.
--
-- Every factor a session writes takes it, the first and the later ones, and
-- `current` says whether the account still has the security epoch of the
-- session asking (session_epoch). A recovery bumps the epoch in the statement
-- that changes the account, holding this row; a write that was waiting on it
-- reads the row as that recovery committed it (READ COMMITTED re-reads a row
-- it waited for), so a request authenticated before the recovery finds itself
-- not current and writes nothing. Without this, its session died with the
-- recovery but its factor stayed: after an administrator's MFA reset, an
-- attacker's request in flight planted their own factor on the account.
--
-- No row for a deleted account: there is nothing to write a factor onto, and
-- the deletion ended every session of it.
SELECT session_epoch = sqlc.arg(session_epoch)::bigint AS current
FROM users WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: LockUserForCredentialWrite :one
-- The asking account's row, for a credential a session mints that is not a
-- factor of the account (an OAuth client, a rotated client secret), and
-- whether the account still has the security epoch of that session
-- (session_epoch). Read as the API key insert reads its creator (CreateAPIKey):
-- FOR SHARE. A recovery bumps the epoch in the UPDATE that changes the
-- account; a write that waited for it reads the row as the recovery committed
-- it (READ COMMITTED re-reads a row it waited for), finds itself not current
-- and writes nothing. Not FOR KEY SHARE, which an UPDATE of the epoch does not
-- wait for; not FOR UPDATE, which would hold up every audit entry naming the
-- account (its foreign key's KEY SHARE) for no order this write needs.
--
-- Taken first in its transaction: user rows before credential rows, as
-- LockUserForFactorWrite. No row for a deleted account.
SELECT session_epoch = sqlc.arg(session_epoch)::bigint AS current
FROM users WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR SHARE;

-- name: ClearMFA :one
-- :execrows, not :exec: an UPDATE matching zero rows still reports no error,
-- so a nonexistent id looked like a successful clear. Service.ResetMFA writes
-- an audit entry once this returns without error, and #306's own adversarial
-- review caught that: a nonexistent target got a permanent, falsely-attributed
-- audit row for an account that never existed. The caller checks rows
-- affected and reports ErrNotFound when it is zero.
--
-- Ends the account's MCP connections like the other recovery statements,
-- and returns how many, with no row when nothing matched.
WITH upd AS (
    UPDATE users SET mfa_secret = '', mfa_fp = '', mfa_enabled = false, totp_last_step = NULL, session_epoch = session_epoch + 1, updated_at = now()
    WHERE users.id = $1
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

-- name: ClearFactors :one
-- Clears EVERY second factor an account holds and ends every session it has
-- open, as one statement. Returns how many users matched (0 or 1) and how many
-- passkeys went.
--
-- One statement so that it is all or nothing. reset-factors used to run three
-- (delete the passkeys, clear the TOTP columns, delete the sessions), and a
-- failure between the second and the third left an account with no factor and
-- its MFAPassed=true sessions alive -- the state the session revocation exists
-- to prevent (#307 item 4). A data-modifying CTE shares the statement's
-- snapshot and commits or rolls back with it, which a transaction would give
-- but without the plumbing; the ...UnlessLastAdmin statements are the same
-- shape for the same reason.
--
-- Passkeys as well as TOTP, because "Reset MFA" cleared only the TOTP columns:
-- on a passkey-only account the administrator got a success and the person
-- stayed locked out by the key they had lost (#307 item 2).
--
-- Sessions are ended here and not only by the caller for the reason the
-- reset-factors command spells out: a surviving session carries MFAPassed=true
-- from the factor just cleared, and could register a factor of its own.
--
-- Clears the TOTP failure count and lock too: they guard guesses against the
-- secret this statement removes, and a kept lock refuses the re-enrolment the
-- reset exists for (S-34).
--
-- Works on a disabled or deleted account, like ClearMFA before it.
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
-- Returns a row only when an account matched, for the same reason as ClearMFA
-- above: a nonexistent id reported success (204, no error) and still wrote an
-- audit entry. Ends the account's MCP connections in the same statement.
-- Sets must_change_password: a password an administrator chose is known to the
-- administrator, so the account must change it at its next sign-in.
WITH upd AS (
    UPDATE users SET password_hash = $2, must_change_password = true, session_epoch = session_epoch + 1, updated_at = now()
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
-- Accepts a TOTP code (S-21): records the step it matched as the last one and
-- clears the attempt count (NIST SP 800-63B, as ClearMFAFailures), in one
-- statement, and only while (a) the account still holds the secret the code
-- was checked against, enabled, and (b) the step is after the last accepted
-- one. The secret is matched by its fingerprint, mfa_fp: the stored secret is
-- sealed (AES-GCM, a fresh nonce each time), so it cannot be compared with the
-- plaintext the code was checked against. Zero rows: the code was used already, or an MFA reset or rotation
-- landed after the row was read. Two requests with one code both claim an
-- attempt, both validate, and both reach this UPDATE: the second waits on the
-- first's row lock and, under READ COMMITTED, re-evaluates this WHERE against
-- the committed row, so exactly one matches.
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
-- Takes one attempt off the account's TOTP budget, and reports what is left.
--
-- Called BEFORE the code is checked, which is the whole point. The previous
-- order was read the lock, check the code, then count a failure -- three
-- statements, and every request that started before the first UPDATE landed
-- read "not locked" and went on to verify. Measured against the real server:
-- forty parallel wrong codes, thirty-six of them verified, limit five. An
-- attacker holding the password -- the exact case MFA exists for -- got a few
-- hundred guesses per window instead of five.
--
-- One UPDATE has no such window. Concurrent updates of one row serialise in
-- Postgres and each re-reads the row it is updating, so forty requests take
-- the numbers one to forty and the caller refuses everything past the budget.
--
-- Three cases, in the order the CASE tests them:
--
--   locked and still locked   the count keeps rising and the deadline does
--                             NOT move, so an attacker hammering a locked
--                             account cannot hold the owner out forever by
--                             pushing the lock further away.
--   locked and expired        the window is over: back to one, lock cleared.
--                             Without this the count stays at the maximum and
--                             the next single attempt re-locks immediately.
--   not locked                count it, and lock once the budget is spent.
--
-- Each lock lasts twice as long as the one before it, up to max_lock_seconds.
-- mfa_lock_count is the locks since a correct code; an expired lock does not
-- clear it.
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

-- name: RecordMFAFailure :one
-- Counts a failed TOTP attempt and locks the account once the threshold is
-- reached. Returns the resulting lock time so the caller can refuse
-- immediately without a second round trip.
--
-- The count and the lock are set in one statement so concurrent attempts
-- cannot both read "4 failures" and both decide they are allowed.
UPDATE users
SET mfa_failed_attempts = mfa_failed_attempts + 1,
    mfa_locked_until = CASE
        WHEN mfa_failed_attempts + 1 >= sqlc.arg(max_attempts)::int
        THEN now() + make_interval(secs => sqlc.arg(lock_seconds)::int)
        ELSE mfa_locked_until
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

-- name: GetMFALock :one
SELECT mfa_failed_attempts, mfa_locked_until FROM users WHERE id = $1;

-- name: AdoptUserByOIDCSubject :one
-- Binds an OIDC subject to a local account found by email address, and
-- reports whether it applied.
--
-- The conditions are the takeover rule (user.linkRefusal), asked at the write
-- rather than by the caller, and the same ones LinkLocalUserToSAMLSubject asks:
-- the account still holds this address (lowered, as every address is stored),
-- is live and enabled,
-- is not an administrator or a service account, and holds no subject of either
-- provider. Adoption hands an account to whoever the identity provider says
-- owns that address, so every one of them matters. A test runs one table of
-- rows against both statements, so a rule added to one is added to the other.
--
-- One statement, because this used to be a read, a check in Go, and a write
-- of the whole row. That carried role, password hash and MFA state from the
-- read back over anything an administrator changed in between, and the checks
-- themselves were answered from the same stale copy: an account promoted
-- between the read and the write was adopted anyway, as an administrator. The
-- address was the one thing still taken from the read: an administrator who
-- moved the account to another address in between had it adopted by whoever
-- owned the old one.
--
-- The Go-side check still runs first, because it is what tells the person
-- WHICH rule refused them. This one is what binds. Writes the subject and the
-- name and nothing else; an empty name leaves the stored one alone.
UPDATE users
SET oidc_provider = sqlc.arg('oidc_provider'),
    oidc_subject = sqlc.arg('oidc_subject'),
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
-- The row that holds this address, whatever it is: live or deleted, person or
-- service account. GetUserByEmail is the login lookup and hides deleted rows
-- and service accounts; the SAML sign-in has to see them, because which of
-- the two holds the address decides what happens.
--
-- Addresses ignore case: every row holds its address in lower case (migration
-- 000090) and the unique index on users.email covers every row, so at most one
-- row matches and the lookup uses the index.
SELECT * FROM users WHERE email = lower($1);

-- name: RelinkSAMLSubject :one
-- Replaces the SAML subject of an account that was created by SAML, when the
-- identity provider sends a NameID the account does not know. The conditions
-- are asked at the write, not only by the caller, so an account that was
-- deleted, disabled or changed kind between the read and this statement is
-- not relinked on the strength of the older read. Writes the subject and the
-- name and nothing else, so the role, the groups and the MFA state it carries
-- are not touched. An empty display name leaves the stored one alone. Only
-- the provider that has the link may.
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
-- The relink an administrator with a password confirms with that password
-- (DESIGN: SAML, step 2). RelinkSAMLSubject with a compare-and-swap on the
-- subject the account held when the prompt was made, so a prompt that went
-- stale (the binding was cleared, another browser confirmed first, the account
-- was disabled or deleted) writes nothing. No other account may hold the new
-- subject, a deleted one included; among live accounts the unique index
-- (000093) holds that too. Writes the subject and the name and nothing else.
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
-- Binds a SAML subject to a live local account at its owner's first SAML
-- sign-in (DESIGN: SAML -> First sign-in provisioning and account matching,
-- step 5). The rules are asked at the write, not only by the caller: the
-- account still holds this address (lowered, as every address is stored), is live, enabled, not an
-- administrator, not a service account, and has neither a SAML nor an OIDC
-- subject. A row that changed in between is not linked on the strength of the
-- older read. Writes the subject and the name and nothing else: password, MFA,
-- passkeys, role and the session epoch are untouched. An empty display name
-- leaves the stored one alone.
UPDATE users
SET saml_provider = sqlc.arg('saml_provider'),
    saml_subject = sqlc.arg('saml_subject'),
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
-- Clears both SSO subjects of a live account, so the next sign-in through
-- either provider links it by address again (the administrator's way out of an
-- account bound to the wrong identity, or to the other provider). It says which
-- subjects were there, for the audit entry, and writes nothing else: role,
-- password, second factors, sessions and the security epoch are untouched.
--
-- An administrator with no password is not cleared: the binding is their only
-- way in, and an administrator is never linked, so the next sign-in could not
-- put it back. The statement asks, so the answer holds when two requests meet.
-- No row comes back for a missing or deleted account or for that refusal; the
-- caller reads the row to say which.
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
-- Frees an address held by a deleted account, so a new account can have it:
-- the old row's address becomes 'deleted-<id>@invalid' (a reserved top-level
-- domain: it cannot receive mail) and its SAML and OIDC subjects are cleared.
-- The OIDC one matters: it is unique per provider across every row, deleted
-- included, so a retired row that kept it would stop the person ever signing
-- in with OIDC again. The row keeps its id, so the tickets, replies and audit
-- entries that point at it stay on it. Only a deleted row is ever touched.
-- created_by narrows what an address releases to the rows one provider created
-- ('saml': a row with a SAML subject, 'oidc': one with an OIDC subject; a SAML
-- or OIDC sign-in recreates those and leaves a deleted local account
-- blocking); empty is an administrator creating an account, which frees any.
-- A deleted row that holds oidc_subject is freed whatever its address is, which
-- is what makes the same person's sign-in work after their address changed
-- (an empty subject frees none). The address is lowered, as every stored address
-- is, and every id comes back so each can be audited.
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
-- Retires the deleted account that holds an OIDC subject, exactly as
-- ReleaseDeletedUserEmail retires one found by that subject (address to
-- 'deleted-<id>@invalid', both subjects cleared), so a live account can take
-- it: a provider's subject is unique across every row, deleted included, and a person
-- who signs in again with an address a live local account holds is adopted
-- into that account rather than recreated. The row keeps its id, so what
-- points at it stays. Only a deleted row is ever touched; an empty subject
-- frees none, and every id comes back so each can be audited.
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

-- name: EnableMFAIfStillEnrolled :one
-- Turns MFA on using whatever secret the row still holds, and reports whether
-- it applied.
--
-- The flag and nothing else. ConfirmMFAEnrollment used to read the row,
-- validate a code against the secret it found, and then write that same
-- secret back alongside the flag — a read-modify-write with a TOTP validation
-- in the middle of it. An administrator's "reset MFA" committing in that
-- window was undone: the cleared secret came back and MFA was re-enabled with
-- the authenticator the reset existed to revoke.
--
-- Writing only the flag removes the carried copy. The `mfa_secret <> ''` test
-- is what makes the reset win: once the secret is cleared there is nothing to
-- enable, no row comes back, and the caller reports that enrolment was
-- reset rather than silently turning MFA on against an empty secret.
UPDATE users
SET mfa_enabled = TRUE, updated_at = now()
WHERE id = $1 AND mfa_secret <> '' AND deleted_at IS NULL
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
