package server

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

const (
	minPassword = 14
	setupLife   = time.Hour
)

// NewSetupCode replaces any earlier code. Whoever has it may set a new password within the hour.
func NewSetupCode(ctx context.Context, st *store.Store) (string, error) {
	code, setting := newSetupCode()
	return code, st.SetSetting(ctx, "setup_code", setting)
}

// newSetupCode returns a code and what the setting says about it.
func newSetupCode() (code, setting string) {
	code = store.NewID()
	return code, store.Hash(code) + " " + strconv.FormatInt(time.Now().Add(setupLife).Unix(), 10)
}

func (s *Server) getStatus(w http.ResponseWriter, r *http.Request) error {
	hash, err := s.store.Setting(r.Context(), "password")
	if err != nil {
		return err
	}
	keys, err := s.store.Passkeys(r.Context())
	if err != nil {
		return err
	}
	who, name, role := s.signedIn(r), "", ""
	if who != nil {
		name, role = who.Name, who.Role
	}
	// Only for the owner: whether the assistant still has to be gone through.
	fresh := who != nil && who.IsAdmin() && !s.settings.Get().Done
	return ok(w, map[string]any{
		"fresh": fresh, "ready": hash != "" || len(keys) > 0, "signedIn": who != nil, "passkeys": len(keys) > 0, "name": name, "role": role,
	})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	var token string
	var expires time.Time
	var err error
	if u.IsAdmin() {
		token, expires, err = s.store.CreateSession(r.Context())
	} else {
		token, expires, err = s.store.CreateUserSession(r.Context(), u.ID)
	}
	if err != nil {
		return err
	}
	s.setCookie(w, r, "parcelyard_session", token, time.Until(expires), http.SameSiteStrictMode)
	if u.IsAdmin() {
		s.rememberDevice(w, r)
	} else {
		s.rememberUserDevice(w, r, u.ID)
	}
	return done(w)
}

func hashPassword(ctx context.Context, password string) (string, error) {
	if utf8.RuneCountInString(password) < minPassword || len(password) > 1000 {
		return "", &apiError{status: 400, Code: "weak_password", Message: "The password needs at least 14 characters."}
	}
	return auth.HashAdmin(ctx, password)
}

// limited runs one guess under both limits, per visitor and overall. Only wrong guesses are held against anyone.
// Without the second limit a visitor is not slowed down by what others do.
func (s *Server) limited(own, all *auth.Limiter, scope, visitor string, try func() (bool, error)) error {
	key := scope + "|" + visitor
	if wait := own.Take(key); wait > 0 {
		return tooMany(wait)
	}
	if all != nil {
		if wait := all.Take(scope); wait > 0 {
			own.Undo(key)
			return tooMany(wait)
		}
	}
	good, err := try()
	if err == nil && !good {
		return errWrong
	}
	if all != nil {
		all.Undo(scope)
	}
	if err != nil {
		own.Undo(key)
		return err
	}
	own.Forgive(key)
	return nil
}

func (s *Server) postSetup(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Code, Password string }](w, r, smallBody)
	if err != nil {
		return err
	}
	ctx := r.Context()
	// The code has 128 random bits. Nobody guesses it, so there is no limit that strangers could use up.
	stored, err := s.store.Setting(ctx, "setup_code")
	if err != nil {
		return err
	}
	hash, until, _ := strings.Cut(stored, " ")
	t, _ := strconv.ParseInt(until, 10, 64)
	if hash == "" || hash != store.Hash(in.Code) || time.Now().Unix() >= t {
		return &apiError{status: 403, Code: "bad_code", Message: "The code is not valid, or no longer."}
	}
	// A password that is refused leaves the code valid. After that it is taken in one step, so it works only once.
	hashed, err := hashPassword(ctx, in.Password)
	if err != nil {
		return err
	}
	if first, err := s.store.TakeSetting(ctx, "setup_code", stored); err != nil {
		return err
	} else if !first {
		return &apiError{status: 403, Code: "bad_code", Message: "The code is not valid, or no longer."}
	}
	if err := s.store.SetSetting(ctx, "password", hashed); err != nil {
		return err
	}
	if err := s.store.DeleteOtherSessions(ctx, ""); err != nil {
		return err
	}
	return s.startSession(w, r, store.Admin())
}

func (s *Server) checkAdminPassword(r *http.Request, password string) error {
	visitor, all := s.visitor(r), s.loginAll
	if device := s.device(r); device != "" {
		visitor, all = "device "+device, nil
	}
	return s.limited(s.loginIP, all, "login", visitor, func() (bool, error) {
		hash, err := s.store.Setting(r.Context(), "password")
		if err != nil || hash == "" || len(password) > 1000 {
			return false, err
		}
		return auth.CheckPassword(r.Context(), hash, password)
	})
}

func (s *Server) postLogin(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Name, Password string }](w, r, smallBody)
	if err != nil {
		return err
	}
	if name := foldName(in.Name); !slices.Contains(adminNames, name) {
		u, err := s.checkUserPassword(r, name, in.Password)
		if err != nil {
			return err
		}
		return s.startSession(w, r, u)
	}
	if err := s.checkAdminPassword(r, in.Password); err != nil {
		return err
	}
	return s.startSession(w, r, store.Admin())
}

func (s *Server) postLogout(w http.ResponseWriter, r *http.Request) error {
	if token := s.cookie(r, "parcelyard_session"); token != "" {
		if err := s.store.DeleteSession(r.Context(), token); err != nil {
			return err
		}
	}
	s.setCookie(w, r, "parcelyard_session", "", 0, http.SameSiteStrictMode)
	return done(w)
}

func (s *Server) getAccount(w http.ResponseWriter, r *http.Request) error {
	u := accountOf(r)
	passkeys, err := s.passkeys(r.Context(), u)
	if err != nil {
		return err
	}
	keys, err := s.store.APIKeys(r.Context(), u.ID)
	if err != nil {
		return err
	}
	var sessions int
	if u.IsAdmin() {
		sessions, err = s.store.CountSessions(r.Context())
	} else {
		sessions, err = s.store.CountUserSessions(r.Context(), u.ID)
	}
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"passkeys": passkeys, "keys": keys, "sessions": sessions, "name": u.Name, "role": u.Role, "password": u.IsAdmin() || u.PasswordHash != ""})
}

func (s *Server) putPassword(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Current, Password string }](w, r, jsonMax)
	if err != nil {
		return err
	}
	u := accountOf(r)
	if u.IsAdmin() {
		err = s.checkAdminPassword(r, in.Current)
	} else {
		_, err = s.checkUserPassword(r, u.Name, in.Current)
	}
	if err != nil {
		return err
	}
	hashed, err := hashPassword(r.Context(), in.Password)
	if err != nil {
		return err
	}
	if u.IsAdmin() {
		err = s.store.SetSetting(r.Context(), "password", hashed)
	} else {
		err = s.store.SetUserPassword(r.Context(), u.ID, hashed)
	}
	if err != nil {
		return err
	}
	return s.deleteSessions(w, r)
}

func (s *Server) deleteSessions(w http.ResponseWriter, r *http.Request) error {
	var err error
	if u, token := accountOf(r), s.cookie(r, "parcelyard_session"); u.IsAdmin() {
		err = s.store.DeleteOtherSessions(r.Context(), token)
	} else {
		err = s.store.DeleteOtherUserSessions(r.Context(), u.ID, token)
	}
	if err != nil {
		return err
	}
	return done(w)
}

func (s *Server) postKey(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Name, Scope string
		Shares      []string // where an upload key may publish
		NewShare    string   // creates an empty share for it
	}](w, r, jsonMax)
	if err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if in.Scope != "upload" && in.Scope != "full" {
		return bad("Unknown permission.")
	}
	if err := s.eachOwn(r, ownShare, in.Shares); err != nil {
		return err
	}
	if in.Scope == "full" {
		in.Shares = nil
	} else if len(in.Shares) == 0 && in.NewShare == "" {
		return bad("The key needs at least one share.")
	} else if in.NewShare != "" {
		share, err := cleanName(in.NewShare)
		if err != nil {
			return err
		}
		id, err := s.store.CreateShare(r.Context(), accountOf(r).ID, share)
		if err != nil {
			return err
		}
		in.Shares = append(in.Shares, id)
	}
	secret, key, err := s.store.CreateAPIKey(r.Context(), accountOf(r).ID, name, in.Scope, in.Shares...)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"secret": secret, "key": key})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteAPIKey(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return done(w)
}

// ─── Passkeys ───────────────────────────────────────────────────────

// openFlow hands the challenge to the browser in a signed cookie. Nothing about it is kept here.
func (s *Server) openFlow(w http.ResponseWriter, r *http.Request, kind string, data *webauthn.SessionData, options any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	s.setCookie(w, r, "parcelyard_passkey", s.seal("passkey "+kind, string(raw), flowLife), flowLife, http.SameSiteStrictMode)
	return ok(w, map[string]any{"options": options})
}

func (s *Server) closeFlow(w http.ResponseWriter, r *http.Request, kind string) *webauthn.SessionData {
	raw, good := s.unseal("passkey "+kind, s.cookie(r, "parcelyard_passkey"))
	data := new(webauthn.SessionData)
	if !good || json.Unmarshal([]byte(raw), data) != nil {
		return nil
	}
	s.setCookie(w, r, "parcelyard_passkey", "", 0, http.SameSiteStrictMode)
	return data
}

// holder is an account as passkeys see it.
type holder struct {
	user  *store.User
	id    []byte
	creds []webauthn.Credential
}

func (o *holder) WebAuthnID() []byte                         { return o.id }
func (o *holder) WebAuthnCredentials() []webauthn.Credential { return o.creds }
func (o *holder) WebAuthnName() string                       { return cmp.Or(o.user.Name, "parcelyard") }
func (o *holder) WebAuthnDisplayName() string                { return cmp.Or(o.user.Name, "Parcelyard") }

func (s *Server) holder(ctx context.Context, u *store.User) (*holder, error) {
	id := u.Handle
	if u.IsAdmin() {
		var err error
		if id, err = s.store.Setting(ctx, "user_handle"); err == nil && id == "" {
			id = store.NewID()
			err = s.store.SetSetting(ctx, "user_handle", id)
		}
		if err != nil {
			return nil, err
		}
	}
	keys, err := s.passkeys(ctx, u)
	if err != nil {
		return nil, err
	}
	o := &holder{user: u, id: []byte(id)}
	for _, k := range keys {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(k.Credential), &c); err != nil {
			return nil, err
		}
		o.creds = append(o.creds, c)
	}
	return o, nil
}

func passkeyFailed() error {
	return &apiError{status: 403, Code: "passkey", Message: "The passkey was not accepted."}
}

func (s *Server) beginPasskey(w http.ResponseWriter, r *http.Request) error {
	u := accountOf(r)
	return s.registerPasskey(w, r, u, "add"+u.ID)
}

func (s *Server) registerPasskey(w http.ResponseWriter, r *http.Request, u *store.User, flow string) error {
	o, err := s.holder(r.Context(), u)
	if err != nil {
		return err
	}
	wa, err := passkeysAt(r)
	if err != nil {
		return err
	}
	options, data, err := wa.BeginRegistration(o,
		webauthn.WithExclusions(webauthn.Credentials(o.creds).CredentialDescriptors()),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification: protocol.VerificationRequired,
		}))
	if err != nil {
		return err
	}
	return s.openFlow(w, r, flow, data, options.Response)
}

func (s *Server) finishPasskey(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Name       string
		Credential json.RawMessage
	}](w, r, passkeyMax)
	if err != nil {
		return err
	}
	u := accountOf(r)
	key, err := s.newPasskey(w, r, u, "add"+u.ID, in.Name, in.Credential)
	if err != nil {
		return err
	}
	if u.IsAdmin() {
		err = s.store.AddPasskey(r.Context(), key.ID, key.Name, key.Credential)
	} else {
		err = s.store.AddUserPasskey(r.Context(), u.ID, key.ID, key.Name, key.Credential)
	}
	if err != nil {
		return err
	}
	return done(w)
}

func (s *Server) beginPasskeyLogin(w http.ResponseWriter, r *http.Request) error {
	wa, err := passkeysAt(r)
	if err != nil {
		return err
	}
	options, data, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return err
	}
	return s.openFlow(w, r, "login", data, options.Response)
}

func (s *Server) finishPasskeyLogin(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Credential json.RawMessage
	}](w, r, passkeyMax)
	if err != nil {
		return err
	}
	data := s.closeFlow(w, r, "login")
	parsed, err := protocol.ParseCredentialRequestResponseBytes(in.Credential)
	if err != nil || data == nil {
		return passkeyFailed()
	}
	var o *holder
	wa, err := passkeysAt(r)
	if err != nil {
		return err
	}
	cred, err := wa.ValidateDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
		found, err := s.holderByHandle(r.Context(), string(handle))
		if err != nil {
			return nil, err
		}
		o = found
		return o, nil
	}, *data, parsed)
	if err != nil || cred.Authenticator.CloneWarning || !s.used.first(data.Challenge) {
		return passkeyFailed()
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	if o.user.IsAdmin() {
		err = s.store.TouchPasskey(r.Context(), id, string(raw))
	} else {
		err = s.store.TouchUserPasskey(r.Context(), o.user.ID, id, string(raw))
	}
	if err != nil {
		return passkeyFailed()
	}
	return s.startSession(w, r, o.user)
}

func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request) error {
	u := accountOf(r)
	hash, err := u.PasswordHash, error(nil)
	if u.IsAdmin() {
		if hash, err = s.store.Setting(r.Context(), "password"); err != nil {
			return err
		}
	}
	if keys, err := s.passkeys(r.Context(), u); err != nil {
		return err
	} else if hash == "" && len(keys) < 2 {
		return bad("This is the last way in.")
	}
	if u.IsAdmin() {
		err = s.store.DeletePasskey(r.Context(), r.PathValue("id"))
	} else {
		err = s.store.DeleteUserPasskey(r.Context(), u.ID, r.PathValue("id"))
	}
	if err != nil {
		return err
	}
	return done(w)
}

// passkeysAt makes passkeys for the address the visitor sees. They only work under the name they were made for.
func passkeysAt(r *http.Request) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(origin(r))
	if err != nil {
		return nil, passkeyFailed()
	}
	return webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: "Parcelyard", RPOrigins: []string{origin(r)}})
}
