# Geräte freigeben

Mit Cloudflare oder eigenem Proxy kommen von außen nur Geräte an die Verwaltung, die du freigegeben hast. Alle anderen sehen nicht einmal die Seite zum Anmelden.

## Ein Gerät hinzufügen

1. Öffne **Geräte** und wähle **Gerät hinzufügen**.
2. Öffne den Link auf dem neuen Gerät oder scanne den QR-Code. Das Passwort steht daneben.
3. Die Seite lädt das Zertifikat und erklärt den Rest für iPhone, Android, Mac, Windows und Linux.

Der Link gilt 24 Stunden. Sobald das Gerät einmal da war, vergisst der Server dessen Schlüssel.

Im Terminal: `docker compose exec parcelyard parcelyard devices add iPhone --kind iphone`

## Ein Gerät ist weg

Sperr es in der Liste. Es kommt ab diesem Moment nicht mehr hinein, alle anderen bleiben.

## Alle Geräte sind weg

Zu Hause kommst du ohne Zertifikat hinein und fügst ein neues Gerät hinzu. Hattest du den Zugang zu Hause abgeschaltet:

```bash
docker compose exec parcelyard parcelyard open-home
docker compose restart parcelyard
```

## Gut zu wissen

- **iPhone:** Nimm Safari.
- **Firefox** hat einen eigenen Speicher. Importiere die `.p12`-Datei in seinen Einstellungen.
- **Nach dem Installieren** eines Zertifikats den Browser ganz schließen und neu öffnen.
- **Kommandozeile** auf einem anderen Rechner: Wähle die Art **Kommandozeile** und führe dort `parcelyard device <link>` aus.
