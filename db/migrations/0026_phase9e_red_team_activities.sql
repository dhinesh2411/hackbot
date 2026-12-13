-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0026 — engagement-scoped red-team activities
-- ═══════════════════════════════════════════════════════════════════════════════

CREATE TABLE red_team_activities (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    engagement_id     uuid NOT NULL REFERENCES engagements(id) ON DELETE CASCADE,
    name              text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    objective         text NOT NULL DEFAULT '',
    adversary_profile text NOT NULL DEFAULT '',
    rules_of_engagement text NOT NULL DEFAULT '',
    authorization_ref text NOT NULL DEFAULT '',
    phases            jsonb NOT NULL DEFAULT '[]'::jsonb
                        CHECK (jsonb_typeof(phases) = 'array'),
    status            text NOT NULL DEFAULT 'draft'
                        CHECK (status IN ('draft','approved','active','paused','complete','archived')),
    created_by        text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX red_team_activities_engagement_idx
    ON red_team_activities (engagement_id, created_at DESC);

CREATE TRIGGER red_team_activities_touch BEFORE UPDATE ON red_team_activities
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE tasks ADD COLUMN red_team_activity_id uuid
    REFERENCES red_team_activities(id) ON DELETE SET NULL;
CREATE INDEX tasks_red_team_activity_idx ON tasks (red_team_activity_id, created_at DESC);
