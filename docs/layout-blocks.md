# Layout blocks

A block is a code-layout group. Membership comes from detection.
A complete grade needs a detected block, or an override when detection fails.
An image with neither gets a guessed layout and no complete grade.

The layout id is the Bosch software number, else the EPK, else the
tag-0x60 table. That id is only for the override list.

- `config/layout-guess.yaml` - needle hit sets; the primary membership path, and the filter settings for a guess
- `config/layouts.yaml` - override ids for images that fail detection
- `config/layouts-priority.yaml` - finder block order (authoritative); breaks ties between guessed blocks
- `config/mapsig-shards.yaml` - `mapsigs.d/` shards after `common.yaml`

`me7parity onboard` does not assign a layout. Detection runs first. A listed
id is used only when detection fails. Generate prints `layout: BLOCK`,
`layout: BLOCK (override)`, or `layout: BLOCK (guess, N needles off)`.

Tiers: [tuner-stages.md](tuner-stages.md). Engine codes: ecu-shape `vehicles.yaml` when a row exists.

Generate loads `common.yaml` plus the block's shards via `config.SelectMapSigsImage`, and records layout id, block, and shard filenames on `Result`.

- Blocks that share the old mid-40-24bcd finders load `family.yaml` before
  layout-specific shards.
- Needle hits that match one block: that block's shards.
- Needle hits that match 24E, 24G, and 24KS: load `family` then `24egks`,
  then assign the fine block from located `NMAXF` and `SNM16OPUW`.
- Needle hits that match two shard sets, or none: override if listed,
  else a guessed layout.
- ME7.2 / ME7.4.4 / ME7.8: `config/romsys.yaml` -> family skeleton shard
  (`me72`, `me744`, `me78`) instead of the VAG set. Interpolation still locates maps.
  `signatures` in that shard replace the VAG measurement locators.
  Defs of these families stay out of the shared storage, scale, and
  description tables. `factors` on the romsys row overrides a cell factor.

## Guessed layouts

Blocks are ranked by distance: the fewest needle names present on only one
side of the image's hits and one of the block's profiles. The closest block
is the guess. `Result.Layout` stays empty, so the tier is `-`, no `absent`
list or `connect.layout` default applies, and 24E / 24G / 24KS is not refined.

`common.yaml` runs first, then the guessed block's shards, then those of the
other blocks from closest to farthest. Each shard runs once. The ME7.2 /
ME7.4.4 / ME7.8 shards are left out.

Shards in `guess.keep` (`common`, `family`) run as written. Rows of the
other shards are filtered:

- `anchor` rows and `also` copies are dropped. Fault `code` rows stay.
- `table` rows stay only when used as an axis, so maps and `fcm_dtc` tables
  found from calibration bytes are dropped.
- A pattern has to occur once, even inside an `open` or `after` window.
- Outside the guessed block, a row is dropped when its `add` is negative or
  passes the header its axes imply by more than `guess.slack` bytes.
- The guessed block's first hit wins. A name found only in later shards is
  dropped when two of them give different addresses.
- A hit that overlaps a map already named is dropped.

## Blocks

Letter suffixes are listed only when they matter for the group. The same base
can sit in more than one block.

| Block | Engine | Images |
| --- | --- | --- |
| 22m | 2.7T (APB, AZB, AZA) | 8D0907551 (G/N=AZB; H, L, M=APB), 4B0907551 (S=AZA, T=APB) |
| 22N | 2.7T (APB) | 8D0907551 (T, AA) - identical |
| 24BCD | 1.8T (AWP, AUM, AUQ, BEA, BAM, ...) | 06A906032 (DL=ARZ, FC=AUM, HF=AWP, HJ=AUM, HN=AUQ, HS=AWP, LP=AWP, LQ=AWP, MJ=AUQ, NL=AWP, RP=BBU, TL=BJX), 8N0906018 (AL=AWP, AP=AUM, BB=BEA, BC=AUQ, BD=AWP, BH=BAM, BR=AUQ, CB=BAM, CH=AMK, CJ=BEA), 8L0906018Q, 1ML906032 |
| 24bH | 1.8T (AVJ, AWM) | 4B0906018 (CH=AVJ, CM=AWM) - split when DAMOS coverage differs from 24BCD |
| 24b0 | 1.8T (APU) 512K | 4B0906018 letterless + AL + AR + R - no DLAMTANS/TABGBTS/VMAXNB readers |
| 24E | 1.8T (AWT) | 4B0906018DC - NMAXF located; no SNM16OPUW |
| 24G | 1.8T (AWT, BFB) | 4B0906018DH, 8E0909518AA - SNM16OPUW located; no NMAXF |
| 24KS | 1.8T (AWM, AVJ, BEX) | 4B0906018DQ, 8E0909518 (AK, AQ, AS, BA), 8E0909559E - neither NMAXF nor SNM16OPUW located |
| 25A | 2.7T (BEL) | 4Z7907551 (AA, Q=BES, R, S, T) |
| 05A | 4.2 NA (BBK) | 006410010A0, 022906032DF (2.8 AYL) - 24E/24G/24KS shards plus `05a`; LDR finders do not open |
| 23g | 2.7T (ASJ, AZR) | 8D0907551 (F=ASJ; K, Q=AZR) |
| 25C | 4.2T (BCY) | 4D1907558 |
| 25E | 4.2 NA (ANK) | 4D0907559E - 25C mapsigs; no E6FD0A02/plsol; LDR finders do not open |
| X22ka | 2.7T (APB) | 8D0907551 (A, B), 4B0907551K - `result_selector_sub`; N is in 22m |
| X22kb | 2.7T | 4B0907551G - `result_selector_0`; X22ka mapsig skeleton |
| F19x6 | 1.8T | 8L0906018M - `result_selector_sub`; EPK F19x6; not X22/X22ka mapsig |
| X22i7 | 2.8 V6 NA | 3B0907551Q - `result_selector_sub`; EPK X22i7; LDR finders do not open |
| X22 | 1.8T (APH, APP) | 06A906032 (S=APH), 6K0906032 (AA, AQ), 8N0906018 (Q=APP, S) - `result_selector_sub`; LAMFAW 7.10 |
| F22 | 1.8T (ATW) | 4B0906018 (P, Q=ATW) - X22 mapsigs; split because it has the newer LAMFAW maps, KFWPLGTA, and RLSALULL |
| 24M | 2.5 NA (BPS) | 07K906032B - full-flash; own shard `24m` |
| S11038 | 2.5 NA (BPR) | 07K906032 (AA, BQ) - external EPROM; shard `s11038` |

This table is a readable view of detected blocks.
EPK does not separate blocks. The `datasets.yaml` token is calibration contents,
not code layout. Letter suffixes without `=` have no engine code in
ecu-shape `vehicles.yaml` yet. `22m` loads `family` then `22m` (emissions pack anchors).
