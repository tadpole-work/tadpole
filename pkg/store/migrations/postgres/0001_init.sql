CREATE TABLE companies (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  ats_type TEXT NOT NULL CHECK (ats_type IN ('greenhouse', 'lever', 'ashby', 'workday')),
  board_slug TEXT NOT NULL,
  careers_url TEXT,
  sectors TEXT NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(sectors::jsonb) = 'array'),
  domain TEXT,
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  etag TEXT,
  last_crawled_at BIGINT,
  last_status TEXT CHECK (last_status IN ('ok', 'not_modified', 'not_found', 'error')),
  consecutive_failures INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
  lease_until BIGINT,
  lease_owner TEXT,
  created_at BIGINT NOT NULL,
  UNIQUE (ats_type, board_slug)
);

CREATE INDEX companies_due_idx ON companies (last_crawled_at) WHERE enabled = 1;

CREATE TABLE crawl_runs (
  id TEXT PRIMARY KEY,
  trigger TEXT NOT NULL CHECK (trigger IN ('manual', 'schedule', 'admin')),
  started_at BIGINT NOT NULL,
  finished_at BIGINT,
  companies INTEGER NOT NULL DEFAULT 0,
  not_modified INTEGER NOT NULL DEFAULT 0,
  errors INTEGER NOT NULL DEFAULT 0,
  jobs_new INTEGER NOT NULL DEFAULT 0,
  jobs_updated INTEGER NOT NULL DEFAULT 0,
  jobs_closed INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX crawl_runs_started_idx ON crawl_runs (started_at);

CREATE TABLE crawl_results (
  crawl_run_id TEXT NOT NULL REFERENCES crawl_runs (id) ON DELETE CASCADE,
  company_id TEXT NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
  status TEXT NOT NULL CHECK (status IN ('ok', 'not_modified', 'not_found', 'error')),
  http_status INTEGER,
  jobs_seen INTEGER NOT NULL DEFAULT 0,
  duration_ms BIGINT NOT NULL,
  error TEXT,
  raw_path TEXT,
  PRIMARY KEY (crawl_run_id, company_id)
);

CREATE INDEX crawl_results_company_idx ON crawl_results (company_id);

CREATE TABLE jobs (
  rowid BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE,
  id TEXT PRIMARY KEY,
  company_id TEXT NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
  external_id TEXT NOT NULL,
  title TEXT NOT NULL,
  description_md TEXT NOT NULL,
  apply_url TEXT NOT NULL,
  place_ids TEXT NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(place_ids::jsonb) = 'array'),
  locations_raw TEXT NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(locations_raw::jsonb) = 'array'),
  country_codes TEXT NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(country_codes::jsonb) = 'array'),
  work_mode TEXT NOT NULL CHECK (work_mode IN ('onsite', 'hybrid', 'remote', 'unknown')),
  opportunity_type TEXT NOT NULL CHECK (opportunity_type IN ('summer_internship', 'placement', 'spring_week', 'off_cycle_internship', 'coop', 'graduate_scheme', 'apprenticeship', 'other_early_careers', 'not_early_careers')),
  opportunity_confidence DOUBLE PRECISION NOT NULL CHECK (opportunity_confidence BETWEEN 0 AND 1),
  seniority TEXT NOT NULL CHECK (seniority IN ('intern', 'entry', 'senior', 'lead', 'unspecified')),
  salary_min_minor BIGINT CHECK (salary_min_minor >= 0),
  salary_max_minor BIGINT CHECK (salary_max_minor >= 0),
  salary_currency TEXT CHECK (salary_currency IN ('GBP', 'USD', 'CAD')),
  salary_period TEXT CHECK (salary_period IN ('year', 'month', 'week', 'day', 'hour')),
  posted_at BIGINT,
  closes_at BIGINT,
  rolling INTEGER NOT NULL DEFAULT 0 CHECK (rolling IN (0, 1)),
  dedup_key TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  row_hash TEXT NOT NULL,
  simhash BIGINT NOT NULL,
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
  missed_crawls INTEGER NOT NULL DEFAULT 0 CHECK (missed_crawls >= 0),
  duplicate_of TEXT REFERENCES jobs (id) ON DELETE SET NULL,
  raw_path TEXT,
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  closed_at BIGINT,
  updated_at BIGINT NOT NULL,
  role_type TEXT CHECK (role_type IN ('spring_week', 'insight', 'internship', 'placement', 'grad_scheme', 'other', 'none')),
  year_eligibility TEXT NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(year_eligibility::jsonb) = 'array'),
  opens_at BIGINT,
  sponsorship TEXT NOT NULL DEFAULT 'unknown' CHECK (sponsorship IN ('yes', 'no', 'unknown')),
  level TEXT NOT NULL DEFAULT 'unspecified' CHECK (level IN ('intern', 'entry', 'mid', 'senior', 'lead', 'executive', 'unspecified')),
  function TEXT NOT NULL DEFAULT 'other' CHECK (function IN ('engineering', 'data', 'design', 'product', 'marketing', 'sales', 'finance', 'operations', 'legal', 'people', 'research', 'other')),
  employment_type TEXT NOT NULL DEFAULT 'full_time' CHECK (employment_type IN ('full_time', 'part_time', 'contract', 'internship', 'temporary')),
  remote_regions TEXT NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(remote_regions::jsonb) = 'array'),
  UNIQUE (company_id, external_id)
);

CREATE INDEX jobs_dedup_idx ON jobs (company_id, dedup_key, first_seen_at);
CREATE INDEX jobs_duplicate_of_idx ON jobs (duplicate_of);
CREATE INDEX jobs_role_type_idx ON jobs (role_type) WHERE status = 'open';
CREATE INDEX jobs_untagged_idx ON jobs (id) WHERE role_type IS NULL;
CREATE INDEX jobs_function_level_idx ON jobs (function, level) WHERE status = 'open';
CREATE INDEX jobs_work_mode_function_idx ON jobs (work_mode, function) WHERE status = 'open';

CREATE TABLE jobs_fts (
  rowid BIGINT PRIMARY KEY,
  title TEXT,
  company TEXT,
  locations TEXT,
  description TEXT,
  tsv TSVECTOR NOT NULL
);

CREATE INDEX jobs_fts_tsv_idx ON jobs_fts USING GIN (tsv);

CREATE FUNCTION jobs_fts_index() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.tsv := setweight(to_tsvector('english', coalesce(NEW.title, '')), 'A')
    || setweight(to_tsvector('english', coalesce(NEW.company, '')), 'B')
    || setweight(to_tsvector('english', coalesce(NEW.locations, '')), 'C')
    || setweight(to_tsvector('english', coalesce(NEW.description, '')), 'D');
  NEW.title := NULL;
  NEW.company := NULL;
  NEW.locations := NULL;
  NEW.description := NULL;
  RETURN NEW;
END
$$;

CREATE TRIGGER jobs_fts_index BEFORE INSERT ON jobs_fts FOR EACH ROW EXECUTE FUNCTION jobs_fts_index();

CREATE TABLE applications (
  id TEXT PRIMARY KEY,
  job_id TEXT NOT NULL REFERENCES jobs (id) ON DELETE RESTRICT,
  company_id TEXT NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
  title_key TEXT NOT NULL,
  ats TEXT NOT NULL,
  apply_url TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('draft', 'awaiting_approval', 'approved', 'submitting', 'submitted', 'needs_human', 'failed', 'unknown', 'discarded', 'form_changed')),
  form_schema TEXT NOT NULL CHECK (form_schema::jsonb IS NOT NULL),
  schema_hash TEXT NOT NULL,
  answers TEXT NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(answers::jsonb) = 'object'),
  consents TEXT NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(consents::jsonb) = 'object'),
  detail TEXT,
  outcome TEXT CHECK (outcome IN ('interviewing', 'offer', 'rejected', 'withdrawn')),
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  approved_at BIGINT,
  attempted_at BIGINT,
  submitted_at BIGINT
);

CREATE INDEX applications_state_idx ON applications (state, approved_at);
CREATE INDEX applications_attempted_idx ON applications (attempted_at);
CREATE INDEX applications_company_title_idx ON applications (company_id, title_key, created_at);
CREATE UNIQUE INDEX applications_one_live_per_job ON applications (job_id) WHERE state NOT IN ('discarded', 'failed');

CREATE TABLE job_changes (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  job_id TEXT NOT NULL,
  op TEXT NOT NULL CHECK (op IN ('upsert', 'close')),
  observed_at BIGINT NOT NULL
);

CREATE INDEX job_changes_observed_idx ON job_changes (observed_at);

CREATE TABLE job_vectors (
  rowid BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE,
  job_id TEXT PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
  model TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  vec BYTEA NOT NULL
);

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE licenses (
  id TEXT PRIMARY KEY,
  key_hash TEXT NOT NULL UNIQUE,
  email TEXT NOT NULL,
  price_minor BIGINT NOT NULL,
  currency TEXT NOT NULL,
  checkout_session TEXT UNIQUE,
  payment_intent TEXT,
  reveal_ciphertext BYTEA,
  reveal_expires_at BIGINT,
  created_at BIGINT NOT NULL,
  revoked_at BIGINT,
  revoked_reason TEXT
);

CREATE INDEX licenses_email_idx ON licenses (email);
CREATE INDEX licenses_payment_intent_idx ON licenses (payment_intent);

CREATE TABLE license_machines (
  license_id TEXT NOT NULL REFERENCES licenses (id) ON DELETE CASCADE,
  machine_hash TEXT NOT NULL,
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  last_sync_started_at BIGINT,
  last_sync_id TEXT,
  PRIMARY KEY (license_id, machine_hash)
);

CREATE TABLE magic_links (
  token_hash TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('link', 'session')),
  email TEXT NOT NULL,
  expires_at BIGINT NOT NULL,
  used_at BIGINT
);

CREATE TABLE stripe_events (
  id TEXT PRIMARY KEY,
  type TEXT NOT NULL,
  received_at BIGINT NOT NULL
);
