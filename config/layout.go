package config

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"go.nyet.org/me7-logger/ident"
	"go.nyet.org/me7-logger/needle"
)

const (
	// LayoutsFile is the override list for images that fail detection.
	LayoutsFile = "layouts.yaml"
	// LayoutsPriorityFile is finder order for layout blocks, highest first.
	LayoutsPriorityFile = "layouts-priority.yaml"
	// MapSigShardsFile lists mapsig shards per layout block.
	MapSigShardsFile = "mapsig-shards.yaml"
	// LayoutGuessFile is the needle hit sets used to detect a layout block.
	LayoutGuessFile = "layout-guess.yaml"
)

var epkRE = regexp.MustCompile(`[0-9]+/[0-9]+/ME7[!-~]*`)

// EPK is the calibration string in the image, empty when it has none.
func EPK(img []byte) string {
	return string(epkRE.Find(img))
}

// LayoutID is the override id for an image: the Bosch software
// number, or the EPK string when the image carries none. An image with
// neither uses the tag-0x60 table me7sum reads.
func LayoutID(img []byte) string {
	if sw := ident.Find(img).SWNumber; sw != "" {
		return sw
	}
	if epk := EPK(img); epk != "" {
		return epk
	}
	return ident.TableSW(img)
}

// loadLayouts reads override block -> layout ids from layouts.yaml.
func loadLayouts() (map[string][]string, error) {
	b, err := Read("", LayoutsFile)
	if err != nil {
		return nil, err
	}
	var blocks map[string][]string
	if err := yaml.Unmarshal(b, &blocks); err != nil {
		return nil, fmt.Errorf("config: %s: %w", LayoutsFile, err)
	}
	if blocks == nil {
		blocks = map[string][]string{}
	}
	return blocks, nil
}

// LoadLayoutBlocks is the block catalog: keys of mapsig-shards.yaml.
func LoadLayoutBlocks() (map[string][]string, error) {
	shards, err := loadMapSigShards()
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(shards))
	for block := range shards {
		out[block] = nil
	}
	return out, nil
}

// layoutBlock returns the override block for a LayoutID, or "" if unknown.
func layoutBlock(layoutID string) (string, error) {
	blocks, err := loadLayouts()
	if err != nil {
		return "", err
	}
	for block, ids := range blocks {
		if slices.Contains(ids, layoutID) {
			return block, nil
		}
	}
	return "", nil
}

// LoadLayoutsPriority reads the block order from layouts-priority.yaml
// (highest first). Every catalog block must appear exactly once.
func LoadLayoutsPriority(blocks map[string][]string) ([]string, error) {
	b, err := Read("", LayoutsPriorityFile)
	if err != nil {
		return nil, err
	}
	var order []string
	if err := yaml.Unmarshal(b, &order); err != nil {
		return nil, fmt.Errorf("config: %s: %w", LayoutsPriorityFile, err)
	}
	seen := map[string]bool{}
	for _, block := range order {
		if _, ok := blocks[block]; !ok {
			return nil, fmt.Errorf("config: %s: %s is not a layout block", LayoutsPriorityFile, block)
		}
		if seen[block] {
			return nil, fmt.Errorf("config: %s: %s repeated", LayoutsPriorityFile, block)
		}
		seen[block] = true
	}
	for block := range blocks {
		if !seen[block] {
			return nil, fmt.Errorf("config: %s: %s is not listed", LayoutsPriorityFile, block)
		}
	}
	return order, nil
}

// MapSigSelection is the mapsig shards resolved for an image.
type MapSigSelection struct {
	LayoutID string   // SW number or EPK
	Block    string   // layout block; empty when shared or guessed
	Shards   []string // filenames, e.g. common.yaml, family.yaml, 23g.yaml
	Parts    [][]byte // same order as Shards
	Note     string   // override mark or guessed block for LayoutLine
	Guess    *Guess   // set when no profile or override matched
}

// Guess is how shards are read under a guessed layout. Keep lists the
// shards read as written. Own is how many leading shards belong to the
// guessed block. Slack is the bytes a later shard's add may pass its header.
type Guess struct {
	Keep  []string `yaml:"keep"`
	Slack int      `yaml:"slack"`
	Own   int      `yaml:"-"`
}

// Role reports whether shard is filtered and whether others may dispute it.
func (g *Guess) Role(i int, shard string) (filter, dispute bool) {
	return !slices.Contains(g.Keep, strings.TrimSuffix(shard, ".yaml")), i >= g.Own
}

// SelectMapSigsImage resolves mapsig shards for an image. Needle hits are
// matched against layout-guess.yaml first. One shard set wins. A hit set
// that matches two shard sets, or none, uses a layouts.yaml override when
// the id is listed, else guesses the closest block and loads every block's
// shards, closest first. When several blocks share that shard set, Block is
// empty until RefineEGKS.
func SelectMapSigsImage(img []byte, ns []needle.Needle) (MapSigSelection, error) {
	sel := MapSigSelection{LayoutID: LayoutID(img)}
	doc, err := loadGuess()
	if err != nil {
		return sel, err
	}
	shards, err := loadMapSigShards()
	if err != nil {
		return sel, err
	}
	rank, err := rankBlocks(needleHits(img, ns), doc.Profiles, shards)
	if err != nil {
		return sel, err
	}
	var from string
	sel.Block, from = exactBlock(rank, shards)
	if from == "" {
		if sel.Block, err = layoutBlock(sel.LayoutID); err != nil {
			return sel, err
		}
		if from = sel.Block; from != "" {
			sel.Note = "(override)"
		}
	}
	if from != "" {
		rank = []nearBlock{{block: from}}
	} else {
		unit := "needles"
		if rank[0].dist == 1 {
			unit = "needle"
		}
		sel.Guess, sel.Note = &doc.Guess, fmt.Sprintf("%s (guess, %d %s off)", rank[0].block, rank[0].dist, unit)
	}
	sel.Shards = []string{"common.yaml"}
	for i, r := range rank {
		list, ok := shards[r.block]
		if !ok {
			return sel, fmt.Errorf("config: %s: %s is not a layout block", MapSigShardsFile, r.block)
		}
		for _, stem := range list {
			if name := stem + ".yaml"; !slices.Contains(sel.Shards, name) {
				sel.Shards = append(sel.Shards, name)
			}
		}
		if i == 0 {
			doc.Guess.Own = len(sel.Shards)
		}
	}
	sel.Parts, err = readMapSigFiles(sel.Shards)
	return sel, err
}

// RefineEGKS assigns 24E, 24G, or 24KS after a shared 24egks match.
// NMAXF is 24E, else SNM16OPUW is 24G, else 24KS. Other blocks stay put.
func RefineEGKS(block string, shards []string, has func(string) bool) string {
	if block != "" || !slices.Contains(shards, "24egks.yaml") {
		return block
	}
	if has("NMAXF") {
		return "24E"
	}
	if has("SNM16OPUW") {
		return "24G"
	}
	return "24KS"
}

// LayoutLine is the generate print for a detected, override, or guessed block.
func LayoutLine(block, note string) string {
	return "layout: " + strings.TrimSpace(block+" "+note)
}

type guessProfile struct {
	Block string   `yaml:"block"`
	Hits  []string `yaml:"hits"`
}

type guessDoc struct {
	Guess    Guess          `yaml:"guess"`
	Profiles []guessProfile `yaml:"profiles"`
}

type nearBlock struct {
	block string
	dist  int
}

// rankBlocks orders blocks by the fewest needle names that differ from one
// of their profiles. Ties keep layouts-priority.yaml order.
func rankBlocks(hits []string, profiles []guessProfile, shards map[string][]string) ([]nearBlock, error) {
	order, err := LoadLayoutsPriority(shards)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, h := range hits {
		have[h] = true
	}
	best := map[string]int{}
	for _, p := range profiles {
		if _, ok := shards[p.Block]; !ok {
			return nil, fmt.Errorf("config: %s: %s is not a layout block", LayoutGuessFile, p.Block)
		}
		d := len(have) + len(p.Hits)
		for _, h := range p.Hits {
			if have[h] {
				d -= 2
			}
		}
		if b, ok := best[p.Block]; !ok || d < b {
			best[p.Block] = d
		}
	}
	var rank []nearBlock
	for _, b := range order {
		if d, ok := best[b]; ok {
			rank = append(rank, nearBlock{b, d})
		}
	}
	slices.SortStableFunc(rank, func(a, b nearBlock) int { return cmp.Compare(a.dist, b.dist) })
	return rank, nil
}

// exactBlock returns the layout block and the block whose shards to load
// when the needle hit set matches profiles of exactly one mapsig shard set.
// Both are empty otherwise. When several blocks share that shard set, the
// layout block is empty and shardFrom is one of those blocks.
func exactBlock(rank []nearBlock, shards map[string][]string) (block, shardFrom string) {
	if rank[0].dist != 0 {
		return "", ""
	}
	block, shardFrom = rank[0].block, rank[0].block
	for _, r := range rank[1:] {
		if r.dist != 0 {
			break
		}
		if !slices.Equal(shards[r.block], shards[shardFrom]) {
			return "", ""
		}
		block = ""
	}
	return block, shardFrom
}

func needleHits(img []byte, ns []needle.Needle) []string {
	seen := map[string]bool{}
	var hits []string
	for _, n := range ns {
		if seen[n.Name] || len(n.Labels(img)) == 0 {
			continue
		}
		seen[n.Name] = true
		hits = append(hits, n.Name)
	}
	return hits
}

func loadGuess() (doc guessDoc, err error) {
	b, err := Read("", LayoutGuessFile)
	if err != nil {
		return doc, err
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return doc, fmt.Errorf("config: %s: %w", LayoutGuessFile, err)
	}
	if len(doc.Profiles) == 0 {
		return doc, fmt.Errorf("config: %s: no profiles", LayoutGuessFile)
	}
	return doc, nil
}

func loadMapSigShards() (map[string][]string, error) {
	b, err := Read("", MapSigShardsFile)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Shards map[string][]string `yaml:"shards"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("config: %s: %w", MapSigShardsFile, err)
	}
	if doc.Shards == nil {
		return nil, fmt.Errorf("config: %s: missing shards", MapSigShardsFile)
	}
	return doc.Shards, nil
}

func listMapSigNames() ([]string, error) {
	def := filepath.Join(Dir(), MapSigDir)
	if st, err := os.Stat(def); err == nil && st.IsDir() {
		return listMapSigNamesFS(os.DirFS(def), ".")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return listMapSigNamesFS(embedded, MapSigDir)
}

func listMapSigNamesFS(fsys fs.FS, root string) ([]string, error) {
	ents, err := fs.ReadDir(fsys, root)
	if err != nil {
		return nil, fmt.Errorf("config: %s: %w", MapSigDir, err)
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("config: %s: no *.yaml files", MapSigDir)
	}
	return names, nil
}

// allMapSigOrder is common.yaml first, then the other shards in name order.
func allMapSigOrder(all []string) []string {
	var rest []string
	for _, n := range all {
		if n != "common.yaml" {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	return append([]string{"common.yaml"}, rest...)
}

func readMapSigFiles(names []string) ([][]byte, error) {
	def := filepath.Join(Dir(), MapSigDir)
	if st, err := os.Stat(def); err == nil && st.IsDir() {
		return readNamedMapSigs(os.DirFS(def), ".", names, true)
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return readNamedMapSigs(embedded, MapSigDir, names, true)
}

var mapSigCache sync.Map

func readNamedMapSigs(fsys fs.FS, root string, names []string, cache bool) ([][]byte, error) {
	out := make([][]byte, 0, len(names))
	for _, name := range names {
		if cache {
			if v, ok := mapSigCache.Load(name); ok {
				out = append(out, v.([]byte))
				continue
			}
		}
		b, err := fs.ReadFile(fsys, path.Join(root, name))
		if err != nil {
			return nil, fmt.Errorf("config: %s/%s: %w", MapSigDir, name, err)
		}
		if cache {
			mapSigCache.Store(name, b)
		}
		out = append(out, b)
	}
	return out, nil
}
