DROP INDEX jobs_role_type_idx;
DROP INDEX jobs_untagged_idx;
ALTER TABLE jobs DROP COLUMN role_type;
ALTER TABLE jobs ADD COLUMN role_type TEXT CHECK (role_type IN ('spring_week', 'insight', 'internship', 'placement', 'grad_scheme', 'apprenticeship', 'other', 'none'));
CREATE INDEX jobs_role_type_idx ON jobs (role_type) WHERE status = 'open';
CREATE INDEX jobs_untagged_idx ON jobs (id) WHERE role_type IS NULL;
