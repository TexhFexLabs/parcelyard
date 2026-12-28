# Installieren

Du brauchst einen Rechner, der immer läuft, mit [Docker](https://docs.docker.com/engine/install/). Ein kleiner genügt, x86-64 oder ARM mit 64 Bit.

```bash
curl -fsSL https://parcelyard.dev/install.sh | sh
```

Das Skript legt ein paar Dateien nach `~/parcelyard`, holt das fertige Image und startet es. Danach fragt es, ob du im Browser weitermachen willst oder gleich dort im Terminal. Beide fragen dasselbe: ein Passwort, wofür du es benutzen willst und wie es erreichbar sein soll.

Klappt etwas nicht, steht der Grund in einem Satz da. Die Einzelheiten sind in `install.log`. Du kannst es jederzeit noch einmal starten, Vorhandenes wird nicht überschrieben.

## Der erste Zugang

Der Link für den Browser gilt einmal und eine Stunde lang. Ist er abgelaufen oder hast du dein Passwort vergessen, hol einen neuen:

```bash
cd ~/parcelyard
docker compose exec parcelyard parcelyard setup
```

Ein neues Passwort meldet alle Browser ab. Passkeys und API-Schlüssel bleiben, du kannst sie in den Einstellungen einzeln entfernen.

## Ein Server im Internet

Hat der Rechner eine öffentliche Adresse, öffnet das Skript den Port nur für ihn selbst. Hinein kommst du so: Führe das auf deinem eigenen Rechner aus, lass es offen und nimm den Link mit `localhost`:

```bash
ssh -L 8080:localhost:8080 du@server
```

## Port 8080

Port 8080 ist für dein eigenes Netz. Dort gibt es kein https, dein Passwort geht also unverschlüsselt durch dein Netz, und Browser bieten keine Passkeys an. **Leite diesen Port nie im Router weiter und stell keinen Proxy davor.** Parcelyard weist Fremde dort ab, soweit es sie erkennt. Mit Docker ohne Root-Rechte und mit Docker Desktop sieht jeder wie ein Nachbar aus.

Ist der Port schon belegt, nimmt das Skript den nächsten freien und schreibt ihn in `.env`.

## Von Hand

Ohne das Skript genügen zwei Befehle:

```bash
curl -fsSLO https://parcelyard.dev/compose.yaml && docker compose up -d
docker compose exec parcelyard parcelyard setup
```

Was du ändern kannst, steht in [`.env.example`](https://github.com/TexhFexLabs/parcelyard/blob/main/.env.example). Kopier die Datei nach `.env`. Alles darin ist freiwillig.

## Selbst bauen

```bash
git clone https://github.com/TexhFexLabs/parcelyard && cd parcelyard
./install.sh --build
```

Auf einem kleinen Rechner dauert das beim ersten Mal bis zu zehn Minuten. Ein selbst gebautes Image sucht nicht nach Updates. Neuer wird es mit `git pull` und noch einmal dem Skript.
