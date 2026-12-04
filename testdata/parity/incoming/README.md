# Incoming images

This directory is gitignored apart from this file. `me7parity onboard` is the way
in, after the image is in the corpus. Only `ecus/` and `oracle/` belong here.
Scratch goes in `testdata/local/`.

Nothing under `testdata/` is for end users. Oracle and staging `.ecu` files here
are parity fixtures only. Users generate from their own ORI
([QUICKSTART.md](../../../QUICKSTART.md)).

- Flash path in ecu-corpus: `images/<part>/PART-VERSION.bin` (`<part>` = part
  number with trailing letter index removed). Name is part + software version
  from the image. Commit there; `make corpus` here advances the submodule.
- `me7parity onboard` scores every `corpus.tsv` stem not yet in `images.yaml`.
  `--submit` adds them when every ME7Info row matches.
- Layout block: scored image with the longest shared name prefix. New
  `layouts.yaml` ids are commented with that image's part number.
- Duplicate layout, second image of that layout, short score, or missing block:
  reported and left out. `NAME` is a stem prefix.
- `ME7INFO_EXE` → [ME7Info.exe](https://github.com/nyetwurk/ME7L); `WINE`
  defaults to `wine`. An existing `.ecu` is left in place.
- `--submit` restores both YAML files and the new golden when any ME7Info row is
  under 100%.

Corpus columns and `--submit` rules: [docs/parity.md](../../docs/parity.md).
