# testdata

Internal only. Used by the test suite and `me7parity`. Not a sample pack.

Do not use these bins, `.ecu` files, or other fixtures for logging or as
user definitions. They are deprecated for any use outside parity testing.

- `parity/` — score config (`names/`, `images.yaml`) and leftover ME7Info
  `.ecu` files the score does not read. Bins come from `ecu-corpus` when
  present.
- `bench/images/` — committed ORI bins for live K-line bench tests when
  `ecu-corpus` is empty or unavailable. See [bench/README.md](bench/README.md).
- `local/` — gitignored working copies (CSV, local `.ecu`, scratch).

Run `me7info generate` on an original (ORI) flash image from your own ECU.
See [QUICKSTART.md](../QUICKSTART.md).
