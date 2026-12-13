-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0027 — auto-approve the read-only red-team arsenal tools
--
-- hackbot_redteam_arsenal and hackbot_redteam_playbook only read the bundled
-- catalog and a generated runbook. Like the other internal tools they never
-- touch a target and should not need a human click in manual/semi tasks.
-- Full-auto is already silent; scope is unaffected because IsInternal tools
-- have no network targets.
-- ═══════════════════════════════════════════════════════════════════════════════

UPDATE approval_rules
SET pattern = '^hackbot_(submit_intents|submit_worker_report|record_finding|list_findings|oob|h1_search|redteam_arsenal|redteam_playbook) ',
    pattern_jsonb = to_jsonb('^hackbot_(submit_intents|submit_worker_report|record_finding|list_findings|oob|h1_search|redteam_arsenal|redteam_playbook) '::text)
WHERE name = 'auto-approve-hackbot-internal';
