# me7parity

`me7parity` reads `testdata/parity` and is not in the me7info release.

- `NAME` is a prefix of the stem (`PART-VERSION` is one image; a shorter prefix
  matches every stem that starts with it). A `.bin` suffix is ignored.
- Corpus path and publish: [DEVELOPER.md](../DEVELOPER.md).
- Tuner tiers: [tuner-stages.md](tuner-stages.md). Layout blocks:
  [layout-blocks.md](layout-blocks.md). Connect/Session:
  [ghidra/](ghidra/).

Do not ship or recommend `testdata/` to end users. The tree is internal parity only.

The measurement mark is every stage name and every benchmark name, once each. Connect comments are not. Users run `me7info ecu` on their own ORI bin.

## Report

Each maps, axis, and measurement score is hits/total and a percent. Map columns grade the published model (`xdf.Model`), the shape the json, XDF, and corpus definitions get.

Each image row prints the detected layout, `layout: BLOCK (override)` when the override list named it, or `layout: BLOCK (guess, N needles off)` when neither applies. A guessed layout keeps tier `-` and uses no `absent` list.

Confidence is the lowest map of at least 16 cells, or `-` when no peer was compared. No arguments: every image.

`me7parity report NAME` limits the report, lists misses under open and block, lists scored maps under 95% under confidence, and lists xdfkit lint findings (rule, id, message).

A finding is not applied.

- `measurements` counts every stage and benchmark name in `names/memory.yaml`
  at one address. The tier sits beside that percent.

| Column | Meaning |
| --- | --- |
| benchmark | stage and benchmark names at one address |
| tier | highest complete tier (`measurements` or `maps`) |
| vs corpus | located catalog names / the full catalog |
| maps | hits in `names/tuner.yaml` |
| axis | axes present / axes listed |
| confidence | worst large-map agreement with a peer |
| block | hits in the other names file for this block |
| xdf damos / xdf handmade | DAMOS/A2L or handmade definition maps found at the same address |

- A name on both the stage list and the benchmark list counts once. A name in `config/measurements.yaml` is left out of `vs corpus`.
- On `measurements`, `tier` sits after the benchmark percent: D, C, B, A, S. D is stage 1, C adds stage 2, B adds stage 3. A is every benchmark name and does not wait for B. S is stage 4 after A. The torque-request chain is S.
- Stage 1 is the drive log. Stage 2 is timing, knock retard, and misfire counts. Stage 3 is the fueling log. An `any` slot is met when one unskipped member sits at one address, or when every member is skipped.
- A cylinder, second-bank, turbo, or wideband name the block's engine does not have is met. `-` means D is open. Blank when `names/memory.yaml` is absent.
- A name at one address counts, including a second row there. A second address does not.
- On `maps`, `tier` is the highest complete map tier, D through S+. `-` means D is open. `*` means below S, except DAMOS/A2L.
- A scalar adds nothing to `axis`. `confidence` is the lowest scored map of at least 16 cells. `-` when no peer was compared. `block` is blank when that names file is absent.
- XDF axes also need count and width.

### A name hits

- One address. A second address is a miss.
- A curve or map hits only when each listed axis is set and each image axis is monotonic.
- An ordinal axis counts and an unknown one does not.
- A turned axis or a missing listed axis is a miss.
- A listed curve or map also hits as a one-cell scalar when that is the located body. The address is enough. A longer curve with no X still misses.
- On a DAMOS or A2L definition, a name that definition contains has to sit on one of its rows.
- `config/sets.yaml` groups forms of one map.
- An `any` set is one name (one form located, or every form absent).
- A `both` set is the plain name alone, every later form when the plain name is not located, or every form absent.
- An `either` set only lets one form cover another in `me7parity corpus`.
- A `base` set needs its first name located or absent. Later names are optional.
- A tier is complete when every name hits or is listed in `names/absent.yaml`, including a `turbo` name on a block that is not turbo.
- A tier hit also needs a unit or an agreed conversion on the cell and each image axis.
- An absent name, including a `turbo` one, still misses in the maps percent.
- Generate miss alone is not evidence (see that file's header).
- Keys under `absent:` that start with `.` are YAML anchors only. `also:` appends shared lists onto blocks.

### Confidence

- Each scored map is `(cells - diff) / cells` against the peer with the largest cell difference. Every peer in `datasets.yaml` is compared.
- A dataset whose map shape differs is a separate list.
- Width, rows, and columns come from `config.Storage` when the locator left that field at 0. Short maps are measured the same way.
- An unreadable body (`body NAME`), a zero body when a peer is not zero, or a peer whose shape cannot be compared is 0%.
- A verified definition stays 100% when the body holds. No peer leaves that map undefined.
- More than one cell of zeros is 100% only when every peer that has the name is all zeros.
- Names in `confidence.yaml` are omitted. A name the locator missed stays out.
- The file score is the lowest percent among compared maps of at least 16 cells.
- A shorter map is listed on a named report and does not set the file score. No compared map leaves the file `-`.

### Under a name

- `open` and `block` are the names that did not hit.
- A complete grade needs a detected layout block, or an override when detection fails.
- `absent` is listed for this layout block and counts toward the grade.
- `scale` means the table was located and a cell or image axis lacks an expected scale.
- `met by <form>` means that family slot is already filled.
- A tuner name at another address still hits in names and is listed under "handmade xdf disagrees".

## Corpus

`me7parity corpus` lists every parity image and what `--submit` would store.

`--submit` writes `defs/<stem>.json`, sets that row's `def` column, and writes `config/categories.json` into the corpus checkout. It does not commit, push, or upload. Columns: status, tier, delta, confidence.

`make corpus-diff` lists the maps `--submit` changed, through `xdfkit diff --git` in the corpus checkout.

- `--grades`: name, stage, concerns, and source for the download page (no submit).
  Peer cell diffs stay on the named report.
- `--staged`: read each zip's definition instead of the corpus definition.
- Stage: D->1, C->2, B->3-, A->3, S->3+; open D is `-`.
- Source (xdfkit `docs/model.md`): `verified` (`provenance.verified`); `DAMOS`
  (origin `damos`/`a2l`); `handmade`; `matched` (detected whose `reference`
  agrees outside `except`); `detected` otherwise.
- Confidence gate: the worst scored map must be at least 95%. An undefined
  score does not hold the file. xdfkit does not read tiers. The download
  page prints Concerns, not this percent.
- Concerns: tuner maps in the published definition with a locator, shape, axis, scale, or peer problem, plus every map named by a remaining xdfkit lint finding.
- A shape concern is a published width or size that matches no DAMOS or A2L oracle layout of that name. A name with more than one layout lists each one in `config/storage.yaml` with `n`, the oracle count. A name with one layout uses the fill-in cell.
- The download page prints `x/y`: maps with a problem other than shape or a same-span alias, then every concerned map.
- A remaining same-span pair stays in the hover and does not raise `x`. A partial overlap does.
- The hover lists those maps, grouped by issue, with shape last, then the lint lines grouped by rule.
- Under a named row: the origin's notes (handmade `short`, `disagrees`, and
  `added`; detected `drop`, `move`, and `added`), open, block, and confidence
  (maps under 95%).
  Non-parity definitions with placeholder keys: tier `-`, confidence `-`.

### What `--submit` writes

- Stamp digests cover the document without `stamp` (`stamp.tool` alone does not change the file). An identical row is still stored when digests differ (`forced`); origin stays.
- A detected definition that is not verified is regenerated: the located model for that bin replaces it, so a stale conversion and a name generate no longer finds go.
- Handmade objects keep previous conversion and units on the body and on axes that already existed, and take the locator shape, storage, and axis addresses. When the locator swaps the two axis addresses, each scale follows its address, unless the locator scales agree with the previous slots.
- A handmade move or add is left out when that span already belongs to another name in the file. That skip is not a delta. An ESKONF shape that would cover another stored name stays as it was.
- `--submit` leaves a file in place when the stored bytes would stay.
- New axes take the locator scale. Corpus defs keep min/max from `units.yaml` (and ApplyScales propagates them). Only undocumented full raw spans (e.g. 2^20-wide) are omitted.
- Wrong handmade scales are fixed in the handmade def.
- A raw value (factor 1, no offset, no units) takes the agreed DAMOS/A2L conversion for that name, role, and width (`config/units.yaml`).
- Clock names take the image clock factor. `_1_A` with no sample takes `_0_A` for that role and width.
- Description becomes the name table. A generated comment holds only the ESKONF legend and the notes below.
- An unreadable body appends `body unreadable`. A zero body appends `zero body` when a peer body is not zero. A peer cell diff stays off the comment.
- Missing axes add `missing x axis` / `missing y axis`. A one-cell 1d is a scalar and needs none.
- Expected but missing scales add `no scale` / `no x scale` / `no y scale` (codewords, config bytes, error classes, and ESKONF never get a scale note).
- Detected packs apply agreed scales before those notes. A non-empty ESKONF comment replaces the stored one. Other handmade comments stay.
- DAMOS and A2L keep conversion, units, and layout. A units.yaml radix is still written, and precision with it, when that display differs.
- Replacing a handmade file records it as `reference` (`except` from `config/sets.yaml`). `verified` and an existing `reference` carry over on detected regenerate.
- The ME7Sum slot is `checksum` (`module`, `slot`, `index`) from the bin's family. ME71 is ME7.1 and uses ME7VAG. A family with no row leaves it unset.

### status

| Mark | Meaning |
| --- | --- |
| `eligible` | stored; origin becomes `detected` |
| `identical` | names and display would stay |
| `forced` | names match; stamp digests differ |
| `verified` | existing objects stay; missing names added |
| `origin damos` / `origin a2l` | conversion, units, and layout stay |
| `origin unset` | no provenance origin; left in place |
| `handmade short NAME` | that handmade name was not located |
| `handmade disagrees NAME` | more than one located address |
| `grade -` | name grade below D |
| `confidence PCT` | worst scored map under 95% |
| `body NAME` | body unreadable |
| `keys` | blank-id keys `obj-N` |
| `lint DS01` / `lint DS03` | that finding; row left in place |
| `lint MP02` | handmade merge overlaps a stored name |
| `def unreadable` | definition file could not be read |

- `identical` keeps description, comment, layout, and scale. `forced` keeps origin.
- `verified` prints `verified, +N`. `origin damos` / `origin a2l` still writes a units.yaml radix that differs (`display N`). An open map grade or an unscored confidence does not hold it.
- `handmade short NAME` may still write other deltas; origin stays `handmade`. Handmade only: a detected name that is not located is dropped.
- `handmade disagrees NAME` keeps `handmade` on a partial write. Handmade only. `handmade` scores without waiting for a grade.
- `confidence PCT` is `-` when no peer was compared. A detected regenerate that adds or moves no map of 16 or more cells under 95% is not held.
- `--submit` clears `keys`. Other lint codes print only (`autocorrect.md` in xdfkit). A detected regenerate still writes `lint MP02`.

### delta

| Mark | Meaning |
| --- | --- |
| `-N` | stored names generate no longer finds |
| `+N` | names added (`eligible`) |
| `~N` | display, address, layout, conversion, or units brought in line |
| `~N +N` | both, while a short name remains |
| `layout N` | handmade file held back |
| `key N` | placeholder keys cleared |
| `force` | stamp digests differ |

- `-N` drops those names from a detected definition. `~N +N` keeps origin `handmade`.
- `layout N`: `--submit` writes only located layouts onto raw objects. `force`: `--submit` writes the merged model.

`eligible` is a full cover: every current name at the same address and at least one new name, or an empty definition that passed the grade.

A detected definition is eligible whenever its regenerated model differs (`-N ~N +N`). A matching name set whose description or comment would change is also eligible (`~N`).

Both `KFPED_0_A` and `KFPED_1_A` cover a handmade `KFPED` (same for `KFPEDR`). One variant does not, and a located `KFPED` does not cover a handmade `KFPED_0_A`.

## Onboard

`me7parity onboard` lists corpus images not yet in `images.yaml`. Columns: name, family, score, add.

- Score: how many stage and benchmark names sit at one address. `add` is `yes` when `--submit` would write. A score does not leave the name out. An unreadable bin stays off the list.
- `--submit` adds the name to `images.yaml`. It does not run ME7Info, copy a golden, or write a `layouts.yaml` id. Generate detects the layout from needle hits. A `layouts.yaml` id is only for an image that fails detection. Without one, generate guesses the closest block. The layout tests in `make test` skip guessed images.
- Flash path: `<corpus>/images/<part>/NAME.bin` (`<part>` is the part number with a trailing letter index removed); stem must be a `corpus.tsv` row. Filesystem paths are rejected. `--corpus` is `XDFKIT_CORPUS`, else `./ecu-corpus`.
- A measurement miss on a new image can be hunted by running [ME7Info.exe](https://github.com/nyetwurk/ME7L) by hand and reading the decompiled finders in `../me7info/src/unused/`. That output is not a score.
- Family: romsys name (`ME7.2`, `ME7.4.4`, `ME7.8`) or Bosch ident family (`ME7.1`, `ME7.5`); `-` when neither is present.
- score `-`: image was not scored. add `no`: unreadable bin.
