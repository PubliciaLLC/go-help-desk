-- Per-ticket reply search (#1163). Each ticket carries the words of its public
-- replies and, apart, of its internal notes, so a search is one condition on
-- tickets: Postgres can then choose, from how common the word is, between
-- reading the indexes and walking the sort order until the page is full.
--
-- The words only narrow the search. "One reply holds every word" is still
-- decided against ticket_replies.body_tsv, so the columns may hold more than
-- the replies do but never less.
--
-- This migration changes no existing row and builds no index: the server fills
-- the columns and builds the indexes in the background
-- (internal/database/replyindex), as it does for body_tsv (000062). Every
-- statement is idempotent: the pre-build command runs this file against a 1.2
-- database, and the migration runs it again.
ALTER TABLE tickets
    ADD COLUMN IF NOT EXISTS reply_tsv_public tsvector,
    ADD COLUMN IF NOT EXISTS reply_tsv_internal tsvector;

-- The planner picks between the two plans from these statistics. At the default
-- target a word it has not sampled is guessed too common.
ALTER TABLE tickets ALTER COLUMN search_vector SET STATISTICS 1000;
ALTER TABLE tickets ALTER COLUMN reply_tsv_public SET STATISTICS 1000;
ALTER TABLE tickets ALTER COLUMN reply_tsv_internal SET STATISTICS 1000;

-- A ticket's words plus one reply's. Positions are dropped: nothing asks these
-- columns for a phrase. A tsvector may not pass 1 MB, which a long thread of
-- pasted logs can reach, and failing there would refuse the reply. Past 700 kB
-- the words are replaced by one mark no text produces (it holds a space), which
-- every search also asks for, so such a ticket has its replies read directly.
CREATE OR REPLACE FUNCTION ticket_reply_doc(doc tsvector, added tsvector) RETURNS tsvector
LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE
    merged tsvector;
BEGIN
    IF doc @@ ''' overflow'''::tsquery THEN
        RETURN doc;
    END IF;
    merged := coalesce(doc, ''::tsvector) || strip(coalesce(added, ''::tsvector));
    IF pg_column_size(merged) > 700000 THEN
        RETURN array_to_tsvector(ARRAY[' overflow']);
    END IF;
    RETURN merged;
END $$;

CREATE OR REPLACE AGGREGATE ticket_reply_doc_agg(tsvector) (SFUNC = ticket_reply_doc, STYPE = tsvector);

-- AFTER, so body_tsv has been set by the trigger of 000062. One UPDATE whose
-- new value is computed from the row's own, so replies that arrive together
-- are all kept.
CREATE OR REPLACE FUNCTION ticket_replies_ticket_doc() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.internal THEN
        UPDATE tickets SET reply_tsv_internal = ticket_reply_doc(reply_tsv_internal, NEW.body_tsv) WHERE id = NEW.ticket_id;
    ELSE
        UPDATE tickets SET reply_tsv_public = ticket_reply_doc(reply_tsv_public, NEW.body_tsv) WHERE id = NEW.ticket_id;
    END IF;
    RETURN NULL;
END $$;

DROP TRIGGER IF EXISTS ticket_replies_ticket_doc_trg ON ticket_replies;
CREATE TRIGGER ticket_replies_ticket_doc_trg
    AFTER INSERT OR UPDATE OF body ON ticket_replies
    FOR EACH ROW EXECUTE FUNCTION ticket_replies_ticket_doc();

-- The indexes the capped reply search used. Nothing reads them now.
DROP INDEX IF EXISTS ticket_replies_body_tsv_idx, ticket_replies_created_at_idx;
