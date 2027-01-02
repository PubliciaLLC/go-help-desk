-- Deliberately a no-op. The marker must survive a rollback: a 1.2 binary never
-- reads the check row, and a 1.3 start during the down chain must keep waiting
-- rather than seal the plaintext again. 000078's down drops the whole table, so
-- nothing here needs undoing. The constraint stays too; the up is idempotent.
SELECT 1;
