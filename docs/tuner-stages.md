# Tuner stages

Guidance for `testdata/parity/names/tuner.yaml` (parity scoring only; not a user sample pack - see [testdata/README.md](../testdata/README.md)).

Names are filed under the section of <https://s4wiki.com/wiki/Tuning> that tunes them. When a name appears in several sections, it goes to the lowest stage that needs it.

- `tuner.yaml` maps an axis count to Bosch names.
- `config/sets.yaml` groups forms of one map into one slot.
- An `any` set is met by any of its forms, or when every form is absent.
- A `base` set is met only by its first name. KFZWOP covers KFZWOP2; KFZWOP2 does not cover KFZWOP.
- A `both` set is met by its plain name alone, by every later form, or when all are absent.
- The report `tier` is the highest complete tier, counted up from D.
- A complete grade needs a detected layout block, or an override when detection fails.
- A tier is complete when every name outside a family is located or listed in `absent.yaml`.
- Absents and engine geometry come from that block. A romsys family listed in the `memory.yaml` geometry counts as one.
- A curve or map is located only when each listed axis is set (an ordinal axis counts, an unknown one does not) and each image axis is monotonic.
- A listed curve or map also hits as a one-cell scalar when that is the located body.
- A `turbo` name in `absent.yaml` is met on a block that is not turbo, and still misses in the maps percent.

| Stage | Tier | Scope |
| --- | --- | --- |
| 1 | D | Boost, timing, BTS, AFR, cutoffs |
| 2 | C | Injector, FPR, exhaust DTCs |
| 3- | B | Bigger turbos, LDR PID, MAP, 5120, EVAP/SAI |
| 3 | A | MAF, intake, VE, cams, ARMD, MSR/CAN |
| nicety | S | Raised NMAX and related extras |

## D

- Boost: requested boost, I limit KFLDIMX/LDIATA, KFLDRL, I-regulation adaptation, LDPBN, DPUPS.
- Timing: base maps, IAT correction, torque monitoring, knock.
- BTS and open-loop AFR: LAMBTS, LAMFAW, LAMFAWKR.
- Main cutoffs: NMAX, NMAXF, VMAXNB.
- KFZW2 is stage 1.

## C

- Injector and FPR: KRKTE, TVUB, FKKVS, KFLF, idle LTFT and idle misfires, consumption.
- Exhaust DTCs: ESKONF, rear O2, cat, EGT, secondary air, catalyst heating.
- NFSM, NLLM, and KFTARX are stage 2.

## B

- Bigger turbos: base boost and wastegate spring (KFVPDKSD, KFVPDKSE, KFMSNWDK, KFWDKMSN, WDKUGDN).
- LDR PID: LDRQ0DY, LDRQ0S, LDRQ1DY, LDRQ1ST, KFLDRQ1, KFLDRQ2, UMDYLDR.
- Underboost window: EDLDRP, SDLDRL, TDLDRA, NDLDRAPU.
- MAP sensor limit: LDEIAP, TLDIAPN, DSLOFS. 5120 ambient check: PUE, PUMN, PUMX.
- EVAP/SAI deletes: CDTES, CDLDP, CDHSV, CLASLV, CDSLVE, and the rest of that set.
- Exhaust change stays on KFLDIMX/KFLDRL (stage 1). Absents need trusted-def omit or CWGC miss (see `absent.yaml`).

## A

- MAF scaling: MLHFM, MLOFS, MLMAX, KFMLDMX, KFKHFM.
- VE model and cams: KFPBRK, KFPBRKNW, KFPRG, KFURL, KFNW, KFNWWL.
- ARMD: KFDMDADP, KFDMDARO, KIFZGHG. MSR/CAN: CWMSRCAN.

## S

- Raised-NMAX path: NMAXOG, VNMX, TMOTNMX, TNMXH, ITNMXH, DNMAXH, CWDNMAX.
- Left-foot braking, ASR, launch control, wheel speed, larger displacement.
- Boost codes left stock: KFDLULS, TULV1, LDORXN, KFLDRXO, KFVPDKLD, KFTARXZK.
- NLL2M, WFRL, and the KFMIZU maps are niceties.
