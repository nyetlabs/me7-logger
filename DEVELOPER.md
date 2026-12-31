# Developer

## Workflow

```mermaid
flowchart LR
  subgraph priv[private, never committed]
    src[DAMOS / A2L / OLS / manual XDF]
  end
  subgraph corpus[ecu-corpus submodule]
    bin[images/part/*.bin]
    def[defs/*.json + provenance]
    cats[categories.json]
  end
  subgraph win[Windows only]
    exe[ME7Info.exe]
  end
  exe -.->|Ghidra decompile| port[ported finders]
  port --> cfg[config/*.yaml]
  bin --> gen["me7info ecu, xdf, full, json, kp, labels"]
  cfg --> gen
  cfg -->|corpus --submit| cats
  def -->|"make -C publish"| packs["IMAGE-DATE.zip, IMAGE-tuner.xdf"]
  cats -->|"make -C publish"| packs
  gen -->|xdf.Model| kit[xdfkit model + XDF writer]
  gen --> out["cwd: .ecu, .xdf, -full.xdf, .json, .kp, .tsv"]
  kit --> out
  out --> log[me7logger] --> csv[CSV]
  bin --> par[me7parity]
  def --> par
  par -->|misses| cfg
  par -->|definition errors| src
```

Stage new originals under `testdata/parity/incoming/` (gitignored except its README).

- `me7parity onboard` scores them on the measurement list and prints the score.
- `--submit` adds an image whose bin opens.
- `me7parity corpus` lists every parity image and what `--submit` would store.
- `make corpus-diff` shows the maps `--submit` changed (`xdfkit diff --git`).
- Report columns and corpus status marks are in `docs/parity.md`.

The corpus is a full [ecu-corpus](https://github.com/nyetlabs/ecu-corpus) clone when configured, otherwise the `./ecu-corpus` submodule (`CORPUS=` overrides). It does not commit.

- Definition edits are committed and pushed in ecu-corpus, then the submodule moves with `make corpus-bump`.
- `ecu-corpus/` is a read-only shallow submodule (xdfkit `docs/corpus.md`).
- `make -C publish` builds `me7publish`, then writes `build/publish/stage/IMAGE-DATE.zip` from the corpus JSON and `categories.json`, including `IMAGE-tuner.xdf`.
- `make -C publish upload` rsyncs that directory (`publish/README.md`).

The measurement mark is every stage name and every benchmark name in `testdata/parity/names/memory.yaml`, once each.

- The tier is D, C, B, then A for the benchmark, then S for the last stage.
- Stage 1 is the drive log, stage 2 is timing and misfires, stage 3 is the fueling log.
- A name the block's engine does not have is met. An `any` slot is met when every member is skipped, or when one unskipped member sits at one address.
- A manual ME7Info run is a hunt aid when that list is short, not a score.

## Design

`me7info`, `me7parity`, and `me7logger` share one Go module. `me7parity` reads `testdata/parity` and is not in the release. me7-logger imports xdfkit; xdfkit never imports me7-logger.

- **Locate.** The `me7info` image commands find RAM items (`record.Item`) and flash maps (`record.Map`).
- **`.ecu`.** The writer turns the items into Connect, Session or SafeOnly, LogSpeed, and measurements. `--5120` and the clock apply here. Files are written as UTF-8. Readers accept UTF-8 when the bytes are valid, otherwise Latin-1.
- **Log.** `me7logger` reads only the `.ecu`, never a bin. It applies the `my_` overlay, then expands `@` groups from `config/groups.yaml`. Groups are not stored in the `.ecu`.
- **Model.** `xdf.Model` turns the maps into an xdfkit model (file offsets, origin `auto`). xdfkit files it with `Tuner` or `Categorize` and writes the XDF.
- **Scale.** A cell or axis takes the DAMOS/A2L conversion for its name, role (cells, X, Y), and width when those defs agree (`config/units.yaml`); otherwise factor 1. A tie caused only by blank versus `-` units counts as agreement. `_1_A` with no sample borrows `_0_A`. `byte_axes` gives the 8-bit form of a map the axis scales of another map. Clock names use the image clock: `--clock`, else the mode 0xF `E7 FE` immediate, else `default_mhz`.
- **Parity.** `me7parity` grades the `xdf.Model` output, not the raw maps, and reads corpus definitions with xdfkit `canon` and `model`.

`me7info place` and `--5120`: [README.md](README.md). Which bin to pass: [QUICKSTART.md](QUICKSTART.md).

The generator is a masked byte search plus a few opcodes (selector, case bounds, `EXTP`), not a disassembler.

- A RAM address located by bytes is a row in `config/signatures.yaml`.
- A flash body is a row in `config/mapsigs.d/` (`common.yaml` plus the shards `SelectMapSigsImage` picks: the detected block's, a `layouts.yaml` override's, or every block's under a guess).
- Detection runs first. A listed id is used only when detection fails.
- One matching block sets that block. A shared 24E / 24G / 24KS match is refined from located `NMAXF` and `SNM16OPUW`.
- Two shard sets, or none, with no override guess the closest block. Every block's shards load, closest first, and `opcode.GuessFilter` drops fragile rows and conflicts ([docs/layout-blocks.md](docs/layout-blocks.md#guessed-layouts)).
- Generate prints the detected layout, or `layout: BLOCK (guess, N needles off)`.
- Neither name, pattern, nor offset is a literal in Go. A row should match a code layout, not one image; check it across the corpus.

Out of scope as inputs: `.kp`, OLS, DAMOS, WinOLS, ecuxplot, `mapdump`. Do not copy NefMoto `Communication/`.

## xdfkit

`go.mod` pins xdfkit; there is no committed `replace`.

`make go.work` writes a gitignored `go.work` that uses an optional local xdfkit checkout when that file is missing, so builds and tests can track unreleased xdfkit. Delete the file to build the pin.

Before pushing a change that needs new xdfkit code, push xdfkit, then `make xdfkit-bump` (pins its `master` as a pseudo-version) and `make check-pinned` (builds and vets; `make test` runs it), and fold `go.mod` and `go.sum` into the commit.

Bump again after xdfkit history is rewritten. Releases should pin a tagged xdfkit; `make package` warns on a pseudo-version.

## Config

Each file in `config/` documents its fields in its header. `units.yaml`, `storage.yaml`, and `sets.yaml` group conversions, cell shapes, and map forms of one Bosch name; tier and axis count stay in `testdata/parity/names/tuner.yaml`. Defs whose `corpus.tsv` family is listed in `config/romsys.yaml` stay out of the shared storage, scale, and description tables. `factors` on a romsys row replaces the cell factor of a name for that family.

`me7info` loads files from `config/` beside the executable (symlinks resolved) when present, else the embedded copy. `me7logger` reads the `.ecu` plus `config/groups.yaml` (disk beside the executable, else the embedded copy from `log/groups/groups.yaml`).

`make package` strips the binaries (`-s -w`) and builds with `-trimpath`. `make build` mirrors `config/` into `build/config/` with `rsync --delete` and copies `log/groups/groups.yaml` to `build/config/groups.yaml`, so edits reach `build/me7info` and `build/me7logger` (`.exe` on Windows) on the next build.

`go run` and `go test` binaries have no `config/` beside them and use the embedded copy. `--core`, `--names`, `--meas`, `--map`, `--alias` (or `ME7_*`) replace one file.

Flags use pflag (`internal/cli`): a long name takes two hyphens (`--names`), its one-letter short name one (`-n`), and `-names` is an error.

`signatures.yaml` and the selected `mapsigs.d/` shards run top to bottom (common first, then the selected shard list). RAM runs first, and the first row that hits fills a name.

After maps are located, the signature rows run again. A row may use `after` or `in` with a located map name. The range is that map's pattern hit, not the calibration body. A name already stored stays.

Prepended axis counts become rows and columns only when they account for every byte up to the body. A row with `hdr: true`, equal `xbits` and `ybits`, and no `cols` points at such a header: its counts give the shape and body offset, and a bad count or an axis that does not rise skips the row. Never invent a count of 1. Only named maps reach the XDF.

`config/categories.json` files each tuner XDF map under a category (xdfkit `docs/corpus.md`). `me7parity corpus --submit` writes that file into the corpus checkout (`docs/parity.md`). A test fails when a detected map has no category.

The tuner XDF holds only its names plus the maps at their axis addresses; `me7info full` holds every named map, with the rest under `Other`. `me7info json` writes that full model as JSON for the corpus (`publish/README.md`). `me7info kp` writes the same model as a WinOLS map pack; fields the model does not carry come from xdfkit's empty-project defaults.

The model checksum is the ME7Sum slot for the image family. ME71 is ME7.1. A family with no row leaves it unset. Corpus `--submit` sets the same field from the bin (`docs/parity.md`).

Maps / axes sizing:

- Cell width: mapsig `bits`, else `config/storage.yaml`, else the codeword
  width in `config/units.yaml` when that rule sets one. An 8-bit unsigned
  scalar has no storage row. A scalar whose width is the codeword rule has
  no row either; a different width is listed. `CDT` is 16-bit, so `CDTANKL`
  is listed. Shared cells are one row; a row with parts replaces it for those
  DAMOS or A2L oracles (`go test ./config -update`). `make test` checks those files and does not rewrite them. `unsized` = defs disagree on shape.
  Part numbers stay out of code and data, except in unit tests, and except when
  the part number identifies a known-good DAMOS or A2L oracle.
  A name whose oracles use more than one cell also has a row per cell with `n`,
  the number of oracles that use it. Fill-in ignores `n`.
- A locator row count fixes the shape. Otherwise the table takes the storage
  shape, or the locator's column count on a curve, and is a constant when a
  read count disagrees. Which axis is x comes only from the lookup call (`xat`,
  `yat`, `yord`, caller column header, or header order), never from the counts.
  An unread axis is `ordinal` when the table says so, else `unknown`.
- A packed record in front of an even body replaces a shape it disagrees with.
  A call shape stays when its axes are ordered or that record starts inside
  another object. An `ordinal` table keeps its storage length over a curve
  record, or its call length when unsized.
- A constant at a table axis address becomes a 1d axis-point curve (same count
  and data) only when every axis there has the same shape, values strictly
  increase, and no other map starts inside the curve; otherwise it stays a
  constant.
- `probe --maps` prints conflicts as `xdf: KEY at 0xADDR: ...` (axis left as
  constant, alignment drop/move, shape from image record, mapsig axis that is
  not the lookup call), naming the mapsig pattern that stored the map.

### Axes on an interpolator call

- Body: R12, or R13 page plus R12 low bits.
- Column header (first of): R13 immediate; R15 page with R14 low bits; RAM load
  of R14 or R13; header immediate stored through R12 before `MOV [ram], R4`.
- A second header near the call is the row; conflicting or missing rows stay
  unset for `ytable`.
- Caller may name an axis-point table with `ytable` / `rows` (`table: true`
  mapsig at the pattern hit). A mapsig row axis at another address is a conflict
  and the caller table stays.
- `CALLS` into segment 0 outside flash uses the row's own `interp`.
- ME7.2 segment-1 map calls: `map_interp_rom` in `config/needles.yaml` (same
  R12/page frame; callee not in flash).

## Logging

Baud, request size, and `SamplesPerSecond`: [README.md](README.md) /
[docs/logging-rate.md](docs/logging-rate.md). User Connect/Session:
[docs/kwp-connect.md](docs/kwp-connect.md). Steps: [QUICKSTART.md](QUICKSTART.md).

Framing in `log/kwp`:

- Headerless `[len, SID, ..., checksum]`; extended `00 len` when the payload is
  empty or longer than 63 bytes.
- Drain the 5-baud address echo before the `0x55` sync; wait ISO 9141-2 W5
  after slow init. Prefer `ResetInputBuffer` when the port supports it, then a
  short soft read drain. OpenPort firmware already finished that exchange.
- Open at 9600 then switch once to 10400; skip identical `SetBaud`. A second
  `SetMode` to the same non-standard rate fails with EINVAL on macOS
  (bugst/go-serial#207). OpenPort CDC stays at 115200; K-line baud is `ats`.
- Headerless TX is confirmed for slow-init on `24BCD`-class images, not every
  layout or fast init.
- TX echo verify / `--no-echo` is host/cable handling. Connect and `.ecu` leave it alone. OpenPort skips echo on its own.
- Port: `me7logger usb` lists FTDI/CH340/OpenPort cables; `--usb N` or the first listed cable when `-p` is omitted; `-p/--port` overrides (`log/kwp` USB enumerate).
- OpenPort 2.0 (`0403:cc4d`) uses the cable protocol in `log/kwp/openport.go`. Firmware owns 5-baud and fast init. On Windows a Tactrix-driver cable is a device path, not a COM port. Detail: [docs/openport.md](docs/openport.md).
- Startup prints the `git describe` version, the opened port's USB type, the variable count, and the target sample rate on stderr.
- While samples are coming, one status line rewrites when its text changes. `-q` quiets stderr except errors. `-v` still prints. `-c 0`, `-c 1`, and `--one` omit the status line. `-vv` also lists the FTDI/CH340/OpenPort ports.
- Run length: omit `-c` until Ctrl-C. On Unix, `SIGTERM` and `SIGHUP` use that same stop. On Windows, console close, logoff, and shutdown do too. `Process.Kill` does not.
- `-c N` / `-1` stop after samples; `-c 0` is connect/ident only (no handler install).
- After the logging baud is set, the header reads KWP `1A 81`, then `1A` for each listed option that has a field (`0x92` HWNumber, `0x94` SWNumber, `0x9B` PartNumber, `0x95` SWVersion, `0x97` EngineId, `0x91` ModelId). A listed option outside that set is not read.
- The block is `ECU identified with following data:`. `ModelId` is the last line, and it is empty when `0x91` was not listed. A negative reply skips that option. Any other error keeps the fields already read.
- No named text uses the `.ecu` identification and an empty `ModelId`. Logging continues.
- CSV: relative `sec.ms` TIME by default; `-a`/`--abs-time` is clock-of-day `HH:mm:ss.SSS`.
- `-R` writes the live transcript and each sample row to stdout. `-R` with `-o -` is an error. The CSV file is unchanged.
- `-t`/`--time-align` waits for the next wall second; `--no-header` skips the comment block and header rows.
- User-facing rate / channel expectations: [docs/logging-rate.md](docs/logging-rate.md).
- Re-measure: `ME7_BENCH=1 go test ./log/logger/ -run TestBenchRate` (optional `ME7_BENCH_BIN`; `ME7_BENCH_V` is 0..3, default 1, same as `-v`).

Session and Connect (developer rules):

- Needle `diag_session_86` locates StartDiagnosticSession `0x81`/`0x85`/`0x86`.
  When it hits, `ecu` writes `Session=0x86`. Absent needle writes
  `SafeOnly=yes` (no Session line). `--session` overrides Session only.
- Needle `diag_session_soft` writes `SoftContinue=yes` and `SecurityAdd`
  (VAG key table +0x160; corpus usually `0xA05B`). Logger: Kind -> retry `0x81`
  -> `UnlockDevelopment` (level-3 `0x27`, then `0x86`). Some SoftContinue ASW
  still SNS stock `0x23`/`0x3D` after unlock; handler/`0xBE` or another flash.
  User summary: [docs/kwp-connect.md](docs/kwp-connect.md).
- Multi-hit `slow_init_table` (e.g. layout `25E`): try each row until
  `connect.Assess` / `Choose` succeeds. `slow_init_table_20` is the ME7.2
  20-byte `DF 8F` table. `connect.layout` in `config/units.yaml` fills
  Connect when those needles leave it empty.
  S11038 is `SLOW-0x01` ([docs/kwp-connect.md](docs/kwp-connect.md)).
- StartSlow continues when StartCommunication returns `7F 81 11`. A
  different NRC fails the connect. The P2 receive window is 150 ms.
- Stock `0x23` sampling merges neighboring RAM into blocks of at most 64
  bytes and Paces before every block. Handler `0xBE` blocks stay at 254.
- Ghidra labeled decompilation is authoritative for Connect/Session, not ME7Info
  oracle `.ecu` comments ([docs/ghidra/](docs/ghidra/)).
- `ecu` never writes `Connect=SLOW-0x00`. It may set `DoubleSlowCapable` when
  the slow table has KW1281 at `0x01` and KWP at prefer. Cluster need is
  vehicle-side; force via `--connect` / `.ecu` edit ([QUICKSTART.md](QUICKSTART.md)).
- With `Session=0x86`, `me7logger` negotiates LogSpeed (56000 -> `0x10 0x86` baud byte `0x63`), installs the embedded RAM handler (`log/logger/handler.bin`, source in `log/logger/handler/`), and samples with `0xBE`.
- There is no `--handler` override. `SafeOnly` or `--safe` keeps stock `0x23` at 10400 ([QUICKSTART.md](QUICKSTART.md)). The repository is GPLv3; see [LICENSE](LICENSE).
- An opened session sends stop communication (`0x82`) on exit (`-c 0`, `--safe`, handler). Handler restore runs first.
- The exit discards bytes already in the UART, waits for the reply, returns the port to 10400, then closes.
- A slow-init timeout sends `0x82` at 10400 and tries 56000 only when that does not answer, then retries the init, and once more if that attempt times out.
- The extra stop happens only when a retry had already opened a session. It does not fall through into double slowinit. [docs/kwp-connect.md](docs/kwp-connect.md).

## Parity

- Images: private [ecu-corpus](https://github.com/nyetlabs/ecu-corpus) submodule
  (`make corpus-bump`). Score config: `testdata/parity` (self-documented; internal only).
- Users run `me7info` on their own ORI ([QUICKSTART.md](QUICKSTART.md)).
- `XDFKIT_CORPUS` points elsewhere; `XDFKIT_REQUIRE_CORPUS=1` fails if missing.
- `me7parity --data testdata/parity` scores from shipped config.
- `make test` does not read `testdata/parity/ecu/me7info/` and does not
  require a measurement percent. The measurement test checks that every
  image uses the same stage and benchmark total.
- Definitions live in corpus JSON. Fix them there.
- `provenance.origin` `damos`/`a2l` is the reference (address miss = miss). `handmade` / unset is oracle-only; disagreements still hit under `handmade xdf disagrees`. `detected` is read and left out of both. Details: [docs/parity.md](docs/parity.md).

## Documentation

| Document | Covers |
| --- | --- |
| [AGENTS.md](AGENTS.md) | Coding agents; commit and style guide (LoC, short subjects) |
| [docs/parity.md](docs/parity.md) | `me7parity` report, corpus, and onboard marks |
| [docs/tuner-stages.md](docs/tuner-stages.md) | Tuner tier meanings (D-S) |
| [docs/layout-blocks.md](docs/layout-blocks.md) | Code-layout blocks and finder priority |
| [docs/ghidra/](docs/ghidra/) | Ghidra-backed analysis workflow (process/method) |
| [publish/README.md](publish/README.md) | Definition zip stage and upload |
| [QUICKSTART.md](QUICKSTART.md) | Steps from a stock bin and a cable |

## Version

`git describe` is the version. Commit subjects use the `cliff.toml` prefixes; see [AGENTS.md](AGENTS.md).
