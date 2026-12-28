// Package store keeps everything but the file contents in one SQLite database.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed schema.sql
var schema string

//go:embed 002_keys.sql
var keyRights string

//go:embed 003_resume.sql
var resume string

//go:embed 004_storage.sql
var storage string

//go:embed 005_volumes.sql
var volumes string

//go:embed 006_shares.sql
var links string

//go:embed 007_find.sql
var find string

//go:embed 008_speed.sql
var speed string

//go:embed 009_users.sql
var users string

//go:embed 010_devices.sql
var devices string

//go:embed 011_given.sql
var given string

// migrations[n] lifts the database from version n to n+1. Append only.
var migrations = []string{schema, keyRights, resume, storage, volumes, links, find, speed, users, devices, given}

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("name exists")
)

type Store struct {
	db   *sql.DB
	path string
}

func Open(path string) (*Store, error) {
	q := url.Values{}
	q.Set("_txlock", "immediate")
	for _, p := range []string{"busy_timeout(10000)", "journal_mode(WAL)", "synchronous(NORMAL)", "foreign_keys(1)"} {
		q.Add("_pragma", p)
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	return s, nil
}

// AfterNewer makes a database usable again that a newer version has already changed before it turned out not to work. All
// migrations only add, so the tables we know are as we left them. See TestWayBack.
func AfterNewer(path string) error {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer db.Close()
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version <= len(migrations) {
		return err
	}
	_, err = db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)))
	return err
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	var before int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&before); err != nil {
		return err
	}
	if before > 0 && before < len(migrations) {
		// The way back, see docs/guide/en/updates.md. Without this copy nothing is changed.
		dir := filepath.Join(filepath.Dir(s.path), "backups")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		target := filepath.Join(dir, fmt.Sprintf("before-migration-%d-to-%d-%s.db", before, len(migrations), time.Now().Format("2006-01-02-150405.000")))
		if err := s.Backup(context.Background(), target); err != nil {
			return fmt.Errorf("backup before the migration: %w", err)
		}
	}
	return s.tx(context.Background(), func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version > len(migrations) {
			return errors.New("was written by a newer version of Parcelyard")
		}
		for ; version < len(migrations); version++ {
			if _, err := tx.Exec(migrations[version]); err != nil {
				return err
			}
		}
		_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version))
		return err
	})
}

// StepBack marks the database for the previous version of Parcelyard. That is possible because the last migration only added
// tables, which the previous version does not look at. The next start of this version takes them up again.
func (s *Store) StepBack(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations)-1))
	return wrap(err)
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// list runs a query and scans every row. The rows are closed before it returns.
func list[T any](ctx context.Context, q querier, scan func(func(...any) error, *T) error, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows.Scan, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func one[T any](ctx context.Context, q querier, scan func(func(...any) error, *T) error, query string, args ...any) (*T, error) {
	var v T
	if err := scan(q.QueryRowContext(ctx, query, args...).Scan, &v); err != nil {
		return nil, wrap(err)
	}
	return &v, nil
}

// exec runs a statement that must touch at least one row.
func exec(ctx context.Context, q querier, query string, args ...any) error {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return wrap(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func wrap(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() {
		case sqlite3.SQLITE_CONSTRAINT_UNIQUE:
			return ErrExists
		case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
			return ErrNotFound
		}
	}
	return err
}

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// NewID returns 128 random bits as 26 lower case letters and digits.
func NewID() string { return strings.ToLower(rand.Text()) }

// Hash is for secrets that are already random (sessions, API keys, tickets). Passwords use argon2id.
func Hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func now() int64 { return time.Now().Unix() }

// ─── Settings ───────────────────────────────────────────────────────

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	if value == "" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", key)
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

// TakeSetting removes a setting if it still has this value, and reports whether it did. Of several calls at the same
// moment only one succeeds.
func (s *Store) TakeSetting(ctx context.Context, key, value string) (bool, error) {
	err := exec(ctx, s.db, "DELETE FROM settings WHERE key = ? AND value = ?", key, value)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// ─── Sessions ───────────────────────────────────────────────────────

const (
	sessionLife = 30 * 24 * time.Hour
	sessionIdle = 7 * 24 * time.Hour
)

func (s *Store) CreateSession(ctx context.Context) (token string, expires time.Time, err error) {
	token = NewID() + NewID()
	expires = time.Now().Add(sessionLife)
	_, err = s.db.ExecContext(ctx, "INSERT INTO sessions VALUES (?, ?, ?, ?)", Hash(token), now(), now(), expires.Unix())
	return token, expires, err
}

func (s *Store) CheckSession(ctx context.Context, token string) error {
	hash, t := Hash(token), now()
	var seen int64
	err := s.db.QueryRowContext(ctx, "SELECT last_seen_at FROM sessions WHERE token_hash = ? AND expires_at > ? AND last_seen_at > ?",
		hash, t, t-int64(sessionIdle.Seconds())).Scan(&seen)
	if err != nil {
		return wrap(err)
	}
	if t-seen > 300 {
		_, err = s.db.ExecContext(ctx, "UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?", t, hash)
	}
	return err
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", Hash(token))
	_, err2 := s.db.ExecContext(ctx, "DELETE FROM user_sessions WHERE token_hash = ?", Hash(token))
	return errors.Join(err, err2)
}

// DeleteOtherSessions signs the admin out everywhere except for the given token. An empty token signs out everywhere.
func (s *Store) DeleteOtherSessions(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash <> ?", Hash(token))
	return err
}

func (s *Store) CountSessions(ctx context.Context) (n int, err error) {
	t := now()
	err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE expires_at > ? AND last_seen_at > ?", t, t-int64(sessionIdle.Seconds())).Scan(&n)
	return
}

// ─── Passkeys ───────────────────────────────────────────────────────

type Passkey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Credential string `json:"-"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt *int64 `json:"lastUsedAt"`
}

func scanPasskey(scan func(...any) error, p *Passkey) error {
	return scan(&p.ID, &p.Name, &p.Credential, &p.CreatedAt, &p.LastUsedAt)
}

func (s *Store) Passkeys(ctx context.Context) ([]Passkey, error) {
	return list(ctx, s.db, scanPasskey, "SELECT id, name, credential, created_at, last_used_at FROM passkeys ORDER BY created_at")
}

func (s *Store) AddPasskey(ctx context.Context, id, name, credential string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO passkeys VALUES (?, ?, ?, ?, NULL)", id, name, credential, now())
	return wrap(err)
}

func (s *Store) TouchPasskey(ctx context.Context, id, credential string) error {
	return exec(ctx, s.db, "UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?", credential, now(), id)
}

func (s *Store) DeletePasskey(ctx context.Context, id string) error {
	return exec(ctx, s.db, "DELETE FROM passkeys WHERE id = ?", id)
}

// ─── API keys ───────────────────────────────────────────────────────

type APIKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Hint       string `json:"hint"`
	Scope      string `json:"scope"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt *int64 `json:"lastUsedAt"`

	Shares []KeyShare `json:"shares"` // where an upload key may publish
	User   *User      `json:"-"`      // whose key it is, only from CheckAPIKey
}

type KeyShare struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func scanKey(scan func(...any) error, k *APIKey) error {
	return scan(&k.ID, &k.Name, &k.Hint, &k.Scope, &k.CreatedAt, &k.LastUsedAt)
}

const keyCols = "SELECT id, name, hint, scope, created_at, last_used_at FROM api_keys"

// keyMark stands before the hash of keys that belong to an account. The previous version looks for the hash alone. It
// would take such a key for one of the admin, so it must not find it.
const keyMark = "konto:"

func (s *Store) APIKeys(ctx context.Context, owner string) ([]APIKey, error) {
	keys, err := list(ctx, s.db, scanKey, keyCols+" WHERE ifnull((SELECT o.user_id FROM key_owners o WHERE o.key_id = api_keys.id), '') = ? ORDER BY created_at", owner)
	for i := range keys {
		if err == nil {
			keys[i].Shares, err = s.keyShares(ctx, keys[i].ID)
		}
	}
	return keys, err
}

func (s *Store) keyShares(ctx context.Context, key string) ([]KeyShare, error) {
	return list(ctx, s.db, func(scan func(...any) error, k *KeyShare) error {
		err := scan(&k.ID, &k.Name)
		k.Name = plainName(k.Name)
		return err
	},
		"SELECT s.id, s.name FROM key_shares k JOIN shares s ON s.id = k.share_id WHERE k.key_id = ? ORDER BY s.name", key)
}

// CreateAPIKey returns the secret once. Only its hash is stored.
func (s *Store) CreateAPIKey(ctx context.Context, owner, name, scope string, shares ...string) (secret string, key *APIKey, err error) {
	secret = "parcelyard_" + NewID() + NewID()
	id, hash := NewID(), Hash(secret)
	if owner != "" {
		hash = keyMark + hash
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO api_keys (id, name, hint, token_hash, scope, created_at) VALUES (?, ?, ?, ?, ?, ?)", id, name, secret[len(secret)-4:], hash, scope, now())
		if err == nil {
			err = own(ctx, tx, "key_owners", id, owner)
		}
		for _, sh := range shares {
			if err == nil {
				_, err = tx.ExecContext(ctx, "INSERT INTO key_shares VALUES (?, ?) ON CONFLICT DO NOTHING", id, sh)
			}
		}
		return wrap(err)
	})
	if err != nil {
		return "", nil, err
	}
	if key, err = one(ctx, s.db, scanKey, keyCols+" WHERE id = ?", id); err == nil {
		key.Shares, err = s.keyShares(ctx, id)
	}
	return secret, key, err
}

func (s *Store) CheckAPIKey(ctx context.Context, secret string) (*APIKey, error) {
	user := Admin()
	k, err := one(ctx, s.db, scanKey, keyCols+" WHERE token_hash = ? AND id NOT IN (SELECT key_id FROM key_owners)", Hash(secret))
	if errors.Is(err, ErrNotFound) {
		if user, err = one(ctx, s.db, scanUser, userCols+" JOIN key_owners o ON o.user_id = u.id JOIN api_keys k ON k.id = o.key_id WHERE k.token_hash = ? AND u.locked = 0", keyMark+Hash(secret)); err == nil {
			k, err = one(ctx, s.db, scanKey, keyCols+" WHERE token_hash = ?", keyMark+Hash(secret))
		}
	}
	if err != nil {
		return nil, err
	}
	k.User = user
	if k.Shares, err = s.keyShares(ctx, k.ID); err != nil {
		return nil, err
	}
	if t := now(); k.LastUsedAt == nil || t-*k.LastUsedAt > 60 {
		_, err = s.db.ExecContext(ctx, "UPDATE api_keys SET last_used_at = ? WHERE id = ?", t, k.ID)
	}
	return k, err
}

func (s *Store) DeleteAPIKey(ctx context.Context, id string) error {
	return exec(ctx, s.db, "DELETE FROM api_keys WHERE id = ?", id)
}

// Tidy drops what has run out.
func (s *Store) Tidy(ctx context.Context) error {
	t := now()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ? OR last_seen_at <= ?", t, t-int64(sessionIdle.Seconds())); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM user_sessions WHERE expires_at <= ? OR last_seen_at <= ?", t, t-int64(sessionIdle.Seconds())); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM link_tickets WHERE expires_at <= ?", t); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM tickets WHERE expires_at <= ?", t)
	return err
}
