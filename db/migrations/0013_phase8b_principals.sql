-- Phase 8b step 1: principals and their encrypted session state.
CREATE TABLE principals (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    engagement_id uuid NOT NULL REFERENCES engagements(id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    role_label   text NOT NULL DEFAULT '',
    auth_method  text NOT NULL DEFAULT 'form' CHECK (auth_method IN ('form','basic','bearer','cookie')),
    login_macro  jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(login_macro) = 'array'),
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (engagement_id, name)
);
CREATE INDEX principals_engagement_idx ON principals (engagement_id);

CREATE TABLE principal_sessions (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    principal_id            uuid NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    session_state_encrypted bytea NOT NULL,
    captured_at             timestamptz NOT NULL DEFAULT now(),
    expires_at              timestamptz
);
CREATE INDEX principal_sessions_principal_idx ON principal_sessions (principal_id, captured_at DESC);

ALTER TABLE evidence ADD COLUMN principal_id uuid REFERENCES principals(id) ON DELETE SET NULL;
CREATE INDEX evidence_principal_idx ON evidence (principal_id);
