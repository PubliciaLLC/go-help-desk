-- Deleting a ticket, and listing what links to it, look links up by target;
-- ticket_links_unique leads with the source and does not serve that.
-- Not CONCURRENTLY: it cannot run in a transaction, and nothing is served yet.
CREATE INDEX ticket_links_target_idx ON ticket_links (target_ticket_id);
