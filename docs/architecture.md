# How Parcelyard works

| Folder | Content |
|---|---|
| `cmd/parcelyard`, `internal/` | server and command line in Go, one program, SQLite without cgo |
| `web/` | web interface in Angular, embedded into the program |
| `compose.yaml`, `Dockerfile`, `install.sh`, `deploy/` | running it |
| `docs/guide/` | the guide, in English and German |
| `website/` | parcelyard.dev, also built from the guide |

- **Doors** (`internal/server/door.go`): there is one listener for each way in, for the home network (8080), for a proxy (8081), for cloudflared (8082, only inside the container) and for Tailscale. Which one a request came through decides what it may do. Headers and addresses never do, because strangers can write them.
- **Two addresses**: shares and the administration. Browsers ask for a client certificate per address, so visitors of shares never see the question.
- **Approved devices** (`internal/server/devices.go`): the server holds a list of fingerprints. Cloudflare or the proxy checks that a device has the key, the server checks that its fingerprint is on the list. A key is kept only until the device has shown it for the first time.
- **Settings** (`internal/settings`) are in `settings.json` next to the database, readable only for this user. Changes take effect by starting the server anew from inside, which takes less than a second.
- **Cloudflare** (`internal/cloudflare`): everything made there is written down at once, so it can be removed even after a crash. The lock comes first, the address last. If a step fails, all of it is taken back.
- **The ways out** (`internal/ways`): cloudflared runs as a child of the server, Tailscale is built in.
- **Uploads** arrive in parts of 16 MB (Cloudflare allows 100 MB per request on the free plan). Every part has a checksum and is written right to its place. At the end the server reads the whole file once more and asks again for damaged parts.
- **Downloads** support ranges. What counts is the start. Carrying on in the same browser does not count again for twelve hours. With a download limit, the bytes are reserved before they are sent.
- **Where files are kept**: every file is on the server, on request also in R2. The choice is made per file, per share and in general. `internal/r2/place.go` decides and names the reason if something is not possible.
- **File names** are only in the database, on the disk there are random identifiers.
- **Previews** for JPEG, PNG, GIF and WebP are made on first sight, one at a time, with limits for pixels, memory and time. They carry nothing from the camera.
- **Player**: a single `<audio>` in `web/src/app/core/player.ts`, so sound goes on while browsing. Playing uses the preview and never counts as a download.
- **Waveforms** for WAV and MP3 are made without a decoder (`internal/server/waves.go`).
- **Uploaded content** never runs in our origin: downloads are always attachments, previews only for pictures, video, audio, PDF and text. HTML and SVG appear as plain text.
- **Whoever is not signed in** may only send small requests, has ten seconds for it and gets a place in one of seven rooms. If a room is full, the newcomer gets in, and whoever has not moved for longest leaves (`internal/server/guard.go`, `internal/auth/room.go`).
- **Shares** show files in versions, a whole folder, or accept files. Each has one or more links with their own password, expiry, limit, lock and counter.
- **A folder as a share**: every request checks from the bottom up whether the shared folder is still above (`store.FolderInside`). Whatever is moved away is out of reach at once.
- **Upload requests**: strangers see only the limits and their own files. Every upload has a secret mark that stays in the browser of the sender.
- **Share passwords** come in two kinds. Generated ones cannot be guessed, so they have no lock that strangers could turn against friends. Invented ones are protected by a shared brake; whoever was in before counts separately.
- **Accounts**: the owner is the admin, others come in through a one-time link. Whatever belongs to someone else answers like something that does not exist, also for the admin (`internal/server/area.go`).
- **Statistics** are sums per day, per link, per country and per kind of device, never in combination. Visitor addresses only stay in memory, for limits.
- **Deleting everything** is a wish in a small file next to the database (`internal/wipe`). The server notices it, stops, and the work happens while nothing else is running: R2 first, then the files, the database last. A crash in between does no harm, the next start goes on.
- **Sharing between accounts** (`internal/server/given.go`): a grant names a file or folder and an account, or everybody. Every request checks from the bottom up whether what was granted is still above. It never gives more than looking and downloading.
- **Updates** (`internal/update`): the program in the image starts first. If there is a newer, verified one in `/data/app`, it hands over to it. A new version is on trial until it has answered for a while. If it fails, the previous one takes over. The chain is: main key on a hardware token, key for releases with an end date, `update.json`, checksum of the program.
- **Languages**: the server and the command line speak English. The web interface has its texts in `web/src/app/core/texts.ts` and the German version of server messages in `server-messages.ts`.
