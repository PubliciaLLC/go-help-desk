-- name: LockFirstRunSetup :exec
-- Serialises first-run setup (C-16). A transaction-scoped advisory lock: the
-- second of two requests at the same moment waits here until the first commits,
-- then finds a user and answers 409. Released at commit or rollback.
SELECT pg_advisory_xact_lock(hashtext('ghd:first-run-setup'));

-- name: AnyUserExists :one
-- Every row, disabled and deleted accounts included: setup never reopens (see
-- CountAllUsers).
SELECT EXISTS (SELECT 1 FROM users) AS any_user;

-- name: AnyCategoryExists :one
SELECT EXISTS (SELECT 1 FROM categories) AS any_category;
