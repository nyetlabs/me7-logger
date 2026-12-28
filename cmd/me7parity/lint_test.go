package main

import (
	"strings"
	"testing"

	"go.nyet.org/xdfkit/api"
	"go.nyet.org/xdfkit/lint"
	"go.nyet.org/xdfkit/model"
)

func TestLintLines(t *testing.T) {
	got := lintLines(true, "stem", []lint.Finding{{
		Rule: "XR01", ID: "XR01@0x100:4", Message: "all values identical: wrong address or size",
	}})
	want := "  XR01 XR01@0x100:4  all values identical: wrong address or size\n"
	if got != want {
		t.Fatalf("%q", got)
	}
	got = lintLines(true, "stem", []lint.Finding{
		{Rule: "RC01", ID: "RC01@0x10:2", Message: "odd", Cause: "shape"},
		{Rule: "XR01", ID: "XR01@0x20:4", Message: "same"},
		{Rule: "RC02", ID: "RC02@0x30:2", Message: "start", Cause: "record-start"},
	})
	want = "  shape\n  RC01 RC01@0x10:2  odd\n  record-start\n  RC02 RC02@0x30:2  start\n  XR01 XR01@0x20:4  same\n"
	if got != want {
		t.Fatalf("%q", got)
	}
	got = lintLines(true, "stem", []lint.Finding{{
		Rule: "DS03", ID: "DS03@0x20:4", Message: "monotonic only with the opposite signedness",
		Maps: []lint.AxisRef{{Key: "KFDMDARO", Axis: "x"}},
	}})
	if !strings.Contains(got, "KFDMDARO x") {
		t.Fatalf("%q", got)
	}
}

func TestLintFinding(t *testing.T) {
	img := make([]byte, 0x120)
	copy(img, []byte("40/1/ME7.1/5/6005.01//22m/DstC2o/011200/"))
	copy(img[0x100:], []byte{5, 5, 5, 5})
	def := []byte(`{"schema":"xdfkit-model/1","provenance":{"format":"kp","origin":"damos"},"objects":[{
		"id":"CONST","key":"CONST","shape":"1d","address":"0x200","rows":1,"cols":4,
		"data":{"bits":8},
		"x":{"source":"image","stored":"absolute","address":"0x100","data":{"bits":8}}
	}]}`)
	rep, err := api.Lint(def, api.LintRequest{Image: img})
	if err != nil {
		t.Fatal(err)
	}
	text := lintLines(true, "stem", rep.Findings)
	if !strings.Contains(text, "XR01") || !strings.Contains(text, "XR01@0x100:4") {
		t.Fatalf("%q", text)
	}
	if lintHold(rep.Findings, false) != "" {
		t.Fatalf("XR01 blocked: %s", lintHold(rep.Findings, false))
	}
}

func TestLintHold(t *testing.T) {
	if got := lintHold([]lint.Finding{{Rule: "DS03"}, {Rule: "DS01"}, {Rule: "XR01"}}, false); got != "lint DS01 DS03" {
		t.Fatalf("%q", got)
	}
	overlap := []lint.Finding{{Rule: "MP02"}, {Rule: "DS01"}}
	if got := lintHold(overlap, false); got != "lint DS01" {
		t.Fatalf("detected %q", got)
	}
	if got := lintHold(overlap, true); got != "lint DS01 MP02" {
		t.Fatalf("handmade %q", got)
	}
	img := make([]byte, 0x40)
	copy(img, []byte("40/1/ME7.1/5/6005.01//22m/DstC2o/011200/"))
	copy(img[0x20:], []byte{0x52, 0xF8, 0xB8, 0xFE, 0x48, 0x01, 0x33, 0x03})
	addr := model.Addr(0x20)
	m := &model.Model{
		Schema:     model.SchemaID,
		Provenance: &model.Provenance{Format: "image", Origin: "detected", SHA256: strings.Repeat("ab", 32)},
		Objects: []*model.Object{{
			Key: "KFDMDARO", ID: "KFDMDARO", Shape: "1d", Address: 0x10,
			Rows: 1, Cols: 4, Data: model.Data{Bits: 8},
			X: &model.Axis{
				Source: "image", Stored: "absolute", Address: &addr,
				Data: &model.Data{Bits: 16, Endian: "little"},
			},
		}},
	}
	findings, err := lintModel(m, img)
	if err != nil {
		t.Fatal(err)
	}
	if got := lintHold(findings, false); got != "lint DS03" {
		t.Fatalf("%s %#v", got, findings)
	}
	if !strings.Contains(lintLines(true, "stem", findings), "KFDMDARO") {
		t.Fatalf("%q", lintLines(true, "stem", findings))
	}
}

func TestHandmadeOverlap(t *testing.T) {
	kept := &model.Object{Key: "KFZWOP", ID: "KFZWOP", Address: 0x100, Rows: 1, Cols: 4, Data: model.Data{Bits: 8}}
	moved := &model.Object{Key: "KFZWOP2", ID: "KFZWOP2", Address: 0x110, Rows: 1, Cols: 4, Data: model.Data{Bits: 8}}
	prev := &model.Model{Objects: []*model.Object{kept, moved}}
	loc := &model.Model{Objects: []*model.Object{
		{Key: "KFZWOP2", ID: "KFZWOP2", Address: 0x100, Rows: 1, Cols: 4, Data: model.Data{Bits: 8}},
		{Key: "CDHSHE", ID: "CDHSHE", Address: 0x102, Rows: 1, Cols: 1, Data: model.Data{Bits: 8}},
		{Key: "TEMIN", ID: "TEMIN", Address: 0x120, Rows: 1, Cols: 2, Data: model.Data{Bits: 8}},
	}}
	got := applyMoves(prev, loc, []coverNote{
		{op: "disagrees", key: "KFZWOP2", have: []model.Addr{0x100}},
		{op: "added", key: "CDHSHE"},
		{op: "added", key: "TEMIN"},
	})
	if addrOf(got, "KFZWOP2") != 0x110 {
		t.Fatalf("move landed on KFZWOP: %#v", got.Objects)
	}
	if addrOf(got, "CDHSHE") != 0 {
		t.Fatal("added CDHSHE over KFZWOP")
	}
	if addrOf(got, "TEMIN") != 0x120 {
		t.Fatal("clear add missing")
	}
	if moves, added := keptDelta(prev, got); moves != 0 || added != 1 {
		t.Fatalf("kept delta %d %d", moves, added)
	}
	overlap := applyMoves(prev, &model.Model{Objects: []*model.Object{
		{Key: "CDHSHE", ID: "CDHSHE", Address: 0x102, Rows: 1, Cols: 1, Data: model.Data{Bits: 8}},
	}}, []coverNote{{op: "added", key: "CDHSHE"}})
	if moves, added := keptDelta(prev, overlap); moves != 0 || added != 0 {
		t.Fatalf("overlap delta %d %d", moves, added)
	}

	eskonf := &model.Object{Key: "ESKONF", ID: "ESKONF", Address: 0x200, Rows: 5, Cols: 1, Data: model.Data{Bits: 8}}
	next := &model.Object{Key: "DZUPHL", ID: "DZUPHL", Address: 0x205, Rows: 1, Cols: 1, Data: model.Data{Bits: 8}}
	out := &model.Model{Objects: []*model.Object{eskonf, next}}
	relayout(out, &model.Model{Objects: []*model.Object{
		{Key: "ESKONF", ID: "ESKONF", Address: 0x200, Rows: 13, Cols: 1, Data: model.Data{Bits: 8}},
	}})
	if eskonf.Rows != 5 {
		t.Fatalf("ESKONF grew to %d", eskonf.Rows)
	}
}

func addrOf(m *model.Model, key string) model.Addr {
	for _, o := range m.Objects {
		if objKey(o) == key {
			return o.Address
		}
	}
	return 0
}
