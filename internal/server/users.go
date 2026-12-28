package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"hash/fnv"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// ─── Accounts, for the admin ────────────────────────────────────────

const maxUsers = 200

var (
	userName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)

	errUserName = &apiError{status: 400, Code: "bad_user_name", Message: "The user name needs 2 to 32 characters: lower case letters, digits, dot, hyphen. It starts with a letter or a digit."}
	errInvite   = &apiError{status: 403, Code: "bad_invite", Message: "This invitation is not valid, or no longer."}
)

// adminNames open the account of the admin. The page has always told password managers the first one.
var adminNames = []string{"", "parcelyard", "admin"}

func foldName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func (s *Server) getUsers(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.Users(r.Context())
	if err != nil {
		return err
	}
	return ok(w, list)
}

type userInput struct {
	Role         *string
	Quota        *int64
	Locked       *bool
	SharesLocked *bool
}

func (in *userInput) apply(u *store.User) error {
	if in.Role != nil {
		if u.Role = *in.Role; u.Role != store.RoleMember && u.Role != store.RoleReader {
			return bad("Role: member or reader.")
		}
	}
	if in.Quota != nil {
		if u.Quota = *in.Quota; u.Quota < 1 || u.Quota > 1<<50 {
			return bad("Every account needs a storage limit.")
		}
	}
	if in.Locked != nil {
		u.Locked = *in.Locked
	}
	if in.SharesLocked != nil {
		u.SharesLocked = *in.SharesLocked
	}
	return nil
}

func (s *Server) inviteLink(r *http.Request, secret string) map[string]any {
	// Behind the #, so the secret is never sent as an address.
	return map[string]any{"url": s.adminOrigin(r) + "/admin/invite#" + secret, "expiresAt": time.Now().Add(store.InviteLife).Unix()}
}

func (s *Server) postUser(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Name string
		userInput
	}](w, r, smallBody)
	if err != nil {
		return err
	}
	name := foldName(in.Name)
	if !userName.MatchString(name) || slices.Contains(adminNames, name) {
		return errUserName
	}
	u := &store.User{}
	if in.Role == nil || in.Quota == nil {
		return bad("The role or the storage limit is missing.")
	}
	if err := in.apply(u); err != nil {
		return err
	}
	if all, err := s.store.Users(r.Context()); err != nil {
		return err
	} else if len(all) >= maxUsers {
		return bad("No more accounts are possible.")
	}
	_, secret, err := s.store.CreateUser(r.Context(), name, u.Role, u.Quota)
	if err != nil {
		return err
	}
	return ok(w, s.inviteLink(r, secret))
}

func (s *Server) patchUser(w http.ResponseWriter, r *http.Request) error {
	in, err := read[userInput](w, r, smallBody)
	if err != nil {
		return err
	}
	u, err := s.store.User(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := in.apply(u); err != nil {
		return err
	}
	if err := s.store.ChangeUser(r.Context(), u); err != nil {
		return err
	}
	if u.Locked {
		s.live.endOf(u.ID)
	}
	s.mirror.Kick() // copies in R2 of shares that are closed now have to go
	return done(w)
}

func (s *Server) postInvite(w http.ResponseWriter, r *http.Request) error {
	if _, err := read[struct{}](w, r, smallBody); err != nil {
		return err
	}
	secret, err := s.store.Invite(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, s.inviteLink(r, secret))
}

func (s *Server) deleteInvite(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.WithdrawInvite(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return done(w)
}

// deleteUser needs to be told what becomes of the files: keep hands them to the admin, trash puts them into his trash.
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) error {
	files := r.URL.Query().Get("files")
	if files != "keep" && files != "trash" {
		return bad("What happens to the files? files=keep or files=trash.")
	}
	// From here on it has to come to an end, also if the browser goes away.
	ctx := context.WithoutCancel(r.Context())
	u, err := s.store.User(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	u.Locked, u.SharesLocked = true, true // so nothing new begins
	if err := s.store.ChangeUser(ctx, u); err != nil {
		return err
	}
	s.live.endOf(u.ID)
	uploads, err := s.store.OpenUploadsOf(ctx, u.ID)
	if err != nil {
		return err
	}
	for _, id := range uploads {
		if err := s.dropUpload(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	covers, err := s.store.DeleteUser(ctx, u.ID, files == "trash")
	if err != nil {
		return err
	}
	for _, c := range covers {
		s.removeCover(c)
	}
	s.mirror.Kick()
	return done(w)
}

// endOf stops what an account is loading right now.
func (b *liveBook) endOf(account string) {
	b.mu.Lock()
	var own []*sending
	for _, x := range b.sending {
		if x.account == account {
			own = append(own, x)
		}
	}
	b.mu.Unlock()
	for _, x := range own {
		x.end()
	}
}

// ─── Coming in by an invitation ─────────────────────────────────────

// The secret has 128 random bits. Nobody guesses it, so there is no limit that strangers could use up.

func (s *Server) invited(ctx context.Context, code string) (*store.User, error) {
	u, err := s.store.InvitedUser(ctx, code)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errInvite
	}
	return u, err
}

func (s *Server) lookAtInvite(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Code string }](w, r, smallBody)
	if err != nil {
		return err
	}
	u, err := s.invited(r.Context(), in.Code)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"name": u.Name, "role": u.Role, "quota": u.Quota, "again": u.Access})
}

// accept is the end of both ways. Only the first of several gets through.
func (s *Server) accept(w http.ResponseWriter, r *http.Request, code, hash string, passkey *store.Passkey) error {
	id, err := s.store.AcceptInvite(r.Context(), code, hash, passkey)
	if errors.Is(err, store.ErrNotFound) {
		return errInvite
	}
	if err != nil {
		return err
	}
	u, err := s.store.User(r.Context(), id)
	if err != nil {
		return err
	}
	return s.startSession(w, r, u)
}

func (s *Server) acceptInvite(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Code, Password string }](w, r, smallBody)
	if err != nil {
		return err
	}
	if _, err := s.invited(r.Context(), in.Code); err != nil {
		return err
	}
	// A password that is refused leaves the invitation valid.
	hash, err := hashPassword(r.Context(), in.Password)
	if err != nil {
		return err
	}
	return s.accept(w, r, in.Code, hash, nil)
}

func (s *Server) beginInvitePasskey(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Code string }](w, r, smallBody)
	if err != nil {
		return err
	}
	u, err := s.invited(r.Context(), in.Code)
	if err != nil {
		return err
	}
	return s.registerPasskey(w, r, u, "invite "+u.ID)
}

func (s *Server) finishInvitePasskey(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Code, Name string
		Credential json.RawMessage
	}](w, r, passkeyMax)
	if err != nil {
		return err
	}
	u, err := s.invited(r.Context(), in.Code)
	if err != nil {
		return err
	}
	key, err := s.newPasskey(w, r, u, "invite "+u.ID, in.Name, in.Credential)
	if err != nil {
		return err
	}
	return s.accept(w, r, in.Code, "", key)
}

// ─── Signing in ─────────────────────────────────────────────────────

// checkUserPassword gives a wrong password, an unknown name, a locked account and one without a password the same answer
// after the same work.
//
// The limits are apart from those of the admin, so nobody can use them to keep him out. There are as many of them as
// accounts and a fixed number for names that do not exist, so making up names does not fill anything.
func (s *Server) checkUserPassword(r *http.Request, name, password string) (*store.User, error) {
	u, err := s.store.UserByName(r.Context(), name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	scope, hash := "", auth.Nobody
	if u == nil {
		h := fnv.New32a()
		h.Write([]byte(name))
		scope = "? " + strconv.Itoa(int(h.Sum32()%1000))
	} else {
		scope = u.ID
		if u.PasswordHash != "" {
			hash = u.PasswordHash
		}
	}
	try := func() (bool, error) {
		if len(password) > 1000 {
			password = "" // fits nothing
		}
		good, err := auth.CheckPassword(r.Context(), hash, password)
		return good && u != nil && u.PasswordHash != "" && !u.Locked, err
	}
	if u != nil {
		if device := s.userDevice(r, u.ID); device != "" {
			return u, s.limited(s.userIP, nil, scope, "device "+device, try)
		}
	}
	return u, s.limited(s.userIP, s.userAll, scope, s.visitor(r), func() (bool, error) { return s.queued(r.Context(), try) })
}

// queued lets strangers check one password at a time, and only a few wait. Checking takes much work and memory, and there
// are only two places for it in the whole server: one always stays free for the admin and for devices that are known.
func (s *Server) queued(ctx context.Context, try func() (bool, error)) (bool, error) {
	select {
	case s.queue <- struct{}{}:
		defer func() { <-s.queue }()
	default:
		return false, errBusy
	}
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return try()
}

// userDevice is device for one account. A device of a member must never count as one of the admin's: his password would
// then be open to guessing without the common limit.
func (s *Server) userDevice(r *http.Request, user string) string {
	id, _ := s.unseal("device "+user, s.cookie(r, "parcelyard_user_device"))
	return id
}

func (s *Server) rememberUserDevice(w http.ResponseWriter, r *http.Request, user string) {
	id := s.userDevice(r, user)
	if id == "" {
		id = store.NewID()
	}
	s.setCookie(w, r, "parcelyard_user_device", s.seal("device "+user, id, deviceLife), deviceLife, http.SameSiteStrictMode)
}

// holderByHandle finds the account a passkey names.
func (s *Server) holderByHandle(ctx context.Context, handle string) (*holder, error) {
	admin, err := s.holder(ctx, store.Admin())
	if err != nil || string(admin.id) == handle {
		return admin, err
	}
	u, err := s.store.UserByHandle(ctx, handle)
	if err != nil {
		return nil, err
	}
	if u.Locked {
		return nil, errUnauthorized
	}
	return s.holder(ctx, u)
}

func (s *Server) passkeys(ctx context.Context, u *store.User) ([]store.Passkey, error) {
	if u.IsAdmin() {
		return s.store.Passkeys(ctx)
	}
	return s.store.UserPasskeys(ctx, u.ID)
}

// newPasskey checks what the browser has made.
func (s *Server) newPasskey(w http.ResponseWriter, r *http.Request, u *store.User, flow, name string, raw json.RawMessage) (*store.Passkey, error) {
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	data := s.closeFlow(w, r, flow)
	parsed, err := protocol.ParseCredentialCreationResponseBytes(raw)
	if err != nil || data == nil {
		return nil, passkeyFailed()
	}
	o, err := s.holder(r.Context(), u)
	if err != nil {
		return nil, err
	}
	wa, err := passkeysAt(r)
	if err != nil {
		return nil, err
	}
	cred, err := wa.CreateCredential(o, *data, parsed)
	if err != nil {
		return nil, passkeyFailed()
	}
	kept, err := json.Marshal(cred)
	return &store.Passkey{ID: base64.RawURLEncoding.EncodeToString(cred.ID), Name: name, Credential: string(kept)}, err
}
