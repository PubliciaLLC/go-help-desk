-- Deliberately a no-op. The up step cannot be told apart afterwards from an
-- administrator who chose "on" (or saved it on a beta database), so a DELETE
-- would also erase real choices. The rows are plain settings that 1.2 never
-- reads.
SELECT 1;
