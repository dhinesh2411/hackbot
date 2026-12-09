-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0020 — out-of-band HTTP callback collector
--
-- Workers can mint a per-task callback token, hand the URL to a target, and
-- poll the hits. This covers blind SSRF/XXE/command-injection callbacks without
-- depending on a public interactsh server. DNS callbacks are out of scope.
-- ═══════════════════════════════════════════════════════════════════════════════

CREATE TABLE oob_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id    uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    token      text NOT NULL UNIQUE,
    label      text NOT NULL DEFAULT '',
    expires_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL DEFAULT now()
);

CREATE INDEX oob_tokens_task_idx ON oob_tokens (task_id, created_at DESC);

CREATE TABLE oob_hits (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_id    uuid NOT NULL REFERENCES oob_tokens(id) ON DELETE CASCADE,
    method      text NOT NULL DEFAULT '',
    path        text NOT NULL DEFAULT '',
    query       text NOT NULL DEFAULT '',
    headers     jsonb NOT NULL DEFAULT '{}'::jsonb,
    body        text NOT NULL DEFAULT '',
    remote_addr text NOT NULL DEFAULT '',
    created_at  timestamp with time zone NOT NULL DEFAULT now()
);

CREATE INDEX oob_hits_token_idx ON oob_hits (token_id, created_at DESC);
CREATE INDEX oob_hits_created_idx ON oob_hits (created_at DESC);

ALTER TABLE evidence DROP CONSTRAINT evidence_source_check;
ALTER TABLE evidence ADD CONSTRAINT evidence_source_check
    CHECK (source IN ('tool','proxy','manual','browser','oob'));
