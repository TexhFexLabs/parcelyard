# Website parcelyard.dev

Static, without dependencies, English at `/`, German at `/de/`.

```bash
node build.mjs && python3 -m http.server 8478 -d dist
```

- **Start page and questions:** `content.mjs`, always both languages. Claim nothing the released version cannot do.
- **Guide:** comes from `docs/guide/en` and `docs/guide/de`. A new page also needs its name in `pages.mjs` and one line under `about` in `content.mjs`.
- **`install.sh` and `compose.yaml`** are copied from the root of the repository.
- **Imprint and privacy** are in `legal.mjs`, which is not in git: they belong to whoever runs the website. Without the file, both pages are left out.
- **Publish:** `cf deploy dist --name parcelyard-website` in this folder. After a release, enter number and date at `RELEASE` in `content.mjs` first.
