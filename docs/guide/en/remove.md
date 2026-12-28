# Start over or uninstall

Both delete everything Parcelyard has stored, for good: files on all disks, trash, shares, accounts, keys, statistics, backups of the database, and all copies in R2. To keep the files, [take them out](backup.md#take-everything-out) first.

| | In the browser | On the server |
|---|---|---|
| Empty as on the first day | Settings, at the very end, **Reset and uninstall** | `docker compose exec parcelyard parcelyard reset` |
| Gone for good | the same place, then the script | `./deploy/uninstall.sh` |

The script empties Parcelyard first. Then it removes container, network, volume and image, and the timer for the disks.

## What is at Cloudflare

If you enter a token, everything Parcelyard has made at Cloudflare goes along: tunnel, DNS entries, rules and certificates. Your other entries stay. Without a token it stays there.

R2 comes first, including leftovers. If it cannot be emptied, nothing is deleted on the server, and you can try again. Files of others in the bucket stay.

You remove by hand what you have made by hand: the empty bucket, its API token, and an application of Access.
