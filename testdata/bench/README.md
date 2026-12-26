# Bench flash images

Committed ORI bins for live K-line bench tests when `ecu-corpus` is not
available (shallow/empty submodule). Prefer `ecu-corpus/images/` when present;
`log/logger` bench tests search both.

Layout: `images/<STEM>.bin` (same stem naming as `ecu-corpus`).
Add further on-hand inventory boxes the same way.

Every prefer/fast bench run does `me7info ecu` on the matched ORI (no
committed `.ecu`). Force a bin with `ME7_BENCH_BIN=...`. Port globs include
CH340 (`cu.usbserial*`, `cu.wchusbserial*`) and OpenPort (`cu.usbmodem*`,
`ttyACM*` with USB id `0403:cc4d`). `ME7_BENCH_NO_ECHO=1` when the
adapter does not loop TX. OpenPort skips echo on its own.
`ME7_BENCH_V` is 0..3 (default 1) and prints the same `me7logger:`
trace as `-v` / `-vv` / `-vvv`.

Not a user sample pack. See [testdata/README.md](../README.md).
