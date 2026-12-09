-- Phase 8c: principal-aware findings, host-aware endpoints, principal-test dedupe.
ALTER TABLE findings ADD COLUMN principal_id uuid REFERENCES principals(id) ON DELETE SET NULL;

ALTER TABLE endpoints ADD COLUMN host text NOT NULL DEFAULT '';
ALTER TABLE endpoints ADD COLUMN asset_id uuid REFERENCES assets(id) ON DELETE SET NULL;

-- Safe backfill: existing rows keep host='' (no guessing) and duplicates are
-- retained only for the newest row before the new key is installed.
DELETE FROM endpoints a USING endpoints b
 WHERE a.engagement_id=b.engagement_id
   AND a.host=b.host AND a.method=b.method AND a.path=b.path
   AND a.ctid > b.ctid;
ALTER TABLE endpoints DROP CONSTRAINT IF EXISTS endpoints_engagement_id_method_path_key;
CREATE UNIQUE INDEX endpoints_engagement_host_method_path_uidx
  ON endpoints (engagement_id, host, method, path);

-- Deduplicate no-principal endpoint tests (NULLs do not conflict in the old constraint).
DELETE FROM endpoint_tests a USING endpoint_tests b
 WHERE a.endpoint_id=b.endpoint_id
   AND a.vulnerability_class=b.vulnerability_class
   AND COALESCE(a.principal_id,'00000000-0000-0000-0000-000000000000'::uuid) =
       COALESCE(b.principal_id,'00000000-0000-0000-0000-000000000000'::uuid)
   AND (a.tested_at < b.tested_at OR (a.tested_at=b.tested_at AND a.ctid > b.ctid));
ALTER TABLE endpoint_tests DROP CONSTRAINT IF EXISTS endpoint_tests_endpoint_id_vulnerability_class_principal_id_key;
ALTER TABLE endpoint_tests ADD COLUMN principal_key uuid
  GENERATED ALWAYS AS (COALESCE(principal_id,'00000000-0000-0000-0000-000000000000'::uuid)) STORED;
CREATE UNIQUE INDEX endpoint_tests_principal_key_uidx
  ON endpoint_tests (endpoint_id, vulnerability_class, principal_key);

ALTER TABLE principals ADD COLUMN static_headers_encrypted bytea;
ALTER TABLE principals ADD COLUMN token_storage_key text;

ALTER TABLE endpoint_tests DROP CONSTRAINT IF EXISTS endpoint_tests_principal_id_fkey;
ALTER TABLE endpoint_tests ADD CONSTRAINT endpoint_tests_principal_id_fkey
  FOREIGN KEY (principal_id) REFERENCES principals(id) ON DELETE CASCADE;
