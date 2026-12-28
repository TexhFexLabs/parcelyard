CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;

CREATE TABLE passkeys (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, credential TEXT NOT NULL,
  created_at INTEGER NOT NULL, last_used_at INTEGER
) STRICT;

CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY, created_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL, expires_at INTEGER NOT NULL
) STRICT;

CREATE TABLE api_keys (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, hint TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE,
  scope TEXT NOT NULL CHECK (scope IN ('upload', 'full')),
  created_at INTEGER NOT NULL, last_used_at INTEGER
) STRICT;

CREATE TABLE folders (
  id TEXT PRIMARY KEY, parent_id TEXT REFERENCES folders(id), name TEXT NOT NULL, created_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX folders_name ON folders (ifnull(parent_id, ''), name);

-- The bytes of a file lie at blobs/<first two letters of id>/<id>. The name never reaches the disk.
CREATE TABLE files (
  id TEXT PRIMARY KEY, folder_id TEXT REFERENCES folders(id), name TEXT NOT NULL,
  size INTEGER NOT NULL, sha256 TEXT NOT NULL, created_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX files_name ON files (ifnull(folder_id, ''), name);

-- An upload keeps its id when it becomes a file.
CREATE TABLE uploads (
  id TEXT PRIMARY KEY, folder_id TEXT REFERENCES folders(id) ON DELETE CASCADE, name TEXT NOT NULL,
  size INTEGER NOT NULL, chunk_size INTEGER NOT NULL, modified INTEGER NOT NULL,
  expected_sha256 TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK (state IN ('open', 'finishing', 'done', 'failed')),
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
) STRICT;
CREATE TABLE upload_parts (
  upload_id TEXT NOT NULL REFERENCES uploads(id) ON DELETE CASCADE, idx INTEGER NOT NULL, sha256 TEXT NOT NULL,
  PRIMARY KEY (upload_id, idx)
) STRICT, WITHOUT ROWID;

CREATE TABLE shares (
  id TEXT PRIMARY KEY, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL COLLATE NOCASE UNIQUE,
  description TEXT NOT NULL DEFAULT '', cover TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL DEFAULT '', expires_at INTEGER, max_downloads INTEGER,
  download_count INTEGER NOT NULL DEFAULT 0, locked INTEGER NOT NULL DEFAULT 0, use_r2 INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
) STRICT;
CREATE TABLE versions (
  id TEXT PRIMARY KEY, share_id TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE,
  label TEXT NOT NULL, notes TEXT NOT NULL DEFAULT '', seq INTEGER NOT NULL, created_at INTEGER NOT NULL,
  UNIQUE (share_id, label)
) STRICT;
CREATE TABLE version_files (
  id TEXT PRIMARY KEY, version_id TEXT NOT NULL REFERENCES versions(id) ON DELETE CASCADE,
  file_id TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE,
  platform TEXT NOT NULL DEFAULT '', seq INTEGER NOT NULL,
  UNIQUE (version_id, file_id)
) STRICT;
CREATE INDEX version_files_file ON version_files (file_id);

-- A ticket lets one counted download resume without being counted again.
CREATE TABLE tickets (
  token_hash TEXT PRIMARY KEY, item_id TEXT NOT NULL REFERENCES version_files(id) ON DELETE CASCADE,
  bytes_left INTEGER NOT NULL, expires_at INTEGER NOT NULL
) STRICT;

-- Daily sums only. Nothing about a single visitor is stored.
CREATE TABLE stats (
  day TEXT NOT NULL, share_id TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE,
  item TEXT NOT NULL DEFAULT '', views INTEGER NOT NULL DEFAULT 0,
  downloads INTEGER NOT NULL DEFAULT 0, bytes INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, share_id, item)
) STRICT, WITHOUT ROWID;

-- No reference to files: the row must outlive the file until the object is gone from R2.
CREATE TABLE r2_objects (
  file_id TEXT PRIMARY KEY, object_key TEXT NOT NULL UNIQUE, size INTEGER NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('uploading', 'ready', 'deleting')), created_at INTEGER NOT NULL
) STRICT;
CREATE TABLE r2_usage (month TEXT PRIMARY KEY, writes INTEGER NOT NULL DEFAULT 0, reads INTEGER NOT NULL DEFAULT 0) STRICT;
