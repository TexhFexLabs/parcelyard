# Parcelyard

Send files from your own server. Upload a file, send a link. Whoever has the link needs no account.

> **Beta.** It works and is tested, but nothing has been released yet, and details can still change between versions. Keep a second copy of files that matter to you.

- Resumable uploads and downloads, every part checked with SHA-256
- Download pages with cover, description and versions, whole folders with previews and ZIP
- Password, expiry and download limit for each link
- Upload requests, so others can send files to you
- An assistant that makes it reachable: Cloudflare Tunnel, Tailscale, your own proxy, or only at home
- Only devices you have approved get to the administration from outside
- Several disks, and large public files through Cloudflare R2 if you like
- Further accounts with a space of their own
- Leaves cleanly: one command deletes everything, also at Cloudflare and in R2
- One container, one SQLite database. Statistics without visitor addresses

## Install

You need a machine with [Docker](https://docs.docker.com/engine/install/), x86-64 or ARM. In the folder of this repository:

```bash
./install.sh
```

It shows how far it is and how long it still takes, up to ten minutes on a small machine the first time. Then you choose where to go on: **in the browser**, with a one-time link, or **here in the terminal**. Both ask the same: a password, what you want to use it for, and how it should be reachable. What Docker says in the meantime is in `install.log`.

Over ssh, use `ssh -t`, so there is a terminal to ask in.

| Way | You need | From outside |
|---|---|---|
| Only at home | nothing | nothing can be reached |
| Cloudflare Tunnel | a domain at Cloudflare, an API token once | everything is made for you, no open port |
| Tailscale | a free Tailscale account | an address that ends in `ts.net`, rather slow |
| Your own proxy | Caddy, nginx or Traefik with a domain | you get the finished configuration |

To change the way later, use the settings in the browser, or `docker compose exec parcelyard parcelyard connect`. With an agent like Claude Code? [AGENTS.md](AGENTS.md) tells it how to set everything up for you.

Had enough? `./deploy/uninstall.sh` deletes everything again.

Everything else, from devices to backups, is in [docs/setup.md](docs/setup.md).

## Command line

The same program uploads and fetches from anywhere. Create an API key in the settings, then:

```bash
parcelyard device https://files.example.org/device/…     # only if the administration wants approved devices
parcelyard login https://files-admin.example.org
parcelyard push Atlas-mac.zip Atlas-win64.zip --share Atlas --version 0.4.2 --notes @NEWS.md
parcelyard upload Project/ --folder Archive
parcelyard download Archive/Project --to /tmp
parcelyard link Archive/Project/plan.pdf
```

`push` and `link` print only the link. If something breaks off, run the same command again: it carries on from there. In scripts, set `PARCELYARD_URL` and `PARCELYARD_KEY` instead of logging in.

Until there is a release, build it yourself: `go build -o parcelyard ./cmd/parcelyard`, after `make ui` once.

## Development

Go 1.27 and Node 24:

```bash
make run     # builds everything and starts http://localhost:8080
make test    # checks everything
```

How it works inside is in [docs/architecture.md](docs/architecture.md), rules for changes are in [AGENTS.md](AGENTS.md).

## License

[AGPL 3.0](LICENSE). Whoever offers a changed version as a service has to publish the changes. The image also contains [cloudflared](https://github.com/cloudflare/cloudflared) by Cloudflare, Apache License 2.0. The licenses of all built-in packages are in the image under `/usr/share/doc/parcelyard/`.

Parcelyard is an independent project and has no connection to Cloudflare or Tailscale.
