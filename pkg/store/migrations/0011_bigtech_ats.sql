CREATE TABLE companies_new (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  ats_type TEXT NOT NULL CHECK (ats_type IN ('greenhouse', 'lever', 'ashby', 'workday', 'workable', 'smartrecruiters', 'teamtailor', 'recruitee', 'personio', 'icims', 'successfactors', 'oracle', 'generic', 'eightfold', 'oleeo', 'phenom', 'avature', 'apple', 'amazon')),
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

INSERT INTO companies_new SELECT * FROM companies;
DROP TABLE companies;
ALTER TABLE companies_new RENAME TO companies;
CREATE INDEX companies_due_idx ON companies (last_crawled_at) WHERE enabled = 1;
