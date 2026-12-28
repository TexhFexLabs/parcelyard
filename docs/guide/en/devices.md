# Approve devices

With Cloudflare or your own proxy, only devices you have approved get to the management from outside. Everybody else does not even see the page for signing in.

## Add a device

1. Open **Devices** and choose **Add device**.
2. Open the link on the new device, or scan the QR code. The password is next to it.
3. The page loads the certificate and explains the rest for iPhone, Android, Mac, Windows and Linux.

The link is valid for 24 hours. As soon as the device has been there once, the server forgets its key.

In the terminal: `docker compose exec parcelyard parcelyard devices add iPhone --kind iphone`

## A device is lost

Block it in the list. It cannot get in from that moment on, all others stay.

## All devices are lost

At home you get in without a certificate and add a new device. If you had turned off the access at home:

```bash
docker compose exec parcelyard parcelyard open-home
docker compose restart parcelyard
```

## Good to know

- **iPhone:** use Safari.
- **Firefox** has a store of its own. Import the `.p12` file in its settings.
- **After installing** a certificate, quit the browser completely and open it again.
- **Command line** on another computer: choose the kind **Command line** and run `parcelyard device <link>` there.
