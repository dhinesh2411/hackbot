-- Phase 7: skills, custom agent definitions, per-task role skill attachments,
-- and exact session debug snapshots for the "is my toolset/skill reaching the
-- model?" view.

CREATE TABLE skills (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    description text NOT NULL DEFAULT '',
    source      text NOT NULL DEFAULT 'imported'
                  CHECK (source IN ('builtin','imported','ai-generated')),
    content     text NOT NULL DEFAULT '',
    files       jsonb NOT NULL DEFAULT '[]'::jsonb
                  CHECK (jsonb_typeof(files) = 'array'),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER skills_touch BEFORE UPDATE ON skills
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO skills (name, description, source, content) VALUES
('scope-first-triage',
 'Built-in: always confirm scope and evidence before recording a finding.',
 'builtin',
 '# Scope-first triage

1. Confirm the target is in the engagement scope before any request.
2. Prefer one deterministic proof over broad scanning.
3. Capture the exact request/response as evidence before recording a finding.
4. For high/critical findings, bind the evidence_id; never invent one.
5. Stop and report if the gate denies scope.')
ON CONFLICT (name) DO NOTHING;

CREATE TABLE agent_definitions (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL UNIQUE CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    base_role        text NOT NULL CHECK (base_role IN ('planner','worker','reporter')),
    system_prompt    text NOT NULL DEFAULT '',
    tool_ids         jsonb NOT NULL DEFAULT '[]'::jsonb
                       CHECK (jsonb_typeof(tool_ids) = 'array'),
    skill_ids        jsonb NOT NULL DEFAULT '[]'::jsonb
                       CHECK (jsonb_typeof(skill_ids) = 'array'),
    llm_profile_id   uuid REFERENCES llm_profiles(id) ON DELETE SET NULL,
    created_by       text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER agent_definitions_touch BEFORE UPDATE ON agent_definitions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE task_role_skills (
    task_id  uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    role     text NOT NULL CHECK (role IN ('planner','worker','reporter')),
    skill_id uuid NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, role, skill_id)
);

CREATE TABLE session_debug (
    session_id   uuid PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    system_prompt text NOT NULL DEFAULT '',
    user_prompt   text NOT NULL DEFAULT '',
    tools         jsonb NOT NULL DEFAULT '[]'::jsonb,
    skills        jsonb NOT NULL DEFAULT '[]'::jsonb,
    model         text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now()
);
