-- Saved (pinned) Apple account sessions: sealed snapshots that let a workspace
-- keep several accounts and switch between them without a new sign-in.
CREATE TABLE pinned_sessions (
 id TEXT PRIMARY KEY,
 scope_id TEXT NOT NULL DEFAULT '',
 owner_id TEXT NOT NULL,
 email TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL DEFAULT '',
 storefront TEXT NOT NULL DEFAULT '',
 device_id TEXT REFERENCES devices(id) ON DELETE SET NULL,
 authenticated_at TEXT NOT NULL DEFAULT '',
 last_success_at TEXT NOT NULL DEFAULT '',
 pod TEXT NOT NULL DEFAULT '',
 bag BLOB,
 secrets BLOB NOT NULL,
 password_saved INTEGER NOT NULL DEFAULT 0 CHECK(password_saved IN (0,1)),
 created_at TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX pinned_sessions_scope_owner ON pinned_sessions(scope_id,owner_id);
CREATE INDEX pinned_sessions_scope ON pinned_sessions(scope_id,created_at,id);

PRAGMA user_version=6;
