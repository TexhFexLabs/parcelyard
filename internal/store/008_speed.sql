-- The storage page: measured speeds, one point per day for every disk, and the date a file had where it came from.
-- Only new tables, see 004. Everything here may run twice.
-- place: volume:<name>, line (browser and server) or r2. up is towards that place, down comes from there, in bytes per
-- second.
CREATE TABLE IF NOT EXISTS speeds (
  place TEXT NOT NULL, at INTEGER NOT NULL, up INTEGER NOT NULL, down INTEGER NOT NULL,
  PRIMARY KEY (place, at)
) STRICT, WITHOUT ROWID;
-- place: the name of a disk, or r2. A disk cannot be called r2.
CREATE TABLE IF NOT EXISTS space_days (
  day TEXT NOT NULL, place TEXT NOT NULL, used INTEGER NOT NULL, other INTEGER NOT NULL, free INTEGER NOT NULL,
  PRIMARY KEY (day, place)
) STRICT, WITHOUT ROWID;
-- The fastest the server has sent out a file on that day. Nothing about who got it.
CREATE TABLE IF NOT EXISTS line_days (day TEXT PRIMARY KEY, best INTEGER NOT NULL) STRICT;
-- When the content was last changed at its origin, in milliseconds. The row stays while the bytes lie on a disk, so it
-- also survives the trash.
CREATE TABLE IF NOT EXISTS file_dates (file_id TEXT PRIMARY KEY, modified INTEGER NOT NULL) STRICT;
CREATE TRIGGER IF NOT EXISTS file_date_kept AFTER INSERT ON files WHEN EXISTS (SELECT 1 FROM uploads WHERE id = NEW.id AND modified > 0) BEGIN
  INSERT INTO file_dates SELECT id, modified FROM uploads WHERE id = NEW.id ON CONFLICT DO NOTHING;
END;
INSERT INTO file_dates SELECT u.id, u.modified FROM uploads u JOIN files f ON f.id = u.id WHERE u.modified > 0 ON CONFLICT DO NOTHING;
