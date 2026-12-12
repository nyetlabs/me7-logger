# ME7 RAM logging handler (source)

Preferred source for the embedded blob
[`../handler.bin`](../handler.bin) (236 bytes). From
[me7log](https://github.com/prj/me7log).

| File | Role |
| --- | --- |
| `fastlogging_ramhandler.a66` | Upstream Keil A166 / µVision form |
| `fastlogging_ramhandler.asm` | Alfred Arnold AS (`asl`) dialect — same opcodes |
| `LICENSE` | GPLv3 (same as the repository) |

License: GNU General Public License, version 3 or any later version.
Copyright (C) 2023 prj. See [LICENSE](LICENSE) and the repository
[LICENSE](../../../LICENSE).

The checked-in `.bin` must match these sources; `logger` panics at init if
the embed is the wrong length or lacks the expected `EXTS #038h` lead-in.

## Rebuild

### Alfred Arnold AS (verified)

[`asl`](http://john.ccac.rwth-aachen.de:8000/as/) with `CPU 80C167` reproduces
`handler.bin` **byte-identical** (`cmp` clean). Needs `reg166.inc` on the
include path (typical install: `/usr/local/include/asl`).

```bash
make -C log/logger/handler check   # asl + p2bin, cmp to ../handler.bin
```

Override tools/include if needed: `ASL=`, `P2BIN=`, `ASL_INCLUDE=`
(default include dir `/usr/local/include/asl`).

Page-addressability warnings from absolute `0x7Axx` under `EXTS #038h` are
expected; they do not change the image.

### Keil C166 / µVision

Upstream `fastlogging_ramhandler.uvproj` in me7log. Still valid; not required
once AS matches.

### NefMoto Python assembler

`NefMotoOpenSource/scripts/assemble-eeprom-driver.py` is **not** a general
C166 assembler (C167 SSC and F27x XSSC EEPROM drivers only). It does not assemble this
handler.

## ECU check

AS output is the same 236 bytes as the Keil blob already exercised on
inventory **8D0** (Linux/Windows FTDI/CH340 handler path). No separate
cable run was needed for this spike (no serial device present when rebuilt).

Host install and `0xBE` plan: [`../install.go`](../install.go),
[`../fast.go`](../fast.go).
