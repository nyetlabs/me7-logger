# KWP connect (ME7)

What `me7info ecu` puts in the `.ecu` and how `me7logger` opens the
K-line. Day-to-day steps: [QUICKSTART.md](../QUICKSTART.md). Rates:
[logging-rate.md](logging-rate.md).

## What ecu writes

| Field | Meaning |
| --- | --- |
| `Connect` | `SLOW-0x11` or `SLOW-0x01` from the image table, or from the layout when that table is absent |
| `Session = 0x86` | Development session arm present -> handler / LogSpeed path |
| `SafeOnly = yes` | No `0x86` arm -> stock `0x23` at 10400 only |
| `SoftContinue` + `SecurityAdd` | Session may NRC; logger unlocks level 3 then retries `0x86` |
| `DoubleSlowCapable` | Firmware can do cluster double-slowinit; **not** auto-`SLOW-0x00` |
| `Fast` (comment / field) | Hint for `FAST-0xNN`; runtime FAST only if you set `Connect=FAST-*` |

`ecu` never writes `Connect=SLOW-0x00`. Use `--connect` or edit the `.ecu`
when the cluster blocks normal slow/fast init (engine stopped for that first
connect).

## Prefer slow address (`kwp11` vs `kwp01`)

Images fall into two slow-table shapes (named by where KWP2000 lives):

| Shape | Typical families | Prefer Connect | Notes |
| --- | --- | --- | --- |
| `kwp11*` | many **8D0**, **06A**, **4B0** ME7.1 | `SLOW-0x11` | `0x01` is KW1281; double slowinit (`SLOW-0x00`) only on this shape |
| `kwp01*` | **8E0** ME7.5, many **4D1** / **4B0** DQ-class, **022** SoftContinue | `SLOW-0x01` | no `0x11` KWP row |

ME7.2 (`0261204790`) uses a 20-byte table row with keys `DF 8F`. `ecu` writes `SLOW-0x11`.

S11038 (07K external EPROM) has no 5-baud table in the image `ecu` reads, so `ecu` fills `SLOW-0x01` and stays on stock `0x23`.

Most cars log on the generated prefer address while running. Change Connect
only when sync/keywords fail.

Send the 5-baud address as **8N1** (or matching parity) so bit 7 stays clear;
the ECU compares all 8 bits.

The tester receive window (P2) is 150 ms. After slow init, StartCommunication
may answer `7F 81 11`; the logger continues into StartDiagnosticSession.
A different StartCommunication NRC fails the connect.

## Fast init

Standard 25 ms wake-up is widely accepted. The ECU still filters the
**physical target** in the StartCommunication frame: wrong target -> silent
timeout (no reply). The fast hint is usually `0x10` or `0x01` by
family; if prefer slow fails, try the listed `FAST-0xNN` (often `FAST-0x10`).

## SoftContinue and level-3 SecurityAccess

On SoftContinue layouts, `0x86` (and sometimes `0x85`) is gated by KWP
`0x27`. The logger requests seed mode `0x03`, sends key mode `0x04`, then
retries `0x86`.

- Key is **seed + `SecurityAdd`** (from the flash). `ecu` fills `SecurityAdd`
  when it can; the usual corpus value is **`0xA05B`**.
- Wrong key -> NRC **`0x37`** delay. Clear with a flasher **bootmode** path;
  power cycle alone often does not.
- Unlock can reach `0x86` while stock **`0x23` / `0x3D` still SNS**. Stay on
  the handler (`0xBE`) path, or use a flash that implements stock memory
  services.

Corpus note: almost every SoftContinue image carries `SecurityAdd=0xA05B`. A
rare SoftContinue hit without a usable addend has been seen on one **4B0** DA
flash - regenerate and check the `.ecu`; unlock may need a manual
`SecurityAdd` if you hit that case.

## Cluster / double slowinit

When the instrument cluster blocks prefer slow and fast:

```bash
me7info ecu --connect SLOW-0x00 image.bin
```

RPM must be zero for that first connect; start the engine after logging
starts. Optional `DoubleDelay` is in 100 ms units (default 12). Only meaningful
on `kwp11*` images.

## Leaving the session

After a successful connect the logger sends stop communication (`0x82`) on
the way out: ident (`-c 0`), stock `0x23`, and the handler path. On a fast
log it puts the KWP distributor back first, discards bytes already in the
UART, sends `0x82`, and waits for the reply before returning the port to
10400 and closing. A late `0x3D` answer is not treated as the echo. That
drop is what lets the next 5-baud init answer. Nothing in this path is
written to flash.

A slow init that times out sends `0x82` at 10400. It tries 56000 only when
10400 does not answer, then retries the init, and once more if that attempt
times out. The extra stop happens only when a retry had already opened a
session. That timeout does not continue into double slowinit.
StartCommunication while a session is still up at 10400 is
refused (`7F 81 11`); that path sends one `0x82` and retries the same
target. Cycle key power only if that retry still gets no answer.
