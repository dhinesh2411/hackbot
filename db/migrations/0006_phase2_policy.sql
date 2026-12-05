-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0006 — auto-approve the plugin's internal (non-network) tools
--
-- The opencode plugin routes even internal tools through the gate so every
-- action is audited. These three never touch a target, so they are approved by
-- rule; http_request/run_command still require a human unless another rule
-- matches.
-- ═══════════════════════════════════════════════════════════════════════════════

INSERT INTO approval_rules
    (name, priority, match_type, pattern, tool_pattern, effect,
     auto_decision, pattern_jsonb, created_by)
VALUES (
    'auto-approve-hackbot-internal',
    5,
    'regex',
    '^hackbot_(submit_intents|submit_worker_report|record_finding) ',
    'hackbot_*',
    'auto_approve',
    'approve',
    to_jsonb('^hackbot_(submit_intents|submit_worker_report|record_finding) '::text),
    'system'
)
ON CONFLICT (name) DO NOTHING;
