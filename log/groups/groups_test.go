package groups

import (
	"strings"
	"testing"
)

func TestLogGroups(t *testing.T) {
	g, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	fuel := names(g, "Fuel")
	if !strings.Contains(fuel, "nmot_w") || !strings.Contains(fuel, "mshfm_w") || !strings.Contains(fuel, "fr_w") || !strings.Contains(fuel, "lamsoni_w") || !strings.Contains(fuel, "usvk") {
		t.Fatalf("Fuel %s", fuel)
	}
	lt := names(g, "LTTrims")
	if strings.Contains(lt, "fr_w") || !strings.Contains(lt, "fra_w") || !strings.Contains(lt, "frau_w") {
		t.Fatalf("LTTrims %s", lt)
	}
	if strings.Contains(names(g, "LTFT"), "frau_w") || !strings.Contains(names(g, "LTFT"), "fra_w") {
		t.Fatalf("LTFT %s", names(g, "LTFT"))
	}
	st := names(g, "STTrims")
	if !strings.Contains(st, "fr_w") || !strings.Contains(st, "frm_w") || strings.Contains(st, "fra_w") {
		t.Fatalf("STTrims %s", st)
	}
	if strings.Contains(names(g, "STFT"), "frm_w") || !strings.Contains(names(g, "STFT"), "fr_w") {
		t.Fatalf("STFT %s", names(g, "STFT"))
	}
	typical := names(g, "Typical")
	if !strings.Contains(typical, "dmar_w") || !strings.Contains(typical, "miistoar_w") || strings.Contains(typical, "rkrn_w_0") {
		t.Fatalf("Typical %s", typical)
	}
	if !g.Quiet["Typical"] || !g.Every["All"] {
		t.Fatalf("quiet %v every %v", g.Quiet, g.Every)
	}
	if !optional(g, "Fuel", "te2_w") || optional(g, "Fuel", "te_w") {
		t.Fatal("te2_w")
	}
	if !optional(g, "Fuel", "lamsoni_w") || !optional(g, "Fuel", "usvk") || !optional(g, "Fuel", "usvk2") {
		t.Fatal("lambda sensors")
	}
	torque := names(g, "Torque")
	for _, n := range []string{"mifa_w", "misolv_w", "mimax_w", "mibas_w", "miszul_w", "mizsolv_w"} {
		if !strings.Contains(torque, n) {
			t.Fatalf("Torque %s missing %s", torque, n)
		}
	}
	if optional(g, "Torque", "mifa_w") || !optional(g, "Torque", "mibas_w") {
		t.Fatal("torque optional")
	}
	if !optional(g, "Timing", "wkr_4") || optional(g, "Timing", "wkr_0") {
		t.Fatal("wkr")
	}
	if !optional(g, "LTTrims", "fra2_w") || optional(g, "LTTrims", "fra_w") {
		t.Fatal("fra2")
	}
	for _, group := range []string{"MAF", "Fuel", "IAT", "Idle", "Boost", "SimBoost", "Timing", "Torque", "ARMD"} {
		s := names(g, group)
		for _, n := range []string{"wped_w", "gangi", "perffilt_w"} {
			if !strings.Contains(s, n) {
				t.Fatalf("%s %s missing %s", group, s, n)
			}
		}
	}
	for _, group := range []string{"LTTrims", "LTFT", "STTrims", "STFT"} {
		s := names(g, group)
		for _, n := range []string{"wped_w", "gangi", "perffilt_w"} {
			if strings.Contains(s, n) {
				t.Fatalf("%s has %s", group, n)
			}
		}
	}
	armd := names(g, "ARMD")
	if !strings.Contains(armd, "B_ar") || !strings.Contains(armd, "dmar_w") || !strings.Contains(armd, "out_KFDMDARO_w") {
		t.Fatalf("ARMD %s", armd)
	}
	if optional(g, "ARMD", "B_ar") || optional(g, "ARMD", "dmar_w") || !optional(g, "ARMD", "fdar") || !optional(g, "ARMD", "out_KFDMDAROS_w") {
		t.Fatal("ARMD optional")
	}
	idle := names(g, "Idle")
	if !strings.Contains(idle, "nsol") || !strings.Contains(idle, "B_ll") || !strings.Contains(idle, "ub") || !strings.Contains(idle, "wub") || !strings.Contains(idle, "kldfpwm") || !strings.Contains(idle, "fra_w") || !strings.Contains(idle, "fr_w") {
		t.Fatalf("Idle %s", idle)
	}
	if optional(g, "Idle", "ub") || optional(g, "Idle", "nsol") || !optional(g, "Idle", "kldfpwm") || !optional(g, "Idle", "fr2_w") {
		t.Fatal("Idle optional")
	}
	if !strings.Contains(names(g, "MAF"), "rl_w") || !strings.Contains(names(g, "Fuel"), "ti_b1") || !strings.Contains(names(g, "Fuel"), "lamfa_w") || !strings.Contains(names(g, "Timing"), "zwist") {
		t.Fatal("category")
	}
	if !optional(g, "Fuel", "ti_b2") || optional(g, "Fuel", "ti_b1") || !optional(g, "Boost", "ldrlts_w") || !optional(g, "Boost", "ldrdtv") || optional(g, "Boost", "rlsol_w") {
		t.Fatal("category optional")
	}
	if len(g.Watch) != 1 || g.Watch[0].Name != "perffilt_w" || g.Watch[0].Warn != 90 || g.Watch[0].Slow != 95 {
		t.Fatalf("watch %+v", g.Watch)
	}
}

func names(g Groups, group string) string {
	var b strings.Builder
	for _, m := range g.By[group] {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(m.Name)
	}
	return b.String()
}

func optional(g Groups, group, name string) bool {
	for _, m := range g.By[group] {
		if m.Name == name {
			return m.Optional
		}
	}
	return false
}
