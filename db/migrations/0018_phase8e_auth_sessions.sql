ALTER TABLE principals ADD COLUMN username_encrypted bytea;
ALTER TABLE principals ADD COLUMN password_encrypted bytea;
ALTER TABLE principals ADD COLUMN totp_secret_encrypted bytea;
ALTER TABLE principals ADD COLUMN login_url text NOT NULL DEFAULT '';
ALTER TABLE principals ADD COLUMN login_strategy text NOT NULL DEFAULT 'browser'
  CHECK (login_strategy IN ('browser','http_form','http_json','basic','bearer','cookie'));
ALTER TABLE principals ADD COLUMN success_selector text NOT NULL DEFAULT '';
ALTER TABLE principals ADD COLUMN success_url_contains text NOT NULL DEFAULT '';
ALTER TABLE principals ADD COLUMN failure_selector text NOT NULL DEFAULT '';
ALTER TABLE principals ADD COLUMN auto_login boolean NOT NULL DEFAULT true;
ALTER TABLE principal_sessions ADD COLUMN status text NOT NULL DEFAULT 'active'
  CHECK (status IN ('active','expired','invalid'));
ALTER TABLE principal_sessions ADD COLUMN last_used_at timestamptz;
ALTER TABLE principal_sessions ADD COLUMN login_count integer NOT NULL DEFAULT 0;
CREATE TABLE principal_login_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  principal_id uuid NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
  task_id uuid REFERENCES tasks(id) ON DELETE SET NULL,
  strategy text NOT NULL DEFAULT '',
  result text NOT NULL CHECK (result IN ('success','failed','expired','blocked')),
  reason text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE principals ADD COLUMN username_field text NOT NULL DEFAULT 'username';
ALTER TABLE principals ADD COLUMN password_field text NOT NULL DEFAULT 'password';
ALTER TABLE principals ADD COLUMN token_json_path text NOT NULL DEFAULT '';
ALTER TABLE principals ADD COLUMN session_ttl_seconds integer NOT NULL DEFAULT 3600;
CREATE INDEX principal_login_events_recent_idx ON principal_login_events (principal_id, created_at DESC);
