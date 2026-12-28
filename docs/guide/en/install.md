# Install

You need a machine that is always on, with [Docker](https://docs.docker.com/engine/install/). A small one is enough, x86-64 or ARM with 64 bits.

```bash
curl -fsSL https://parcelyard.dev/install.sh | sh
```

The script puts a few files into `~/parcelyard`, fetches the finished image and starts it. Then it asks whether you want to go on in the browser or right there in the terminal. Both ask the same: a password, what you want to use it for, and how it should be reachable.

If something fails, it says why in one sentence. The details are in `install.log`. You can run it again at any time, nothing that exists is overwritten.

## The first access

The link for the browser works once and for one hour. If it has expired, or if you have forgotten your password, make a new one:

```bash
cd ~/parcelyard
docker compose exec parcelyard parcelyard setup
```

A new password signs out all browsers. Passkeys and API keys stay, you can remove them one by one in the settings.

## A server on the internet

If the machine has a public address, the script opens the port only for the machine itself. To get in, run this on your own computer, leave it open, and use the link with `localhost`:

```bash
ssh -L 8080:localhost:8080 you@server
```

## Port 8080

Port 8080 is for your own network. There is no https there, so your password crosses your network unencrypted, and browsers offer no passkeys. **Never forward this port from your router, and never point a proxy to it.** Parcelyard refuses strangers there as far as it can tell them apart. With rootless Docker and Docker Desktop everybody looks like a neighbour.

If another program already uses the port, the script takes the next free one and notes it in `.env`.

## By hand

Without the script, two commands are enough:

```bash
curl -fsSLO https://parcelyard.dev/compose.yaml && docker compose up -d
docker compose exec parcelyard parcelyard setup
```

What you can change is in [`.env.example`](https://github.com/TexhFexLabs/parcelyard/blob/main/.env.example). Copy it to `.env`. All of it is optional.

## Building it yourself

```bash
git clone https://github.com/TexhFexLabs/parcelyard && cd parcelyard
./install.sh --build
```

That takes up to ten minutes on a small machine the first time. An image you have built yourself does not look for updates. To update, run `git pull` and the script again.
