# Parcelyard

A file server with share pages. Overview: `README.md`. Running it: `docs/guide/en/` (the website is built from it, `docs/guide/de/` is the same in German, always change both). Inside: `docs/architecture.md`.

## Setting it up for somebody

Everything can be done from a terminal. All commands run on the machine that is to be the server, in the folder of Parcelyard: `~/parcelyard`, or this repository.

**Ask first**, unless it has been said:
1. Which way: only at home, Cloudflare Tunnel, Tailscale, or a proxy that is already there?
2. For Cloudflare or a proxy: which two names? One for shares, one for the administration, for example `files.example.org` and `files-admin.example.org`. At Cloudflare both have to be right below the domain.
3. Who may open shares: everybody with the link (default), only with a password, only the owner's devices, or nobody?

**Then:**

```bash
curl -fsSL https://parcelyard.dev/install.sh | sh     # or ./install.sh in this repository, --build to build it here
```

Without a terminal, as you run it, it asks nothing, prints one line for each step and a one-time link at the end. Details are in `install.log`. Give the link to the person: **they choose the password, not you.** Do not wait for that, the next steps work before. The link is valid for one hour, `docker compose exec parcelyard parcelyard setup` prints a new one.

```bash
P="docker compose exec -T parcelyard parcelyard"
$P connect home
$P connect tailscale          # prints a link for the person, then waits
(umask 077; $P connect proxy --kind caddy --shares files.example.org --admin files-admin.example.org > parcelyard.caddy)
$P connect status
```

- **Cloudflare** needs an API token. Have the person run the command themselves and paste the token when asked, so it does not pass through the conversation. It says what it is going to make and asks before it starts:

  ```bash
  docker compose exec parcelyard parcelyard connect cloudflare --shares files.example.org --admin files-admin.example.org
  ```

  The command also prints a link that opens the form for the token with all permissions filled in. The person only chooses the domain and a short validity.
- **Proxy:** the output is the configuration and holds a secret. Put it into the configuration of the proxy, keep the file private, and reload the proxy. If the proxy runs in a container, it has to be in the same Docker network and needs `--target parcelyard:8081`.
- **Devices:** with Cloudflare or a proxy only approved devices reach the administration from outside. `$P devices add "iPhone" --kind iphone` prints a link and a password. Pass both to the person, the page behind the link explains the rest.

**Check at the end** with `$P connect status`. It is right when it says `seen from outside, shares: ok` and `seen from outside, administration: closed`. For Tailscale the second one is `closed` too. `unreachable` right after setting up usually is DNS that needs a few minutes. Report what it says, also if it is not what was hoped for.

**Do not:**
- put port 8080 behind a proxy, a tunnel or a port forwarding. It is for the home network and refuses everybody else
- weaken the protection to make something work: no `--guard nothing`, no other port open to the world, unless the person asks for it and knows what it means
- use `--yes` with Cloudflare before the person has seen what is going to be made
- write passwords, tokens, share links or links for devices into files, logs or commits
- run `reset` or `uninstall` without a clear request. Both delete all files for good

If something fails, look at `docker compose logs --tail 50 parcelyard` and `docs/guide/en/help.md`.

## Changing the code

- Questions in the terminal are in `internal/tui`, the assistant with them in `cmd/parcelyard/guide.go`. It asks the same as `web/src/app/pages/welcome.ts`, change both together. Everything has to work without a terminal as well, with options and without a question.
- `deploy/build.sh` counts progress from the output of the build. New steps in the `Dockerfile` have to fit `look` and `expect` there.
- `make test` checks everything. Changes to the proxy templates also need `PARCELYARD_TEST_PROXIES=1 go test ./internal/server -run RealProxies`, which starts real Caddy, nginx and Traefik in Docker.
- `internal/ui/dist` is built and not in git. After changes in `web/` run `make ui` first, otherwise Go embeds the old interface.
- **Doors:** where a request comes from is decided only by the listener it arrived at (`internal/server/door.go`), never by a header or an address. Whatever a proxy or Cloudflare vouches for is only believed at their door.
- **Approved devices** are a list of fingerprints. A valid certificate alone is never enough.
- Changing the database: append an entry to `migrations` in `internal/store/store.go`, never touch existing files. If possible only add tables, then `parcelyard downgrade` keeps working (`TestWayBack`).
- What the owner chooses is in `settings.json` (`internal/settings`), and environment variables win. A change starts the server anew from inside. Never send a secret from it to the browser.
- Everything made at Cloudflare goes into the journal the moment it exists (`internal/cloudflare`). Only what is written there is ever removed. The lock comes before the address.
- New administration routes only through `s.admin(...)` with the right level. Every identifier in the path says with `its(...)` whom it belongs to, identifiers in the body are checked by the route itself (`ownFile`, `ownFolder` …), and every route gets an entry in `area_test.go`. Everything for the administration is below `/admin` and `/api/admin`.
- Routes without signing in: `s.public(...)` with a room. For every new limit ask whether strangers could use it against real visitors (`crowd_test.go`). Read nothing before link and lock are checked, use `read` with `smallBody`, write nothing to the database per request.
- Upload keys see only their own: new routes with the level `uploadKey` have to ask `mine` or `mayPublish`.
- Texts of the interface are in `web/src/app/core/texts.ts`, always German and English. New messages of the server also go into `server-messages.ts`, a test checks that. Colours only through the variables in `web/src/styles.scss`.
- Never write visitor addresses, share links or keys into logs.
- Updates: `internal/update` accepts only what the built-in main key has vouched for. Never make it accept more, not even for a test, and never write down where the keys are.
- Every sign next to a word (`py-info`) has its text under `tips` in `texts.ts`. Add one where somebody could ask "what does that mean?", not everywhere.
- Nothing private in here: no real domains, server names or people. Examples use `example.org`.

## Releasing

Only the maintainer does that, with `deploy/publish.sh`, which explains itself. Never create a tag or a release, and never touch the keys, without being told to in so many words. A release reaches every server that updates itself.
