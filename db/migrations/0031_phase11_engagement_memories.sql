-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0031 — engagement learning memory
--
-- Findings and retests automatically leave short lessons here. The planner
-- feeds recent memories into later tasks in the same engagement.
-- ═══════════════════════════════════════════════════════════════════════════════

CREATE TABLE engagement_memories (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    engagement_id uuid NOT NULL REFERENCES engagements(id) ON DELETE CASCADE,
    task_id       uuid REFERENCES tasks(id) ON DELETE SET NULL,
    finding_id    uuid REFERENCES findings(id) ON DELETE SET NULL,
    kind          text NOT NULL DEFAULT 'note'
                  CHECK (kind IN ('finding','retest','note','blocker','technique')),
    title         text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 300),
    content       text NOT NULL CHECK (length(btrim(content)) BETWEEN 1 AND 20000),
    tags          jsonb NOT NULL DEFAULT '[]'::jsonb,
    dedupe_key    text NOT NULL UNIQUE,
    created_by    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX engagement_memories_engagement_idx
    ON engagement_memories (engagement_id, created_at DESC);
