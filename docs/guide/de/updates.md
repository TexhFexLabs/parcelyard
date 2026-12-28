# Updates

Dein Server fragt einmal je Stunde bei GitHub nach, ob es eine neuere Version gibt. Dabei schickt er nichts über dich mit. Gibt es eine, erscheint oben eine Zeile. Mit einem Klick ist sie da, meist in weniger als einer Minute.

Unter **Einstellungen, Version und Updates** wählst du:

- **Bescheid geben:** Du bestimmst, wann. Das ist die Vorgabe.
- **Von selbst aktualisieren:** in einem ruhigen Moment, wenn gerade nichts übertragen wird.
- **Nicht prüfen:** Dein Server fragt nirgends nach. Dann erfährst du auch nichts von Sicherheitslücken.

## Warum das sicher ist

- Jede Version ist unterschrieben. Der Schlüssel dafür liegt nicht bei GitHub, und der Schlüssel darüber steckt in einem Sicherheits-Token. Dein Server kennt ihn und spielt von sich aus nichts anderes ein.
- Eine ältere Version kommt nie über eine neuere.
- Startet die neue Version nicht, läuft die bisherige von allein weiter, mit ihrer Datenbank.
- Bevor sich die Datenbank ändert, entsteht eine Kopie in `backups/`.

## Ein neues Image

Manche Updates brauchen auch ein neues Image, zum Beispiel wenn sich das Programm für den Tunnel ändert. Die Seite sagt dir das dann. Du kannst es jederzeit tun, es bringt auch die neueste Version mit:

```bash
cd ~/parcelyard
docker compose pull && docker compose up -d
```

## Eine Version zurück

```bash
docker compose stop parcelyard
docker compose run --rm parcelyard downgrade
docker compose up -d
```

Danach läuft wieder die Version davor, mit allen Dateien, und holt sich die verlassene nicht von selbst zurück. Das hilft auch, wenn du nach einem Update nicht mehr hineinkommst.

Kam die neuere Version mit dem Image, sagt der Befehl das. Trag dann vor der letzten Zeile in `.env` die gewünschte ein, zum Beispiel `PARCELYARD_IMAGE=ghcr.io/texhfexlabs/parcelyard:0.1.0`, dazu `PARCELYARD_UPDATES=off`.
