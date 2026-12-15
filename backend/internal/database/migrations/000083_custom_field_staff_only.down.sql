-- Refuses while any field is staff only: dropping the column would show every
-- value such a field holds to the requester of the older release, which has no
-- such rule. The only way out is to clear the flag on each of them (Admin >
-- Custom Fields, Who sees it; that shows their values to requesters, on purpose
-- and by the administrator's own hand). Deleting the values does not by itself
-- let this run: delete them first if requesters must not see them, then clear
-- the flag.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM custom_field_defs WHERE staff_only) THEN
    RAISE EXCEPTION 'custom fields are marked staff only; rolling back would show their values to requesters. Clear Who sees it on each of them (Admin > Custom Fields) and run this again; if requesters must not see the values, delete them first, then clear Who sees it';
  END IF;
END $$;
ALTER TABLE custom_field_defs DROP COLUMN staff_only;
