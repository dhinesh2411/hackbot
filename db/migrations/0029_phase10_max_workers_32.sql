-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0029 — raise the task worker ceiling
--
-- The API and UI now allow up to 32 parallel worker sessions on a 32 GB host.
-- Keep the database constraint in sync with the validation.
-- ═══════════════════════════════════════════════════════════════════════════════

ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_max_workers_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_max_workers_check CHECK (max_workers BETWEEN 1 AND 32);
