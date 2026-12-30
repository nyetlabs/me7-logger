# Logging rate and channel count

`me7logger` on a typical FTDI, CH340, or OpenPort 2.0 K-line cable should hit the rates below.
Numbers are from live benches on ME7 boxes with a handful of common RAM words;
your achieved rate depends on how many bytes you pull and how scattered they are.

## Two paths

| Path | When | Baud | Typical sustained rate |
| --- | --- | --- | --- |
| Stock `0x23` | `SafeOnly`, `--safe`, or Session 0x86 refused | 10400 | about **2-5 samples/s** for a few variables |
| RAM handler (`0xBE`) | `.ecu` has `Session = 0x86` (default) | LogSpeed, usually **56000** | about **20 samples/s** easily for a modest set |

`SamplesPerSecond` in the cfg (or `-s`) is a scheduler target from 1 to 50.
Startup prints the version, that target, and the variable count. While
samples are coming, stderr rewrites one status line when its text changes:
samples in the last second, the target, and CPU, rpm, gear, and pedal when
those columns are logged. CPU is a whole percent. `-q` quiets stderr
except errors. `-c 0`, `-c 1`, and `--one` omit the status line. If each
sample costs more wall time than `1/SPS`, the log falls behind and TIME gaps
grow. The logger does not drop the request mid-flight.

When the log includes `perffilt_w` (filtered ECU CPU load; a running group
and `@Typical` include it, a trim group does not), a sample at 90% prints one
warning. At 95% the target halves, then again after 2 seconds if it is still
there, down to 1 sample per second. The rate does not climb back.
`--no-throttle` skips the cut. The 90% warning prints unless `-q`. The CSV header
keeps the rate you asked for. ECUxPlot times rows from the TIME column.

Stock at 10400: two nearby words can reach ~4-5 sps; three typical words on
the boxes we measured sat near ~2.8 sps. Neither holds a target of 10 sps.
Prefer the handler path when the image supports Session 0x86.

## How many variables

There is no fixed "max N names" in the CLI. The limit is **bytes per sample**
and **how many K-line round trips** those bytes need.

- Neighboring or overlapping RAM is merged into one block: up to **64 bytes**
  on stock `0x23`, and up to **254 bytes** per handler response.
- Each block (stock `0x23`) or each handler request (`0xBE`) is one exchange,
  with a short gap between exchanges, including before the first stock block.
- On the handler path, scattered words stay in that one request until the
  data bytes pass 254. `me7logger` then warns on stderr: a second request
  will not hold about 20 samples/s. Stock `0x23` uses one exchange per block.
- Those address lists are stored at `0x387C00`-`0x387FFF` (1024 bytes). Each
  scattered channel costs 4 bytes there. A list that does not fit is refused
  before the handler is installed; the error says what percent of the list
  fits. Neighboring channels share one entry, so a tight cluster is much
  smaller than the same number of scattered names.
- A tight cluster of words can be dozens of channels in one or two exchanges.

Rough guide for planning a cfg:

| Goal | Prefer |
| --- | --- |
| Street / high SPS (10-20+) | Handler path; keep the list small or clustered |
| Stock / SafeOnly only | Few variables; expect ~2-5 sps |
| `--all` / `@All` | Some images fit. A long measurement list does not: the handler refuses an address table above 1024 bytes. `--safe` still uses stock `0x23` |

Wideband on a second serial port (if added later) does not use K-line bandwidth.

## Checking your setup

- `-v` prints mode and baud after connect.
- TIME column: relative seconds by default; growing gaps mean the target SPS
  is too high for this list/path.
- `-c 0` connects and writes the ident header only (cable / `.ecu` smoke). It
  does not install the RAM handler, so the CSV still labels `10400` / `HM0`
  even when `.ecu` has `Session = 0x86`. The session is closed with `0x82`.

### Cable / jitter

FTDI, CH340, and OpenPort 2.0 cables all work for logging. Sustained sps is about the
same on a short list; sample-to-sample jitter differs more. OpenPort detail:
[openport.md](openport.md).

- FTDI VCP often defaults to a **16 ms** latency timer. That shows up as TIME
  gap jitter (on the order of the timer). Lowering it (for example to **2 ms**)
  in the OS driver settings matches the tighter benches. `me7logger` does not
  set the timer.
- CH340 usually has no latency-timer knob; out of the box it can look as tight
  as an FTDI already set to 2 ms. Some CH340 adapters need `--no-echo`.
- No cable is preferred. FTDI's larger RX FIFO is not used for bigger
  writes: host write chunks stay capped so the echo fits (same idea as
  ME7Logger). OpenPort does not echo TX.

Re-measure on hardware: `ME7_BENCH=1 go test ./log/logger/ -run TestBenchRate`
(optional `ME7_BENCH_BIN`; `ME7_BENCH_V` is 0..3, default 1, same as `-v`).
Developer notes: [DEVELOPER.md](../DEVELOPER.md).
