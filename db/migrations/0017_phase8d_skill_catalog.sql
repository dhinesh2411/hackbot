ALTER TABLE skills ADD COLUMN tags text[] NOT NULL DEFAULT '{}';
ALTER TABLE skills ADD COLUMN category text NOT NULL DEFAULT '';
ALTER TABLE skills ADD COLUMN license text NOT NULL DEFAULT '';
ALTER TABLE skills ADD COLUMN version text NOT NULL DEFAULT '';
ALTER TABLE skills ADD COLUMN content_chars integer NOT NULL DEFAULT 0;
ALTER TABLE skills ADD COLUMN content_sha256 text NOT NULL DEFAULT '';
ALTER TABLE skills ADD COLUMN enabled boolean NOT NULL DEFAULT true;
ALTER TABLE skills ADD COLUMN source_path text NOT NULL DEFAULT '';
ALTER TABLE skills ADD COLUMN pack text NOT NULL DEFAULT '';
CREATE INDEX skills_tags_gin ON skills USING gin(tags);
CREATE INDEX skills_fts ON skills USING gin(to_tsvector('english', name || ' ' || description));
ALTER TABLE task_role_skills ADD COLUMN reason text NOT NULL DEFAULT '';
ALTER TABLE task_role_skills ADD COLUMN score real NOT NULL DEFAULT 0;
CREATE TABLE skill_policies (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  engagement_id uuid REFERENCES engagements(id) ON DELETE CASCADE,
  mode text NOT NULL DEFAULT 'manual' CHECK (mode IN ('manual','auto','off')),
  max_worker integer NOT NULL DEFAULT 6,
  max_planner integer NOT NULL DEFAULT 2,
  max_reporter integer NOT NULL DEFAULT 2,
  max_chars integer NOT NULL DEFAULT 40000,
  include text[] NOT NULL DEFAULT '{}',
  exclude text[] NOT NULL DEFAULT '{}'
);
