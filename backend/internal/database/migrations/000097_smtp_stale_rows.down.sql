-- No-op. The rows removed by the up migration were stale and are not restored:
-- the values that were there cannot be known again, and the rows must not come
-- back with a stale value that would change what is sent.
SELECT 1;
