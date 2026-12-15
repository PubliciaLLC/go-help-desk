-- Drops the column. Unlike 000083's this does not refuse: a lock only narrows who
-- may change a value, so losing it lets staff edit what only an administrator
-- could, and shows nobody anything they could not read before.
ALTER TABLE custom_field_defs DROP COLUMN locked_once_resolved;
