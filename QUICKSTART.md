# Quickstart

A K-line cable (FTDI, CH340, or Tactrix OpenPort 2.0) and the stock bin for your ECU.

1. Write the logging file from the stock bin. Use your own bin.

   ```bash
   me7info ecu stock.bin
   ```

   That writes `stock.ecu` in the working directory. `me7info xdf stock.bin`
   writes `stock.xdf` there. `me7info -F ecu,xdf stock.bin` writes both.

   Run `ecu` on the modified bin when the tune is a 5120 mbar MAP and the code
   is unchanged (`me7info ecu modified.bin`). The check reads `PUE`,
   `PUMN`, and `PUMX` in that file (`--5120 auto` is the default). If that
   tune's code changed, run `me7info ecu --5120 on` on the stock bin. Map and
   measurement finds on the modified bin can be wrong.

2. Copy [examples/typical.cfg](examples/typical.cfg) into your own directory
   and set `ECUCharacteristics` in that copy to the `.ecu` you wrote. Leave
   the file under `examples/` unchanged. With no channel lines it logs
   `@Typical`. Other samples: [examples/README.md](examples/README.md).

3. From that directory, plug in the cable and log until Ctrl-C.

   ```bash
   me7logger typical.cfg
   ```

   The CSV is `logs/typical_yyyy-mm-dd_hh-mm-ss.csv`. Stderr shows the version,
   how many variables will be logged, and the target rate, then one status
   line that updates when its text changes. `-q` quiets stderr except
   errors. `-c 0`, `-c 1`, and `--one` omit the status line.
   The first listed cable is used.
   `me7logger usb` lists them (`--usb N` or `-p`). Add `--no-echo` when
   the cable does not echo TX onto RX. OpenPort skips echo on its own.
   OpenPort detail: [docs/openport.md](docs/openport.md).

If it does not connect (no sync), stop the engine and run
`me7info ecu --connect SLOW-0x00 stock.bin`. Start the engine after
logging has started. Or set `Connect=FAST-0x10` when the `.ecu` comment
lists that target.
[docs/kwp-connect.md](docs/kwp-connect.md). Rates:
[docs/logging-rate.md](docs/logging-rate.md).
VisualME7Logger: [docs/visual-me7-logger.md](docs/visual-me7-logger.md).

[Complete Guide on How to Take and Graph Logs](https://www.audizine.com/threads/complete-guide-on-how-to-take-and-graph-logs.479416/)
is for the older ME7Logger GUI, not this program.
[S4 Wiki logging utilities](https://s4wiki.com/wiki/Tuning#Logging_utilities)
may be out of date.
