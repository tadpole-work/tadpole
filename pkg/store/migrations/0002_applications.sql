CREATE TABLE applications (
  id TEXT PRIMARY KEY,
  job_id TEXT NOT NULL REFERENCES jobs (id) ON DELETE RESTRICT,
  company_id TEXT NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
  title_key TEXT NOT NULL,
  ats TEXT NOT NULL,
  apply_url TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('draft', 'awaiting_approval', 'approved', 'submitting', 'submitted', 'needs_human', 'failed', 'unknown', 'discarded', 'form_changed')),
  form_schema TEXT NOT NULL CHECK (json_valid(form_schema)),
  schema_hash TEXT NOT NULL,
  answers TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(answers) AND json_type(answers) = 'object'),
  consents TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(consents) AND json_type(consents) = 'object'),
  detail TEXT,
  outcome TEXT CHECK (outcome IN ('interviewing', 'offer', 'rejected', 'withdrawn')),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  approved_at INTEGER,
  attempted_at INTEGER,
  submitted_at INTEGER
) STRICT;

CREATE INDEX applications_state_idx ON applications (state, approved_at);
CREATE INDEX applications_attempted_idx ON applications (attempted_at);
CREATE INDEX applications_company_title_idx ON applications (company_id, title_key, created_at);
CREATE UNIQUE INDEX applications_one_live_per_job ON applications (job_id) WHERE state NOT IN ('discarded', 'failed');
