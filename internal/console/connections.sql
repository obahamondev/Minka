-- Scope all provider evidence to the actor and the immutable project policy.
-- No access tokens or provider payloads belong in this file.
CREATE TABLE connections (
  workspace TEXT NOT NULL, project TEXT NOT NULL, version INTEGER NOT NULL,
  actor TEXT NOT NULL REFERENCES users, pin TEXT NOT NULL, probe TEXT NOT NULL,
  status TEXT NOT NULL, receipt BLOB, updated INTEGER NOT NULL, expires INTEGER NOT NULL,
  PRIMARY KEY(workspace,project,version,actor),
  FOREIGN KEY(workspace,project,version) REFERENCES plans(workspace,project,version)
);
CREATE TABLE issue_deliveries (
  workspace TEXT NOT NULL, project TEXT NOT NULL, ticket TEXT NOT NULL, revision INTEGER NOT NULL,
  pin TEXT NOT NULL, marker TEXT NOT NULL UNIQUE, status TEXT NOT NULL,
  receipt BLOB, updated INTEGER NOT NULL,
  PRIMARY KEY(workspace,project,ticket,revision),
  FOREIGN KEY(workspace,project,ticket,revision) REFERENCES admissions(workspace,project,ticket,revision)
);
CREATE UNIQUE INDEX admitted_issue ON admissions(workspace,project,issue_id) WHERE issue_id IS NOT NULL;
