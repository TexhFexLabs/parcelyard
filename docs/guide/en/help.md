# When something is wrong

First look at what the server says:

```bash
cd ~/parcelyard
docker compose ps
docker compose logs --tail 50 parcelyard
```

| Sign | Cause and remedy |
|---|---|
| Error 502 or 530 | Parcelyard or the tunnel is down, see above |
| It restarts all the time, "permission denied" in the log | The data folder does not belong to the user 65532 |
| "This port is only for your own network" | You came from the internet, or through a proxy that points to 8080 instead of 8081 |
| "This request did not come the way it should" | The proxy does not send the secret. Take the template from the settings again |
| "This device is not approved" right after installing the certificate | Quit the browser completely and open it again. Safari on the Mac: turn off HTTP/3 for the domain |
| The browser never asks for a certificate | Firefox has a store of its own, import the `.p12` file there. On the iPhone use Safari |
| The new address does not answer | DNS needs a few minutes. If you looked too early, your router may remember for half an hour that it does not exist |
| The tunnel does not come up | Outgoing port 7844 is blocked. Parcelyard tries UDP first, then TCP |
| Forgotten password | `docker compose exec parcelyard parcelyard setup` |
| Locked out completely | `docker compose exec parcelyard parcelyard open-home`, restart, then from home |

Nothing fits? [Ask on GitHub](https://github.com/TexhFexLabs/parcelyard/discussions), or [report a mistake](https://github.com/TexhFexLabs/parcelyard/issues/new/choose). Please take your domain and links out of the log first.
