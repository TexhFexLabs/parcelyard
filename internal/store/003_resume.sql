-- What running transfers have reserved. After a crash the next start gives it back.
ALTER TABLE tickets ADD COLUMN held INTEGER NOT NULL DEFAULT 0;
-- An upload key puts its files into one folder of its own.
ALTER TABLE api_keys ADD COLUMN folder_id TEXT REFERENCES folders(id) ON DELETE SET NULL;
