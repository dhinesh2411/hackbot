-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0007 — phase 3 product surface: multi-LLM workers, retests, replays,
-- evidence task scope for Traffic.
-- ═══════════════════════════════════════════════════════════════════════════════

-- Multi-LLM worker assignment: ordered profile list + rotation toggle.
ALTER TABLE tasks ADD COLUMN worker_rotation_enabled boolean NOT NULL DEFAULT false;

CREATE TABLE task_llm_profiles (
    task_id        uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    position       integer NOT NULL CHECK (position >= 0),
    llm_profile_id uuid NOT NULL REFERENCES llm_profiles(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, position),
    UNIQUE (task_id, llm_profile_id)
);
CREATE INDEX task_llm_profiles_task_idx ON task_llm_profiles (task_id, position);

-- Evidence scope for the Traffic screen (backfilled from tool calls).
ALTER TABLE evidence ADD COLUMN task_id uuid REFERENCES tasks(id) ON DELETE SET NULL;
CREATE INDEX evidence_task_idx ON evidence (task_id, captured_at DESC);
UPDATE evidence e
SET task_id = x.task_id
FROM (
    SELECT tc.evidence_id, min(s.task_id::text)::uuid AS task_id
    FROM tool_calls tc
    JOIN sessions s ON s.id = tc.session_id
    WHERE tc.evidence_id IS NOT NULL
    GROUP BY tc.evidence_id
) x
WHERE e.id = x.evidence_id AND e.task_id IS NULL;

-- Dedicated retester sessions (reporter role) and their verdicts.
CREATE TABLE finding_retests (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    finding_id  uuid NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    session_id  uuid REFERENCES sessions(id) ON DELETE SET NULL,
    verdict     text CHECK (verdict IS NULL OR verdict IN ('still_reproducible','fixed','cannot_confirm')),
    evidence_id uuid REFERENCES evidence(id) ON DELETE SET NULL,
    notes       text NOT NULL DEFAULT '',
    status      text NOT NULL DEFAULT 'running' CHECK (status IN ('running','completed','failed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX finding_retests_finding_idx ON finding_retests (finding_id, created_at DESC);

-- Replays of stored evidence through the normal gate, executed server-side.
CREATE TABLE replays (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id            uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    evidence_id        uuid NOT NULL REFERENCES evidence(id) ON DELETE CASCADE,
    finding_id         uuid REFERENCES findings(id) ON DELETE SET NULL,
    session_id         uuid REFERENCES sessions(id) ON DELETE SET NULL,
    tool_call_id       uuid REFERENCES tool_calls(id) ON DELETE SET NULL,
    status             text NOT NULL DEFAULT 'running'
                       CHECK (status IN ('running','pending_approval','completed','denied','failed')),
    result_evidence_id uuid REFERENCES evidence(id) ON DELETE SET NULL,
    error              text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    finished_at        timestamptz
);
CREATE INDEX replays_task_idx ON replays (task_id, created_at DESC);
