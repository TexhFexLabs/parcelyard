-- Further accounts. Only new tables, see 004. The owner of Parcelyard (the admin) has no row anywhere here: his password,
-- passkeys and sessions stay where they always were, and whatever has no owner in one of these tables is his.
-- Everything below folder_id belongs to the account, and that folder is what it sees as the top level.
CREATE TABLE IF NOT EXISTS users (
  id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, role TEXT NOT NULL CHECK (role IN ('member', 'reader')),
  quota INTEGER NOT NULL CHECK (quota > 0), handle TEXT NOT NULL UNIQUE, -- how a passkey names the account
  password_hash TEXT NOT NULL DEFAULT '',
  folder_id TEXT NOT NULL UNIQUE, -- no reference: the previous version may delete the folder, see below
  locked INTEGER NOT NULL DEFAULT 0, shares_locked INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL, last_login TEXT NOT NULL DEFAULT '' -- only the day
) STRICT;
CREATE TABLE IF NOT EXISTS user_sessions (
  token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL, expires_at INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS user_sessions_user ON user_sessions (user_id);
CREATE TABLE IF NOT EXISTS user_passkeys (
  id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL,
  credential TEXT NOT NULL, created_at INTEGER NOT NULL, last_used_at INTEGER
) STRICT;
CREATE INDEX IF NOT EXISTS user_passkeys_user ON user_passkeys (user_id);
-- At most one per account. Whoever uses it takes the row away, so it works once.
CREATE TABLE IF NOT EXISTS invites (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, token_hash TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL
) STRICT;
-- Without ON DELETE for the account: it cannot go as long as something still belongs to it. Otherwise that would quietly
-- become the admin's.
CREATE TABLE IF NOT EXISTS share_owners (
  share_id TEXT PRIMARY KEY REFERENCES shares(id) ON DELETE CASCADE, user_id TEXT NOT NULL REFERENCES users(id)
) STRICT;
CREATE INDEX IF NOT EXISTS share_owners_user ON share_owners (user_id);
CREATE TABLE IF NOT EXISTS tag_owners (
  tag_id TEXT PRIMARY KEY REFERENCES tags(id) ON DELETE CASCADE, user_id TEXT NOT NULL REFERENCES users(id)
) STRICT;
CREATE INDEX IF NOT EXISTS tag_owners_user ON tag_owners (user_id);
CREATE TABLE IF NOT EXISTS key_owners (
  key_id TEXT PRIMARY KEY REFERENCES api_keys(id) ON DELETE CASCADE, user_id TEXT NOT NULL REFERENCES users(id)
) STRICT;
CREATE INDEX IF NOT EXISTS key_owners_user ON key_owners (user_id);
CREATE TABLE IF NOT EXISTS trash_owners (
  trash_id TEXT PRIMARY KEY REFERENCES trash(id) ON DELETE CASCADE, user_id TEXT NOT NULL REFERENCES users(id)
) STRICT;
CREATE INDEX IF NOT EXISTS trash_owners_user ON trash_owners (user_id);
-- For the previous version the folder of an account is an ordinary one. If it was deleted, moved or renamed there in the
-- meantime, it is put right again. The name ends in a sign nobody can type, so it is never in anyone's way.
INSERT INTO folders SELECT folder_id, NULL, 'Konto ' || name || char(31) || id, created_at FROM users WHERE folder_id NOT IN (SELECT id FROM folders);
UPDATE folders SET parent_id = NULL, name = (SELECT 'Konto ' || u.name || char(31) || u.id FROM users u WHERE u.folder_id = folders.id)
  WHERE id IN (SELECT folder_id FROM users);
