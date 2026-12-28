# Wenn etwas nicht stimmt

Sieh zuerst nach, was der Server sagt:

```bash
cd ~/parcelyard
docker compose ps
docker compose logs --tail 50 parcelyard
```

| Anzeichen | Ursache und Abhilfe |
|---|---|
| Fehler 502 oder 530 | Parcelyard oder der Tunnel läuft nicht, siehe oben |
| Startet immer wieder neu, im Protokoll steht „permission denied“ | Der Datenordner gehört nicht dem Nutzer 65532 |
| „Dieser Anschluss ist nur für dein eigenes Netz“ | Du kamst aus dem Internet oder über einen Proxy, der auf 8080 statt 8081 zeigt |
| „Diese Anfrage kam nicht auf dem vorgesehenen Weg“ | Der Proxy schickt das Geheimnis nicht mit. Nimm die Vorlage aus den Einstellungen noch einmal |
| „Dieses Gerät ist nicht freigegeben“, gleich nach dem Installieren des Zertifikats | Browser ganz schließen und neu öffnen. Safari auf dem Mac: HTTP/3 für die Domain ausschalten |
| Der Browser fragt nie nach einem Zertifikat | Firefox hat einen eigenen Speicher, importiere die `.p12`-Datei dort. Auf dem iPhone Safari nehmen |
| Die neue Adresse antwortet nicht | DNS braucht ein paar Minuten. Hast du zu früh nachgesehen, merkt sich dein Router vielleicht eine halbe Stunde lang, dass es sie nicht gibt |
| Der Tunnel kommt nicht hoch | Der ausgehende Port 7844 ist gesperrt. Parcelyard versucht erst UDP, dann TCP |
| Passwort vergessen | `docker compose exec parcelyard parcelyard setup` |
| Ganz ausgesperrt | `docker compose exec parcelyard parcelyard open-home`, neu starten, dann von zu Hause |

Nichts passt? [Frag auf GitHub](https://github.com/TexhFexLabs/parcelyard/discussions) oder [melde einen Fehler](https://github.com/TexhFexLabs/parcelyard/issues/new/choose), gern auf Deutsch. Nimm deine Domain und Links vorher aus dem Protokoll.
