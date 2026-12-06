CREATE TABLE endpoints (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    engagement_id uuid NOT NULL REFERENCES engagements(id) ON DELETE CASCADE,
    method text NOT NULL DEFAULT 'GET',
    path text NOT NULL,
    params jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(params)='array'),
    auth_required boolean NOT NULL DEFAULT false,
    detected_tech text NOT NULL DEFAULT '',
    source text NOT NULL CHECK (source IN ('httpx','katana','nuclei','openapi','graphql','js')),
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen timestamptz NOT NULL DEFAULT now(),
    UNIQUE (engagement_id, method, path)
);
CREATE TABLE endpoint_tests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    endpoint_id uuid NOT NULL REFERENCES endpoints(id) ON DELETE CASCADE,
    vulnerability_class text NOT NULL,
    principal_id uuid REFERENCES principals(id) ON DELETE SET NULL,
    result text NOT NULL DEFAULT 'untested' CHECK (result IN ('untested','tested_clean','tested_vulnerable','inconclusive')),
    evidence_id uuid REFERENCES evidence(id) ON DELETE SET NULL,
    tested_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (endpoint_id, vulnerability_class, principal_id)
);
ALTER TABLE findings ADD COLUMN fingerprint text;
ALTER TABLE findings ADD COLUMN verification_status text NOT NULL DEFAULT 'unverified'
  CHECK (verification_status IN ('unverified','eligible','failed'));
ALTER TABLE findings ADD COLUMN verification_reason text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN verification_attempts jsonb NOT NULL DEFAULT '[]'::jsonb;
CREATE UNIQUE INDEX findings_fingerprint_uidx ON findings (fingerprint) WHERE fingerprint IS NOT NULL;
CREATE TABLE finding_contributions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    finding_id uuid NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    tool_call_id uuid REFERENCES tool_calls(id) ON DELETE SET NULL,
    session_id uuid REFERENCES sessions(id) ON DELETE SET NULL,
    source text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
