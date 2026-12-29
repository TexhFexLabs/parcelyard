# Command line

One program for macOS, Windows and Linux. It uploads, downloads and shares, for example from a script. Get it on the [releases page](https://github.com/TexhFexLabs/parcelyard/releases/latest).

On the Mac, a program that came through the browser is blocked at first, because it is not signed by Apple. Without the browser it works right away:

```bash
curl -fsSL https://github.com/TexhFexLabs/parcelyard/releases/download/v0.1.1/parcelyard-0.1.1-macos-arm64.tar.gz | tar -xz
sudo mv parcelyard-0.1.1-macos-arm64/parcelyard /usr/local/bin/
```

For an Intel Mac or Linux, change the name of the file to the one on the releases page.

## Sign in once

Create an API key in the settings, then:

```bash
parcelyard login https://files-admin.example.org
```

It asks for the key, so it does not end up in the history of your shell. If the management wants approved devices, run `parcelyard device <link>` first, with a link of the kind **Command line** from the page **Devices**.

## Send something

```bash
parcelyard upload Project/ --folder Archive       # keep it
parcelyard link Archive/Project/plan.pdf          # share it, prints the link
parcelyard download Archive/Project --to /tmp     # get it back
```

If something breaks off, run the same command again. It carries on from there.

## Publish a version

```bash
parcelyard push Atlas-mac.zip Atlas-windows.zip \
  --share Atlas --version 0.4.2 --notes @NEWS.md
```

It prints only the link. The system of each file is recognised by its name.

## In scripts and CI

Set two variables instead of signing in, and use a key **only for uploads**. It sees nothing but its own shares.

```yaml
# GitHub Actions
- run: parcelyard push dist/*.zip --share Atlas --version ${{ github.ref_name }}
  env:
    PARCELYARD_URL: https://files-admin.example.org
    PARCELYARD_KEY: ${{ secrets.PARCELYARD_KEY }}
    PARCELYARD_CERT: client.pem        # only if approved devices are required
    PARCELYARD_CERT_KEY: client.key
```

`--json` prints the result for further use. `parcelyard <command> --help` explains every option.
