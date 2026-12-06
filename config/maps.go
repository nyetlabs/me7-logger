package config

import (
	"fmt"
	"strconv"

	"gopkg.in/yaml.v3"

	"go.nyet.org/me7-logger/mapfile"
	"go.nyet.org/me7-logger/record"
)

// LoadMaps reads config/maps.yaml.
// path empty uses the shipped file.
// One caller and distance may not be repeated.
func LoadMaps(path string) ([]record.Call, error) {
	label := configLabel(path, MapsFile)
	b, err := Read(path, MapsFile)
	if err != nil {
		return nil, err
	}
	return ParseMaps(b, label)
}

// ParseMaps reads a maps list. name is used in errors.
// at is a distance from the caller label, even, and not an address.
// Two rows may share a name. One caller and distance may not.
func ParseMaps(raw []byte, name string) ([]record.Call, error) {
	var doc struct {
		Maps []mapRow `yaml:"maps"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Maps == nil {
		return nil, fmt.Errorf("%s: missing maps list", name)
	}
	return compileMapRows(doc.Maps, name)
}

type mapRow struct {
	Name   string `yaml:"name"`
	Caller string `yaml:"caller"`
	At     atList `yaml:"at"`
	Interp string `yaml:"interp"`
	Rows   int    `yaml:"rows"`
	YBits  int    `yaml:"ybits"`
	YTable string `yaml:"ytable"`
}

// atList is one distance or several on the same caller and interp.
type atList []string

func (a *atList) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		*a = atList{node.Value}
		return nil
	case yaml.SequenceNode:
		if len(node.Content) == 0 {
			return fmt.Errorf("at wants a distance")
		}
		vals := make(atList, 0, len(node.Content))
		for _, c := range node.Content {
			if c.Kind != yaml.ScalarNode {
				return fmt.Errorf("at wants a distance")
			}
			vals = append(vals, c.Value)
		}
		*a = vals
		return nil
	default:
		return fmt.Errorf("at wants a distance or a list")
	}
}

func compileMapRows(rows []mapRow, name string) ([]record.Call, error) {
	seen := map[[2]string]string{}
	out := make([]record.Call, 0, len(rows))
	for _, r := range rows {
		if r.Name == "" || r.Caller == "" || r.Interp == "" || len(r.At) == 0 {
			return nil, fmt.Errorf("%s: a map needs name, caller, at, and interp", name)
		}
		if (r.YTable == "") != (r.Rows == 0) {
			return nil, fmt.Errorf("%s: %s: ytable and rows are set together", name, r.Name)
		}
		ybits := r.YBits
		if r.YTable != "" && ybits == 0 {
			ybits = 8
		}
		if ybits != 0 && ybits != 8 && ybits != 16 {
			return nil, fmt.Errorf("%s: %s: ybits is 8 or 16", name, r.Name)
		}
		for _, raw := range r.At {
			at, err := mapfile.ParseUint(raw)
			if err != nil {
				return nil, fmt.Errorf("%s: %s: at: %w", name, r.Name, err)
			}
			if at == 0 || at%2 != 0 {
				return nil, fmt.Errorf("%s: %s: at must be a positive even distance", name, r.Name)
			}
			key := [2]string{r.Caller, strconv.Itoa(int(at))}
			if prev, ok := seen[key]; ok {
				return nil, fmt.Errorf("%s: %s and %s share %s+0x%X", name, prev, r.Name, r.Caller, at)
			}
			seen[key] = r.Name
			out = append(out, record.Call{
				Name: r.Name, Caller: r.Caller, At: int(at), Interp: r.Interp,
				Rows: r.Rows, YBits: ybits, YTable: r.YTable,
			})
		}
	}
	return out, nil
}
