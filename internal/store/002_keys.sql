-- An upload key only reaches what it brought itself and the shares chosen for it.
ALTER TABLE uploads ADD COLUMN key_id TEXT REFERENCES api_keys(id) ON DELETE SET NULL;
ALTER TABLE files ADD COLUMN key_id TEXT REFERENCES api_keys(id) ON DELETE SET NULL;
ALTER TABLE versions ADD COLUMN key_id TEXT REFERENCES api_keys(id) ON DELETE SET NULL;
CREATE TABLE key_shares (
  key_id TEXT NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
  share_id TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE,
  PRIMARY KEY (key_id, share_id)
) STRICT, WITHOUT ROWID;
