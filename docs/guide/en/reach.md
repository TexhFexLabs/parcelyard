# Make it reachable

After the first password an assistant asks how others should get to your server. You can change that later under **Settings, Access from outside, Change**, or in the terminal:

```bash
docker compose exec parcelyard parcelyard connect
```

| Way | You need | From outside |
|---|---|---|
| Only at home | nothing | nothing can be reached |
| Cloudflare Tunnel | a domain at Cloudflare | everything is made for you, no open port |
| Tailscale | a free Tailscale account | an address that ends in `ts.net`, rather slow |
| Your own proxy | Caddy, nginx or Traefik with a domain | you get the finished configuration |

Parcelyard always uses **two addresses**: one for shares, one for the management. Visitors only ever see the first.

## Cloudflare Tunnel

The free plan is enough, and no port has to be open. The assistant needs an API token once. It opens the form at Cloudflare with all permissions filled in. You only choose your domain and a short validity.

Then it shows what it is going to make, and makes it:

- a rule that lets only approved devices to the management, and one that tells the server which device it is
- ten certificates for your devices
- a tunnel, and last of all the DNS entries for both addresses

If something fails, all of it is taken back. The token is not stored, you can delete it afterwards. Everything that was made is listed in the settings, and **Remove at Cloudflare** removes exactly that.

**HTTP/3:** Safari on the Mac sends no certificate over HTTP/3. The assistant offers to turn it off. That concerns the whole domain, visitors do not notice.

**Large files:** Cloudflare's [terms](https://www.cloudflare.com/service-specific-terms-application-services/) ask for a paid service such as R2 to deliver video and other large files. A few downloads among friends are one thing. Large files with many downloads belong in [R2](storage.md#large-files-through-r2).

## Tailscale

You need no domain. Parcelyard becomes a device in your Tailscale network and gets a fixed address with https. Shares open for everybody through Tailscale Funnel, the management only for devices in your network.

The assistant shows what is still missing: signing in, approving the device, https and Funnel. Funnel limits the speed. In our test it was 10 to 25 Mbit/s.

## Your own proxy

You get the finished configuration for Caddy, nginx or Traefik, with both addresses, the certificates for your devices, and a secret by which the proxy proves itself. It talks to port **8081**, which Docker only opens on the machine itself.

- **Proxy in a container:** put it into the network `parcelyard_default` and use `parcelyard:8081` as the target.
- **Proxy on another machine:** open the port in a `compose.override.yaml`, only for that machine. The way there is not encrypted.
- **Another proxy:** it has to send `X-Parcelyard-Proxy` with the secret and `X-Real-IP` with the address of the visitor. If a visitor sends these, it has to overwrite them.

## Cloudflare Access

The assistant does not set this up yet. By hand: add a self-hosted application for the address of the management, a policy **Allow** for your e-mail address, and one with **Service Auth** for the command line. Put the team name and the audience tag into `.env` as `PARCELYARD_ACCESS_TEAM` and `PARCELYARD_ACCESS_AUD`.
