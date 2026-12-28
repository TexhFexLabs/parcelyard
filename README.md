# Parcelyard

Send files from your own server. You upload a file and send a link. Whoever has the link needs no account.

[Website](https://parcelyard.dev) · [Guide](https://parcelyard.dev/guide/) · [Anleitung auf Deutsch](https://parcelyard.dev/de/guide/) · [Changes](CHANGELOG.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/page-dark.webp">
  <img src="docs/images/page-light.webp" alt="A download page with a cover picture, a description, what is new, and a button to download for Mac">
</picture>

> **Beta.** It is tested and in daily use, but details can still change between versions. Keep a second copy of files that matter to you.

## Install

You need a machine with [Docker](https://docs.docker.com/engine/install/), x86-64 or ARM.

```bash
curl -fsSL https://raw.githubusercontent.com/TexhFexLabs/parcelyard/main/install.sh | sh
```

It fetches the finished image, starts it, and asks a few questions, in the browser or in the terminal. Would you like to read it first? It is [short](install.sh). You can also use [compose.yaml](compose.yaml) alone, or build everything yourself with `./install.sh --build`.

## What it does

- **Links with rules.** Password, expiry and download limit, for each link on its own. Each can be locked at once.
- **Pages worth sending.** Cover, description, versions. The page offers the file for the system of the visitor.
- **Whole folders.** Visitors browse pictures, videos and music, and take single files or everything as a ZIP.
- **Collecting files.** Others send you files through a page, without an account.
- **Nothing starts over.** Uploads and downloads carry on after an interruption. Every part has a checksum.
- **More people.** Accounts with a space of their own, and sharing between them without a public link.
- **Your disks.** Several of them, and Cloudflare R2 for large public files if you like, with a limit on the cost.
- **Updates.** Signed, with one click or by themselves. If a new version does not start, the old one carries on.
- **No traces.** Statistics without visitor addresses. One command removes everything again, also at Cloudflare.

It is one container and one SQLite database. It does not sync folders and does not edit documents. For that there is Nextcloud.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/folder-dark.webp">
  <img src="docs/images/folder-light.webp" alt="A shared folder with five pictures and a button to download everything as a ZIP">
</picture>

## How others get to it

An assistant sets up one of four ways. Nothing passes through us with any of them.

| Way | You need | From outside |
|---|---|---|
| Only at home | nothing | nothing can be reached |
| Cloudflare Tunnel | a domain at Cloudflare | everything is made for you, no open port |
| Tailscale | a free Tailscale account | an address that ends in `ts.net`, rather slow |
| Your own proxy | Caddy, nginx or Traefik with a domain | you get the finished configuration |

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/assistant-dark.webp">
  <img src="docs/images/assistant-light.webp" alt="The assistant asks how Parcelyard should be reachable and shows who gets where">
</picture>

With Cloudflare or your own proxy, the management opens from outside **only on devices you have approved**. Everybody else does not even see the page for signing in. What Parcelyard promises and what it does not is in [SECURITY.md](SECURITY.md).

## From a script

The same program uploads from anywhere. Get it for macOS, Windows or Linux from the [latest release](https://github.com/TexhFexLabs/parcelyard/releases/latest).

```bash
parcelyard login https://files-admin.example.org
parcelyard push Atlas-mac.zip Atlas-windows.zip --share Atlas --version 0.4.2 --notes @NEWS.md
parcelyard link Archive/plan.pdf
```

`push` and `link` print only the link. More in the [guide](docs/guide/en/command-line.md).

There are [examples](examples/) for GitHub Actions, a second disk and Caddy.

With an agent like Claude Code? [AGENTS.md](AGENTS.md) tells it how to set everything up for you.

## Taking part

[CONTRIBUTING.md](CONTRIBUTING.md) says how to start, [docs/architecture.md](docs/architecture.md) how it works inside. Questions belong in the [discussions](https://github.com/TexhFexLabs/parcelyard/discussions).

```bash
make run     # Go 1.27 and Node 24, starts http://localhost:8080
make test
```

## License

[AGPL 3.0](LICENSE). Whoever offers a changed version as a service has to publish the changes. The image also contains [cloudflared](https://github.com/cloudflare/cloudflared) by Cloudflare, Apache License 2.0. The licenses of all built-in packages are in the image under `/usr/share/doc/parcelyard/`.

Parcelyard is an independent project and has no connection to Cloudflare or Tailscale. Made by [TexhFexLabs](https://texhfexlabs.de).
