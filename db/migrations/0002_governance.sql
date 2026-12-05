-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0002 — approval policy, HITL chat, per-role model selection
-- ═══════════════════════════════════════════════════════════════════════════════

-- The approval-rule table referenced by the tool-call interception middleware.
-- Matching is performed against the *canonical tool string*:
--   structured HTTP : "GET https://app.example.com/api/users"
--   shell           : the raw command line
--   other           : "<tool_name> {<compact json>}"
-- `tool_pattern` is an optional glob (`*`, `http_*`) applied first.
CREATE TABLE approval_rules (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name          text NOT NULL UNIQUE CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    priority      integer NOT NULL DEFAULT 100,
    match_type    text NOT NULL CHECK (match_type IN ('string','regex','argv_prefix')),
    pattern       text NOT NULL CHECK (length(pattern) >= 1),
    tool_pattern  text NOT NULL DEFAULT '*',
    effect        text NOT NULL CHECK (effect IN ('auto_approve','require_approval','deny')),
    engagement_id uuid REFERENCES engagements(id) ON DELETE CASCADE,
    enabled       boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (engagement_id IS NULL OR effect <> 'deny' OR true) -- placeholder, kept simple
);
CREATE INDEX approval_rules_eval_idx ON approval_rules (enabled, priority, created_at);
CREATE INDEX approval_rules_engagement_idx ON approval_rules (engagement_id);

-- Human-in-the-loop chat panel per task. Feeds the planner session later.
CREATE TABLE task_messages (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id    uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('human','agent','system')),
    content    text NOT NULL CHECK (length(content) BETWEEN 1 AND 100000),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX task_messages_task_idx ON task_messages (task_id, created_at);

-- "pick llm_profile(s)" per task: planner can differ from worker/reporter.
-- tasks.llm_profile_id remains the default/planner profile.
CREATE TABLE task_profiles (
    task_id        uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    agent_role     text NOT NULL CHECK (agent_role IN ('planner','worker','reporter')),
    llm_profile_id uuid NOT NULL REFERENCES llm_profiles(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, agent_role)
);
