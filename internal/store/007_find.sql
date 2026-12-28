-- Tags. Only new tables, see 004.
CREATE TABLE IF NOT EXISTS tags (
  id TEXT PRIMARY KEY, name TEXT NOT NULL COLLATE NOCASE UNIQUE, color TEXT NOT NULL, created_at INTEGER NOT NULL
) STRICT;
-- No reference to files: the row stays while the file is in the trash, and goes with it for good.
CREATE TABLE IF NOT EXISTS file_tags (
  file_id TEXT NOT NULL, tag_id TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  PRIMARY KEY (file_id, tag_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS file_tags_tag ON file_tags (tag_id);
CREATE INDEX IF NOT EXISTS files_created ON files (created_at);
CREATE INDEX IF NOT EXISTS folders_parent ON folders (parent_id);
CREATE INDEX IF NOT EXISTS files_folder ON files (folder_id);
