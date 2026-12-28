# Security

**Please do not open a public issue for a security problem.** Report it [privately on GitHub](https://github.com/TexhFexLabs/parcelyard/security/advisories/new) or write to contact@texhfexlabs.de. You get an answer within a week, usually sooner. After the fix there is a public advisory, with your name if you like.

Only the newest version is looked after. Servers ask for updates once an hour, so a fix arrives quickly.

## What Parcelyard promises

- Nobody sees a file without its link, and nobody guesses a link: it has 128 random bits.
- From outside, the administration opens only on devices you have approved. A password alone is not enough. (Except if you have chosen otherwise in the assistant.)
- An account sees only its own files and what others share with it.
- Visitor addresses, share links and keys are not in the logs.
- An update from the web interface is only installed if it is signed. The key for that is not on GitHub, and the key above it is on a hardware token.

If one of these does not hold, that is a security problem.

## What it does not promise

- **Files are not encrypted on the disk.** Whoever manages the server can read them, also those of other accounts.
- **With Cloudflare Tunnel, Cloudflare could read along,** because https ends there. With Tailscale Funnel and your own proxy that is not so.
- **In the home network there is no https.** Whoever can listen in there sees what you type.
- **The first installation and `docker compose pull` come from GitHub** and are as trustworthy as the account of this project there. The signature protects the updates after that.
- It does not look for viruses in what others send you.

## Checking a download

`SHA256SUMS` is next to the programs of each release. The image carries a proof of where it was built:

```bash
gh attestation verify oci://ghcr.io/texhfexlabs/parcelyard:latest --repo TexhFexLabs/parcelyard
```
