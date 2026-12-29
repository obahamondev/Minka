-- Control-plane data belongs to a separate file from the workflow ledger.
-- All timestamps are UTC Unix seconds. Session and CSRF values never go to disk.
CREATE TABLE users (
  id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL,
  salt BLOB, verifier BLOB, created INTEGER NOT NULL,
  CHECK ((salt IS NULL AND verifier IS NULL) OR (length(salt)=16 AND length(verifier)=32))
);
CREATE TABLE identities (
  issuer TEXT NOT NULL, subject TEXT NOT NULL, user_id TEXT NOT NULL REFERENCES users,
  PRIMARY KEY (issuer,subject), UNIQUE (issuer,user_id)
);
CREATE TABLE sessions (
  digest TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users,
  expires INTEGER NOT NULL, deadline INTEGER NOT NULL CHECK(expires<=deadline)
);
CREATE INDEX session_user ON sessions(user_id);
CREATE TABLE challenges (
  state_hash TEXT PRIMARY KEY, provider TEXT NOT NULL, cookie_hash TEXT NOT NULL,
  nonce TEXT NOT NULL, verifier TEXT NOT NULL, expires INTEGER NOT NULL
);
CREATE TABLE audit (
  sequence INTEGER PRIMARY KEY, actor TEXT NOT NULL REFERENCES users, action TEXT NOT NULL,
  scope TEXT NOT NULL, subject TEXT NOT NULL, occurred INTEGER NOT NULL
);
CREATE TABLE workspaces (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, owner_id TEXT NOT NULL REFERENCES users,
  version INTEGER NOT NULL DEFAULT 0,
  UNIQUE(owner_id,name)
);
CREATE TABLE members (
  workspace TEXT NOT NULL REFERENCES workspaces, user_id TEXT NOT NULL REFERENCES users,
  role TEXT NOT NULL CHECK(role IN ('owner','admin','editor','viewer')),
  PRIMARY KEY(workspace,user_id)
);
CREATE TABLE projects (
  workspace TEXT NOT NULL REFERENCES workspaces, id TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 0, sequence INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(workspace,id), UNIQUE(workspace,name)
);
CREATE TABLE project_members (
  workspace TEXT NOT NULL, project TEXT NOT NULL, user_id TEXT NOT NULL,
  role TEXT NOT NULL CHECK(role IN ('editor','viewer')),
  FOREIGN KEY(workspace,project) REFERENCES projects(workspace,id),
  FOREIGN KEY(workspace,user_id) REFERENCES members(workspace,user_id) ON DELETE CASCADE,
  PRIMARY KEY(workspace,project,user_id)
);
CREATE TABLE choices (
  user_id TEXT PRIMARY KEY REFERENCES users, workspace TEXT NOT NULL REFERENCES workspaces, project TEXT,
  FOREIGN KEY(workspace,project) REFERENCES projects(workspace,id)
);
CREATE TABLE plans (
  workspace TEXT NOT NULL, project TEXT NOT NULL, version INTEGER NOT NULL,
  author TEXT NOT NULL REFERENCES users, config BLOB NOT NULL, digest TEXT NOT NULL, created INTEGER NOT NULL,
  FOREIGN KEY(workspace,project) REFERENCES projects(workspace,id),
  PRIMARY KEY(workspace,project,version)
);
CREATE TABLE previews (
  workspace TEXT NOT NULL, project TEXT NOT NULL, author TEXT NOT NULL REFERENCES users,
  version INTEGER NOT NULL, digest TEXT NOT NULL, draft BLOB NOT NULL, expires INTEGER NOT NULL,
  FOREIGN KEY(workspace,project,version) REFERENCES plans(workspace,project,version),
  PRIMARY KEY(workspace,project,author)
);
CREATE TABLE tickets (
  workspace TEXT NOT NULL, project TEXT NOT NULL, id TEXT NOT NULL, creator TEXT NOT NULL REFERENCES users,
  version INTEGER NOT NULL, preview TEXT NOT NULL, revision INTEGER NOT NULL, created INTEGER NOT NULL,
  FOREIGN KEY(workspace,project,version) REFERENCES plans(workspace,project,version),
  PRIMARY KEY(workspace,project,id), UNIQUE(workspace,project,creator,preview)
);
CREATE TABLE revisions (
  workspace TEXT NOT NULL, project TEXT NOT NULL, ticket TEXT NOT NULL, revision INTEGER NOT NULL,
  author TEXT NOT NULL REFERENCES users, draft BLOB NOT NULL, subject TEXT NOT NULL, created INTEGER NOT NULL, approval TEXT NOT NULL,
  FOREIGN KEY(workspace,project,ticket) REFERENCES tickets(workspace,project,id),
  PRIMARY KEY(workspace,project,ticket,revision)
);
CREATE TABLE admissions (
  workspace TEXT NOT NULL, project TEXT NOT NULL, ticket TEXT NOT NULL, revision INTEGER NOT NULL,
  status TEXT NOT NULL, run_id TEXT, issue_url TEXT, issue_id TEXT, updated INTEGER NOT NULL,
  FOREIGN KEY(workspace,project,ticket,revision) REFERENCES revisions(workspace,project,ticket,revision),
  PRIMARY KEY(workspace,project,ticket,revision)
);
CREATE INDEX pending_admissions ON admissions(status,updated);
CREATE TABLE designs (
  workspace TEXT NOT NULL, project TEXT NOT NULL, ticket TEXT NOT NULL, revision INTEGER NOT NULL,
  digest TEXT NOT NULL, bundle BLOB NOT NULL, author TEXT NOT NULL REFERENCES users, created INTEGER NOT NULL,
  FOREIGN KEY(workspace,project,ticket,revision) REFERENCES revisions(workspace,project,ticket,revision),
  PRIMARY KEY(workspace,project,ticket,revision)
);
CREATE TABLE inbox (
  workspace TEXT NOT NULL, project TEXT NOT NULL, ticket TEXT NOT NULL, revision INTEGER NOT NULL,
  id TEXT NOT NULL, author TEXT NOT NULL REFERENCES users, subject TEXT NOT NULL, kind TEXT NOT NULL,
  proposal BLOB NOT NULL, status TEXT NOT NULL, expires INTEGER NOT NULL,
  answer BLOB, responder TEXT REFERENCES users,
  FOREIGN KEY(workspace,project,ticket,revision) REFERENCES revisions(workspace,project,ticket,revision),
  PRIMARY KEY(workspace,project,id)
);
CREATE TABLE events (
  workspace TEXT NOT NULL, project TEXT NOT NULL, sequence INTEGER NOT NULL,
  ticket TEXT NOT NULL, revision INTEGER NOT NULL, kind TEXT NOT NULL,
  phase TEXT NOT NULL, state TEXT NOT NULL, actor TEXT NOT NULL REFERENCES users,
  occurred INTEGER NOT NULL, subject TEXT NOT NULL,
  FOREIGN KEY(workspace,project) REFERENCES projects(workspace,id),
  PRIMARY KEY(workspace,project,sequence)
);
CREATE INDEX ticket_events ON events(workspace,project,ticket,revision,sequence);
CREATE TABLE commands (
  user_id TEXT NOT NULL REFERENCES users, scope TEXT NOT NULL, request_key TEXT NOT NULL,
  fingerprint TEXT NOT NULL, result BLOB NOT NULL, created INTEGER NOT NULL,
  PRIMARY KEY(user_id,scope,request_key)
);
