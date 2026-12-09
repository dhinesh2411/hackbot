-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0019 — auto-approve the read-only task-findings listing tool
--
-- hackbot_list_findings never touches a target; like the other internal plugin
-- tools it should not need a human click in manual-approval tasks.
-- ═══════════════════════════════════════════════════════════════════════════════

UPDATE approval_rules
SET pattern = '^hackbot_(submit_intents|submit_worker_report|record_finding|list_findings) ',
    pattern_jsonb = to_jsonb('^hackbot_(submit_intents|submit_worker_report|record_finding|list_findings) '::text)
WHERE name = 'auto-approve-hackbot-internal';
