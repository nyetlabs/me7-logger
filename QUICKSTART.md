# Quickstart

`me7info` reads `config/` beside the executable (symlinks resolved): unpacked
release, `build/` after `make`, or `make install` (`/usr/local/lib/me7-logger`).
A missing file uses the built-in copy. `me7logger` reads one `.ecu` and expands
groups from `config/groups.yaml`. The `.ecu` is the full measurement list.

```bash
me7info probe image.bin       # one line per needle; --maps counts XDF maps
me7info generate image.bin    # writes ecus/image.ecu, and image.xdf beside the image if maps are found
me7info generate --5120 auto image.bin   # 5120 / mbar scaling belongs here (needs the bin)
me7info generate --full-xdf image-full.xdf image.bin
me7info place ref.json ref.bin dst.bin   # model on stdout, counts on stderr
me7logger usb                 # list FTDI/CH340 cables (index type description serial)
me7logger examples/pull.cfg   # sole cable, or pass --usb N / -p <port>
me7logger -g Fuel examples/pull.cfg
me7logger --one examples/oneshot.cfg
# logs/<cfg>_<date>_<time>.csv; --tag suffix; -o overrides (append); -o - stdout
# -c 0 = connect/ident only (no handler; CSV still 10400/HM0)
# --abs-time / --align / --no-header optional
# no flash bin. The .ecu is the full list; the cfg chooses channels.
```

Always run `me7info generate` on a known-good ORI bin of your own ECU. Do not
use `testdata/` (parity only). This project does not ship `.ecu` packs.
`me7logger` never reads a flash bin; regenerate the `.ecu` when detection or
the image changes.

Half-duplex adapters echo TX onto RX; that echo is verified by default. Use
`--no-echo` when the adapter does not loop (for example separate K and L).
That is cable/host handling, not an `.ecu` field.

## Logging rate

When the `.ecu` has `Session = 0x86`, default `me7logger` matches ME7Logger:
install the embedded RAM handler (source in `log/logger/handler/`) and sample
at `.ecu` `LogSpeed` (usually 56000).

- `-b` overrides `LogSpeed` (10400 or 56000 for now).
- `--safe` skips the handler and stays on stock `0x23` at 10400.
- `SafeOnly = yes` in the `.ecu` (no Session 0x86 arm) forces the same stock
  path and prints a short warning; pass `--safe` to silence it.
- `-v` / `-vv` / `-vvv` print connect, baud, and handler-install steps on stderr.

What rates and channel counts to expect (stock vs handler, 254-byte blocks):
[docs/logging-rate.md](docs/logging-rate.md).

## Session / SafeOnly / SoftContinue

- Generate writes `Session = 0x86` when the image has a development-session arm.
- Otherwise it writes `SafeOnly = yes` (stock logging only).
- Some layouts get `SoftContinue = yes` and `SecurityAdd`: Session may NRC;
  logger retries `0x81`, unlocks level 3 (`seed+SecurityAdd`), retries `0x86`.
  Wrong key → `0x37` delay (ECUFlasher bootmode clears it). Unlock can succeed
  while stock `0x23` / `0x3D` still SNS — stay on the Session `0x86` handler
  path (or a flash that implements stock reads).
- `me7logger` uses `Session` for StartDiagnosticSession on the handler path.
- `--session` overrides the `.ecu` Session value (ECU protocol, unlike `--no-echo`).

## Connect

Generate picks a normal slow address (`SLOW-0x11` or `SLOW-0x01`) from the
image table, or from the layout when that table is not in the file. Most cars
log with that while running. Leave it alone unless connect fails. Background
(prefer shapes, SoftContinue / SA, fast target):
[docs/kwp-connect.md](docs/kwp-connect.md).

When slow init fails (no sync / no keywords), often because the instrument
cluster is on the K-line:

- Try `Connect=FAST-0x10` (or `me7info generate --connect FAST-0x10`) when the
  `.ecu` comment lists that fast target.
- Or stop the engine, use **double slowinit**, then start the engine only after
  logging has started:

```bash
me7info generate --connect SLOW-0x00 image.bin
```

Or set `Connect=SLOW-0x00` in the `.ecu`. There is no `me7logger --connect`.

Notes:

- RPM must be zero for the first `SLOW-0x00` connect; start the engine after.
- Optional `DoubleDelay` is in 100 ms units (default 12); only for `SLOW-0x00`.
- `DoubleSlowCapable = yes` is capability only, not a reason to switch Connect.
- `--session` overrides Session only, not Connect.

## Other generate options

- `image.xdf` is the tuner XDF (`config/categories.json` names plus axis-address
  maps). It names the ME7Sum slot for the image family. `--full-xdf` also writes
  every located map (rest under `Other`).
- `--5120 auto` doubles mbar factors when only the doubled conversion sits in
  400–1200 mbar (`on` / `off` force).
- `place` keeps a body that still matches on `dst.bin`. One code pointer moves
  the object; anything else is left out. `-o` names the model (`origin` `auto`).

## What to log

Start from [examples/pull.cfg](examples/pull.cfg). Point `ECUCharacteristics`
at the `.ecu` `me7info generate` wrote. That file lists every measurement.
The cfg, not the `.ecu`, chooses channels. A Bosch name logs that channel.
`@Boost` logs the group. `@Fuel` logs the wideband lambda and the narrowband
sensor voltage, and keeps whichever this ECU has. A name the `.ecu` does not
have is skipped. `-v` names a required one. A line that starts with `;` is
skipped. `[Configuration]` and `[LogVariables]` are ignored.

A cfg with no channels logs `@Typical`. `me7logger -g Fuel examples/pull.cfg`
adds `@Fuel` for that run. `-1` / `--one` takes one sample of whatever the cfg
selected (`examples/oneshot.cfg` is `@LTTrims`). `--all`, or `@All`, logs every
measurement in the `.ecu`. Some images fit in the handler address table (1024
bytes). A long measurement list does not, and the logger refuses it before
installing the handler.

`-c N` stops after samples (`-c 0` = connect/ident only, no handler install;
omit `-c` = until Ctrl-C). `SamplesPerSecond` defaults to 10; `-s` overrides
it for one run. `--abs-time`, `--align`, and `--no-header` adjust TIME and CSV
headers. See [examples/README.md](examples/README.md).
