# Sicherung und Umzug

Eine Kopie auf derselben Platte hilft nicht, wenn die Platte ausfällt. Nimm eine andere, am besten an einem anderen Ort.

## Sichern

```bash
cd ~/parcelyard
./deploy/backup.sh                # nur die Datenbank, die letzten 14 bleiben
./deploy/backup.sh /mnt/backup    # auch alle Dateien
```

Das geht im laufenden Betrieb. Mit einer Zeile in `crontab -e` läuft es jede Nacht:

```
30 3 * * * cd ~/parcelyard && ./deploy/backup.sh /mnt/backup
```

Zur Sicherung gehört auch `settings.json` mit Geheimnissen wie dem Zugang zu R2. Halte sie privat.

## Zurückholen

1. Halt den Server an: `docker compose stop parcelyard`
2. Leg im Datenordner `parcelyard.db`, `parcelyard.db-wal` und `parcelyard.db-shm` beiseite.
3. Kopier die Sicherung als `parcelyard.db` dorthin, dazu `blobs/`, `covers/` und `settings.json`.
4. `sudo chown -R 65532:65532` auf den Ordner, dann wieder starten.

Den Datenordner eines Docker-Volumes zeigt `docker volume inspect parcelyard_data`.

## Vorhandene Dateien hineinholen

```bash
docker compose run --rm --no-deps -v /pfad/zu/dateien:/source:ro parcelyard import /source --folder Alt
```

Es kopiert, liest zurück und vergleicht jede Datei. Die Quelle wird nur gelesen.

## Alles herausholen

```bash
docker compose run --rm --no-deps -v /mnt/platte/export:/target parcelyard export /target --verify
```

Das schreibt einen normalen Ordnerbaum, der kein Parcelyard braucht. Das Ziel muss dem Nutzer 65532 gehören, und dort wird nie etwas gelöscht. Papierkorb, frühere Stände, Freigaben und Schlagworte sind nicht dabei.

Beides macht nach einer Unterbrechung weiter, wenn du es noch einmal startest.
