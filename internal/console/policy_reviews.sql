-- A proposal never replaces a policy. The decision and the new plan, if
-- approved, commit together in the control-plane transaction.
CREATE TABLE policy_reviews (
  workspace TEXT NOT NULL, project TEXT NOT NULL, version INTEGER NOT NULL,
  id TEXT NOT NULL, author TEXT NOT NULL REFERENCES users,
  preview TEXT NOT NULL, subject TEXT NOT NULL, proposal BLOB NOT NULL,
  created INTEGER NOT NULL, expires INTEGER NOT NULL CHECK (expires > created),
  PRIMARY KEY(workspace,project,id), UNIQUE(workspace,project,preview),
  FOREIGN KEY(workspace,project,version) REFERENCES plans(workspace,project,version)
);
CREATE INDEX policy_expiry ON policy_reviews(workspace,project,expires DESC);
CREATE TABLE policy_decisions (
  workspace TEXT NOT NULL, project TEXT NOT NULL, id TEXT NOT NULL,
  responder TEXT NOT NULL REFERENCES users, subject TEXT NOT NULL,
  choice TEXT NOT NULL CHECK(choice IN ('approve','reject','withdraw')),
  reason TEXT NOT NULL, decided INTEGER NOT NULL,
  PRIMARY KEY(workspace,project,id),
  FOREIGN KEY(workspace,project,id) REFERENCES policy_reviews(workspace,project,id)
);
