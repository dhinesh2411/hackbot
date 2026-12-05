-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0004 — starter approval policy (global, editable via API)
--
-- Deliberately conservative:
--   * destructive host-level commands are hard-denied
--   * idempotent HTTP reads are auto-approved (still subject to the scope gate)
--   * everything else falls through to "require human approval"
-- ═══════════════════════════════════════════════════════════════════════════════

INSERT INTO approval_rules (name, priority, match_type, pattern, tool_pattern, effect) VALUES
    (
        'deny-destructive-shell',
        10,
        'regex',
        '(?i)(^|[;&|]|&&|\|\|)\s*(rm\s+-[a-zA-Z]*[rRfF]|mkfs(\.\w+)?|wipefs|shred|dd\s+if=|shutdown|reboot|poweroff|halt)\b',
        '*',
        'deny'
    ),
    (
        'auto-approve-http-read',
        100,
        'regex',
        '^(GET|HEAD|OPTIONS) https?://[^\s]+$',
        '*',
        'auto_approve'
    )
ON CONFLICT (name) DO NOTHING;
