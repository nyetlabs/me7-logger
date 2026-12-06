# Examples

`me7info generate` writes the `.ecu`. That file is the full measurement list:
every located name, with its address and scale. These configs only choose
which of those channels to log. Do not comment lines out of the `.ecu`.

Names are Bosch names from the `.ecu` `[Measurements]` section. A line that
starts with `@` is a group from `config/groups.yaml`. `@Fuel` logs the wideband
lambda and the narrowband voltage, and does not include boost. A fueling plot
is `@Fuel` and `@Boost`. A missing name is skipped. `-v` names a required one.

| File | What it logs |
| --- | --- |
| `channels.cfg` | A few names. A `;` line is a channel left out. |
| `pull.cfg` | `@Boost`, `@Timing`, short-term trims, and the pedal, throttle, and gear filters. |
| `oneshot.cfg` | No channel lines, so it logs `@Typical`. `--one` logs `@LTTrims` once. `--all` logs every measurement. |

`me7logger -g Fuel examples/pull.cfg` adds `@Fuel` for that run and does not
edit the file. Stacking every group slows the sample rate. See
[docs/logging-rate.md](../docs/logging-rate.md).

Point `ECUCharacteristics` at the `.ecu` you generated. This directory does not
ship one.
