-- The Item/Type visibility switches start ON on an upgraded install (#711).
--
-- 1.2 let a requester read Items and let anonymous callers read Types and
-- Items. 1.3.0 gates each level behind users_show_items, guests_show_types and
-- guests_show_items, and an absent row reads off, so without this an upgraded
-- install would lose what it served. Storing the three as "true" keeps an
-- upgraded install as 1.2 had it; an administrator turns a switch off to hide
-- a level.
--
-- "Upgraded" means a person already exists. A fresh install migrates with an
-- empty users table (the first administrator is created later, at /setup), so
-- it gets nothing here and the three read off. Service accounts (000041) are
-- not people, so they do not count (the 000052 rule).
--
-- ON CONFLICT DO NOTHING: a value already stored is an administrator's choice
-- and wins. On a 1.2 database the keys cannot exist yet; on a beta database
-- they may.
INSERT INTO settings (key, value)
SELECT k, 'true'::jsonb
FROM unnest(ARRAY['users_show_items', 'guests_show_types', 'guests_show_items']) AS k
WHERE EXISTS (SELECT 1 FROM users WHERE NOT service_account)
ON CONFLICT (key) DO NOTHING;
