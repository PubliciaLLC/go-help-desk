-- name: NextTicketSeq :one
SELECT nextval('ticket_seq')::bigint;

-- name: CreateTicket :exec
INSERT INTO tickets (
    id, tracking_number, subject, description,
    category_id, type_id, item_id, priority, status_id,
    assignee_user_id, assignee_group_id, reporter_user_id, guest_email,
    guest_name, guest_phone,
    created_at, updated_at, description_format, source_channel
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: GetTicketByID :one
SELECT id, tracking_number, subject, description, category_id, type_id, item_id, priority, status_id, assignee_user_id, assignee_group_id, reporter_user_id, guest_email, resolution_notes, resolved_at, closed_at, created_at, updated_at, guest_name, guest_phone, pending_since, sla_paused_seconds, reopen_count, last_reopened_at, paused_seconds_at_last_reopen, description_format, source_channel FROM tickets WHERE id = $1;

-- name: GetTicketByIDForUpdate :one
-- The same row as GetTicketByID, with a write lock held until the transaction
-- ends.
--
-- Every lifecycle write used to read the ticket on the pool, mutate the whole
-- struct, and then UPDATE all of it inside a transaction. UpdateTicket is a
-- full-row overwrite, so two staff acting within a few milliseconds silently
-- lost one of the changes — and worse, the history and audit rows for the lost
-- change were still committed, so the ticket contradicted its own timeline: the
-- row said open while ticket_status_history said Resolved.
--
-- Reading here instead serialises the writers. The second one sees the first's
-- committed state and applies its change on top, which is what someone clicking
-- Resolve a moment after someone else clicked Assign expects.
SELECT id, tracking_number, subject, description, category_id, type_id, item_id, priority, status_id, assignee_user_id, assignee_group_id, reporter_user_id, guest_email, resolution_notes, resolved_at, closed_at, created_at, updated_at, guest_name, guest_phone, pending_since, sla_paused_seconds, reopen_count, last_reopened_at, paused_seconds_at_last_reopen, description_format, source_channel FROM tickets WHERE id = $1 FOR UPDATE;

-- name: GetTicketByTrackingNumber :one
SELECT id, tracking_number, subject, description, category_id, type_id, item_id, priority, status_id, assignee_user_id, assignee_group_id, reporter_user_id, guest_email, resolution_notes, resolved_at, closed_at, created_at, updated_at, guest_name, guest_phone, pending_since, sla_paused_seconds, reopen_count, last_reopened_at, paused_seconds_at_last_reopen, description_format, source_channel FROM tickets WHERE tracking_number = $1;

-- name: UpdateTicket :exec
UPDATE tickets
SET subject = $2, description = $3, type_id = $4, item_id = $5,
    priority = $6, status_id = $7, assignee_user_id = $8, assignee_group_id = $9,
    resolution_notes = $10, resolved_at = $11, closed_at = $12, updated_at = $13,
    pending_since = $14, sla_paused_seconds = $15, reopen_count = $16, last_reopened_at = $17, paused_seconds_at_last_reopen = $18
WHERE id = $1;

-- name: UpdateTicketRequester :exec
-- Who a ticket is for (#857). The four columns together, so a ticket never has
-- both an account and a guest address. UpdateTicket does not write them.
UPDATE tickets
SET reporter_user_id = $2, guest_email = $3, guest_name = $4, guest_phone = $5, updated_at = $6
WHERE id = $1;

-- name: IsRequesterUser :one
-- LookupRequesterByID's rule, asked on the account inside the change's
-- transaction (#857). FOR SHARE, so that a delete or disable cannot land between
-- the check and the write (the IsAssignableUser reasoning).
SELECT id FROM users
WHERE id = $1
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND NOT service_account
FOR SHARE;

-- name: UpdateTicketCTI :exec
UPDATE tickets
SET category_id = $2, type_id = $3, item_id = $4, updated_at = $5
WHERE id = $1;

-- name: CategoryExists :one
-- Whether a category id is real. Checked before a tracking number is taken,
-- because the foreign key only speaks at the INSERT — by which point the
-- number is gone and the sequence has a permanent gap. Staff and MCP were
-- never validated here; only a reporting user's category was checked, and
-- that check is about whether the category is OPEN to them, not whether it
-- exists.
SELECT EXISTS (SELECT 1 FROM categories WHERE id = $1);

-- name: CTIIsCoherent :one
-- Whether a category/type/item triple exists and hangs together: the type
-- belongs to the category, and the item belongs to the type.
--
-- One question rather than three, because the foreign keys are the only thing
-- that was asking and they speak at the INSERT — after the tracking number
-- has been taken. Verified: five refused creates advanced the sequence by
-- five. REST checked that the type belonged to the category; MCP checked
-- neither; nobody checked the item at all, and there is no composite key for
-- item-to-type, so a ticket could carry a type and an item that do not go
-- together and then be routed on that.
SELECT
    (sqlc.narg('type_id')::uuid IS NULL OR EXISTS (
        SELECT 1 FROM types ty
        WHERE ty.id = sqlc.narg('type_id') AND ty.category_id = sqlc.arg('category_id')))
    AND
    (sqlc.narg('item_id')::uuid IS NULL OR EXISTS (
        SELECT 1 FROM items it
        JOIN types t2 ON t2.id = it.type_id
        WHERE it.id = sqlc.narg('item_id')
          AND it.type_id = sqlc.narg('type_id')
          AND t2.category_id = sqlc.arg('category_id')));

-- name: ArchivedCTINode :one
-- Which level of a classification being NEWLY picked is archived: 'category',
-- 'type', 'item', or '' when none is. Highest level first, so a ticket aimed at
-- an archived category is told about the category, not the type under it.
--
-- A NULL argument means "not being picked" and is skipped; the caller passes
-- only the levels that differ from what the ticket already holds, because a
-- ticket already sitting in an archived node keeps it (#421). An id that does
-- not exist matches nothing here: CategoryExists and CTIIsCoherent refuse
-- those.
SELECT (CASE
    WHEN sqlc.narg('category_id')::uuid IS NOT NULL
         AND EXISTS (SELECT 1 FROM categories WHERE id = sqlc.narg('category_id') AND NOT active) THEN 'category'
    WHEN sqlc.narg('type_id')::uuid IS NOT NULL
         AND EXISTS (SELECT 1 FROM types WHERE id = sqlc.narg('type_id') AND NOT active) THEN 'type'
    WHEN sqlc.narg('item_id')::uuid IS NOT NULL
         AND EXISTS (SELECT 1 FROM items WHERE id = sqlc.narg('item_id') AND NOT active) THEN 'item'
    ELSE ''
END)::text AS archived_level;

-- name: UserExists :one
-- Whether a live account holds this id. Used for a supplied reporter, which
-- unlike an assignee may be any role — a ticket is filed on behalf of whoever
-- it is about.
SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND deleted_at IS NULL);

-- name: IsAssignableUser :one
-- Whether a user can be given a ticket: the account exists, is not deleted,
-- is not disabled, and is staff. A reporting user is not a queue, and neither
-- is a service user (#420): an OAuth client's identity cannot work a ticket,
-- which also keeps it out of round-robin without a check of its own.
--
-- Asked inside the assignment transaction rather than by the caller, because
-- the caller is not the only caller. The REST handler checked this and MCP
-- did not, so `assign_ticket` happily put tickets on deleted accounts and on
-- reporting users — and a check the caller makes is a check every future
-- caller has to remember to make. This one is where the write is.
-- FOR SHARE, so a delete cannot land between this check and the write.
--
-- A plain read let them interleave: the check passed, a concurrent request
-- soft-deleted the account and unassigned its tickets (finding none, because
-- this one was not written yet), and then this transaction committed the
-- assignment — leaving the ticket on a deleted account, which is the limbo
-- the unassign-on-delete work exists to prevent. The share lock makes the
-- delete wait for this transaction instead.
SELECT id FROM users
WHERE id = $1
  AND deleted_at IS NULL
  AND disabled = FALSE
  AND role IN ('staff', 'admin')
  AND NOT service_account
FOR SHARE;

-- name: IsAssignableGroup :one
-- Whether a group can be given a ticket: it exists and is not archived. An unknown
-- id used to reach the foreign key and answer 500 for what is a caller's typo.
SELECT EXISTS (SELECT 1 FROM groups WHERE id = $1 AND active);

-- name: UnassignTicketsForUser :many
-- Takes a departing user off every ticket still assigned to them, and says
-- which ones.
--
-- Deleting a user is a soft delete, so the assignee column kept pointing at a
-- row that no longer appears anywhere: the ticket showed as "Unassigned" on
-- the page (the lookup found nobody), was NOT in the unassigned queue (the
-- column was not null), and was in nobody's "assigned to me". It sat in the
-- gap between the two lists with nothing to prompt anyone to pick it up.
--
-- Only tickets that are still open are worth moving. A resolved or closed
-- ticket assigned to somebody who has left is history, and history should
-- record who actually handled it.
UPDATE tickets
SET assignee_user_id = NULL, updated_at = now()
WHERE assignee_user_id = $1
  AND resolved_at IS NULL
  AND closed_at IS NULL
RETURNING id;

-- name: ListResolvedTicketsBefore :many
-- status_id is the Resolved status's id. Without this filter, a row that
-- satisfies resolved_at < $1 but sits in a different status (a legacy row
-- moved off Resolved by old code that cleared status_id without clearing
-- resolved_at, or a Closed ticket with a stale resolved_at) is listed on
-- every sweep, locked, skipped by stillEligible, and listed again forever —
-- see #191.
SELECT id, tracking_number, subject, description, category_id, type_id, item_id, priority, status_id, assignee_user_id, assignee_group_id, reporter_user_id, guest_email, resolution_notes, resolved_at, closed_at, created_at, updated_at, guest_name, guest_phone, pending_since, sla_paused_seconds, reopen_count, last_reopened_at, paused_seconds_at_last_reopen, description_format, source_channel FROM tickets
WHERE resolved_at IS NOT NULL AND resolved_at < $1 AND status_id = $2 AND closed_at IS NULL
ORDER BY resolved_at ASC
LIMIT $3;

-- name: CreateReply :exec
-- author_id is NULL for a reply written by a guest, who has no account. That is
-- the only way it is NULL: every other path passes the acting user.
-- body_format has no column default (migration 000055), so every writer names it.
-- A copy recipient's reply names its copy row (cc_id) and carries that row's
-- address for staff (cc_email, read from the row in the same statement), and
-- its side (by_cc) is fixed here, so removing the row later changes nothing.
INSERT INTO ticket_replies (id, ticket_id, author_id, body, internal, notify_customer, created_at, body_format,
                            cc_id, cc_email, by_cc)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8,
        sqlc.narg(cc_id)::uuid,
        (SELECT c.email FROM ticket_ccs c WHERE c.id = sqlc.narg(cc_id)::uuid),
        sqlc.arg(by_cc)::boolean);

-- name: ListReplies :many
-- The author's display name comes back with the reply.
--
-- Without it the ticket page had nothing but author_id to render, and rendered
-- it: every reply from a registered account showed as a bare UUID, so a staff
-- member reading a thread could not tell who had said what. A join here rather
-- than a lookup in the browser, because the page cannot do the lookup for a
-- reporting user -- it is not allowed to list users, and should not be.
--
-- LEFT JOIN: author_id is NULL for a guest's reply, which is the one case
-- where there is genuinely no account behind the message.
--
-- author_is_requester is the reply's author being the ticket's reporter, the
-- account that asked. A link's view needs it to tell the requester from support.
SELECT r.*, u.display_name AS author_display_name,
       CAST(COALESCE(r.author_id = t.reporter_user_id, false) AS boolean) AS author_is_requester
FROM ticket_replies r
JOIN tickets t ON t.id = r.ticket_id
LEFT JOIN users u ON u.id = r.author_id
WHERE r.ticket_id = $1
ORDER BY r.created_at ASC;

-- name: GetReplyByID :one
-- One reply with what ListReplies carries beside it (the author's name, whether
-- the author is the ticket's reporter, the copy row's address), for an
-- Idempotency-Key replay, which answers with the reply as it is now.
SELECT r.*, u.display_name AS author_display_name,
       CAST(COALESCE(r.author_id = t.reporter_user_id, false) AS boolean) AS author_is_requester
FROM ticket_replies r
JOIN tickets t ON t.id = r.ticket_id
LEFT JOIN users u ON u.id = r.author_id
WHERE r.id = $1;

-- name: CreateAttachment :exec
-- A copy recipient's upload names its copy row (cc_id) and carries that row's
-- address for staff (cc_email), read from the row in the same statement (WP-20).
INSERT INTO attachments (id, ticket_id, filename, mime_type, size_bytes, storage_path, created_at,
                         detected_mime, sha256, virus_name, content_mismatch, uploaded_by_guest,
                         cc_id, cc_email)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,
        sqlc.narg(cc_id)::uuid,
        (SELECT c.email FROM ticket_ccs c WHERE c.id = sqlc.narg(cc_id)::uuid));

-- name: CountGuestAttachments :one
-- Only what a guest uploaded: staff and reporter files do not count toward the
-- guest cap (#445).
SELECT count(*) FROM attachments WHERE ticket_id = $1 AND uploaded_by_guest;

-- name: GetAttachmentByID :one
SELECT * FROM attachments WHERE id = $1;

-- name: ListAttachments :many
SELECT * FROM attachments WHERE ticket_id = $1 ORDER BY created_at ASC;

-- name: AnyAttachmentExists :one
SELECT EXISTS (SELECT 1 FROM attachments);

-- name: ListQuarantinedTicketIDs :many
-- Which of these tickets hold a file the scanner held back. One row per ticket
-- however many files, because the ticket list shows a marker, not a count. Uses
-- the attachments ticket_id index; the page is already cut, so $1 is one page.
SELECT DISTINCT ticket_id FROM attachments
WHERE ticket_id = ANY(sqlc.arg(ticket_ids)::uuid[]) AND virus_name IS NOT NULL;

-- name: CreateTicketLink :exec
-- follow_up is true only for the link the follow-up action writes (#625); it is
-- what a requester's one-follow-up cap counts.
INSERT INTO ticket_links (source_ticket_id, target_ticket_id, link_type, follow_up)
VALUES ($1, $2, $3, $4);

-- name: DeleteTicketLink :execrows
DELETE FROM ticket_links
WHERE source_ticket_id = $1 AND target_ticket_id = $2 AND link_type = $3;

-- name: ListTicketLinks :many
SELECT * FROM ticket_links
WHERE source_ticket_id = $1 OR target_ticket_id = $1;

-- name: ListStaffScopeRows :many
-- The category/type pairs the caller's groups cover, for ListTicketsFiltered's
-- scoped visibility. type_id NULL means the whole category.
SELECT gs.category_id, gs.type_id
FROM group_scopes gs
JOIN group_members gm ON gm.group_id = gs.group_id
WHERE gm.user_id = $1;

-- name: ListTicketsFiltered :many
-- The one list query: every optional filter, the visibility rule and the sort,
-- in one statement, so a caller never chooses among single-purpose queries and
-- then filters in Go. Filtering and paginating in the same statement is what
-- keeps pages full: a page fetched and then filtered returns short pages and
-- skips rows.
--
-- Visibility is three cases, not a patchable special case:
--   unrestricted   — an admin, or staff while scope enforcement is off
--   reporter_only  — a reporting user, who sees only tickets they reported
--   otherwise      — the DESIGN.md staff scope: reported by them, assigned to
--                    them, assigned to one of their groups, or in a Category/Type
--                    their groups cover. A NULL group_scopes.type_id covers every
--                    type of the category; items never factor in.
-- Every other criterion is a further AND, so a filter can only narrow what the
-- caller may already see. Nothing below widens it.
--
-- reply_hits is reply-text search (advanced search, section 2.5). It is empty
-- unless search_replies is set and the search has words. A ticket matches when
-- ONE reply holds every word, so a public reply and an internal note cannot
-- combine. include_internal comes from the actor's role and nothing else
-- (the list door decides it, viewer.IsStaff); for a requester it is false, and an internal note
-- is then never read, so it cannot decide which tickets match. The snippet read
-- (ReplyMatchesForTickets) applies the same condition.
--
-- It matches ticket_replies.body_tsv, a stored column the migration adds and a
-- trigger keeps current. The store sets search_replies false until the
-- background fill and the two indexes are done (ReplySearchReady), so this arm
-- never runs against a half-filled column.
--
-- It looks at only the reply_cap NEWEST matching replies of the tickets the
-- viewer may see, so a word in a quarter of all replies is not matched, joined
-- and deduplicated a million times over. The recency index lets the planner
-- walk replies newest first and stop; the content index serves the rare words.
-- The cap is applied AFTER the viewer's visibility, with the same predicate as
-- the main query below (rt is that ticket): applied before it, a requester's
-- own matches would be crowded out by everyone else's, and a ticket the viewer
-- may see could be missed because newer matches elsewhere used up the cap. The
-- main query still applies visibility and every filter itself, so this can
-- only narrow what it returns. Keep the two predicates in step: a store test
-- searches as a scoped member of staff and a requester with a cap of one.
--
-- exclude_reported and copied_ticket_ids are the picker's `relation` (design 2.8).
-- A requester's arm is their own reported tickets, unless exclude_reported is set
-- (relation=cc), and the tickets they are linked to as a copy recipient, read by
-- the store (ListCopiedTicketIDs) only while CCs are on and the request takes
-- them. Staff and administrators pass exclude_reported false and an empty array,
-- and their arms do not use either. The dashboard passes the same empty array:
-- it counts only the caller's own tickets.
WITH reply_hits AS (
  SELECT DISTINCT m.ticket_id FROM (
    SELECT r.ticket_id
    FROM ticket_replies r
    JOIN tickets rt ON rt.id = r.ticket_id
    WHERE sqlc.arg(search_replies)::bool
      AND sqlc.arg(search_query)::text <> ''
      AND r.body_tsv @@ to_tsquery('english', sqlc.arg(search_query)::text)
      AND (sqlc.arg(include_internal)::bool OR NOT r.internal)
      AND (
        sqlc.arg(unrestricted)::bool
        OR (
          sqlc.arg(reporter_only)::bool
          AND (
            (NOT sqlc.arg(exclude_reported)::bool AND rt.reporter_user_id = sqlc.arg(actor_id)::uuid)
            OR rt.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
          )
        )
        OR (
          NOT sqlc.arg(unrestricted)::bool
          AND NOT sqlc.arg(reporter_only)::bool
          AND (
            rt.reporter_user_id = sqlc.arg(actor_id)::uuid
            OR rt.assignee_user_id = sqlc.arg(actor_id)::uuid
            -- The same arrays as the main query's scope below, for the same reason
            -- given there, and the same rule.
            OR rt.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
            OR rt.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
            OR (rt.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
                AND (rt.category_id, rt.type_id) IN (SELECT c.id, ty.id
                    FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                    JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
          )
        )
      )
    ORDER BY r.created_at DESC, r.id
    LIMIT sqlc.arg(reply_cap)
  ) m
)
-- Single values are NULL-means-absent and arrays are cardinality(...) = 0, so
-- one prepared statement serves every combination. The store always passes a
-- non-nil array.
--
-- The SLA bucket joins the CURRENT record only and is computed only when the
-- filter or the sort asks for it (the first condition in the lateral is a
-- parameter-only test, so the planner evaluates it once, not per ticket). It is
-- a lateral join and not a correlated subquery because the planner can hash
-- join it: as a subquery, sorting by SLA took 1 s at 200k instead of 0.25 s. It
-- reproduces sla.StatusFor, the live read the list indicator shows, NOT the
-- breach stamps: StatusFor never reads them, and a target met on time keeps
-- its frozen reading. Per target, with elapsed as sla.ElapsedFrom has it
-- (the clock stops at pending_since or at the instant the target was met):
--   a met target with a frozen reading  -> that reading
--   anything else                       -> LEAST(COALESCE(pending_since, at), at)
--                                          - start - pause, with at = the met
--                                          instant, or now while outstanding
-- 0 = a target at or past 100% (red), 1 = otherwise one at or past 80%
-- (amber, exactly target_min * 48 seconds), 2 = everything else. This is the
-- third copy of the formula, after sla.ElapsedFrom and ListSLABreachCandidates;
-- TestListFiltered_SLAAgreesWithStatusFor holds it to the first.
SELECT t.id, t.tracking_number, t.subject, t.description, t.category_id, t.type_id, t.item_id, t.priority, t.status_id, t.assignee_user_id, t.assignee_group_id, t.reporter_user_id, t.guest_email, t.resolution_notes, t.resolved_at, t.closed_at, t.created_at, t.updated_at, t.guest_name, t.guest_phone, t.pending_since, t.sla_paused_seconds, t.reopen_count, t.last_reopened_at, t.paused_seconds_at_last_reopen, t.description_format, t.source_channel
FROM tickets t
LEFT JOIN LATERAL (
  SELECT CASE
           WHEN e.response   >= make_interval(mins => p.response_target_min)
             OR e.resolution >= make_interval(mins => p.resolution_target_min) THEN 0
           WHEN e.response   >= make_interval(secs => (p.response_target_min::bigint   * 48)::double precision)
             OR e.resolution >= make_interval(secs => (p.resolution_target_min::bigint * 48)::double precision) THEN 1
           ELSE 2
         END AS bucket
  FROM sla_records r
  JOIN sla_policies p ON p.id = r.policy_id
  CROSS JOIN LATERAL (
    SELECT
      CASE WHEN r.first_response_at IS NOT NULL AND r.response_elapsed_at_met_seconds IS NOT NULL
           THEN make_interval(secs => r.response_elapsed_at_met_seconds::double precision)
           ELSE LEAST(COALESCE(t.pending_since, COALESCE(r.first_response_at, sqlc.arg(now)::timestamptz)),
                      COALESCE(r.first_response_at, sqlc.arg(now)::timestamptz))
                - (COALESCE(r.started_at, t.created_at)
                   + make_interval(secs => (t.sla_paused_seconds - r.paused_seconds_at_start)::double precision))
      END AS response,
      CASE WHEN r.resolved_at IS NOT NULL AND r.resolution_elapsed_at_met_seconds IS NOT NULL
           THEN make_interval(secs => r.resolution_elapsed_at_met_seconds::double precision)
           ELSE LEAST(COALESCE(t.pending_since, COALESCE(r.resolved_at, sqlc.arg(now)::timestamptz)),
                      COALESCE(r.resolved_at, sqlc.arg(now)::timestamptz))
                - (COALESCE(r.started_at, t.created_at)
                   + make_interval(secs => (t.sla_paused_seconds - r.paused_seconds_at_start)::double precision))
      END AS resolution
  ) e
  WHERE (sqlc.arg(sla)::text <> '' OR sqlc.arg(sort_key)::text = 'sla')
    AND r.ticket_id = t.id
    AND r.superseded_at IS NULL
) sb ON TRUE
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        -- The caller's groups and the categories and types those groups cover
        -- arrive as plain arrays, read by the store just before this runs, for
        -- the reason given at mine_group_ids below. As subqueries the planner
        -- could not tell a staff member in no group from one in every group,
        -- assumed most tickets match, and walked the whole of tickets_created_at_idx
        -- discarding every row that did not: 1M tickets read 205k buffers and took
        -- 0.9 s for a staff member with 10 assignments, and the cost grew with the
        -- table. As arrays an empty set folds away and each arm that remains can
        -- use an index (reporter, assignee, group, category).
        -- TestListFiltered_ScopedVisibility holds the rule to a hand-derived answer
        -- over every kind of scope.
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        -- One type of a category: the type conjunct is what lets an index
        -- (tickets_type_id_idx) serve the arm, and the pair test is the rule.
        -- The conjunct is implied by the pair, so it never changes the answer.
        -- A ticket with no type never matches the row comparison, as it never
        -- matched gs.type_id = t.type_id.
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  -- queue: 'any' | 'mine' | 'assigned_to_me' | 'my_groups' | 'unassigned'. Set by
  -- the handler, never the caller. (#676: assigned_to_me and my_groups are the two
  -- halves of mine; held_by below splits my_groups three ways.)
  AND (
    sqlc.arg(queue)::text = 'any'
    OR (sqlc.arg(queue)::text = 'unassigned'
        AND t.assignee_user_id IS NULL AND t.assignee_group_id IS NULL)
    OR (sqlc.arg(queue)::text = 'assigned_to_me'
        AND t.assignee_user_id = sqlc.arg(actor_id)::uuid)
    OR (sqlc.arg(queue)::text = 'my_groups'
        AND t.assignee_group_id = ANY(sqlc.arg(mine_group_ids)::uuid[]))
    -- mine_group_ids is the caller's groups, read by the store just before this
    -- runs and passed as a plain array. That is deliberate: the planner cannot
    -- know how many groups a subquery will return, assumes a lot, and then walks
    -- the whole created_at index looking for rows a user with few or no
    -- assignments does not have (83-95 ms at 200k tickets for an administrator).
    -- Given the array itself it sees an empty or two-element list, and drives the
    -- queue from the two assignee indexes instead (0.8 ms).
    OR (sqlc.arg(queue)::text = 'mine' AND (
        t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(mine_group_ids)::uuid[])))
  )
  AND (cardinality(sqlc.arg(status_ids)::uuid[]) = 0 OR t.status_id = ANY(sqlc.arg(status_ids)::uuid[]))
  -- IS DISTINCT FROM, not <>: if the Closed status were ever missing the
  -- subquery is NULL, and <> would then exclude every ticket.
  AND (NOT sqlc.arg(exclude_closed)::bool
       OR t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Closed' AND s.kind = 'system'))
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (sqlc.narg(type_id)::uuid IS NULL OR t.type_id = sqlc.narg(type_id)::uuid)
  AND (sqlc.narg(item_id)::uuid IS NULL OR t.item_id = sqlc.narg(item_id)::uuid)
  AND (sqlc.narg(assignee_user_id)::uuid IS NULL OR t.assignee_user_id = sqlc.narg(assignee_user_id)::uuid)
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  -- held_by (#676): who personally holds the ticket, relative to the caller.
  -- '' is no restriction. Only the assignee user is read, never the group.
  AND (sqlc.arg(held_by)::text = ''
       OR (sqlc.arg(held_by)::text = 'nobody' AND t.assignee_user_id IS NULL)
       OR (sqlc.arg(held_by)::text = 'me' AND t.assignee_user_id = sqlc.arg(actor_id)::uuid)
       OR (sqlc.arg(held_by)::text = 'others' AND t.assignee_user_id IS NOT NULL
           AND t.assignee_user_id <> sqlc.arg(actor_id)::uuid))
  -- awaiting_reply (#675): not Resolved or Closed, and the newest public reply
  -- is not the help desk's (no reply, a guest reply with no author, or an
  -- author who is a requester, all wait for staff). The author's role is read
  -- whether or not the account is soft-deleted, on purpose: no deleted_at test.
  -- A copy recipient's reply (by_cc) is the requester's side whatever the
  -- author's role. Internal notes are never read. Staff and administrators
  -- only: the gate is Filter.AllowedFor, not this clause.
  AND (NOT sqlc.arg(awaiting_reply)::bool OR (
    t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Closed'   AND s.kind = 'system')
    AND t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Resolved' AND s.kind = 'system')
    AND NOT COALESCE((SELECT NOT r.by_cc AND u.role IN ('admin', 'staff')
                      FROM ticket_replies r LEFT JOIN users u ON u.id = r.author_id
                      WHERE r.ticket_id = t.id AND NOT r.internal
                      ORDER BY r.created_at DESC, r.id DESC LIMIT 1), false)))
  -- reopened_after (#675): server-set, the dashboard's recently reopened
  -- window. NULL is not filtered, and a never-reopened ticket has no instant.
  AND (sqlc.narg(reopened_after)::timestamptz IS NULL OR t.last_reopened_at >= sqlc.narg(reopened_after)::timestamptz)
  AND (sqlc.narg(reporter_id)::uuid IS NULL OR t.reporter_user_id = sqlc.narg(reporter_id)::uuid)
  -- requester_pattern is '%' || LIKE-escaped text || '%', built in the store.
  -- It matches the ticket's guest fields and the reporting account's name and
  -- email. Deleted and disabled accounts are included on purpose: their tickets
  -- still exist and the ticket page still names them.
  AND (sqlc.narg(requester_pattern)::text IS NULL
       OR t.guest_name ILIKE sqlc.narg(requester_pattern)::text
       OR t.guest_email ILIKE sqlc.narg(requester_pattern)::text
       -- ARRAY(subquery), not IN (subquery), so all three arms can be indexes
       -- feeding one BitmapOr (see the queue arm above for the same reason).
       OR t.reporter_user_id = ANY(ARRAY(SELECT u.id FROM users u
                                         WHERE u.display_name ILIKE sqlc.narg(requester_pattern)::text
                                            OR u.email ILIKE sqlc.narg(requester_pattern)::text)))
  AND (sqlc.narg(created_after)::timestamptz IS NULL OR t.created_at >= sqlc.narg(created_after)::timestamptz)
  AND (sqlc.narg(created_before)::timestamptz IS NULL OR t.created_at < sqlc.narg(created_before)::timestamptz)
  AND (sqlc.narg(updated_after)::timestamptz IS NULL OR t.updated_at >= sqlc.narg(updated_after)::timestamptz)
  AND (sqlc.narg(updated_before)::timestamptz IS NULL OR t.updated_at < sqlc.narg(updated_before)::timestamptz)
  AND (cardinality(sqlc.arg(source_channels)::text[]) = 0 OR t.source_channel = ANY(sqlc.arg(source_channels)::text[]))
  AND (sqlc.arg(sla)::text = ''
       OR (sqlc.arg(sla)::text = 'breached' AND sb.bucket = 0)
       OR (sqlc.arg(sla)::text = 'at_risk' AND sb.bucket = 1))
  -- `searching` says whether the caller asked for a search at all, which is
  -- NOT the same as search_query being empty. A term like "???" contains no
  -- indexable tokens, so buildSearchTSQuery yields "" — and keying off that
  -- alone made the whole clause vanish and returned every visible ticket as
  -- though each one matched. A search that tokenises to nothing must match on
  -- the tracking number or not at all.
  AND (
    NOT sqlc.arg(searching)::bool
    OR t.tracking_number ILIKE sqlc.arg(tracking_pattern)::text
    OR (
      sqlc.arg(search_query)::text <> ''
      AND t.search_vector @@ to_tsquery('english', sqlc.arg(search_query)::text)
    )
    OR t.id IN (SELECT ticket_id FROM reply_hits)
  )
-- sort_key and sort_dir come from Filter.ResolvedSort, already validated. Each
-- CASE is NULL for every row unless it is the chosen column, so exactly one of
-- them orders the result; with the parameters known the planner folds the rest
-- away. Integer ranks take their direction from a sign instead of a second term.
-- Every sort ends with created_at DESC, id, so equal rows keep a stable order
-- across pages.
ORDER BY
  CASE WHEN sqlc.arg(sort_key)::text = 'relevance' AND sqlc.arg(search_query)::text <> ''
       THEN ts_rank(t.search_vector, to_tsquery('english', sqlc.arg(search_query)::text)) END DESC,
  CASE WHEN sqlc.arg(sort_key)::text = 'number' AND sqlc.arg(sort_dir)::text = 'asc' THEN t.tracking_number END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'number' AND sqlc.arg(sort_dir)::text = 'desc' THEN t.tracking_number END DESC,
  CASE WHEN sqlc.arg(sort_key)::text = 'subject' AND sqlc.arg(sort_dir)::text = 'asc' THEN lower(t.subject) END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'subject' AND sqlc.arg(sort_dir)::text = 'desc' THEN lower(t.subject) END DESC,
  -- Status order is each status's place in (sort_order, name), looked up in an
  -- array built once per query. A join or a subquery per ticket cost 85 to
  -- 684 ms at 200k when sorting by status, and a join cost every other list too.
  CASE WHEN sqlc.arg(sort_key)::text = 'status'
       THEN array_position((SELECT array_agg(s.id ORDER BY s.sort_order, s.name) FROM statuses s), t.status_id)
            * CASE WHEN sqlc.arg(sort_dir)::text = 'asc' THEN 1 ELSE -1 END END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'priority'
       THEN (CASE t.priority WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END)
            * CASE WHEN sqlc.arg(sort_dir)::text = 'asc' THEN 1 ELSE -1 END END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'sla'
       THEN COALESCE(sb.bucket, 2) * CASE WHEN sqlc.arg(sort_dir)::text = 'asc' THEN 1 ELSE -1 END END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'created' AND sqlc.arg(sort_dir)::text = 'asc' THEN t.created_at END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'created' AND sqlc.arg(sort_dir)::text = 'desc' THEN t.created_at END DESC,
  CASE WHEN sqlc.arg(sort_key)::text = 'updated' AND sqlc.arg(sort_dir)::text = 'asc' THEN t.updated_at END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'updated' AND sqlc.arg(sort_dir)::text = 'desc' THEN t.updated_at END DESC,
  t.created_at DESC,
  t.id
LIMIT sqlc.arg(result_limit) OFFSET sqlc.arg(result_offset);

-- name: SearchTickets :many
-- ListTicketsFiltered for a request with search text: the same columns,
-- visibility, filters and sort, over the tickets that match. The text is
-- ListTicketsFiltered's except for the id sets and the join to them, and
-- TestSQL_DashboardQueriesShareTheListRule holds it to that: change one, copy
-- the change to the other. A ticket matches by number, by its own text, or by
-- one reply that holds every word (reply_hits; see the notes on the CTE
-- there). Run with a custom plan (ForceCustomPlan): how many tickets a word
-- matches decides the plan, and a generic plan cannot know it.
WITH reply_hits AS (
  SELECT DISTINCT m.ticket_id FROM (
    SELECT r.ticket_id
    FROM ticket_replies r
    JOIN tickets rt ON rt.id = r.ticket_id
    WHERE sqlc.arg(search_replies)::bool
      AND sqlc.arg(search_query)::text <> ''
      AND r.body_tsv @@ to_tsquery('english', sqlc.arg(search_query)::text)
      AND (sqlc.arg(include_internal)::bool OR NOT r.internal)
      AND (
        sqlc.arg(unrestricted)::bool
        OR (
          sqlc.arg(reporter_only)::bool
          AND (
            (NOT sqlc.arg(exclude_reported)::bool AND rt.reporter_user_id = sqlc.arg(actor_id)::uuid)
            OR rt.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
          )
        )
        OR (
          NOT sqlc.arg(unrestricted)::bool
          AND NOT sqlc.arg(reporter_only)::bool
          AND (
            rt.reporter_user_id = sqlc.arg(actor_id)::uuid
            OR rt.assignee_user_id = sqlc.arg(actor_id)::uuid
            -- The same arrays as the main query's scope below, for the same reason
            -- given there, and the same rule.
            OR rt.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
            OR rt.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
            OR (rt.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
                AND (rt.category_id, rt.type_id) IN (SELECT c.id, ty.id
                    FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                    JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
          )
        )
      )
    ORDER BY r.created_at DESC, r.id
    LIMIT sqlc.arg(reply_cap)
  ) m
),
-- One set of ids for each way a ticket can match, so each is read through its
-- own index: the number (trigram, or the covering number index under three
-- characters), the ticket's own text (search_vector) and its replies. As arms
-- of one OR none of those indexes could be used (#1163). Each arm carries the
-- visibility rule too, so a caller who sees few tickets drives from theirs.
search_hits AS (
  SELECT t.id FROM tickets t
  WHERE t.tracking_number ILIKE sqlc.arg(tracking_pattern)::text
  AND
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        -- The caller's groups and the categories and types those groups cover
        -- arrive as plain arrays, read by the store just before this runs, for
        -- the reason given at mine_group_ids below. As subqueries the planner
        -- could not tell a staff member in no group from one in every group,
        -- assumed most tickets match, and walked the whole of tickets_created_at_idx
        -- discarding every row that did not: 1M tickets read 205k buffers and took
        -- 0.9 s for a staff member with 10 assignments, and the cost grew with the
        -- table. As arrays an empty set folds away and each arm that remains can
        -- use an index (reporter, assignee, group, category).
        -- TestListFiltered_ScopedVisibility holds the rule to a hand-derived answer
        -- over every kind of scope.
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        -- One type of a category: the type conjunct is what lets an index
        -- (tickets_type_id_idx) serve the arm, and the pair test is the rule.
        -- The conjunct is implied by the pair, so it never changes the answer.
        -- A ticket with no type never matches the row comparison, as it never
        -- matched gs.type_id = t.type_id.
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  UNION
  SELECT t.id FROM tickets t
  WHERE sqlc.arg(search_query)::text <> ''
    AND t.search_vector @@ to_tsquery('english', sqlc.arg(search_query)::text)
  AND
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        -- The caller's groups and the categories and types those groups cover
        -- arrive as plain arrays, read by the store just before this runs, for
        -- the reason given at mine_group_ids below. As subqueries the planner
        -- could not tell a staff member in no group from one in every group,
        -- assumed most tickets match, and walked the whole of tickets_created_at_idx
        -- discarding every row that did not: 1M tickets read 205k buffers and took
        -- 0.9 s for a staff member with 10 assignments, and the cost grew with the
        -- table. As arrays an empty set folds away and each arm that remains can
        -- use an index (reporter, assignee, group, category).
        -- TestListFiltered_ScopedVisibility holds the rule to a hand-derived answer
        -- over every kind of scope.
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        -- One type of a category: the type conjunct is what lets an index
        -- (tickets_type_id_idx) serve the arm, and the pair test is the rule.
        -- The conjunct is implied by the pair, so it never changes the answer.
        -- A ticket with no type never matches the row comparison, as it never
        -- matched gs.type_id = t.type_id.
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  UNION
  SELECT ticket_id FROM reply_hits
)
SELECT t.id, t.tracking_number, t.subject, t.description, t.category_id, t.type_id, t.item_id, t.priority, t.status_id, t.assignee_user_id, t.assignee_group_id, t.reporter_user_id, t.guest_email, t.resolution_notes, t.resolved_at, t.closed_at, t.created_at, t.updated_at, t.guest_name, t.guest_phone, t.pending_since, t.sla_paused_seconds, t.reopen_count, t.last_reopened_at, t.paused_seconds_at_last_reopen, t.description_format, t.source_channel
FROM search_hits h
JOIN tickets t ON t.id = h.id
LEFT JOIN LATERAL (
  SELECT CASE
           WHEN e.response   >= make_interval(mins => p.response_target_min)
             OR e.resolution >= make_interval(mins => p.resolution_target_min) THEN 0
           WHEN e.response   >= make_interval(secs => (p.response_target_min::bigint   * 48)::double precision)
             OR e.resolution >= make_interval(secs => (p.resolution_target_min::bigint * 48)::double precision) THEN 1
           ELSE 2
         END AS bucket
  FROM sla_records r
  JOIN sla_policies p ON p.id = r.policy_id
  CROSS JOIN LATERAL (
    SELECT
      CASE WHEN r.first_response_at IS NOT NULL AND r.response_elapsed_at_met_seconds IS NOT NULL
           THEN make_interval(secs => r.response_elapsed_at_met_seconds::double precision)
           ELSE LEAST(COALESCE(t.pending_since, COALESCE(r.first_response_at, sqlc.arg(now)::timestamptz)),
                      COALESCE(r.first_response_at, sqlc.arg(now)::timestamptz))
                - (COALESCE(r.started_at, t.created_at)
                   + make_interval(secs => (t.sla_paused_seconds - r.paused_seconds_at_start)::double precision))
      END AS response,
      CASE WHEN r.resolved_at IS NOT NULL AND r.resolution_elapsed_at_met_seconds IS NOT NULL
           THEN make_interval(secs => r.resolution_elapsed_at_met_seconds::double precision)
           ELSE LEAST(COALESCE(t.pending_since, COALESCE(r.resolved_at, sqlc.arg(now)::timestamptz)),
                      COALESCE(r.resolved_at, sqlc.arg(now)::timestamptz))
                - (COALESCE(r.started_at, t.created_at)
                   + make_interval(secs => (t.sla_paused_seconds - r.paused_seconds_at_start)::double precision))
      END AS resolution
  ) e
  WHERE (sqlc.arg(sla)::text <> '' OR sqlc.arg(sort_key)::text = 'sla')
    AND r.ticket_id = t.id
    AND r.superseded_at IS NULL
) sb ON TRUE
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        -- The caller's groups and the categories and types those groups cover
        -- arrive as plain arrays, read by the store just before this runs, for
        -- the reason given at mine_group_ids below. As subqueries the planner
        -- could not tell a staff member in no group from one in every group,
        -- assumed most tickets match, and walked the whole of tickets_created_at_idx
        -- discarding every row that did not: 1M tickets read 205k buffers and took
        -- 0.9 s for a staff member with 10 assignments, and the cost grew with the
        -- table. As arrays an empty set folds away and each arm that remains can
        -- use an index (reporter, assignee, group, category).
        -- TestListFiltered_ScopedVisibility holds the rule to a hand-derived answer
        -- over every kind of scope.
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        -- One type of a category: the type conjunct is what lets an index
        -- (tickets_type_id_idx) serve the arm, and the pair test is the rule.
        -- The conjunct is implied by the pair, so it never changes the answer.
        -- A ticket with no type never matches the row comparison, as it never
        -- matched gs.type_id = t.type_id.
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  -- queue: 'any' | 'mine' | 'assigned_to_me' | 'my_groups' | 'unassigned'. Set by
  -- the handler, never the caller. (#676: assigned_to_me and my_groups are the two
  -- halves of mine; held_by below splits my_groups three ways.)
  AND (
    sqlc.arg(queue)::text = 'any'
    OR (sqlc.arg(queue)::text = 'unassigned'
        AND t.assignee_user_id IS NULL AND t.assignee_group_id IS NULL)
    OR (sqlc.arg(queue)::text = 'assigned_to_me'
        AND t.assignee_user_id = sqlc.arg(actor_id)::uuid)
    OR (sqlc.arg(queue)::text = 'my_groups'
        AND t.assignee_group_id = ANY(sqlc.arg(mine_group_ids)::uuid[]))
    -- mine_group_ids is the caller's groups, read by the store just before this
    -- runs and passed as a plain array. That is deliberate: the planner cannot
    -- know how many groups a subquery will return, assumes a lot, and then walks
    -- the whole created_at index looking for rows a user with few or no
    -- assignments does not have (83-95 ms at 200k tickets for an administrator).
    -- Given the array itself it sees an empty or two-element list, and drives the
    -- queue from the two assignee indexes instead (0.8 ms).
    OR (sqlc.arg(queue)::text = 'mine' AND (
        t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(mine_group_ids)::uuid[])))
  )
  AND (cardinality(sqlc.arg(status_ids)::uuid[]) = 0 OR t.status_id = ANY(sqlc.arg(status_ids)::uuid[]))
  -- IS DISTINCT FROM, not <>: if the Closed status were ever missing the
  -- subquery is NULL, and <> would then exclude every ticket.
  AND (NOT sqlc.arg(exclude_closed)::bool
       OR t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Closed' AND s.kind = 'system'))
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (sqlc.narg(type_id)::uuid IS NULL OR t.type_id = sqlc.narg(type_id)::uuid)
  AND (sqlc.narg(item_id)::uuid IS NULL OR t.item_id = sqlc.narg(item_id)::uuid)
  AND (sqlc.narg(assignee_user_id)::uuid IS NULL OR t.assignee_user_id = sqlc.narg(assignee_user_id)::uuid)
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  -- held_by (#676): who personally holds the ticket, relative to the caller.
  -- '' is no restriction. Only the assignee user is read, never the group.
  AND (sqlc.arg(held_by)::text = ''
       OR (sqlc.arg(held_by)::text = 'nobody' AND t.assignee_user_id IS NULL)
       OR (sqlc.arg(held_by)::text = 'me' AND t.assignee_user_id = sqlc.arg(actor_id)::uuid)
       OR (sqlc.arg(held_by)::text = 'others' AND t.assignee_user_id IS NOT NULL
           AND t.assignee_user_id <> sqlc.arg(actor_id)::uuid))
  -- awaiting_reply (#675): not Resolved or Closed, and the newest public reply
  -- is not the help desk's (no reply, a guest reply with no author, or an
  -- author who is a requester, all wait for staff). The author's role is read
  -- whether or not the account is soft-deleted, on purpose: no deleted_at test.
  -- A copy recipient's reply (by_cc) is the requester's side whatever the
  -- author's role. Internal notes are never read. Staff and administrators
  -- only: the gate is Filter.AllowedFor, not this clause.
  AND (NOT sqlc.arg(awaiting_reply)::bool OR (
    t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Closed'   AND s.kind = 'system')
    AND t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Resolved' AND s.kind = 'system')
    AND NOT COALESCE((SELECT NOT r.by_cc AND u.role IN ('admin', 'staff')
                      FROM ticket_replies r LEFT JOIN users u ON u.id = r.author_id
                      WHERE r.ticket_id = t.id AND NOT r.internal
                      ORDER BY r.created_at DESC, r.id DESC LIMIT 1), false)))
  -- reopened_after (#675): server-set, the dashboard's recently reopened
  -- window. NULL is not filtered, and a never-reopened ticket has no instant.
  AND (sqlc.narg(reopened_after)::timestamptz IS NULL OR t.last_reopened_at >= sqlc.narg(reopened_after)::timestamptz)
  AND (sqlc.narg(reporter_id)::uuid IS NULL OR t.reporter_user_id = sqlc.narg(reporter_id)::uuid)
  -- requester_pattern is '%' || LIKE-escaped text || '%', built in the store.
  -- It matches the ticket's guest fields and the reporting account's name and
  -- email. Deleted and disabled accounts are included on purpose: their tickets
  -- still exist and the ticket page still names them.
  AND (sqlc.narg(requester_pattern)::text IS NULL
       OR t.guest_name ILIKE sqlc.narg(requester_pattern)::text
       OR t.guest_email ILIKE sqlc.narg(requester_pattern)::text
       -- ARRAY(subquery), not IN (subquery), so all three arms can be indexes
       -- feeding one BitmapOr (see the queue arm above for the same reason).
       OR t.reporter_user_id = ANY(ARRAY(SELECT u.id FROM users u
                                         WHERE u.display_name ILIKE sqlc.narg(requester_pattern)::text
                                            OR u.email ILIKE sqlc.narg(requester_pattern)::text)))
  AND (sqlc.narg(created_after)::timestamptz IS NULL OR t.created_at >= sqlc.narg(created_after)::timestamptz)
  AND (sqlc.narg(created_before)::timestamptz IS NULL OR t.created_at < sqlc.narg(created_before)::timestamptz)
  AND (sqlc.narg(updated_after)::timestamptz IS NULL OR t.updated_at >= sqlc.narg(updated_after)::timestamptz)
  AND (sqlc.narg(updated_before)::timestamptz IS NULL OR t.updated_at < sqlc.narg(updated_before)::timestamptz)
  AND (cardinality(sqlc.arg(source_channels)::text[]) = 0 OR t.source_channel = ANY(sqlc.arg(source_channels)::text[]))
  AND (sqlc.arg(sla)::text = ''
       OR (sqlc.arg(sla)::text = 'breached' AND sb.bucket = 0)
       OR (sqlc.arg(sla)::text = 'at_risk' AND sb.bucket = 1))
-- sort_key and sort_dir come from Filter.ResolvedSort, already validated. Each
-- CASE is NULL for every row unless it is the chosen column, so exactly one of
-- them orders the result; with the parameters known the planner folds the rest
-- away. Integer ranks take their direction from a sign instead of a second term.
-- Every sort ends with created_at DESC, id, so equal rows keep a stable order
-- across pages.
ORDER BY
  CASE WHEN sqlc.arg(sort_key)::text = 'relevance' AND sqlc.arg(search_query)::text <> ''
       THEN ts_rank(t.search_vector, to_tsquery('english', sqlc.arg(search_query)::text)) END DESC,
  CASE WHEN sqlc.arg(sort_key)::text = 'number' AND sqlc.arg(sort_dir)::text = 'asc' THEN t.tracking_number END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'number' AND sqlc.arg(sort_dir)::text = 'desc' THEN t.tracking_number END DESC,
  CASE WHEN sqlc.arg(sort_key)::text = 'subject' AND sqlc.arg(sort_dir)::text = 'asc' THEN lower(t.subject) END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'subject' AND sqlc.arg(sort_dir)::text = 'desc' THEN lower(t.subject) END DESC,
  -- Status order is each status's place in (sort_order, name), looked up in an
  -- array built once per query. A join or a subquery per ticket cost 85 to
  -- 684 ms at 200k when sorting by status, and a join cost every other list too.
  CASE WHEN sqlc.arg(sort_key)::text = 'status'
       THEN array_position((SELECT array_agg(s.id ORDER BY s.sort_order, s.name) FROM statuses s), t.status_id)
            * CASE WHEN sqlc.arg(sort_dir)::text = 'asc' THEN 1 ELSE -1 END END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'priority'
       THEN (CASE t.priority WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END)
            * CASE WHEN sqlc.arg(sort_dir)::text = 'asc' THEN 1 ELSE -1 END END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'sla'
       THEN COALESCE(sb.bucket, 2) * CASE WHEN sqlc.arg(sort_dir)::text = 'asc' THEN 1 ELSE -1 END END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'created' AND sqlc.arg(sort_dir)::text = 'asc' THEN t.created_at END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'created' AND sqlc.arg(sort_dir)::text = 'desc' THEN t.created_at END DESC,
  CASE WHEN sqlc.arg(sort_key)::text = 'updated' AND sqlc.arg(sort_dir)::text = 'asc' THEN t.updated_at END ASC,
  CASE WHEN sqlc.arg(sort_key)::text = 'updated' AND sqlc.arg(sort_dir)::text = 'desc' THEN t.updated_at END DESC,
  t.created_at DESC,
  t.id
LIMIT sqlc.arg(result_limit) OFFSET sqlc.arg(result_offset);

-- name: ForceCustomPlan :exec
-- For the rest of the current transaction, plan each prepared statement for
-- the values it is run with.
SELECT set_config('plan_cache_mode', 'force_custom_plan', true);

-- name: CountTicketsFiltered :one
-- How many tickets ListTicketsFiltered would return for the same parameters,
-- without paging: the dashboard's counts (#675). It is that query with the select
-- list replaced by count(*) and everything from ORDER BY to the end removed,
-- the same reply_hits CTE, SLA lateral and WHERE, so the store fills both from
-- one function. The two are held equal by TestSQL_DashboardQueriesShareTheListRule
-- (comments and whitespace aside): change one, copy the change to the other.
WITH reply_hits AS (
  SELECT DISTINCT m.ticket_id FROM (
    SELECT r.ticket_id
    FROM ticket_replies r
    JOIN tickets rt ON rt.id = r.ticket_id
    WHERE sqlc.arg(search_replies)::bool
      AND sqlc.arg(search_query)::text <> ''
      AND r.body_tsv @@ to_tsquery('english', sqlc.arg(search_query)::text)
      AND (sqlc.arg(include_internal)::bool OR NOT r.internal)
      AND (
        sqlc.arg(unrestricted)::bool
        OR (
          sqlc.arg(reporter_only)::bool
          AND (
            (NOT sqlc.arg(exclude_reported)::bool AND rt.reporter_user_id = sqlc.arg(actor_id)::uuid)
            OR rt.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
          )
        )
        OR (
          NOT sqlc.arg(unrestricted)::bool
          AND NOT sqlc.arg(reporter_only)::bool
          AND (
            rt.reporter_user_id = sqlc.arg(actor_id)::uuid
            OR rt.assignee_user_id = sqlc.arg(actor_id)::uuid
            -- The same arrays as the main query's scope below, for the same reason
            -- given there, and the same rule.
            OR rt.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
            OR rt.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
            OR (rt.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
                AND (rt.category_id, rt.type_id) IN (SELECT c.id, ty.id
                    FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                    JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
          )
        )
      )
    ORDER BY r.created_at DESC, r.id
    LIMIT sqlc.arg(reply_cap)
  ) m
)
-- Single values are NULL-means-absent and arrays are cardinality(...) = 0, so
-- one prepared statement serves every combination. The store always passes a
-- non-nil array.
--
-- The SLA bucket joins the CURRENT record only and is computed only when the
-- filter or the sort asks for it (the first condition in the lateral is a
-- parameter-only test, so the planner evaluates it once, not per ticket). It is
-- a lateral join and not a correlated subquery because the planner can hash
-- join it: as a subquery, sorting by SLA took 1 s at 200k instead of 0.25 s. It
-- reproduces sla.StatusFor, the live read the list indicator shows, NOT the
-- breach stamps: StatusFor never reads them, and a target met on time keeps
-- its frozen reading. Per target, with elapsed as sla.ElapsedFrom has it
-- (the clock stops at pending_since or at the instant the target was met):
--   a met target with a frozen reading  -> that reading
--   anything else                       -> LEAST(COALESCE(pending_since, at), at)
--                                          - start - pause, with at = the met
--                                          instant, or now while outstanding
-- 0 = a target at or past 100% (red), 1 = otherwise one at or past 80%
-- (amber, exactly target_min * 48 seconds), 2 = everything else. This is the
-- third copy of the formula, after sla.ElapsedFrom and ListSLABreachCandidates;
-- TestListFiltered_SLAAgreesWithStatusFor holds it to the first.
SELECT count(*)
FROM tickets t
LEFT JOIN LATERAL (
  SELECT CASE
           WHEN e.response   >= make_interval(mins => p.response_target_min)
             OR e.resolution >= make_interval(mins => p.resolution_target_min) THEN 0
           WHEN e.response   >= make_interval(secs => (p.response_target_min::bigint   * 48)::double precision)
             OR e.resolution >= make_interval(secs => (p.resolution_target_min::bigint * 48)::double precision) THEN 1
           ELSE 2
         END AS bucket
  FROM sla_records r
  JOIN sla_policies p ON p.id = r.policy_id
  CROSS JOIN LATERAL (
    SELECT
      CASE WHEN r.first_response_at IS NOT NULL AND r.response_elapsed_at_met_seconds IS NOT NULL
           THEN make_interval(secs => r.response_elapsed_at_met_seconds::double precision)
           ELSE LEAST(COALESCE(t.pending_since, COALESCE(r.first_response_at, sqlc.arg(now)::timestamptz)),
                      COALESCE(r.first_response_at, sqlc.arg(now)::timestamptz))
                - (COALESCE(r.started_at, t.created_at)
                   + make_interval(secs => (t.sla_paused_seconds - r.paused_seconds_at_start)::double precision))
      END AS response,
      CASE WHEN r.resolved_at IS NOT NULL AND r.resolution_elapsed_at_met_seconds IS NOT NULL
           THEN make_interval(secs => r.resolution_elapsed_at_met_seconds::double precision)
           ELSE LEAST(COALESCE(t.pending_since, COALESCE(r.resolved_at, sqlc.arg(now)::timestamptz)),
                      COALESCE(r.resolved_at, sqlc.arg(now)::timestamptz))
                - (COALESCE(r.started_at, t.created_at)
                   + make_interval(secs => (t.sla_paused_seconds - r.paused_seconds_at_start)::double precision))
      END AS resolution
  ) e
  WHERE (sqlc.arg(sla)::text <> '' OR sqlc.arg(sort_key)::text = 'sla')
    AND r.ticket_id = t.id
    AND r.superseded_at IS NULL
) sb ON TRUE
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        -- The caller's groups and the categories and types those groups cover
        -- arrive as plain arrays, read by the store just before this runs, for
        -- the reason given at mine_group_ids below. As subqueries the planner
        -- could not tell a staff member in no group from one in every group,
        -- assumed most tickets match, and walked the whole of tickets_created_at_idx
        -- discarding every row that did not: 1M tickets read 205k buffers and took
        -- 0.9 s for a staff member with 10 assignments, and the cost grew with the
        -- table. As arrays an empty set folds away and each arm that remains can
        -- use an index (reporter, assignee, group, category).
        -- TestListFiltered_ScopedVisibility holds the rule to a hand-derived answer
        -- over every kind of scope.
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        -- One type of a category: the type conjunct is what lets an index
        -- (tickets_type_id_idx) serve the arm, and the pair test is the rule.
        -- The conjunct is implied by the pair, so it never changes the answer.
        -- A ticket with no type never matches the row comparison, as it never
        -- matched gs.type_id = t.type_id.
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  -- queue: 'any' | 'mine' | 'assigned_to_me' | 'my_groups' | 'unassigned'. Set by
  -- the handler, never the caller. (#676: assigned_to_me and my_groups are the two
  -- halves of mine; held_by below splits my_groups three ways.)
  AND (
    sqlc.arg(queue)::text = 'any'
    OR (sqlc.arg(queue)::text = 'unassigned'
        AND t.assignee_user_id IS NULL AND t.assignee_group_id IS NULL)
    OR (sqlc.arg(queue)::text = 'assigned_to_me'
        AND t.assignee_user_id = sqlc.arg(actor_id)::uuid)
    OR (sqlc.arg(queue)::text = 'my_groups'
        AND t.assignee_group_id = ANY(sqlc.arg(mine_group_ids)::uuid[]))
    -- mine_group_ids is the caller's groups, read by the store just before this
    -- runs and passed as a plain array. That is deliberate: the planner cannot
    -- know how many groups a subquery will return, assumes a lot, and then walks
    -- the whole created_at index looking for rows a user with few or no
    -- assignments does not have (83-95 ms at 200k tickets for an administrator).
    -- Given the array itself it sees an empty or two-element list, and drives the
    -- queue from the two assignee indexes instead (0.8 ms).
    OR (sqlc.arg(queue)::text = 'mine' AND (
        t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(mine_group_ids)::uuid[])))
  )
  AND (cardinality(sqlc.arg(status_ids)::uuid[]) = 0 OR t.status_id = ANY(sqlc.arg(status_ids)::uuid[]))
  -- IS DISTINCT FROM, not <>: if the Closed status were ever missing the
  -- subquery is NULL, and <> would then exclude every ticket.
  AND (NOT sqlc.arg(exclude_closed)::bool
       OR t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Closed' AND s.kind = 'system'))
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (sqlc.narg(type_id)::uuid IS NULL OR t.type_id = sqlc.narg(type_id)::uuid)
  AND (sqlc.narg(item_id)::uuid IS NULL OR t.item_id = sqlc.narg(item_id)::uuid)
  AND (sqlc.narg(assignee_user_id)::uuid IS NULL OR t.assignee_user_id = sqlc.narg(assignee_user_id)::uuid)
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  -- held_by (#676): who personally holds the ticket, relative to the caller.
  -- '' is no restriction. Only the assignee user is read, never the group.
  AND (sqlc.arg(held_by)::text = ''
       OR (sqlc.arg(held_by)::text = 'nobody' AND t.assignee_user_id IS NULL)
       OR (sqlc.arg(held_by)::text = 'me' AND t.assignee_user_id = sqlc.arg(actor_id)::uuid)
       OR (sqlc.arg(held_by)::text = 'others' AND t.assignee_user_id IS NOT NULL
           AND t.assignee_user_id <> sqlc.arg(actor_id)::uuid))
  -- awaiting_reply (#675): not Resolved or Closed, and the newest public reply
  -- is not the help desk's (no reply, a guest reply with no author, or an
  -- author who is a requester, all wait for staff). The author's role is read
  -- whether or not the account is soft-deleted, on purpose: no deleted_at test.
  -- A copy recipient's reply (by_cc) is the requester's side whatever the
  -- author's role. Internal notes are never read. Staff and administrators
  -- only: the gate is Filter.AllowedFor, not this clause.
  AND (NOT sqlc.arg(awaiting_reply)::bool OR (
    t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Closed'   AND s.kind = 'system')
    AND t.status_id IS DISTINCT FROM (SELECT s.id FROM statuses s WHERE s.name = 'Resolved' AND s.kind = 'system')
    AND NOT COALESCE((SELECT NOT r.by_cc AND u.role IN ('admin', 'staff')
                      FROM ticket_replies r LEFT JOIN users u ON u.id = r.author_id
                      WHERE r.ticket_id = t.id AND NOT r.internal
                      ORDER BY r.created_at DESC, r.id DESC LIMIT 1), false)))
  -- reopened_after (#675): server-set, the dashboard's recently reopened
  -- window. NULL is not filtered, and a never-reopened ticket has no instant.
  AND (sqlc.narg(reopened_after)::timestamptz IS NULL OR t.last_reopened_at >= sqlc.narg(reopened_after)::timestamptz)
  AND (sqlc.narg(reporter_id)::uuid IS NULL OR t.reporter_user_id = sqlc.narg(reporter_id)::uuid)
  -- requester_pattern is '%' || LIKE-escaped text || '%', built in the store.
  -- It matches the ticket's guest fields and the reporting account's name and
  -- email. Deleted and disabled accounts are included on purpose: their tickets
  -- still exist and the ticket page still names them.
  AND (sqlc.narg(requester_pattern)::text IS NULL
       OR t.guest_name ILIKE sqlc.narg(requester_pattern)::text
       OR t.guest_email ILIKE sqlc.narg(requester_pattern)::text
       -- ARRAY(subquery), not IN (subquery), so all three arms can be indexes
       -- feeding one BitmapOr (see the queue arm above for the same reason).
       OR t.reporter_user_id = ANY(ARRAY(SELECT u.id FROM users u
                                         WHERE u.display_name ILIKE sqlc.narg(requester_pattern)::text
                                            OR u.email ILIKE sqlc.narg(requester_pattern)::text)))
  AND (sqlc.narg(created_after)::timestamptz IS NULL OR t.created_at >= sqlc.narg(created_after)::timestamptz)
  AND (sqlc.narg(created_before)::timestamptz IS NULL OR t.created_at < sqlc.narg(created_before)::timestamptz)
  AND (sqlc.narg(updated_after)::timestamptz IS NULL OR t.updated_at >= sqlc.narg(updated_after)::timestamptz)
  AND (sqlc.narg(updated_before)::timestamptz IS NULL OR t.updated_at < sqlc.narg(updated_before)::timestamptz)
  AND (cardinality(sqlc.arg(source_channels)::text[]) = 0 OR t.source_channel = ANY(sqlc.arg(source_channels)::text[]))
  AND (sqlc.arg(sla)::text = ''
       OR (sqlc.arg(sla)::text = 'breached' AND sb.bucket = 0)
       OR (sqlc.arg(sla)::text = 'at_risk' AND sb.bucket = 1))
  -- `searching` says whether the caller asked for a search at all, which is
  -- NOT the same as search_query being empty. A term like "???" contains no
  -- indexable tokens, so buildSearchTSQuery yields "" — and keying off that
  -- alone made the whole clause vanish and returned every visible ticket as
  -- though each one matched. A search that tokenises to nothing must match on
  -- the tracking number or not at all.
  AND (
    NOT sqlc.arg(searching)::bool
    OR t.tracking_number ILIKE sqlc.arg(tracking_pattern)::text
    OR (
      sqlc.arg(search_query)::text <> ''
      AND t.search_vector @@ to_tsquery('english', sqlc.arg(search_query)::text)
    )
    OR t.id IN (SELECT ticket_id FROM reply_hits)
  );

-- KPI reports (#131)

-- name: LocalToday :one
-- The local date of now in tz. Run before any other KPI query so that an
-- unknown zone (SQLSTATE 22023) fails here, and the store maps it to
-- ErrUnknownTimeZone. tz is only ever a parameter of AT TIME ZONE.
SELECT (sqlc.arg(now)::timestamptz AT TIME ZONE sqlc.arg(tz)::text)::date;

-- name: TicketVolumeByDay :many
-- Per local day in tz from from_day to to_day, both included, the tickets
-- created and the tickets resolved (the dashboard's trend, #675, and the KPI
-- volume card, #131, DESIGN.md "Volume trend" and "KPI reports"). One row per
-- day, zeros included, oldest first. The visibility block is the list's, copied
-- into both arms and pinned to it by TestSQL_DashboardQueriesShareTheListRule;
-- the three filters are the list's, on the ticket's current values, and an
-- empty priorities array means no filter. The resolved arm is served by
-- tickets_done_at_idx (000068), the created arm by tickets_created_at_idx. tz
-- is only ever a parameter of AT TIME ZONE; a name Postgres does not know fails
-- with SQLSTATE 22023, which localToday has normally reported already.
WITH w AS (
  -- since_at is the instant from_day begins in tz, until_at the instant the day
  -- after to_day begins: every range test is >= since_at AND < until_at.
  SELECT sqlc.arg(from_day)::date AS from_day,
         sqlc.arg(to_day)::date AS to_day,
         (sqlc.arg(from_day)::date)::timestamp AT TIME ZONE sqlc.arg(tz)::text AS since_at,
         ((sqlc.arg(to_day)::date + 1)::timestamp) AT TIME ZONE sqlc.arg(tz)::text AS until_at
), events AS (
  SELECT (t.created_at AT TIME ZONE sqlc.arg(tz)::text)::date AS day, 1 AS created, 0 AS resolved
  FROM tickets t, w
  WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND t.created_at >= w.since_at AND t.created_at < w.until_at
  UNION ALL
  SELECT (COALESCE(t.resolved_at, t.closed_at) AT TIME ZONE sqlc.arg(tz)::text)::date, 0, 1
  FROM tickets t, w
  WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND COALESCE(t.resolved_at, t.closed_at) >= w.since_at AND COALESCE(t.resolved_at, t.closed_at) < w.until_at
)
SELECT d::date AS day, COALESCE(sum(e.created), 0)::bigint AS created, COALESCE(sum(e.resolved), 0)::bigint AS resolved
FROM w, generate_series(w.from_day::timestamp, w.to_day::timestamp, interval '1 day') AS d
LEFT JOIN events e ON e.day = d::date
GROUP BY d ORDER BY d;

-- name: KPIPeriod :one
-- The period measures of one period, current or previous (#131, DESIGN.md "KPI
-- reports", SQL): the tickets created in it, and every measure of the tickets
-- that finished in it, in one statement. The created arm is served by
-- tickets_created_at_idx, the finished arm by tickets_done_at_idx (000068); the
-- lateral is one sla_records_ticket_idx lookup per finished ticket. A ticket is
-- tracked when one of its records is current, but the breach flags read every
-- record of it, superseded ones included, so a reopen's clean clock cannot hide
-- an earlier breach. Percentiles ignore NULLs and are NULL over no rows; sqlc
-- cannot type a nullable aggregate, so they come back as 0 there and the store
-- reads "no rows" from the count beside each (resolved, first_response_count). The
-- visibility block is the list's, pinned to it by
-- TestSQL_DashboardQueriesShareTheListRule; the three filters are the list's,
-- on the ticket's current values.
WITH w AS (
  -- since_at is the instant from_day begins in tz, until_at the instant the day
  -- after to_day begins: every range test is >= since_at AND < until_at.
  SELECT (sqlc.arg(from_day)::date)::timestamp AT TIME ZONE sqlc.arg(tz)::text AS since_at,
         ((sqlc.arg(to_day)::date + 1)::timestamp) AT TIME ZONE sqlc.arg(tz)::text AS until_at
), created AS (
  SELECT count(*) AS n
  FROM tickets t, w
  WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND t.created_at >= w.since_at AND t.created_at < w.until_at
), done AS (
  SELECT GREATEST(0, EXTRACT(EPOCH FROM COALESCE(t.resolved_at, t.closed_at) - t.created_at)::bigint
                     - t.sla_paused_seconds) AS resolve_s,
         t.reopen_count > 0 AS reopened,
         s.tracked, s.response_breached, s.resolution_breached, s.first_response_s
  FROM tickets t
  CROSS JOIN w
  CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE r.superseded_at IS NULL) > 0 AS tracked,
           COALESCE(bool_or(r.response_breached_at IS NOT NULL), false) AS response_breached,
           COALESCE(bool_or(r.resolution_breached_at IS NOT NULL), false) AS resolution_breached,
           (array_agg(r.response_elapsed_at_met_seconds ORDER BY r.first_response_at, r.id)
              FILTER (WHERE r.started_at IS NULL AND r.first_response_at IS NOT NULL
                        AND r.response_elapsed_at_met_seconds IS NOT NULL))[1] AS first_response_s
    FROM sla_records r
    WHERE r.ticket_id = t.id
  ) s
  WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND COALESCE(t.resolved_at, t.closed_at) >= w.since_at
  AND COALESCE(t.resolved_at, t.closed_at) < w.until_at
)
SELECT (SELECT n FROM created)::bigint AS created,
       count(*)::bigint AS resolved,
       COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY resolve_s)), 0)::bigint AS resolve_median,
       COALESCE(round(percentile_cont(0.9) WITHIN GROUP (ORDER BY resolve_s)), 0)::bigint AS resolve_p90,
       count(first_response_s)::bigint AS first_response_count,
       COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY first_response_s)), 0)::bigint AS first_response_median,
       count(*) FILTER (WHERE tracked)::bigint AS sla_tracked,
       count(*) FILTER (WHERE tracked AND NOT response_breached AND NOT resolution_breached)::bigint AS sla_met,
       count(*) FILTER (WHERE tracked AND NOT response_breached)::bigint AS sla_response_met,
       count(*) FILTER (WHERE tracked AND NOT resolution_breached)::bigint AS sla_resolution_met,
       count(*) FILTER (WHERE reopened)::bigint AS reopened
FROM done;

-- name: KPICreatedByCategory :many
-- The tickets created in the period, by category, named as the category is now
-- (archived ones too: their tickets still exist). Largest first, then by name.
-- The visibility block and filters are KPIPeriod's.
WITH w AS (
  -- since_at is the instant from_day begins in tz, until_at the instant the day
  -- after to_day begins: every range test is >= since_at AND < until_at.
  SELECT (sqlc.arg(from_day)::date)::timestamp AT TIME ZONE sqlc.arg(tz)::text AS since_at,
         ((sqlc.arg(to_day)::date + 1)::timestamp) AT TIME ZONE sqlc.arg(tz)::text AS until_at
)
SELECT t.category_id, c.name, count(*)::bigint AS n
FROM tickets t
CROSS JOIN w
JOIN categories c ON c.id = t.category_id
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND t.created_at >= w.since_at AND t.created_at < w.until_at
GROUP BY t.category_id, c.name
ORDER BY n DESC, c.name, t.category_id;

-- name: KPICreatedByPriority :many
-- The tickets created in the period, by priority: only the priorities that have
-- tickets are rows; Go puts the four in their fixed order with zeros. The
-- visibility block and filters are KPIPeriod's.
WITH w AS (
  -- since_at is the instant from_day begins in tz, until_at the instant the day
  -- after to_day begins: every range test is >= since_at AND < until_at.
  SELECT (sqlc.arg(from_day)::date)::timestamp AT TIME ZONE sqlc.arg(tz)::text AS since_at,
         ((sqlc.arg(to_day)::date + 1)::timestamp) AT TIME ZONE sqlc.arg(tz)::text AS until_at
)
SELECT t.priority, count(*)::bigint AS n
FROM tickets t, w
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND t.created_at >= w.since_at AND t.created_at < w.until_at
GROUP BY t.priority
ORDER BY n DESC, t.priority;

-- name: KPIOpenByAge :many
-- The open tickets now (no finish instant: by the invariant migration 000028
-- repaired, exactly the tickets not in a Resolved or Closed system status) by
-- whole days of age, capped at 31, so at most 32 rows; report.BacklogBuckets
-- are applied to them in Go. Visibility block and filters are KPIPeriod's.
SELECT LEAST(floor(EXTRACT(EPOCH FROM sqlc.arg(now)::timestamptz - t.created_at) / 86400), 31)::int AS age_days,
       count(*)::bigint AS n
FROM tickets t
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND COALESCE(t.resolved_at, t.closed_at) IS NULL
GROUP BY 1
ORDER BY 1;

-- name: KPIOpenByAssignee :many
-- The open tickets now by the person holding them, named as they are now
-- (deleted and disabled people too). The row with no person has a NULL key.
-- Visibility block and filters are KPIPeriod's.
SELECT t.assignee_user_id, u.display_name, count(*)::bigint AS n
FROM tickets t
LEFT JOIN users u ON u.id = t.assignee_user_id
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND COALESCE(t.resolved_at, t.closed_at) IS NULL
GROUP BY t.assignee_user_id, u.display_name;

-- name: KPIOpenByGroup :many
-- The open tickets now by the group holding them. The row with no group has a
-- NULL key. Visibility block and filters are KPIPeriod's.
SELECT t.assignee_group_id, g.name, count(*)::bigint AS n
FROM tickets t
LEFT JOIN groups g ON g.id = t.assignee_group_id
WHERE
  -- visibility: begin
  (
    sqlc.arg(unrestricted)::bool
    OR (
      sqlc.arg(reporter_only)::bool
      AND (
        (NOT sqlc.arg(exclude_reported)::bool AND t.reporter_user_id = sqlc.arg(actor_id)::uuid)
        OR t.id = ANY(sqlc.arg(copied_ticket_ids)::uuid[])
      )
    )
    OR (
      NOT sqlc.arg(unrestricted)::bool
      AND NOT sqlc.arg(reporter_only)::bool
      AND (
        t.reporter_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_user_id = sqlc.arg(actor_id)::uuid
        OR t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)::uuid[])
        OR t.category_id = ANY(sqlc.arg(scope_category_ids)::uuid[])
        OR (t.type_id = ANY(sqlc.arg(scope_type_ids)::uuid[])
            AND (t.category_id, t.type_id) IN (SELECT c.id, ty.id
                FROM unnest(sqlc.arg(scope_type_category_ids)::uuid[]) WITH ORDINALITY AS c(id, n)
                JOIN unnest(sqlc.arg(scope_type_ids)::uuid[]) WITH ORDINALITY AS ty(id, n) ON ty.n = c.n))
      )
    )
  )
  -- visibility: end
  AND (sqlc.narg(category_id)::uuid IS NULL OR t.category_id = sqlc.narg(category_id)::uuid)
  AND (cardinality(sqlc.arg(priorities)::text[]) = 0 OR t.priority = ANY(sqlc.arg(priorities)::text[]))
  AND (sqlc.narg(assignee_group_id)::uuid IS NULL OR t.assignee_group_id = sqlc.narg(assignee_group_id)::uuid)
  AND COALESCE(t.resolved_at, t.closed_at) IS NULL
GROUP BY t.assignee_group_id, g.name;

-- name: GetPlacementNames :one
-- The names behind a ticket's classification and holder, for a Slack or Teams
-- ticket.created message: one statement, one round trip, whatever is set. A
-- NULL id, a row that is gone and a deleted account all read as '' and the
-- caller leaves that level out. An assignee's name is the display name only,
-- and a deleted account has none to show.
SELECT
    COALESCE((SELECT c.name FROM categories c WHERE c.id = sqlc.arg('category_id')::uuid), '')::text AS category,
    COALESCE((SELECT ty.name FROM types ty WHERE ty.id = sqlc.narg('type_id')::uuid), '')::text AS type_name,
    COALESCE((SELECT it.name FROM items it WHERE it.id = sqlc.narg('item_id')::uuid), '')::text AS item,
    COALESCE((SELECT g.name FROM groups g WHERE g.id = sqlc.narg('group_id')::uuid), '')::text AS group_name,
    COALESCE((SELECT u.display_name FROM users u
              WHERE u.id = sqlc.narg('user_id')::uuid AND u.deleted_at IS NULL), '')::text AS assignee;
