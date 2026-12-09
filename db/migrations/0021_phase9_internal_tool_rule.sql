-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0021 — auto-approve the OOB token/hit tool
-- ═══════════════════════════════════════════════════════════════════════════════

UPDATE approval_rules
SET pattern = '^hackbot_(submit_intents|submit_worker_report|record_finding|list_findings|oob|h1_search) ',
    pattern_jsonb = to_jsonb('^hackbot_(submit_intents|submit_worker_report|record_finding|list_findings|oob|h1_search) '::text)
WHERE name = 'auto-approve-hackbot-internal';
