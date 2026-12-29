CREATE TABLE IF NOT EXISTS schema_version (version INTEGER PRIMARY KEY);
INSERT INTO schema_version(version) VALUES(1) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS controller_lock (id INTEGER PRIMARY KEY, seq BIGINT NOT NULL);
INSERT INTO controller_lock VALUES(1,0) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS work_items (
  item_id TEXT PRIMARY KEY, binding TEXT NOT NULL, native TEXT NOT NULL,
  project TEXT NOT NULL, revision TEXT NOT NULL, updated_ns BIGINT NOT NULL,
  payload_hash TEXT NOT NULL, current_run TEXT NOT NULL,
  UNIQUE(binding,native)
);
CREATE TABLE IF NOT EXISTS event_inbox (
  source TEXT NOT NULL, delivery TEXT NOT NULL, payload_hash TEXT NOT NULL,
  received BIGINT NOT NULL, run_id TEXT NOT NULL, PRIMARY KEY(source,delivery)
);
CREATE TABLE IF NOT EXISTS runs (
  id TEXT PRIMARY KEY, item_id TEXT NOT NULL REFERENCES work_items(item_id),
  state TEXT NOT NULL, priority INTEGER NOT NULL, created BIGINT NOT NULL,
  version BIGINT NOT NULL, snapshot TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS run_queue ON runs(state,priority,created);
CREATE INDEX IF NOT EXISTS ticket_budget ON runs(item_id);
CREATE TABLE IF NOT EXISTS state_events (
  seq BIGINT PRIMARY KEY, run_id TEXT NOT NULL REFERENCES runs(id),
  version BIGINT NOT NULL, node TEXT NOT NULL, epoch BIGINT NOT NULL,
  event TEXT NOT NULL, state TEXT NOT NULL, occurred BIGINT NOT NULL,
  UNIQUE(run_id,version)
);
CREATE TABLE IF NOT EXISTS outbox (
  op_key TEXT PRIMARY KEY, seq BIGINT UNIQUE NOT NULL REFERENCES state_events(seq),
  target TEXT NOT NULL, state TEXT NOT NULL, receipt TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS attempts (
  run_id TEXT NOT NULL REFERENCES runs(id), epoch BIGINT NOT NULL,
  node TEXT NOT NULL, input_hash TEXT NOT NULL, started BIGINT NOT NULL,
  state TEXT NOT NULL, manifest TEXT NOT NULL DEFAULT '', PRIMARY KEY(run_id,epoch)
);
CREATE TABLE IF NOT EXISTS slots (
  resource TEXT PRIMARY KEY, run_id TEXT NOT NULL REFERENCES runs(id),
  epoch BIGINT NOT NULL, expires BIGINT NOT NULL
);
CREATE TABLE IF NOT EXISTS grants (
  subject TEXT PRIMARY KEY, run_id TEXT NOT NULL REFERENCES runs(id), node TEXT NOT NULL,
  actor TEXT NOT NULL, decision TEXT NOT NULL, issued BIGINT NOT NULL, expires BIGINT NOT NULL
);
CREATE TABLE IF NOT EXISTS operations (
  op_key TEXT PRIMARY KEY, run_id TEXT NOT NULL REFERENCES runs(id), node TEXT NOT NULL,
  intent TEXT NOT NULL, state TEXT NOT NULL, receipt TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS revocations (policy_hash TEXT PRIMARY KEY, revoked BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS cost_holds (
  op_key TEXT PRIMARY KEY, run_id TEXT NOT NULL REFERENCES runs(id),
  reserved BIGINT NOT NULL, settled BIGINT, receipt TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS run_cost_holds ON cost_holds(run_id,settled);
INSERT INTO schema_version(version) VALUES(2) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS sessions (
 run_id TEXT NOT NULL, epoch BIGINT NOT NULL, provider TEXT NOT NULL, thread_id TEXT NOT NULL,
 data TEXT NOT NULL, PRIMARY KEY(run_id,epoch), UNIQUE(provider,thread_id),
 FOREIGN KEY(run_id,epoch) REFERENCES attempts(run_id,epoch)
);
INSERT INTO schema_version(version) VALUES(3) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS tracker_bindings (
 binding TEXT PRIMARY KEY, policy_hash TEXT NOT NULL,
 cursor_value TEXT NOT NULL DEFAULT '', epoch BIGINT NOT NULL DEFAULT 0,
 expires BIGINT NOT NULL DEFAULT 0, retry_at BIGINT NOT NULL DEFAULT 0
);
INSERT INTO schema_version(version) VALUES(4) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS snapshot_import (
 id INTEGER PRIMARY KEY, origin TEXT NOT NULL
);
INSERT INTO schema_version(version) VALUES(5) ON CONFLICT DO NOTHING;
