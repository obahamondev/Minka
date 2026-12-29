-- One short-lived link request per session. Rotation, logout and revocation
-- remove pending links. Approved identities stay in the existing identities table.
CREATE TABLE identity_links (
  session_digest TEXT PRIMARY KEY REFERENCES sessions(digest) ON DELETE CASCADE,
  user_id TEXT NOT NULL REFERENCES users(id), provider TEXT NOT NULL,
  request_id TEXT NOT NULL UNIQUE, expires INTEGER NOT NULL,
  phase TEXT NOT NULL CHECK(phase IN ('started','exchanging','pending')),
  state_hash TEXT UNIQUE, cookie_hash TEXT, nonce TEXT, verifier TEXT,
  issuer TEXT, subject TEXT,
  CHECK ((phase='started' AND state_hash IS NOT NULL AND cookie_hash IS NOT NULL AND nonce IS NOT NULL AND verifier IS NOT NULL)
      OR (phase!='started' AND state_hash IS NULL AND cookie_hash IS NULL AND nonce IS NULL AND verifier IS NULL)),
  CHECK ((phase='pending' AND issuer IS NOT NULL AND subject IS NOT NULL)
      OR (phase!='pending' AND issuer IS NULL AND subject IS NULL))
);
CREATE INDEX identity_links_expiry ON identity_links(expires);
