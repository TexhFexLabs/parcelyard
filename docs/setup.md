# Setting up Parcelyard

- [First access](#first-access)
- [An address on the internet](#an-address-on-the-internet)
- [Devices](#devices)
- [Large files through R2](#large-files-through-r2)
- [Several disks](#several-disks)
- [Condition of the disks](#condition-of-the-disks)
- [Moving in and out](#moving-in-and-out)
- [Backup](#backup)
- [Updating and going back](#updating-and-going-back)
- [Starting over and uninstalling](#starting-over-and-uninstalling)
- [When something is wrong](#when-something-is-wrong)

## First access

`./install.sh` builds and starts Parcelyard and asks whether you want to go on in the browser or in the terminal. It can be run again at any time, for example after an update. If something fails, it says why in one sentence, and `install.log` has the details. By hand it is:

```bash
docker compose up -d --build
docker compose exec parcelyard parcelyard setup
```

The link works once and for one hour. It only appears in this window, not in the logs. Password forgotten: run the second command again. A new password signs out all devices. Passkeys and API keys stay and can be removed one by one in the settings.

Parcelyard listens on port 8080 for your own network. There it runs without https, so the password crosses your network unencrypted and browsers offer no passkeys. Never forward this port from your router or point a proxy to it. Parcelyard refuses strangers there as far as it can tell them apart, but with rootless Docker and Docker Desktop everybody looks like a neighbour. `PARCELYARD_BIND=127.0.0.1` in `.env` opens it only for the machine itself.

**A server on the internet?** Then `install.sh` opens the port only for the machine itself. By hand, set `PARCELYARD_BIND=127.0.0.1` in `.env` before the first start. Go in through ssh, leave that window open, and use the link with `localhost`:

```bash
ssh -L 8080:localhost:8080 you@server
```

## An address on the internet

The assistant opens after the first password and later under **Settings, Access from outside, Change**. In a terminal, `docker compose exec parcelyard parcelyard connect` asks the same questions. With options it asks nothing, see `parcelyard connect --help`.

### Cloudflare Tunnel

You need a domain at Cloudflare, the free plan is enough. No port has to be open. The assistant wants an API token once. It opens the form at Cloudflare with all permissions filled in, you only choose your domain and a short validity. It checks the token, shows what it is going to make, and makes it:

- a rule that only lets approved devices to the address of the administration, and one that tells the server which device it is
- ten client certificates for your devices
- a tunnel, and the DNS entries for both addresses, last of all

If something fails, everything is taken back. The token is not stored, let it expire. Everything that was made is listed in the settings, and **Remove at Cloudflare** removes exactly that.

**HTTP/3:** Safari on the Mac sends no certificate over HTTP/3. The assistant offers to turn it off, which concerns the whole domain. Pages then arrive over HTTP/2.

Cloudflare's [terms](https://www.cloudflare.com/service-specific-terms-application-services/) for Free, Pro and Business ask for a paid service such as R2 to deliver video and other large files. A few downloads among friends are one thing, large files with many downloads belong in [R2](#large-files-through-r2).

### Tailscale

You need a free Tailscale account, but no domain. Parcelyard becomes a device in your network and gets an address that ends in `ts.net`. Shares open for everybody through Tailscale Funnel, the administration only for devices in your network. The page shows what is still missing: signing in, approving the device, https and Funnel. Funnel limits the speed, in our test it was 10 to 25 Mbit/s.

### Your own proxy

Caddy, nginx or Traefik with a domain. You get the finished configuration with both addresses, the certificate of your own authority and a secret by which the proxy proves itself. It talks to port **8081**, which Docker only opens on the machine itself.

- Proxy in a container: put it into the network `parcelyard_default` and use `parcelyard:8081` as the target.
- Proxy on another machine: open the port with a line of your own in `compose.override.yaml`, only for that machine. The way there is not encrypted.
- Another proxy: it has to send `X-Parcelyard-Proxy` with the secret, `X-Real-IP` with the address of the visitor, and overwrite both if a visitor sends them.

## Devices

With Cloudflare or your own proxy only approved devices reach the administration from outside. Under **Devices** you add one and get a link, a QR code and a password. The page behind the link loads the certificate and explains the rest for iPhone, Android, Mac, Windows and Linux. In a terminal: `parcelyard devices add <name> --kind <kind>`.

- The link is valid for 24 hours. As soon as the device has been there once, the server forgets its key.
- A lost device is blocked with one click, at once.
- For the command line on another computer choose the kind **Command line** and run `parcelyard device <link>` there.
- All devices lost? At home you get in without a certificate. If you had turned that off: `docker compose exec parcelyard parcelyard open-home`, then `docker compose restart parcelyard`.

Shares have an address of their own, because browsers ask for a certificate per address. Visitors never see that question.

### Cloudflare Access

The assistant does not set it up yet. By hand: add a self-hosted application for the address of the administration, a policy **Allow** for your e-mail address and one with **Service Auth** for the command line. Put the team name and the audience tag into `.env` as `PARCELYARD_ACCESS_TEAM` and `PARCELYARD_ACCESS_AUD`. Parcelyard then checks the token of Access on every request to the administration that comes through the tunnel.

## Large files through R2

Off until you turn it on under **Settings, Storage**. **It may cost money,** see [R2 pricing](https://developers.cloudflare.com/r2/pricing/).

1. Create a bucket with the storage class Standard and without public access. Use it for nothing else.
2. Create an API token **Object Read & Write** for this bucket only.
3. Enter both in the settings.

Parcelyard counts storage and requests beforehand and stops at each limit. The original always stays on your server. Links to R2 are signed and valid for 15 minutes at most, for everybody who has them. That is why R2 and shares only for your own devices do not go together.

## Several disks

Mount a second disk and name both in `.env`:

```
PARCELYARD_MAIN_NAME=ssd
PARCELYARD_VOLUMES=hdd=/hdd
```

In a `compose.override.yaml`:

```yaml
services:
  parcelyard:
    volumes:
      - /mnt/hdd/parcelyard:/hdd
```

The folder has to belong to the user 65532 and have the mode 700. Do not change a name later, the database remembers it for each file.

## Condition of the disks

Only someone with rights on the devices knows temperature, wear and errors. Parcelyard has none and should have none. A small script on the host asks once an hour and leaves a file that the container can only read:

```bash
sudo apt install smartmontools python3
sudo install -m 755 deploy/disks.sh /usr/local/sbin/parcelyard-disks
sudo install -m 644 deploy/parcelyard-disks.service deploy/parcelyard-disks.timer /etc/systemd/system/
echo 'DISKS="ssd=/dev/sda hdd=/dev/sdb"' | sudo tee /etc/default/parcelyard-disks
sudo systemctl daemon-reload
sudo systemctl enable --now parcelyard-disks.timer
sudo systemctl start parcelyard-disks.service
```

The names on the left have to be those from `.env`. Then mount the folder `/var/lib/parcelyard-disks` as `/health:ro` in `compose.override.yaml` and set `PARCELYARD_HEALTH=/health/disks.json`. Serial numbers do not end up in the file.

## Moving in and out

Both commands work while the server is running and carry on after an interruption if you start them again.

```bash
docker compose run --rm --no-deps -v /path/to/files:/source:ro parcelyard import /source --folder Old
docker compose run --rm --no-deps -v /mnt/disk/export:/target parcelyard export /target --verify
```

`import` copies, reads back and compares every file. The source is only read, and has to be readable for the user 65532. `export` writes a real folder tree and never deletes anything at the target, which has to belong to the user 65532. Trash, earlier states, shares and tags are not part of it, that is what the backup is for.

## Backup

```bash
./deploy/backup.sh                # only the database, the last 14 are kept
./deploy/backup.sh /mnt/backup    # also all files, into another folder
```

A copy on the same disk does not protect against its failure. The second form also copies `settings.json`. It holds secrets such as the access to R2, so keep the target private.

**Getting it back:** stop the server, put `parcelyard.db`, `parcelyard.db-wal` and `parcelyard.db-shm` aside, copy the backup there as `parcelyard.db`, copy `blobs/`, `covers/` and `settings.json` back, `chown -R 65532:65532` the folder, start again.

## Updating and going back

If the database has to be changed, Parcelyard makes a copy first, `backups/before-migration-….db`. If that fails, it changes nothing and does not start.

Going back by one version keeps everything:

```bash
docker compose stop parcelyard
docker compose run --rm parcelyard downgrade    # releases the database for the previous version
```

Then start the previous image.

## Starting over and uninstalling

Both delete everything Parcelyard has stored, for good: files on all disks, trash, shares, accounts, keys, statistics, backups of the database, and all copies in R2. To keep the files, [export](#moving-in-and-out) them first.

| | In the web interface | On the server |
|---|---|---|
| Empty as on the first day | Settings, at the very end, **Reset and uninstall** | `docker compose exec parcelyard parcelyard reset` |
| Gone for good | the same place | `./deploy/uninstall.sh` |

The script empties Parcelyard first and then also removes container, network, volume, image and the timer for the disks. After uninstalling in the web interface, run it as well.

R2 comes first, including leftovers and unfinished uploads. Parcelyard then looks again whether anything of it is left. If R2 cannot be emptied, nothing is deleted on the server, and you can try again. Files of others in the bucket and on the disks stay.

What Parcelyard has made at Cloudflare goes along if you enter a token, in the web interface or in the script, which asks for it. Without questions, for scripts, it takes `CLOUDFLARE_API_TOKEN` and `--yes`. Without a token it stays there. In any case you remove by hand what you have made by hand: the empty bucket and its API token, and an application of Access. A device at Tailscale is signed out by itself.

## When something is wrong

| Sign | Cause and remedy |
|---|---|
| Error 502 or 530 | Parcelyard or the tunnel is down: `docker compose ps`, `docker compose logs --tail 50 parcelyard` |
| It restarts all the time, "permission denied" in the log | The data folder does not belong to the user 65532 |
| "This port is only for your own network" | You came from the internet, or through a proxy that points to 8080 instead of 8081 |
| "This request did not come the way it should" | The proxy does not send the secret. Take the template from the settings again |
| "This device is not approved" right after installing the certificate | Quit the browser completely and open it again. Safari on the Mac: turn off HTTP/3 for the domain |
| The browser never asks for a certificate | Firefox has a store of its own, import the `.p12` file there. On the iPhone use Safari |
| The new address does not answer | DNS needs a few minutes. If you looked too early, your router may remember for half an hour that it does not exist |
| The tunnel does not come up | Outgoing port 7844 is blocked. Parcelyard tries UDP first, then TCP |
| Locked out completely | `docker compose exec parcelyard parcelyard open-home`, restart, then from home |
