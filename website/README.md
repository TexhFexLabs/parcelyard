# Website parcelyard.dev

Static, without dependencies, English at `/`, German at `/de/`. Not published yet.

```bash
node build.mjs               # into dist/, as it honestly looks today: "not out yet"
node build.mjs --beispiel    # into dist-beispiel/, with an invented version 0.1.0 to look at
```

- **Texts:** `content.mjs`, always both languages. Claim nothing the released version cannot do.
- **New version:** enter number and date at `RELEASE` in `content.mjs`. Commands and downloads then appear by themselves, the links point to the files on GitHub.
