package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Nobody may see anything of another account: no content, no name, and not even that something is there. These tests know
// every route. One that is added without saying here how it behaves makes TestNoWayIntoForeignAreas fail.

// member makes an account through an invitation and returns its signed in browser.
func (r *rig) member(admin *visitor, name, role string, quota int64) (*visitor, *store.User) {
	r.t.Helper()
	var link struct{ URL string }
	admin.want(200, "POST", "/api/admin/users", map[string]any{"name": name, "role": role, "quota": quota}, &link)
	_, code, _ := strings.Cut(link.URL, "#")
	v := r.visitor()
	v.want(204, "POST", "/api/admin/invite/accept", map[string]any{"code": code, "password": passwordOf(name)}, nil)
	u, err := r.store.UserByName(context.Background(), name)
	if err != nil {
		r.t.Fatal(err)
	}
	return v, u
}

func passwordOf(name string) string { return "langes Passwort von " + name }

// world is one of everything that an account can have.
type world struct {
	who                                                                                     string
	folder, below, file, sha, share, slug, version, item, link, folderShare, request, slug2 string
	tag, trashed, earlier, upload, key, secret, uploadKey, passkey                          string
	names                                                                                   []string
}

// secrets is what must not turn up anywhere else.
func (w *world) secrets() []string {
	return append([]string{w.folder, w.below, w.file, w.sha, w.share, w.slug, w.version, w.item, w.link, w.folderShare, w.request, w.slug2,
		w.tag, w.trashed, w.earlier, w.upload, w.key, w.secret, w.passkey}, w.names...)
}

func (r *rig) world(v *visitor, who string) *world {
	r.t.Helper()
	w := &world{who: who}
	name := func(what string) string {
		n := what + " von " + who
		w.names = append(w.names, n)
		return n
	}
	var id struct{ ID, Slug, Secret string }
	make := func(path string, in map[string]any) string {
		r.t.Helper()
		id.ID, id.Slug = "", ""
		v.want(200, "POST", "/api/admin"+path, in, &id)
		return id.ID
	}
	w.folder = make("/folders", map[string]any{"name": name("Ordner")})
	w.below = make("/folders", map[string]any{"parent": w.folder, "name": name("Unterordner")})
	old, now := []byte("alter Inhalt von "+who), []byte("neuer Inhalt von "+who)
	w.sha = sum(now)
	w.earlier = v.put(w.folder, name("Datei")+".txt", old, false)
	w.file = v.put(w.folder, "Datei von "+who+".txt", now, true)
	w.trashed = v.put(w.folder, name("Müll")+".txt", []byte("Müll von "+who), false)
	v.want(204, "DELETE", "/api/admin/files/"+w.trashed, nil, nil)
	w.tag = make("/tags", map[string]any{"name": name("Schlagwort"), "color": "red"})
	v.want(204, "POST", "/api/admin/files/tags", map[string]any{"files": []string{w.file}, "add": []string{w.tag}}, nil)
	sh := v.share(name("Freigabe"), nil, w.file)
	w.share, w.slug, w.version, w.item = sh.ID, sh.Slug, sh.Versions[0].ID, sh.Versions[0].Items[0].ID
	v.request("PUT", "/api/admin/shares/"+w.share+"/cover", strings.NewReader("\x89PNG\r\n\x1a\n"), nil).Body.Close()
	var full struct{ Links []struct{ ID string } }
	v.want(200, "POST", "/api/admin/shares/"+w.share+"/links", map[string]any{"name": name("Link")}, &full)
	w.link = full.Links[1].ID
	w.folderShare = make("/shares", map[string]any{"name": name("Ordnerfreigabe"), "kind": "folder", "folder": w.folder})
	w.slug2 = id.Slug
	w.request = make("/shares", map[string]any{"name": name("Anfrage"), "kind": "request", "folder": w.below})
	w.upload = make("/uploads", map[string]any{"folder": w.folder, "name": name("Halbes"), "size": 5})
	var key struct {
		Secret string
		Key    struct{ ID string }
	}
	v.want(200, "POST", "/api/admin/keys", map[string]any{"name": name("Schlüssel"), "scope": "full"}, &key)
	w.key, w.secret = key.Key.ID, key.Secret
	v.want(200, "POST", "/api/admin/keys", map[string]any{"name": name("Upload-Schlüssel"), "scope": "upload", "shares": []string{w.share}}, &key)
	w.uploadKey = key.Secret
	return w
}

// nowhere is a world of ids that do not exist.
func nowhere() *world {
	n := store.NewID
	return &world{who: "niemand", folder: n(), below: n(), file: n(), sha: sum([]byte(n())), share: n(), slug: n(), version: n(), item: n(), link: n(), folderShare: n(), request: n(),
		slug2: n(), tag: n(), trashed: n(), earlier: n(), upload: n(), key: n(), passkey: n()}
}

func (v *visitor) put(folder, name string, data []byte, replace bool) string {
	v.rig.t.Helper()
	in := map[string]any{"name": name, "size": len(data), "replace": replace}
	if folder != "" {
		in["folder"] = folder
	}
	var u store.Upload
	v.want(200, "POST", "/api/admin/uploads", in, &u)
	v.sendAll(&u, data)
	return u.ID
}

func (v *visitor) sendAll(u *store.Upload, data []byte) {
	v.rig.t.Helper()
	for i := range int(u.PartCount()) {
		if code := v.putPart(u.ID, i, part(data, i), ""); code != 200 {
			v.rig.t.Fatalf("Teil %d: %d", i, code)
		}
	}
	v.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{}, nil)
	if got := v.waitUpload(u.ID); got.State != "done" {
		v.rig.t.Fatalf("Upload: %s", got.State)
	}
}

// seen is what everything of the account looks like to itself.
func (r *rig) seen(v *visitor, w *world) string {
	r.t.Helper()
	var out strings.Builder
	for _, path := range []string{"/browse", "/browse?folder=" + w.folder, "/browse?folder=" + w.below, "/files/" + w.file, "/files/" + w.file + "/history", "/files/" + w.file + "/shares",
		"/trash", "/tags", "/uploads", "/shares/" + w.share, "/shares/" + w.folderShare, "/shares/" + w.request, "/shares", "/folders", "/stats", "/account"} {
		res, raw := v.get("/api/admin"+path, nil)
		if res.StatusCode != 200 {
			r.t.Fatalf("%s sieht %s nicht mehr: %d %s", w.who, path, res.StatusCode, raw)
		}
		out.Write(raw)
	}
	return out.String()
}

// probe says how a route is asked for something of somebody else.
type probe struct {
	want  int                 // answer to a member who names foreign things
	path  func(*world) string // instead of the ids below
	body  func(*world) any    // JSON
	names bool                // the answer repeats names that were sent
}

type obj = map[string]any

func at(path string, what func(*world) string) func(*world) string {
	return func(w *world) string { return strings.Replace(path, "{}", what(w), 1) }
}

var (
	aFile    = func(w *world) string { return w.file }
	aFolder  = func(w *world) string { return w.folder }
	aShare   = func(w *world) string { return w.share }
	aTag     = func(w *world) string { return w.tag }
	aTrash   = func(w *world) string { return w.trashed }
	anUpload = func(w *world) string { return w.upload }
	aKey     = func(w *world) string { return w.key }
	aSlug    = func(w *world) string { return w.slug }
)

func just(path string) func(*world) string { return func(*world) string { return path } }
func says(v any) func(*world) any          { return func(*world) any { return v } }

// probes has every management route. 403 stands for those that are only for the admin.
var probes = map[string]probe{
	"GET /status":                        {want: 200},
	"POST /setup":                        {want: 403, body: says(obj{"code": "falsch", "password": testPassword})},
	"POST /login":                        {want: 403, body: says(obj{"name": "gibtesnicht", "password": "falsch"})},
	"POST /login/passkey/begin":          {want: 200},
	"POST /login/passkey/finish":         {want: 403, body: says(obj{"credential": obj{}})},
	"POST /logout":                       {want: 204},
	"POST /invite":                       {want: 403, body: says(obj{"code": "falsch"})},
	"POST /invite/accept":                {want: 403, body: says(obj{"code": "falsch", "password": testPassword})},
	"POST /invite/passkey/begin":         {want: 403, body: says(obj{"code": "falsch"})},
	"POST /invite/passkey/finish":        {want: 403, body: says(obj{"code": "falsch", "name": "x", "credential": obj{}})},
	"GET /account":                       {want: 200},
	"PUT /password":                      {want: 403, body: says(obj{"current": "falsch", "password": "ein anderes langes Passwort"})},
	"DELETE /sessions":                   {want: 204},
	"POST /passkeys/begin":               {want: 200},
	"POST /passkeys/finish":              {want: 403, body: says(obj{"name": "x", "credential": obj{}})},
	"DELETE /passkeys/{id}":              {want: 404, path: func(w *world) string { return "/passkeys/" + cmp.Or(w.passkey, "keiner") }},
	"POST /keys":                         {want: 404, body: func(w *world) any { return obj{"name": "x", "scope": "upload", "shares": []string{w.share}} }},
	"DELETE /keys/{id}":                  {want: 404, path: at("/keys/{}", aKey)},
	"GET /system":                        {want: 200},
	"GET /wipe":                          {want: 403},
	"POST /wipe":                         {want: 403, body: says(obj{"mode": "uninstall", "confirm": "localhost", "password": "x"})},
	"GET /people":                        {want: 200},
	"GET /files/{id}/given":              {want: 404, path: at("/files/{}/given", aFile)},
	"PUT /files/{id}/given":              {want: 404, path: at("/files/{}/given", aFile), body: says(obj{"to": []string{"all"}})},
	"GET /folders/{id}/given":            {want: 404, path: at("/folders/{}/given", aFolder)},
	"PUT /folders/{id}/given":            {want: 404, path: at("/folders/{}/given", aFolder), body: says(obj{"to": []string{"all"}})},
	"GET /given":                         {want: 200},
	"GET /given/folders/{id}":            {want: 404, path: at("/given/folders/{}", aFolder)},
	"GET /given/files/{id}/download":     {want: 404, path: at("/given/files/{}/download", aFile)},
	"GET /given/files/{id}/preview":      {want: 404, path: at("/given/files/{}/preview", aFile)},
	"GET /given/files/{id}/thumb":        {want: 404, path: at("/given/files/{}/thumb", aFile)},
	"GET /given/files/{id}/wave":         {want: 404, path: at("/given/files/{}/wave", aFile)},
	"GET /update":                        {want: 403},
	"PUT /update":                        {want: 403, body: says(obj{"mode": "off"})},
	"POST /update/check":                 {want: 403},
	"POST /update/install":               {want: 403},
	"GET /connection":                    {want: 403},
	"PUT /connection":                    {want: 403, body: says(obj{"way": "home"})},
	"GET /connection/template/{kind}":    {want: 403, path: just("/connection/template/caddy")},
	"POST /connection/outside":           {want: 403},
	"PUT /limits":                        {want: 403, body: says(obj{"reserveGB": 1, "uploadDays": 1})},
	"PUT /r2":                            {want: 403, body: says(obj{"bucket": "b"})},
	"DELETE /r2":                         {want: 403},
	"GET /cloudflare":                    {want: 403},
	"POST /cloudflare/zones":             {want: 403, body: says(obj{"token": "x"})},
	"POST /cloudflare/look":              {want: 403, body: says(obj{"token": "x"})},
	"POST /cloudflare/apply":             {want: 403, body: says(obj{"token": "x"})},
	"POST /cloudflare/certificates":      {want: 403, body: says(obj{"token": "x"})},
	"POST /cloudflare/remove":            {want: 403, body: says(obj{"token": "x"})},
	"GET /devices":                       {want: 403},
	"POST /devices":                      {want: 403, body: says(obj{"name": "x", "kind": "mac", "password": "x"})},
	"GET /devices/{id}/link":             {want: 403, path: just("/devices/x/link")},
	"POST /devices/{id}/block":           {want: 403, path: just("/devices/x/block")},
	"DELETE /devices/{id}":               {want: 403, path: just("/devices/x")},
	"GET /users":                         {want: 403},
	"POST /users":                        {want: 403, body: says(obj{"name": "neu", "role": "member", "quota": 1})},
	"PATCH /users/{id}":                  {want: 403, path: just("/users/x"), body: says(obj{"quota": 1})},
	"DELETE /users/{id}":                 {want: 403, path: just("/users/x?files=keep")},
	"POST /users/{id}/invite":            {want: 403, path: just("/users/x/invite")},
	"DELETE /users/{id}/invite":          {want: 403, path: just("/users/x/invite")},
	"GET /browse":                        {want: 404, path: at("/browse?folder={}", aFolder)},
	"GET /files":                         {want: 200, path: func(w *world) string { return "/files?sha256=" + w.sha }},
	"GET /files/{id}":                    {want: 404, path: at("/files/{}", aFile)},
	"GET /files/{id}/download":           {want: 404, path: at("/files/{}/download", aFile)},
	"GET /files/{id}/preview":            {want: 404, path: at("/files/{}/preview", aFile)},
	"GET /files/{id}/thumb":              {want: 404, path: at("/files/{}/thumb", aFile)},
	"GET /files/{id}/wave":               {want: 404, path: at("/files/{}/wave", aFile)},
	"PATCH /files/{id}":                  {want: 404, path: at("/files/{}", aFile), body: says(obj{"name": "gestohlen", "move": true})},
	"PUT /files/{id}/storage":            {want: 403, path: at("/files/{}/storage", aFile), body: says(obj{"storage": "server"})},
	"PUT /storage":                       {want: 403, body: says(obj{"storage": "server"})},
	"PUT /volume":                        {want: 403, body: says(obj{"volume": "server"})},
	"PUT /files/{id}/volume":             {want: 403, path: at("/files/{}/volume", aFile), body: says(obj{"volume": "server"})},
	"PUT /folders/{id}/volume":           {want: 403, path: at("/folders/{}/volume?all=1", aFolder), body: says(obj{"volume": "server"})},
	"GET /files/{id}/history":            {want: 404, path: at("/files/{}/history", aFile)},
	"POST /files/{id}/history/{earlier}": {want: 404, path: func(w *world) string { return "/files/" + w.file + "/history/" + w.earlier }},
	"GET /trash":                         {want: 200},
	"DELETE /trash":                      {want: 204},
	"POST /trash/{id}/restore":           {want: 404, path: at("/trash/{}/restore", aTrash)},
	"DELETE /trash/{id}":                 {want: 404, path: at("/trash/{}", aTrash)},
	"DELETE /files/{id}":                 {want: 404, path: at("/files/{}", aFile)},
	"GET /files/{id}/shares":             {want: 404, path: at("/files/{}/shares", aFile)},
	"POST /deletion":                     {want: 404, body: func(w *world) any { return obj{"files": []string{w.file}, "folders": []string{w.folder}} }},
	"POST /files/tags":                   {want: 404, body: func(w *world) any { return obj{"files": []string{w.file}, "add": []string{w.tag}} }},
	"GET /search":                        {want: 200, path: func(w *world) string { return "/search?q=" + w.who + "&tag=" + w.tag }},
	"GET /tags":                          {want: 200},
	"POST /tags":                         {want: 200, body: func(w *world) any { return obj{"name": "Schlagwort von " + w.who} }, names: true},
	"PUT /tags/{id}":                     {want: 404, path: at("/tags/{}", aTag), body: says(obj{"name": "gestohlen"})},
	"DELETE /tags/{id}":                  {want: 404, path: at("/tags/{}", aTag)},
	"GET /folders":                       {want: 200, path: at("/folders?parent={}", aFolder)},
	"POST /folders":                      {want: 404, body: func(w *world) any { return obj{"parent": w.folder, "name": "eingeschlichen"} }},
	"POST /folders/ensure":               {want: 404, body: func(w *world) any { return obj{"parent": w.folder, "path": []string{"eingeschlichen"}} }},
	"PATCH /folders/{id}":                {want: 404, path: at("/folders/{}", aFolder), body: says(obj{"name": "gestohlen", "move": true})},
	"DELETE /folders/{id}":               {want: 404, path: at("/folders/{}", aFolder)},
	"GET /uploads":                       {want: 200},
	"POST /uploads": {want: 404, body: func(w *world) any {
		return obj{"folder": w.folder, "name": "Datei von " + w.who + ".txt", "size": 1, "replace": true}
	}},
	"GET /uploads/{id}":                       {want: 404, path: at("/uploads/{}", anUpload)},
	"PUT /uploads/{id}/parts/{part}":          {want: 404, path: at("/uploads/{}/parts/0", anUpload), body: says("fünf")},
	"POST /uploads/{id}/complete":             {want: 404, path: at("/uploads/{}/complete", anUpload)},
	"DELETE /uploads/{id}":                    {want: 404, path: at("/uploads/{}", anUpload)},
	"GET /shares":                             {want: 200},
	"POST /shares":                            {want: 404, body: func(w *world) any { return obj{"name": "Beute", "kind": "folder", "folder": w.folder} }},
	"GET /shares/{id}":                        {want: 404, path: at("/shares/{}", aShare)},
	"PATCH /shares/{id}":                      {want: 404, path: at("/shares/{}", aShare), body: says(obj{"locked": true})},
	"DELETE /shares/{id}":                     {want: 404, path: at("/shares/{}", aShare)},
	"POST /shares/{id}/new-link":              {want: 404, path: at("/shares/{}/new-link", aShare)},
	"POST /shares/quick":                      {want: 404, body: func(w *world) any { return obj{"files": []string{w.file}} }},
	"POST /shares/{id}/links":                 {want: 404, path: at("/shares/{}/links", aShare)},
	"PATCH /shares/{id}/links/{link}":         {want: 404, path: func(w *world) string { return "/shares/" + w.share + "/links/" + w.link }, body: says(obj{"locked": true})},
	"DELETE /shares/{id}/links/{link}":        {want: 404, path: func(w *world) string { return "/shares/" + w.share + "/links/" + w.link }},
	"POST /shares/{id}/links/{link}/new-link": {want: 404, path: func(w *world) string { return "/shares/" + w.share + "/links/" + w.link + "/new-link" }},
	"GET /shares/{id}/cover":                  {want: 404, path: at("/shares/{}/cover", aShare)},
	"PUT /shares/{id}/cover":                  {want: 404, path: at("/shares/{}/cover", aShare), body: says("kein Bild")},
	"DELETE /shares/{id}/cover":               {want: 404, path: at("/shares/{}/cover", aShare)},
	"POST /shares/{id}/versions":              {want: 404, path: at("/shares/{}/versions", aShare), body: func(w *world) any { return obj{"label": "2", "files": []obj{{"fileId": w.file}}} }},
	"PATCH /shares/{id}/versions/{version}":   {want: 404, path: func(w *world) string { return "/shares/" + w.share + "/versions/" + w.version }, body: says(obj{"label": "gestohlen"})},
	"DELETE /shares/{id}/versions/{version}":  {want: 404, path: func(w *world) string { return "/shares/" + w.share + "/versions/" + w.version }},
	"PATCH /shares/{id}/items/{item}":         {want: 404, path: func(w *world) string { return "/shares/" + w.share + "/items/" + w.item }, body: says(obj{"platform": "mac"})},
	"DELETE /shares/{id}/items/{item}":        {want: 404, path: func(w *world) string { return "/shares/" + w.share + "/items/" + w.item }},
	"POST /publish":                           {want: 404, body: func(w *world) any { return obj{"share": "Freigabe von " + w.who, "files": []obj{{"fileId": w.file}}} }},
	"GET /stats":                              {want: 200, path: at("/stats?share={}", aShare)},
	"GET /storage":                            {want: 403},
	"GET /transfers":                          {want: 403},
	"DELETE /transfers/{kind}/{id}":           {want: 403, path: at("/transfers/upload/{}", anUpload)},
	"PUT /home-line":                          {want: 403, body: says(obj{"upload": 1})},
	"POST /speed/volumes/{name}":              {want: 403, path: just("/speed/volumes/server")},
	"POST /speed/r2":                          {want: 403},
	"POST /speed/line":                        {want: 403},
	"GET /speed/line/{run}/down":              {want: 403, path: just("/speed/line/x/down")},
	"POST /speed/line/{run}/up":               {want: 403, path: just("/speed/line/x/up"), body: says("x")},
	"POST /speed/line/{run}/end":              {want: 403, path: just("/speed/line/x/end"), body: says(obj{"up": 1, "down": 1})},
}

// publicProbes has every other route. mixed asks through the link of one account for something of another.
var publicProbes = map[string]func(link, foreign *world) (method, path string, want int){
	"GET /api/share/{slug}": func(l, f *world) (string, string, int) { return "GET", "/api/share/" + l.slug, 200 },
	"POST /api/share/{slug}/unlock": func(l, f *world) (string, string, int) {
		return "POST", "/api/share/" + l.slug + "/unlock", 204
	},
	"GET /api/share/{slug}/cover": func(l, f *world) (string, string, int) { return "GET", "/api/share/" + l.slug + "/cover", 200 },
	"GET /api/share/{slug}/files/{item}/preview": func(l, f *world) (string, string, int) {
		return "GET", "/api/share/" + l.slug + "/files/" + f.item + "/preview", 404
	},
	"GET /d/{slug}/{item}/{name}": func(l, f *world) (string, string, int) { return "GET", "/d/" + l.slug2 + "/" + f.file + "/x", 404 },
	"GET /api/share/{slug}/card":  func(l, f *world) (string, string, int) { return "GET", "/api/share/" + l.slug + "/card", 200 },
	"GET /d/{slug}/zip/{folder}/{name}": func(l, f *world) (string, string, int) {
		return "GET", "/d/" + l.slug2 + "/zip/" + f.folder + "/x.zip", 404
	},
	"GET /api/share/{slug}/folders/{folder}": func(l, f *world) (string, string, int) {
		return "GET", "/api/share/" + l.slug2 + "/folders/" + f.folder, 404
	},
	"POST /api/share/{slug}/uploads": func(l, f *world) (string, string, int) { return "POST", "/api/share/" + l.slug2 + "/uploads", 404 },
	"GET /api/share/{slug}/uploads/{id}": func(l, f *world) (string, string, int) {
		return "GET", "/api/share/" + l.slug2 + "/uploads/" + f.upload, 404
	},
	"PUT /api/share/{slug}/uploads/{id}/parts/{part}": func(l, f *world) (string, string, int) {
		return "PUT", "/api/share/" + l.slug2 + "/uploads/" + f.upload + "/parts/0", 404
	},
	"POST /api/share/{slug}/uploads/{id}/complete": func(l, f *world) (string, string, int) {
		return "POST", "/api/share/" + l.slug2 + "/uploads/" + f.upload + "/complete", 404
	},
	"DELETE /api/share/{slug}/uploads/{id}": func(l, f *world) (string, string, int) {
		return "DELETE", "/api/share/" + l.slug2 + "/uploads/" + f.upload, 404
	},
	"GET /api/share/{slug}/files/{item}/thumb": func(l, f *world) (string, string, int) {
		return "GET", "/api/share/" + l.slug + "/files/" + f.item + "/thumb", 404
	},
	"GET /api/share/{slug}/files/{item}/wave": func(l, f *world) (string, string, int) {
		return "GET", "/api/share/" + l.slug + "/files/" + f.item + "/wave", 404
	},
	"GET /d/{slug}/all/{version}/{name}": func(l, f *world) (string, string, int) {
		return "GET", "/d/" + l.slug + "/all/" + f.version + "/x.zip", 404
	},
	"GET /cloudflare-token":                   func(l, f *world) (string, string, int) { return "GET", "/cloudflare-token", 404 },
	"GET /api/hello/{nonce}":                  func(l, f *world) (string, string, int) { return "GET", "/api/hello/x", 404 },
	"GET /api/device/{token}":                 func(l, f *world) (string, string, int) { return "GET", "/api/device/x", 404 },
	"POST /api/device/{token}":                func(l, f *world) (string, string, int) { return "POST", "/api/device/x", 404 },
	"GET /api/device/{token}/{ticket}/{form}": func(l, f *world) (string, string, int) { return "GET", "/api/device/x/y/p12", 404 },
	"GET /api/status":                         func(l, f *world) (string, string, int) { return "GET", "/api/status", 200 },
	"GET /api/progress/{number}":              func(l, f *world) (string, string, int) { return "GET", "/api/progress/" + f.file, 404 },
	"GET /api/":                               func(l, f *world) (string, string, int) { return "GET", "/api/users", 404 },
	"GET /":                                   func(l, f *world) (string, string, int) { return "GET", "/x.txt", 404 },
}

// ask sends the probe and returns the answer without what is different every time.
func (v *visitor) ask(pattern string, p probe, w *world) (int, string) {
	v.rig.t.Helper()
	method, path, _ := strings.Cut(pattern, " ")
	if p.path != nil {
		path = p.path(w)
	}
	if strings.Contains(path, "{") {
		v.rig.t.Fatalf("%s: die Probe nennt den Weg nicht", pattern)
	}
	var body io.Reader
	header := map[string]string{"Content-Type": "application/json"}
	switch b := any(nil); {
	case p.body != nil:
		if b = p.body(w); b == nil {
			break
		}
		if text, plain := b.(string); plain {
			body, header["Content-Type"] = strings.NewReader(text), "application/octet-stream"
		} else {
			raw, _ := json.Marshal(b)
			body = bytes.NewReader(raw)
		}
	case method == "POST" || method == "PUT" || method == "PATCH":
		body = strings.NewReader("{}")
	}
	res := v.request(method, "/api/admin"+path, body, header)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func (r *rig) noSecrets(what, answer string, secrets []string) {
	r.t.Helper()
	for _, s := range secrets {
		if s != "" && strings.Contains(answer, s) {
			r.t.Errorf("%s verrät %q: %.300s", what, s, answer)
		}
	}
}

func TestNoWayIntoForeignAreas(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	admin := r.admin()
	const room = 1 << 30
	anna, annaIs := r.member(admin, "anna", "member", room)
	ben, benIs := r.member(admin, "ben", "member", room)
	leser, leserIs := r.member(admin, "leser", "member", room)
	carl, carlIs := r.member(admin, "carl", "member", room)
	worlds := map[string]*world{"admin": r.world(admin, "boss"), "anna": r.world(anna, "anna")}
	b64 := base64.RawURLEncoding.EncodeToString
	worlds["admin"].passkey, worlds["anna"].passkey = b64(newSoftKey(t, r).id), b64(softKeyOf(t, r, annaIs).id)
	bens := r.world(ben, "ben")
	lesers, carls := r.world(leser, "leser"), r.world(carl, "carl")
	admin.want(204, "PATCH", "/api/admin/users/"+leserIs.ID, obj{"role": "reader"}, nil)
	admin.want(204, "PATCH", "/api/admin/users/"+carlIs.ID, obj{"locked": true}, nil)

	// The tables have to know every route.
	known := map[string]bool{}
	for _, w := range r.srv.ways {
		if known[w.pattern] = true; probes[w.pattern].want == 0 {
			t.Errorf("Der Weg %q steht nicht in der Tabelle probes. Wer darf ihn, und was sieht ein fremdes Konto?", w.pattern)
		}
	}
	for p := range probes {
		if !known[p] {
			t.Errorf("Den Weg %q gibt es nicht mehr", p)
		}
	}
	for _, p := range r.srv.others {
		if known[p] = true; publicProbes[p] == nil {
			t.Errorf("Der Weg %q steht nicht in der Tabelle publicProbes", p)
		}
	}
	for p := range publicProbes {
		if !known[p] {
			t.Errorf("Den Weg %q gibt es nicht mehr", p)
		}
	}
	if t.Failed() {
		return
	}

	before := map[string]string{"admin": r.seen(admin, worlds["admin"]), "anna": r.seen(anna, worlds["anna"])}
	unchanged := func(after string) {
		t.Helper()
		for who, v := range map[string]*visitor{"admin": admin, "anna": anna} {
			if now := r.seen(v, worlds[who]); now != before[who] {
				t.Fatalf("Nach %s ist bei %s etwas anders:\n%s\n%s", after, who, before[who], now)
			}
		}
	}
	withKey := func(secret string) *visitor {
		v := r.visitor()
		v.key = secret
		return v
	}
	allForeign := func(but string) (out []string) {
		for who, w := range worlds {
			if who != but {
				out = append(out, w.secrets()...)
			}
		}
		return
	}

	// Members, those who only look, and their keys.
	for _, x := range []struct {
		who     string
		v       *visitor
		account *store.User
		right   right
		key     string // "", full, upload
		own     *world
	}{
		{"ben", ben, benIs, mayChange, "", bens}, {"Schlüssel von ben", withKey(bens.secret), benIs, mayChange, "full", bens},
		{"Upload-Schlüssel von ben", withKey(bens.uploadKey), benIs, mayChange, "upload", bens},
		{"leser", leser, leserIs, mayLookOnly, "", lesers}, {"Schlüssel von leser", withKey(lesers.secret), leserIs, mayLookOnly, "full", lesers},
	} {
		for _, w := range r.srv.ways {
			if w.level == open {
				continue
			}
			p := probes[w.pattern]
			want := p.want
			switch {
			case x.key != "" && w.level == signedIn:
				want = 401
			case x.key == "upload" && w.level == fullKey, w.right < x.right:
				want = 403
			case x.key == "upload" && w.pattern == "POST /publish":
				want = 403
			}
			fake := nowhere()
			fake.who = "wer"
			_, asFake := x.v.ask(w.pattern, p, fake)
			for whose, foreign := range worlds {
				code, answer := x.v.ask(w.pattern, p, foreign)
				what := fmt.Sprintf("%s fragt %s nach Dingen von %s", x.who, w.pattern, whose)
				if code != want {
					t.Errorf("%s: %d statt %d: %.200s", what, code, want, answer)
				}
				// Something foreign answers like something that does not exist.
				if want >= 400 && answer != strings.ReplaceAll(asFake, fake.who, foreign.who) {
					t.Errorf("%s: Fremdes antwortet anders als Unbekanntes:\n%s\n%s", what, answer, asFake)
				}
				if w.pattern == "POST /tags" && code == 200 {
					var made store.Tag
					json.Unmarshal([]byte(answer), &made)
					x.v.want(204, "DELETE", "/api/admin/tags/"+made.ID, nil, nil)
				}
				secrets := allForeign("")
				if p.names || w.pattern == "POST /publish" {
					secrets = slices.DeleteFunc(secrets, func(s string) bool { return strings.Contains(s, " von ") })
				}
				r.noSecrets(what, answer, secrets)
				// Nor does the account learn that its top level is a folder.
				r.noSecrets(what, answer, []string{x.account.Home, "Account ", `\u001f`})
			}
		}
		unchanged("den Anfragen von " + x.who)
	}

	// A locked account: neither the browser nor a key gets anywhere, whatever it asks for.
	for who, v := range map[string]*visitor{"carl": carl, "Schlüssel von carl": withKey(carls.secret), "Upload-Schlüssel von carl": withKey(carls.uploadKey)} {
		for _, w := range r.srv.ways {
			if w.level == open {
				continue
			}
			for _, target := range []*world{carls, worlds["anna"], worlds["admin"]} {
				code, answer := v.ask(w.pattern, probes[w.pattern], target)
				if code != 401 {
					t.Errorf("Gesperrt, %s fragt %s: %d %.200s", who, w.pattern, code, answer)
				}
				r.noSecrets(who+" "+w.pattern, answer, append(allForeign(""), carls.secrets()...))
			}
		}
	}
	unchanged("den Anfragen von carl")

	// The admin does not see the things of members either, neither by a list nor by an id.
	for _, w := range r.srv.ways {
		if w.level == open || strings.HasPrefix(w.pattern, "POST /speed") || strings.HasPrefix(w.pattern, "GET /speed") {
			continue
		}
		p, want := probes[w.pattern], 404
		switch {
		case w.pattern == "DELETE /sessions" || w.pattern == "DELETE /trash" || w.pattern == "PUT /password" || w.pattern == "POST /passkeys/finish" || w.pattern == "DELETE /passkeys/{id}" ||
			strings.HasPrefix(w.pattern, "PUT /home") || w.pattern == "PUT /storage" || w.pattern == "PUT /volume" || w.pattern == "POST /users" || w.pattern == "POST /tags" ||
			strings.HasPrefix(w.pattern, "DELETE /transfers") || strings.HasSuffix(w.pattern, " /wipe") || hasAny(w.pattern, " /connection", " /update", " /limits", " /r2", " /cloudflare", " /devices"):
			continue // about himself, or tested elsewhere
		case p.want == 200 || w.pattern == "GET /users" || w.pattern == "GET /storage" || w.pattern == "GET /transfers":
			want = 200
		}
		code, answer := admin.ask(w.pattern, p, worlds["anna"])
		if code != want {
			t.Errorf("Der Admin fragt %s nach Dingen von anna: %d statt %d: %.200s", w.pattern, code, want, answer)
		}
		r.noSecrets("Der Admin fragt "+w.pattern, answer, worlds["anna"].secrets())
		r.noSecrets("Der Admin fragt "+w.pattern, answer, []string{annaIs.Home})
	}
	unchanged("den Anfragen des Admins")

	// Strangers: before signing in, and through links.
	for _, w := range r.srv.ways {
		p := probes[w.pattern]
		want := 401
		if w.level == open {
			want = p.want
		}
		code, answer := r.from(7).ask(w.pattern, p, worlds["anna"])
		if code != want {
			t.Errorf("Ohne Anmeldung %s: %d statt %d: %.200s", w.pattern, code, want, answer)
		}
		r.noSecrets("Ohne Anmeldung "+w.pattern, answer, append(allForeign(""), "anna"))
	}
	for pattern, ask := range publicProbes {
		for _, x := range [][2]*world{{worlds["anna"], worlds["admin"]}, {worlds["admin"], worlds["anna"]}} {
			method, path, want := ask(x[0], x[1])
			var body io.Reader
			if method != "GET" && method != "DELETE" {
				body = strings.NewReader("{}")
			}
			res := r.from(8).request(method, path, body, map[string]string{"Content-Type": "application/json"})
			raw, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != want {
				t.Errorf("%s über den Link von %s: %d statt %d: %.200s", pattern, x[0].who, res.StatusCode, want, raw)
			}
			r.noSecrets(pattern, string(raw), x[1].secrets())
		}
	}
}

// TestEveryIdNeedsAnOwner: a route that does not say what its ids stand for does not even let the server start.
func TestEveryIdNeedsAnOwner(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Ein Weg ohne Besitzprüfung wurde angenommen")
		}
	}()
	newWay("GET /files/{id}/neu", fullKey, []wayRule{members})
}

// TestNothingCrossesTheBorder names own things in the address and foreign ones in the body, and the other way round.
func TestNothingCrossesTheBorder(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, _ := r.member(admin, "anna", "member", 1<<30)
	ben, benIs := r.member(admin, "ben", "member", 1<<30)
	boss, a, b := r.world(admin, "boss"), r.world(anna, "anna"), r.world(ben, "ben")
	for _, x := range []struct {
		v       *visitor
		own     *world
		foreign []*world
		homes   []string
	}{{ben, b, []*world{a, boss}, []string{benIs.Home}}, {admin, boss, []*world{a, b}, []string{benIs.Home}}} {
		before := r.seen(x.v, x.own)
		for _, f := range x.foreign {
			targets := append([]string{f.folder, f.below}, x.homes...)
			for _, to := range targets {
				for path, in := range map[string]any{
					"PATCH /files/" + x.own.file:         obj{"folder": to, "move": true},
					"PATCH /folders/" + x.own.below:      obj{"folder": to, "move": true},
					"PATCH /shares/" + x.own.folderShare: obj{"folder": to},
					"PATCH /shares/" + x.own.request:     obj{"folder": to},
					"POST /shares":                       obj{"name": "neu", "kind": "request", "folder": to},
					"POST /uploads":                      obj{"folder": to, "name": "x", "size": 1},
					"POST /folders":                      obj{"parent": to, "name": "x"},
					"POST /folders/ensure":               obj{"parent": to, "path": []string{"x"}},
					"GET /search?folder=" + to:           nil,
					"GET /browse?folder=" + to:           nil,
				} {
					method, p, _ := strings.Cut(path, " ")
					x.v.want(404, method, "/api/admin"+p, in, nil)
				}
			}
			for path, in := range map[string]any{
				"POST /files/tags":                                         obj{"files": []string{x.own.file}, "add": []string{f.tag}},
				"POST /files/tags ":                                        obj{"files": []string{x.own.file, f.file}, "remove": []string{x.own.tag}},
				"POST /shares/" + x.own.share + "/versions":                obj{"label": "2", "files": []obj{{"fileId": x.own.file}, {"fileId": f.file}}},
				"POST /deletion":                                           obj{"files": []string{x.own.file, f.file}},
				"POST /deletion ":                                          obj{"folders": []string{x.own.folder, f.folder}},
				"POST /shares/quick":                                       obj{"files": []string{x.own.file, f.file}},
				"POST /files/" + x.own.file + "/history/" + f.earlier:      obj{},
				"PATCH /shares/" + x.own.share + "/links/" + f.link:        obj{"locked": true},
				"DELETE /shares/" + x.own.share + "/links/" + f.link:       nil,
				"PATCH /shares/" + x.own.share + "/versions/" + f.version:  obj{"label": "x"},
				"DELETE /shares/" + x.own.share + "/versions/" + f.version: nil,
				"PATCH /shares/" + x.own.share + "/items/" + f.item:        obj{"platform": "mac"},
				"DELETE /shares/" + x.own.share + "/items/" + f.item:       nil,
				"POST /keys": obj{"name": "x", "scope": "upload", "shares": []string{x.own.share, f.share}},
			} {
				method, p, _ := strings.Cut(strings.TrimSpace(path), " ")
				x.v.want(404, method, "/api/admin"+p, in, nil)
			}
		}
		if now := r.seen(x.v, x.own); now != before {
			t.Fatalf("Bei %s ist etwas anders:\n%s\n%s", x.own.who, before, now)
		}
	}
	// The top folder itself cannot be named by anyone, not even by its account.
	for _, v := range []*visitor{ben, admin} {
		v.want(404, "PATCH", "/api/admin/folders/"+benIs.Home, obj{"name": "x"}, nil)
		v.want(404, "DELETE", "/api/admin/folders/"+benIs.Home, nil, nil)
	}
	// The same names in several areas do not get in each other's way, and nobody hears that they were taken.
	for _, v := range []*visitor{admin, anna, ben} {
		v.want(200, "POST", "/api/admin/folders", obj{"name": "Gleich"}, nil)
		v.want(200, "POST", "/api/admin/tags", obj{"name": "Gleich"}, nil)
		v.want(200, "POST", "/api/admin/shares", obj{"name": "Gleich", "version": obj{"files": []obj{{"fileId": v.put("", "Gleich.txt", []byte("gleich"), true)}}}}, nil)
		v.want(409, "POST", "/api/admin/tags", obj{"name": "gleich"}, nil)
	}
	var list store.Folder
	ben.want(200, "POST", "/api/admin/folders", obj{"name": "Konto anna"}, &list)
	admin.want(200, "POST", "/api/admin/folders", obj{"name": "Konto anna"}, nil)
}

// TestTrashStaysInItsArea: things come back to where they were, in the area they came from.
func TestTrashStaysInItsArea(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, _ := r.member(admin, "anna", "member", 1<<30)
	var f store.Folder
	anna.want(200, "POST", "/api/admin/folders", obj{"name": "Urlaub"}, &f)
	top, in := anna.put("", "oben.txt", []byte("oben"), false), anna.put(f.ID, "drin.txt", []byte("drin"), false)
	anna.want(204, "DELETE", "/api/admin/files/"+top, nil, nil)
	anna.want(204, "DELETE", "/api/admin/folders/"+f.ID, nil, nil)
	var bin struct{ Files []store.Trashed }
	if anna.want(200, "GET", "/api/admin/trash", nil, &bin); len(bin.Files) != 2 {
		t.Fatalf("%+v", bin)
	}
	for _, x := range bin.Files {
		if want := map[string]int{top: 0, in: 1}[x.ID]; len(x.Path) != want {
			t.Errorf("Der Pfad verrät den Ordner des Kontos: %+v", x)
		}
		anna.want(204, "POST", "/api/admin/trash/"+x.ID+"/restore", nil, nil)
	}
	var l struct {
		Folders []store.Folder
		Files   []store.File
	}
	if anna.want(200, "GET", "/api/admin/browse", nil, &l); len(l.Folders) != 1 || l.Folders[0].Name != "Urlaub" || len(l.Files) != 1 {
		t.Fatalf("%+v", l)
	}
	if admin.want(200, "GET", "/api/admin/browse", nil, &l); len(l.Folders)+len(l.Files) != 0 {
		t.Fatalf("Beim Admin gelandet: %+v", l)
	}
	// Emptying one's own trash leaves the others alone.
	anna.want(204, "DELETE", "/api/admin/files/"+top, nil, nil)
	admin.want(204, "DELETE", "/api/admin/trash", nil, nil)
	anna.want(204, "POST", "/api/admin/trash/"+top+"/restore", nil, nil)
}

func hasAny(s string, parts ...string) bool {
	return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(s, p) })
}
