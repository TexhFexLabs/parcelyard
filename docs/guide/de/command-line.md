# Kommandozeile

Ein Programm für macOS, Windows und Linux. Es lädt hoch, holt herunter und gibt frei, zum Beispiel aus einem Skript. Du bekommst es auf der [Seite der Veröffentlichungen](https://github.com/TexhFexLabs/parcelyard/releases/latest). Es spricht Englisch.

Auf dem Mac wird ein Programm, das über den Browser kam, zuerst blockiert, weil es nicht von Apple unterschrieben ist. Ohne Browser geht es sofort:

```bash
curl -fsSL https://github.com/TexhFexLabs/parcelyard/releases/download/v0.1.0/parcelyard-0.1.0-macos-arm64.tar.gz | tar -xz
sudo mv parcelyard-0.1.0-macos-arm64/parcelyard /usr/local/bin/
```

Für einen Intel-Mac oder Linux nimm den Dateinamen von der Seite der Veröffentlichungen.

## Einmal anmelden

Leg in den Einstellungen einen API-Schlüssel an, dann:

```bash
parcelyard login https://files-admin.example.org
```

Es fragt nach dem Schlüssel, damit er nicht im Verlauf deiner Shell landet. Verlangt die Verwaltung freigegebene Geräte, führe vorher `parcelyard device <link>` aus, mit einem Link der Art **Kommandozeile** von der Seite **Geräte**.

## Etwas verschicken

```bash
parcelyard upload Projekt/ --folder Archiv        # ablegen
parcelyard link Archiv/Projekt/plan.pdf           # freigeben, gibt den Link aus
parcelyard download Archiv/Projekt --to /tmp      # wieder holen
```

Bricht etwas ab, führe denselben Befehl noch einmal aus. Er macht dort weiter.

## Eine Version veröffentlichen

```bash
parcelyard push Atlas-mac.zip Atlas-windows.zip \
  --share Atlas --version 0.4.2 --notes @NEWS.md
```

Ausgegeben wird nur der Link. Das System jeder Datei erkennt das Programm am Namen.

## In Skripten und CI

Setz zwei Variablen, statt dich anzumelden, und nimm einen Schlüssel **nur für Uploads**. Er sieht nichts außer seinen eigenen Freigaben.

```yaml
# GitHub Actions
- run: parcelyard push dist/*.zip --share Atlas --version ${{ github.ref_name }}
  env:
    PARCELYARD_URL: https://files-admin.example.org
    PARCELYARD_KEY: ${{ secrets.PARCELYARD_KEY }}
    PARCELYARD_CERT: client.pem        # nur wenn freigegebene Geräte verlangt sind
    PARCELYARD_CERT_KEY: client.key
```

Mit `--json` kommt das Ergebnis zum Weiterverarbeiten. `parcelyard <befehl> --help` erklärt jede Option.
