-- Drops the column. Unlike 000083's this does not refuse: a gate only holds back a
-- resolve, so losing it lets a ticket be resolved without a value it would have
-- needed, and shows nobody anything they could not read before.
ALTER TABLE custom_field_assignments DROP COLUMN required_to_resolve;
