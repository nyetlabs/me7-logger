package parity

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"go.nyet.org/xdfkit/canon"
	"go.nyet.org/xdfkit/lint"
	"go.nyet.org/xdfkit/model"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/info/generate"
	"go.nyet.org/me7-logger/record"
)

// Packed is one published definition and the flash image it belongs to.
type Packed struct {
	Stem string
	Img  []byte
	Def  []byte
}

// GradePacked scores the tuner list against each published definition.
// A name counts when that definition stores it. A curve or a map needs
// each listed axis, including an ordinal one, and each image axis ordered.
// A one-cell constant counts without an axis. A second copy of the same
// name still counts. The star uses the definition's origin.
// Confidence reads those bodies from the image. Concerns counts tuner maps
// in the definition that have a locator, shape, or scale problem, plus
// maps named by a remaining lint finding. The grade is x/y: maps with a
// problem other than shape or a same-span alias, then that total. A stem
// with no definition is left out.
func GradePacked(dir string, packed []Packed) ([]Image, error) {
	blocks, err := loadBlocks()
	if err != nil {
		return nil, err
	}
	lists, err := loadNames(dir, blocks)
	if err != nil {
		return nil, err
	}
	if len(lists.tuner) == 0 {
		return nil, nil
	}
	mem, err := loadMemory(dir)
	if err != nil {
		return nil, err
	}
	if err := mem.cover(blocks); err != nil {
		return nil, err
	}
	absent, err := loadAbsent(dir, blocks, lists.dims, mem.geom)
	if err != nil {
		return nil, err
	}
	type held struct {
		stem  string
		prov  *model.Provenance
		img   []byte
		maps  []record.Map
		model model.Model
		dims  map[string]int
	}
	var rows []held
	for _, p := range packed {
		if len(p.Def) == 0 {
			continue
		}
		maps, prov, pack, err := mapsFromDef(p.Def)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Stem, err)
		}
		// A published file may store two copies of one name. Either copy
		// is the map the zip contains, so the grade keeps one.
		maps = uniqueStored(maps, lists.dims)
		rows = append(rows, held{stem: p.Stem, prov: prov, img: p.Img, maps: maps, model: pack, dims: publishedDims(maps, lists.dims)})
	}
	slices.SortFunc(rows, func(a, b held) int { return strings.Compare(a.stem, b.stem) })
	out := make([]Image, len(rows))
	byStem := map[string]held{}
	for i, h := range rows {
		byStem[h.stem] = h
		res, err := generate.Generate(generate.Options{Image: h.img, ImageName: h.stem + ".bin", Scale: "off"})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", h.stem, err)
		}
		blk := res.Layout
		scored := tunerMaps(lists.forBlock(blk), h.dims, h.maps, nil, h.img)
		gone := absent[blk]
		tier := nameGrade(lists.tier, lists.byBlock[blk], lists.any, tierHit(scored, h.dims, gone, h.img))
		if blk == "" {
			tier = "-"
		}
		out[i] = Image{
			Name:       h.stem + ".bin",
			Tier:       tier,
			NoDef:      noDef(tier, h.prov),
			Provenance: h.prov,
			Axis:       scoreAxes(scored, h.dims),
			Block:      countScored(lists.byBlock[blk], scored),
			Layout:     blk, LayoutOverride: res.LayoutOverride,
		}
	}
	groups, err := loadDatasets(dir)
	if err != nil {
		return nil, err
	}
	skip, err := loadConfidenceSkip(dir)
	if err != nil {
		return nil, err
	}
	for n := range skip {
		if !slices.Contains(lists.tuner, n) {
			return nil, fmt.Errorf("confidence skip: %s is not a tuner name", n)
		}
	}
	confTuner := omitNames(lists.tuner, skip)
	for i, h := range rows {
		var peers []binBody
		for _, stem := range groups[h.stem] {
			o, ok := byStem[stem]
			if !ok {
				continue
			}
			peers = append(peers, binBody{
				stem: stem, part: partOf(stem), img: o.img, scored: tunerMaps(lists.tuner, o.dims, o.maps, nil, o.img),
			})
		}
		var byName map[string]Conf
		out[i].Confidence, byName = scoreConfidence(confTuner, h.dims, h.img, partOf(h.stem), h.maps, nil, peers, h.prov != nil && h.prov.Verified)
		out[i].ConfByName = byName
		out[i].concerns = listConcerns(h.model, h.img, partOf(h.stem), lists.tuner, byName, peers)
		if err := out[i].AddLint(h.model, h.img); err != nil {
			return nil, fmt.Errorf("%s: %w", h.stem, err)
		}
	}
	return out, nil
}

// AddLint adds each remaining lint finding to the maps it names.
// A same-span pair stays in the hover and does not raise the hard count.
// An image with no Bosch family is left unchanged.
func (im *Image) AddLint(pack model.Model, img []byte) error {
	if _, _, err := lint.Family(img); err != nil {
		im.Concerns = len(im.concerns)
		return nil
	}
	f, err := pack.KP(nil)
	if err != nil {
		return err
	}
	r, err := lint.Lint(f, img, lint.Options{})
	if err != nil {
		return err
	}
	at := map[string]int{}
	for i, c := range im.concerns {
		at[c.name] = i
	}
	for _, fd := range r.Findings {
		issue := fd.Rule
		if fd.Rule == "MP02" && strings.Contains(fd.Message, "same span") {
			issue = "same span"
		}
		for _, ref := range fd.Maps {
			name := ref.Key
			if name == "" {
				name = ref.ID
			}
			if name == "" {
				name = ref.Name
			}
			if name == "" {
				continue
			}
			i, ok := at[name]
			if !ok {
				i = len(im.concerns)
				at[name] = i
				im.concerns = append(im.concerns, mapConcern{name: name})
			}
			if !slices.Contains(im.concerns[i].issues, issue) {
				im.concerns[i].issues = append(im.concerns[i].issues, issue)
			}
		}
	}
	im.Concerns = len(im.concerns)
	return nil
}

// ConcernGrade is x/y: maps with a concern other than shape or a same-span alias, then every concerned map.
func (im Image) ConcernGrade() string {
	return fmt.Sprintf("%d/%d", hardConcerns(im.concerns), im.Concerns)
}

func hardConcerns(cs []mapConcern) int {
	n := 0
	for _, c := range cs {
		for _, issue := range c.issues {
			if issue != "shape" && issue != "same span" {
				n++
				break
			}
		}
	}
	return n
}

// HasLint reports whether a remaining lint finding named a map.
func (im Image) HasLint() bool {
	for _, c := range im.concerns {
		for _, issue := range c.issues {
			if issue == "same span" || lint.Known(issue) {
				return true
			}
		}
	}
	return false
}

// ConcernTitle is the hover text: maps grouped by issue.
func (im Image) ConcernTitle() string {
	if im.Concerns == 0 {
		return "No tuner map concerns"
	}
	byIssue := map[string][]string{}
	for _, c := range im.concerns {
		for _, issue := range c.issues {
			byIssue[issue] = append(byIssue[issue], c.name)
		}
	}
	var lines []string
	for _, issue := range concernOrder {
		names := byIssue[issue]
		if len(names) == 0 {
			continue
		}
		sort.Strings(names)
		lines = append(lines, issue+": "+strings.Join(names, ", "))
		delete(byIssue, issue)
	}
	var rest []string
	for issue := range byIssue {
		rest = append(rest, issue)
	}
	sort.Strings(rest)
	if i := slices.Index(rest, "same span"); i > 0 {
		rest = append([]string{"same span"}, append(rest[:i], rest[i+1:]...)...)
	}
	for _, issue := range rest {
		names := byIssue[issue]
		sort.Strings(names)
		lines = append(lines, issue+": "+strings.Join(names, ", "))
	}
	return strings.Join(lines, "\n")
}

var concernOrder = []string{
	"body unreadable", "zero body",
	"missing x axis", "missing y axis",
	"no scale", "no x scale", "no y scale",
	"cannot compare", "shape",
}

type mapConcern struct {
	name   string
	issues []string
}

// listConcerns is the tuner maps in pack that have at least one concern.
func listConcerns(pack model.Model, img []byte, part string, tuner []string, byName map[string]Conf, peers []binBody) []mapConcern {
	want := map[string]bool{}
	for _, n := range tuner {
		want[n] = true
	}
	names := defNames(pack)
	seen := map[string]bool{}
	var out []mapConcern
	for i, o := range pack.Objects {
		name := names[i]
		if o == nil || name == "" || !want[name] || seen[name] {
			continue
		}
		seen[name] = true
		if issues := mapIssues(o, name, img, part, byName[name], peers); len(issues) > 0 {
			out = append(out, mapConcern{name: name, issues: issues})
		}
	}
	return out
}

func mapIssues(o *model.Object, name string, img []byte, part string, c Conf, peers []binBody) []string {
	var issues []string
	m := recMap(o, name)
	cells, _, raw, ok := bodyOf(img, part, m)
	if !ok {
		issues = append(issues, "body unreadable")
	} else if cells > 1 && allZero(raw) && peerNonZero(m, peers) {
		issues = append(issues, "zero body")
	}
	if shapeDiffers(name, part, o) {
		issues = append(issues, "shape")
	}
	if cannotCompare(c.Reason) {
		issues = append(issues, "cannot compare")
	}
	return append(issues, GapNotes(o, name, func(role string, bits int) bool {
		return scaleWanted(name, role, bits)
	})...)
}

func recMap(o *model.Object, name string) record.Map {
	m := record.Map{Name: name, Addr: uint32(o.Address), Bits: o.Data.Bits, Signed: o.Data.Signed, Rows: o.Rows, Cols: o.Cols, Unit: o.Value.Units}
	m.X, m.Y = recAxis(o.X, o.Cols), recAxis(o.Y, o.Rows)
	return m
}

func shapeDiffers(name, part string, o *model.Object) bool {
	cell, ok := config.Storage(name, part)
	if !ok {
		return false
	}
	return cell.Bits != 0 && o.Data.Bits != 0 && cell.Bits != o.Data.Bits ||
		cell.Rows != 0 && o.Rows != 0 && cell.Rows != o.Rows ||
		cell.Cols != 0 && o.Cols != 0 && cell.Cols != o.Cols
}

// peerNonZero is true when a sibling stores this name with a readable body
// that is not all zeros. A shared empty table is not a concern.
func peerNonZero(m record.Map, peers []binBody) bool {
	for _, p := range peers {
		other, ok := p.scored[m.Name]
		if !ok {
			continue
		}
		_, _, praw, pok := bodyOf(p.img, p.part, other)
		if pok && !allZero(praw) {
			return true
		}
	}
	return false
}

func cannotCompare(reason string) bool {
	rest, ok := strings.CutPrefix(reason, "peer-diff ")
	if !ok {
		return false
	}
	_, _, _, detail := splitPeerDetail(rest)
	return !detail
}

// GapNotes is a missing image axis, or a cell or image axis left raw when
// wantScale says a scale is expected. A one-cell 1d is a scalar with no axis.
// An ordinal axis is not a missing scale. A bitmap never gets a scale note.
// ESKONF is a raw byte string and is not a missing scale either.
func GapNotes(o *model.Object, name string, wantScale func(role string, bits int) bool) []string {
	var g []string
	for _, ax := range []struct {
		w string
		a *model.Axis
		n bool
	}{
		{"x", o.X, o.Shape == "2d" || o.Shape == "1d" && max(o.Rows, 1)*o.Cols > 1},
		{"y", o.Y, o.Shape == "2d"},
	} {
		if ax.n && (ax.a == nil || ax.a.Source == "" || ax.a.Source == "unknown") {
			g = append(g, "missing "+ax.w+" axis")
		}
		if ax.a != nil && ax.a.Source == "image" && config.BlankScale(ax.a.Value) &&
			wantScale(ax.w, axisBits(ax.a, o.Data.Bits)) {
			g = append(g, "no "+ax.w+" scale")
		}
	}
	if config.BlankScale(o.Value) && name != "ESKONF" && !config.Bitmap(name) && wantScale("z", cellBits(o, name)) {
		g = append(g, "no scale")
	}
	return g
}

func scaleWanted(name, role string, bits int) bool {
	if bits == 0 {
		bits = 8
	}
	_, ok := config.Conversion(name, role, bits, 0)
	return ok
}

func cellBits(o *model.Object, name string) int {
	if o.Data.Bits != 0 {
		return o.Data.Bits
	}
	if cell, ok := config.Storage(name, ""); ok && cell.Bits != 0 {
		return cell.Bits
	}
	return 8
}

func axisBits(a *model.Axis, cell int) int {
	if a != nil && a.Data != nil && a.Data.Bits != 0 {
		return a.Data.Bits
	}
	if cell != 0 {
		return cell
	}
	return 8
}

// mapsFromDef reads a published model. Addresses stay file offsets.
// The name is the same one parseModel would use.
func mapsFromDef(b []byte) ([]record.Map, *model.Provenance, model.Model, error) {
	var m model.Model
	if err := canon.Unmarshal(b, &m); err != nil {
		return nil, nil, model.Model{}, err
	}
	if err := m.Check(); err != nil {
		return nil, nil, model.Model{}, err
	}
	return modelMaps(m), m.Provenance, m, nil
}

// modelMaps is each named object of a model as a map, at its file offset.
func modelMaps(m model.Model) []record.Map {
	names := defNames(m)
	var maps []record.Map
	for i, o := range m.Objects {
		if o == nil || names[i] == "" {
			continue
		}
		maps = append(maps, recMap(o, names[i]))
	}
	return maps
}

func defNames(m model.Model) []string {
	titles := objectTitles(m.Objects)
	nameOf := titleNamer(titles)
	names := make([]string, len(m.Objects))
	for i := range m.Objects {
		names[i] = nameOf(titles[i])
	}
	return names
}

// uniqueStored keeps one qualifying copy of each name. A scalar needs no
// axis. A curve or a map needs one, including an ordinal axis, unless the
// file stored it as one cell. A name the tuner list does not have is left out.
func uniqueStored(maps []record.Map, dims map[string]int) []record.Map {
	seen := map[string]bool{}
	var out []record.Map
	for _, m := range maps {
		if m.Name == "" || seen[m.Name] {
			continue
		}
		c, known := dims[m.Name]
		if !known || !storedHit(m, c) {
			continue
		}
		seen[m.Name] = true
		out = append(out, m)
	}
	return out
}

// publishedDims lets a listed curve count as a one-cell scalar.
func publishedDims(maps []record.Map, dims map[string]int) map[string]int {
	out := make(map[string]int, len(dims))
	for k, v := range dims {
		out[k] = v
	}
	for _, m := range maps {
		if _, ok := out[m.Name]; ok && !mapAxis(m) && m.Cols == 1 && m.Rows <= 1 {
			out[m.Name] = 0
		}
	}
	return out
}

func storedHit(m record.Map, axes int) bool {
	if mapAxis(m) || axes == 0 || m.X != nil || m.Y != nil {
		return true
	}
	return m.Rows <= 1 && m.Cols <= 1
}

func recAxis(a *model.Axis, count int) *record.Axis {
	if a != nil && a.Source == "ordinal" {
		bits := 0
		if a.Data != nil {
			bits = a.Data.Bits
		}
		return &record.Axis{Count: count, Bits: bits}
	}
	if !located(a) {
		return nil
	}
	return &record.Axis{Addr: uint32(*a.Address), Count: count, Bits: a.Data.Bits, Unit: a.Value.Units}
}
