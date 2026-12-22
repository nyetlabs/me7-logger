# VisualME7Logger

[VisualME7Logger](https://github.com/sbloom82/VisualME7Logger) can start
`me7logger` in place of `ME7Logger.exe`. Put `me7logger` at
`bin/ME7Logger.exe` under the directory the GUI is pointed at. The cfg
path is the last argument. A channel row `name;alias; comment` is read.

A fresh session, with the default connection and realtime display on,
sends:

```text
-R -o "<cfgstem>_yyyyMMdd_HHmmss.csv" "<cfg>"
```

`-R` writes the live transcript and each sample row to stdout. The CSV
file is the log. Log File mode does not start the process. It opens
that CSV.

No cable flag uses the first listed FTDI or CH340, in the order
`me7logger usb` prints. `-p` is the COM option. `-s`, `-b`, `-t`, `-a`,
and `-1` are accepted. `-r` is accepted and ignored.

Stderr lines show in the session box with a `***` prefix. They are not
parsed. The error dialog runs only when the exit code is greater than 0.

A saved log starts with `ECU identified with following data:` and ends
the ident block on `ModelId`. `ModelId` is empty when the ECU did not
return `0x91`. `Logging with:`, `Used speed is:`, `Used mode is:`, and
`Log started at:` follow, then the three header rows.

## Known issues

- **The FTDI option is rejected.** `-f`, `-S`, `-D`, and `-L` abort
   the process. The default connection does not send them. They are
   sent only after FTDI is selected in the communication options. COM
   (`-p`) works. A GUI change can map an FTDI serial or description to
   `--usb N` from `me7logger usb`. A USB location (`-L`) has no match.

- **`Log started at:` follows the Windows locale.** The line is
   `dd.MM.yyyy HH:mm:ss.fff`, for example `17.12.2026 22:46:13.357`.
   The GUI calls `DateTime.TryParse` with no format. A month/day/year
   locale leaves the stored start time unset. The log still opens, and
   the GUI does not display that value. A GUI change can parse that
   format explicitly.

- **One empty stderr line on exit.** The GUI's stderr callback fires
   once with a null line when the process exits and appends it as an
   error. A zero exit still succeeds. A GUI change can ignore that
   null line.

## See also

- [Complete Guide on How to Take and Graph Logs](https://www.audizine.com/threads/complete-guide-on-how-to-take-and-graph-logs.479416/)
  is for the older ME7Logger GUI, not VisualME7Logger.
- [S4 Wiki logging utilities](https://s4wiki.com/wiki/Tuning#Logging_utilities)
  may be out of date.
