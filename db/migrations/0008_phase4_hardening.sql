-- Phase 4 hardening: explicit terminal stall state, human-readable task errors,
-- and per-session LLM profile attribution for the operator health view.

ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_status_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_status_check
    CHECK (status IN ('queued','planning','running','paused','awaiting_approval',
                      'completed','failed','cancelled','stalled'));

ALTER TABLE tasks ADD COLUMN error text NOT NULL DEFAULT '';

ALTER TABLE sessions ADD COLUMN llm_profile_id uuid REFERENCES llm_profiles(id) ON DELETE SET NULL;
CREATE INDEX sessions_llm_profile_idx ON sessions (llm_profile_id, started_at DESC);
