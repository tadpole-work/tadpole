ALTER TABLE jobs ADD COLUMN role_type TEXT CHECK (role_type IN ('spring_week', 'insight', 'internship', 'placement', 'grad_scheme', 'other', 'none'));
ALTER TABLE jobs ADD COLUMN year_eligibility TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(year_eligibility) AND json_type(year_eligibility) = 'array');
ALTER TABLE jobs ADD COLUMN opens_at INTEGER;
ALTER TABLE jobs ADD COLUMN sponsorship TEXT NOT NULL DEFAULT 'unknown' CHECK (sponsorship IN ('yes', 'no', 'unknown'));

CREATE INDEX jobs_role_type_idx ON jobs (role_type) WHERE status = 'open';
CREATE INDEX jobs_untagged_idx ON jobs (id) WHERE role_type IS NULL;
