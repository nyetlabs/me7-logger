// Package groups loads config/groups.yaml for me7logger.
// A file in config/ beside the executable, symlinks resolved, overrides the
// copy embedded at build time.
package groups

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"gopkg.in/yaml.v3"
)

//go:embed groups.yaml
var embedded []byte

const fileName = "groups.yaml"

// Dir is config/ beside the executable, symlinks resolved when they can be.
var dir = sync.OnceValue(func() string { return dirFor(os.Executable) })

func dirFor(exe func() (string, error)) string {
	p, err := exe()
	if err != nil {
		return "config"
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Join(filepath.Dir(p), "config")
}

// Member is one Bosch name in a log group. Optional names that this image
// does not have are skipped.
type Member struct {
	Name     string
	Optional bool
}

// Watch is one logged name whose scaled value warns, then slows the sample rate.
type Watch struct {
	Name       string
	Warn, Slow float64
}

// Groups is the log-channel index from groups.yaml. Of lists the groups a
// name belongs to, in file order. By lists members in file order.
// Every expands to each measurement in the .ecu. Quiet skips a missing name.
type Groups struct {
	Of    map[string][]string
	By    map[string][]Member
	Every map[string]bool
	Quiet map[string]bool
	Watch []Watch
}

// Load reads groups.yaml. An empty path uses the shipped file.
func Load(path string) (Groups, error) {
	b, err := read(path)
	if err != nil {
		return Groups{}, err
	}
	return Parse(b, fileName)
}

func read(path string) ([]byte, error) {
	def := filepath.Join(dir(), fileName)
	if path == "" || path == def {
		if path == "" {
			path = def
		}
		b, err := os.ReadFile(path)
		if err == nil {
			return b, nil
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
		return embedded, nil
	}
	return os.ReadFile(path)
}

// Parse parses groups.yaml text. name is used in errors.
func Parse(b []byte, name string) (Groups, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return Groups{}, fmt.Errorf("%s: %w", name, err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return Groups{}, fmt.Errorf("%s: expected a map", name)
	}
	var groupsNode, optNode, quietNode, watchNode *yaml.Node
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		switch k.Value {
		case "groups":
			groupsNode = v
		case "optional":
			optNode = v
		case "quiet":
			quietNode = v
		case "watch":
			watchNode = v
		default:
			return Groups{}, fmt.Errorf("%s: unknown field %s", name, k.Value)
		}
	}
	if groupsNode == nil || groupsNode.Kind != yaml.MappingNode {
		return Groups{}, fmt.Errorf("%s: missing groups", name)
	}
	optional := map[string]bool{}
	if optNode != nil {
		names, err := yamlNames(optNode, name, "optional")
		if err != nil {
			return Groups{}, err
		}
		for _, n := range names {
			if optional[n] {
				return Groups{}, fmt.Errorf("%s: optional %s repeated", name, n)
			}
			optional[n] = true
		}
	}
	g := Groups{
		Of: map[string][]string{}, By: map[string][]Member{},
		Every: map[string]bool{}, Quiet: map[string]bool{},
	}
	used := map[string]bool{}
	for i := 0; i+1 < len(groupsNode.Content); i += 2 {
		group := groupsNode.Content[i].Value
		if group == "" {
			return Groups{}, fmt.Errorf("%s: empty group name", name)
		}
		if _, ok := g.By[group]; ok {
			return Groups{}, fmt.Errorf("%s: group %s repeated", name, group)
		}
		names, err := yamlNames(groupsNode.Content[i+1], name, group)
		if err != nil {
			return Groups{}, err
		}
		if len(names) == 0 {
			return Groups{}, fmt.Errorf("%s: group %s is empty", name, group)
		}
		if len(names) == 1 && names[0] == "*" {
			g.By[group] = []Member{}
			g.Every[group] = true
			continue
		}
		seen := map[string]bool{}
		var members []Member
		for _, n := range names {
			if n == "*" {
				return Groups{}, fmt.Errorf("%s: %s mixes * with names", name, group)
			}
			if seen[n] {
				return Groups{}, fmt.Errorf("%s: %s lists %s twice", name, group, n)
			}
			seen[n] = true
			if optional[n] {
				used[n] = true
			}
			members = append(members, Member{Name: n, Optional: optional[n]})
			g.Of[n] = append(g.Of[n], group)
		}
		g.By[group] = members
	}
	if quietNode != nil {
		names, err := yamlNames(quietNode, name, "quiet")
		if err != nil {
			return Groups{}, err
		}
		for _, n := range names {
			if _, ok := g.By[n]; !ok {
				return Groups{}, fmt.Errorf("%s: quiet group %s is unknown", name, n)
			}
			if g.Quiet[n] {
				return Groups{}, fmt.Errorf("%s: quiet %s repeated", name, n)
			}
			g.Quiet[n] = true
		}
	}
	for n := range optional {
		if !used[n] {
			return Groups{}, fmt.Errorf("%s: optional %s is not in a group", name, n)
		}
	}
	if watchNode != nil {
		w, err := parseWatch(watchNode, name)
		if err != nil {
			return Groups{}, err
		}
		for _, item := range w {
			if _, ok := g.Of[item.Name]; !ok {
				return Groups{}, fmt.Errorf("%s: watch %s is not in a group", name, item.Name)
			}
		}
		g.Watch = w
	}
	if len(g.By) == 0 {
		return Groups{}, fmt.Errorf("%s: no groups", name)
	}
	return g, nil
}

func parseWatch(n *yaml.Node, file string) ([]Watch, error) {
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: watch must be a map", file)
	}
	seen := map[string]bool{}
	out := make([]Watch, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		item, body := n.Content[i].Value, n.Content[i+1]
		if item == "" {
			return nil, fmt.Errorf("%s: watch name is empty", file)
		}
		if seen[item] {
			return nil, fmt.Errorf("%s: watch %s repeated", file, item)
		}
		seen[item] = true
		if body.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s: watch %s must be a map", file, item)
		}
		var warn, slow float64
		var haveW, haveS bool
		for j := 0; j+1 < len(body.Content); j += 2 {
			num, err := yamlFloat(body.Content[j+1], file, item+" "+body.Content[j].Value)
			if err != nil {
				return nil, err
			}
			switch body.Content[j].Value {
			case "warn":
				warn, haveW = num, true
			case "slow":
				slow, haveS = num, true
			default:
				return nil, fmt.Errorf("%s: watch %s unknown field %s", file, item, body.Content[j].Value)
			}
		}
		if !haveW || !haveS || slow <= warn {
			return nil, fmt.Errorf("%s: watch %s wants slow above warn", file, item)
		}
		out = append(out, Watch{Name: item, Warn: warn, Slow: slow})
	}
	return out, nil
}

func yamlFloat(n *yaml.Node, file, what string) (float64, error) {
	if n.Kind != yaml.ScalarNode {
		return 0, fmt.Errorf("%s: %s must be a number", file, what)
	}
	v, err := strconv.ParseFloat(n.Value, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %s: %w", file, what, err)
	}
	return v, nil
}

func yamlNames(n *yaml.Node, file, what string) ([]string, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: %s must be a list", file, what)
	}
	out := make([]string, 0, len(n.Content))
	for _, c := range n.Content {
		if c.Kind != yaml.ScalarNode || c.Value == "" {
			return nil, fmt.Errorf("%s: %s has an empty name", file, what)
		}
		out = append(out, c.Value)
	}
	return out, nil
}
