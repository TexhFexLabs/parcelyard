# Backup and moving

A copy on the same disk does not help when the disk fails. Take another one, better in another place.

## Backup

```bash
cd ~/parcelyard
./deploy/backup.sh                # only the database, the last 14 are kept
./deploy/backup.sh /mnt/backup    # also all files
```

It works while the server is running. With a line in `crontab -e` it happens every night:

```
30 3 * * * cd ~/parcelyard && ./deploy/backup.sh /mnt/backup
```

The backup also holds `settings.json` with secrets such as the access to R2. Keep it private.

## Getting it back

1. Stop the server: `docker compose stop parcelyard`
2. In the data folder, put `parcelyard.db`, `parcelyard.db-wal` and `parcelyard.db-shm` aside.
3. Copy the backup there as `parcelyard.db`, and `blobs/`, `covers/` and `settings.json` as well.
4. `sudo chown -R 65532:65532` on the folder, and start again.

The data folder of a Docker volume is shown by `docker volume inspect parcelyard_data`.

## Bring in existing files

```bash
docker compose run --rm --no-deps -v /path/to/files:/source:ro parcelyard import /source --folder Old
```

It copies, reads back and compares every file. The source is only read.

## Take everything out

```bash
docker compose run --rm --no-deps -v /mnt/disk/export:/target parcelyard export /target --verify
```

This writes a normal folder tree that needs no Parcelyard. The target has to belong to the user 65532, and nothing there is ever deleted. Trash, earlier states, shares and tags are not part of it.

Both carry on after an interruption if you start them again.
