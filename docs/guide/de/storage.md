# Speicher

## Mehrere Platten

Binde die zweite Platte ein und benenne beide in `.env`:

```
PARCELYARD_MAIN_NAME=ssd
PARCELYARD_VOLUMES=hdd=/hdd
```

Dann kommt sie in eine `compose.override.yaml` neben der `compose.yaml`:

```yaml
services:
  parcelyard:
    volumes:
      - /mnt/hdd/parcelyard:/hdd
```

Der Ordner muss dem Nutzer 65532 gehören und die Rechte 700 haben. `docker compose up -d` übernimmt es. In der Oberfläche bestimmst du je Ordner, wo er liegt, und verschiebst Dateien im laufenden Betrieb. Ändere einen Namen später nicht, die Datenbank merkt ihn sich für jede Datei.

## Große Dateien über R2

Laden viele gleichzeitig eine große Datei, ist deine Leitung zu Hause die Grenze. Cloudflare R2 kann sie stattdessen ausliefern. Das ist aus, bis du es unter **Einstellungen, Speicher** einschaltest. **Es kann Geld kosten**, siehe [Preise von R2](https://developers.cloudflare.com/r2/pricing/).

1. Leg einen Bucket mit der Speicherklasse Standard und ohne öffentlichen Zugriff an. Benutze ihn für nichts anderes.
2. Leg ein API-Token **Object Read & Write** nur für diesen Bucket an.
3. Trag beides in den Einstellungen ein, dazu eine Grenze.

Parcelyard zählt vorher mit und hört an jeder Grenze auf. Das Original bleibt immer auf deinem Server. Links zu R2 gelten höchstens 15 Minuten.

## Zustand der Platten

Parcelyard kann Temperatur, Verschleiß und Fehler anzeigen. Es hat selbst keinen Zugriff auf die Geräte und soll auch keinen haben. Ein kleines Skript auf dem Server fragt einmal je Stunde nach und legt eine Datei ab, die der Container nur lesen darf:

```bash
sudo apt install smartmontools python3
sudo install -m 755 deploy/disks.sh /usr/local/sbin/parcelyard-disks
sudo install -m 644 deploy/parcelyard-disks.service deploy/parcelyard-disks.timer /etc/systemd/system/
echo 'DISKS="ssd=/dev/sda hdd=/dev/sdb"' | sudo tee /etc/default/parcelyard-disks
sudo systemctl daemon-reload
sudo systemctl enable --now parcelyard-disks.timer
sudo systemctl start parcelyard-disks.service
```

Links stehen die Namen aus `.env`. Binde dann in `compose.override.yaml` den Ordner `/var/lib/parcelyard-disks` als `/health:ro` ein und setz `PARCELYARD_HEALTH=/health/disks.json` in `.env`. Seriennummern stehen nicht in der Datei.
