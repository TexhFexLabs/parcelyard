-- What an account lets others on this server look at: a file, or a folder with everything below it. Only new tables, see 004.
-- to_whom is the id of an account, 'admin' for the owner of the server, or 'all' for everybody with an account, also those
-- that come later. Whatever is moved away, thrown away or deleted is out of reach at once.
CREATE TABLE IF NOT EXISTS given (
  id TEXT PRIMARY KEY,
  file_id TEXT REFERENCES files(id) ON DELETE CASCADE, folder_id TEXT REFERENCES folders(id) ON DELETE CASCADE,
  to_whom TEXT NOT NULL, created_at INTEGER NOT NULL,
  CHECK ((file_id IS NULL) <> (folder_id IS NULL)), UNIQUE (file_id, to_whom), UNIQUE (folder_id, to_whom)
) STRICT;
CREATE INDEX IF NOT EXISTS given_to ON given (to_whom);
