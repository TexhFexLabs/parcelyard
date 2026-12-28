package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ─── Who somebody is ────────────────────────────────────────────────

const (
	RoleAdmin  = "admin"
	RoleMember = "member"
	RoleReader = "reader"
)

// User is an account. The admin has no row, no id and no folder: everything without another owner is his.
type User struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Quota        int64  `json:"quota"`
	Handle       string `json:"-"`
	PasswordHash string `json:"-"`
	Home         string `json:"-"`
	Locked       bool   `json:"locked"`
	SharesLocked bool   `json:"sharesLocked"`
	CreatedAt    int64  `json:"createdAt"`
	LastLogin    string `json:"lastLogin"` // a day, empty: never
	Access       bool   `json:"access"`    // there is a password or a passkey
	Invited      *int64 `json:"invited"`   // when the open invitation runs out
	Used         int64  `json:"used"`      // only filled in by Users
}

func Admin() *User { return &User{Role: RoleAdmin} }

func (u *User) IsAdmin() bool { return u.Role == RoleAdmin && u.ID == "" }

const userCols = `SELECT u.id, u.name, u.role, u.quota, u.handle, u.password_hash, u.folder_id, u.locked, u.shares_locked, u.created_at, u.last_login,
	u.password_hash <> '' OR EXISTS (SELECT 1 FROM user_passkeys p WHERE p.user_id = u.id), (SELECT i.expires_at FROM invites i WHERE i.user_id = u.id) FROM users u`

func scanUser(scan func(...any) error, u *User) error {
	return scan(&u.ID, &u.Name, &u.Role, &u.Quota, &u.Handle, &u.PasswordHash, &u.Home, &u.Locked, &u.SharesLocked, &u.CreatedAt, &u.LastLogin, &u.Access, &u.Invited)
}

func (s *Store) User(ctx context.Context, id string) (*User, error) {
	return one(ctx, s.db, scanUser, userCols+" WHERE u.id = ?", id)
}

func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	return one(ctx, s.db, scanUser, userCols+" WHERE u.name = ?", name)
}

func (s *Store) UserByHandle(ctx context.Context, handle string) (*User, error) {
	return one(ctx, s.db, scanUser, userCols+" WHERE u.handle = ?", handle)
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	us, err := list(ctx, s.db, scanUser, userCols+" ORDER BY u.name")
	for i := range us {
		if err == nil {
			us[i].Used, err = usedBy(ctx, s.db, us[i].ID)
		}
	}
	return us, err
}

// UserNames tells the name behind every id.
func (s *Store) UserNames(ctx context.Context) (map[string]string, error) {
	return s.pairs(ctx, "SELECT id, name FROM users")
}

// ─── Names ──────────────────────────────────────────────────────────

// The names of shares and tags are unique in the whole table, and that table cannot change any more. So those of an
// account carry its id behind a sign nobody can type. Two accounts may use the same name and never notice.
const nameMark = "\x1f"

func ownedName(owner, name string) string {
	if owner == "" {
		return name
	}
	return name + nameMark + owner
}

func plainName(name string) string {
	name, _, _ = strings.Cut(name, nameMark)
	return name
}

func homeName(name, id string) string { return "Account " + name + nameMark + id }

// ─── What belongs to whom ───────────────────────────────────────────

// area collects the folders of one account, its own folder included. For the admin it collects those of all the others.
// It takes the owner as the first argument of the query.
const area = `WITH RECURSIVE area (id) AS (
	SELECT folder_id FROM users WHERE ?1 = '' OR id = ?1 UNION SELECT c.id FROM folders c JOIN area ON c.parent_id = area.id
)`

// inArea is the condition for a column that names a folder.
func inArea(owner, column string) string {
	if owner == "" {
		return "ifnull(" + column + ", '') NOT IN (SELECT id FROM area)"
	}
	return column + " IN (SELECT id FROM area)"
}

// FolderOwner says to whom a folder belongs, empty for the admin, and whether it is the top folder of that account.
func (s *Store) FolderOwner(ctx context.Context, folder string) (owner string, home bool, err error) {
	return folderOwner(ctx, s.db, folder)
}

func folderOwner(ctx context.Context, q querier, folder string) (owner string, home bool, err error) {
	var top string
	err = q.QueryRowContext(ctx, `WITH RECURSIVE up (id, parent) AS (
		SELECT id, parent_id FROM folders WHERE id = ? UNION SELECT p.id, p.parent_id FROM folders p JOIN up ON p.id = up.parent
	) SELECT up.id, ifnull((SELECT u.id FROM users u WHERE u.folder_id = up.id), '') FROM up WHERE up.parent IS NULL`, folder).Scan(&top, &owner)
	return owner, owner != "" && top == folder, wrap(err)
}

func (s *Store) inFolder(ctx context.Context, query, id string) (string, error) {
	var folder *string
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&folder); err != nil {
		return "", wrap(err)
	}
	if folder == nil {
		return "", nil
	}
	owner, _, err := s.FolderOwner(ctx, *folder)
	return owner, err
}

func (s *Store) FileOwner(ctx context.Context, id string) (string, error) {
	return s.inFolder(ctx, "SELECT folder_id FROM files WHERE id = ?", id)
}

func (s *Store) UploadOwner(ctx context.Context, id string) (string, error) {
	return s.inFolder(ctx, "SELECT folder_id FROM uploads WHERE id = ?", id)
}

func (s *Store) ownerOf(ctx context.Context, table, column, owners, id string) (owner string, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT ifnull(o.user_id, '') FROM "+table+" x LEFT JOIN "+owners+" o ON o."+column+" = x.id WHERE x.id = ?", id).Scan(&owner)
	return owner, wrap(err)
}

func (s *Store) ShareOwner(ctx context.Context, id string) (string, error) {
	return s.ownerOf(ctx, "shares", "share_id", "share_owners", id)
}

func (s *Store) TagOwner(ctx context.Context, id string) (string, error) {
	return s.ownerOf(ctx, "tags", "tag_id", "tag_owners", id)
}

func (s *Store) KeyOwner(ctx context.Context, id string) (string, error) {
	return s.ownerOf(ctx, "api_keys", "key_id", "key_owners", id)
}

func (s *Store) TrashOwner(ctx context.Context, id string) (string, error) {
	return s.ownerOf(ctx, "trash", "trash_id", "trash_owners", id)
}

// own enters the owner of something new. The table is one of ours, never input.
func own(ctx context.Context, tx *sql.Tx, table, id, owner string) error {
	if owner == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO "+table+" VALUES (?, ?)", id, owner)
	return wrap(err)
}

// ─── Room ───────────────────────────────────────────────────────────

// QuotaError: the account has no room for this. Missing is how many bytes too much it would be.
type QuotaError struct{ Missing int64 }

func (e *QuotaError) Error() string { return "quota of the account is used up" }

// usedBy counts files, the trash, earlier contents and open uploads, these with their full size.
func usedBy(ctx context.Context, q querier, owner string) (n int64, err error) {
	err = q.QueryRowContext(ctx, area+`, held (id, size) AS MATERIALIZED (
			SELECT id, size FROM files WHERE folder_id IN (SELECT id FROM area)
			UNION ALL SELECT t.id, t.size FROM trash t JOIN trash_owners o ON o.trash_id = t.id WHERE o.user_id = ?1
		) SELECT (SELECT ifnull(sum(size), 0) FROM held) + (SELECT ifnull(sum(size), 0) FROM file_history WHERE file_id IN (SELECT id FROM held))
			+ (SELECT ifnull(sum(size), 0) FROM uploads WHERE state <> 'done' AND folder_id IN (SELECT id FROM area))`, owner).Scan(&n)
	return
}

// fits checks the limit of the account the folder belongs to. The admin has none. more is what is about to be added.
func fits(ctx context.Context, q querier, folder *string, more int64) error {
	if folder == nil {
		return nil
	}
	owner, _, err := folderOwner(ctx, q, *folder)
	if err != nil || owner == "" {
		return err
	}
	var quota int64
	if err := q.QueryRowContext(ctx, "SELECT quota FROM users WHERE id = ?", owner).Scan(&quota); err != nil {
		return wrap(err)
	}
	used, err := usedBy(ctx, q, owner)
	if err == nil && more > quota-used {
		return &QuotaError{more - (quota - used)}
	}
	return err
}

// Fits reports whether the account of the folder still keeps to its limit.
func (s *Store) Fits(ctx context.Context, folder *string) error { return fits(ctx, s.db, folder, 0) }

// OwnUsage counts the files of one account and what it has used of its limit.
func (s *Store) OwnUsage(ctx context.Context, owner string) (files, used int64, err error) {
	if err = s.db.QueryRowContext(ctx, area+" SELECT count(*) FROM files WHERE "+inArea(owner, "folder_id"), owner).Scan(&files); err == nil {
		used, err = usedBy(ctx, s.db, owner)
	}
	return
}

// ─── Accounts ───────────────────────────────────────────────────────

const InviteLife = 7 * 24 * time.Hour

// CreateUser makes the account with its folder and an invitation. The secret of the invitation is only returned here.
func (s *Store) CreateUser(ctx context.Context, name, role string, quota int64) (id, secret string, err error) {
	id = NewID()
	err = s.tx(ctx, func(tx *sql.Tx) error {
		home := NewID()
		if _, err := tx.ExecContext(ctx, "INSERT INTO users (id, name, role, quota, handle, folder_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			id, name, role, quota, NewID(), home, now()); err != nil {
			return wrap(err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO folders VALUES (?, NULL, ?, ?)", home, homeName(name, id), now()); err != nil {
			return wrap(err)
		}
		secret, err = invite(ctx, tx, id)
		return err
	})
	return id, secret, err
}

func invite(ctx context.Context, tx *sql.Tx, id string) (secret string, err error) {
	secret = NewID()
	_, err = tx.ExecContext(ctx, `INSERT INTO invites VALUES (?, ?, ?, ?) ON CONFLICT (user_id) DO UPDATE SET token_hash = excluded.token_hash,
		created_at = excluded.created_at, expires_at = excluded.expires_at`, id, Hash(secret), now(), time.Now().Add(InviteLife).Unix())
	return secret, wrap(err)
}

// Invite replaces an earlier invitation of the account.
func (s *Store) Invite(ctx context.Context, id string) (secret string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		secret, err = invite(ctx, tx, id)
		return err
	})
	return secret, err
}

func (s *Store) WithdrawInvite(ctx context.Context, id string) error {
	return exec(ctx, s.db, "DELETE FROM invites WHERE user_id = ?", id)
}

// InvitedUser finds the account of an invitation that still holds. A locked account cannot be entered this way either.
func (s *Store) InvitedUser(ctx context.Context, secret string) (*User, error) {
	return one(ctx, s.db, scanUser, userCols+" JOIN invites v ON v.user_id = u.id WHERE v.token_hash = ? AND v.expires_at > ? AND u.locked = 0", Hash(secret), now())
}

// AcceptInvite takes the invitation and sets the new way in, in one step. Of several calls at the same moment only one
// succeeds. Whatever opened the account before does not any more. Either a password hash or a passkey is given.
func (s *Store) AcceptInvite(ctx context.Context, secret, passwordHash string, passkey *Passkey) (id string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `DELETE FROM invites WHERE token_hash = ? AND expires_at > ?
			AND user_id IN (SELECT id FROM users WHERE locked = 0) RETURNING user_id`, Hash(secret), now()).Scan(&id)
		if err != nil {
			return wrap(err)
		}
		for _, query := range []string{"DELETE FROM user_sessions WHERE user_id = ?", "DELETE FROM user_passkeys WHERE user_id = ?"} {
			if _, err := tx.ExecContext(ctx, query, id); err != nil {
				return err
			}
		}
		if err := exec(ctx, tx, "UPDATE users SET password_hash = ? WHERE id = ?", passwordHash, id); err != nil {
			return err
		}
		if passkey == nil {
			return nil
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO user_passkeys VALUES (?, ?, ?, ?, ?, NULL)", passkey.ID, id, passkey.Name, passkey.Credential, now())
		return wrap(err)
	})
	return id, err
}

// ChangeUser writes role, limit and locks. Locking also ends all sessions.
func (s *Store) ChangeUser(ctx context.Context, u *User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := exec(ctx, tx, "UPDATE users SET role = ?, quota = ?, locked = ?, shares_locked = ? WHERE id = ?", u.Role, u.Quota, u.Locked, u.SharesLocked, u.ID); err != nil {
			return err
		}
		if !u.Locked {
			return nil
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM user_sessions WHERE user_id = ?", u.ID)
		return err
	})
}

func (s *Store) SetUserPassword(ctx context.Context, id, hash string) error {
	return exec(ctx, s.db, "UPDATE users SET password_hash = ? WHERE id = ?", hash, id)
}

// OpenUploadsOf names the uploads of an account that are not finished.
func (s *Store) OpenUploadsOf(ctx context.Context, owner string) ([]string, error) {
	return list(ctx, s.db, scanString, area+" SELECT id FROM uploads WHERE state IN ('open', 'failed') AND "+inArea(owner, "folder_id"), owner)
}

func scanString(scan func(...any) error, v *string) error { return scan(v) }

// DeleteUser removes the account. Its shares, links and keys end. Its folder becomes an ordinary one of the admin, and so
// does its trash. With toTrash the folder then goes into the trash of the admin. It returns the covers nobody needs now.
func (s *Store) DeleteUser(ctx context.Context, id string, toTrash bool) (covers []string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		u, err := one(ctx, tx, scanUser, userCols+" WHERE u.id = ?", id)
		if err != nil {
			return err
		}
		shares, err := list(ctx, tx, scanString, "SELECT share_id FROM share_owners WHERE user_id = ?", id)
		if err != nil {
			return err
		}
		if covers, err = list(ctx, tx, scanString, "SELECT s.cover FROM shares s JOIN share_owners o ON o.share_id = s.id WHERE o.user_id = ? AND s.cover <> ''", id); err != nil {
			return err
		}
		for _, sh := range shares {
			if err := deleteShare(ctx, tx, sh); err != nil {
				return err
			}
		}
		// Nothing is given to it any more, and what it has given ends like its shares: the files become the admin's.
		if _, err := tx.ExecContext(ctx, area+` DELETE FROM given WHERE to_whom = ?1 OR folder_id IN (SELECT id FROM area)
			OR file_id IN (SELECT id FROM files WHERE folder_id IN (SELECT id FROM area))`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM api_keys WHERE id IN (SELECT key_id FROM key_owners WHERE user_id = ?)", id); err != nil {
			return err
		}
		folder, err := freeFolderName(ctx, tx, "Account "+u.Name)
		if err != nil {
			return err
		}
		if err := giveTags(ctx, tx, id); err != nil {
			return err
		}
		if err := giveTrash(ctx, tx, id, folder); err != nil {
			return err
		}
		if err := exec(ctx, tx, "DELETE FROM users WHERE id = ?", id); err != nil {
			return err
		}
		if err := exec(ctx, tx, "UPDATE folders SET name = ? WHERE id = ?", folder, u.Home); err != nil {
			return err
		}
		if toTrash {
			return trashFolder(ctx, tx, u.Home)
		}
		return nil
	})
	return covers, err
}

func freeFolderName(ctx context.Context, tx *sql.Tx, want string) (string, error) {
	for name, n := want, 2; ; n++ {
		var taken bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM folders WHERE parent_id IS NULL AND name = ?)", name).Scan(&taken); err != nil || !taken {
			return name, err
		}
		name = numbered(want, n)
	}
}

// giveTags hands the tags to the admin. One that he has under the same name takes over the files.
func giveTags(ctx context.Context, tx *sql.Tx, owner string) error {
	tags, err := list(ctx, tx, scanTag, tagCols+" JOIN tag_owners o ON o.tag_id = t.id WHERE o.user_id = ?", owner)
	if err != nil {
		return err
	}
	for _, t := range tags {
		var same string
		err := tx.QueryRowContext(ctx, "SELECT id FROM tags WHERE name = ?", t.Name).Scan(&same)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, "UPDATE tags SET name = ? WHERE id = ?", t.Name, t.ID)
		} else if err == nil {
			if _, err = tx.ExecContext(ctx, "INSERT INTO file_tags SELECT file_id, ? FROM file_tags WHERE tag_id = ? ON CONFLICT DO NOTHING", same, t.ID); err == nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM tags WHERE id = ?", t.ID)
			}
		}
		if err != nil {
			return wrap(err)
		}
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM tag_owners WHERE user_id = ?", owner)
	return err
}

// giveTrash hands the trash to the admin. From there things go back into what was the folder of the account.
func giveTrash(ctx context.Context, tx *sql.Tx, owner, folder string) error {
	old, err := list(ctx, tx, scanTrash, trashCols+" WHERE id IN (SELECT trash_id FROM trash_owners WHERE user_id = ?)", owner)
	if err != nil {
		return err
	}
	for _, t := range old {
		raw, err := json.Marshal(append([]string{folder}, t.Path...))
		if err != nil {
			return err
		}
		if err := exec(ctx, tx, "UPDATE trash SET path = ? WHERE id = ?", string(raw), t.ID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM trash_owners WHERE user_id = ?", owner)
	return err
}

// ─── Sessions and passkeys of accounts ──────────────────────────────

// SessionUser finds out whose session it is. A locked account has none.
func (s *Store) SessionUser(ctx context.Context, token string) (*User, error) {
	if err := s.CheckSession(ctx, token); !errors.Is(err, ErrNotFound) {
		if err != nil {
			return nil, err
		}
		return Admin(), nil
	}
	hash, t := Hash(token), now()
	u, err := one(ctx, s.db, scanUser, userCols+" JOIN user_sessions x ON x.user_id = u.id WHERE x.token_hash = ? AND x.expires_at > ? AND x.last_seen_at > ? AND u.locked = 0",
		hash, t, t-int64(sessionIdle.Seconds()))
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE user_sessions SET last_seen_at = ?1 WHERE token_hash = ?2 AND last_seen_at < ?1 - 300", t, hash)
	return u, err
}

// CreateUserSession fails for an account that was locked or deleted meanwhile. It notes the day.
func (s *Store) CreateUserSession(ctx context.Context, id string) (token string, expires time.Time, err error) {
	token = NewID() + NewID()
	expires = time.Now().Add(sessionLife)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := exec(ctx, tx, "UPDATE users SET last_login = ? WHERE id = ? AND locked = 0", time.Now().Format(time.DateOnly), id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO user_sessions VALUES (?, ?, ?, ?, ?)", Hash(token), id, now(), now(), expires.Unix())
		return wrap(err)
	})
	return token, expires, err
}

// DeleteOtherUserSessions signs the account out everywhere except for the given token.
func (s *Store) DeleteOtherUserSessions(ctx context.Context, id, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM user_sessions WHERE user_id = ? AND token_hash <> ?", id, Hash(token))
	return err
}

func (s *Store) CountUserSessions(ctx context.Context, id string) (n int, err error) {
	t := now()
	err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM user_sessions WHERE user_id = ? AND expires_at > ? AND last_seen_at > ?", id, t, t-int64(sessionIdle.Seconds())).Scan(&n)
	return
}

func (s *Store) UserPasskeys(ctx context.Context, id string) ([]Passkey, error) {
	return list(ctx, s.db, scanPasskey, "SELECT id, name, credential, created_at, last_used_at FROM user_passkeys WHERE user_id = ? ORDER BY created_at", id)
}

func (s *Store) AddUserPasskey(ctx context.Context, user, id, name, credential string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO user_passkeys VALUES (?, ?, ?, ?, ?, NULL)", id, user, name, credential, now())
	return wrap(err)
}

func (s *Store) TouchUserPasskey(ctx context.Context, user, id, credential string) error {
	return exec(ctx, s.db, "UPDATE user_passkeys SET credential = ?, last_used_at = ? WHERE id = ? AND user_id = ?", credential, now(), id, user)
}

func (s *Store) DeleteUserPasskey(ctx context.Context, user, id string) error {
	return exec(ctx, s.db, "DELETE FROM user_passkeys WHERE id = ? AND user_id = ?", id, user)
}

// IdleGuests lists unfinished uploads of strangers into the requests of an account that nobody has touched since the
// given time, the longest first.
func (s *Store) IdleGuests(ctx context.Context, owner string, before int64) ([]OpenUpload, error) {
	return list(ctx, s.db, func(scan func(...any) error, u *OpenUpload) error { return scan(&u.ID, &u.Size) },
		area+` SELECT u.id, u.size FROM uploads u JOIN request_uploads r ON r.upload_id = u.id
			WHERE u.state IN ('open', 'failed') AND u.updated_at < ? AND `+inArea(owner, "u.folder_id")+" ORDER BY u.updated_at", owner, before)
}

// HomeOf finds the folder of an account by its name, for work on the server itself.
func (s *Store) HomeOf(ctx context.Context, name string) (string, error) {
	u, err := s.UserByName(ctx, strings.ToLower(name))
	if errors.Is(err, ErrNotFound) {
		return "", fmt.Errorf("there is no account %q", name)
	}
	if err != nil {
		return "", err
	}
	return u.Home, nil
}

// UploadsOf is Uploads for one account.
func (s *Store) UploadsOf(ctx context.Context, owner, state string) ([]Upload, error) {
	us, err := list(ctx, s.db, scanUpload, area+uploadCols+" WHERE state = ? AND "+inArea(owner, "folder_id")+" ORDER BY created_at", owner, state)
	for i := range us {
		if err == nil {
			err = s.withParts(ctx, &us[i])
		}
	}
	return us, err
}
