# Layout blocks

A block is a code-layout group. Membership is whatever `config/layouts.yaml`
lists. The layout id is the Bosch software number, else the EPK, else the
tag-0x60 table.

- `config/layouts.yaml` - images by block (SW number or EPK); comment on each id
  is the ECU part number
- `config/layouts-priority.yaml` - finder block order (authoritative)
- `config/mapsig-shards.yaml` - `mapsigs.d/` shards after `common.yaml`
- `config/layout-guess.yaml` - needle hit sets for an id that is not listed

`me7parity onboard` does not assign a layout. A listed id stays the override. An unlisted id is matched against `layout-guess.yaml`. A parity image may stay unlisted until a block is assigned.

Tiers: [tuner-stages.md](tuner-stages.md). Engine codes: ecu-shape `vehicles.yaml` when a row exists.

Generate loads `common.yaml` plus the block's shards via `config.SelectMapSigsImage`, and records layout id, block, and shard filenames on `Result`.

- Blocks that share the old mid-40-24bcd finders load `family.yaml` before
  layout-specific shards.
- Listed layout id: that block's shards.
- Unlisted id whose needle hits match one shard set: that set.
  The block is set only when one block matches.
- Unlisted id whose needle hits match two shard sets, or none:
  every shard (`common` first).
- ME7.2 / ME7.4.4 / ME7.8: `config/romsys.yaml` -> family skeleton shard
  (`me72`, `me744`, `me78`) instead of the VAG set. Interpolation still locates maps.

## Blocks

Letter suffixes are listed only when they matter for the group. The same base
can sit in more than one block.

| Block | Engine | Images |
| --- | --- | --- |
| 22m | 2.7T (APB, AZB, AZA) | 8D0907551 (G/N=AZB; H, L, M=APB), 4B0907551 (S=AZA, T=APB) |
| 22N | 2.7T (APB) | 8D0907551 (T, AA) - identical |
| 24BCD | 1.8T (AWP, AUM, AUQ, BEA, BAM) | 06A906032 (DL, FC, HF=AWP, HJ=AUM, HN=AUQ, HS=AWP, LP=AWP, LQ=AWP, NL=AWP, RP, TL), 8N0906018 (AL=AWP, BB=BEA, BC, BD, BH, CB=BAM, CH, CJ=BEA, Q), 8L0906018Q, 1ML906032 |
| 24bH | 1.8T (AVJ, AWM) | 4B0906018 (CH=AVJ, CM=AWM) - split when DAMOS coverage differs from 24BCD |
| 24b0 | 1.8T (APU) 512K | 4B0906018 letterless + AL + AR + R - no DLAMTANS/TABGBTS/VMAXNB readers |
| 24E | 1.8T (AWT) | 4B0906018DC - NMAXF in DAMOS; no SNM16OPUW |
| 24G | 1.8T (AWT, BFB) | 4B0906018DH, 8E0909518AA - SNM16OPUW in DAMOS/generate; no NMAXF |
| 24KS | 1.8T (AWM, AVJ, BEX) | 4B0906018DQ, 8E0909518 (AK, AQ, AS, BA), 8E0909559E - neither NMAXF nor SNM16OPUW in DAMOS |
| 25A | 2.7T (BEL) | 4Z7907551 (AA, Q, R, S, T) |
| 05A | 4.2 NA | 006410010A0, 022906032DF - same needles as 24E/24G/24KS; LDR finders do not open |
| 23g | 2.7T (ASJ, AZR) | 8D0907551 (F=ASJ; K, Q=AZR) |
| 25C | 4.2T (BCY) | 4D1907558 |
| 25E | 4.2T (BCY) | 4D0907559E - no E6FD0A02/plsol; LDR finders do not open |
| X22ka | 2.7T (AZB) | 8D0907551 (A, B) - `result_selector_sub`; N is in 22m |
| F19x6 | 1.8T | 8L0906018M - `result_selector_sub`; EPK F19x6; not X22/X22ka mapsig |
| X22i7 | 2.8 V6 NA | 3B0907551Q - `result_selector_sub`; EPK X22i7; LDR finders do not open |
| X22 | 1.8T (APH) | 06A906032 (S=APH), 4B0906018 (P, Q), 6K0906032AA - `result_selector_sub` |
| 24M | 2.5 NA (BPS) | 07K906032B - full-flash; shard `24m` (emissions CD/CLA, CWMSRCAN, CAN tester codewords) |
| S11038 | 2.5 NA (BPR) | 07K906032 (AA, BQ) - external EPROM; shard `s11038` |

This table is a readable view of `layouts.yaml`. An unlisted id is
guessed from needle hits.
EPK does not separate blocks. The `datasets.yaml` token is calibration contents,
not code layout. Letter suffixes without `=` have no engine code in
ecu-shape `vehicles.yaml` yet. `22m` loads `family` then `22m` (emissions pack anchors).
