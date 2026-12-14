ALTER TABLE jobs ADD COLUMN level TEXT NOT NULL DEFAULT 'unspecified' CHECK (level IN ('intern', 'entry', 'mid', 'senior', 'lead', 'executive', 'unspecified'));
ALTER TABLE jobs ADD COLUMN function TEXT NOT NULL DEFAULT 'other' CHECK (function IN ('engineering', 'data', 'design', 'product', 'marketing', 'sales', 'finance', 'operations', 'legal', 'people', 'research', 'other'));
ALTER TABLE jobs ADD COLUMN employment_type TEXT NOT NULL DEFAULT 'full_time' CHECK (employment_type IN ('full_time', 'part_time', 'contract', 'internship', 'temporary'));
ALTER TABLE jobs ADD COLUMN remote_regions TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(remote_regions) AND json_type(remote_regions) = 'array');

CREATE INDEX jobs_function_level_idx ON jobs (function, level) WHERE status = 'open';
CREATE INDEX jobs_work_mode_function_idx ON jobs (work_mode, function) WHERE status = 'open';
