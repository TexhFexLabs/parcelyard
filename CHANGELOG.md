# Changes

Versions follow [SemVer](https://semver.org). Before 1.0, a middle number may bring changes you have to know about. They are listed here first.

## 0.1.1, 2026-12-29

- The install script no longer shows warnings of `tar` on Linux

## 0.1.0, 2026-12-29

The first public version, a beta.

- Send files and whole folders with a link: covers, versions, previews, ZIP
- Rules for each link: password, expiry, download limit
- Upload requests, so others can send you files
- Uploads and downloads that carry on after an interruption, with a checksum for every part
- Accounts with a space of their own, and sharing between them without a public link
- An assistant for Cloudflare Tunnel, Tailscale, a proxy of your own, or only at home
- Approved devices: from outside, nobody else gets to the administration
- Several disks, and Cloudflare R2 for large public files, with limits on the cost
- A command line for macOS, Windows and Linux
- Signed updates, with one click or by themselves
- Removes itself without a trace, also at Cloudflare
