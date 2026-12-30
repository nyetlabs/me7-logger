package opcode

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"go.nyet.org/me7-logger/needle"
)

func rowLabel(row MapSig) string {
	if row.Pattern != "" {
		return row.Pattern
	}
	if row.Anchor != "" {
		return fmt.Sprintf("anchor %s %+d", row.Anchor, row.Add)
	}
	return ""
}

// MapHit is one calibration map located from a mapsig row.
// Addr is the CPU address of the map body. Header is the decoded pointer
// when that pointer is not the body, so a packed count in front of the
// body can be read. Header 0 means the pointer is the body.
type MapHit struct {
	Name   string
	Addr   uint32
	Header uint32
	// Rows, Cols, XBits, and YBits are the axis dimensions. Cols 0 means this
	// hit does not give them. XRam and YRam are RAM words whose setup stored
	// the column and row headers. Zero means this hit does not name that word.
	Rows  int
	Cols  int
	XBits int
	YBits int
	XRam  uint16
	YRam  uint16
	// XTab and YTab are axis-point tables named by the row. Each is the CPU
	// address of that table's count byte. Zero means this hit does not name one.
	// Plain means Rows and Cols are the shape when no axis sits in front of the body.
	XTab  uint32
	YTab  uint32
	Plain bool
	// YOrd and Bits are the MapSig fields.
	YOrd bool
	Bits int
	// slots is a row whose length is the ESKONF handler table.
	slots bool
	// Pattern is the row that stored the name: its pattern, or an anchor
	// row's anchor and add.
	Pattern string
	// Site is the CPU address of the pattern hit that stored the name.
	// SiteN is that pattern's byte length. Zero means this hit has no
	// pattern site, as with an anchor row.
	Site  uint32
	SiteN int
	// Guessed is the MapSig field.
	Guessed bool
}

// GuessFilter keeps the rows that still hold under a guessed layout. rival
// reports whether a part is filtered and whether other parts may dispute
// its hits. Kept rows read one code pointer. Tables stay only as axes. A
// disputable row moves forward at most slack bytes past its header.
func GuessFilter(rows []MapSig, slack int, rival func(part int) (filter, dispute bool)) []MapSig {
	axes := map[string]bool{}
	for _, r := range rows {
		axes[r.XTable], axes[r.YTable] = true, true
	}
	var out []MapSig
	for _, r := range rows {
		if filter, dispute := rival(r.Part); filter {
			if r.Also || r.Anchor != "" && r.Code == 0 || r.Table && !axes[r.Name] {
				continue
			}
			r.Single, r.Guessed = true, true
			if dispute {
				if !r.Table && (r.Add < 0 || r.Add > (r.Cols*r.XBits+r.Rows*r.YBits)/8+slack) {
					continue
				}
				r.Rival = r.Part
			}
		}
		out = append(out, r)
	}
	return out
}

// MapAddrs runs the mapsig rows. A pattern with no window is kept only when
// it occurs once and the address word decodes inside this image. A row with
// open searches the DB00 window around that opener and keeps the first hit
// there. A table row is the axis-point table: its address is the hit, and it
// is not a map. An anchor is a byte distance from a map or axis-point table
// this pass already located. A later row with the same name fills it only
// when an earlier window missed. These addresses are flash maps, so the RAM
// filter used by the logging signatures does not apply.
func MapAddrs(img []byte, dpp [4]uint16, rows []MapSig) []MapHit {
	return mapHits(img, dpp, rows, nil, func(string) (string, bool) { return "", false })
}

// MapHits is MapAddrs with the measurement addresses and call slots a family
// finder splices into its pattern. known is not overwritten. A map located
// here can be spliced into a later row.
func MapHits(img []byte, dpp [4]uint16, doc SigDoc, known map[string]uint32) []MapHit {
	hits := mapHits(img, dpp, doc.Maps, known, func(id string) (string, bool) {
		set, ok := doc.Calls[id]
		if !ok || len(img) == 0 {
			return "", false
		}
		word := set.word(bootVer(img, FlashBase+uint32(len(img))))
		if word == 0 {
			return "", false
		}
		return callPat(word), true
	})
	n := 0
	for i := range hits {
		if !hits[i].slots {
			continue
		}
		if n == 0 {
			n = ESKONFRows(img, dpp, doc.ESKONF)
		}
		if n > 0 {
			hits[i].Rows, hits[i].Cols, hits[i].Plain, hits[i].YOrd = n, 1, true, true
		}
	}
	return hits
}

func mapHits(img []byte, dpp [4]uint16, rows []MapSig, known map[string]uint32, slot func(string) (string, bool)) []MapHit {
	if len(img) == 0 || len(rows) == 0 {
		return nil
	}
	have := map[string]int{}
	embed := map[string]uint32{}
	for name, addr := range known {
		embed[name] = addr
	}
	tabs := TableAddrs(img, rows)
	won := map[string]MapSig{}
	paths := map[string]int{}
	site := map[string]codeHit{}
	var out []MapHit
	disputed := map[string]bool{}
	add := func(name string, addr, header uint32, row MapSig, xram, yram uint16) bool {
		if i, ok := have[name]; ok {
			if w := won[name].Rival; w != 0 && row.Rival != 0 && w != row.Rival && out[i].Addr != addr {
				disputed[name] = true
			}
			return false
		}
		if _, ok := inFlash(img, addr); !ok {
			return false
		}
		have[name] = len(out)
		won[name] = row
		if _, ok := embed[name]; !ok {
			embed[name] = addr
		}
		out = append(out, MapHit{
			Name: name, Addr: addr, Header: header,
			Rows: row.Rows, Cols: row.Cols, XBits: row.XBits, YBits: row.YBits,
			XRam: xram, YRam: yram, Plain: row.Plain, YOrd: row.YOrd, Bits: row.Bits,
			slots: row.Slots, Pattern: rowLabel(row), Guessed: row.Guessed,
		})
		return true
	}
	end := FlashBase + uint32(len(img))
	for _, row := range rows {
		if row.Table || row.Pattern == "" {
			continue
		}
		if skipAbsent(img, end, row, embed, slot) {
			continue
		}
		var ptr, lo, hi, hit uint32
		var off int
		if mapScoped(row) {
			hit, lo, hi = scopedHit(img, end, row, embed, slot, site)
			if hit == 0 {
				continue
			}
			off = int(hit) - int(FlashBase)
			ptr = decodeMapPtr(img, dpp, ptrOff(hit, row.At), row)
		} else {
			pat, mask, ok := compilePat(row.Pattern)
			if !ok {
				continue
			}
			at, ok := findOne(img, pat, mask)
			if !ok {
				continue
			}
			off = at
			hit = FlashBase + uint32(at)
			ptr = PtrAt(img, ptrOff(hit, row.At), dpp)
		}
		if row.Hdr && row.Cols == 0 {
			if row.Add, row.Rows, row.Cols = packedHdr(img, ptr, row.XBits/8); row.Add == 0 {
				continue
			}
		}
		addr, header := shift(img, ptr, row.Add)
		if addr == 0 || row.Hdr && row.Rows == 0 && !countHdr(img, addr, row.Cols) {
			continue
		}
		if row.Also {
			header = 0
		}
		stored := add(row.Name, addr, header, row, f2Word(img, off, row.XAt), f2Word(img, off, row.YAt))
		if stored {
			if _, ok := site[row.Name]; !ok {
				site[row.Name] = codeHit{at: hit, n: uint32(patLen(row.Pattern))}
			}
		}
		if stored && row.Count != "" {
			if h := findPat(img, lo, hi, row.Count, false); h != 0 {
				paths[row.Name] = int(binary.LittleEndian.Uint16(img[h-FlashBase+2:])) + 1
			}
		}
	}
	// Code rows run after every pattern row, so a later shard can locate their tables.
	for _, row := range rows {
		if row.Code == 0 {
			continue
		}
		if skipAbsent(img, end, row, embed, slot) {
			continue
		}
		base, ok := have[row.Anchor]
		if !ok {
			continue
		}
		var tabAddr uint32
		if idx, tok := have[row.Index]; tok {
			tabAddr = out[idx].Addr
		} else if a, ok := tabs[row.Index]; ok {
			tabAddr = a
		} else {
			continue
		}
		if path, ok := pathOf(img, tabAddr, paths[row.Anchor], row.Code); ok {
			add(row.Name, out[base].Addr+uint32(path), 0, row, 0, 0)
		}
	}
	for again := true; again; {
		again = false
		for _, row := range rows {
			if row.Anchor == "" || row.Code != 0 {
				continue
			}
			if _, ok := have[row.Name]; ok {
				continue
			}
			if skipAbsent(img, end, row, embed, slot) {
				continue
			}
			var baseAddr uint32
			var xram, yram uint16
			if idx, ok := have[row.Anchor]; ok {
				baseAddr = out[idx].Addr
				xram, yram = out[idx].XRam, out[idx].YRam
			} else if a, ok := tabs[row.Anchor]; ok {
				baseAddr = a
			} else {
				continue
			}
			addr, _ := shift(img, baseAddr, row.Add)
			if addr == 0 {
				continue
			}
			add(row.Name, addr, 0, row, xram, yram)
			again = true
		}
	}
	for name, idx := range have {
		if helperName(name) {
			tabs[name] = out[idx].Addr
		}
	}
	for name, idx := range have {
		row := won[name]
		if row.XTable != "" {
			out[idx].XTab = tabs[row.XTable]
		}
		if row.YTable != "" {
			out[idx].YTab = tabs[row.YTable]
		}
		if s, ok := site[name]; ok {
			out[idx].Site, out[idx].SiteN = s.at, int(s.n)
		}
	}
	return slices.DeleteFunc(out, func(h MapHit) bool { return helperName(h.Name) || disputed[h.Name] })
}

// helperName is a lowercase row name. Later rows anchor to it; it is not a map.
func helperName(name string) bool {
	return name != "" && unicode.IsLower(rune(name[0]))
}

// pathOf is the path whose four words at tab hold code first. The search
// starts at path 1 and stops after path n, as scanCla does.
func pathOf(img []byte, tab uint32, n int, code uint16) (int, bool) {
	off := int64(tab) - int64(FlashBase)
	if off < 0 || n <= 0 {
		return 0, false
	}
	for a := off + 8; a <= off+8*int64(n) && a+2 <= int64(len(img)); a += 2 {
		if binary.LittleEndian.Uint16(img[a:]) == code {
			return int((a - off + 1) >> 3), true
		}
	}
	return 0, false
}

// codeHit is the pattern address and length that stored a map. An after row
// starts at that hit plus the length.
type codeHit struct {
	at uint32
	n  uint32
}

// mapScoped is a row the family finders express: a DB00 window, a search
// after an earlier map, a segmented pointer, a second read, a spliced name,
// or a search floor.
func mapScoped(row MapSig) bool {
	return row.Open != "" || row.After != "" || row.Frame || row.Far || row.Deref > 0 || row.From != 0 || strings.Contains(row.Pattern, "{")
}

// scopedHit is the CPU address of the pattern and the window searched. An
// opener limits it to that DB00 window and keeps the first copy, unless
// single is set. After starts past the named map's pattern hit and stops at
// the next DB00. With neither window the pattern has to occur once.
func scopedHit(img []byte, end uint32, row MapSig, have map[string]uint32, slot func(string) (string, bool), site map[string]codeHit) (hit, lo, hi uint32) {
	floor := row.From
	if floor == 0 {
		floor = FlashBase
		if row.Open != "" {
			floor = 0x820000
		}
	}
	lo, hi = floor, end
	switch {
	case row.After != "":
		prev, ok := site[row.After]
		if !ok {
			return 0, 0, 0
		}
		lo = prev.at + prev.n
		hi = findPat(img, lo, end, "DB00", false)
		if hi == 0 {
			return 0, 0, 0
		}
	case row.Open != "":
		open, ok := expandSig(row.Open, have, slot)
		if !ok {
			return 0, 0, 0
		}
		h := findPat(img, floor, end, open, !row.First)
		if h == 0 {
			return 0, 0, 0
		}
		db := findLast(img, floor, h, "DB00")
		if db == 0 {
			return 0, 0, 0
		}
		lo = db + 2
		hi = findPat(img, lo, end, "DB00", false)
		if hi == 0 {
			return 0, 0, 0
		}
	}
	pat, ok := expandSig(row.Pattern, have, slot)
	if !ok {
		return 0, 0, 0
	}
	n := patLen(pat)
	if n == 0 {
		return 0, 0, 0
	}
	// The word has to sit in the pattern. A segmented pointer may run past
	// the last matched byte, and a negative at sits in front of the hit.
	if !row.Frame && !row.Far && row.At >= 0 && row.At+2 > n {
		return 0, 0, 0
	}
	if (row.Frame || row.Far) && row.At >= 0 && row.At >= n {
		return 0, 0, 0
	}
	return findPat(img, lo, hi, pat, row.Single || (row.Open == "" && row.After == "")), lo, hi
}

// decodeMapPtr reads the map pointer at addr. frame is the 6-byte form and
// far is the 4-byte form. deref reads another word at that address.
func decodeMapPtr(img []byte, dpp [4]uint16, addr uint32, row MapSig) uint32 {
	var p uint32
	switch {
	case row.Frame:
		p = segPtr(img, addr, 4)
	case row.Far:
		p = segPtr(img, addr, 2)
	default:
		p = PtrAt(img, addr, dpp)
	}
	for i := 0; i < row.Deref && p != 0; i++ {
		at := p
		if i == 0 {
			at += uint32(row.DerefAt)
		}
		if i == 0 && row.DerefFar {
			p = segPtr(img, at, 2)
			continue
		}
		p = PtrAt(img, at, dpp)
	}
	return p
}

// segPtr is the segmented pointer at addr. The page word is pageAt bytes in.
// framePtr keeps that word at byte 4. readFar keeps it at byte 2.
func segPtr(img []byte, addr uint32, pageAt int) uint32 {
	off := int64(addr) - int64(FlashBase)
	if off < 0 || off+int64(pageAt)+2 > int64(len(img)) {
		return 0
	}
	b := img[off:]
	offset := uint32(b[0]) | uint32(b[1]&0x3f)<<8
	page := uint32(b[pageAt]) | uint32(b[pageAt+1])<<8
	return offset | page<<14
}

// TableAddrs is the CPU address of each axis-point table whose pattern occurs
// once. The address is the hit. A table is not a map.
func TableAddrs(img []byte, rows []MapSig) map[string]uint32 {
	tabs := map[string]uint32{}
	if len(img) == 0 {
		return tabs
	}
	for _, row := range rows {
		if !row.Table || row.Pattern == "" {
			continue
		}
		pat, mask, ok := compilePat(row.Pattern)
		if !ok {
			continue
		}
		at, ok := findOne(img, pat, mask)
		if !ok {
			continue
		}
		sum := at + row.Add
		if sum < 0 || sum >= len(img) {
			continue
		}
		tabs[row.Name] = FlashBase + uint32(sum)
	}
	return tabs
}

// f2Word is the RAM operand of an F2 at hit+rel. rel nil, a byte that is
// not that operand, or an odd operand is no word.
func f2Word(img []byte, hit int, rel *int) uint16 {
	if rel == nil {
		return 0
	}
	off := hit + *rel
	if off < 2 || off%2 == 1 || off+2 > len(img) || img[off-2] != 0xF2 {
		return 0
	}
	mem := binary.LittleEndian.Uint16(img[off : off+2])
	if mem%2 == 1 {
		return 0
	}
	return mem
}

// shift adds a byte distance to a decoded pointer and keeps the result only
// when it is inside the image. A non-zero distance reports the pointer as
// the header.
func shift(img []byte, ptr uint32, add int) (addr, header uint32) {
	if ptr < FlashBase {
		return 0, 0
	}
	sum := int64(ptr) + int64(add)
	if sum < int64(FlashBase) || sum >= int64(FlashBase)+int64(len(img)) {
		return 0, 0
	}
	addr = uint32(sum)
	if add > 0 {
		header = ptr
	}
	return addr, header
}

func inFlash(img []byte, addr uint32) (uint32, bool) {
	if addr < FlashBase || int(addr-FlashBase) >= len(img) {
		return 0, false
	}
	return addr, true
}

// countHdr is a count byte equal to cols in front of a cols-byte axis at addr.
func countHdr(img []byte, addr uint32, cols int) bool {
	i := int(addr-FlashBase) - cols - 1
	return i >= 0 && int(img[i]) == cols
}

// packedHdr reads the row and column counts at ptr, each w bytes like the
// axis points after them. add is the distance to the body, or 0 when a
// count is out of range or an axis does not rise.
func packedHdr(img []byte, ptr uint32, w int) (add, rows, cols int) {
	off := int(ptr - FlashBase)
	if _, ok := inFlash(img, ptr); !ok || off%w != 0 || off+2*w > len(img) {
		return 0, 0, 0
	}
	at := func(i int) int {
		if w == 2 {
			return int(binary.LittleEndian.Uint16(img[off+i*w:]))
		}
		return int(img[off+i])
	}
	rows, cols = at(0), at(1)
	n := 2 + rows + cols
	if rows < 2 || rows > 24 || cols < 2 || cols > 24 || off+n*w >= len(img) {
		return 0, 0, 0
	}
	for i := 3; i < n; i++ {
		if i != 2+rows && at(i) <= at(i-1) {
			return 0, 0, 0
		}
	}
	return n * w, rows, cols
}

// skipAbsent is a row whose absent pattern is missing or already in the image.
func skipAbsent(img []byte, end uint32, row MapSig, embed map[string]uint32, slot func(string) (string, bool)) bool {
	if row.Absent == "" {
		return false
	}
	for _, part := range strings.Split(row.Absent, "|") {
		absent, ok := expandSig(part, embed, slot)
		if !ok || findPat(img, FlashBase, end, absent, false) != 0 {
			return true
		}
	}
	return false
}

// findOne returns the file offset of the only even-aligned match.
func findOne(img, pat, mask []byte) (int, bool) {
	hits := needle.Hits(img, pat, mask, 0, len(img), 2)
	if len(hits) != 1 {
		return 0, false
	}
	return hits[0], true
}
