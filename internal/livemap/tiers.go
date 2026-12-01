package livemap

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Loot tiers: where each tier's loot spawns, from the mission's
// areaflags.map, for the Live Map's Loot tiers layer.
//
// areaflags.map is a 24-byte header (six little-endian uint32: width and
// height in cells, the world's width and height in meters, usage bits per
// cell, value bits per cell, often 0) and then two planes, row 0 the south
// edge: every cell's usage flags, then every cell's value flags. Value bit i
// is the i-th value in cfglimitsdefinition.xml (Tier1, Tier2...). The value
// plane takes whatever bits a cell has left: 4 (two cells a byte, the first
// in the low nibble), 8 or 16 (little-endian).
//
// Where the grid comes from, best first: what the mod read from the mission
// this connection, an areaflags.map put in <data>/maps/<world>/, else the one
// built into ReCON for the maps it knows (tiers/*.json.gz, made by
// cmd/tiersgen).

// TierCells is how many cells a tier grid has across (and down).
const TierCells = 512

// TierGrid is a map's loot tiers on a TierCells × TierCells grid. Cells are
// run-length coded: Runs is value, count, value, count..., row by row from
// the south-west corner; a value is the cell's tier bits (bit 0 Tier1).
type TierGrid struct {
	World  string   `json:"world"`
	SizeX  float64  `json:"sizeX"` // meters east
	SizeZ  float64  `json:"sizeZ"` // meters north
	N      int      `json:"n"`
	Tiers  int      `json:"tiers"` // how many tier bits any cell uses
	Names  []string `json:"names"` // bit i's name (cfglimitsdefinition.xml values: Tier1... Unique)
	Runs   []int    `json:"runs"`
	Source string   `json:"source"` // mod, file or default
}

// ModTiers is the tier grid the mod read from areaflags.map (ReCON_Tiers),
// or why it couldn't.
type ModTiers struct {
	SizeX float64 `json:"sizeX"`
	SizeZ float64 `json:"sizeZ"`
	N     int     `json:"n"`
	Runs  []int   `json:"runs"`
	Error string  `json:"error"`
}

// DecodeAreaFlags reads an areaflags.map into an n × n tier grid, taking
// each grid cell's value from the file cell at its center.
func DecodeAreaFlags(data []byte, n int) (*TierGrid, error) {
	if len(data) < 24 || n <= 0 {
		return nil, errors.New("not an areaflags.map")
	}
	var h [6]uint32
	for i := range h {
		h[i] = binary.LittleEndian.Uint32(data[i*4:])
	}
	w, ht, usage := int(h[0]), int(h[1]), int(h[4])
	if w <= 0 || ht <= 0 || w > 1<<14 || ht > 1<<14 || usage > 64 || usage%4 != 0 {
		return nil, fmt.Errorf("areaflags.map header looks wrong (%d×%d, %d usage bits)", w, ht, usage)
	}
	cells := w * ht
	body := len(data) - 24
	if body*8%cells != 0 {
		return nil, errors.New("areaflags.map size doesn't fit its header")
	}
	bits := body*8/cells - usage
	if bits != 4 && bits != 8 && bits != 16 {
		return nil, fmt.Errorf("areaflags.map has %d value bits a cell; ReCON reads 4, 8 or 16", bits)
	}
	off := 24 + cells*usage/8
	value := func(x, y int) int {
		i := y*w + x
		switch bits {
		case 4:
			return int(data[off+i/2]>>(4*(i&1))) & 15
		case 8:
			return int(data[off+i])
		}
		return int(binary.LittleEndian.Uint16(data[off+2*i:]))
	}
	g := &TierGrid{SizeX: float64(h[2]), SizeZ: float64(h[3]), N: n}
	if g.SizeX <= 0 || g.SizeZ <= 0 {
		return nil, errors.New("areaflags.map has no world size")
	}
	vals := make([]int, 0, n*n)
	for gy := 0; gy < n; gy++ {
		y := (2*gy + 1) * ht / (2 * n)
		for gx := 0; gx < n; gx++ {
			vals = append(vals, value((2*gx+1)*w/(2*n), y))
		}
	}
	g.Runs, g.Tiers = encodeRuns(vals)
	return g, nil
}

// encodeRuns run-length codes cell values and counts the tier bits used.
func encodeRuns(vals []int) (runs []int, tiers int) {
	used := 0
	for i := 0; i < len(vals); {
		j := i
		for j < len(vals) && vals[j] == vals[i] {
			j++
		}
		runs = append(runs, vals[i], j-i)
		used |= vals[i]
		i = j
	}
	for used>>tiers != 0 {
		tiers++
	}
	return runs, tiers
}

// validRuns says whether runs cover an n × n grid exactly.
func validRuns(runs []int, n int) bool {
	if len(runs)%2 != 0 || n <= 0 || n > 4096 {
		return false
	}
	total := 0
	for i := 0; i < len(runs); i += 2 {
		if runs[i] < 0 || runs[i] > 0xffff || runs[i+1] <= 0 {
			return false
		}
		total += runs[i+1]
	}
	return total == n*n
}

func tiersUsed(runs []int) int {
	used, tiers := 0, 0
	for i := 0; i < len(runs); i += 2 {
		used |= runs[i]
	}
	for used>>tiers != 0 {
		tiers++
	}
	return tiers
}

//go:embed tiers/*.json.gz
var defaultTierFiles embed.FS

// defaultTiers is the built-in grid for a world, or nil.
func defaultTiers(world string) *TierGrid {
	f, err := defaultTierFiles.Open("tiers/" + world + ".json.gz")
	if err != nil {
		return nil
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	var g TierGrid
	if json.NewDecoder(zr).Decode(&g) != nil || !validRuns(g.Runs, g.N) {
		return nil
	}
	g.World, g.Source = world, "default"
	return &g
}

// fileTiers holds the last <data>/maps/<world>/areaflags.map read, so it is
// decoded again only when it changes.
var fileTiers struct {
	sync.Mutex
	path string
	mod  time.Time
	size int64
	grid *TierGrid
}

func tiersFromFile(world string) *TierGrid {
	if dataDir == "" {
		return nil
	}
	p := filepath.Join(dataDir, "maps", world, "areaflags.map")
	st, err := os.Stat(p)
	if err != nil || st.Size() > 256<<20 {
		return nil
	}
	fileTiers.Lock()
	defer fileTiers.Unlock()
	if fileTiers.path == p && fileTiers.mod.Equal(st.ModTime()) && fileTiers.size == st.Size() {
		return fileTiers.grid
	}
	data, err := os.ReadFile(p)
	if err != nil {
		logBadFile(p, err)
		return nil
	}
	g, err := DecodeAreaFlags(data, TierCells)
	if err != nil {
		logBadFile(p, err)
		g = nil
	} else {
		g.World, g.Source = world, "file"
	}
	fileTiers.path, fileTiers.mod, fileTiers.size, fileTiers.grid = p, st.ModTime(), st.Size(), g
	return g
}

// takeTiers keeps the tier grid a sync carries (state is locked).
func takeTiers(req SyncRequest) {
	if !req.TiersSent {
		return
	}
	world := strings.ToLower(req.World)
	state.tiersFor = world
	t := req.Tiers
	switch {
	case t == nil:
		state.tiers = nil
	case t.Error != "":
		log.Printf("loot tiers: the mod couldn't read areaflags.map (%s); using ReCON's", t.Error)
		state.tiers = nil
	case t.SizeX <= 0 || t.SizeZ <= 0 || !validRuns(t.Runs, t.N):
		log.Printf("loot tiers: the mod sent a grid that doesn't add up; using ReCON's")
		state.tiers = nil
	default:
		state.tiers = &TierGrid{World: world, SizeX: t.SizeX, SizeZ: t.SizeZ, N: t.N, Tiers: tiersUsed(t.Runs), Runs: t.Runs, Source: "mod"}
	}
}

// Tiers is the loot tier grid for the map the server runs (or ran last),
// from the best source there is; nil when there's none.
func Tiers() *TierGrid {
	state.Lock()
	world, mod := state.lastWorld, state.tiers
	if mod != nil && state.tiersFor != world {
		mod = nil
	}
	state.Unlock()
	if world == "" || strings.ContainsAny(world, `/\.`) {
		return nil
	}
	g := mod
	if g == nil {
		g = tiersFromFile(world)
	}
	if g == nil {
		g = defaultTiers(world)
	}
	if g == nil {
		return nil
	}
	out := *g
	out.Names = tierNames(world, g)
	return &out
}

// tierNames names a grid's tier bits: from the mission's
// cfglimitsdefinition.xml when the mod has sent it, else the built-in names
// for the map, else Tier1, Tier2...
func tierNames(world string, g *TierGrid) []string {
	spots.Lock()
	text := ""
	if spots.world == world {
		text = spots.files["cfglimitsdefinition.xml"]
	}
	spots.Unlock()
	names := ValueNames(text)
	if len(names) < g.Tiers {
		if d := defaultTiers(world); d != nil && len(d.Names) >= g.Tiers {
			names = d.Names
		} else if len(g.Names) >= g.Tiers {
			names = g.Names
		}
	}
	out := make([]string, g.Tiers)
	for i := range out {
		if i < len(names) && names[i] != "" {
			out[i] = names[i]
		} else {
			out[i] = fmt.Sprintf("Tier%d", i+1)
		}
	}
	return out
}

// ValueNames are the value flags cfglimitsdefinition.xml lists, in bit order.
func ValueNames(text string) []string {
	var doc struct {
		Values []struct {
			Name string `xml:"name,attr"`
		} `xml:"valueflags>value"`
	}
	parseMissionXML("cfglimitsdefinition.xml", strings.TrimPrefix(text, "\ufeff"), &doc)
	names := make([]string, 0, len(doc.Values))
	for _, v := range doc.Values {
		names = append(names, strings.TrimSpace(v.Name))
	}
	return names
}

// handleModTiers serves GET /api/mod/tiers: the map's loot tier grid.
func handleModTiers(w http.ResponseWriter, r *http.Request) {
	g := Tiers()
	if g == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "found": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "found": true, "grid": g})
}

// TierDefaultFile decodes a mission's areaflags.map, with its value names,
// into the gzipped JSON
// cmd/tiersgen writes for tiers/<world>.json.gz.
func TierDefaultFile(areaflags io.Reader, names []string) ([]byte, error) {
	data, err := io.ReadAll(areaflags)
	if err != nil {
		return nil, err
	}
	g, err := DecodeAreaFlags(data, TierCells)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err := json.NewEncoder(zw).Encode(struct {
		SizeX float64  `json:"sizeX"`
		SizeZ float64  `json:"sizeZ"`
		N     int      `json:"n"`
		Tiers int      `json:"tiers"`
		Names []string `json:"names"`
		Runs  []int    `json:"runs"`
	}{g.SizeX, g.SizeZ, g.N, g.Tiers, names, g.Runs}); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
