package parity

import (
	"bytes"
	"testing"

	"go.nyet.org/me7-logger/info/opcode"
	"go.nyet.org/me7-logger/record"
)

func TestConfidence(t *testing.T) {
	axis := &record.Axis{Addr: opcode.FlashBase + 0x40, Count: 4, Bits: 8}
	tuner := []string{"S"}

	t.Run("zeros", func(t *testing.T) {
		img := make([]byte, 32)
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Rows: 4, Cols: 4, X: axis}
		got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, nil, false)
		if got.Scored || by["S"].Reason != "no-peer" || by["S"].Scored {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("short repeated", func(t *testing.T) {
		img := []byte{0x11, 0x22, 0, 0, 0x11, 0x22}
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Cols: 2, X: axis}
		got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, nil, false)
		if got.Scored || by["S"].Reason != "no-peer" || by["S"].Scored {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("miss stays out", func(t *testing.T) {
		img := []byte{0x11, 0x22, 0, 0}
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Cols: 2, X: axis}
		got, by := scoreConfidence([]string{"S", "Gone"}, nil, img, "", []record.Map{m}, nil, nil, false)
		if got.Scored || by["Gone"].Reason != "" || by["S"].Reason != "no-peer" {
			t.Fatalf("%s %+v", got.Grade(), by)
		}
	})

	t.Run("shared zero", func(t *testing.T) {
		img := make([]byte, 32)
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Rows: 4, Cols: 4, X: axis}
		peer := binBody{stem: "peerA", img: img, scored: map[string]record.Map{"S": m}}
		got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, []binBody{peer}, false)
		if got.Grade() != "100.0%" || by["S"].Reason != "peer-same peerA" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("one cell zero", func(t *testing.T) {
		for _, bits := range []int{8, 16} {
			img := []byte{0, 0}
			peerImg := []byte{1, 1}
			m := record.Map{Name: "S", Addr: opcode.FlashBase, Bits: bits}
			peer := binBody{stem: "peerA", img: peerImg, scored: map[string]record.Map{"S": m}}
			got, by := scoreConfidence(tuner, map[string]int{"S": 0}, img, "", []record.Map{m}, nil, []binBody{peer}, false)
			if got.Grade() != "0.0%" || by["S"].Reason != "peer-diff 1/1 peerA" {
				t.Fatalf("%d bits: %s %+v", bits, got.Grade(), by["S"])
			}
		}
	})

	t.Run("zero peer filled", func(t *testing.T) {
		img := make([]byte, 32)
		filled := make([]byte, 32)
		filled[0] = 1
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Rows: 4, Cols: 4, X: axis}
		peer := binBody{stem: "peerA", img: filled, scored: map[string]record.Map{"S": m}}
		got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, []binBody{peer}, false)
		if got.Grade() != "0.0%" || by["S"].Reason != "zeros peerA" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("short once", func(t *testing.T) {
		img := []byte{0x11, 0x22, 0, 0}
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Cols: 2, X: axis}
		other := record.Map{Name: "T", Addr: opcode.FlashBase, Cols: 2, X: axis}
		got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m, other}, nil, nil, false)
		if got.Scored || by["S"].Reason != "no-peer" || by["S"].Scored {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("exact", func(t *testing.T) {
		img := bodyImage(0x22)
		peer := bodyImage(0x22)
		m := subject(opcode.FlashBase+16, axis)
		got, by := scoreConfidence(tuner, nil, img, "", trio(axis), nil, []binBody{peerBody(peer, axis)}, false)
		if got.Grade() != "100.0%" || by["S"].Reason != "peer-same peerA" {
			t.Fatalf("exact %s %+v body %x", got.Grade(), by["S"], m.Addr)
		}
	})

	t.Run("two cells", func(t *testing.T) {
		img := bodyImage(0x22)
		peer := bodyImage(0x22)
		peer[16], peer[17] = 0x99, 0x98
		got, by := scoreConfidence(tuner, nil, img, "", trio(axis), nil, []binBody{peerBody(peer, axis)}, false)
		if got.Grade() != "87.5%" || by["S"].Reason != "peer-diff 2/16 peerA" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("four cells of a large map", func(t *testing.T) {
		img := bytes.Repeat([]byte{0x22}, 16+192+16)
		peer := bytes.Repeat([]byte{0x22}, len(img))
		peer[16], peer[17], peer[18], peer[19] = 1, 2, 3, 4
		axis := &record.Axis{Addr: opcode.FlashBase + 0x1000, Count: 4, Bits: 8}
		maps := []record.Map{
			{Name: "B", Addr: opcode.FlashBase, Cols: 16, X: axis},
			{Name: "S", Addr: opcode.FlashBase + 16, Cols: 192, X: axis},
			{Name: "C", Addr: opcode.FlashBase + 16 + 192, Cols: 16, X: axis},
		}
		got, by := scoreConfidence(tuner, nil, img, "", maps, nil, []binBody{{
			stem: "peerA", img: peer, scored: map[string]record.Map{"S": maps[1]},
		}}, false)
		if got.Grade() != "97.9%" || by["S"].Reason != "peer-diff 4/192 peerA" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("six cells of a large map", func(t *testing.T) {
		img := bytes.Repeat([]byte{0x22}, 16+192+16)
		peer := bytes.Repeat([]byte{0x22}, len(img))
		for i := 16; i < 22; i++ {
			peer[i] = byte(i)
		}
		axis := &record.Axis{Addr: opcode.FlashBase + 0x1000, Count: 4, Bits: 8}
		maps := []record.Map{
			{Name: "B", Addr: opcode.FlashBase, Cols: 16, X: axis},
			{Name: "S", Addr: opcode.FlashBase + 16, Cols: 192, X: axis},
			{Name: "C", Addr: opcode.FlashBase + 16 + 192, Cols: 16, X: axis},
		}
		got, by := scoreConfidence(tuner, nil, img, "", maps, nil, []binBody{{
			stem: "peerA", img: peer, scored: map[string]record.Map{"S": maps[1]},
		}}, false)
		if got.Grade() != "96.9%" || by["S"].Reason != "peer-diff 6/192 peerA" || by["S"].UnderMark() {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("one axis of a map", func(t *testing.T) {
		img := []byte{0x11, 0x22, 0, 0}
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Cols: 2, X: axis}
		got, by := scoreConfidence(tuner, map[string]int{"S": 2}, img, "", []record.Map{m}, nil, nil, false)
		if got.Scored || by["S"].Reason != "" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("axis turns", func(t *testing.T) {
		img := []byte{0x11, 0x22, 1, 3, 2, 4}
		x := &record.Axis{Addr: opcode.FlashBase + 2, Count: 4, Bits: 8}
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Cols: 2, X: x}
		if got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, nil, false); got.Scored || by["S"].Reason != "" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
		img[3], img[4] = 2, 3
		if got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, nil, false); got.Scored || by["S"].Reason != "no-peer" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("axis all zeros", func(t *testing.T) {
		img := []byte{0x11, 0x22, 0, 0, 0, 0}
		x := &record.Axis{Addr: opcode.FlashBase + 2, Count: 4, Bits: 8}
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Cols: 2, X: x}
		got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, nil, false)
		if got.Scored || by["S"].Reason != "" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("signed axis", func(t *testing.T) {
		img := []byte{0x11, 0x22, 0xFE, 0xFF, 0, 1}
		x := &record.Axis{Addr: opcode.FlashBase + 2, Count: 4, Bits: 8}
		m := record.Map{Name: "S", Addr: opcode.FlashBase, Cols: 2, X: x}
		if got, by := scoreConfidence(tuner, nil, img, "", []record.Map{m}, nil, nil, false); got.Scored || by["S"].Reason != "no-peer" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("verified skips peer", func(t *testing.T) {
		img := bodyImage(0x22)
		peer := bodyImage(0x77)
		for _, verified := range []bool{false, true} {
			got, by := scoreConfidence(tuner, nil, img, "", trio(axis), nil, []binBody{peerBody(peer, axis)}, verified)
			want := "0.0%"
			if verified {
				want = "100.0%"
			}
			if got.Grade() != want {
				t.Fatalf("verified %v: %s %+v", verified, got.Grade(), by["S"])
			}
			if verified && by["S"].Reason != "verified" {
				t.Fatalf("verified reason %+v", by["S"])
			}
			if !verified && by["S"].Reason != "peer-diff 16/16 peerA" {
				t.Fatalf("unverified reason %+v", by["S"])
			}
		}
		x := &record.Axis{Addr: opcode.FlashBase, Count: 4, Bits: 8}
		img[1] = 0x10
		maps := trio(x)
		if got, by := scoreConfidence(tuner, nil, img, "", maps, nil, []binBody{peerBody(peer, x)}, true); got.Scored || by["S"].Reason != "" {
			t.Fatalf("axis turns: %s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("neighbor misses", func(t *testing.T) {
		img := bodyImage(0x22)
		peer := bodyImage(0x22)
		peer[16], peer[17] = 0x99, 0x98
		peer[32], peer[33], peer[34] = 0x44, 0x45, 0x46
		got, by := scoreConfidence(tuner, nil, img, "", trio(axis), nil, []binBody{peerBody(peer, axis)}, false)
		if got.Grade() != "87.5%" || by["S"].Reason != "peer-diff 2/16 peerA" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("worst of two maps", func(t *testing.T) {
		img := bodyImage(0x22)
		peer := bodyImage(0x22)
		peer[16] = 0x99
		maps := trio(axis)
		got, by := scoreConfidence([]string{"S", "B"}, nil, img, "", maps, nil, []binBody{{
			stem: "peerA", img: peer, scored: map[string]record.Map{"S": maps[1], "B": maps[0]},
		}}, false)
		if got.Grade() != "93.8%" || by["B"].Pct != 100 {
			t.Fatalf("%s %+v %+v", got.Grade(), by["S"], by["B"])
		}
		peer[0] = 0x99
		short := record.Map{Name: "T", Addr: opcode.FlashBase, Bits: 8}
		got, by = scoreConfidence([]string{"S", "T"}, map[string]int{"T": 0}, img, "", append(maps, short), nil, []binBody{{
			stem: "peerA", img: peer, scored: map[string]record.Map{"S": maps[1], "T": short},
		}}, false)
		if got.Grade() != "93.8%" || by["T"].Pct != 0 {
			t.Fatalf("short %s %+v", got.Grade(), by["T"])
		}
	})

	t.Run("storage shape", func(t *testing.T) {
		// MLHFM is 512 columns in storage. Cols 0 must not compare it as one cell.
		img := make([]byte, 1024)
		peer := make([]byte, 1024)
		for i := 0; i < 1024; i += 2 {
			img[i], peer[i] = 1, 1
		}
		peer[0] = 2
		m := record.Map{Name: "MLHFM", Addr: opcode.FlashBase, Cols: 512}
		short := record.Map{Name: "MLHFM", Addr: opcode.FlashBase}
		got, by := scoreConfidence([]string{"MLHFM"}, map[string]int{"MLHFM": 0}, img, "", []record.Map{m}, nil, []binBody{{
			stem: "peerA", img: peer, scored: map[string]record.Map{"MLHFM": short},
		}}, false)
		if got.Grade() != "99.8%" || by["MLHFM"].Reason != "peer-diff 1/512 peerA" {
			t.Fatalf("%s %+v", got.Grade(), by["MLHFM"])
		}
	})

	t.Run("storage width", func(t *testing.T) {
		// KFLDIMX is 16-bit in storage. Bits 0 must not compare it as bytes.
		// Byte 5 is inside the 16-bit body and past a 4-byte 8-bit body.
		img := []byte{1, 0, 2, 0, 3, 0, 4, 0, 1, 2, 3, 4}
		peer := []byte{1, 0, 2, 0, 3, 1, 4, 0, 1, 2, 3, 4}
		x := &record.Axis{Addr: opcode.FlashBase + 8, Count: 4, Bits: 8}
		m := record.Map{Name: "KFLDIMX", Addr: opcode.FlashBase, Cols: 4, X: x}
		got, by := scoreConfidence([]string{"KFLDIMX"}, map[string]int{"KFLDIMX": 1}, img, "", []record.Map{m}, nil, []binBody{{
			stem: "peerA", img: peer, scored: map[string]record.Map{"KFLDIMX": m},
		}}, false)
		if got.Grade() != "75.0%" || by["KFLDIMX"].Reason != "peer-diff 1/4 peerA" {
			t.Fatalf("%s %+v", got.Grade(), by["KFLDIMX"])
		}
	})

	t.Run("every peer", func(t *testing.T) {
		img := bodyImage(0x22)
		near := bodyImage(0x22)
		near[16] = 0x99
		far := bodyImage(0x22)
		far[16], far[17], far[18] = 1, 2, 3
		got, by := scoreConfidence(tuner, nil, img, "", trio(axis), nil, []binBody{
			{stem: "peerA", img: near, scored: map[string]record.Map{"S": subject(opcode.FlashBase+16, axis)}},
			{stem: "peerB", img: far, scored: map[string]record.Map{"S": subject(opcode.FlashBase+16, axis)}},
		}, false)
		if got.Grade() != "81.2%" || by["S"].Reason != "peer-diff 3/16 peerB" {
			t.Fatalf("%s %+v", got.Grade(), by["S"])
		}
	})

	t.Run("tied names", func(t *testing.T) {
		img := bodyImage(0x22)
		peer := bodyImage(0x22)
		peer[0], peer[16] = 0x99, 0x98
		maps := trio(axis)
		got, _ := scoreConfidence([]string{"S", "B"}, nil, img, "", maps, nil, []binBody{{
			stem: "peerA", img: peer, scored: map[string]record.Map{"S": maps[1], "B": maps[0]},
		}}, false)
		if got.Grade() != "93.8%" {
			t.Fatalf("%s", got.Grade())
		}
	})

	t.Run("comment form", func(t *testing.T) {
		c := Conf{Pct: 96.9, Reason: "peer-diff 6/192 peerA", Scored: true}
		if got := JoinComment("map_interp_table8", c, nil); got != "map_interp_table8" {
			t.Fatalf("high %q", got)
		}
		zeros := Conf{Reason: "zeros", Scored: true}
		if got := JoinComment("", zeros, nil); got != "zero body with no zero peer" {
			t.Fatalf("zeros %q", got)
		}
		if got := JoinComment("map_interp_table8", Conf{Reason: "peer-diff 6/192 peerA", Scored: true}, nil); got != "map_interp_table8: differs from peerA by 6/192 cells" {
			t.Fatalf("peer-diff %q", got)
		}
		once := JoinComment("", zeros, nil)
		if once != "zero body with no zero peer" {
			t.Fatalf("once %q", once)
		}
		if got := JoinComment(once, zeros, nil); got != once {
			t.Fatalf("doubled %q", got)
		}
		withNeedle := JoinComment("map_interp_table8", zeros, nil)
		if got := JoinComment(withNeedle, zeros, nil); got != withNeedle {
			t.Fatalf("needle doubled %q", got)
		}
	})
}

func bodyImage(cell byte) []byte {
	img := make([]byte, 48)
	for i := 0; i < 16; i++ {
		img[i] = 0x11
		img[16+i] = cell
		img[32+i] = 0x33
	}
	return img
}

func subject(addr uint32, axis *record.Axis) record.Map {
	return record.Map{Name: "S", Addr: addr, Cols: 16, X: axis}
}

func trio(axis *record.Axis) []record.Map {
	return []record.Map{
		{Name: "B", Addr: opcode.FlashBase, Cols: 16, X: axis},
		subject(opcode.FlashBase+16, axis),
		{Name: "C", Addr: opcode.FlashBase + 32, Cols: 16, X: axis},
	}
}

func peerBody(img []byte, axis *record.Axis) binBody {
	maps := trio(axis)
	return binBody{stem: "peerA", img: img, scored: map[string]record.Map{"S": maps[1]}}
}
