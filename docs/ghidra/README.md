# Ghidra-backed analysis

Mapsig, Connect, and Session work is checked against **labeled decompilation**,
not ME7Info oracle Connect comments or binutils disassembly.

## Why

- `testdata/` `.ecu` files are leftover ME7Info exports, not the measurement
  mark. Connect lines are not protocol ground truth.
- Saved C (stem, address, Bosch name, finder) plus stem notes avoid re-probing.
- Pattern/twin tools choose a candidate; the decompile confirms before a mapsig
  or needle row is kept.

## Artifacts

| Artifact | Role |
| --- | --- |
| `me7info generate --labels` TSV | Function entries, RAM, and maps. `me7info function` and `me7info caller` are entries |
| Saved decompilation (one address per file) | Authoritative read; do not re-decompile that address |
| Stem notes | `function` / `rejected` / `donor` lines that would otherwise be re-probed |

User-facing Session/Connect: [kwp-connect.md](../kwp-connect.md).
Steps: [QUICKSTART.md](../../QUICKSTART.md). Process: [workflow.md](workflow.md).
Method: [method.md](method.md). Agent guide: [AGENTS.md](../../AGENTS.md).

Do not grow a second product guide here. Image-specific audits and ephemeral
layout scores stay out of this tree (local agent notes only).
