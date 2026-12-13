-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0028 — coverage profile
--
-- The full endpoint × class × principal matrix is intentionally deep. Events
-- with a short window need a smaller, applicable matrix. The profile controls
-- which classes are counted/displayed; evidence and findings may still use any
-- canonical class.
-- ═══════════════════════════════════════════════════════════════════════════════

ALTER TABLE engagements
    ADD COLUMN coverage_profile text NOT NULL DEFAULT 'standard'
    CHECK (coverage_profile IN ('quick', 'standard', 'deep'));
