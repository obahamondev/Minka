-- Only a complete, approved operator observation can be archived. The entry
-- can later gain independent CI, but cannot become a workflow admission.
CREATE TABLE IF NOT EXISTS portable_imports (
  workspace TEXT NOT NULL, project TEXT NOT NULL,
  ticket TEXT NOT NULL CHECK(ticket='PILOT-42'), revision INTEGER NOT NULL CHECK(revision=1),
  request TEXT NOT NULL UNIQUE CHECK(length(request)=71),
  packet TEXT NOT NULL CHECK(length(packet)=71),
  status TEXT NOT NULL CHECK(status IN ('waiting_for_independent_ci','portable_checks_passed')),
  observed BLOB NOT NULL CHECK(length(observed) BETWEEN 1 AND 32768),
  digest TEXT NOT NULL CHECK(length(digest)=71),
  FOREIGN KEY(workspace,project,ticket,revision) REFERENCES revisions(workspace,project,ticket,revision),
  PRIMARY KEY(workspace,project,ticket,revision)
);
