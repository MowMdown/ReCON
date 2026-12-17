package livemap

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// This part is a map's vehicles.json: the vehicles the chat commands
// !car, !truck, !boat and !vehicle can spawn, by short name and color,
// which the admin edits. ReCON writes a first one from the mod's item list.

// VehicleFile is category (car, truck, boat, vehicle) -> short name ->
// color -> class. Every key is lowercase once loaded, so case never matters.
type VehicleFile map[string]map[string]map[string]string

// Count is how many vehicles (short names) the file has.
func (f VehicleFile) Count() int {
	n := 0
	for _, names := range f {
		n += len(names)
	}
	return n
}

// LoadVehicleFile reads path (world's file). A missing file's error wraps
// os.ErrNotExist; a file that doesn't parse says where.
func LoadVehicleFile(path, world string) (VehicleFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]map[string]map[string]string
	if err := json.Unmarshal(data, &raw); err != nil {
		var off int64 = -1
		var se *json.SyntaxError
		var te *json.UnmarshalTypeError
		if errors.As(err, &se) {
			off = se.Offset
		} else if errors.As(err, &te) {
			off = te.Offset
		}
		line := 1
		if off > 0 {
			line += bytes.Count(data[:min(int(off), len(data))], []byte("\n"))
		}
		return nil, fmt.Errorf("vehicles.json for %s has an error at line %d: %v", world, line, err)
	}
	f := VehicleFile{}
	for cat, names := range raw {
		c := strings.ToLower(cat)
		if f[c] == nil {
			f[c] = map[string]map[string]string{}
		}
		for name, colors := range names {
			n := strings.ToLower(name)
			if f[c][n] == nil {
				f[c][n] = map[string]string{}
			}
			for color, class := range colors {
				f[c][n][strings.ToLower(color)] = class
			}
		}
	}
	return f, nil
}

// vanillaCars are DayZ's own cars: the only classes the first file puts
// under car without a word in the name to go on.
var vanillaCars = map[string]bool{"civiliansedan": true, "sedan_02": true, "hatchback_02": true, "offroadhatchback": true, "offroad_02": true}

// GenerateVehicleFile makes the first vehicles.json from the item list's
// vehicles. Classes that share a display name are one vehicle in its
// colors; anything it can't place surely goes under vehicle, the catch-all.
func GenerateVehicleFile(items []CatalogItem) VehicleFile {
	groups := map[string][]string{}
	names := map[string]string{}
	for _, it := range items {
		if it.Kind != "vehicle" {
			continue
		}
		key := it.Name
		if key == "" || strings.HasPrefix(key, "$") {
			key = "class:" + it.Type // untranslated: alone, by class
		}
		groups[key] = append(groups[key], it.Type)
		names[key] = it.Name
	}

	type entry struct {
		words  []string
		take   int
		colors map[string]string
	}
	byCat := map[string][]*entry{}
	keysSorted := make([]string, 0, len(groups))
	for k := range groups {
		keysSorted = append(keysSorted, k)
	}
	sort.Strings(keysSorted)
	for _, k := range keysSorted {
		classes := groups[k]
		sort.Strings(classes)
		base := vehicleBase(classes)
		colors := map[string]string{}
		for _, c := range classes {
			col := "default"
			if len(classes) > 1 && c != base {
				col = strings.ToLower(strings.TrimPrefix(c, base+"_"))
			}
			colors[col] = c
		}
		words := []string{}
		if !strings.HasPrefix(k, "class:") {
			for _, w := range strings.Fields(names[k]) {
				if w = cleanName(w); w != "" {
					words = append(words, w)
				}
			}
		}
		if len(words) == 0 {
			words = []string{cleanName(base)}
		}
		byCat[vehicleCategory(base)] = append(byCat[vehicleCategory(base)], &entry{words: words, take: 1, colors: colors})
	}

	f := VehicleFile{}
	for cat, es := range byCat {
		// Two with one name both take their next word until they differ;
		// out of words, a number.
		name := func(e *entry) string { return strings.Join(e.words[:min(e.take, len(e.words))], "") }
		for {
			seen := map[string][]*entry{}
			for _, e := range es {
				seen[name(e)] = append(seen[name(e)], e)
			}
			grew := false
			for _, same := range seen {
				if len(same) < 2 {
					continue
				}
				for _, e := range same {
					if e.take < len(e.words) {
						e.take++
						grew = true
					}
				}
			}
			if !grew {
				break
			}
		}
		f[cat] = map[string]map[string]string{}
		for _, e := range es {
			n := name(e)
			for i := 2; f[cat][n] != nil; i++ {
				n = name(e) + fmt.Sprint(i)
			}
			f[cat][n] = e.colors
		}
	}
	return f
}

// vehicleBase is what a vehicle's classes share: their common prefix if
// it is one of them (CivilianSedan), else cut back to before its last _
// (Boat_01_Black, Boat_01_Blue -> Boat_01).
func vehicleBase(classes []string) string {
	p := classes[0]
	for _, c := range classes[1:] {
		for !strings.HasPrefix(c, p) {
			p = p[:len(p)-1]
		}
	}
	for _, c := range classes {
		if c == p {
			return p
		}
	}
	if i := strings.LastIndex(p, "_"); i > 0 {
		return p[:i]
	}
	return p
}

func vehicleCategory(base string) string {
	b := strings.ToLower(base)
	switch {
	case strings.Contains(b, "boat"):
		return "boat"
	case strings.Contains(b, "truck"):
		return "truck"
	case vanillaCars[b]:
		return "car"
	}
	return "vehicle"
}

// cleanName keeps a word's letters and digits, lowercased.
func cleanName(w string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(w) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CatalogClass is the item list's entry for class, ignoring case (the
// file may spell it any way; the mod needs its exact spelling).
func CatalogClass(class string, now time.Time) (CatalogItem, bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) || state.catalogTypes == nil {
		return CatalogItem{}, false
	}
	if it, ok := state.catalogTypes[class]; ok {
		return it, true
	}
	for t, it := range state.catalogTypes {
		if strings.EqualFold(t, class) {
			return it, true
		}
	}
	return CatalogItem{}, false
}

// dataDir is ReCON's data folder (Start sets it); each map's files are in
// its own folder, <data>/<world>.
var dataDir string

func vehicleFilePath(world string) string {
	return filepath.Join(dataDir, strings.ToLower(world), "vehicles.json")
}

// maybeWriteVehicleFile writes the map's first vehicles.json once the mod
// is connected and its item list is in, if the map has none. It looks once
// a connection and map; an existing file is never touched, and without the
// mod nothing is made at all.
func maybeWriteVehicleFile(now time.Time) {
	if dataDir == "" {
		return
	}
	st, _ := Current(now)
	world := strings.ToLower(st.World)
	items, complete := Catalog(now)
	if !st.Connected || !complete || world == "" {
		return
	}
	state.Lock()
	done := state.vehFileFor == world
	state.vehFileFor = world
	state.Unlock()
	if done {
		return
	}
	p := vehicleFilePath(world)
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		return
	}
	f := GenerateVehicleFile(items)
	data, err := json.MarshalIndent(f, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p), 0o755)
	}
	if err == nil {
		tmp := p + ".tmp"
		if err = os.WriteFile(tmp, append(data, '\n'), 0o644); err == nil {
			err = os.Rename(tmp, p)
		}
	}
	if err != nil {
		log.Printf("recon-mod: writing vehicles.json for %s: %v", world, err)
		return
	}
	log.Printf("recon-mod: vehicles.json for %s written: %d vehicles", world, f.Count())
}

// VehicleChoices is the current map's vehicles.json and the map's name.
// Its errors are said to the player as they are.
func VehicleChoices(now time.Time) (VehicleFile, string, error) {
	st, _ := Current(now)
	if !st.Connected {
		return nil, "", errors.New("recon-mod isn't running on this server")
	}
	if _, complete := Catalog(now); !complete {
		return nil, "", errors.New("the item list hasn't come in from the mod yet")
	}
	world := strings.ToLower(st.World)
	if dataDir == "" {
		return nil, world, fmt.Errorf("there's no vehicles.json for %s yet", world)
	}
	p := vehicleFilePath(world)
	f, err := LoadVehicleFile(p, world)
	if errors.Is(err, os.ErrNotExist) {
		return nil, world, fmt.Errorf("there's no vehicles.json for %s yet", world)
	}
	if err != nil {
		logBadFile(p, err)
	} else {
		fileOK(p)
	}
	return f, world, err
}

// UnlistedVehicles is the item list's vehicles that the current map's
// vehicles.json doesn't name anywhere (none without a file or the mod).
func UnlistedVehicles(now time.Time) []CatalogItem {
	f, _, err := VehicleChoices(now)
	if err != nil {
		return []CatalogItem{}
	}
	listed := map[string]bool{}
	for _, names := range f {
		for _, colors := range names {
			for _, class := range colors {
				listed[strings.ToLower(class)] = true
			}
		}
	}
	items, _ := Catalog(now)
	out := []CatalogItem{}
	for _, it := range items {
		if it.Kind == "vehicle" && !listed[strings.ToLower(it.Type)] {
			out = append(out, it)
		}
	}
	return out
}

// mergeVehicles puts the occupied vehicles a sync brought into the last full list, by id (a new one is added). It returns a new
// slice: the old one may be being written out to a page.
func mergeVehicles(all, crewed []Vehicle) []Vehicle {
	out := make([]Vehicle, len(all), len(all)+len(crewed))
	copy(out, all)
	at := make(map[int]int, len(out))
	for i, v := range out {
		at[v.ID] = i
	}
	for _, v := range crewed {
		if i, ok := at[v.ID]; ok {
			out[i] = v
		} else {
			at[v.ID] = len(out)
			out = append(out, v)
		}
	}
	return out
}

// OccupiedVehicles is the vehicles with someone in them (and any whose last
// player just got out), for the Live Map to move every second (sent false:
// none yet, or the mod isn't connected).
func OccupiedVehicles(now time.Time) (vs []Vehicle, sent bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) || !state.crewSent || state.vehiclesAt.IsZero() {
		return []Vehicle{}, false
	}
	return state.crewLast, true
}

// This part is each player's chat car: the one vehicle their last !car,
// !truck, !boat or !vehicle spawned. The next one replaces it: the spawn
// names it (Command.Replace) and the mod deletes it once the new one exists
// (crew put out first), then reports the new one's persistent ID
// (Result.Entity), which is kept here. Vehicles from the Live Map aren't.

const chatCarsSchema = `
CREATE TABLE IF NOT EXISTS chat_vehicles (
	guid       TEXT PRIMARY KEY,
	entity     TEXT NOT NULL,
	type       TEXT NOT NULL,
	spawned_at INTEGER NOT NULL
)`

func openChatCars(d *sql.DB) error {
	_, err := d.Exec(chatCarsSchema)
	return err
}

// ChatVehicleOf is the persistent ID (b1:b2:b3:b4) of the player's chat car.
func ChatVehicleOf(guid string) (entity string, ok bool) {
	entity, _, ok = chatCarOf(guid)
	return entity, ok
}

// chatCarOf is the player's chat car: its persistent ID and its class.
func chatCarOf(guid string) (entity, class string, ok bool) {
	if db == nil {
		return "", "", false
	}
	err := db.QueryRow(`SELECT entity, type FROM chat_vehicles WHERE guid = ?`, strings.ToLower(guid)).Scan(&entity, &class)
	return entity, class, err == nil
}

func saveChatCar(guid, entity, class string, at time.Time) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(`INSERT INTO chat_vehicles (guid, entity, type, spawned_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(guid) DO UPDATE SET entity = excluded.entity, type = excluded.type, spawned_at = excluded.spawned_at`,
		strings.ToLower(guid), entity, class, at.Unix())
	return err
}

// SpawnChatVehicle queues a whole vehicle of class in front of the player
// (guid) that replaces their chat car, and is tracked as the new one once
// the mod reports it.
func SpawnChatVehicle(guid, class string, now time.Time) (CommandStatus, error) {
	old, oldClass, _ := chatCarOf(guid)
	c, err := Queue(guid, Command{Action: "spawn", Text: class, Value: 1, Replace: old, ReplaceType: oldClass}, now)
	if err != nil {
		return c, err
	}
	return markCommand(c, func(q *CommandStatus) { q.ChatCar = true }), nil
}

// markCommand changes the stored command c and returns it.
func markCommand(c CommandStatus, mark func(*CommandStatus)) CommandStatus {
	state.Lock()
	defer state.Unlock()
	for _, q := range state.commands {
		if q.ID == c.ID {
			mark(q)
			return *q
		}
	}
	return c
}

// chatCarResult is a chat car the mod reported, to keep (after the lock).
type chatCarResult struct{ guid, entity, class string }

// keepChatCars stores the chat cars the results reported.
func keepChatCars(found []chatCarResult, now time.Time) {
	for _, f := range found {
		if err := saveChatCar(f.guid, f.entity, f.class, now); err != nil {
			log.Printf("recon-mod: keeping %s's chat vehicle: %v", f.guid, err)
		}
	}
}

// ErrNoChatVehicle is !remove's answer when the player has no chat car.
var ErrNoChatVehicle = errors.New("You don't have a spawned vehicle")

// RemoveChatVehicle queues the removal of the player's chat car (matched by
// persistent ID and class, its crew put out first) and returns its class.
// It is forgotten once the mod has removed it or says it's already gone.
func RemoveChatVehicle(guid string, now time.Time) (CommandStatus, string, error) {
	pid, class, ok := chatCarOf(guid)
	if !ok {
		return CommandStatus{}, "", ErrNoChatVehicle
	}
	c, err := QueueWorld(Command{Action: "removeEntity", Text: pid, Stat: class}, now)
	if err != nil {
		return c, class, err
	}
	return markCommand(c, func(q *CommandStatus) { q.RemoveFor = guid }), class, nil
}

func forgetChatCar(guid string) {
	if db == nil {
		return
	}
	if _, err := db.Exec(`DELETE FROM chat_vehicles WHERE guid = ?`, strings.ToLower(guid)); err != nil {
		log.Printf("recon-mod: forgetting %s's chat vehicle: %v", guid, err)
	}
}
