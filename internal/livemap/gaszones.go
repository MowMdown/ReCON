package livemap

// gaszones.go is the gas zones placed from the Live Map: kept in
// gaszones.json in the map's folder (<data>/<world>), sent to the mod (gasZone), and placed
// again when the mod's world events stop showing one (a server restart
// doesn't keep them). Removing one drops it from the file. A zone tied to
// a game mode arena is up only while that arena is being played: when the
// arena shifts, the old arena's zones are removed and the new one's placed.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// GasZone is one gas zone ReCON placed.
type GasZone struct {
	Tag    string  `json:"tag"`
	Name   string  `json:"name"`
	X      float64 `json:"x"`
	Z      float64 `json:"z"`
	Radius float64 `json:"radius"`
	Offset float64 `json:"offset"`          // meters above (+) or below (-) the ground at its center, gasOffsetMin to gasOffsetMax
	Arena  int     `json:"arena,omitempty"` // a game mode arena (group ID): up only while it's played; 0 always up (in a gas group: the group's)
	Group  int     `json:"group,omitempty"` // its gas group (0 none)
	Placed int64   `json:"placed"`          // unix
	Up     bool    `json:"up"`              // the server has it now (not kept: from the mod's world events)
}

const (
	gasFile      = "gaszones.json"
	gasRadiusMin = 10
	gasRadiusMax = 2000
	gasOffsetMin = -30 // lower and no gas reaches the ground (it rises 30 m from its center)
	gasOffsetMax = 100
	gasResend    = 30 * time.Second // a zone still missing is sent again after this
)

// gmArenaNow is the arena being played (0 none), kept by the game mode's
// tick, so gas zones can follow it without taking gm's lock.
var gmArenaNow atomic.Int64

// GasGroup is a group of gas zones, tied to an arena as one.
type GasGroup struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Arena int    `json:"arena,omitempty"` // its zones are up only while this arena is played (0 always)
}

// gasFileData is gaszones.json.
type gasFileData struct {
	StockOff bool       `json:"stockOff"` // remove DayZ's static gas zones (cfgeffectarea.json)
	Groups   []GasGroup `json:"groups"`
	Zones    []GasZone  `json:"zones"`
}

// gasArena is zone z's arena: its group's when it has one (gas locked).
func gasArena(z GasZone) int {
	if z.Group != 0 {
		for _, g := range gas.groups {
			if g.ID == z.Group {
				return g.Arena
			}
		}
	}
	return z.Arena
}

// gasWanted is whether zone z should be up now (gas locked).
func gasWanted(z GasZone) bool { a := gasArena(z); return a == 0 || int64(a) == gmArenaNow.Load() }

var gas struct {
	sync.Mutex
	stockOff bool
	groups   []GasGroup
	zones    []GasZone
	loaded   bool
	world    string               // the map they were read for
	sent     map[string]time.Time // tag: when gasZone was last queued
	sentWant map[string]bool      // tag: whether that was gasZone (true) or gasZoneRemove
}

func gasPath() string { return worldFile(gasFile) }

// gasLoad reads the map's gaszones.json once, and again when the map
// changes (gas locked).
func gasLoad() {
	w := worldNow()
	if gas.loaded && gas.world == w {
		return
	}
	gas.loaded, gas.world, gas.sent, gas.sentWant = true, w, map[string]time.Time{}, map[string]bool{}
	b, err := os.ReadFile(gasPath())
	var f gasFileData
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	gas.stockOff, gas.groups, gas.zones = f.StockOff, f.Groups, f.Zones
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("gas zones: reading %s: %v", gasFile, err)
	}
}

// gasSave writes gaszones.json (gas locked).
func gasSave() error {
	b, err := json.MarshalIndent(gasFileData{StockOff: gas.stockOff, Groups: gas.groups, Zones: gas.zones}, "", "  ")
	if err != nil {
		return err
	}
	p := gasPath()
	if p == "" {
		return errNoMap
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// GasZones is the gas zones ReCON placed, each marked Up when the mod's
// world events show it.
func GasZones(now time.Time) []GasZone {
	events, _ := WorldEvents(now)
	there := map[string]bool{}
	for _, e := range events {
		there[e.Tag] = e.Tag != ""
	}
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	out := append([]GasZone{}, gas.zones...)
	for i := range out {
		out[i].Up = there[out[i].Tag]
	}
	return out
}

// GasStockOff is whether DayZ's static gas zones are to be removed.
func GasStockOff() bool {
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	return gas.stockOff
}

// SetGasStockOff turns removing DayZ's static gas zones on or off; the mod
// hears at its next sync.
func SetGasStockOff(on bool) error {
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	old := gas.stockOff
	gas.stockOff = on
	if err := gasSave(); err != nil {
		gas.stockOff = old
		return err
	}
	return nil
}

// GasGroups is the gas zone groups.
func GasGroups() []GasGroup {
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	return append([]GasGroup{}, gas.groups...)
}

// AddGasGroup makes an empty gas group.
func AddGasGroup(name string, arena int) (GasGroup, error) {
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	g := GasGroup{ID: 1, Name: gasName(name), Arena: max(arena, 0)}
	for _, x := range gas.groups {
		g.ID = max(g.ID, x.ID+1)
	}
	gas.groups = append(gas.groups, g)
	if err := gasSave(); err != nil {
		gas.groups = gas.groups[:len(gas.groups)-1]
		return GasGroup{}, err
	}
	return g, nil
}

// EditGasGroup renames gas group id or ties it to an arena (nil:
// unchanged); its zones come up or down at the next sync.
func EditGasGroup(id int, name *string, arena *int) (GasGroup, error) {
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	for i, g := range gas.groups {
		if g.ID != id {
			continue
		}
		old := g
		if name != nil {
			g.Name = gasName(*name)
		}
		if arena != nil && *arena >= 0 {
			g.Arena = *arena
		}
		gas.groups[i] = g
		if err := gasSave(); err != nil {
			gas.groups[i] = old
			return GasGroup{}, err
		}
		return g, nil
	}
	return GasGroup{}, errors.New("no such gas group")
}

// RemoveGasGroup deletes gas group id; its zones stay, in no group (with
// the group's arena, so none comes up by surprise).
func RemoveGasGroup(id int) error {
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	i := slices.IndexFunc(gas.groups, func(g GasGroup) bool { return g.ID == id })
	if i < 0 {
		return errors.New("no such gas group")
	}
	oldG, oldZ := gas.groups, append([]GasZone{}, gas.zones...)
	for j, z := range gas.zones {
		if z.Group == id {
			gas.zones[j].Arena, gas.zones[j].Group = gas.groups[i].Arena, 0
		}
	}
	gas.groups = slices.Delete(slices.Clone(gas.groups), i, i+1)
	if err := gasSave(); err != nil {
		gas.groups, gas.zones = oldG, oldZ
		return err
	}
	return nil
}

// gasName trims a name to 40 characters.
func gasName(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

// EditGasZone renames, resizes, raises or lowers, ties to an arena or moves
// gas zone tag (nil: unchanged); a new radius, offset or spot is sent to the
// mod, which replaces the zone.
func EditGasZone(tag string, name *string, radius, offset *float64, arena, group *int, at *[2]float64, now time.Time) (GasZone, error) {
	if radius != nil && (*radius < gasRadiusMin || *radius > gasRadiusMax) {
		return GasZone{}, errors.New("the radius is 10 to 2000 m")
	}
	if offset != nil && !gasOffsetOK(*offset) {
		return GasZone{}, errors.New("the offset is -30 to +100 m")
	}
	state.Lock()
	defer state.Unlock()
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	i := gasIndex(tag)
	if i < 0 {
		return GasZone{}, errors.New("no such gas zone")
	}
	old := gas.zones[i]
	g := old
	if name != nil {
		g.Name = gasName(*name)
	}
	if group != nil && (*group == 0 || slices.ContainsFunc(gas.groups, func(x GasGroup) bool { return x.ID == *group })) {
		g.Group = *group
	}
	resized := radius != nil && math.Round(*radius) != old.Radius
	if resized {
		g.Radius = math.Round(*radius)
	}
	if offset != nil && math.Round(*offset) != old.Offset {
		g.Offset, resized = math.Round(*offset), true
	}
	if arena != nil && *arena >= 0 {
		g.Arena = *arena
	}
	if at != nil && at[0] > 0 && at[1] > 0 && (at[0] != old.X || at[1] != old.Z) {
		g.X, g.Z, resized = at[0], at[1], true // moved: placed again there
	}
	gas.zones[i] = g
	if err := gasSave(); err != nil {
		gas.zones[i] = old
		return GasZone{}, err
	}
	if resized && gasWanted(g) && connected(now) {
		add(gasCommand(g), "", now)
		gas.sent[g.Tag], gas.sentWant[g.Tag] = now, true
	}
	return g, nil
}

// gasIndex is tag's place in gas.zones (-1 none; gas locked).
func gasIndex(tag string) int {
	for i, z := range gas.zones {
		if z.Tag == tag {
			return i
		}
	}
	return -1
}

// gasOffsetOK is whether offset is a height the mod takes.
func gasOffsetOK(offset float64) bool {
	return !math.IsNaN(offset) && offset >= gasOffsetMin && offset <= gasOffsetMax
}

// gasCommand places z; the mod's y is its offset from the ground.
func gasCommand(z GasZone) Command {
	return Command{Action: "gasZone", Text: z.Tag, X: z.X, Y: z.Offset, Z: z.Z, Value: z.Radius}
}

// AddGasZone places a gas zone at x, z and keeps it.
func AddGasZone(x, z, radius float64, arena, group int, now time.Time) (GasZone, error) {
	if x <= 0 || z <= 0 || math.IsNaN(x) || math.IsNaN(z) {
		return GasZone{}, errors.New("click a spot on the map")
	}
	if radius < gasRadiusMin || radius > gasRadiusMax {
		return GasZone{}, errors.New("the radius is 10 to 2000 m")
	}
	b := make([]byte, 4)
	rand.Read(b)
	g := GasZone{Tag: hex.EncodeToString(b), X: x, Z: z, Radius: math.Round(radius), Arena: max(arena, 0), Placed: now.Unix()}
	state.Lock()
	defer state.Unlock()
	if !connected(now) {
		return GasZone{}, errors.New("recon-mod isn't connected")
	}
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	if slices.ContainsFunc(gas.groups, func(x GasGroup) bool { return x.ID == group }) {
		g.Group = group
	}
	gas.zones = append(gas.zones, g)
	if err := gasSave(); err != nil {
		gas.zones = gas.zones[:len(gas.zones)-1]
		return GasZone{}, err
	}
	if gasWanted(g) {
		add(gasCommand(g), "", now)
		gas.sent[g.Tag], gas.sentWant[g.Tag] = now, true
	}
	return g, nil
}

// RemoveGasZone removes gas zone tag from the server and the file.
func RemoveGasZone(tag string, now time.Time) error {
	state.Lock()
	defer state.Unlock()
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	i := gasIndex(tag)
	if i < 0 {
		return errors.New("no such gas zone")
	}
	keep := append(append([]GasZone{}, gas.zones[:i]...), gas.zones[i+1:]...)
	old := gas.zones
	gas.zones = keep
	if err := gasSave(); err != nil {
		gas.zones = old
		return err
	}
	delete(gas.sent, tag)
	delete(gas.sentWant, tag)
	if connected(now) {
		add(Command{Action: "gasZoneRemove", Text: tag}, "", now)
	}
	return nil
}

// gasReapply brings the server in line with the kept zones: places a
// wanted one the mod's world events don't show (after a restart, or its
// arena now played) and removes one shown but not wanted (its arena no
// longer played), at most once per gasResend each (state locked).
func gasReapply(events []WorldEvent, now time.Time) {
	gas.Lock()
	defer gas.Unlock()
	gasLoad()
	if len(gas.zones) == 0 {
		return
	}
	// there: what the mod shows (only when it sent its world events).
	there := map[string]bool{}
	for _, e := range events {
		if e.Tag != "" {
			there[e.Tag] = true
		}
	}
	for _, z := range gas.zones {
		want := gasWanted(z)
		// The same command again waits gasResend; the other one (its arena
		// shifted back) goes at once.
		if want == there[z.Tag] || (gas.sentWant[z.Tag] == want && now.Sub(gas.sent[z.Tag]) < gasResend) {
			continue
		}
		if want {
			add(gasCommand(z), "", now)
		} else {
			add(Command{Action: "gasZoneRemove", Text: z.Tag}, "", now)
		}
		gas.sent[z.Tag], gas.sentWant[z.Tag] = now, want
	}
}

// handleGasZones is GET /api/mod/gas: the kept zones.
func handleGasZones(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "zones": GasZones(time.Now()), "groups": GasGroups(), "stockOff": GasStockOff()})
}

// handleGasAdd is POST /api/mod/gas {x, z, radius}.
func handleGasAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		X, Z, Radius float64
		Arena, Group int
	}
	if err := decodeBody(w, r, &req, 1<<12); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	g, err := AddGasZone(req.X, req.Z, req.Radius, req.Arena, req.Group, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "zone": g})
}

// handleGasEdit is PATCH /api/mod/gas/{tag} {name?, radius?, offset?, arena?, group?, x?, z?}.
func handleGasEdit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   *string  `json:"name"`
		Radius *float64 `json:"radius"`
		Offset *float64 `json:"offset"`
		Arena  *int     `json:"arena"`
		Group  *int     `json:"group"`
		X, Z   *float64
	}
	if err := decodeBody(w, r, &req, 1<<12); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	var at *[2]float64
	if req.X != nil && req.Z != nil {
		at = &[2]float64{*req.X, *req.Z}
	}
	g, err := EditGasZone(r.PathValue("tag"), req.Name, req.Radius, req.Offset, req.Arena, req.Group, at, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "zone": g})
}

// handleGasRemove is DELETE /api/mod/gas/{tag}.
func handleGasRemove(w http.ResponseWriter, r *http.Request) {
	if err := RemoveGasZone(r.PathValue("tag"), time.Now()); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleGasGroupAdd is POST /api/mod/gas/groups {name, arena}.
func handleGasGroupAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string
		Arena int
	}
	if err := decodeBody(w, r, &req, 1<<12); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	g, err := AddGasGroup(req.Name, req.Arena)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": g})
}

// handleGasGroupEdit is PATCH /api/mod/gas/groups/{id} {name?, arena?}.
func handleGasGroupEdit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  *string `json:"name"`
		Arena *int    `json:"arena"`
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	if err := decodeBody(w, r, &req, 1<<12); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	g, err := EditGasGroup(id, req.Name, req.Arena)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": g})
}

// handleGasGroupRemove is DELETE /api/mod/gas/groups/{id}.
func handleGasGroupRemove(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	if err := RemoveGasGroup(id); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleGasSettings is POST /api/mod/gas/settings {stockOff}.
func handleGasSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StockOff bool `json:"stockOff"`
	}
	if err := decodeBody(w, r, &req, 1<<10); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if err := SetGasStockOff(req.StockOff); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
