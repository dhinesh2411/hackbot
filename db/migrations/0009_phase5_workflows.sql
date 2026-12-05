-- Phase 5: RBAC users/audit, campaigns, ATT&CK tags, DFIR notes, blue detection,
-- patch workflow, and notification bookkeeping.

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username      text NOT NULL UNIQUE CHECK (length(btrim(username)) BETWEEN 1 AND 120),
    password_hash text NOT NULL,
    role          text NOT NULL CHECK (role IN ('offense','dfir','blue','patch','admin')),
    enabled       boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER users_touch BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE audit_log (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor         text NOT NULL,
    role          text NOT NULL,
    method        text NOT NULL,
    path          text NOT NULL,
    status        integer NOT NULL,
    resource_type text NOT NULL DEFAULT '',
    resource_id   text NOT NULL DEFAULT '',
    remote        text NOT NULL DEFAULT '',
    detail        jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_created_idx ON audit_log (created_at DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor, created_at DESC);

CREATE TABLE campaigns (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    objective   text NOT NULL DEFAULT '',
    status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active','objective_reached','closed')),
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER campaigns_touch BEFORE UPDATE ON campaigns
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE tasks ADD COLUMN campaign_id uuid REFERENCES campaigns(id) ON DELETE SET NULL;
ALTER TABLE tasks ADD COLUMN incident_notes text NOT NULL DEFAULT '';
CREATE INDEX tasks_campaign_idx ON tasks (campaign_id, created_at DESC);

ALTER TABLE findings ADD COLUMN technique_ids jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(technique_ids) = 'array');
ALTER TABLE findings ADD COLUMN incident_notes text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN detected text NOT NULL DEFAULT 'unknown'
    CHECK (detected IN ('yes','no','unknown'));
ALTER TABLE findings ADD COLUMN assigned_to text NOT NULL DEFAULT '';
ALTER TABLE findings DROP CONSTRAINT IF EXISTS findings_status_check;
ALTER TABLE findings ADD CONSTRAINT findings_status_check
    CHECK (status IN ('unverified','verified','fixed','wont_fix',
                      'open','assigned','patched','retest_requested','verified_fixed','reopened'));
CREATE INDEX findings_assigned_idx ON findings (assigned_to, created_at DESC);
CREATE INDEX findings_techniques_idx ON findings USING gin (technique_ids);

ALTER TABLE exploration_nodes ADD COLUMN technique_ids jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(technique_ids) = 'array');
ALTER TABLE exploration_nodes ADD COLUMN incident_notes text NOT NULL DEFAULT '';
ALTER TABLE exploration_nodes ADD COLUMN detected text NOT NULL DEFAULT 'unknown'
    CHECK (detected IN ('yes','no','unknown'));
CREATE INDEX exploration_nodes_techniques_idx ON exploration_nodes USING gin (technique_ids);

ALTER TABLE approvals ADD COLUMN notified_at timestamptz;
