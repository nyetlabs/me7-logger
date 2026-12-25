package parity

import (
	"strings"
	"testing"

	"go.nyet.org/xdfkit/canon"
	"go.nyet.org/xdfkit/model"
)

func TestGradePackedUsesDef(t *testing.T) {
	def := packedModel(t, "handmade", &model.Object{
		ID: "KRKTE", Shape: "value", Address: 0, Data: model.Data{Bits: 8},
	})
	img := []byte{0x10}
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: img, Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "img.bin" || got[0].Tier != "-" || !got[0].NoDef {
		t.Fatalf("row %+v", got)
	}
	if got[0].Confidence.Scored || got[0].Confidence.Grade() != "-" {
		t.Fatalf("confidence %s", got[0].Confidence.Grade())
	}
	if got[0].ConcernGrade() != "0/1" {
		t.Fatalf("concerns %s", got[0].ConcernGrade())
	}
	if got[0].ConcernTitle() != "shape: KRKTE" {
		t.Fatalf("title %q", got[0].ConcernTitle())
	}
}

func TestGradePackedOracleHasNoStar(t *testing.T) {
	def := packedModel(t, "damos", &model.Object{
		ID: "KRKTE", Shape: "value", Address: 0, Data: model.Data{Bits: 8},
	})
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: []byte{0x10}, Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].NoDef {
		t.Fatalf("row %+v", got)
	}
}

func TestGradePackedKeepsDuplicate(t *testing.T) {
	def := packedModel(t, "handmade",
		&model.Object{ID: "KRKTE", Shape: "value", Address: 0, Data: model.Data{Bits: 8}},
		&model.Object{ID: "KRKTE 16", Shape: "value", Address: 1, Data: model.Data{Bits: 8}},
	)
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: []byte{0x10, 0x20}, Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Confidence.Scored || got[0].Confidence.Grade() != "-" {
		t.Fatalf("confidence %s", got[0].Confidence.Grade())
	}
	if got[0].ConcernGrade() != "0/1" {
		t.Fatalf("concerns %s", got[0].ConcernGrade())
	}
}

func TestGradePackedCountsConstantCurve(t *testing.T) {
	def := packedModel(t, "handmade", &model.Object{
		ID: "LDPBN", Shape: "value", Address: 0, Rows: 1, Cols: 1, Data: model.Data{Bits: 8},
	})
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: []byte{0x10}, Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Confidence.Scored || got[0].Confidence.Grade() != "-" {
		t.Fatalf("confidence %s", got[0].Confidence.Grade())
	}
	if got[0].ConcernGrade() != "0/1" {
		t.Fatalf("concerns %s", got[0].ConcernGrade())
	}
}

func TestGradePackedCountsOrdinalAxis(t *testing.T) {
	def := packedModel(t, "damos", &model.Object{
		ID: "LAMFA", Shape: "2d", Address: 0, Rows: 2, Cols: 2, Data: model.Data{Bits: 8},
		X: &model.Axis{Source: "ordinal"}, Y: &model.Axis{Source: "ordinal"},
	})
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: []byte{1, 2, 3, 4}, Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got[0].ConfByName["LAMFA"]; !ok {
		t.Fatalf("LAMFA not scored: %+v", got[0].ConfByName)
	}
	if got[0].Confidence.Scored || got[0].Confidence.Grade() != "-" {
		t.Fatalf("confidence %s", got[0].Confidence.Grade())
	}
	if got[0].ConcernGrade() != "0/1" {
		t.Fatalf("concerns %s", got[0].ConcernGrade())
	}
}

func TestGradePackedSkipsMapWithoutAxis(t *testing.T) {
	def := packedModel(t, "detected", &model.Object{
		ID: "LAMFA", Shape: "2d", Address: 0, Rows: 2, Cols: 2, Data: model.Data{Bits: 8},
	})
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: make([]byte, 8), Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Confidence.Scored {
		t.Fatalf("confidence %s", got[0].Confidence.Grade())
	}
	if got[0].ConcernGrade() != "1/1" {
		t.Fatalf("concerns %s", got[0].ConcernGrade())
	}
}

func TestGradePackedZeroBody(t *testing.T) {
	def := packedModel(t, "handmade", &model.Object{
		ID: "LAMFA", Shape: "2d", Address: 0, Rows: 2, Cols: 2, Data: model.Data{Bits: 8},
		X: &model.Axis{Source: "ordinal"}, Y: &model.Axis{Source: "ordinal"},
		Value: model.Value{Conversion: model.Conversion{Factor: 0.75}, Units: "%"},
	})
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: make([]byte, 8), Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ConcernGrade() != "0/1" {
		t.Fatalf("concerns %s", got[0].ConcernGrade())
	}
	if got[0].ConcernTitle() != "shape: LAMFA" {
		t.Fatalf("title %q", got[0].ConcernTitle())
	}
}

func TestGradePackedZeroBodyNeedsPeer(t *testing.T) {
	lamfa := func() *model.Object {
		return &model.Object{
			ID: "LAMFA", Shape: "2d", Address: 0, Rows: 2, Cols: 2, Data: model.Data{Bits: 8},
			X: &model.Axis{Source: "ordinal"}, Y: &model.Axis{Source: "ordinal"},
			Value: model.Value{Conversion: model.Conversion{Factor: 0.75}, Units: "%"},
		}
	}
	zero := packedModel(t, "handmade", lamfa())
	filled := packedModel(t, "handmade", lamfa())
	got, err := GradePacked("../../testdata/parity", []Packed{
		{Stem: "8D0907551K-0001", Img: make([]byte, 8), Def: zero},
		{Stem: "8D0907551Q-0001", Img: []byte{1, 2, 3, 4, 5, 6, 7, 8}, Def: filled},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("rows %+v", got)
	}
	by := map[string]Image{}
	for _, im := range got {
		by[im.Name] = im
	}
	if title := by["8D0907551K-0001.bin"].ConcernTitle(); title != "zero body: LAMFA\nshape: LAMFA" {
		t.Fatalf("zero peer %q", title)
	}
	if grade := by["8D0907551K-0001.bin"].ConcernGrade(); grade != "1/1" {
		t.Fatalf("zero peer concerns %s", grade)
	}
	if title := by["8D0907551Q-0001.bin"].ConcernTitle(); title != "shape: LAMFA" {
		t.Fatalf("filled %q", title)
	}
	if grade := by["8D0907551Q-0001.bin"].ConcernGrade(); grade != "0/1" {
		t.Fatalf("filled concerns %s", grade)
	}

	both, err := GradePacked("../../testdata/parity", []Packed{
		{Stem: "8D0907551K-0001", Img: make([]byte, 8), Def: zero},
		{Stem: "8D0907551Q-0001", Img: make([]byte, 8), Def: filled},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, im := range both {
		if im.ConcernTitle() != "shape: LAMFA" {
			t.Fatalf("shared zero %s %q", im.Name, im.ConcernTitle())
		}
		if im.ConcernGrade() != "0/1" {
			t.Fatalf("shared zero %s concerns %s", im.Name, im.ConcernGrade())
		}
	}
}

func TestGapNotesESKONF(t *testing.T) {
	o := &model.Object{
		Shape: "2d", Rows: 7, Cols: 1, Data: model.Data{Bits: 8},
		Value: model.Value{Conversion: model.Conversion{Factor: 1}},
		X:     &model.Axis{Source: "ordinal"}, Y: &model.Axis{Source: "ordinal"},
	}
	want := func(string, int) bool { return true }
	if g := GapNotes(o, "ESKONF", want); len(g) != 0 {
		t.Fatalf("ESKONF %q", g)
	}
	if g := GapNotes(o, "KFZW", want); len(g) != 1 || g[0] != "no scale" {
		t.Fatalf("KFZW %q", g)
	}
}

func TestGapNotesOneCellCurve(t *testing.T) {
	scalar := &model.Object{Shape: "1d", Cols: 1}
	curve := &model.Object{Shape: "1d", Cols: 2}
	none := func(string, int) bool { return false }
	if g := GapNotes(scalar, "LDRQ0DY", none); len(g) != 0 {
		t.Fatalf("scalar %q", g)
	}
	if g := GapNotes(curve, "LDRQ0DY", none); len(g) != 1 || g[0] != "missing x axis" {
		t.Fatalf("curve %q", g)
	}
}

func TestPackedKeepsStoredUnits(t *testing.T) {
	addr := model.Addr(2)
	o := &model.Object{
		ID: "LDRQ0DY", Shape: "1d", Address: 0, Cols: 2, Data: model.Data{Bits: 16},
		Value: model.Value{Units: "%/100hPa", Conversion: model.Conversion{Factor: 0.05}},
		X: &model.Axis{
			Source: "image", Address: &addr, Data: &model.Data{Bits: 16},
			Value: model.Value{Units: "Upm", Conversion: model.Conversion{Factor: 40}},
		},
	}
	if !scaled(recMap(o, "LDRQ0DY")) {
		t.Fatal("stored units")
	}
}

func TestGradePackedLintOverlap(t *testing.T) {
	img := make([]byte, 0x200)
	copy(img[0x100:], "40/1/ME7.1/5/6005.01//22m/DstC2o/011200/")
	same := packedModel(t, "handmade",
		&model.Object{ID: "KFZW", Shape: "value", Address: 0x20, Cols: 1, Rows: 1, Data: model.Data{Bits: 8}},
		&model.Object{ID: "KFZW 16", Shape: "value", Address: 0x20, Cols: 1, Rows: 1, Data: model.Data{Bits: 8}},
	)
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: img, Def: same}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ConcernGrade() != "0/2" || !strings.Contains(got[0].ConcernTitle(), "same span: KFZW, KFZW 16") {
		t.Fatalf("same span %s %q", got[0].ConcernGrade(), got[0].ConcernTitle())
	}
	part := packedModel(t, "handmade",
		&model.Object{ID: "SNS04ZUSB", Shape: "value", Address: 0x20, Cols: 1, Rows: 1, Data: model.Data{Bits: 16, Endian: "big"}},
		&model.Object{ID: "KFZW", Shape: "value", Address: 0x21, Cols: 1, Rows: 1, Data: model.Data{Bits: 8}},
	)
	got, err = GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: img, Def: part}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ConcernGrade() != "2/2" || !strings.Contains(got[0].ConcernTitle(), "MP02:") {
		t.Fatalf("partial %s %q", got[0].ConcernGrade(), got[0].ConcernTitle())
	}
}

func TestGradePackedConcernTitleGroupsByIssue(t *testing.T) {
	def := packedModel(t, "handmade",
		&model.Object{ID: "KRKTE", Shape: "value", Address: 0, Data: model.Data{Bits: 8}},
		&model.Object{ID: "LAMFA", Shape: "2d", Address: 1, Rows: 2, Cols: 2, Data: model.Data{Bits: 8}},
	)
	got, err := GradePacked("../../testdata/parity", []Packed{{Stem: "img", Img: []byte{0x10, 1, 2, 3, 4}, Def: def}})
	if err != nil {
		t.Fatal(err)
	}
	want := "missing x axis: LAMFA\nmissing y axis: LAMFA\nshape: KRKTE, LAMFA"
	if got[0].ConcernTitle() != want {
		t.Fatalf("title %q", got[0].ConcernTitle())
	}
	if got[0].ConcernGrade() != "1/2" {
		t.Fatalf("concerns %s", got[0].ConcernGrade())
	}
}

func packedModel(t *testing.T, origin string, objs ...*model.Object) []byte {
	t.Helper()
	m := &model.Model{
		Schema:     model.SchemaID,
		Provenance: &model.Provenance{Format: "image", Origin: origin, SHA256: strings.Repeat("ab", 32)},
		Objects:    objs,
	}
	b, err := canon.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
