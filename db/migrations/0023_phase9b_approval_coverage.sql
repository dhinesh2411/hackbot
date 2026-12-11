-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0023 — three approval modes + persisted finding endpoint identity
--
-- manual: only explicit approval rules (and their internal tools) auto-approve.
-- semi:   safe registry tools auto-approve; risky tools need a human.
-- auto:   everything auto-approves (scope still enforced), including opaque
--         run_command and destructive tools.
--
-- Existing "manual" tasks keep their old safe-auto behavior by becoming "semi".
-- ═══════════════════════════════════════════════════════════════════════════════

ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_approval_mode_check;
UPDATE tasks SET approval_mode = 'semi' WHERE approval_mode = 'manual';
ALTER TABLE tasks ADD CONSTRAINT tasks_approval_mode_check
    CHECK (approval_mode IN ('manual','semi','auto'));

ALTER TABLE findings ADD COLUMN endpoint text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN method text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN path text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN param text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN vulnerability_class text NOT NULL DEFAULT '';
CREATE INDEX findings_endpoint_idx ON findings (endpoint, method, path);

ALTER TABLE endpoints DROP CONSTRAINT IF EXISTS endpoints_source_check;
ALTER TABLE endpoints ADD CONSTRAINT endpoints_source_check
    CHECK (source IN ('httpx','katana','nuclei','openapi','graphql','js','evidence','finding','manual'));
