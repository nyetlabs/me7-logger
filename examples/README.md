# Examples

`me7info ecu` writes the `.ecu`. That file is the full measurement list:
every located name, with its address and scale. These configs only choose
which of those channels to log. Do not comment lines out of the `.ecu`.

Names are Bosch names from the `.ecu` `[Measurements]` section. A line that
starts with `@` is a group from `config/groups.yaml`. `@Fuel` logs the wideband
lambda and the narrowband voltage, and does not include boost. A fueling plot
is `@Fuel` and `@Boost`. `@Idle` logs target rpm, trims, battery, and filtered
Kl. DFM. A missing name is skipped. `-v` names a required one.

| File | What it logs |
| --- | --- |
| `channels.cfg` | A few names. A `;` line is a channel left out. |
| `pull.cfg` | `@Boost`, `@Timing`, short-term trims, and throttle (`wdkba`). Pedal, gear, and CPU load come with `@Boost`. |
| `typical.cfg` | No channel lines, so it logs `@Typical`. A commented `SamplesPerSecond` shows the override (default 10). |
| `oneshot.cfg` | `@LTTrims`. `--one` takes one sample of that group. |

`me7logger -g Fuel examples/pull.cfg` adds `@Fuel` for that run and does not
edit the file. `--all`, or `@All`, logs every measurement. Some images fit.
A long measurement list does not: the handler address table is 1024 bytes, and
the logger refuses the list before installing the handler. Stacking every group
slows the sample rate. See [docs/logging-rate.md](../docs/logging-rate.md).

Copy a cfg out of this directory before editing it. Point `ECUCharacteristics`
in that copy at the `.ecu` you generated. This directory does not ship one.
