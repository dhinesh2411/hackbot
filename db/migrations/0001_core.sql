-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0001 — core entities
--
-- Conventions:
--   * uuid PKs generated in-database (gen_random_uuid(), core since PG13)
--   * text + CHECK instead of native enums (cheap migrations, easy API mapping)
--   * jsonb for free-form payloads (scope rules, PoCs, raw evidence)
--   * timestamptz everywhere; mutable entities carry updated_at + trigger
-- ═══════════════════════════════════════════════════════════════════════════════

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;

-- ── engagements ───────────────────────────────────────────────────────────────
CREATE TABLE engagements (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    scope_rules jsonb NOT NULL DEFAULT '{}'::jsonb
                CHECK (jsonb_typeof(scope_rules) = 'object'),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

COMMENT ON COLUMN engagements.scope_rules IS
  'Hard-gate allow/deny lists. Shape documented in docs/SCHEMA.md: '
  'allowed_domains, allowed_cidrs, allowed_ports, denied_* , allowed_schemes.';

-- ── assets ────────────────────────────────────────────────────────────────────
CREATE TABLE assets (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    engagement_id uuid NOT NULL REFERENCES engagements(id) ON DELETE CASCADE,
    type          text NOT NULL CHECK (type IN ('domain','subdomain','ip','service','endpoint')),
    value         text NOT NULL CHECK (length(btrim(value)) BETWEEN 1 AND 2048),
    parent_id     uuid REFERENCES assets(id) ON DELETE SET NULL,
    discovered_by text NOT NULL DEFAULT 'manual'
                  CHECK (length(btrim(discovered_by)) BETWEEN 1 AND 120),
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (engagement_id, type, value)
);

CREATE INDEX assets_engagement_idx ON assets (engagement_id, created_at DESC);
CREATE INDEX assets_parent_idx     ON assets (parent_id);
CREATE INDEX assets_value_lower_idx ON assets (lower(value));

-- ── llm_profiles ──────────────────────────────────────────────────────────────
-- Rows here are *inputs* to opencode's own provider/agent config. Hackbot never
-- routes LLM calls itself; it renders opencode config + child-process env vars.
CREATE TABLE llm_profiles (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name              text NOT NULL UNIQUE CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    format            text NOT NULL CHECK (format IN ('anthropic','openai','openai-compatible')),
    base_url          text NOT NULL DEFAULT '',
    model             text NOT NULL CHECK (length(btrim(model)) BETWEEN 1 AND 200),
    api_key_encrypted bytea,
    api_key_last4     text NOT NULL DEFAULT '',
    extra_headers     jsonb NOT NULL DEFAULT '{}'::jsonb
                      CHECK (jsonb_typeof(extra_headers) = 'object'),
    enabled           boolean NOT NULL DEFAULT true,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

-- ── tasks ─────────────────────────────────────────────────────────────────────
CREATE TABLE tasks (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    engagement_id   uuid NOT NULL REFERENCES engagements(id) ON DELETE CASCADE,
    goal            text NOT NULL CHECK (length(btrim(goal)) BETWEEN 1 AND 20000),
    status          text NOT NULL DEFAULT 'queued'
                    CHECK (status IN ('queued','planning','running','paused',
                                      'awaiting_approval','completed','failed','cancelled')),
    llm_profile_id  uuid REFERENCES llm_profiles(id) ON DELETE SET NULL,
    budget_tokens   bigint NOT NULL DEFAULT 0 CHECK (budget_tokens >= 0),
    budget_turns    integer NOT NULL DEFAULT 0 CHECK (budget_turns >= 0),
    tokens_used     bigint NOT NULL DEFAULT 0 CHECK (tokens_used >= 0),
    turns_used      integer NOT NULL DEFAULT 0 CHECK (turns_used >= 0),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX tasks_engagement_idx ON tasks (engagement_id, created_at DESC);
CREATE INDEX tasks_status_idx     ON tasks (status);

-- ── exploration graph ─────────────────────────────────────────────────────────
CREATE TABLE exploration_nodes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id    uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    type       text NOT NULL CHECK (type IN ('goal','intent','fact','finding','hint')),
    content    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX exploration_nodes_task_idx ON exploration_nodes (task_id, created_at);
CREATE INDEX exploration_nodes_type_idx ON exploration_nodes (task_id, type);

CREATE TABLE exploration_edges (
    from_node_id uuid NOT NULL REFERENCES exploration_nodes(id) ON DELETE CASCADE,
    to_node_id   uuid NOT NULL REFERENCES exploration_nodes(id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('spawns','derived_from','yields','proves')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (from_node_id, to_node_id, kind),
    CHECK (from_node_id <> to_node_id)
);
CREATE INDEX exploration_edges_to_idx ON exploration_edges (to_node_id);

CREATE TABLE anchors (
    node_id    uuid NOT NULL REFERENCES exploration_nodes(id) ON DELETE CASCADE,
    asset_id   uuid NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, asset_id)
);
CREATE INDEX anchors_asset_idx ON anchors (asset_id);

-- ── evidence ──────────────────────────────────────────────────────────────────
-- request/response hold the raw JSON envelope ({method,url,headers,body} /
-- {status,headers,body}). The extra derived columns exist so list/report/UI
-- queries do not have to parse jsonb.
CREATE TABLE evidence (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request     jsonb NOT NULL DEFAULT '{}'::jsonb,
    response    jsonb NOT NULL DEFAULT '{}'::jsonb,
    method      text NOT NULL DEFAULT '',
    url         text NOT NULL DEFAULT '',
    status_code integer,
    sha256      text NOT NULL DEFAULT '',
    size_bytes  bigint NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    source      text NOT NULL DEFAULT 'tool' CHECK (source IN ('tool','proxy','manual')),
    captured_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX evidence_captured_idx ON evidence (captured_at DESC);

-- ── findings ──────────────────────────────────────────────────────────────────
CREATE TABLE findings (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id     uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    node_id     uuid REFERENCES exploration_nodes(id) ON DELETE SET NULL,
    title       text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 500),
    severity    text NOT NULL DEFAULT 'info'
                CHECK (severity IN ('info','low','medium','high','critical')),
    poc         jsonb NOT NULL DEFAULT '{}'::jsonb,
    evidence_id uuid REFERENCES evidence(id) ON DELETE SET NULL,
    status      text NOT NULL DEFAULT 'unverified'
                CHECK (status IN ('unverified','verified','fixed','wont_fix')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX findings_task_idx     ON findings (task_id, created_at DESC);
CREATE INDEX findings_status_idx   ON findings (status, severity);
CREATE INDEX findings_evidence_idx ON findings (evidence_id);

-- ── sessions ──────────────────────────────────────────────────────────────────
CREATE TABLE sessions (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id             uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    agent_role          text NOT NULL CHECK (agent_role IN ('planner','worker','reporter')),
    model_profile       text NOT NULL DEFAULT '',
    parent_session_id   uuid REFERENCES sessions(id) ON DELETE CASCADE,
    opencode_session_id text,
    status              text NOT NULL DEFAULT 'starting'
                        CHECK (status IN ('starting','running','completed','failed','cancelled')),
    started_at          timestamptz NOT NULL DEFAULT now(),
    ended_at            timestamptz,
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE INDEX sessions_task_idx ON sessions (task_id, started_at);
CREATE INDEX sessions_parent_idx ON sessions (parent_session_id);
CREATE UNIQUE INDEX sessions_opencode_uniq ON sessions (opencode_session_id)
    WHERE opencode_session_id IS NOT NULL;

-- ── tool calls + approvals ────────────────────────────────────────────────────
CREATE TABLE tool_calls (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id    uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    tool_name     text NOT NULL CHECK (length(btrim(tool_name)) BETWEEN 1 AND 200),
    input         jsonb NOT NULL DEFAULT '{}'::jsonb,
    output        jsonb,
    approved      boolean NOT NULL DEFAULT false,
    status        text NOT NULL DEFAULT 'pending_approval'
                  CHECK (status IN ('pending_approval','approved','denied','running',
                                    'completed','failed','scope_blocked')),
    target        text NOT NULL DEFAULT '',
    scope_verdict jsonb,
    error         text NOT NULL DEFAULT '',
    started_at    timestamptz,
    finished_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tool_calls_session_idx ON tool_calls (session_id, created_at);
CREATE INDEX tool_calls_status_idx  ON tool_calls (status, created_at);

CREATE TABLE approvals (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tool_call_id  uuid NOT NULL REFERENCES tool_calls(id) ON DELETE CASCADE,
    rule_matched  text,
    decided_by    text CHECK (decided_by IS NULL OR decided_by IN ('human','rule','system')),
    decision      text NOT NULL DEFAULT 'pending'
                  CHECK (decision IN ('pending','approved','denied','expired')),
    reason        text NOT NULL DEFAULT '',
    expires_at    timestamptz,
    decided_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((decision = 'pending') = (decided_at IS NULL))
);
CREATE INDEX approvals_tool_call_idx ON approvals (tool_call_id, created_at DESC);
CREATE INDEX approvals_pending_idx   ON approvals (created_at) WHERE decision = 'pending';

-- ── updated_at triggers ───────────────────────────────────────────────────────
CREATE TRIGGER engagements_touch BEFORE UPDATE ON engagements
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER tasks_touch BEFORE UPDATE ON tasks
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER findings_touch BEFORE UPDATE ON findings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER llm_profiles_touch BEFORE UPDATE ON llm_profiles
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
