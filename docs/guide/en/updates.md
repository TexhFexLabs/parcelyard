# Updates

Your server asks GitHub once an hour whether there is a newer version. It sends nothing about you. If there is one, a line appears at the top of the page. One click brings it in, usually in less than a minute.

Under **Settings, Version and updates** you choose:

- **Tell me:** you decide when. This is the default.
- **Update by itself:** in a quiet moment, when nothing is being transferred.
- **Do not check:** your server asks nobody. You will then not hear about security problems either.

## Why this is safe

- Every version is signed. The key for that is not on GitHub, and the key above it is on a hardware token. Your server knows it and installs nothing else by itself.
- An older version is never installed over a newer one.
- If the new version does not start, the previous one carries on by itself, with its database.
- Before the database changes, a copy is made in `backups/`.

## A new image

A few updates also need a new image, for example if the program for the tunnel changes. The page then tells you. You can do it at any time, it also brings in the newest version:

```bash
cd ~/parcelyard
docker compose pull && docker compose up -d
```

## Go back by one version

```bash
docker compose stop parcelyard
docker compose run --rm parcelyard downgrade
docker compose up -d
```

The version before runs again then, with all your files, and does not take the one you have left by itself. This also helps if you cannot get in after an update.

If the newer version came with the image, the command says so. Then name the version you want in `.env` before the last line, for example `PARCELYARD_IMAGE=ghcr.io/texhfexlabs/parcelyard:0.1.0`, together with `PARCELYARD_UPDATES=off`.
