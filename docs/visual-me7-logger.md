# VisualME7Logger

[VisualME7Logger](https://github.com/sbloom82/VisualME7Logger) starts
`me7logger` from the logger folder. That folder is
`Documents\VisualME7Logger\me7-logger`, a path from
**File > Set Logger Folder**, or the first command-line argument. It
runs `me7logger.exe` in that folder or in `build\`, and still accepts
`bin\ME7Logger.exe`. The cfg path is the last argument. A channel row
`name;alias; comment` is read. The GUI reads `.ecu`, `.cfg`, and CSV as
UTF-8 when the bytes are valid, otherwise Latin-1.

A fresh session, with the default connection and realtime display on,
sends:

```text
-R -o "<logs>\<cfgstem>_yyyyMMdd_HHmmss.csv" "<cfg>"
```

`<logs>` is `Documents\VisualME7Logger\logs`. `-R` writes the live
transcript and each sample row to stdout. The CSV file is the log.
Log File mode does not start the process. It opens that CSV.

No cable flag uses the first listed FTDI, CH340, or OpenPort, in the order
`me7logger usb` prints. `-p` is the COM option. `-s`, `-b`, `-t`, `-a`,
and `-1` are accepted. `-r` is accepted and ignored.

Stderr lines show in the session box with a `***` prefix. They are not
parsed. A lone `\r` status refresh rewrites that line in place. A logger
exit does not append an empty stderr line. The error dialog runs only
when the exit code is greater than 0.

Close sends an interrupt and waits up to 15 seconds. On Windows that is
Ctrl-Break, which `me7logger` treats as `os.Interrupt`. `Process.Kill`
runs only if the process is still up. The interrupt lets the logger
restore the handler and end the session.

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

## See also

- [Complete Guide on How to Take and Graph Logs](https://www.audizine.com/threads/complete-guide-on-how-to-take-and-graph-logs.479416/)
  is for the older ME7Logger GUI, not VisualME7Logger.
- [S4 Wiki logging utilities](https://s4wiki.com/wiki/Tuning#Logging_utilities)
  may be out of date.
