-- Devices that may reach the administration from outside, by the SHA-256 of their client certificate. Whoever is not in
-- here does not get through, however valid the certificate is.
CREATE TABLE IF NOT EXISTS devices (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL,
  fingerprint TEXT NOT NULL UNIQUE, cert_id TEXT NOT NULL DEFAULT '', -- how Cloudflare calls it, empty for our own
  created_at INTEGER NOT NULL, set_up_at INTEGER, seen TEXT NOT NULL DEFAULT '', -- only the day
  blocked_at INTEGER
) STRICT;
