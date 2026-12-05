# ME7 RAM logging handler (source)

Preferred source for the embedded blob
[`../handler.bin`](../handler.bin) (236 bytes). From
[me7log](https://github.com/prj/me7log) `fastlogging_ramhandler.a66`.

License: **BSD 2-Clause** — [LICENSE](LICENSE). Same terms as upstream; this
tree does not relicense the handler as GPL. (BSD-2 remains compatible if the
rest of the repository later moves to GPLv3.)

The checked-in `.bin` must match this assembly; `logger` panics at init if
the embed is the wrong length or lacks the expected `EXTS #038h` lead-in.

## Rebuild

Keil C166 / µVision (upstream `fastlogging_ramhandler.uvproj`). After
assembling, replace `../handler.bin` and confirm `cmp` /
`go test ./log/logger/`.

Host install and `0xBE` plan: [`../install.go`](../install.go),
[`../fast.go`](../fast.go).
