ALTER TABLE replays ADD COLUMN target_principal_id uuid REFERENCES principals(id) ON DELETE SET NULL;
ALTER TABLE replays ADD COLUMN diff jsonb;
