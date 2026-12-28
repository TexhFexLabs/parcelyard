-- Where files are kept: only here, also in R2, or decided by rule. No row means: like the share, or like the default.
-- Only new tables and nothing changed in old ones, so the previous version can still work with this database after
-- "parcelyard downgrade". That is also why everything here may run twice.
CREATE TABLE IF NOT EXISTS file_choices (
  file_id TEXT PRIMARY KEY, choice TEXT NOT NULL CHECK (choice IN ('server', 'r2', 'auto'))
) STRICT;
CREATE TABLE IF NOT EXISTS share_choices (
  share_id TEXT PRIMARY KEY REFERENCES shares(id) ON DELETE CASCADE, choice TEXT NOT NULL CHECK (choice IN ('server', 'r2', 'auto'))
) STRICT;
-- A choice can be made while the file is still being uploaded. Upload and file have the same id.
CREATE TRIGGER IF NOT EXISTS file_choice_gone AFTER DELETE ON files BEGIN
  DELETE FROM file_choices WHERE file_id = OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS upload_choice_gone AFTER DELETE ON uploads WHEN NOT EXISTS (SELECT 1 FROM files WHERE id = OLD.id) BEGIN
  DELETE FROM file_choices WHERE file_id = OLD.id;
END;
-- We keep use_r2 in step with the choice. If they differ, the previous version was at work in between, and what was
-- set there last is what holds.
DELETE FROM share_choices WHERE choice = 'server' AND share_id IN (SELECT id FROM shares WHERE use_r2 = 1);
INSERT INTO share_choices SELECT id, 'server' FROM shares WHERE use_r2 = 0 ON CONFLICT DO UPDATE SET choice = 'server';
