-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0025 — attach a custom agent definition to a task role
-- ═══════════════════════════════════════════════════════════════════════════════

CREATE TABLE task_agents (
    task_id             uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    role                text NOT NULL CHECK (role IN ('planner','worker','reporter')),
    agent_definition_id uuid NOT NULL REFERENCES agent_definitions(id) ON DELETE CASCADE,
    created_at          timestamp with time zone NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, role)
);

CREATE INDEX task_agents_definition_idx ON task_agents (agent_definition_id);
