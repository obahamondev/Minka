-- A sync lease and cursor belong to one actor, policy and immutable grant.
-- Membership revocation deletes the connection and every derived projection.
CREATE TABLE tracker_polls (
  workspace TEXT NOT NULL, project TEXT NOT NULL, version INTEGER NOT NULL, actor TEXT NOT NULL,
  pin TEXT NOT NULL, probe TEXT NOT NULL, attempt TEXT NOT NULL, status TEXT NOT NULL,
  cursor TEXT NOT NULL, until_time INTEGER NOT NULL, updated INTEGER NOT NULL,
  PRIMARY KEY(workspace,project,version,actor,pin),
  FOREIGN KEY(workspace,project,version,actor) REFERENCES connections(workspace,project,version,actor) ON DELETE CASCADE
);
CREATE TABLE tracker_items (
  workspace TEXT NOT NULL, project TEXT NOT NULL, version INTEGER NOT NULL, actor TEXT NOT NULL,
  pin TEXT NOT NULL, native TEXT NOT NULL, modified INTEGER NOT NULL, summary BLOB NOT NULL,
  PRIMARY KEY(workspace,project,version,actor,pin,native),
  FOREIGN KEY(workspace,project,version,actor,pin) REFERENCES tracker_polls(workspace,project,version,actor,pin) ON DELETE CASCADE
);
CREATE INDEX tracker_recent ON tracker_items(workspace,project,version,actor,pin,modified DESC,native);
-- An observed edit can request review, never overwrite an approved revision.
CREATE TABLE tracker_changes (
  id TEXT PRIMARY KEY, workspace TEXT NOT NULL, project TEXT NOT NULL, ticket TEXT NOT NULL,
  revision INTEGER NOT NULL, sequence INTEGER NOT NULL, base TEXT NOT NULL, observed TEXT NOT NULL,
  modified INTEGER NOT NULL, pin TEXT NOT NULL, created INTEGER NOT NULL,
  UNIQUE(workspace,project,ticket,sequence),
  FOREIGN KEY(workspace,project,ticket,revision) REFERENCES revisions(workspace,project,ticket,revision)
);
