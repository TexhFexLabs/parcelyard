-- Several disks, the trash and earlier contents of files. Only new tables, see 004.
-- No row in file_volumes means the main disk. The row is made with the upload and outlives the file while it is in the
-- trash or kept as an earlier content, because the bytes still lie there.
CREATE TABLE IF NOT EXISTS file_volumes (file_id TEXT PRIMARY KEY, volume TEXT NOT NULL) STRICT;
CREATE TABLE IF NOT EXISTS folder_volumes (
  folder_id TEXT PRIMARY KEY REFERENCES folders(id) ON DELETE CASCADE, volume TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS moves (
  file_id TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE, target TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL
) STRICT;
-- A deleted file leaves the table files, so nothing else has to know about the trash. batch: deleted together.
CREATE TABLE IF NOT EXISTS trash (
  id TEXT PRIMARY KEY, batch TEXT NOT NULL, path TEXT NOT NULL, name TEXT NOT NULL,
  size INTEGER NOT NULL, sha256 TEXT NOT NULL, created_at INTEGER NOT NULL, deleted_at INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS trash_batch ON trash (batch);
-- id names the bytes, file_id the file that has a newer content now.
CREATE TABLE IF NOT EXISTS file_history (
  id TEXT PRIMARY KEY, file_id TEXT NOT NULL, size INTEGER NOT NULL, sha256 TEXT NOT NULL,
  created_at INTEGER NOT NULL, replaced_at INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS file_history_file ON file_history (file_id);
CREATE TABLE IF NOT EXISTS upload_replaces (
  upload_id TEXT PRIMARY KEY REFERENCES uploads(id) ON DELETE CASCADE
) STRICT;
