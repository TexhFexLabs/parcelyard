# Storage

## Several disks

Mount the second disk and name both in `.env`:

```
PARCELYARD_MAIN_NAME=ssd
PARCELYARD_VOLUMES=hdd=/hdd
```

Then add it in a `compose.override.yaml` next to `compose.yaml`:

```yaml
services:
  parcelyard:
    volumes:
      - /mnt/hdd/parcelyard:/hdd
```

The folder has to belong to the user 65532 and have the mode 700. `docker compose up -d` applies it. In the web interface you decide for each folder where it lives, and move files while everything keeps running. Do not change a name later, the database remembers it for each file.

## Large files through R2

If many people download a large file at once, your line at home is the limit. Cloudflare R2 can deliver it instead. This is off until you turn it on under **Settings, Storage**. **It can cost money**, see [R2 pricing](https://developers.cloudflare.com/r2/pricing/).

1. Create a bucket with the storage class Standard and without public access. Use it for nothing else.
2. Create an API token **Object Read & Write** for this bucket only.
3. Enter both in the settings, and a limit.

Parcelyard counts beforehand and stops at each limit. The original always stays on your server. Links to R2 are valid for 15 minutes at most.

## Condition of the disks

Parcelyard can show temperature, wear and errors. It has no access to the devices itself and should have none. A small script on the server asks once an hour and leaves a file that the container can only read:

```bash
sudo apt install smartmontools python3
sudo install -m 755 deploy/disks.sh /usr/local/sbin/parcelyard-disks
sudo install -m 644 deploy/parcelyard-disks.service deploy/parcelyard-disks.timer /etc/systemd/system/
echo 'DISKS="ssd=/dev/sda hdd=/dev/sdb"' | sudo tee /etc/default/parcelyard-disks
sudo systemctl daemon-reload
sudo systemctl enable --now parcelyard-disks.timer
sudo systemctl start parcelyard-disks.service
```

The names on the left have to be those from `.env`. Then mount the folder `/var/lib/parcelyard-disks` as `/health:ro` in `compose.override.yaml` and set `PARCELYARD_HEALTH=/health/disks.json` in `.env`. Serial numbers do not end up in the file.
