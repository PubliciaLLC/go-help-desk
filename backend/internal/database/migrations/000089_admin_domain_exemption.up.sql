-- Migration 000089: a per-account exemption from the allowed-domain list, which
-- only an administrator can hold. See docs/DESIGN.md, SSO, Domain exemption.
--
-- Administrators that exist at upgrade are exempt (owner ruling: the list now
-- applies to every SAML and OIDC sign-in, and an administrator who signs in only
-- through single sign-on with an address outside the list must not be locked out
-- by the upgrade). "Upgraded" means a person already exists: a fresh install
-- migrates with an empty users table (the first administrator is created later,
-- at /setup; see 000052 and 000082), so nothing is exempted there and the column
-- default (FALSE) applies to the /setup administrator and to every administrator
-- created or promoted afterwards. CreateUser does not name the column.
--
-- Disabled and deleted administrator rows are included: they existed at upgrade,
-- and a restored or re-enabled one comes back as it was.
--
-- Order: column, backfill, CHECK. A constant default is a catalogue-only change.
ALTER TABLE users ADD COLUMN domain_exempt BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE users SET domain_exempt = TRUE WHERE role = 'admin';
ALTER TABLE users ADD CONSTRAINT users_domain_exempt_admin_only
    CHECK (NOT domain_exempt OR role = 'admin');
