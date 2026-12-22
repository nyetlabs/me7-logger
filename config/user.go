package config

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"

	"go.nyet.org/me7-logger/mapfile"
	"go.nyet.org/me7-logger/needle"
)

// LoadMeasures reads the measurement list.
// Conversions come from units.yaml, then this file.
// A row with an address is an error. Omitted size, bitmask, unit, signed,
// inverse, factor, and offset are DefaultSize, 0, "", false, false, 1, and 0.
// A named conversion fills the omitted fields it sets. A size and unit then
// fill omitted signed, inverse, factor, and offset. A named conversion is
// not that size+unit default, so its unit may be "". A single-bit bitmask
// does not use the size+unit table.
// needle_hex on the row locates the mem operand. A row with no needle is a stub.
// The stub does not locate. The catalog or a signature can still write the name.
func LoadMeasures(measPath, namesPath string) ([]Measure, error) {
	label := configLabel(measPath, MeasuresFile)
	b, err := Read(measPath, MeasuresFile)
	if err != nil {
		return nil, err
	}
	root, err := parseRoot(b, label)
	if err != nil {
		return nil, err
	}
	measNode, ok := root["measurements"]
	if !ok {
		return nil, fmt.Errorf("%s: missing measurements list", label)
	}
	rows, err := applyMeasurements(measNode, label)
	if err != nil {
		return nil, err
	}
	convs, err := conversionTable(measPath, namesPath)
	if err != nil {
		return nil, err
	}
	if err := fillConversions(rows, convs); err != nil {
		return nil, err
	}
	out := make([]Measure, len(rows))
	for i := range rows {
		out[i] = rows[i].done()
	}
	return out, nil
}

// LoadNeedles reads the needle file.
func LoadNeedles(path string) ([]needle.Needle, error) {
	b, err := Read(path, NeedlesFile)
	if err != nil {
		return nil, err
	}
	return needle.Parse(b, NeedlesFile)
}

func configLabel(path, name string) string {
	if path == "" || path == filepath.Join(Dir(), name) {
		return name
	}
	return path
}

// LoadScales reads the shared conversions from units.yaml and the measurement
// file. A catalog row uses a scale only when its size matches.
func LoadScales(measPath, namesPath string) (map[mapfile.ScaleKey]mapfile.Scale, error) {
	tab, err := conversionTable(measPath, namesPath)
	if err != nil {
		return nil, err
	}
	out := make(map[mapfile.ScaleKey]mapfile.Scale, len(tab.byScale))
	for k, c := range tab.byScale {
		out[mapfile.ScaleKey{Size: k.size, Unit: k.unit}] = mapfile.Scale{
			Signed: c.v.Signed, Inverse: c.v.Inverse, A: c.v.Factor, B: c.v.Offset,
			SetSigned: c.set&bitSigned != 0, SetInverse: c.set&bitInverse != 0,
			SetA: c.set&bitFactor != 0, SetB: c.set&bitOffset != 0,
		}
	}
	return out, nil
}

func conversionTable(measPath, namesPath string) (convTable, error) {
	namesLabel := configLabel(namesPath, NamesFile)
	nb, err := Read(namesPath, NamesFile)
	if err != nil {
		return convTable{}, err
	}
	namesDoc, err := documentFields(nb, namesLabel)
	if err != nil {
		return convTable{}, err
	}
	var tab convTable
	n, ok := namesDoc["units"]
	if !ok {
		n, ok = namesDoc["conversions"]
	}
	if ok {
		tab, err = applyConversions(tab, n, namesLabel)
		if err != nil {
			return convTable{}, err
		}
	}
	measLabel := configLabel(measPath, MeasuresFile)
	mb, err := Read(measPath, MeasuresFile)
	if err != nil {
		return convTable{}, err
	}
	measDoc, err := parseRoot(mb, measLabel)
	if err != nil {
		return convTable{}, err
	}
	if n, ok := measDoc["conversions"]; ok {
		tab, err = applyConversions(tab, n, measLabel)
		if err != nil {
			return convTable{}, err
		}
	}
	return tab, nil
}

func parseRoot(b []byte, name string) (map[string]*yaml.Node, error) {
	fields, err := documentFields(b, name)
	if err != nil {
		return nil, err
	}
	if k := stray(fields, []string{"conversions", "measurements"}); k != "" {
		return nil, fmt.Errorf("%s: unknown field %s", name, k)
	}
	return fields, nil
}

func documentFields(b []byte, name string) (map[string]*yaml.Node, error) {
	if len(strings.TrimSpace(string(b))) == 0 {
		return map[string]*yaml.Node{}, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, fmt.Errorf("%s: expected one document", name)
	}
	n := doc.Content[0]
	if n.Kind == yaml.ScalarNode && (n.Tag == "!!null" || n.Value == "") {
		return map[string]*yaml.Node{}, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: expected a mapping", name)
	}
	fields, err := needle.MappingFields(n)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return fields, nil
}

type convKey struct {
	size int
	unit string
}

// vals field order is the bit index. copyBits walks the fields in that order.
type vals struct {
	Size            int
	Unit            string
	Signed, Inverse bool
	Factor, Offset  float64
	Min, Max        float64
}

type bits uint

const (
	bitSize bits = 1 << iota
	bitUnit
	bitSigned
	bitInverse
	bitFactor
	bitOffset
	bitMin
	bitMax
)

const measureBits = bitSize | bitUnit | bitSigned | bitInverse | bitFactor | bitOffset

// conversion is one scale. A name is selected by a row. A conversion
// without a name is the size+unit default. A named conversion is not
// also that default, so unit "" can be the torque word and the speed word.
type conversion struct {
	name string
	v    vals
	set  bits
	// scaleOnly is a second factor for tuner maps. It does not replace the
	// measurement row for this width and unit.
	scaleOnly bool
}

type convTable struct {
	byScale map[convKey]conversion
	byName  map[string]conversion
}

func applyConversions(dst convTable, n *yaml.Node, file string) (convTable, error) {
	if n.Kind != yaml.SequenceNode {
		return convTable{}, fmt.Errorf("%s: conversions must be a list", file)
	}
	if dst.byScale == nil {
		dst.byScale = map[convKey]conversion{}
	}
	if dst.byName == nil {
		dst.byName = map[string]conversion{}
	}
	for _, item := range n.Content {
		key, conv, err := parseConversion(item, file)
		if err != nil {
			return convTable{}, err
		}
		if conv.scaleOnly && conv.name == "" {
			continue
		}
		if conv.name != "" {
			dst.byName[conv.name] = mergeConversion(dst.byName[conv.name], conv)
			continue
		}
		dst.byScale[key] = mergeConversion(dst.byScale[key], conv)
	}
	return dst, nil
}

func mergeConversion(dst, src conversion) conversion {
	if src.name != "" {
		dst.name = src.name
	}
	copyBits(&dst.v, &src.v, src.set)
	dst.set |= src.set
	return dst
}

func copyBits(dst, src *vals, which bits) {
	dv := reflect.ValueOf(dst).Elem()
	sv := reflect.ValueOf(src).Elem()
	for i := 0; i < dv.NumField(); i++ {
		if which&bits(1<<i) == 0 {
			continue
		}
		dv.Field(i).Set(sv.Field(i))
	}
}

var convKeys = []string{
	"name", "size", "bits", "unit", "signed", "inverse", "factor", "offset", "min", "max",
	"z", "x", "y", "precision", "radix", "clock", "reciprocal", "maps",
}

func parseConversion(n *yaml.Node, file string) (convKey, conversion, error) {
	fields, err := needle.MappingFields(n)
	if err != nil {
		return convKey{}, conversion{}, fmt.Errorf("%s: %w", file, err)
	}
	if k := stray(fields, convKeys); k != "" {
		return convKey{}, conversion{}, fmt.Errorf("%s: conversion: unknown field %s", file, k)
	}
	var c conversion
	if node, ok := fields["name"]; ok {
		if err = decodeScalar(node, &c.name); err != nil || c.name == "" {
			return convKey{}, conversion{}, fmt.Errorf("%s: conversion needs a name", file)
		}
	}
	if _, ok := fields["unit"]; !ok && c.name == "" {
		return convKey{}, conversion{}, fmt.Errorf("%s: conversion needs a unit", file)
	}
	size := DefaultSize
	if node, fromBits, ok := widthKey(fields); ok {
		var width int
		if err = decodeScalar(node, &width); err != nil || (fromBits && width%8 != 0) {
			if fromBits {
				return convKey{}, conversion{}, fmt.Errorf("%s: conversion bits must be a multiple of 8", file)
			}
			return convKey{}, conversion{}, fmt.Errorf("%s: conversion size: %w", file, err)
		}
		if fromBits {
			width /= 8
		}
		size = width
		c.v.Size = size
		c.set |= bitSize
	}
	if c.name == "" {
		c.v.Size = size
	}
	got, err := assign(fields, []slot{
		{"unit", bitUnit, &c.v.Unit},
		{"maps", 0, &c.scaleOnly},
		{"signed", bitSigned, &c.v.Signed},
		{"inverse", bitInverse, &c.v.Inverse},
		{"factor", bitFactor, &c.v.Factor},
		{"offset", bitOffset, &c.v.Offset},
		{"min", bitMin, &c.v.Min},
		{"max", bitMax, &c.v.Max},
	})
	if err != nil {
		return convKey{}, conversion{}, fmt.Errorf("%s: conversion %w", file, err)
	}
	c.set |= got
	return convKey{size: size, unit: c.v.Unit}, c, nil
}

type measureDraft struct {
	m          Measure
	v          vals
	set        bits
	conversion string
}

func (d measureDraft) done() Measure {
	m := d.m
	m.Size = d.v.Size
	m.Unit = d.v.Unit
	m.Signed = d.v.Signed
	m.Inverse = d.v.Inverse
	m.A = d.v.Factor
	m.B = d.v.Offset
	m.Stub = m.Needle == nil
	return m
}

func applyMeasurements(n *yaml.Node, file string) ([]measureDraft, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: measurements must be a list", file)
	}
	var rows []measureDraft
	for _, item := range n.Content {
		d, err := parseMeasurement(item, file)
		if err != nil {
			return nil, err
		}
		rows = append(rows, d)
	}
	return rows, nil
}

var measKeys = []string{
	"name", "note", "size", "bitmask", "unit", "signed", "inverse",
	"factor", "offset", "alias", "comment", "address", "conversion",
	"needle_hex", "mask_hex", "back_up", "unique", "entry_after", "bit",
}

func parseMeasurement(n *yaml.Node, file string) (measureDraft, error) {
	fields, err := needle.MappingFields(n)
	if err != nil {
		return measureDraft{}, fmt.Errorf("%s: %w", file, err)
	}
	if k := stray(fields, measKeys); k != "" {
		return measureDraft{}, fmt.Errorf("%s: measurement: unknown field %s", file, k)
	}
	nameNode, ok := fields["name"]
	if !ok {
		return measureDraft{}, fmt.Errorf("%s: measurement missing name", file)
	}
	var name string
	if err = decodeScalar(nameNode, &name); err != nil || name == "" {
		return measureDraft{}, fmt.Errorf("%s: measurement missing name", file)
	}
	if _, ok := fields["address"]; ok {
		return measureDraft{}, fmt.Errorf("%s: %s: fixed address is not accepted; add needle_hex or leave the row a stub", file, name)
	}
	// Omitted size, bitmask, unit, signed, inverse, factor, and offset are
	// DefaultSize, 0, "", false, false, 1, and 0. set stays false so a
	// size+unit pair can still replace signed, inverse, factor, and offset.
	d := measureDraft{m: Measure{Name: name}, v: vals{Size: DefaultSize, Factor: 1}}
	got, err := assign(fields, []slot{
		{"note", 0, &d.m.Note},
		{"size", bitSize, &d.v.Size},
		{"bitmask", 0, &d.m.Bitmask},
		{"unit", bitUnit, &d.v.Unit},
		{"signed", bitSigned, &d.v.Signed},
		{"inverse", bitInverse, &d.v.Inverse},
		{"factor", bitFactor, &d.v.Factor},
		{"offset", bitOffset, &d.v.Offset},
		{"alias", 0, &d.m.Alias},
		{"comment", 0, &d.m.Comment},
		{"bit", 0, &d.m.Bit},
	})
	if err != nil {
		return measureDraft{}, fmt.Errorf("%s: %s: %w", file, name, err)
	}
	d.set = got
	if node, ok := fields["conversion"]; ok {
		if err = decodeScalar(node, &d.conversion); err != nil || d.conversion == "" {
			return measureDraft{}, fmt.Errorf("%s: %s: conversion needs a name", file, name)
		}
	}
	if hasNeedle(fields) {
		compiled, err := needle.FromYAML(n, file)
		if err != nil {
			return measureDraft{}, err
		}
		if _, ok := fields["back_up"]; !ok {
			compiled.BackUp = DefaultMeasureBackUp
		}
		d.m.Needle = &compiled
	}
	return d, nil
}

func hasNeedle(fields map[string]*yaml.Node) bool {
	for _, k := range []string{"needle_hex", "mask_hex", "back_up", "unique", "entry_after"} {
		if _, ok := fields[k]; ok {
			return true
		}
	}
	return false
}

// fillConversions writes a named conversion onto omitted fields, then the
// size+unit table onto omitted signed, inverse, factor, and offset.
// A named conversion is not a size+unit default. Its unit may be "".
// A field the row sets is kept. A single-bit mask skips the size+unit table.
// Fields still omitted stay at bitmask 0, unit "", signed false, inverse
// false, factor 1, and offset 0.
func fillConversions(rows []measureDraft, tab convTable) error {
	for i := range rows {
		if rows[i].conversion != "" {
			c, ok := tab.byName[rows[i].conversion]
			if !ok {
				return fmt.Errorf("measurement %s: unknown conversion %s", rows[i].m.Name, rows[i].conversion)
			}
			applyNamed(&rows[i], c)
		}
		if singleBit(rows[i].m.Bitmask) {
			if rows[i].set&bitFactor == 0 {
				rows[i].v.Factor = 1
			}
			continue
		}
		c, ok := tab.byScale[convKey{rows[i].v.Size, rows[i].v.Unit}]
		if !ok {
			continue
		}
		copyBits(&rows[i].v, &c.v, (bitSigned|bitInverse|bitFactor|bitOffset)&^rows[i].set&c.set)
	}
	return nil
}

func applyNamed(row *measureDraft, c conversion) {
	take := measureBits & c.set &^ row.set
	copyBits(&row.v, &c.v, take)
	row.set |= take
}

func singleBit(mask uint16) bool {
	return mask != 0 && mask&(mask-1) == 0
}

func scalarBitmask(n *yaml.Node) (uint16, error) {
	if n.Kind != yaml.ScalarNode {
		return 0, fmt.Errorf("expected a bitmask")
	}
	s := strings.TrimSpace(n.Value)
	if s == "" || s == "~" || s == "null" {
		return 0, nil
	}
	v, err := mapfile.ParseUint(s)
	if err != nil {
		return 0, err
	}
	if v > 0xffff {
		return 0, fmt.Errorf("%s does not fit in a bitmask", n.Value)
	}
	return uint16(v), nil
}

// slot is one YAML key. A zero bit is stored and not tracked as set.
type slot struct {
	key string
	bit bits
	dst any
}

func assign(fields map[string]*yaml.Node, slots []slot) (bits, error) {
	var set bits
	for _, s := range slots {
		n, ok := fields[s.key]
		if !ok {
			continue
		}
		if err := decodeScalar(n, s.dst); err != nil {
			return 0, fmt.Errorf("%s: %w", s.key, err)
		}
		set |= s.bit
	}
	return set, nil
}

func stray(fields map[string]*yaml.Node, allow []string) string {
	ok := make(map[string]struct{}, len(allow))
	for _, k := range allow {
		ok[k] = struct{}{}
	}
	for k := range fields {
		if _, yes := ok[k]; !yes {
			return k
		}
	}
	return ""
}

// widthKey is bits when that key is present, otherwise size.
func widthKey(fields map[string]*yaml.Node) (n *yaml.Node, fromBits, ok bool) {
	if n, ok = fields["bits"]; ok {
		return n, true, true
	}
	n, ok = fields["size"]
	return n, false, ok
}

func decodeScalar(n *yaml.Node, dst any) error {
	switch p := dst.(type) {
	case *string, *bool, *int, *[]string:
		return n.Decode(dst)
	case *float64:
		return decodeRatio(n, p)
	case **float64:
		var v float64
		if err := decodeRatio(n, &v); err != nil {
			return err
		}
		*p = &v
		return nil
	case *uint16:
		v, err := scalarBitmask(n)
		if err != nil {
			return err
		}
		*p = v
		return nil
	default:
		return fmt.Errorf("bad field")
	}
}

func decodeRatio(n *yaml.Node, dst *float64) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("expected a number")
	}
	v, err := mapfile.ParseRatio(n.Value)
	if err != nil {
		return err
	}
	*dst = v
	return nil
}
