-- The `sla` channel retried a new ticket's SLA record. The record is now written
-- in the ticket's own transaction (#1163) and no worker claims this channel, so
-- its rows would sit for ever. Only 1.3.0 beta installs have any.
DELETE FROM notification_outbox WHERE channel = 'sla';
