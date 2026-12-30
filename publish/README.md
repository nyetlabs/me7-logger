# Publishing map definitions

- `me7parity corpus --submit` updates corpus JSON.
- `make` here (or `make -C publish` from the root) downloads
  [ecu-shape `vehicles.yaml`](https://github.com/nyetlabs/ecu-shape/blob/master/vehicles.yaml)
  from `master` into `build/publish/vehicles.yaml`, then builds `me7publish` and runs `stage`
  into `build/publish/stage/`. `VEHICLES=../ecu-shape/vehicles.yaml` uses that
  file instead. A failed download fails `make`.
- `make upload` rsyncs that directory.
- Converter: local xdfkit build if present, else `xdfkit` on `PATH`.

Each corpus definition (`defs/IMAGE.json`, a `corpus.tsv` row with `def` set) is
one zip, `IMAGE-DATE.zip`. Images without a corpus `def` are not staged.

`index.php` reads the zips and shows per-image columns (ECU, engine, code, year,
gearbox, market), grouped by vehicle with sortable headers. The first line of
the page warns that autodetected map definitions may have errors. The image
name links to `IMAGE.zip`. The date links to `IMAGE-DATE.zip`. A GET of
`IMAGE.zip` 302s to the current dated zip, so the saved file always has the
date.

- ECU column: corpus family. Engine, code, vehicle, year, gearbox, and market
  come from ecu-shape `vehicles.yaml` through `vehicles.json`. A `-0xxx`
  row covers the other `-0xxx` versions of that part when their engine and
  code agree. A non-empty code links to
  `https://projects.nyet.org/ecu-shape/?pn=IMAGE`.
- Source: definition provenance (`verified`, `DAMOS`, `matched`, `handmade`,
  `detected`; see [docs/parity.md](../docs/parity.md)). Includes images me7info
  cannot score.
- Stage (parity set only): published-definition tuner tier 1, 2, 3-, 3, 3+
  (open D is `-`). Outside that set, and for `DAMOS`, stage is `-`.
- Concerns: `x/y`. `x` is maps with a problem other than shape or a same-span
  alias. `y` is every tuner map with an unreadable body, a zero body when a
  peer is not zero, a shape that matches no DAMOS or A2L oracle layout, a missing axis, no
  scale, or a peer shape that cannot be compared, plus every map named by a
  remaining lint finding. A remaining same-span pair stays in the hover and
  does not raise `x`. A partial overlap does. `x` above 0 is marked. Hover lists those
  maps, grouped by issue, then the lint lines grouped by rule. Outside the
  locate set, and for `DAMOS`, concerns are `-` unless a lint finding remains.
- `make stage` fails when a published image has no vehicle row.
- KP, CSV, and XDF come from the JSON. Corrections go into the JSON, never the zip.
- Apache serves the page instead of a directory listing. `.htaccess` rewrites a
  missing `IMAGE.zip` to `index.php`, which 302s to `IMAGE-DATE.zip`.

## Layout

- `DATE` is `YYYYMMDD`: later of the JSON's last commit and, for ME7, of
  `categories.json`. Messages starting `chore(schema):` do not count. No commit
  -> file mtime.
- `make upload`: `rsync -a --delete` to `UPLOAD_DEST` (gitignored `local.mk`;
  `RSYNC_FLAGS=-n` is dry-run). A new date removes the previous zip. First upload
  of this tree also drops old loose files and `full/`.
- `CORPUS`: full [ecu-corpus](https://github.com/nyetlabs/ecu-corpus) clone when
  configured, else `./ecu-corpus` submodule (xdfkit `docs/corpus.md`). A shallow
  submodule may mis-date; use the full clone.

Members keep undated names so an XDF and its metadata share a stem:

- `IMAGE.json` (from corpus)
- `IMAGE.kp`, `IMAGE.csv`, `IMAGE.xdf`, `IMAGE.meta.json`
- ME7 family: also `IMAGE-tuner.xdf`, `IMAGE-tuner.meta.json`, `IMAGE-tuner.csv`
  (`xdfkit --tuner` + `categories.json`)

CSV is the WinOLS map list plus scanned cell extremes (`Value min`, `Value max`,
`Value min*1`, `Value max*1`). When the definition has `checksum`, the XDF names
that ME7Sum slot; KP and CSV ignore it.

A definition that changed since it was stamped is published as written. The JSON
in the zip is still the corpus file.

## Located models

`me7parity corpus --submit` stores `defs/NAME.json` and sets that row's `def`. It
does not commit, push, bump, or upload. Column and status rules:
[docs/parity.md](../docs/parity.md). New parity images:
[testdata/parity/incoming/README.md](../testdata/parity/incoming/README.md).
