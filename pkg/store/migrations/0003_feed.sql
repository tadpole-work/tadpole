CREATE TABLE job_changes (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id TEXT NOT NULL,
  op TEXT NOT NULL CHECK (op IN ('upsert', 'close')),
  observed_at INTEGER NOT NULL
) STRICT;

CREATE INDEX job_changes_observed_idx ON job_changes (observed_at);

CREATE TABLE job_vectors (
  job_id TEXT PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
  model TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  vec BLOB NOT NULL
) STRICT;

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
) STRICT;

CREATE TABLE licenses (
  id TEXT PRIMARY KEY,
  key_hash TEXT NOT NULL UNIQUE,
  email TEXT NOT NULL,
  price_minor INTEGER NOT NULL,
  currency TEXT NOT NULL,
  checkout_session TEXT UNIQUE,
  payment_intent TEXT,
  reveal_ciphertext BLOB,
  reveal_expires_at INTEGER,
  created_at INTEGER NOT NULL,
  revoked_at INTEGER,
  revoked_reason TEXT
) STRICT;

CREATE INDEX licenses_email_idx ON licenses (email);
CREATE INDEX licenses_payment_intent_idx ON licenses (payment_intent);

CREATE TABLE license_machines (
  license_id TEXT NOT NULL REFERENCES licenses (id) ON DELETE CASCADE,
  machine_hash TEXT NOT NULL,
  first_seen_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  last_sync_started_at INTEGER,
  last_sync_id TEXT,
  PRIMARY KEY (license_id, machine_hash)
) STRICT;

CREATE TABLE magic_links (
  token_hash TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('link', 'session')),
  email TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  used_at INTEGER
) STRICT;

CREATE TABLE stripe_events (
  id TEXT PRIMARY KEY,
  type TEXT NOT NULL,
  received_at INTEGER NOT NULL
) STRICT;
