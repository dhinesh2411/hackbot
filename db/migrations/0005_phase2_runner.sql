-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0005 — phase 2: agent runner, usage budgets, tool-call evidence links
-- ═══════════════════════════════════════════════════════════════════════════════

-- Concurrency knob for the planner loop.
ALTER TABLE tasks ADD COLUMN max_workers integer NOT NULL DEFAULT 1
    CHECK (max_workers BETWEEN 1 AND 8);
ALTER TABLE tasks ADD COLUMN started_at timestamptz;
ALTER TABLE tasks ADD COLUMN finished_at timestamptz;

-- Worker sessions point at the intent node they execute; error is for the UI.
ALTER TABLE sessions ADD COLUMN intent_node_id uuid
    REFERENCES exploration_nodes(id) ON DELETE SET NULL;
ALTER TABLE sessions ADD COLUMN error text NOT NULL DEFAULT '';

-- Link the tool call to the evidence it produced (HTTP tools).
ALTER TABLE tool_calls ADD COLUMN evidence_id uuid
    REFERENCES evidence(id) ON DELETE SET NULL;
ALTER TABLE tool_calls ADD COLUMN raw_event jsonb;

-- Attribute human decisions (single admin today, per-user audit tomorrow).
ALTER TABLE approvals ADD COLUMN decided_by_user text;

-- Native provider profiles let opencode use its own configured providers
-- (auth lives in opencode), while the model id still comes from llm_profiles.
ALTER TABLE llm_profiles DROP CONSTRAINT IF EXISTS llm_profiles_format_check;
ALTER TABLE llm_profiles ADD CONSTRAINT llm_profiles_format_check
    CHECK (format IN ('anthropic', 'openai', 'openai-compatible', 'native'));

-- ── approval_rules: jsonb patterns + explicit auto decision ──────────────────
ALTER TABLE approval_rules
    ADD COLUMN pattern_jsonb jsonb,
    ADD COLUMN auto_decision text
        CHECK (auto_decision IS NULL OR auto_decision IN ('approve', 'deny')),
    ADD COLUMN created_by text NOT NULL DEFAULT 'system';

UPDATE approval_rules SET
    pattern_jsonb = CASE
        WHEN match_type = 'argv_prefix'
            THEN to_jsonb(string_to_array(btrim(pattern), ' '))
        ELSE to_jsonb(pattern)
    END,
    auto_decision = CASE effect
        WHEN 'auto_approve' THEN 'approve'
        WHEN 'deny'         THEN 'deny'
        ELSE NULL
    END;

-- Phase-1 argv_prefix rules may contain flags. The new "flags ignored" matcher
-- would broaden them, so downgrade those to human review rather than silently
-- auto-approving more than the operator intended.
UPDATE approval_rules
SET auto_decision = NULL, effect = 'require_approval'
WHERE match_type = 'argv_prefix' AND pattern ~ '(^|\s)-';

ALTER TABLE approval_rules ALTER COLUMN pattern_jsonb SET NOT NULL;
ALTER TABLE approval_rules ADD CONSTRAINT approval_rules_pattern_shape CHECK (
    (match_type = 'argv_prefix' AND jsonb_typeof(pattern_jsonb) = 'array')
    OR (match_type IN ('string', 'regex') AND jsonb_typeof(pattern_jsonb) = 'string')
);

-- ── per-session LLM usage ─────────────────────────────────────────────────────
CREATE TABLE llm_usage (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id    uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    tokens     bigint NOT NULL DEFAULT 0 CHECK (tokens >= 0),
    turns      integer NOT NULL DEFAULT 0 CHECK (turns >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id)
);
CREATE INDEX llm_usage_task_idx ON llm_usage (task_id);

CREATE INDEX tool_calls_evidence_idx ON tool_calls (evidence_id);
