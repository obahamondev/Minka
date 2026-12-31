-- One immutable historical observation per exact approved catalog revision.
-- The browser has no mutation route and cannot present a detached seal.
CREATE TABLE catalog_stages (
 workspace TEXT NOT NULL, project TEXT NOT NULL,
 ticket TEXT NOT NULL CHECK(ticket='CAT-18'), revision INTEGER NOT NULL CHECK(revision=1),
 run INTEGER NOT NULL UNIQUE CHECK(run>0),
 observation BLOB NOT NULL CHECK(length(observation) BETWEEN 1 AND 16384),
 digest TEXT NOT NULL UNIQUE CHECK(length(digest)=71),
 PRIMARY KEY(workspace,project,ticket,revision),
 FOREIGN KEY(workspace,project,ticket,revision) REFERENCES catalog_imports(workspace,project,ticket,revision)
);
CREATE TRIGGER catalog_stage_immutable BEFORE UPDATE ON catalog_stages
 BEGIN SELECT RAISE(ABORT, 'immutable catalog stage'); END;
CREATE TRIGGER catalog_stage_retained BEFORE DELETE ON catalog_stages
 BEGIN SELECT RAISE(ABORT, 'immutable catalog stage'); END;
