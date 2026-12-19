package livemap

import (
	"time"
)

// SyncRequest is what the mod posts (ReCON_Sync in the mod).
type SyncRequest struct {
	V       int           `json:"v"`
	Mod     string        `json:"mod"`
	Key     string        `json:"key"`
	World   string        `json:"world"`
	Year    int           `json:"year"`
	Month   int           `json:"month"`
	Day     int           `json:"day"`
	Hour    int           `json:"hour"`
	Minute  int           `json:"minute"`
	Weather World         `json:"weather"`
	Players []PlayerState `json:"players"`
	Events  []Event       `json:"events"`
	Results []Result      `json:"results"`
	// The items the server can spawn: Catalog is entries CatalogAt onwards
	// of CatalogTotal, sent while the reply's CatalogNext asks for them.
	CatalogTotal int           `json:"catalogTotal"`
	CatalogAt    int           `json:"catalogAt"`
	Catalog      []CatalogItem `json:"catalog"`
	Slots        []SlotName    `json:"slots"` // every slot's name, with the catalog's first page
	// Every vehicle on the server, in the syncs that have them (every few
	// seconds: VehiclesSent).
	VehiclesSent Flag      `json:"vehiclesSent"`
	Vehicles     []Vehicle `json:"vehicles"`
	// The vehicles the reply's WatchVehicles asked to see inside.
	VehicleDetails []VehicleDetail `json:"vehicleDetails"`
	// The map's dynamic events, sent with the vehicles.
	WorldEvents []WorldEvent `json:"worldEvents"`
	// The objects players placed, every 30 s (PlacedSent), and what is in
	// the ones the reply's WatchPlaced asked about.
	PlacedSent    Flag           `json:"placedSent"`
	Placed        []Placed       `json:"placed"`
	PlacedDetails []PlacedDetail `json:"placedDetails"`
	// The bears, wolves and guard dogs alive on the server, every sync.
	PredatorsSent Flag       `json:"predatorsSent"`
	Predators     []Predator `json:"predators"`
	// The map's place names, when the reply asked for them (WantPlaces).
	// The loot tier grid from areaflags.map, when the reply asked (WantTiers).
	TiersSent  Flag      `json:"tiersSent"`
	Tiers      *ModTiers `json:"tiers"`
	PlacesSent Flag      `json:"placesSent"`
	Places     []Place   `json:"places"`
	// The vehicles with someone in them, every sync (CrewSent), plus each
	// once more after its last player got out.
	CrewSent     Flag      `json:"crewSent"`
	CrewVehicles []Vehicle `json:"crewVehicles"`
	// Mission files the reply's WantMission asked for (events.go).
	MissionFiles []MissionFile `json:"missionFiles"`
	// How many event spots the mod holds to check, and the ones it checked
	// this sync.
	SpotsHeld *int        `json:"spotsHeld"`
	Spots     []SpotState `json:"spots"`
}

// WorldEvent is one of the map's dynamic events (ReCON_WorldEvent).
type WorldEvent struct {
	ID     int     `json:"id"`
	Type   string  `json:"type"`
	Kind   string  `json:"kind"` // crash, gas or area
	X      float64 `json:"x"`
	Y      float64 `json:"y"` // meters above (+) or below (-) the ground (recon-mod 1.0.9)
	Z      float64 `json:"z"`
	Radius float64 `json:"radius"` // an area's, in meters
	Tag    string  `json:"tag"`    // a gas zone ReCON placed: its tag (gaszones.go)
}

// Predator is a bear, wolf or guard dog (ReCON_Predator).
type Predator struct {
	ID      int      `json:"id"`
	Type    string   `json:"type"`
	Kind    string   `json:"kind"` // bear, wolf or dog
	X       float64  `json:"x"`
	Z       float64  `json:"z"`
	Heading float64  `json:"heading"`          // degrees, 0 = north, clockwise
	Health  *float64 `json:"health,omitempty"` // 0-1
}

// Place is one of the map's place names (ReCON_Place).
type Place struct {
	Name string  `json:"name"`
	Type string  `json:"type"` // Capital, City, Village, Local, Marine, Hill, ViewPoint...
	X    float64 `json:"x"`
	Z    float64 `json:"z"`
}

// VehicleDetail is what is in a vehicle (ReCON_VehicleDetail): its damage
// zones' health, and its parts (attachments) and cargo.
type VehicleDetail struct {
	ID    int       `json:"id"`
	Zones []Zone    `json:"zones"`
	Items []Item    `json:"items"`
	At    time.Time `json:"at"` // when it came in (ReCON's)
}

// Zone is one of a vehicle's damage zones.
type Zone struct {
	Name   string  `json:"name"`
	Health float64 `json:"health"` // 0-1
}

// Vehicle is a car, motorbike or boat on the server (ReCON_Vehicle).
type Vehicle struct {
	ID      int     `json:"id"` // its object id, for deleteVehicle
	Type    string  `json:"type"`
	Name    string  `json:"name"`
	X       float64 `json:"x"`
	Z       float64 `json:"z"`
	Heading float64 `json:"heading"`
	Health  float64 `json:"health"` // 0-1
	Fuel    float64 `json:"fuel"`   // 0-1, -1 when it isn't a car
	Crew    int     `json:"crew"`
	Engine  Flag    `json:"engine"`
}

// CatalogItem is an item the server can spawn (ReCON_CatalogItem).
type CatalogItem struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Kind string `json:"kind"` // weapon, magazine, ammo, clothing, food, tool, explosive, building, container, vehicle, animal, infected or item
	// What fits where, from the item's config (recon-mod 1.1.0 on; none for
	// vehicles, animals and infected).
	Slots   []string `json:"slots,omitempty"`   // the slots it can go in
	Att     []string `json:"att,omitempty"`     // the slots it has
	Cargo   []int    `json:"cargo,omitempty"`   // its inside grid: columns, rows
	Size    []int    `json:"size,omitempty"`    // width, height, upright
	Mags    []string `json:"mags,omitempty"`    // a weapon's magazines
	Chamber []string `json:"chamber,omitempty"` // what a weapon loads directly: rounds, clips
	Cap     int      `json:"cap,omitempty"`     // a weapon's internal rounds; a magazine's or ammo's count
	Ammo    []string `json:"ammo,omitempty"`    // a magazine's rounds
}

// SlotName is an inventory slot and its name in the game.
type SlotName struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// PlayerState is one player as the mod reads them (ReCON_PlayerState).
type PlayerState struct {
	SteamID string  `json:"steamId"`
	Name    string  `json:"name"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Z       float64 `json:"z"`
	Heading float64 `json:"heading"`
	Alive   Flag    `json:"alive"`
	Health  float64 `json:"health"`
	Blood   float64 `json:"blood"`
	Shock   float64 `json:"shock"`
	Water   float64 `json:"water"`
	Energy  float64 `json:"energy"`
	Heat    float64 `json:"heat"`
	// The heat buff, shown as "comfort": 0 (none) to HeatBufferMax.
	HeatBuffer      float64 `json:"heatBuffer"`
	HeatBufferMax   float64 `json:"heatBufferMax"`
	HeatBufferCap   float64 `json:"heatBufferCap"`   // the share their clothes allow, 0.35 to 1
	HeatBufferStage int     `json:"heatBufferStage"` // the HUD's buff icon: 0 none, 1 to 3
	Wet             int     `json:"wet"`
	Stamina         float64 `json:"stamina"`
	StaminaMax      float64 `json:"staminaMax"` // DayZ's maximum (100 by default)
	StaminaCap      float64 `json:"staminaCap"` // the most they can have now: carried weight lowers it
	Bleeding        int     `json:"bleeding"`
	Agents          int     `json:"agents"`
	BrokenLegs      int     `json:"brokenLegs"`
	Unconscious     Flag    `json:"unconscious"`
	Restrained      Flag    `json:"restrained"`
	Hands           string  `json:"hands"`
	Vehicle         string  `json:"vehicle"`
	HandsName       string  `json:"handsName"` // as the game shows them ("Wood Axe")
	VehicleName     string  `json:"vehicleName"`
	// The vehicle they are in (Vehicle.ID) and their crew position in it
	// (-1: not in one); Driver when driving.
	VehicleID int  `json:"vehicleId"`
	Seat      *int `json:"seat,omitempty"`
	Driver    Flag `json:"driver"`
	Kills     int  `json:"kills"`
	Deaths    int  `json:"deaths"`
	// ReCON's toggles on them: no damage, AI ignores them, held in place.
	God      Flag `json:"god"`
	AIIgnore Flag `json:"aiIgnore"`
	Frozen   Flag `json:"frozen"`
	// Inv: Inventory was read (only for watched players). Kept apart from
	// the live state (see InventoryOf), so the players list stays small.
	Inv       Flag   `json:"inv"`
	Inventory []Item `json:"inventory,omitempty"`
}

// Item is one item a player carries, with its attachments and cargo
// (ReCON_Item).
type Item struct {
	ID          int     `json:"id"`
	Type        string  `json:"type"`
	Name        string  `json:"name"`
	Slot        string  `json:"slot"` // "" in cargo; "Hands" for the item in hand
	Row         int     `json:"row"`  // in cargo; -1 when attached
	Col         int     `json:"col"`
	Flip        Flag    `json:"flip"`           // in cargo: turned (width and height swapped)
	Ammo        string  `json:"ammo,omitempty"` // giving it: the rounds a magazine (or internal magazine) is filled with
	Quantity    float64 `json:"quantity"`
	QuantityMax float64 `json:"quantityMax"` // 0: it has no quantity
	Unit        string  `json:"unit"`        // "rounds", "ml" or ""
	Liquid      int     `json:"liquid"`      // a liquid container's liquid type (game LIQUID_*), 0 when none (mod 1.0.7 on)
	Health      float64 `json:"health"`
	HealthMax   float64 `json:"healthMax"`
	HealthLevel int     `json:"healthLevel"` // 0 pristine .. 4 ruined
	Wet         float64 `json:"wet"`
	Temperature float64 `json:"temperature"`
	Attachments []Item  `json:"attachments"`
	Cargo       []Item  `json:"cargo"`
}

// Inventory is what a player carried at the last sync that read it.
type Inventory struct {
	Items []Item    `json:"items"`
	At    time.Time `json:"at"`
}

// World is the weather now and where each part is heading (ReCON_World).
type World struct {
	Overcast        float64 `json:"overcast"` // 0-1
	Rain            float64 `json:"rain"`
	Fog             float64 `json:"fog"`
	Snow            float64 `json:"snow"`
	WindSpeed       float64 `json:"windSpeed"` // m/s
	WindDir         float64 `json:"windDir"`   // degrees
	OvercastTarget  float64 `json:"overcastTarget"`
	RainTarget      float64 `json:"rainTarget"`
	FogTarget       float64 `json:"fogTarget"`
	SnowTarget      float64 `json:"snowTarget"`
	WindSpeedTarget float64 `json:"windSpeedTarget"`
	WindDirTarget   float64 `json:"windDirTarget"`
	Mode            string  `json:"mode"` // world, forecast or static
	TimeFrozen      Flag    `json:"timeFrozen"`
	// Today's sunrise and sunset on the map, in hours (0: not sent).
	Sunrise float64 `json:"sunrise"`
	Sunset  float64 `json:"sunset"`
}

// Event is something that happened between syncs (ReCON_Event).
type Event struct {
	Type       string  `json:"type"`
	Victim     string  `json:"victim"`
	VictimName string  `json:"victimName"`
	Killer     string  `json:"killer"`
	KillerName string  `json:"killerName"`
	Weapon     string  `json:"weapon"`
	Cause      string  `json:"cause"`  // what killed them (see Kill.Cause)
	Agents     int     `json:"agents"` // the illnesses they had (eAgents bits)
	Distance   float64 `json:"distance"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Z          float64 `json:"z"`
	At         int     `json:"at"`
	// hit: the body part, the ammo, the health, blood and shock taken, and
	// the health left.
	Zone      string  `json:"zone"`
	Ammo      string  `json:"ammo"`
	Damage    float64 `json:"damage"`
	BloodLoss float64 `json:"bloodLoss"`
	Shock     float64 `json:"shock"`
	Health    float64 `json:"health"`
	// raid: the base object, its part, destroyed or dismantled, and who
	// was told (SteamID64s). Killer is who did it.
	Object     string   `json:"object"`
	ObjectName string   `json:"objectName"`
	Part       string   `json:"part"`
	How        string   `json:"how"`
	Told       []string `json:"told"`
	// A player victim's inventory as they died, kept by the mod in a file
	// (ReCON asks for it with deathSave): its id ("" none) and how many items.
	SaveID    string `json:"saveId"`
	SaveItems int    `json:"saveItems"`
}

// Result is how a command went (ReCON_Result).
type Result struct {
	ID    int    `json:"id"`
	OK    Flag   `json:"ok"`
	Error string `json:"error"`
	// A vehicle spawn's new vehicle, by persistent ID (b1:b2:b3:b4); "" otherwise.
	Entity string `json:"entity"`
	// cleanup: how many it found or removed; broadcast: how many got it.
	Count int `json:"count"`
	// cleanup search: what it found (the mod sends at most 1000).
	Found []Found `json:"found"`
	// itemHistory: the player's last items in each slot.
	History []HistorySlot `json:"history"`
	// deathSave: the inventory saved at a death.
	Save *DeathSave `json:"save"`
	// lastInventory: what they had when last seen, and when (unix; 0 none).
	Inventory []Item `json:"inventory"`
	At        int64  `json:"at"`
}

// DeathSave is an inventory the mod saved at a death (ReCON_DeathSave).
type DeathSave struct {
	ID       string `json:"id"`
	SteamID  string `json:"steamId"`
	At       int64  `json:"at"`
	Items    []Item `json:"items"`
	Restored []int  `json:"restored"` // the item ids given back so far
}

// HistorySlot is one of a player's slots and the last items put in it,
// newest first (ReCON_HistorySlot).
type HistorySlot struct {
	Slot  string        `json:"slot"`
	Items []HistoryItem `json:"items"`
}

// HistoryItem is an item put in a slot (ReCON_HistoryItem).
type HistoryItem struct {
	Type string `json:"type"`
	Name string `json:"name"`
	At   int64  `json:"at"` // unix seconds
}

// Found is one thing a cleanup search found (ReCON_Found).
type Found struct {
	ID   int     `json:"id"`
	Type string  `json:"type"`
	Name string  `json:"name"`
	Kind string  `json:"kind"` // item, body, zombie, animal, vehicle, base, tent, storage, trap
	X    float64 `json:"x"`
	Z    float64 `json:"z"`
}

// Command is an action for the mod to run (ReCON_Command). Every field is
// always sent: the mod's JSON reader fills its class from them.
type Command struct {
	ID      int     `json:"id"`
	Action  string  `json:"action"`
	SteamID string  `json:"steamId"`
	Target  string  `json:"target"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Z       float64 `json:"z"`
	Stat    string  `json:"stat"`
	Value   float64 `json:"value"`
	Text    string  `json:"text"`
	Ammo    string  `json:"ammo,omitempty"` // equip: the rounds to fill it with
	// spawn: the vehicle to delete once the new one exists (persistent
	// ID), for a chat car (vehicles.go).
	Replace string `json:"replace,omitempty"`
	// ...and its class: the mod deletes it only if both match, so an ID
	// the game ever gave to another vehicle can't take that one with it.
	ReplaceType string `json:"replaceType,omitempty"`
	// restore: the items to give back, as a list (in the inventory's shape),
	// not JSON in Text: the mod's JSON reader broke on nested JSON.
	Items []Item `json:"items,omitempty"`
	// restore: worn, pristine or "" (as saved); Clear empties their
	// inventory first.
	Condition string  `json:"condition,omitempty"`
	Clear     bool    `json:"clear,omitempty"`
	Title     string  `json:"title"`
	Seconds   float64 `json:"seconds"`
	// World actions (QueueWorld).
	Transition float64 `json:"transition"`
	Hold       float64 `json:"hold"`
	Min        float64 `json:"min"`
	Max        float64 `json:"max"`
	Year       int     `json:"year"`
	Month      int     `json:"month"`
	Day        int     `json:"day"`
	Hour       int     `json:"hour"`
	Minute     int     `json:"minute"`
	// Notice is shown to the player (titled "Admin") once a player action
	// succeeds; only admin actions from the Live Map set it (adminNotice).
	Notice string `json:"notice,omitempty"`
	// cleanup: X, Z and X2, Z2 are the box's corners (everything in it but
	// live players and what they carry).
	X2 float64 `json:"x2"`
	Z2 float64 `json:"z2"`
	// cleanup removal: the objects to remove (Found.ID).
	IDs []int `json:"ids,omitempty"`
}

// SyncReply is ReCON's answer (ReCON_Reply).
type SyncReply struct {
	OK       bool      `json:"ok"`
	Error    string    `json:"error"`
	Interval int       `json:"interval"`
	Commands []Command `json:"commands"`
	Watch    []string  `json:"watch"` // SteamID64s whose inventory to send
	// Vehicle ids whose parts and cargo to send.
	WatchVehicles []int `json:"watchVehicles,omitempty"`
	// Placed objects (ids) to send the contents of (placed.go).
	WatchPlaced []int `json:"watchPlaced,omitempty"`
	// WantPlaces asks for the map's place names (once a connection).
	WantPlaces bool `json:"wantPlaces,omitempty"`
	// WantTiers asks for the loot tier grid from areaflags.map (once a connection).
	WantTiers bool `json:"wantTiers,omitempty"`
	// RaidAlerts has the mod tell a base's players when it is raided.
	RaidAlerts bool `json:"raidAlerts"`
	// RaidCooldown is the seconds a flag waits between raid alerts (0: the mod's own setting).
	RaidCooldown int `json:"raidCooldown"`
	// GasStockOff has the mod remove DayZ's static gas zones (gaszones.go).
	GasStockOff bool `json:"gasStockOff"`
	// CatalogNext is 1 + the first catalog entry wanted next (0: none).
	CatalogNext int `json:"catalogNext"`
	// Mission files to send, and the event spots to check (SpotsSet:
	// SpotChecks is the new list).
	WantMission []string    `json:"wantMission,omitempty"`
	SpotsSet    bool        `json:"spotsSet,omitempty"`
	SpotChecks  []SpotCheck `json:"spotChecks,omitempty"`
}

// Player is a player's live state as the pages get it.
type Player struct {
	GUID string `json:"guid"`
	PlayerState
	Illnesses []string `json:"illnesses"`
	// Role is 1 for a Mod and 2 for an Admin (the Players page), else 0;
	// filled in by the players API (staffRoles).
	Role int `json:"role,omitempty"`
}

// Position is a spot in the world (y is the height).
type Position struct {
	X  float64   `json:"x"`
	Y  float64   `json:"y"`
	Z  float64   `json:"z"`
	At time.Time `json:"at"` // when they were teleported away from it
}

// CommandStatus is a queued command and what became of it.
type CommandStatus struct {
	Command
	GUID string `json:"guid"`
	// Teleports: where the player was when it was queued (it becomes their
	// previous spot once the mod has run it), and whether it was "back".
	From    *Position `json:"from,omitempty"`
	Back    bool      `json:"back,omitempty"`
	ChatCar bool      `json:"chatCar,omitempty"` // a vehicle chat command's spawn (vehicles.go)
	By      string    `json:"by,omitempty"`      // "PvE": PvE mode queued it, not an admin (gamemode.go)
	// !remove: the player whose chat car this removeEntity is (vehicles.go).
	RemoveFor string    `json:"removeFor,omitempty"`
	Status    string    `json:"status"`          // queued, sent, done, failed, expired
	Count     int       `json:"count,omitempty"` // the result's count (cleanup, broadcast)
	Error     string    `json:"error,omitempty"`
	Queued    time.Time `json:"queued"`
	Finished  time.Time `json:"finished,omitempty"`
}

// Status is the mod's connection, as the pages show it.
type Status struct {
	Connected bool      `json:"connected"`
	LastSync  time.Time `json:"lastSync,omitempty"`
	Mod       string    `json:"mod,omitempty"`
	World     string    `json:"world,omitempty"`
	Date      [5]int    `json:"date"` // in-game year, month, day, hour, minute
	Weather   World     `json:"weather"`
}

// Flag is a true/false the mod sends. DayZ's JSON writer may write it as
// true/false or as 1/0; both read. It is written back as true/false.
type Flag bool
