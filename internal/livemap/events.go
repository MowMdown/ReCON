package livemap

import (
	"encoding/xml"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Event spots: every place the mission lets an event spawn (helicopter
// crashes, convoys, police, gas zones...), and which of them are up now.
//
// The mod sends the mission's cfgeventspawns.xml, db/events.xml
// and cfgeventgroups.xml when asked (one a sync). ReCON works out the spots
// from them and sends the mod the ones to check (spotChecks); the mod
// checks a slice of them each sync and says which have the event's objects
// near them. Gas zones come from the world events instead: a dynamic spot
// is up when a gas world event is near it, and a static zone (one on no
// spot) always shows.

// MissionFile is a mission file the mod sent (ReCON_MissionFile).
type MissionFile struct {
	Name  string `json:"name"`
	Found Flag   `json:"found"`
	Text  string `json:"text"`
}

// SpotCheck is a spot for the mod to check (ReCON_SpotCheck): up when an
// object of one of Types is within Radius of X, Z.
type SpotCheck struct {
	ID     int      `json:"id"`
	X      float64  `json:"x"`
	Z      float64  `json:"z"`
	Radius float64  `json:"radius"`
	Types  []string `json:"types"`
}

// SpotState is one checked spot (ReCON_SpotState).
type SpotState struct {
	ID int  `json:"id"`
	On Flag `json:"on"`
}

// EventSpot is one place an event can be, as the Live Map gets it.
type EventSpot struct {
	ID       int     `json:"id"`
	Event    string  `json:"event"`    // the mission's name: StaticHeliCrash
	Name     string  `json:"name"`     // Heli crash
	Category string  `json:"category"` // heli, convoy, police, medical, gas, wrecks, boats, containers, camps, seasonal, other
	X        float64 `json:"x"`
	Z        float64 `json:"z"`
	On       bool    `json:"on"`
	Checked  bool    `json:"checked"`          // the mod has looked at it (it may still be off)
	Radius   float64 `json:"radius,omitempty"` // a gas zone's, while up
	Static   bool    `json:"static,omitempty"` // a gas zone that is always there (ContaminatedArea_Static)
	Hot      bool    `json:"hot,omitempty"`    // a hot (not toxic) zone: Sakhal's geysers
	Tag      string  `json:"tag,omitempty"`    // a gas zone placed from the Live Map: its tag (gaszones.go)
}

// missionFiles are the files asked for, in order (cfglimitsdefinition.xml
// names the loot tiers: tiers.go).
var missionFiles = []string{"db/events.xml", "cfgeventspawns.xml", "cfgeventgroups.xml", "cfglimitsdefinition.xml"}

const (
	spotRadius      = 30.0  // how near a single-object event's objects must be
	groupSpotRadius = 45.0  // and a group event's (a convoy is long)
	gasNear         = 150.0 // a gas world event this near a dynamic spot puts it up
	crashNear       = 60.0  // a crash world event this near a heli spot puts it up
	askAgain        = 10 * time.Second
)

var spots struct {
	sync.Mutex
	world  string            // the world the files are for
	files  map[string]string // name -> text ("" when the mission has none)
	asked  map[string]time.Time
	list   []EventSpot // built once all files are in
	checks []SpotCheck
	built  bool
	on     map[int]bool
	seen   map[int]bool
}

// resetSpots forgets everything (a new connection: the mission may differ).
func resetSpots() {
	spots.Lock()
	defer spots.Unlock()
	spots.world, spots.files, spots.asked, spots.list, spots.checks, spots.built = "", nil, nil, nil, nil, false
	spots.on, spots.seen = nil, nil
}

// takeSpots takes in a sync's mission files and spot states and says what
// to ask the mod next: the files still missing (one at a time) and the
// spots to check, when the mod holds another number of them.
func takeSpots(req SyncRequest, now time.Time) (want []string, set bool, checks []SpotCheck) {
	if req.SpotsHeld == nil {
		return nil, false, nil
	}
	world := strings.ToLower(req.World)
	spots.Lock()
	defer spots.Unlock()
	if world != spots.world {
		spots.world, spots.files, spots.asked, spots.list, spots.checks, spots.built = world, map[string]string{}, map[string]time.Time{}, nil, nil, false
		spots.on, spots.seen = map[int]bool{}, map[int]bool{}
	}
	for _, f := range req.MissionFiles {
		if _, asked := spots.asked[f.Name]; !asked {
			continue
		}
		text := ""
		if f.Found {
			text = f.Text
		}
		spots.files[f.Name] = text
	}
	if !spots.built {
		for _, name := range missionFiles {
			if _, ok := spots.files[name]; ok {
				continue
			}
			if at, ok := spots.asked[name]; !ok || now.Sub(at) > askAgain {
				spots.asked[name] = now
				want = []string{name}
			}
			return want, false, nil
		}
		spots.list, spots.checks = buildSpots(spots.files["db/events.xml"], spots.files["cfgeventspawns.xml"], spots.files["cfgeventgroups.xml"])
		spots.built = true
	}
	for _, st := range req.Spots {
		spots.on[st.ID] = bool(st.On)
		spots.seen[st.ID] = true
	}
	if *req.SpotsHeld != len(spots.checks) {
		return nil, true, spots.checks
	}
	return nil, false, nil
}

// EventSpots is every spot with whether it is up, the gas zones on no spot,
// and crashes on no spot (sent false: the files haven't come in yet).
func EventSpots(now time.Time) (list []EventSpot, sent bool) {
	events, evSent := WorldEvents(now)
	spots.Lock()
	built := spots.built
	if built {
		list = make([]EventSpot, len(spots.list))
		copy(list, spots.list)
		for i := range list {
			list[i].On = spots.on[list[i].ID]
			list[i].Checked = spots.seen[list[i].ID]
		}
	}
	world := spots.world
	spots.Unlock()
	if !built || !isConnected(now) {
		return []EventSpot{}, false
	}
	if !evSent {
		events = nil
	}
	used := make([]bool, len(events))
	for i := range list {
		s := &list[i]
		switch s.Category {
		case "gas":
			s.Checked = evSent
			for j, e := range events {
				if e.Kind == "crash" || used[j] {
					continue
				}
				if math.Hypot(e.X-s.X, e.Z-s.Z) <= gasNear {
					s.On, s.Radius, used[j] = true, e.Radius, true
					break
				}
			}
		case "heli":
			for j, e := range events {
				if e.Kind == "crash" && !used[j] && math.Hypot(e.X-s.X, e.Z-s.Z) <= crashNear {
					s.On, s.Checked, used[j] = true, true, true
					break
				}
			}
		}
	}
	// A gas spot's zone's size is kept while it is up; once it is down the
	// spot shows that last size (none: never seen up, no circle).
	for i := range list {
		s := &list[i]
		if s.Category != "gas" {
			continue
		}
		if s.On {
			keepGasRadius(world, s.X, s.Z, s.Radius)
		} else if r, ok := lastGasRadius(world, s.X, s.Z); ok {
			s.Radius = r
		}
	}
	next := 100000
	for j, e := range events {
		if used[j] {
			continue
		}
		next++
		switch e.Kind {
		case "crash":
			list = append(list, EventSpot{ID: next, Event: e.Type, Name: "Heli crash", Category: "heli", X: e.X, Z: e.Z, On: true, Checked: true})
		default:
			hot := e.Kind == "area"
			name := "Gas zone"
			if hot {
				name = "Hot zone"
			}
			static := strings.Contains(strings.ToLower(e.Type), "static")
			list = append(list, EventSpot{ID: next, Event: e.Type, Name: name, Category: "gas", X: e.X, Z: e.Z, On: true, Checked: true, Radius: e.Radius, Static: static, Hot: hot, Tag: e.Tag})
		}
	}
	return list, true
}

// handleModEventSpots serves GET /api/mod/eventspots.
func handleModEventSpots(w http.ResponseWriter, r *http.Request) {
	list, sent := EventSpots(time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "spots": list, "sent": sent})
}

// ---- the mission's files --------------------------------------------------

type xmlEvents struct {
	Events []struct {
		Name     string `xml:"name,attr"`
		Active   string `xml:"active"`
		Children struct {
			Child []struct {
				Type string `xml:"type,attr"`
			} `xml:"child"`
		} `xml:"children"`
	} `xml:"event"`
}

type xmlSpawns struct {
	Events []struct {
		Name string `xml:"name,attr"`
		Pos  []struct {
			X     string `xml:"x,attr"`
			Z     string `xml:"z,attr"`
			Group string `xml:"group,attr"`
		} `xml:"pos"`
	} `xml:"event"`
}

type xmlGroups struct {
	Groups []struct {
		Name  string `xml:"name,attr"`
		Child []struct {
			Type string `xml:"type,attr"`
		} `xml:"child"`
	} `xml:"group"`
}

// parseXML reads a mission file leniently (they are hand edited); what
// doesn't parse is left out.
func parseXML(text string, v any) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	return d.Decode(v)
}

// parseMissionXML parses a mission file the mod sent, logging (once) when it
// doesn't parse; whatever was read before the error is kept.
func parseMissionXML(name, text string, v any) {
	if err := parseXML(text, v); err != nil {
		logBadFile("mission file "+name, err)
	} else {
		fileOK("mission file " + name)
	}
}

// spotCategory sorts an event by its name; "" leaves it out.
func spotCategory(name string) string {
	if !strings.HasPrefix(name, "Static") || strings.HasPrefix(name, "StaticPlant") {
		return ""
	}
	n := strings.ToLower(name)
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(n, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("contaminated"):
		return "gas"
	case has("santa", "christmas", "xmas", "bonfire"):
		return "seasonal"
	case has("helicrash"):
		return "heli"
	case has("convoy"):
		return "convoy"
	case has("police"):
		return "police"
	case has("ambulance", "medic", "meddrop"):
		return "medical"
	case has("boat", "submarine"):
		return "boats"
	case has("train", "airplane", "plane", "watertruck", "pinkies", "wreck"):
		return "wrecks"
	case has("container"):
		return "containers"
	case has("camp", "scientist", "skeleton"):
		return "camps"
	}
	return "other"
}

// spotNames are the names of the events the vanilla maps, Deer Isle and
// Namalsk have; any other is its name split into words ("StaticWaterTruck": Water
// Truck).
var spotNames = map[string]string{
	"StaticHeliCrash": "Heli crash", "StaticHeliCrashBig": "Heli crash (big)", "StaticSantaCrash": "Santa's sleigh",
	"StaticMilitaryConvoy": "Convoy", "StaticConvoys": "Convoy",
	"StaticPoliceCar": "Police car", "StaticPoliceSituation": "Police checkpoint", "StaticPoliceCheckpoints": "Police checkpoint",
	"StaticAmbulance": "Ambulance", "StaticVanAmbulance": "Ambulance",
	"StaticContaminatedArea": "Gas zone",
	"StaticTrain":            "Train wreck", "StaticWreckedTrains": "Train wreck",
	"StaticAirplaneCrate": "Airplane crates", "StaticBoatSubmarine": "Submarine",
	"StaticBoatFishing": "Fishing boat", "StaticBoatMilitary": "Patrol boat",
	"StaticContainerLocked": "Locked container", "StaticWaterTruck": "Water truck",
	"StaticSurvivorCamps": "Survivor camp", "StaticScientist": "Frozen scientist",
	"StaticVanPinkies": "Pinkies van", "StaticSkeletonEventspawn": "Skeletons",
	"StaticBonfire": "Bonfire", "StaticChristmasTree": "Christmas tree",
	"StaticMedDrop": "Med drop", "StaticLifeboat": "Lifeboat",
}

func spotName(event string) string {
	if n, ok := spotNames[event]; ok {
		return n
	}
	rest := strings.TrimPrefix(event, "Static")
	var b strings.Builder
	for i, r := range rest {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// buildSpots works out the spots from the three files: every Static event
// the server has on (events.xml active, or every one when there's no
// events.xml), at each of its positions, with the classes that make it.
func buildSpots(eventsXML, spawnsXML, groupsXML string) ([]EventSpot, []SpotCheck) {
	var ev xmlEvents
	var sp xmlSpawns
	var gr xmlGroups
	parseMissionXML("db/events.xml", eventsXML, &ev)
	parseMissionXML("cfgeventspawns.xml", spawnsXML, &sp)
	parseMissionXML("cfgeventgroups.xml", groupsXML, &gr)
	children := map[string][]string{}
	active := map[string]bool{}
	for _, e := range ev.Events {
		active[e.Name] = strings.TrimSpace(e.Active) == "1"
		for _, c := range e.Children.Child {
			if c.Type != "" {
				children[e.Name] = append(children[e.Name], c.Type)
			}
		}
	}
	groups := map[string][]string{}
	for _, g := range gr.Groups {
		for _, c := range g.Child {
			if c.Type != "" {
				groups[g.Name] = append(groups[g.Name], c.Type)
			}
		}
	}
	var list []EventSpot
	var checks []SpotCheck
	id := 0
	for _, e := range sp.Events {
		cat := spotCategory(e.Name)
		if cat == "" || (len(ev.Events) > 0 && !active[e.Name]) {
			continue
		}
		for _, p := range e.Pos {
			x, errX := strconv.ParseFloat(strings.TrimSpace(p.X), 64)
			z, errZ := strconv.ParseFloat(strings.TrimSpace(p.Z), 64)
			if errX != nil || errZ != nil {
				continue
			}
			id++
			list = append(list, EventSpot{ID: id, Event: e.Name, Name: spotName(e.Name), Category: cat, X: x, Z: z})
			if cat == "gas" {
				continue // from the world events
			}
			types, radius := children[e.Name], spotRadius
			if p.Group != "" {
				types, radius = groups[p.Group], groupSpotRadius
			}
			types = uniqueTypes(types)
			if len(types) == 0 {
				continue
			}
			checks = append(checks, SpotCheck{ID: id, X: x, Z: z, Radius: radius, Types: types})
		}
	}
	return list, checks
}

func uniqueTypes(ts []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range ts {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// This part remembers, in memory, how big each dynamic gas zone was the
// last time it was up, by map and spot (a new mod connection doesn't forget
// it; a ReCON restart does). The mod only sends a zone's radius while it is
// up; while it is down the Live Map draws that last size grayed out, and no
// circle at all for a spot not seen up yet.

var gasRadii = struct {
	sync.Mutex
	m map[string]float64 // gasKey -> radius (m)
}{m: map[string]float64{}}

// gasKey names a spot: its map and where it is, to the meter.
func gasKey(world string, x, z float64) string {
	return fmt.Sprintf("%s|%d|%d", world, int(math.Round(x)), int(math.Round(z)))
}

// lastGasRadius is the radius a spot's zone had when last up (ok false:
// not seen up yet).
func lastGasRadius(world string, x, z float64) (float64, bool) {
	gasRadii.Lock()
	defer gasRadii.Unlock()
	r, ok := gasRadii.m[gasKey(world, x, z)]
	return r, ok
}

// keepGasRadius remembers a spot's zone's radius while it is up.
func keepGasRadius(world string, x, z, r float64) {
	if r <= 0 {
		return
	}
	gasRadii.Lock()
	gasRadii.m[gasKey(world, x, z)] = r
	gasRadii.Unlock()
}
