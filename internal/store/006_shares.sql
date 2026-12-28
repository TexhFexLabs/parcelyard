-- Folders as shares, requests for files, several links per share. Only new tables, see 004.
-- The first link of a share stays in the table shares, with its rules and its count, so old links work on and the
-- previous version can read them. What is new about a share is here. A share without a row offers versions.
CREATE TABLE IF NOT EXISTS share_more (
  share_id TEXT PRIMARY KEY REFERENCES shares(id) ON DELETE CASCADE,
  kind TEXT NOT NULL DEFAULT 'files' CHECK (kind IN ('files', 'folder', 'request')),
  folder_id TEXT REFERENCES folders(id) ON DELETE SET NULL,
  link_name TEXT NOT NULL DEFAULT '',                              -- of the first link
  halted INTEGER NOT NULL DEFAULT 0, first_locked INTEGER NOT NULL DEFAULT 0,
  accent TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '',  -- look of the page
  max_file INTEGER NOT NULL DEFAULT 0, max_total INTEGER NOT NULL DEFAULT 0, max_files INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE TABLE IF NOT EXISTS share_links (
  id TEXT PRIMARY KEY, share_id TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE, slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL, password_hash TEXT NOT NULL DEFAULT '', expires_at INTEGER, max_downloads INTEGER,
  download_count INTEGER NOT NULL DEFAULT 0, locked INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS share_links_share ON share_links (share_id);
-- Like tickets, for further links and for shared folders. item_id starts with the link.
CREATE TABLE IF NOT EXISTS link_tickets (
  token_hash TEXT PRIMARY KEY, item_id TEXT NOT NULL, bytes_left INTEGER NOT NULL,
  held INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL
) STRICT;
-- Daily sums by one property at a time. They are never combined, a combination could describe a single visitor.
CREATE TABLE IF NOT EXISTS stats_by (
  day TEXT NOT NULL, share_id TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('link', 'country', 'device')), value TEXT NOT NULL,
  views INTEGER NOT NULL DEFAULT 0, downloads INTEGER NOT NULL DEFAULT 0, bytes INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, share_id, kind, value)
) STRICT, WITHOUT ROWID;
-- What strangers brought. The row stays when the file is there, it counts towards the limits of the request.
CREATE TABLE IF NOT EXISTS request_uploads (
  upload_id TEXT PRIMARY KEY, share_id TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE, link_id TEXT NOT NULL,
  token_hash TEXT NOT NULL, size INTEGER NOT NULL, created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS request_uploads_share ON request_uploads (share_id);
CREATE TRIGGER IF NOT EXISTS request_upload_gone AFTER DELETE ON uploads WHEN OLD.state <> 'done' BEGIN
  DELETE FROM request_uploads WHERE upload_id = OLD.id;
END;
-- So far a lock held for the whole share, with its only link. If the previous version was at work in between, what was
-- set there last is what holds.
UPDATE share_more SET halted = 0, first_locked = 0 WHERE halted = 1 AND share_id IN (SELECT id FROM shares WHERE locked = 0);
INSERT INTO share_more (share_id, halted) SELECT id, 1 FROM shares WHERE locked = 1 ON CONFLICT DO UPDATE SET halted = 1;
