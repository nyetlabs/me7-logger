# Ghidra-backed analysis

Mapsig, Connect, and Session work is checked against **labeled decompilation**,
not ME7Info oracle Connect comments or binutils disassembly.

## Why

- `testdata/` `.ecu` files are measurement oracles; Connect lines are not protocol
  ground truth.
- Saved C (stem, address, Bosch name, finder) plus stem notes avoid re-probing.
- Pattern/twin tools choose a candidate; the decompile confirms before a mapsig
  or needle row is kept.

## Artifacts

| Artifact | Role |
| --- | --- |
| `me7info generate --labels` TSV | RAM and map labels imported before closing a map |
| Saved decompilation (one address per file) | Authoritative read; do not re-decompile that address |
| Stem notes | `function` / `rejected` / `donor` lines that would otherwise be re-probed |

User-facing Session/Connect: [QUICKSTART.md](../../QUICKSTART.md),
[DEVELOPER.md](../../DEVELOPER.md) Logging. Process: [workflow.md](workflow.md).
Method: [method.md](method.md). Agent guide: [AGENTS.md](../../AGENTS.md).

Image-specific Ghidra audits and open protocol notes stay in
[plans/](../../plans/) (e.g. `plans/logger/`). Do not grow a second product
guide here. Checkout paths for the toolkit live in local agent rules / `plans/`.
Ephemeral layout scores stay in `plans/rules/` and family cursor rules.
