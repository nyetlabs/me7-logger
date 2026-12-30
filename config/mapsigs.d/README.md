# mapsigs.d

Flash signature rows. `common.yaml` always runs first. Other shards are selected by the image's layout block via `config/mapsig-shards.yaml` (see [docs/layout-blocks.md](../../docs/layout-blocks.md)).

- Detection from `config/layout-guess.yaml` runs first. A `layouts.yaml` id is used only when detection fails.
- A hit set that matches two shard sets, or none, and has no override guesses the closest block. Every block's shards load, closest first, and fragile rows and conflicts are dropped ([guessed layouts](../../docs/layout-blocks.md#guessed-layouts)).
- A shared 24E / 24G / 24KS match loads that set, then the fine block comes from located `NMAXF` and `SNM16OPUW`.
- ME7.2, ME7.4.4, and ME7.8 match `config/romsys.yaml` and load only their skeleton shard (`me72.yaml`, `me744.yaml`, `me78.yaml`). `signatures` in that shard replace the VAG measurement locators.
- Generate stores the selected list on `Result.MapShards`. Within the selected set, rows run in file order then top to bottom; the first row that stores a name wins.

Shard names match layout blocks (`24bcd.yaml`, `23g.yaml`, `22m.yaml`, ...). `family.yaml` holds cross-layout finder rows (old mid-40-24bcd); the manifest runs it before layout-specific shards so shared finders still win first.

A block that needs a second file uses a layout-prefixed suffix (`24bcd-nl-lp-cb.yaml`), listed after the base in the manifest. Do not reorder rows inside a shard, and do not cut inside a pattern list or `also` group.

`22m.yaml` holds mostly that block's emissions CD/CLA anchors. `24m.yaml` is the full 24M set, including those anchors, `CWMSRCAN`, and the CAN tester codewords (16-bit words through `CDTCAT`).

```yaml
# Byte patterns that locate a calibration map, curve, or scalar in flash.
# Rows run from top to bottom. The first row that stores a name wins.
#
# pattern   Bytes that occur once. X is a wildcard nibble and [VV/MM] keeps
#           the bits under MM equal to VV (quote a pattern that starts with [).
#           {name:MID} splices a RAM address from signatures.yaml and
#           {slot:N} a call-table word from that file.
#           A list is that many rows, one per pattern, in order.
# at        Bytes from the hit to the address word. Omitted means 2.
#           It sits inside the pattern, or before the hit when negative.
# open      Find this copy first. The DB00 window around it limits pattern
#           and keeps its first hit. The copy has to occur once unless first is set.
# first     With open, keep the first copy when several exist.
# after     Search from the end of this earlier map's hit to the next DB00.
#           Not combined with open.
# from      Lowest address to search. Omitted means 0x820000 with open,
#           else the start of flash.
# single    In an open or after window, pattern has to occur once.
# absent    Skip this row when this pattern occurs in the image.
# frame     The pointer at `at` is the 6-byte segmented form.
# far       The pointer at `at` is the 4-byte segmented form.
# deref     Read this many further words at the decoded address.
# derefat   Bytes added before the first of those reads.
# dereffar  That read is the 4-byte segmented pointer.
# add       Bytes from the decoded pointer to the map body.
#           With anchor, bytes from a map this list already found.
# anchor    That earlier map. Its axis words are used unless this row sets its own.
# code      Fault code word. The address is anchor plus the path of the first
#           index word that holds it (four words a path, path 0 skipped).
# index     That earlier table of fault codes.
# count     With open, a pattern in the window whose word at byte 2 plus one is
#           the number of paths index searches.
# hdr       Keep the hit only when the byte before its cols-byte axis is cols.
#           Without cols, the pointer is a packed map header that supplies
#           add, rows, and cols (equal xbits and ybits, no add).
# slots     ESKONF: one column, one row per handler table record.
# rows      Row-axis point count, when the axes sit in front of the body.
# cols      Column-axis point count. A curve sets cols and leaves rows out.
#           rows 1 with xat keeps that axis over a guessed header in front.
# plain     Keep that count when no axis is stored in front of the body.
# xbits     Column axis-point width, 8 or 16. Omitted means 8 when cols is set.
# ybits     Row axis-point width, 8 or 16. Omitted means 8 when rows is set.
# xat, yat  Bytes from the hit to the operand of the F2 that loads that axis
#           header from RAM. May be negative.
#           The count byte at the header has to match cols or rows.
# yord      The lookup indexes the rows directly: an ordinal row axis of rows points.
# bits      Cell width the lookup reads, 8 or 16.
# table     The hit is the count byte of an axis-point table.
# xtable    Column table, by name. Its count has to match cols.
#           A lowercase helper row may locate the table through a pointer.
# ytable    Row table, by name. Its count has to match rows.
# also      More maps from the same hit. Each copies this row with its own
#           name and add, and runs right after it. The pointer is not read
#           as a packed header in front of a copy; set cols for its axes.
```
