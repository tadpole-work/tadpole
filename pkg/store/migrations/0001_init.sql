CREATE TABLE companies (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  ats_type TEXT NOT NULL CHECK (ats_type IN ('greenhouse', 'lever', 'ashby', 'workday')),
  board_slug TEXT NOT NULL,
  careers_url TEXT,
  sectors TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(sectors) AND json_type(sectors) = 'array'),
  domain TEXT,
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  etag TEXT,
  last_crawled_at INTEGER,
  last_status TEXT CHECK (last_status IN ('ok', 'not_modified', 'not_found', 'error')),
  consecutive_failures INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
  lease_until INTEGER,
  lease_owner TEXT,
  created_at INTEGER NOT NULL,
  UNIQUE (ats_type, board_slug)
) STRICT;

CREATE INDEX companies_due_idx ON companies (last_crawled_at) WHERE enabled = 1;

CREATE TABLE crawl_runs (
  id TEXT PRIMARY KEY,
  trigger TEXT NOT NULL CHECK (trigger IN ('manual', 'schedule', 'admin')),
  started_at INTEGER NOT NULL,
  finished_at INTEGER,
  companies INTEGER NOT NULL DEFAULT 0,
  not_modified INTEGER NOT NULL DEFAULT 0,
  errors INTEGER NOT NULL DEFAULT 0,
  jobs_new INTEGER NOT NULL DEFAULT 0,
  jobs_updated INTEGER NOT NULL DEFAULT 0,
  jobs_closed INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX crawl_runs_started_idx ON crawl_runs (started_at);

CREATE TABLE crawl_results (
  crawl_run_id TEXT NOT NULL REFERENCES crawl_runs (id) ON DELETE CASCADE,
  company_id TEXT NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
  status TEXT NOT NULL CHECK (status IN ('ok', 'not_modified', 'not_found', 'error')),
  http_status INTEGER,
  jobs_seen INTEGER NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL,
  error TEXT,
  raw_path TEXT,
  PRIMARY KEY (crawl_run_id, company_id)
) STRICT;

CREATE INDEX crawl_results_company_idx ON crawl_results (company_id);

CREATE TABLE jobs (
  id TEXT PRIMARY KEY,
  company_id TEXT NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
  external_id TEXT NOT NULL,
  title TEXT NOT NULL,
  description_md TEXT NOT NULL,
  apply_url TEXT NOT NULL,
  place_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(place_ids)),
  locations_raw TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(locations_raw)),
  country_codes TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(country_codes)),
  work_mode TEXT NOT NULL CHECK (work_mode IN ('onsite', 'hybrid', 'remote', 'unknown')),
  opportunity_type TEXT NOT NULL CHECK (opportunity_type IN ('summer_internship', 'placement', 'spring_week', 'off_cycle_internship', 'coop', 'graduate_scheme', 'apprenticeship', 'other_early_careers', 'not_early_careers')),
  opportunity_confidence REAL NOT NULL CHECK (opportunity_confidence BETWEEN 0 AND 1),
  seniority TEXT NOT NULL CHECK (seniority IN ('intern', 'entry', 'senior', 'lead', 'unspecified')),
  salary_min_minor INTEGER CHECK (salary_min_minor >= 0),
  salary_max_minor INTEGER CHECK (salary_max_minor >= 0),
  salary_currency TEXT CHECK (salary_currency IN ('GBP', 'USD', 'CAD')),
  salary_period TEXT CHECK (salary_period IN ('year', 'month', 'week', 'day', 'hour')),
  posted_at INTEGER,
  closes_at INTEGER,
  rolling INTEGER NOT NULL DEFAULT 0 CHECK (rolling IN (0, 1)),
  dedup_key TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  row_hash TEXT NOT NULL,
  simhash INTEGER NOT NULL,
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
  missed_crawls INTEGER NOT NULL DEFAULT 0 CHECK (missed_crawls >= 0),
  duplicate_of TEXT REFERENCES jobs (id) ON DELETE SET NULL,
  raw_path TEXT,
  first_seen_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  closed_at INTEGER,
  updated_at INTEGER NOT NULL,
  UNIQUE (company_id, external_id)
) STRICT;

CREATE INDEX jobs_dedup_idx ON jobs (company_id, dedup_key, first_seen_at);
CREATE INDEX jobs_duplicate_of_idx ON jobs (duplicate_of);

CREATE VIRTUAL TABLE jobs_fts USING fts5 (
  title,
  company,
  locations,
  description,
  content = '',
  contentless_delete = 1,
  tokenize = 'porter unicode61 remove_diacritics 2'
);
