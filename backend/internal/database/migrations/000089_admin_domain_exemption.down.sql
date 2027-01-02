-- The choices are lost: with the column gone, the allowed-domain list applies to
-- every administrator again, so an administrator who signs in only through single
-- sign-on with an address off the list is refused domain_not_allowed. The way
-- back is `server unlock <email>`, or clearing or extending the list.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_domain_exempt_admin_only;
ALTER TABLE users DROP COLUMN IF EXISTS domain_exempt;
