-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0022 — report-grade finding fields
-- ═══════════════════════════════════════════════════════════════════════════════

ALTER TABLE findings ADD COLUMN cvss_vector text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN cvss_score double precision;
ALTER TABLE findings ADD COLUMN vrt text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN cwe text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN remediation text NOT NULL DEFAULT '';

ALTER TABLE findings ADD CONSTRAINT findings_cvss_score_check
    CHECK (cvss_score IS NULL OR (cvss_score >= 0 AND cvss_score <= 10));
ALTER TABLE findings ADD CONSTRAINT findings_cvss_vector_check
    CHECK (length(cvss_vector) <= 200);
ALTER TABLE findings ADD CONSTRAINT findings_vrt_check
    CHECK (length(vrt) <= 120);
ALTER TABLE findings ADD CONSTRAINT findings_cwe_check
    CHECK (length(cwe) <= 40);
ALTER TABLE findings ADD CONSTRAINT findings_remediation_check
    CHECK (length(remediation) <= 10000);
