// Package livemap is ReCON's side of recon-mod, the DayZ server-side mod
// (github.com/MowMdown/ReCON-Mod): it adds the Live Map page and the API
// the mod talks to (see Start). The mod posts every online player's
// state to /api/mod/sync every second or so (Sync), with the deaths since
// the last sync and how the last commands went; the reply carries the
// commands queued here since (Queue). The mod proves it is the game server
// with the RCON password, which ReCON already has.
//
// Players come by SteamID64; their BattlEye GUID (ReCON's key for a
// player) is worked out from it.
package livemap

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Protocol is the sync format version this ReCON speaks.
const Protocol = 1

// MinMod is the oldest recon-mod this ReCON takes syncs from.
const MinMod = "1.1.0"

// modAtLeast says whether the mod's version v is at least want (both
// "1.0.3"; a version with a suffix, "1.0.3-dev", counts as its numbers).
func modAtLeast(v, want string) bool {
	num := func(s string) []int {
		s = strings.TrimPrefix(strings.TrimSpace(s), "v")
		if i := strings.IndexAny(s, "-+ "); i >= 0 {
			s = s[:i]
		}
		var out []int
		for _, p := range strings.Split(s, ".") {
			n := 0
			for _, r := range p {
				if r < '0' || r > '9' {
					break
				}
				n = n*10 + int(r-'0')
			}
			out = append(out, n)
		}
		return out
	}
	a, b := num(v), num(want)
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return true
}

var (
	// staleAfter is how long after the last sync the mod counts as
	// disconnected and its data as old.
	staleAfter = 5 * time.Second
	// watchFor is how long a player stays watched (their inventory sent)
	// after a page last asked for them.
	watchFor = 15 * time.Second
	// commandTimeout is how long a queued command waits for the mod to
	// pick it up and answer before it is given up.
	commandTimeout = 30 * time.Second
	// keepResults is how many finished commands are kept for the pages.
	keepResults = 50
)

var state struct {
	sync.Mutex
	lastSync time.Time
	mod      string
	world    string
	date     [5]int // year, month, day, hour, minute
	weather  World
	players  map[string]Player // by GUID
	// Watched players (by GUID: until when), and their last inventories.
	watch     map[string]time.Time
	inventory map[string]Inventory
	// Where each player was before their last teleport (by GUID), for back.
	previous map[string]Position
	// The items the server can spawn, as far as they have come in, and how
	// many there are; catalogTypes is filled once all are in.
	catalog      []CatalogItem
	catalogTotal int
	catalogTypes map[string]CatalogItem
	slots        []SlotName // every slot's name (from the catalog's first page)
	// The vehicles as last sent, and when (zero: not yet this connection).
	vehicles   []Vehicle
	vehiclesAt time.Time
	// Vehicles asked about (by id: until when to keep asking), and what is
	// in them. An ask is answered once: the mod sends it in one sync.
	vehWatch  map[int]time.Time
	vehDetail map[int]VehicleDetail
	// The map's dynamic events, sent with the vehicles.
	worldEvents []WorldEvent
	// The map whose vehicles.json was looked for this connection.
	vehFileFor string
	// The map the mod last reported, kept in the database (maps.go), so
	// the Live Map can show it while the mod isn't connected.
	lastWorld string
	// The mod has sent occupied vehicles this connection.
	crewSent bool
	crewLast []Vehicle // the occupied ones the last sync brought
	// The predators as last sent (nil: not yet this connection).
	predators []Predator
	// The map's place names, and the world they are of (asked for once a connection).
	places    []Place
	placesFor string
	tiers     *TierGrid // from the mod; nil: it couldn't, or hasn't yet
	tiersFor  string    // the world the mod last answered WantTiers for
	nextID    int
	commands  []*CommandStatus // oldest first: queued and sent ones, then the last keepResults finished
	// SteamIDs saved to the players table this run (one write per player).
	steamSaved map[string]bool
	refused    string // the last refusal logged, so it isn't logged every second
	// What the last cleanup searches found, by command id (cleanupFound).
	found map[int][]Found
	// What the last lookups read from the mod's files, by command id (Lookup).
	lookups map[int]Result
}

// keySource is the RCON password the mod must send (read on every sync,
// so RCON Settings changing it applies at once).
var keySource = func() string { return "" }

// saveSteamID stores a player's SteamID64 in ReCON (nil: not stored).
var saveSteamID func(guid, steamID string) error

// ErrRefused is a sync with the wrong password.
var ErrRefused = errors.New("wrong RCON password: set the mod's \"password\" to the RCON password ReCON uses")

// Sync takes in one sync from the mod and returns the commands to run.
func Sync(req SyncRequest, now time.Time) (SyncReply, error) {
	want := keySource()
	if want == "" || subtle.ConstantTimeCompare([]byte(req.Key), []byte(want)) != 1 {
		// The lengths (never the passwords) tell a typo from a different password.
		logRefusalKeyed(ErrRefused.Error(), fmt.Sprintf("%s (the mod sent a password of %d characters; ReCON's has %d)",
			ErrRefused.Error(), len(req.Key), len(want)))
		return SyncReply{Error: ErrRefused.Error()}, ErrRefused
	}
	if req.V != Protocol {
		msg := "the mod speaks protocol " + strconv.Itoa(req.V) + ", this ReCON " + strconv.Itoa(Protocol) + ": update both to the same release"
		logRefusal(msg)
		return SyncReply{Error: msg}, errors.New(msg)
	}
	if !modAtLeast(req.Mod, MinMod) {
		msg := "recon-mod " + req.Mod + " is too old: this ReCON needs recon-mod " + MinMod + " or later"
		logRefusal(msg)
		return SyncReply{Error: msg}, errors.New(msg)
	}
	players := make(map[string]Player, len(req.Players))
	var newSteam [][2]string
	var chatCars []chatCarResult // chat cars the results reported, kept after the lock
	var forgetCars []string      // chat cars !remove got rid of, forgotten after the lock
	saveWorld := ""
	var restoredSaves [][2]any // restoreDeath results: save id, how many given back in all; saved after the lock
	state.Lock()
	if w := strings.ToLower(req.World); w != "" && w != state.lastWorld {
		state.lastWorld, saveWorld = w, w
	}
	fresh := state.lastSync.IsZero() || now.Sub(state.lastSync) > staleAfter
	if fresh {
		log.Printf("recon-mod: the mod (version %s) connected (%s, %d players)", req.Mod, req.World, len(req.Players))
		// The server may have restarted with other mods: fetch the item list again.
		state.catalog, state.catalogTotal, state.catalogTypes, state.slots = nil, 0, nil, nil
		state.places, state.placesFor = nil, ""
		state.tiers, state.tiersFor = nil, ""
		state.predators, state.vehFileFor = nil, ""
		state.crewSent = false
		resetSpots()
	}
	takeCatalog(req)
	if req.VehiclesSent {
		state.vehicles, state.vehiclesAt = req.Vehicles, now
		if state.vehicles == nil {
			state.vehicles = []Vehicle{}
		}
		state.worldEvents = req.WorldEvents
		if state.worldEvents == nil {
			state.worldEvents = []WorldEvent{}
		}
		gasReapply(state.worldEvents, now)
	}
	if req.CrewSent {
		state.crewSent = true
		state.crewLast = req.CrewVehicles
		if state.crewLast == nil {
			state.crewLast = []Vehicle{}
		}
		if !bool(req.VehiclesSent) && len(req.CrewVehicles) > 0 && !state.vehiclesAt.IsZero() {
			state.vehicles = mergeVehicles(state.vehicles, req.CrewVehicles)
		}
	}
	if req.PredatorsSent {
		state.predators = req.Predators
		if state.predators == nil {
			state.predators = []Predator{}
		}
	}
	takeTiers(req)
	var gotPlaces []Place // written to locations.json after the lock, if the map has none
	if req.PlacesSent {
		state.places, state.placesFor = tidyPlaces(latinPlaces(req.Places)), strings.ToLower(req.World)
		gotPlaces = state.places
		if state.places == nil {
			state.places = []Place{}
		}
	}
	for _, d := range req.VehicleDetails {
		if state.vehDetail == nil {
			state.vehDetail = map[int]VehicleDetail{}
		}
		if d.Zones == nil {
			d.Zones = []Zone{}
		}
		if d.Items == nil {
			d.Items = []Item{}
		}
		d.At = now
		state.vehDetail[d.ID] = d
		delete(state.vehWatch, d.ID) // answered: don't ask again
	}
	for id, d := range state.vehDetail {
		if now.Sub(d.At) > 5*time.Minute {
			delete(state.vehDetail, id)
		}
	}
	state.refused = ""
	if state.steamSaved == nil {
		state.steamSaved = map[string]bool{}
	}
	for _, p := range req.Players {
		id, err := strconv.ParseUint(p.SteamID, 10, 64)
		if err != nil {
			continue
		}
		guid := battlEyeGUID(id)
		if p.Inv {
			if state.inventory == nil {
				state.inventory = map[string]Inventory{}
			}
			items := p.Inventory
			if items == nil {
				items = []Item{}
			}
			state.inventory[guid] = Inventory{Items: items, At: now}
		}
		p.Inv, p.Inventory = false, nil
		players[guid] = Player{GUID: guid, PlayerState: p, Illnesses: Illnesses(p.Agents)}
		if !state.steamSaved[guid] {
			state.steamSaved[guid] = true
			newSteam = append(newSteam, [2]string{guid, p.SteamID})
		}
	}
	state.lastSync, state.mod, state.world, state.players = now, req.Mod, req.World, players
	state.date = [5]int{req.Year, req.Month, req.Day, req.Hour, req.Minute}
	state.weather = req.Weather

	// Results of what was sent.
	var done []CommandStatus // player commands finished this sync, for the activity
	byID := map[int]*CommandStatus{}
	for _, c := range state.commands {
		byID[c.ID] = c
	}
	for _, r := range req.Results {
		c := byID[r.ID]
		if c == nil || (c.Status != "sent" && c.Status != "expired") {
			continue
		}
		c.Status, c.Error, c.Finished, c.Count = "done", "", now, r.Count
		if c.Action == "cleanup" && c.Value == 0 {
			keepFound(c.ID, r.Found)
		}
		if lookupActions[c.Action] {
			keepLookup(c.ID, r)
		}
		if c.Action == "restoreDeath" && r.Count > 0 { // also when some classes weren't made: the rest were
			restoredSaves = append(restoredSaves, [2]any{c.Text, r.Count})
		}
		if c.RemoveFor != "" && (bool(r.OK) || r.Error == "it's already gone") {
			forgetCars = append(forgetCars, c.RemoveFor)
		}
		if bool(r.OK) && c.ChatCar && r.Entity != "" {
			chatCars = append(chatCars, chatCarResult{c.GUID, r.Entity, c.Text})
		}
		if bool(r.OK) && c.GUID != "" && !lookupActions[c.Action] { // a lookup isn't an admin action
			done = append(done, *c)
		}
		if !r.OK {
			c.Status, c.Error = "failed", r.Error
		} else if c.From != nil {
			if state.previous == nil {
				state.previous = map[string]Position{}
			}
			from := *c.From
			from.At = now
			state.previous[c.GUID] = from
		}
	}
	// What to send: everything queued, unless it waited too long.
	reply := SyncReply{OK: true, Commands: []Command{}, Watch: []string{}, RaidAlerts: RaidAlerts(), RaidCooldown: RaidCooldown(), GasStockOff: GasStockOff()}
	if len(state.catalog) < state.catalogTotal {
		reply.CatalogNext = len(state.catalog) + 1
	}
	for id, until := range state.vehWatch {
		if now.After(until) {
			delete(state.vehWatch, id)
			continue
		}
		reply.WatchVehicles = append(reply.WatchVehicles, id)
	}
	sort.Ints(reply.WatchVehicles)
	reply.WantPlaces = state.placesFor != strings.ToLower(req.World)
	reply.WantTiers = state.tiersFor != strings.ToLower(req.World)
	for g, until := range state.watch {
		if now.After(until) {
			delete(state.watch, g)
			continue
		}
		if p, ok := players[g]; ok {
			reply.Watch = append(reply.Watch, p.SteamID)
		}
	}
	sort.Strings(reply.Watch)
	for g := range state.inventory {
		if _, ok := players[g]; !ok {
			delete(state.inventory, g) // gone: their next inventory starts fresh
		}
	}
	for _, c := range state.commands {
		switch {
		case c.Status == "queued" && now.Sub(c.Queued) > commandTimeout:
			c.Status, c.Error, c.Finished = "expired", "the mod didn't pick it up in time", now
		case c.Status == "queued":
			c.Status = "sent"
			reply.Commands = append(reply.Commands, c.Command)
		case c.Status == "sent" && now.Sub(c.Queued) > commandTimeout:
			c.Status, c.Error, c.Finished = "expired", "no answer from the mod", now
		}
	}
	trimCommands()
	state.Unlock()

	for _, r := range restoredSaves {
		if err := setRestored(r[0].(string), r[1].(int)); err != nil {
			log.Printf("recon-mod: noting a restore: %v", err)
		}
	}

	reply.WatchPlaced = takePlaced(req, now)
	reply.WantMission, reply.SpotsSet, reply.SpotChecks = takeSpots(req, now)
	keepChatCars(chatCars, now)
	for _, g := range forgetCars {
		forgetChatCar(g)
	}
	if gotPlaces != nil {
		maybeWriteLocations(req.World, gotPlaces)
	}
	if saveWorld != "" {
		saveLastWorld(saveWorld)
	}
	if saveSteamID != nil {
		for _, g := range newSteam {
			if err := saveSteamID(g[0], g[1]); err != nil {
				log.Printf("recon-mod: saving %s's SteamID: %v", g[0], err)
			}
		}
	}
	recordActivity(players, req.Events, done, fresh, now)
	runPvE(players, req.Events, now)
	runGM(players, req.Events, now)
	if db != nil {
		for _, e := range req.Events {
			if e.Type != "kill" {
				continue
			}
			k := Kill{At: now, VictimName: e.VictimName, KillerName: e.KillerName,
				Weapon: e.Weapon, Cause: e.Cause, Agents: e.Agents, Distance: e.Distance, X: e.X, Z: e.Z,
				SaveID: e.SaveID, SaveItems: e.SaveItems}
			k.VictimGUID = guidOf(e.Victim)
			k.KillerGUID = guidOf(e.Killer)
			if _, err := addKill(k); err != nil {
				log.Printf("recon-mod: saving a kill: %v", err)
			}
		}
	}
	return reply, nil
}

// takeCatalog adds the catalog entries a sync carries (state is locked).
func takeCatalog(req SyncRequest) {
	if req.CatalogTotal != state.catalogTotal {
		state.catalog, state.catalogTotal, state.catalogTypes = nil, req.CatalogTotal, nil
	}
	if req.CatalogAt == 0 && len(req.Slots) > 0 {
		state.slots = req.Slots
	}
	if req.CatalogAt != len(state.catalog) || len(req.Catalog) == 0 || state.catalogTypes != nil {
		return // not the entries asked for next (a resend, or out of step): asked again
	}
	for _, it := range req.Catalog {
		if len(state.catalog) >= state.catalogTotal {
			break
		}
		state.catalog = append(state.catalog, it)
	}
	if len(state.catalog) == state.catalogTotal {
		sort.Slice(state.catalog, func(a, b int) bool {
			na, nb := strings.ToLower(itemName(state.catalog[a])), strings.ToLower(itemName(state.catalog[b]))
			if na != nb {
				return na < nb
			}
			return state.catalog[a].Type < state.catalog[b].Type
		})
		state.catalogTypes = make(map[string]CatalogItem, len(state.catalog))
		for _, it := range state.catalog {
			state.catalogTypes[it.Type] = it
		}
		log.Printf("recon-mod: got the list of %d items the server can spawn", len(state.catalog))
		if err := saveFitRules(state.catalog, state.slots); err != nil {
			log.Printf("recon-mod: couldn't save the fit rules: %v", err)
		}
	}
}

// itemName is an item's display name, or its class name when it has none
// (or only an untranslated string key).
func itemName(it CatalogItem) string {
	if it.Name == "" || strings.HasPrefix(it.Name, "$") {
		return it.Type
	}
	return it.Name
}

// Catalog is every item the server can spawn, sorted by name, once the mod
// has sent them all (complete false until then, or while it isn't connected).
func Catalog(now time.Time) (items []CatalogItem, complete bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) || state.catalogTypes == nil {
		return []CatalogItem{}, false
	}
	return state.catalog, true
}

// CatalogForPage is Catalog with the slots' names, for the browser: while
// the mod isn't connected it's the copy saved when it last sent them (live
// false), if there is one.
func CatalogForPage(now time.Time) (items []CatalogItem, slots []SlotName, complete, live bool) {
	state.Lock()
	if connected(now) {
		defer state.Unlock()
		if state.catalogTypes == nil {
			return []CatalogItem{}, []SlotName{}, false, true
		}
		if state.slots == nil {
			return state.catalog, []SlotName{}, true, true
		}
		return state.catalog, state.slots, true, true
	}
	state.Unlock()
	items, slots, ok := loadFitRules()
	if !ok {
		return []CatalogItem{}, []SlotName{}, false, false
	}
	return items, slots, true, false
}

// Vehicles is every vehicle on the server as the mod last sent them, and
// when (sent false: none yet, or the mod isn't connected).
func Vehicles(now time.Time) (vs []Vehicle, at time.Time, sent bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) || state.vehiclesAt.IsZero() {
		return []Vehicle{}, time.Time{}, false
	}
	return state.vehicles, state.vehiclesAt, true
}

// Predators is the bears, wolves and guard dogs as the mod last sent them
// (sent false: none yet, or the mod isn't connected).
func Predators(now time.Time) (ps []Predator, sent bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) || state.predators == nil {
		return []Predator{}, false
	}
	return state.predators, true
}

// WorldEvents is the map's dynamic events as the mod last sent them (sent
// false: none yet, or the mod isn't connected).
func WorldEvents(now time.Time) (es []WorldEvent, sent bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) || state.worldEvents == nil {
		return []WorldEvent{}, false
	}
	return state.worldEvents, true
}

// Places is the map's place names, and the world they are of (sent false:
// none yet, or the mod isn't connected).
// The map's locations.json, when it has one, is shown in place of the
// game's names, even while the mod is away (for the last map it ran).
func Places(now time.Time) (ps []Place, world string, sent bool) {
	state.Lock()
	on := connected(now) && state.places != nil
	ps, world = state.places, state.placesFor
	if !on {
		world = state.lastWorld
	}
	state.Unlock()
	if file, ok := loadLocations(world); ok {
		return file, world, true
	}
	if !on {
		return []Place{}, "", false
	}
	return ps, world, true
}

// logRefusal logs why a sync was refused, once until the reason (key)
// changes or a sync is accepted.
func logRefusal(msg string) { logRefusalKeyed(msg, msg) }

func logRefusalKeyed(key, msg string) {
	state.Lock()
	defer state.Unlock()
	if state.refused != key {
		state.refused = key
		log.Printf("recon-mod: refused a sync from the mod: %s", msg)
	}
}

// guidOf is the GUID of a SteamID64 ("" for none).
func guidOf(steamID string) string {
	id, err := strconv.ParseUint(steamID, 10, 64)
	if err != nil || id == 0 {
		return ""
	}
	return battlEyeGUID(id)
}

// trimCommands keeps the open commands and the last keepResults finished.
func trimCommands() {
	finished := 0
	for _, c := range state.commands {
		if c.Status != "queued" && c.Status != "sent" {
			finished++
		}
	}
	if finished <= keepResults {
		return
	}
	drop := finished - keepResults
	kept := state.commands[:0]
	for _, c := range state.commands {
		if drop > 0 && c.Status != "queued" && c.Status != "sent" {
			drop--
			continue
		}
		kept = append(kept, c)
	}
	state.commands = kept
}

// illnessNames are eAgents' bits.
var illnessNames = []string{"cholera", "influenza", "salmonella", "brain disease", "food poisoning",
	"chemical poisoning", "wound infection", "nerve agent", "heavy metal poisoning", "silicosis", "eye irritation"}

// Illnesses names the eAgents bits in agents.
func Illnesses(agents int) []string {
	out := []string{}
	for i, n := range illnessNames {
		if agents&(1<<i) != 0 {
			out = append(out, n)
		}
	}
	return out
}

// Current is the mod's connection and every online player's state (none
// once the mod stopped syncing), sorted by name.
func Current(now time.Time) (Status, []Player) {
	state.Lock()
	defer state.Unlock()
	st := Status{LastSync: state.lastSync, Mod: state.mod, World: state.world, Date: state.date, Weather: state.weather}
	if st.World == "" {
		st.World = state.lastWorld // the mod isn't connected (or not since a restart): its last map
	}
	st.Connected = connected(now)
	out := []Player{}
	if st.Connected {
		for _, p := range state.players {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
	return st, out
}

// PlayerOf is one online player's live state.
func PlayerOf(guid string, now time.Time) (Player, bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) {
		return Player{}, false
	}
	p, ok := state.players[strings.ToLower(guid)]
	return p, ok
}

// Watch asks the mod for a player's inventory for the next watchFor.
func Watch(guid string, now time.Time) {
	state.Lock()
	defer state.Unlock()
	if state.watch == nil {
		state.watch = map[string]time.Time{}
	}
	state.watch[strings.ToLower(guid)] = now.Add(watchFor)
}

// watchBriefly has the mod send guid's inventory in the next sync or so,
// unless a longer watch (Watch) is already on.
func watchBriefly(guid string, now time.Time) {
	state.Lock()
	defer state.Unlock()
	if state.watch == nil {
		state.watch = map[string]time.Time{}
	}
	g := strings.ToLower(guid)
	if until := now.Add(2 * time.Second); state.watch[g].Before(until) {
		state.watch[g] = until
	}
}

// AskVehicle asks the mod, once, for what is in a vehicle now: it is sent
// in the next sync (asked until it is, for up to watchFor). What came in
// before is forgotten, so VehicleOf has nothing until then.
func AskVehicle(id int, now time.Time) {
	state.Lock()
	defer state.Unlock()
	if state.vehWatch == nil {
		state.vehWatch = map[int]time.Time{}
	}
	state.vehWatch[id] = now.Add(watchFor)
	delete(state.vehDetail, id)
}

// VehicleOf is a vehicle as last sent, and what is in it if the mod has
// sent that (false: no such vehicle, or the mod isn't connected).
func VehicleOf(id int, now time.Time) (v Vehicle, d VehicleDetail, haveDetail, ok bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) {
		return
	}
	for _, x := range state.vehicles {
		if x.ID == id {
			v, ok = x, true
			break
		}
	}
	d, haveDetail = state.vehDetail[id]
	return
}

// InventoryOf is a player's last inventory from the mod (false: none yet,
// or the mod isn't connected).
func InventoryOf(guid string, now time.Time) (Inventory, bool) {
	state.Lock()
	defer state.Unlock()
	if !connected(now) {
		return Inventory{}, false
	}
	inv, ok := state.inventory[strings.ToLower(guid)]
	return inv, ok
}

// Commands is the open and recent commands, newest first; for one player
// when guid isn't "".
func Commands(guid string) []CommandStatus {
	state.Lock()
	defer state.Unlock()
	out := []CommandStatus{}
	for i := len(state.commands) - 1; i >= 0; i-- {
		c := state.commands[i]
		if guid == "" || c.GUID == strings.ToLower(guid) {
			out = append(out, *c)
		}
	}
	return out
}

// Actions are the commands the mod runs on a player (back is a teleport to
// where they were before the last one), and StatMaxs the stats "set" can
// change, with their largest values (shock, stamina and temperature are
// read only).
var (
	Actions = map[string]bool{"heal": true, "dry": true, "kill": true, "teleport": true, "teleportTo": true, "back": true, "set": true, "message": true, "spawn": true, "equip": true, "condition": true, "restore": true,
		"god": true, "aiIgnore": true, "freeze": true, "cure": true, "curse": true, "restoreDeath": true}
	// Ailments a cure takes away, and the curses.
	cures    = map[string]bool{"bleeding": true, "legs": true, "unconscious": true, "restrained": true, "illness": true}
	curses   = map[string]bool{"bleed": true, "legs": true, "knockout": true}
	StatMaxs = map[string]float64{"health": 100, "blood": 5000, "water": 5000, "energy": 5000, "heatBuffer": 30}
)

// Queue adds a command for an online player (guid); c.SteamID and, for
// teleportTo, c.Target (a GUID here) are filled from the live state.
// Errors are user-facing.
func Queue(guid string, c Command, now time.Time) (CommandStatus, error) {
	if !Actions[c.Action] {
		return CommandStatus{}, errors.New("unknown action")
	}
	switch c.Action {
	case "set":
		max, ok := StatMaxs[c.Stat]
		if !ok {
			return CommandStatus{}, errors.New("stat is health, blood, water, energy or heatBuffer (shock, stamina and temperature are read only)")
		}
		if c.Value < 0 || c.Value > max {
			return CommandStatus{}, errors.New(c.Stat + " is from 0 to " + strconv.FormatFloat(max, 'f', -1, 64))
		}
	case "teleport":
		if c.X <= 0 || c.Z <= 0 {
			return CommandStatus{}, errors.New("pick where to teleport them")
		}
	case "restore":
		// Items are what to give back (players.go).
		if len(c.Items) == 0 {
			return CommandStatus{}, errors.New("pick the items to give back")
		}
	case "restoreDeath":
		// Text is the save (RestoreDeath), IDs the items in it to give back.
		if c.Text == "" || len(c.IDs) == 0 {
			return CommandStatus{}, errors.New("pick the items to give back")
		}
	case "spawn":
		c.Text = strings.TrimSpace(c.Text)
		if c.Text == "" {
			return CommandStatus{}, errors.New("pick an item to spawn")
		}
		if c.Value != float64(int(c.Value)) || c.Value < 1 || c.Value > maxSpawn {
			return CommandStatus{}, errors.New("spawn 1 to " + strconv.Itoa(maxSpawn) + " at a time")
		}
		// Where it goes rides in Stat: ground (""), inventory or hands (one).
		switch c.Stat {
		case "", "ground":
			c.Stat = ""
		case "inventory":
		case "hands":
			c.Value = 1
		default:
			return CommandStatus{}, errors.New("spawn on the ground, in their inventory or in their hands")
		}
	case "condition":
		// Text is the item's id (ReCON_Item.id), Value its condition: 0
		// pristine, 1 worn, 2 damaged, 3 badly damaged, 4 ruined.
		if _, err := strconv.Atoi(c.Text); err != nil {
			return CommandStatus{}, errors.New("pick an item")
		}
		if c.Value != float64(int(c.Value)) || c.Value < 0 || c.Value > 4 {
			return CommandStatus{}, errors.New("pick a condition: pristine, worn, damaged, badly damaged or ruined")
		}
	case "message":
		if err := checkMessage(&c); err != nil {
			return CommandStatus{}, err
		}
	case "god", "aiIgnore", "freeze":
		if c.Value != 0 && c.Value != 1 {
			return CommandStatus{}, errors.New(c.Action + " is 1 (on) or 0 (off)")
		}
	case "cure":
		if !cures[c.Text] {
			return CommandStatus{}, errors.New("pick an ailment: bleeding, legs, unconscious, restrained or illness")
		}
		if c.Text == "illness" && agentBit(c.Value) == 0 {
			return CommandStatus{}, errors.New("pick an illness")
		}
	case "curse":
		if !curses[c.Text] {
			return CommandStatus{}, errors.New("pick a curse: bleed, legs or knockout")
		}
	}
	guid = strings.ToLower(guid)
	state.Lock()
	defer state.Unlock()
	if !connected(now) {
		return CommandStatus{}, errors.New("recon-mod isn't connected")
	}
	p, ok := state.players[guid]
	if !ok {
		return CommandStatus{}, errors.New("the player isn't online")
	}
	c.SteamID = p.SteamID
	back := false
	switch c.Action {
	case "teleportTo":
		t, ok := state.players[strings.ToLower(c.Target)]
		if !ok {
			return CommandStatus{}, errors.New("the player to go to isn't online")
		}
		c.Target = t.SteamID
	case "spawn":
		if state.catalogTypes == nil {
			return CommandStatus{}, errors.New("the item list hasn't come in from the mod yet")
		}
		it, ok := state.catalogTypes[c.Text]
		if !ok {
			return CommandStatus{}, errors.New(c.Text + " isn't an item the server can spawn")
		}
		switch it.Kind {
		case "vehicle":
			c.Value, c.Stat = 1, "" // whole, one at a time, in front of them
		case "animal", "infected":
			c.Stat = "" // on the ground in front of them
		}
	case "equip":
		if state.catalogTypes == nil {
			return CommandStatus{}, errors.New("the item list hasn't come in from the mod yet")
		}
		it, ok := state.catalogTypes[c.Text]
		if !ok || it.Kind == "vehicle" || it.Kind == "animal" || it.Kind == "infected" {
			return CommandStatus{}, errors.New(c.Text + " isn't an item that can be put on a player")
		}
		if strings.EqualFold(c.Stat, "hands") {
			if strings.TrimLeft(c.Target, "0") != "" {
				return CommandStatus{}, errors.New("only a player has hands")
			}
			c.Stat = "Hands" // as the mod spells it
		} else if c.Stat != "" && !hasSlot(it.Slots, c.Stat) {
			return CommandStatus{}, errors.New(c.Text + " doesn't go in " + c.Stat)
		}
		if strings.Trim(c.Target, "0123456789") != "" {
			return CommandStatus{}, errors.New("bad item id " + c.Target)
		}
	case "back":
		prev, ok := state.previous[guid]
		if !ok {
			return CommandStatus{}, errors.New("they haven't been teleported yet, so there is no previous spot")
		}
		// The mod runs it as a plain teleport, to the exact spot (height too).
		c.Action, c.X, c.Y, c.Z, c.Target = "teleport", prev.X, prev.Y, prev.Z, ""
		back = true
	}
	cs := add(c, guid, now)
	if c.Action == "teleport" || c.Action == "teleportTo" {
		// add keeps a pointer; set From and Back on the stored one.
		stored := state.commands[len(state.commands)-1]
		stored.From = &Position{X: p.X, Y: p.Y, Z: p.Z}
		stored.Back = back
		cs = *stored
	}
	return cs, nil
}

// Previous is where a player was before their last teleport.
func Previous(guid string) (Position, bool) {
	state.Lock()
	defer state.Unlock()
	p, ok := state.previous[strings.ToLower(guid)]
	return p, ok
}

// maxSpawn is the most of one item a spawn makes.
const maxSpawn = 20

// connected reports whether the mod synced lately (state is locked).
func connected(now time.Time) bool {
	return !state.lastSync.IsZero() && now.Sub(state.lastSync) <= staleAfter
}

// isConnected is connected, taking the lock.
func isConnected(now time.Time) bool {
	state.Lock()
	defer state.Unlock()
	return connected(now)
}

// add queues a checked command (state is locked).
func add(c Command, guid string, now time.Time) CommandStatus {
	state.nextID++
	c.ID = state.nextID
	cs := &CommandStatus{Command: c, GUID: guid, Status: "queued", Queued: now}
	state.commands = append(state.commands, cs)
	return *cs
}

// WorldActions are the commands on the world rather than a player.
var WorldActions = map[string]bool{"weather": true, "weatherMode": true, "storm": true, "rainThresholds": true, "date": true, "freezeTime": true, "deleteVehicle": true, "deleteAnimal": true, "spawnAt": true, "removeEntity": true,
	"broadcast": true, "cleanup": true}

// checkMessage trims a message's text and checks its length.
func checkMessage(c *Command) error {
	c.Text = strings.TrimSpace(c.Text)
	if c.Text == "" {
		return errors.New("type a message")
	}
	if len(c.Text) > 500 {
		return errors.New("the message is longer than 500 characters")
	}
	return nil
}

// keepFound keeps a search's results (state is locked), the last few only.
func keepFound(id int, f []Found) {
	if state.found == nil {
		state.found = map[int][]Found{}
	}
	if f == nil {
		f = []Found{}
	}
	state.found[id] = f
	for k := range state.found {
		if k < id-20 {
			delete(state.found, k)
		}
	}
}

// CleanupFound is a cleanup search's status and, once done, what it found.
func CleanupFound(id int) (CommandStatus, []Found, bool) {
	state.Lock()
	defer state.Unlock()
	for _, c := range state.commands {
		if c.ID == id && c.Action == "cleanup" {
			return *c, state.found[id], true
		}
	}
	return CommandStatus{}, nil, false
}

// lookupActions read a player's files on the game server (the mod keeps
// them; ReCON asks when a page needs one): online or not, and not admin
// actions. deathSave's Text is the save's id.
var lookupActions = map[string]bool{"itemHistory": true, "deathSave": true, "lastInventory": true}

// QueueLookup asks the mod for one of a player's files (lookupActions),
// online or not: their SteamID from the players table when they're offline.
func QueueLookup(guid, action, text string, now time.Time) (CommandStatus, error) {
	if !lookupActions[action] {
		return CommandStatus{}, errors.New("unknown lookup")
	}
	guid = strings.ToLower(guid)
	steam := steamIDOf(guid)
	state.Lock()
	defer state.Unlock()
	if !connected(now) {
		return CommandStatus{}, errors.New("recon-mod isn't connected")
	}
	if p, ok := state.players[guid]; ok {
		steam = p.SteamID
	}
	if steam == "" {
		return CommandStatus{}, errors.New("ReCON has no SteamID for them yet")
	}
	return add(Command{Action: action, SteamID: steam, Text: text}, guid, now), nil
}

// steamIDOf is the SteamID64 ReCON keeps for guid ("" none).
func steamIDOf(guid string) string {
	if db == nil {
		return ""
	}
	var s string
	if err := db.QueryRow(`SELECT COALESCE(steam_id, '') FROM players WHERE lower(guid) = lower(?)`, guid).Scan(&s); err != nil {
		return ""
	}
	return s
}

// keepLookup keeps what a lookup read (state is locked), the last few only.
func keepLookup(id int, r Result) {
	if state.lookups == nil {
		state.lookups = map[int]Result{}
	}
	state.lookups[id] = r
	for k := range state.lookups {
		if k < id-20 {
			delete(state.lookups, k)
		}
	}
}

// Lookup is a lookup's status and, once the mod answered, what it read.
func Lookup(id int) (CommandStatus, Result, bool) {
	state.Lock()
	defer state.Unlock()
	for _, c := range state.commands {
		if c.ID == id && lookupActions[c.Action] {
			return *c, state.lookups[id], true
		}
	}
	return CommandStatus{}, Result{}, false
}

// agentBit is v as one eAgents bit (1, 2, 4...), or 0 when it isn't one.
func agentBit(v float64) int {
	b := int(v)
	if float64(b) != v || b <= 0 || b&(b-1) != 0 || b > 1<<10 {
		return 0
	}
	return b
}

// weatherMax is each weather part's largest value.
var weatherMax = map[string]float64{"overcast": 1, "rain": 1, "fog": 1, "snow": 1, "windSpeed": 50, "windDir": 360}

// QueueWorld adds a command on the weather or the in-game time. Errors are
// user-facing.
func QueueWorld(c Command, now time.Time) (CommandStatus, error) {
	if err := checkWorld(&c); err != nil {
		return CommandStatus{}, err
	}
	state.Lock()
	defer state.Unlock()
	if !connected(now) {
		return CommandStatus{}, errors.New("recon-mod isn't connected")
	}
	if c.Action == "spawnAt" {
		if state.catalogTypes == nil {
			return CommandStatus{}, errors.New("the item list hasn't come in from the mod yet")
		}
		it, ok := state.catalogTypes[c.Text]
		if !ok {
			return CommandStatus{}, errors.New(c.Text + " isn't an item the server can spawn")
		}
		if it.Kind == "vehicle" {
			c.Value = 1 // whole, one at a time
		}
	}
	return add(c, "", now), nil
}

func checkWorld(c *Command) error {
	if !WorldActions[c.Action] {
		return errors.New("unknown action")
	}
	c.SteamID, c.Target = "", ""
	switch c.Action {
	case "removeEntity":
		// Text is the object's persistent ID, Stat its class: the mod removes
		// it only if both match.
		c.Text, c.Stat = strings.TrimSpace(c.Text), strings.TrimSpace(c.Stat)
		if c.Text == "" || c.Stat == "" {
			return errors.New("pick what to remove")
		}
	case "deleteVehicle":
		// Text is the vehicle's id (Vehicle.ID).
		if _, err := strconv.Atoi(c.Text); err != nil {
			return errors.New("pick a vehicle")
		}
	case "deleteAnimal":
		// Text is the predator's id (Predator.ID).
		if _, err := strconv.Atoi(c.Text); err != nil {
			return errors.New("pick an animal")
		}
	case "spawnAt":
		// Text is the class, Value how many, X and Z where.
		c.Text = strings.TrimSpace(c.Text)
		if c.Text == "" {
			return errors.New("pick an item to spawn")
		}
		if c.X <= 0 || c.Z <= 0 {
			return errors.New("pick where to spawn it")
		}
		if c.Value != float64(int(c.Value)) || c.Value < 1 || c.Value > maxSpawn {
			return errors.New("spawn 1 to " + strconv.Itoa(maxSpawn) + " at a time")
		}
	case "weather":
		max, ok := weatherMax[c.Stat]
		if !ok {
			return errors.New("the weather is overcast, rain, fog, snow, windSpeed or windDir")
		}
		if c.Value < 0 || c.Value > max {
			return errors.New(c.Stat + " is from 0 to " + strconv.FormatFloat(max, 'f', -1, 64))
		}
		if c.Transition < 0 || c.Transition > 3600 {
			return errors.New("the change takes 0 to 3600 seconds")
		}
		if c.Hold < 0 || c.Hold > 7*24*3600 {
			return errors.New("it holds for 0 seconds to 7 days")
		}
	case "weatherMode":
		if c.Text != "world" && c.Text != "forecast" && c.Text != "static" {
			return errors.New("the weather mode is world, forecast or static")
		}
	case "storm":
		if c.Value < 0 || c.Value > 1 || c.Min < 0 || c.Min > 1 {
			return errors.New("the storm's density and overcast are from 0 to 1")
		}
		if c.Hold < 1 {
			return errors.New("lightning needs at least 1 second between strikes")
		}
	case "rainThresholds":
		if c.Min < 0 || c.Max > 1 || c.Min > c.Max {
			return errors.New("rain's overcast range is from 0 to 1, lowest first")
		}
		if c.Transition < 0 {
			return errors.New("the time it takes rain to stop can't be negative")
		}
	case "date":
		t := time.Date(c.Year, time.Month(c.Month), c.Day, c.Hour, c.Minute, 0, 0, time.UTC)
		if c.Year < 1 || t.Year() != c.Year || int(t.Month()) != c.Month || t.Day() != c.Day || t.Hour() != c.Hour || t.Minute() != c.Minute {
			return errors.New("that isn't a date and time")
		}
	case "freezeTime":
		if c.Value != 0 && c.Value != 1 {
			return errors.New("freezeTime is 1 (frozen) or 0")
		}
	case "broadcast":
		if err := checkMessage(c); err != nil {
			return err
		}
	case "cleanup":
		if c.X <= 0 || c.Z <= 0 || c.X2 <= 0 || c.Z2 <= 0 || math.Abs(c.X2-c.X) < 1 || math.Abs(c.Z2-c.Z) < 1 {
			return errors.New("draw a box on the map")
		}
		switch {
		case c.Value != 0 && c.Value != 1:
			return errors.New("cleanup's value is 1 (remove) or 0 (search)")
		case c.Value == 1 && len(c.IDs) == 0:
			return errors.New("pick what to remove")
		case c.Value == 0:
			c.IDs = nil
		}
	}
	return nil
}

// reset forgets everything (tests).
func reset() {
	state.Lock()
	defer state.Unlock()
	state.lastSync, state.mod, state.world, state.players = time.Time{}, "", "", nil
	state.nextID, state.commands, state.steamSaved, state.refused = 0, nil, nil, ""
	state.watch, state.inventory, state.previous = nil, nil, nil
	state.catalog, state.catalogTotal, state.catalogTypes, state.slots = nil, 0, nil, nil
	state.predators, state.vehFileFor, state.lastWorld = nil, "", ""
	state.found = nil
	resetPlaced()
}

// battlEyeGUID is the BattlEye GUID of a SteamID64: md5("BE" + the ID as 8
// little-endian bytes), in lower-case hex.
func battlEyeGUID(id uint64) string {
	b := make([]byte, 10)
	b[0], b[1] = 'B', 'E'
	binary.LittleEndian.PutUint64(b[2:], id)
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

// UnmarshalJSON reads true, false, 1, 0 (or "true", "1"...).
func (f *Flag) UnmarshalJSON(b []byte) error {
	switch strings.Trim(strings.TrimSpace(string(b)), `"`) {
	case "true", "1":
		*f = true
	case "false", "0", "", "null":
		*f = false
	default:
		return fmt.Errorf("not a true/false: %s", b)
	}
	return nil
}

// hasSlot says whether slot is one of slots (the game's slot names, any case).
func hasSlot(slots []string, slot string) bool {
	for _, s := range slots {
		if strings.EqualFold(s, slot) {
			return true
		}
	}
	return false
}
