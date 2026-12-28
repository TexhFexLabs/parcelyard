# Erreichbar machen

Nach dem ersten Passwort fragt ein Assistent, wie andere zu deinem Server kommen sollen. Ändern kannst du das später unter **Einstellungen, Erreichbarkeit, Ändern** oder im Terminal:

```bash
docker compose exec parcelyard parcelyard connect
```

| Weg | Das brauchst du | Von außen |
|---|---|---|
| Nur zu Hause | nichts | nichts ist erreichbar |
| Cloudflare Tunnel | eine Domain bei Cloudflare | alles wird für dich angelegt, kein offener Port |
| Tailscale | ein kostenloses Konto bei Tailscale | eine Adresse, die auf `ts.net` endet, eher langsam |
| Eigener Proxy | Caddy, nginx oder Traefik mit einer Domain | du bekommst die fertige Konfiguration |

Parcelyard nutzt immer **zwei Adressen**: eine für Freigaben und eine für die Verwaltung. Besucher sehen nur die erste.

## Cloudflare Tunnel

Der kostenlose Tarif genügt, und kein Port muss offen sein. Der Assistent braucht einmal ein API-Token. Er öffnet das Formular bei Cloudflare mit allen Rechten schon ausgefüllt. Du wählst nur deine Domain und eine kurze Laufzeit.

Dann zeigt er, was er anlegen will, und legt es an:

- eine Regel, die nur freigegebene Geräte zur Verwaltung lässt, und eine, die dem Server sagt, welches Gerät es ist
- zehn Zertifikate für deine Geräte
- einen Tunnel und ganz zuletzt die DNS-Einträge für beide Adressen

Klappt etwas nicht, wird alles zurückgenommen. Das Token wird nicht gespeichert, du kannst es danach löschen. Alles Angelegte steht in den Einstellungen, und **Bei Cloudflare entfernen** nimmt genau das wieder weg.

**HTTP/3:** Safari auf dem Mac schickt über HTTP/3 kein Zertifikat mit. Der Assistent bietet an, es auszuschalten. Das gilt für die ganze Domain, Besucher merken davon nichts.

**Große Dateien:** Für Videos und andere große Dateien verlangen die [Bedingungen](https://www.cloudflare.com/service-specific-terms-application-services/) von Cloudflare einen bezahlten Dienst wie R2. Ein paar Downloads unter Freunden sind das eine. Große Dateien mit vielen Downloads gehören in [R2](storage.md#große-dateien-über-r2).

## Tailscale

Du brauchst keine Domain. Parcelyard wird ein Gerät in deinem Tailscale-Netz und bekommt eine feste Adresse mit https. Freigaben öffnen sich über Tailscale Funnel für alle, die Verwaltung nur für Geräte in deinem Netz.

Der Assistent zeigt, was noch fehlt: Anmeldung, Freigabe des Geräts, https und Funnel. Funnel begrenzt das Tempo. In unserem Test waren es 10 bis 25 Mbit/s.

## Eigener Proxy

Du bekommst die fertige Konfiguration für Caddy, nginx oder Traefik, mit beiden Adressen, den Zertifikaten für deine Geräte und einem Geheimnis, mit dem sich der Proxy ausweist. Er spricht mit Port **8081**, den Docker nur auf dem Rechner selbst öffnet.

- **Proxy in einem Container:** Nimm ihn ins Netz `parcelyard_default` auf und benutze `parcelyard:8081` als Ziel.
- **Proxy auf einem anderen Rechner:** Öffne den Port in einer `compose.override.yaml`, nur für diesen Rechner. Der Weg dorthin ist nicht verschlüsselt.
- **Ein anderer Proxy:** Er muss `X-Parcelyard-Proxy` mit dem Geheimnis und `X-Real-IP` mit der Adresse des Besuchers mitschicken. Schickt ein Besucher das selbst, muss er es überschreiben.

## Cloudflare Access

Das richtet der Assistent noch nicht ein. Von Hand: Leg eine selbst gehostete Anwendung für die Adresse der Verwaltung an, eine Regel **Allow** für deine E-Mail-Adresse und eine mit **Service Auth** für die Kommandozeile. Trag Teamname und Audience-Tag als `PARCELYARD_ACCESS_TEAM` und `PARCELYARD_ACCESS_AUD` in `.env` ein.
