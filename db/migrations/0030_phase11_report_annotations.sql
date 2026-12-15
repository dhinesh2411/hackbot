-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0030 — evidence annotations + fix-bypass retest verdict
-- ═══════════════════════════════════════════════════════════════════════════════

ALTER TABLE evidence
    ADD COLUMN annotations jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE finding_retests DROP CONSTRAINT IF EXISTS finding_retests_verdict_check;
ALTER TABLE finding_retests
    ADD CONSTRAINT finding_retests_verdict_check
    CHECK (verdict IS NULL OR verdict IN ('still_reproducible','fixed','cannot_confirm','bypass_found'));
