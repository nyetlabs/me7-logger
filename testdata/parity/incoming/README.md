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
- `me7parity onboard` scores every `corpus.tsv` stem not yet in `images.yaml`
  on the measurement list. `--submit` adds a bin that opens.
- Generate detects the layout from needle hits. A `layouts.yaml` id is
  only for an image that fails detection; without one it guesses the closest block. `NAME` is a stem prefix.
- A short measurement list can be hunted by running ME7Info.exe by hand. That output
  is not a score. See [docs/parity.md](../../../docs/parity.md).

Corpus columns and `--submit` rules: [docs/parity.md](../../../docs/parity.md).
