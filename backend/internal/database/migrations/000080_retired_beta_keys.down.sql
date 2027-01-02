-- No inverse. The up migration deleted rows for settings that were retired
-- before any release: their values were never read, and a deleted value cannot
-- be restored (a sealed one was not kept in plaintext). Nothing is restored
-- here, and running up again finds nothing left to delete.
SELECT 1;
