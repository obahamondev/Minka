-- A catalog observation must reference the original pilot in this project.
-- The release inventory is a review input. It never grants deployment.
CREATE TABLE catalog_imports (
  workspace TEXT NOT NULL, project TEXT NOT NULL,
  ticket TEXT NOT NULL CHECK(ticket='CAT-18'), revision INTEGER NOT NULL CHECK(revision=1),
  pilot TEXT NOT NULL CHECK(pilot='PILOT-42'),
  request TEXT NOT NULL UNIQUE CHECK(length(request)=71),
  inventory TEXT NOT NULL UNIQUE CHECK(length(inventory)=71),
  observed BLOB NOT NULL CHECK(length(observed) BETWEEN 1 AND 32768),
  digest TEXT NOT NULL CHECK(length(digest)=71),
  FOREIGN KEY(workspace,project,ticket,revision) REFERENCES revisions(workspace,project,ticket,revision),
  FOREIGN KEY(workspace,project,pilot,revision) REFERENCES portable_imports(workspace,project,ticket,revision),
  PRIMARY KEY(workspace,project,ticket,revision)
);
