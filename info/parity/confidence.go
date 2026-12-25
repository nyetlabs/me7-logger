package parity

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/info/opcode"
	"go.nyet.org/me7-logger/record"
)

// markPct is the agreement a scored map must reach. A named parity report
// lists a map under this percent. The submit gate holds a file whose worst
// large map is under it.
const markPct = 95

// Conf is one tuner's body-confidence grade and a short reason.
// Reason is a fixed token, or a peer token plus stem and cell detail.
// Pct is the cell agreement with the worst peer, 0 to 100.
// Scored is false when no peer has the name: the percent is undefined.
// Cells is the body length used for that percent.
type Conf struct {
	Reason string
	Pct    float64
	Scored bool
	Cells  int
}

// FileConf is the lowest map agreement on one image.
// Scored is false when no map had a peer to compare.
type FileConf struct {
	Pct    float64
	Scored bool
}

// Grade is the worst-map percent, or "-" when no map was scored.
func (f FileConf) Grade() string {
	if !f.Scored {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", f.Pct)
}

// UnderMark is true when a scored worst map is under 95%.
// An undefined score does not hold the file.
func (f FileConf) UnderMark() bool {
	return f.Scored && f.Pct < markPct
}

// Line is the named-report line for one scored map.
func (c Conf) Line(name string) string {
	return fmt.Sprintf("%5.1f%% %s  %s", c.Pct, name, lowPhrase(c.Reason))
}

// LowLines is the under-95% maps, sorted by name.
func LowLines(byName map[string]Conf) []string {
	var names []string
	for n, c := range byName {
		if c.UnderMark() {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = byName[n].Line(n)
	}
	return out
}

// UnderMark is true when this map's agreement is under 95%.
func (c Conf) UnderMark() bool {
	return c.Scored && c.Pct < markPct
}

// HoldsFile is true when this map is under the mark and large enough to set
// the file score.
func (c Conf) HoldsFile() bool {
	return c.UnderMark() && c.Cells >= largeBody
}

// JoinComment is the needle plus a hard-body phrase and gap notes.
// A peer cell diff stays off the comment. A previous result is not doubled.
func JoinComment(needle string, c Conf, gaps []string) string {
	parts := strings.Split(baseComment(needle), ": ")
	if parts[0] == "" {
		parts = nil
	}
	if p := commentPhrase(c.Reason); p != "" {
		parts = append(parts, p)
	}
	parts = append(parts, gaps...)
	return strings.Join(parts, ": ")
}

func baseComment(s string) string {
	parts := strings.Split(s, ": ")
	for len(parts) > 0 && isNote(parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, ": ")
}

func isNote(s string) bool {
	return strings.HasPrefix(s, "missing ") || strings.HasPrefix(s, "no ") ||
		strings.HasPrefix(s, "zero body") || strings.HasPrefix(s, "differs from ") ||
		strings.HasPrefix(s, "cannot compare ") ||
		s == "axis not monotonic" || s == "all zeros" || s == "body unreadable"
}

// commentPhrase is the published note for a hard body failure.
// A peer cell diff stays on the parity report and is left off the comment.
func commentPhrase(reason string) string {
	switch {
	case reason == "body":
		return "body unreadable"
	case reason == "zeros" || strings.HasPrefix(reason, "zeros "):
		return "zero body"
	}
	return ""
}

func lowPhrase(reason string) string {
	switch reason {
	case "body":
		return "body unreadable"
	case "zeros":
		return "zero body with no zero peer"
	}
	if stem, ok := strings.CutPrefix(reason, "zeros "); ok {
		return "zero body, " + stem + " is not zero"
	}
	if rest, ok := strings.CutPrefix(reason, "peer-diff "); ok {
		if n, m, stem, ok := splitPeerDetail(rest); ok {
			return fmt.Sprintf("differs from %s by %d/%d cells", stem, n, m)
		}
		return "cannot compare body to " + rest
	}
	return reason
}

// splitPeerDetail parses "diff/cells stem" from a peer reason tail.
func splitPeerDetail(s string) (diff, cells int, stem string, ok bool) {
	parts := strings.SplitN(s, " ", 2)
	if len(parts) != 2 {
		return 0, 0, "", false
	}
	nm := strings.SplitN(parts[0], "/", 2)
	if len(nm) != 2 {
		return 0, 0, "", false
	}
	if _, err := fmt.Sscanf(nm[0]+" "+nm[1], "%d %d", &diff, &cells); err != nil {
		return 0, 0, "", false
	}
	return diff, cells, parts[1], true
}

// scoreConfidence judges the body of each name the locator already scored.
// A name the locator missed is not in the result. The file score is the
// lowest map agreement. A verified definition skips the peer comparison:
// a sibling calibration may differ. byName has one entry per scored name.
func scoreConfidence(tuner []string, dims map[string]int, img []byte, part string, maps []record.Map, rows []refRow, peers []binBody, verified bool) (FileConf, map[string]Conf) {
	scored := tunerMaps(tuner, dims, maps, rows, img)
	byName := make(map[string]Conf, len(scored))
	for _, n := range tuner {
		m, ok := scored[n]
		if !ok {
			continue
		}
		pct, reason := confident(img, part, m, peers, verified)
		scoredMap := reason != "no-peer"
		cells := 0
		if scoredMap {
			cells, _, _, _ = bodyOf(img, part, m)
		}
		byName[n] = Conf{Reason: reason, Pct: pct, Scored: scoredMap, Cells: cells}
	}
	return worstOf(byName), byName
}

// largeBody is the shortest map that sets the file score. A shorter map is
// still listed on a named report.
const largeBody = 16

func worstOf(byName map[string]Conf) FileConf {
	var large, rest FileConf
	for _, c := range byName {
		if !c.Scored {
			continue
		}
		if !rest.Scored || c.Pct < rest.Pct {
			rest = FileConf{Pct: c.Pct, Scored: true}
		}
		if c.Cells >= largeBody && (!large.Scored || c.Pct < large.Pct) {
			large = FileConf{Pct: c.Pct, Scored: true}
		}
	}
	if large.Scored {
		return large
	}
	return rest
}

// axisFail is empty when the axis is ordered, "axis-zeros" when the
// axis-point bytes are all zero, or "axis" for any other turn or flat run.
func axisFail(img []byte, a *record.Axis) string {
	if a.Addr == 0 || a.Count < 2 {
		return ""
	}
	step := 1
	if a.Bits == 16 {
		step = 2
	}
	off := int(opcode.FileOffset(a.Addr))
	n := a.Count * step
	if off < 0 || off+n > len(img) {
		return ""
	}
	raw := img[off : off+n]
	u := make([]int, a.Count)
	s := make([]int, a.Count)
	for i := range u {
		if step == 2 {
			w := uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
			u[i], s[i] = int(w), int(int16(w))
		} else {
			u[i], s[i] = int(raw[i]), int(int8(raw[i]))
		}
	}
	if monotonic(u) || monotonic(s) {
		return ""
	}
	if allZero(raw) {
		return "axis-zeros"
	}
	return "axis"
}

func monotonic(v []int) bool {
	up, down := true, true
	for i := 1; i < len(v); i++ {
		up = up && v[i] >= v[i-1]
		down = down && v[i] <= v[i-1]
	}
	return (up || down) && v[0] != v[len(v)-1]
}

type binBody struct {
	stem   string
	part   string
	img    []byte
	scored map[string]record.Map
}

// confident is the cell agreement of one map, 0 to 100, and the reason.
// Every peer that has the name is compared. The worst peer sets the percent.
func confident(img []byte, part string, m record.Map, peers []binBody, verified bool) (float64, string) {
	cells, _, raw, ok := bodyOf(img, part, m)
	if !ok {
		return 0, "body"
	}
	// The empty-body rule is for more than one cell of zeros.
	if cells > 1 && allZero(raw) {
		return zerosMatch(m, raw, peers)
	}
	if verified {
		return 100, "verified"
	}
	worstDiff, worstCells := 0, cells
	worstReason := ""
	compared := 0
	for _, p := range peers {
		other, ok := p.scored[m.Name]
		if !ok {
			continue
		}
		diff, n, ok := diffCells(img, part, m, p.img, p.part, other)
		if !ok {
			return 0, "peer-diff " + p.stem
		}
		compared++
		if worstReason == "" || diff*worstCells > worstDiff*n {
			worstDiff, worstCells = diff, n
			worstReason = fmt.Sprintf("peer-diff %d/%d %s", diff, n, p.stem)
			if diff == 0 {
				worstReason = "peer-same " + p.stem
			}
		}
	}
	if compared == 0 {
		return 0, "no-peer"
	}
	return 100 * float64(worstCells-worstDiff) / float64(worstCells), worstReason
}

func diffCells(img []byte, part string, a record.Map, pimg []byte, ppart string, b record.Map) (diff, cells int, ok bool) {
	ac, aw, ar, aok := bodyOf(img, part, a)
	bc, bw, br, bok := bodyOf(pimg, ppart, b)
	// Same cell count and disagreeing widths: one side took the 8-bit default.
	if aok && bok && ac == bc && aw != bw {
		a.Bits, b.Bits = 16, 16
		ac, aw, ar, aok = bodyOf(img, part, a)
		bc, bw, br, bok = bodyOf(pimg, ppart, b)
	}
	if !aok || !bok || ac != bc || aw != bw || len(ar) != len(br) {
		return 0, 0, false
	}
	step := aw / 8
	n := 0
	for i := 0; i < len(ar); i += step {
		if !bytes.Equal(ar[i:i+step], br[i:i+step]) {
			n++
		}
	}
	return n, ac, true
}

// sized is the locator shape, filled from config.Storage when a count or
// width was left at 0.
func sized(part string, m record.Map) (rows, cols, width int) {
	rows, cols, width = m.Rows, m.Cols, m.Bits
	cell, known := config.Storage(m.Name, part)
	if width != 8 && width != 16 {
		if known && (cell.Bits == 8 || cell.Bits == 16) {
			width = cell.Bits
		} else {
			width = 8
		}
	}
	if known {
		if rows == 0 && (cols == 0 || cell.Cols == 0 || cols == cell.Cols) {
			rows = cell.Rows
		}
		if cols == 0 && (rows == 0 || cell.Rows == 0 || rows == cell.Rows) {
			cols = cell.Cols
		}
	}
	return rows, cols, width
}

func bodyOf(img []byte, part string, m record.Map) (cells, width int, raw []byte, ok bool) {
	rows, cols, width := sized(part, m)
	switch {
	case rows == 0 && cols == 0 && m.X != nil && m.Y != nil && m.X.Count > 0 && m.Y.Count > 0:
		cells = m.X.Count * m.Y.Count
	case rows == 0 && cols == 0 && m.X != nil && m.X.Count > 0:
		cells = m.X.Count
	case rows == 0 && cols == 0 && m.Y != nil && m.Y.Count > 0:
		cells = m.Y.Count
	case rows == 0 && cols == 0:
		cells = 1
	case rows == 0:
		cells = cols
	case cols == 0:
		cells = rows
	default:
		cells = rows * cols
	}
	n := cells * width / 8
	off := int(opcode.FileOffset(m.Addr))
	if n == 0 || off < 0 || off+n > len(img) {
		return cells, width, nil, false
	}
	return cells, width, img[off : off+n], true
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// zerosMatch is high when every sibling that has this name is zero too.
// A body with no sibling is undefined.
func zerosMatch(m record.Map, raw []byte, peers []binBody) (float64, string) {
	var stems []string
	for _, p := range peers {
		other, ok := p.scored[m.Name]
		if !ok {
			continue
		}
		_, _, praw, pok := bodyOf(p.img, p.part, other)
		if !pok || len(praw) != len(raw) || !allZero(praw) {
			return 0, "zeros " + p.stem
		}
		stems = append(stems, p.stem)
	}
	if len(stems) == 0 {
		return 0, "no-peer"
	}
	return 100, "peer-same " + strings.Join(stems, ",")
}

func tunerMaps(want []string, dims map[string]int, maps []record.Map, rows []refRow, img []byte) map[string]record.Map {
	addrs := map[string]map[uint32]record.Map{}
	for _, m := range maps {
		if m.Name == "" {
			continue
		}
		off := opcode.FileOffset(m.Addr)
		if addrs[m.Name] == nil {
			addrs[m.Name] = map[uint32]record.Map{}
		}
		if prev, ok := addrs[m.Name][off]; !ok || mapAxis(m) || !mapAxis(prev) {
			addrs[m.Name][off] = m
		}
	}
	out := map[string]record.Map{}
	for _, n := range want {
		if len(addrs[n]) != 1 {
			continue
		}
		for _, m := range addrs[n] {
			if detected(m, dims, n, img) && referenceHit(m, rows) {
				out[n] = m
			}
		}
	}
	return out
}

// detected is a tuner hit: one address, each listed axis set, and each
// image axis ordered. A scalar needs only the address. A one-cell body
// of a listed curve also needs only the address. A turned or missing
// axis is a miss, the same as a locator miss.
func detected(m record.Map, dims map[string]int, name string, img []byte) bool {
	c, known := dims[name]
	if known && c == 0 {
		return true
	}
	if known {
		if !axesReady(m, dims, name) {
			return false
		}
	} else if !mapAxis(m) {
		return false
	}
	return img == nil || orderedAxes(img, m)
}

func orderedAxes(img []byte, m record.Map) bool {
	for _, a := range []*record.Axis{m.X, m.Y} {
		if a != nil && axisFail(img, a) != "" {
			return false
		}
	}
	return true
}

func loadDatasets(dir string) (map[string][]string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "datasets.yaml"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var groups map[string][]string
	if err := yaml.Unmarshal(b, &groups); err != nil {
		return nil, err
	}
	peers := map[string][]string{}
	for _, stems := range groups {
		for _, stem := range stems {
			var others []string
			for _, o := range stems {
				if o != stem {
					others = append(others, o)
				}
			}
			peers[stem] = others
		}
	}
	return peers, nil
}

// loadConfidenceSkip reads testdata/parity/confidence.yaml.
// A missing file leaves every scored name in the confidence score.
func loadConfidenceSkip(dir string) (map[string]struct{}, error) {
	b, err := os.ReadFile(filepath.Join(dir, "confidence.yaml"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Skip []string `yaml:"skip"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("confidence skip: %w", err)
	}
	out := make(map[string]struct{}, len(doc.Skip))
	for _, n := range doc.Skip {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if _, ok := out[n]; ok {
			return nil, fmt.Errorf("confidence skip: %s repeated", n)
		}
		out[n] = struct{}{}
	}
	return out, nil
}

func omitNames(names []string, skip map[string]struct{}) []string {
	if len(skip) == 0 {
		return names
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if _, ok := skip[n]; !ok {
			out = append(out, n)
		}
	}
	return out
}
