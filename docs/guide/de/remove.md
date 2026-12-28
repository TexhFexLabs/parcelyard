# Zurücksetzen oder deinstallieren

Beides löscht endgültig alles, was Parcelyard gespeichert hat: Dateien auf allen Platten, Papierkorb, Freigaben, Konten, Schlüssel, Statistik, Sicherungen der Datenbank und alle Kopien in R2. Willst du die Dateien behalten, [hol sie vorher heraus](backup.md#alles-herausholen).

| | Im Browser | Auf dem Server |
|---|---|---|
| Leer wie am ersten Tag | Einstellungen, ganz unten, **Zurücksetzen und deinstallieren** | `docker compose exec parcelyard parcelyard reset` |
| Ganz weg | dieselbe Stelle, danach das Skript | `./deploy/uninstall.sh` |

Das Skript leert zuerst Parcelyard. Danach entfernt es Container, Netz, Volume und Image und den Timer für die Platten.

## Was bei Cloudflare liegt

Gibst du ein Token ein, verschwindet auch alles, was Parcelyard bei Cloudflare angelegt hat: Tunnel, DNS-Einträge, Regeln und Zertifikate. Deine übrigen Einträge bleiben. Ohne Token bleibt es dort liegen.

R2 kommt zuerst dran, auch Überbleibsel. Lässt es sich nicht leeren, wird auf dem Server nichts gelöscht, und du kannst es noch einmal versuchen. Fremde Dateien im Bucket bleiben.

Von Hand entfernst du, was du von Hand angelegt hast: den leeren Bucket, sein API-Token und eine Anwendung bei Access.
