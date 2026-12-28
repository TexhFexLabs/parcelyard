# Contributing

Bug reports, ideas and pull requests are welcome, in English or German.

**Before a larger change, please open an issue first.** Parcelyard is meant to stay small: it sends and collects files. It does not sync folders, edit documents or replace a cloud. It is annoying for both sides if a finished pull request does not fit.

## Getting started

Go 1.27, Node 24, and `make`:

```bash
make run     # builds everything and starts http://localhost:8080
make test    # what CI checks as well
```

The database and files are then in `./data`. While working on the interface, `cd web && npx ng serve` reloads by itself and passes requests on to port 8080.

[docs/architecture.md](docs/architecture.md) explains how it is built. [AGENTS.md](AGENTS.md) holds the rules for changes, for people as well as for agents. The most important ones:

- Existing migrations are never changed, only new ones appended. People have real files in there.
- Every administration route says whom its identifiers belong to, and has an entry in `area_test.go`.
- Texts always in German and English. Short, no jargon, no marketing.
- A bug fix comes with a test that fails without it.

## Pull requests

One thing per pull request. Say what changes and how you checked it. If an AI helped, that is fine, but you should have read and understood every line you send.

By contributing you agree that your work is published under the [AGPL 3.0](LICENSE).
