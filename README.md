# me7-logger

Tools for Bosch ME7 engine control units, in Go, for macOS, Linux and Windows.

| Program     | Does                                                                                                    | Reads                            | Writes                                                          |
| ----------- | ------------------------------------------------------------------------------------------------------- | -------------------------------- | --------------------------------------------------------------- |
| `me7info`   | Locates measurements and calibration maps in a flash image, and copies a map catalog onto another image | `image.bin`, a reference catalog | ME7Logger `.ecu`, TunerPro `.xdf`, WinOLS `.kp`, model JSON, Ghidra label TSV |
| `me7logger` | Samples ECU RAM over the K-line diagnostic port                                                         | cfg + generated `.ecu`           | CSV                                                             |

Neither program writes flash or EEPROM. `me7info` never opens a serial port.

`me7info place ref.json ref.bin dst.bin` writes a model JSON for the second image. A body that still matches is kept. One code pointer, found once, moves the object. Anything else is left out. The model's origin is `auto`.

## Workflow

```mermaid
flowchart LR
  ecu[(ECU flash)] -->|your flash tool| bin[image.bin]
  bin --> ecucmd["me7info ecu"]
  bin --> xdfcmd["me7info xdf"]
  ecucmd --> ecufile[image.ecu]
  xdfcmd --> xdffile["image.xdf<br/>tuner maps"]
  bin -.-> fullcmd["me7info full"]
  fullcmd -.-> full["image-full.xdf<br/>every located map"]
  bin -.-> labcmd["me7info labels"]
  labcmd -.-> labels["image.tsv<br/>Ghidra labels"]
  xdffile --> tp[TunerPro]
  full --> tp
  ecufile --> cfg["typical.cfg<br/>@Typical"]
  ecufile --> log["me7logger"]
  cfg --> log
  cable[K-line cable] --- log
  log --> csv["logs/session_….csv"]
  csv --> plot["ECUxPlot or<br/>any CSV viewer"]
```

1. Read the flash image from the ECU with a flash tool. These programs don't read flash.
2. `me7info ecu image.bin` writes `image.ecu` in the working directory (Connect, Session or SafeOnly, LogSpeed, measurements). `me7info xdf image.bin` writes `image.xdf` there. `me7info -F ecu,xdf image.bin` writes both from one scan. Nothing is written beside the bin. Use the stock bin. A 5120 mbar tune whose code is unchanged is the case for the modified bin ([QUICKSTART.md](QUICKSTART.md)).
3. Copy [examples/typical.cfg](examples/typical.cfg) into your own directory and point `ECUCharacteristics` in that copy at `image.ecu`. Leave `examples/` unchanged. With no channel lines it logs `@Typical`. The `.ecu` is the full measurement list. A cfg chooses channels (`@Boost`, or a Bosch name). `-g Fuel` adds a group for one run.
4. `me7logger typical.cfg` (first USB cable, or `--usb N` / `-p PORT`)
   writes `logs/typical_<date>_<time>.csv` until Ctrl-C (`--tag` optional; `-o` appends / `-o -` stdout).
   `Session=0x86` allows the embedded RAM handler at LogSpeed; `SafeOnly=yes` (or `--safe`) stays on stock `0x23` at 10400.

If connect fails with the generated `.ecu` (no sync / keywords), see [QUICKSTART.md](QUICKSTART.md); the engine must be stopped for a `SLOW-0x00` connect. Detail: [docs/kwp-connect.md](docs/kwp-connect.md).

Do not copy or log against files under `testdata/`. They are internal parity fixtures only and are deprecated for users. Generate from an original (ORI) bin of your own ECU, unless [QUICKSTART.md](QUICKSTART.md) says to use the modified bin.

Steps: [QUICKSTART.md](QUICKSTART.md). Sample configs: [examples/](examples/).

## What an image command does

```mermaid
flowchart TD
  bin[image.bin] --> id["Identify<br/>part number, DPP block"]
  id --> needles["Needles<br/>config/needles.yaml"]
  id --> sigs["Map signatures<br/>config/mapsigs.d/"]
  needles --> items["Measurements<br/>RAM addresses, conversions"]
  sigs --> maps["Calibration maps<br/>addresses, axes"]
  items --> ecuw[".ecu writer"] --> ecufile["image.ecu<br/>working directory"]
  maps --> xdfw["xdfkit<br/>model, .xdf writer"]
  cats["config/categories.json<br/>tuner names, categories"] --> xdfw
  xdfw --> xdf[image.xdf]
  xdfw -.-> full[image-full.xdf]
```

- Measurements are found by masked byte patterns ("needles") and a few decoded instructions, not by disassembling the whole image.
- Each Bosch map name and the bytes that locate it are a row in `config/mapsigs.d/` (a listed layout id, a needle guess, or every shard; first hit wins). A listed id keeps that block. Several guessed blocks that share one shard set load that set and leave the block empty. A RAM address other rows splice is a row in `config/signatures.yaml`.
- `me7info ecu` writes `image.ecu`. `me7info xdf` writes `image.xdf`: the maps named in `config/categories.json`, filed under its categories, plus the maps at their axis addresses. `me7info full` writes `image-full.xdf`, every located map, with the rest under `Other`. Each command writes one file. `-F ecu,xdf` writes each named format from one scan. Defaults are the working directory.
- `me7info labels` writes `image.tsv`, the `addr`, `name`, `size`, `comment` TSV for ME7 Ghidra label import: needle function entries (0x800000 plus the file offset), the `.ecu` RAM items, and each named map body and axis. A needle with several entries is `NAME_ADDR`. See [docs/ghidra/](docs/ghidra/).
- `me7info json` writes `image.json`, the full located model. `me7info kp` writes that model as `image.kp`, a WinOLS map pack.
- `me7info probe image.bin` reports what was found without writing files. With `--maps`, it also prints how many maps each XDF would hold, and any axis constant it couldn't turn into an axis-point curve.
- `--5120 auto` reads located PUMN, PUMX, and PUE. The stock conversion is the mbar scale for that cell. When the doubled value is inside 400–1200 mbar and the stock value is outside it, every mbar factor is doubled. `on` doubles them. `off` leaves them.

## How `me7logger` reads RAM

With `Session=0x86` in the `.ecu`, the default path matches ME7Logger (embedded
`log/logger/handler.bin` + LogSpeed / `0xBE`). `SafeOnly` or `--safe` is stock
`0x23` at 10400. Steps: [QUICKSTART.md](QUICKSTART.md).

- `SamplesPerSecond` in the cfg is 1 to 50, default 10; `-s` overrides it.
  Startup prints the version, that rate, and the variable count. While samples
  are coming, one status line (rate, and CPU, rpm, gear, and pedal when
  logged) rewrites when its text changes. `-q` quiets stderr except errors.
  `-c 0`, `-c 1`, and `--one` omit the status line. `perffilt_w` at 90% warns
  once. At 95% the rate halves unless `--no-throttle`.
- `-c 0` connects and writes the ident header only (no handler; CSV stays
  `10400`/`HM0`); `-1` / `-c N` stop after samples. `-a`/`--abs-time`,
  `-t`/`--time-align`, and `--no-header` adjust TIME and CSV headers.
- Typical SPS and how channel count affects rate:
  [docs/logging-rate.md](docs/logging-rate.md).
- Connect / Session / SoftContinue background:
  [docs/kwp-connect.md](docs/kwp-connect.md).
- VisualME7Logger: [docs/visual-me7-logger.md](docs/visual-me7-logger.md).
- Tactrix OpenPort 2.0: [docs/openport.md](docs/openport.md).

## Configuration

```mermaid
flowchart LR
  shipped["config/<br/>beside the executable"] --> info[me7info]
  embedded["embedded copy<br/>when config/ lacks the file"] -.-> info
```

`me7info` reads `config/` beside the executable, symlinks resolved, so a symlink in `/usr/local/bin` works: the unpacked release, `build/` after `make`, or the `make install` directory. Each file documents its fields in its header. `--core`, `--names`, `--meas`, `--map`, or `--alias` (or `ME7_*`) replaces one file. `me7logger` reads the `.ecu` and expands groups from `config/groups.yaml`. It does not write those groups back into the `.ecu`.

## Install

Release archives for macOS, Linux and Windows (amd64; arm64 for macOS and Linux) are on the [releases page](https://github.com/nyetlabs/me7-logger/releases). Unpack one and run the programs from it, or symlink them onto your `PATH`.

From source, with Go installed:

```bash
make                 # builds build/me7info and build/me7logger (.exe on Windows)
sudo make install    # /usr/local/lib/me7-logger, links in /usr/local/bin
make help            # all targets
```

Without `make`, run `build.bat` from cmd. It writes `build\me7info.exe` and `build\me7logger.exe`.

`PREFIX` moves the install (`PREFIX=/usr` gives `/usr/lib/me7-logger` and `/usr/bin`). `DESTDIR` stages it for a package. The installed `config/` is root-owned. Change a definition in a checkout and rebuild. `make uninstall` removes the install and the links that point into it.

## Development

[AGENTS.md](AGENTS.md) is for coding agents and is the commit / style guide for developers. [DEVELOPER.md](DEVELOPER.md) covers the design, the config files, the parity benchmark, and the private image corpus the tests use.

Related projects:

- [xdfkit](https://github.com/nyetlabs/xdfkit): converts map definitions between WinOLS KP, TunerPro XDF and JSON. `me7info` writes its XDF and reads the corpus definitions with it. This repo publishes the corpus map packs (`publish/`).
- [ecu-corpus](https://github.com/nyetlabs/ecu-corpus) (private): flash images and their map definitions, shared by the test suites.

## Releases

`make package` writes `dist/`. Those binaries are stripped and built with `-trimpath`. Tag `vX.Y.Z` builds each OS on that OS and publishes the archives; `-rcN` is a prerelease. Darwin archives are skipped off a Mac because USB listing links IOKit.

## Warning

Under heavy development, and history is rewritten often. Expect to `git reset --hard origin/master`. Nothing is a public contract yet: config formats, flags and output can change without notice.

`testdata/` (including leftover `testdata/parity/ecu/me7info/*.ecu`) is not a sample pack. It is for internal parity testing only and is deprecated for any other use. Run `me7info` on your own ORI bin.

## License

GNU General Public License, version 3 or any later version. See
[LICENSE](LICENSE).

The embedded RAM handler (`log/logger/handler.bin`, source in
[`log/logger/handler/`](log/logger/handler/)) is from
[me7log](https://github.com/prj/me7log), Copyright (C) 2023 prj, under
the same license.
