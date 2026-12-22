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
