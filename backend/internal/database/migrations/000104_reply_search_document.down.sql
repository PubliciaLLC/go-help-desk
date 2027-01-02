DROP TRIGGER IF EXISTS ticket_replies_ticket_doc_trg ON ticket_replies;
DROP FUNCTION IF EXISTS ticket_replies_ticket_doc();
DROP AGGREGATE IF EXISTS ticket_reply_doc_agg(tsvector);
DROP FUNCTION IF EXISTS ticket_reply_doc(tsvector, tsvector);
ALTER TABLE tickets
    DROP COLUMN IF EXISTS reply_tsv_public,
    DROP COLUMN IF EXISTS reply_tsv_internal;
ALTER TABLE tickets ALTER COLUMN search_vector SET STATISTICS -1;
