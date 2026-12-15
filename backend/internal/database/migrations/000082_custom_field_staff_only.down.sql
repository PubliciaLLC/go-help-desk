-- Refuses while any field is staff only: dropping the column would show every
-- value such a field holds to the requester of the older release, which has no
-- such rule. Clear the flag on each of them first (Admin > Custom Fields, Who
-- sees it; that shows their values to requesters, on purpose and by the
-- administrator's own hand), or delete their values.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM custom_field_defs WHERE staff_only) THEN
    RAISE EXCEPTION 'custom fields are marked staff only; rolling back would show their values to requesters. Clear Who sees it on each of them (Admin > Custom Fields) first, or delete their values';
  END IF;
END $$;
ALTER TABLE custom_field_defs DROP COLUMN staff_only;
