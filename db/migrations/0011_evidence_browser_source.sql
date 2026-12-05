-- Phase 6: Playwright browser network captures are first-class evidence.
ALTER TABLE evidence DROP CONSTRAINT IF EXISTS evidence_source_check;
ALTER TABLE evidence ADD CONSTRAINT evidence_source_check
    CHECK (source IN ('tool','proxy','manual','browser'));
