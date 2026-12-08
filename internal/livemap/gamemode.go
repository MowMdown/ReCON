package livemap

// gamemode.go is every game mode, in one place: the PvE modes (PvE Only and
// Hybrid, with its PvP zones) and the arena games (deathmatch, king of the
// hill and capture the flag), with the settings they share.
//
// PvE: a player who hurts or kills another player is warned,
// cut and punished, and the one they killed can be put back where they died
// (their gear is left to an admin). That is strict mode; mixed mode is the
// same outside the PvP zones drawn on the Live Map: PvP is allowed when attacker and victim are
// both in a zone (made larger by its buffer). It runs on the mod's events, with the mod's
// own player actions; nothing here is in the mod.
//
// Deathmatch: timed matches, one arena at a time. Each of
// deathmatch's zone groups is an arena (its zones one play area) with its
// own spawn points; they take turns in list order or at random. A player who
// joins gets a random loadout from loadouts.json and, after the join
// delay, is put at a spawn point; a respawn gets their loadout again. One
// who leaves the arena has 10 seconds to walk back before they are put back
// on its edge. When the time is up the most kills wins, and after a break
// everyone moves to the next arena with a new random loadout.
//
// King of the hill and capture the flag run the same way, with their own
// win: the longest time inside the arena's zones (the hill, free to leave),
// or the first player to put a flag on one of the flag poles ReCON spawns
// at the arena's flag points.

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Punishments: On Kill (PvESettings.Always) is one choice: nothing, punish
// (one of the checked punishments, picked at random), or freeze, kick or ban.
var pvePunishments = map[string]bool{"kill": true, "legs": true, "knockout": true, "ruin": true, "drain": true}

// pveAlways are the On Kill actions besides punish ("": nothing), strongest last.
var pveAlways = []string{"freeze", "kick", "ban"}

const (
	pveWarnEvery     = 5 * time.Second  // hit warnings: one per attacker per round (fixed)
	pveCutEvery      = time.Second      // PvP bleed: one cut per second of hits
	pveCountdown     = 5 * time.Second  // "Returning you in 5..."
	pveNoticeEvery   = 10 * time.Second // zone notices with no buffer: one per player per 10 s
	pveCompKeep      = 30 * time.Minute // a death's teleport waits this long for a respawn
	pveRuinWait      = 30 * time.Second // ruin waits this long for the killer's inventory
	pveFightBackFor  = 5 * time.Minute  // relaxed: how long after a hit its victim may hit back
	pveDefaultReason = "PvP is against server rules"
	pveMaxReason     = 200
	pveMaxBanMinutes = 525600 // a year
	// Popup titles.
	pveWarnTitle     = "Warning"
	pvePunishTitle   = "Punished"
	pveTeleportTitle = "Teleport"
	pveMaxZones      = 50
	pveMaxZoneName   = 40
	pveMinRadius     = 10
	pveMaxRadius     = 20000
)

// PvE modes.
const (
	pveOff    = "off"
	pveStrict = "strict"     // PvE everywhere
	pveMixed  = "mixed"      // PvE outside the PvP zones
	pveDM     = "deathmatch" // timed matches in arenas (runGM): the most kills wins
	pveKOTH   = "koth"       // king of the hill (runGM): the longest in the arena's zones wins
	pveCTF    = "ctf"        // capture the flag (runGM): the first to put a flag on a pole wins

	pvpStrict  = "strict"  // mixed: both players in a PvP zone
	pvpRelaxed = "relaxed" // mixed: the victim in a PvP zone
)

// gameMode says whether m is one of the arena modes runGM runs: deathmatch,
// king of the hill or capture the flag. They share the arenas, loadouts,
// spawn points and match times.
func gameMode(m string) bool { return m == pveDM || m == pveKOTH || m == pveCTF }

// PvPZone is a circle where PvP is allowed in mixed mode (x and z in
// meters, as the map's).
type PvPZone struct {
	ID     int     `json:"id"`
	Name   string  `json:"name"`
	X      float64 `json:"x"`
	Z      float64 `json:"z"`
	Radius float64 `json:"radius"`
	Buffer int     `json:"buffer"`          // % added to its radius for the PvP check (0-100)
	Group  int     `json:"group,omitempty"` // its PvPGroup's ID (0: none)
}

// PvPGroup is a named set of zones (the Live Map colors it, and its zones,
// from its ID). In Hybrid it only keeps the list tidy; in deathmatch each
// group is an arena, its zones one play area, with its spawn points.
type PvPGroup struct {
	ID     int       `json:"id"`
	Name   string    `json:"name"`
	Spawns []DMSpawn `json:"spawns,omitempty"` // deathmatch: where players are put in
	Flags  []DMSpawn `json:"flags,omitempty"`  // capture the flag: where its flag poles go
	Locked bool      `json:"locked,omitempty"` // Live Map: its zones, points and name can't be changed there
	Off    bool      `json:"off,omitempty"`    // out of the rotation: not picked next (a match on in it finishes)
}

// DMSpawn is a deathmatch spawn point (x and z in meters; the mod puts the
// player on the ground).
type DMSpawn struct {
	X float64 `json:"x"`
	Z float64 `json:"z"`
}

// PvESettings is PvE mode as set on the Live Map (kept in live_map_state).
type PvESettings struct {
	Mode        string     `json:"mode"`        // off, strict, mixed or deathmatch
	PvPRule     string     `json:"pvpRule"`     // mixed: "strict" (both in a zone; "" too) or "relaxed" (only the victim in a zone)
	Zones       []PvPZone  `json:"zones"`       // mixed: where PvP is allowed
	Groups      []PvPGroup `json:"groups"`      // the zones' groups
	ZoneNotices bool       `json:"zoneNotices"` // mixed: tell a player when they enter or leave a zone
	Punish      []string   `json:"punish"`      // the punishments to pick from
	Always      string     `json:"always"`      // On Kill: "" (nothing), punish, freeze, kick or ban
	Teleport    bool       `json:"teleport"`    // put the victim back where they died
	Bleed       bool       `json:"bleed"`       // every PvP hit cuts the attacker
	HitWarnings bool       `json:"hitWarnings"` // warn an attacker when they hit a player
	Reason      string     `json:"reason"`      // the kick and ban reason
	BanMinutes  int        `json:"banMinutes"`  // 0: permanent
	// The arena games (runGM): each has its own zones and groups (each
	// group an arena, played in list order or at random), so switching
	// between them keeps every game's arenas (gmSet). They share the times
	// (0: the default).
	DMZones     []PvPZone  `json:"dmZones"`
	DMGroups    []PvPGroup `json:"dmGroups"`
	KOTHZones   []PvPZone  `json:"kothZones"`
	KOTHGroups  []PvPGroup `json:"kothGroups"`
	CTFZones    []PvPZone  `json:"ctfZones"`
	CTFGroups   []PvPGroup `json:"ctfGroups"`
	DMRandom    bool       `json:"dmRandom"`
	DMMatchMins int        `json:"dmMatchMins"` // a match's length (minutes)
	DMBreakSecs int        `json:"dmBreakSecs"` // the break between matches
	DMJoinSecs  int        `json:"dmJoinSecs"`  // from the loadout to the teleport in
}

// pveComp is a victim to put back where they died once they respawn.
type pveComp struct {
	died    time.Time
	gone    bool // seen dead or offline since: alive again is a respawn
	x, y, z float64
	fireAt  time.Time // after the countdown
}

var pve struct {
	sync.Mutex
	s        PvESettings
	warned   map[string]time.Time    // attacker GUID: last hit warning
	cut      map[string]time.Time    // attacker GUID: last bleed cut
	comp     map[string]*pveComp     // victim GUID
	ruin     map[string]time.Time    // killer GUID: asked for their inventory then
	inZone   map[string]int          // player GUID: the area (zoneGroups) they were last told they are in
	noticeAt map[string]time.Time    // player GUID: their last zone notice
	hitBy    map[[2]string]time.Time // relaxed: {attacker, victim} GUIDs: the attacker's last hit on the victim
	kick     func(guid, reason string) error
	ban      func(guid, name string, minutes int, reason string) error
}

// PvE is the current PvE settings.
func PvE() PvESettings {
	pve.Lock()
	defer pve.Unlock()
	return pveCopy(pve.s)
}

func pveCopy(s PvESettings) PvESettings {
	s.Punish = append([]string{}, s.Punish...)
	s.Zones = append([]PvPZone{}, s.Zones...)
	s.Groups = copyGroups(s.Groups)
	s.DMZones = append([]PvPZone{}, s.DMZones...)
	s.DMGroups = copyGroups(s.DMGroups)
	s.KOTHZones = append([]PvPZone{}, s.KOTHZones...)
	s.KOTHGroups = copyGroups(s.KOTHGroups)
	s.CTFZones = append([]PvPZone{}, s.CTFZones...)
	s.CTFGroups = copyGroups(s.CTFGroups)
	if s.DMMatchMins == 0 {
		s.DMMatchMins = gmDefaultMatchMins
	}
	if s.DMBreakSecs == 0 {
		s.DMBreakSecs = gmDefaultBreakSecs
	}
	if s.DMJoinSecs == 0 {
		s.DMJoinSecs = gmDefaultJoinSecs
	}
	if s.Mode == "" {
		s.Mode = pveOff
	}
	if s.Reason == "" {
		s.Reason = pveDefaultReason
	}
	return s
}

func copyGroups(gs []PvPGroup) []PvPGroup {
	out := append([]PvPGroup{}, gs...)
	for i := range out {
		out[i].Spawns = append([]DMSpawn(nil), out[i].Spawns...)
		out[i].Flags = append([]DMSpawn(nil), out[i].Flags...)
	}
	return out
}

// checkPvE cleans s and says what is wrong with it.
func checkPvE(s *PvESettings) error {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range s.Punish {
		if p == "warn" {
			continue // gone: the attacker's hit warnings do it
		}
		if i := slices.Index(pveAlways, p); i >= 0 {
			// Once checkboxes in the list: now Always, the strongest one checked.
			if s.Always != "punish" && slices.Index(pveAlways, s.Always) < i {
				s.Always = p
			}
			continue
		}
		if !pvePunishments[p] {
			return errors.New("unknown punishment " + p)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	s.Punish = out
	if s.Always != "" && s.Always != "punish" && !slices.Contains(pveAlways, s.Always) {
		return errors.New("On Kill is nothing, punish, freeze, kick or ban")
	}
	s.Reason = strings.TrimSpace(s.Reason)
	if len(s.Reason) > pveMaxReason {
		return errors.New("the reason is longer than 200 characters")
	}
	if s.BanMinutes < 0 || s.BanMinutes > pveMaxBanMinutes {
		return errors.New("the ban is 0 (permanent) to 525600 minutes")
	}
	switch s.Mode {
	case "":
		s.Mode = pveOff
	case pveOff, pveStrict, pveMixed, pveDM, pveKOTH, pveCTF:
	default:
		return errors.New("the mode is off, strict, mixed, deathmatch, koth or ctf")
	}
	switch s.PvPRule {
	case "", pvpStrict, pvpRelaxed:
	default:
		return errors.New("the PvP rule is strict or relaxed")
	}
	if err := checkZones(s.Zones, s.Groups, false); err != nil {
		return err
	}
	for _, set := range []struct {
		zones  []PvPZone
		groups []PvPGroup
	}{{s.DMZones, s.DMGroups}, {s.KOTHZones, s.KOTHGroups}, {s.CTFZones, s.CTFGroups}} {
		if err := checkZones(set.zones, set.groups, true); err != nil {
			return err
		}
	}
	// Flag points are capture the flag's alone.
	for _, gs := range [][]PvPGroup{s.DMGroups, s.KOTHGroups} {
		for i := range gs {
			gs[i].Flags = nil
		}
	}
	if s.DMMatchMins < 0 || s.DMMatchMins > gmMaxMatchMins {
		return errors.New("a match is 1 to 180 minutes")
	}
	if s.DMBreakSecs < 0 || s.DMBreakSecs > gmMaxBreakSecs {
		return errors.New("the break is 1 to 600 seconds")
	}
	if s.DMJoinSecs < 0 || s.DMJoinSecs > gmMaxJoinSecs {
		return errors.New("the join delay is 1 to 60 seconds")
	}
	return nil
}

// checkZones cleans one set of zones and their groups (gm: deathmatch's,
// which keep their spawn points; Hybrid groups have none).
func checkZones(zones []PvPZone, groupList []PvPGroup, gm bool) error {
	if len(zones) > pveMaxZones {
		return errors.New("50 PvP zones at most")
	}
	if len(groupList) > pveMaxZones {
		return errors.New("50 zone groups at most")
	}
	nextGroup, groups := 1, map[int]bool{}
	for _, g := range groupList {
		nextGroup = max(nextGroup, g.ID+1)
	}
	for i := range groupList {
		g := &groupList[i]
		g.Name = strings.TrimSpace(g.Name)
		if g.ID <= 0 || groups[g.ID] {
			g.ID, nextGroup = nextGroup, nextGroup+1
		}
		groups[g.ID] = true
		if g.Name == "" {
			g.Name = "Group " + strconv.Itoa(g.ID)
		}
		if len(g.Name) > pveMaxZoneName {
			return errors.New("a group name is 40 characters at most")
		}
		if !gm {
			g.Spawns, g.Flags = nil, nil
		}
		if len(g.Spawns) > gmMaxSpawns {
			return errors.New(g.Name + ": 50 spawn points at most")
		}
		for _, p := range g.Spawns {
			if p.X <= 0 || p.Z <= 0 {
				return errors.New(g.Name + ": a spawn point isn't on the map")
			}
		}
		if len(g.Flags) > gmMaxSpawns {
			return errors.New(g.Name + ": 50 flag points at most")
		}
		for _, p := range g.Flags {
			if p.X <= 0 || p.Z <= 0 {
				return errors.New(g.Name + ": a flag point isn't on the map")
			}
		}
	}
	next := 1
	for _, z := range zones {
		next = max(next, z.ID+1)
	}
	for i := range zones {
		z := &zones[i]
		z.Name = strings.TrimSpace(z.Name)
		if !groups[z.Group] {
			z.Group = 0 // its group was removed
		}
		if z.ID <= 0 {
			z.ID, next = next, next+1
		}
		if z.Name == "" {
			z.Name = "Zone " + strconv.Itoa(z.ID)
		}
		if len(z.Name) > pveMaxZoneName {
			return errors.New("a zone name is 40 characters at most")
		}
		if z.X <= 0 || z.Z <= 0 {
			return errors.New(z.Name + " isn't on the map")
		}
		if z.Radius < pveMinRadius || z.Radius > pveMaxRadius {
			return errors.New(z.Name + "'s radius is 10 to 20000 m")
		}
		if z.Buffer < 0 || z.Buffer > 100 {
			return errors.New(z.Name + "'s buffer is 0 to 100%")
		}
	}
	return nil
}

// loadPvE reads the settings back (the table exists: openMapState).
func loadPvE() {
	if db == nil {
		return
	}
	var v string
	if err := db.QueryRow(`SELECT value FROM live_map_state WHERE key = 'pve'`).Scan(&v); err != nil {
		return
	}
	var s struct {
		PvESettings
		On bool `json:"on"` // before the modes: on was strict
	}
	err := json.Unmarshal([]byte(v), &s)
	if err == nil && s.Mode == "" && s.On {
		s.Mode = pveStrict
	}
	if err != nil || checkPvE(&s.PvESettings) != nil {
		log.Printf("live map: the saved PvE settings are unreadable; PvE mode is off")
		return
	}
	pve.Lock()
	pve.s = s.PvESettings
	pve.Unlock()
}

// setPvE keeps s (checked) and uses it from now on.
func setPvE(s PvESettings) error {
	if db != nil {
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if _, err := db.Exec(`INSERT INTO live_map_state (key, value) VALUES ('pve', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(b)); err != nil {
			return err
		}
	}
	pve.Lock()
	pve.s = s
	pve.Unlock()
	return nil
}

// handlePvE serves GET /api/mod/pve.
func handlePvE(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, PvE())
}

// handlePvESet serves POST /api/mod/pve: all the settings, replaced.
func handlePvESet(w http.ResponseWriter, r *http.Request) {
	var s PvESettings
	if err := decodeBody(w, r, &s, 1<<17); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if err := checkPvE(&s); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := setPvE(s); err != nil {
		log.Printf("live map: keeping the PvE settings: %v", err)
		fail(w, http.StatusInternalServerError, "couldn't save the settings")
		return
	}
	writeJSON(w, http.StatusOK, PvE())
}

// pveQueue queues c for guid, marked as PvE mode's doing.
func pveQueue(guid string, c Command, now time.Time) {
	cs, err := Queue(guid, c, now)
	if err != nil {
		log.Printf("pve: %s for %s: %v", c.Action, guid, err)
		return
	}
	state.Lock()
	for _, x := range state.commands {
		if x.ID == cs.ID {
			x.By = "PvE"
			break
		}
	}
	state.Unlock()
}

// pveTell shows guid a popup.
func pveTell(guid, title, text string, secs float64, now time.Time) {
	pveQueue(guid, Command{Action: "message", Title: title, Text: text, Seconds: secs}, now)
}

// runPvE acts on a sync's events and players (state isn't locked).
func runPvE(players map[string]Player, events []Event, now time.Time) {
	pve.Lock()
	s := pveCopy(pve.s)
	if pve.warned == nil {
		pve.warned, pve.cut, pve.comp, pve.ruin = map[string]time.Time{}, map[string]time.Time{}, map[string]*pveComp{}, map[string]time.Time{}
		pve.inZone, pve.noticeAt = map[string]int{}, map[string]time.Time{}
	}
	if pve.hitBy == nil {
		pve.hitBy = map[[2]string]time.Time{}
	}
	for k, at := range pve.hitBy {
		if now.Sub(at) > pveFightBackFor {
			delete(pve.hitBy, k)
		}
	}
	pve.Unlock()
	if s.Mode != pveStrict && s.Mode != pveMixed {
		pve.Lock()
		clear(pve.comp)
		clear(pve.ruin)
		clear(pve.inZone)
		clear(pve.noticeAt)
		pve.Unlock()
		return
	}
	if s.Mode == pveMixed && s.ZoneNotices {
		pveZoneNotices(s, players, now)
	} else {
		pve.Lock()
		clear(pve.inZone)
		clear(pve.noticeAt)
		pve.Unlock()
	}
	// Who killed whom this sync: those hits don't warn.
	killed := map[[2]string]bool{}
	for _, e := range events {
		if e.Type == "kill" {
			killed[[2]string{e.Killer, e.Victim}] = true
		}
	}
	for _, e := range events {
		if !pvp(e) {
			continue
		}
		attacker, victim := guidOf(e.Killer), guidOf(e.Victim)
		if attacker == "" || victim == "" {
			continue
		}
		if s.Mode == pveMixed && s.PvPRule == pvpRelaxed {
			back := pveFightsBack(s, attacker, victim, players[attacker], now)
			pve.Lock()
			pve.hitBy[[2]string{attacker, victim}] = now
			pve.Unlock()
			if back {
				continue
			}
		}
		if s.Mode == pveMixed && pvpAllowed(s, players[attacker], e) {
			continue
		}
		switch e.Type {
		case "hit":
			pveHit(s, attacker, e.Health <= 0 || killed[[2]string{e.Killer, e.Victim}], now)
		case "kill":
			pveKill(s, attacker, victim, e, players, now)
		}
	}
	pveRuin(now)
	pveRespawns(players, now)
}

// pvp says whether e is one player hurting or killing another.
func pvp(e Event) bool {
	if e.Type != "hit" && e.Type != "kill" {
		return false
	}
	if e.Victim == "" || e.Killer == "" || e.Killer == e.Victim {
		return false
	}
	return e.Cause != "admin" && e.Cause != "suicide"
}

// pvpAllowed says whether, in mixed mode (as strict until a zone is drawn), a hit or kill is PvP
// inside the zones. Strict: the attacker (where they are now) and the victim (where they were hit
// or died) are both in a PvP zone. Relaxed: only the victim is, so a player outside the zones can
// hit one inside. Zones are made larger by their buffer. An attacker ReCON can't place is outside.
func pvpAllowed(s PvESettings, attacker Player, e Event) bool {
	if s.PvPRule == pvpRelaxed {
		return zoneAt(s.Zones, e.X, e.Z, true) != nil
	}
	if attacker.X <= 0 || attacker.Z <= 0 {
		return false
	}
	return zoneAt(s.Zones, attacker.X, attacker.Z, true) != nil && zoneAt(s.Zones, e.X, e.Z, true) != nil
}

// pveFightsBack says whether, in relaxed mode, attacker is fighting back:
// they are in a PvP zone and victim hit them within pveFightBackFor, so they
// may hit or kill that one player wherever they are, unpunished.
func pveFightsBack(s PvESettings, attacker, victim string, at Player, now time.Time) bool {
	if at.X <= 0 || at.Z <= 0 || zoneAt(s.Zones, at.X, at.Z, true) == nil {
		return false
	}
	pve.Lock()
	hit, ok := pve.hitBy[[2]string{victim, attacker}]
	pve.Unlock()
	return ok && now.Sub(hit) <= pveFightBackFor
}

// zoneAt is the first zone x, z is in, with each zone's buffer or without
// (nil: none).
func zoneAt(zones []PvPZone, x, z float64, buffered bool) *PvPZone {
	for i := range zones {
		dx, dz := x-zones[i].X, z-zones[i].Z
		r := zones[i].Radius
		if buffered {
			r *= 1 + float64(zones[i].Buffer)/100
		}
		if dx*dx+dz*dz <= r*r {
			return &zones[i]
		}
	}
	return nil
}

// zoneGroups gives each zone its group: zones that touch or overlap (their
// own edges) are one area for notices, named by the group's lowest id.
func zoneGroups(zones []PvPZone) map[int]int {
	group := map[int]int{}
	for _, z := range zones {
		group[z.ID] = z.ID
	}
	var find func(int) int
	find = func(id int) int {
		for group[id] != id {
			id = group[id]
		}
		return id
	}
	for i := range zones {
		for j := i + 1; j < len(zones); j++ {
			a, b := zones[i], zones[j]
			dx, dz, r := a.X-b.X, a.Z-b.Z, a.Radius+b.Radius
			if dx*dx+dz*dz <= r*r {
				ra, rb := find(a.ID), find(b.ID)
				group[max(ra, rb)] = min(ra, rb)
			}
		}
	}
	for id := range group {
		group[id] = find(id)
	}
	return group
}

// pveZoneNotices tells live players when they enter or leave a PvP area
// (zones that touch are one area). They enter at a zone's own edge and
// leave once outside the buffer of every zone in the area, so walking an
// edge, or from one zone into one it touches, says nothing; with no buffer,
// a player gets one notice per pveNoticeEvery at most (a change in the
// meantime is told after it).
func pveZoneNotices(s PvESettings, players map[string]Player, now time.Time) {
	group := zoneGroups(s.Zones)
	buffered := map[int]bool{} // an area with a buffer on any of its zones
	for _, zn := range s.Zones {
		if zn.Buffer > 0 {
			buffered[group[zn.ID]] = true
		}
	}
	// areaAt is the area x, z is in, with buffers or without (0: none).
	areaAt := func(x, z float64, g bool, only int) int {
		for _, zn := range s.Zones {
			if only != 0 && group[zn.ID] != only {
				continue
			}
			if zoneAt([]PvPZone{zn}, x, z, g) != nil {
				return group[zn.ID]
			}
		}
		return 0
	}
	type notice struct{ guid, key string }
	var out []notice
	pve.Lock()
	for g, area := range pve.inZone {
		if _, on := players[g]; !on {
			delete(pve.inZone, g) // gone: back in a zone is a fresh enter
			delete(pve.noticeAt, g)
		} else if _, ok := group[area]; !ok {
			delete(pve.inZone, g) // their area's zones were removed or regrouped
		}
	}
	for g, p := range players {
		if !bool(p.Alive) {
			continue
		}
		was := pve.inZone[g]
		area := 0
		if was != 0 && areaAt(p.X, p.Z, true, was) != 0 {
			area = was // still within the buffer of a zone in their area
		} else {
			area = areaAt(p.X, p.Z, false, 0)
		}
		if area == was {
			continue
		}
		if !buffered[area] && !buffered[was] && now.Sub(pve.noticeAt[g]) < pveNoticeEvery {
			continue // told again once the wait is over, if it still holds
		}
		pve.noticeAt[g] = now
		if area == 0 {
			delete(pve.inZone, g)
			out = append(out, notice{g, "zoneLeave"})
			continue
		}
		pve.inZone[g] = area
		out = append(out, notice{g, "zoneEnter"})
	}
	pve.Unlock()
	for _, n := range out {
		title, text := noticeFor(n.key)
		pveTell(n.guid, title, text, 6, now)
	}
}

// pveHit warns and cuts an attacker (a killing hit doesn't warn).
func pveHit(s PvESettings, attacker string, fatal bool, now time.Time) {
	pve.Lock()
	warn := s.HitWarnings && !fatal && now.Sub(pve.warned[attacker]) >= pveWarnEvery
	if warn {
		pve.warned[attacker] = now
	}
	cut := s.Bleed && now.Sub(pve.cut[attacker]) >= pveCutEvery
	if cut {
		pve.cut[attacker] = now
	}
	pve.Unlock()
	if warn {
		title, text := noticeFor("hitWarn")
		pveTell(attacker, title, text, 5, now)
	}
	if cut {
		// At 15 cuts the mod has nowhere to cut and says so; once one is
		// bandaged, the next one cuts again.
		pveQueue(attacker, Command{Action: "curse", Text: "bleed"}, now)
	}
}

// pveKill punishes the killer and sets up the victim's teleport back.
func pveKill(s PvESettings, killer, victim string, e Event, players map[string]Player, now time.Time) {
	switch {
	case s.Always == "punish":
		if len(s.Punish) > 0 {
			pvePunish(s, s.Punish[rand.IntN(len(s.Punish))], killer, e.KillerName, players, now)
		}
	case s.Always != "":
		pvePunish(s, s.Always, killer, e.KillerName, players, now)
	}
	if !s.Teleport {
		return
	}
	pve.Lock()
	pve.comp[victim] = &pveComp{died: now, x: e.X, y: e.Y, z: e.Z}
	pve.Unlock()
}

// pvePunish does punishment p to the killer (a kick or ban in the background).
// Only a ban reaches one who is dead or offline; the rest are skipped.
func pvePunish(s PvESettings, p, killer, name string, players map[string]Player, now time.Time) {
	pl, online := players[killer]
	pve.Lock()
	kick, ban := pve.kick, pve.ban
	pve.Unlock()
	if p == "ban" {
		if ban != nil {
			go func() {
				if err := ban(killer, name, s.BanMinutes, s.Reason); err != nil {
					log.Printf("pve: banning %s: %v", killer, err)
				}
			}()
		}
		return
	}
	if !online || !bool(pl.Alive) {
		log.Printf("pve: %s isn't online and alive; %s skipped", killer, p)
		return
	}
	if _, ok := noticeByKey["punish_"+p]; ok { // kick and ban show their reason instead
		title, text := noticeFor("punish_" + p)
		pveTell(killer, title, text, 8, now)
	}
	switch p {
	case "kill":
		pveQueue(killer, Command{Action: "kill"}, now)
	case "legs", "knockout":
		pveQueue(killer, Command{Action: "curse", Text: p}, now)
	case "freeze":
		pveQueue(killer, Command{Action: "freeze", Value: 1}, now)
	case "ruin":
		Watch(killer, now)
		pve.Lock()
		pve.ruin[killer] = now
		pve.Unlock()
	case "kick":
		if kick != nil {
			go func() {
				if err := kick(killer, s.Reason); err != nil {
					log.Printf("pve: kicking %s: %v", killer, err)
				}
			}()
		}
	case "drain":
		pveQueue(killer, Command{Action: "set", Stat: "blood", Value: 2600}, now)
		pveQueue(killer, Command{Action: "set", Stat: "water", Value: 0}, now)
		pveQueue(killer, Command{Action: "set", Stat: "energy", Value: 0}, now)
	}
}

// pveRuin ruins every item of the killers whose inventory has come in.
func pveRuin(now time.Time) {
	pve.Lock()
	wait := map[string]time.Time{}
	for g, at := range pve.ruin {
		wait[g] = at
	}
	pve.Unlock()
	for g, at := range wait {
		inv, ok := InventoryOf(g, now)
		if !ok || !inv.At.After(at) {
			if now.Sub(at) > pveRuinWait {
				log.Printf("pve: %s's inventory didn't come in; their gear wasn't ruined", g)
				pve.Lock()
				delete(pve.ruin, g)
				pve.Unlock()
			}
			continue
		}
		pve.Lock()
		delete(pve.ruin, g)
		pve.Unlock()
		for _, id := range itemIDs(inv.Items) {
			pveQueue(g, Command{Action: "condition", Text: strconv.Itoa(id), Value: 4}, now)
		}
	}
}

// itemIDs is every item's id, with what is on and in them (a work list).
func itemIDs(items []Item) []int {
	var ids []int
	work := append([]Item{}, items...)
	for len(work) > 0 {
		it := work[len(work)-1]
		work = work[:len(work)-1]
		if it.ID != 0 {
			ids = append(ids, it.ID)
		}
		work = append(work, it.Attachments...)
		work = append(work, it.Cargo...)
	}
	return ids
}

// pveRespawns teleports victims who have respawned back where they died,
// after a countdown.
func pveRespawns(players map[string]Player, now time.Time) {
	pve.Lock()
	var tell []string
	var send []pveComp
	var to []string
	for g, c := range pve.comp {
		if now.Sub(c.died) > pveCompKeep {
			delete(pve.comp, g)
			continue
		}
		p, on := players[g]
		if !on || !bool(p.Alive) {
			c.gone = true
			continue
		}
		switch {
		case !c.gone:
		case c.fireAt.IsZero():
			c.fireAt = now.Add(pveCountdown)
			tell = append(tell, g)
		case !now.Before(c.fireAt):
			send, to = append(send, *c), append(to, g)
			delete(pve.comp, g)
		}
	}
	pve.Unlock()
	for _, g := range tell {
		title, text := noticeFor("teleportBack")
		pveTell(g, title, text, 5, now)
	}
	for i, c := range send {
		pveQueue(to[i], Command{Action: "teleport", X: c.x, Y: c.y, Z: c.z}, now)
	}
}

const (
	gmDefaultMatchMins = 15
	gmDefaultBreakSecs = 30
	gmDefaultJoinSecs  = 5
	gmMaxMatchMins     = 180
	gmMaxBreakSecs     = 600
	gmMaxJoinSecs      = 60
	gmMaxSpawns        = 50
	gmLeaveCountdown   = 10 * time.Second
	gmLandWait         = 5 * time.Second // after a teleport, before the arena check counts again
	gmSpawnSpread      = 5.0             // meters: a player lands this far from the spawn point at most
	gmMaxTick          = 5 * time.Second // king of the hill: a gap between syncs counts this much at most

	ctfPoleClass = "StaticFlagPole" // what ReCON spawns at a flag point
	ctfPoleMatch = 3.0              // meters: a placed pole this close to a flag point is its pole
	ctfReach     = 15.0             // meters: the nearest player this close to a pole put its flag on
	ctfFindWait  = 90 * time.Second // the mod lists placed objects every 30 s: a pole not seen by then is logged
	ctfInvEvery  = 5 * time.Second  // how often a player's inventory is read for their flags
	ctfNear      = 30.0             // meters: this close to a pole, every sync
)

// gmTitles is each game's popup title.
var gmTitles = map[string]string{pveDM: "Deathmatch", pveKOTH: "King of the Hill", pveCTF: "Capture the Flag"}

// gmPlayer is an online player in deathmatch mode.
type gmPlayer struct {
	slot   string    // their loadout's slot in loadouts.json
	dead   bool      // seen dead since they were last put in
	inAt   time.Time // put at a spawn point then (zero: not waiting)
	landAt time.Time // teleported: the arena check waits until then
	leftAt time.Time // left the arena then (zero: inside)
	exitX  float64   // where they left it, and through which zone
	exitZ  float64
	exitZn int
	warned time.Time // their last leave warning
	onHill bool      // king of the hill: in the arena's zones at the last check
}

// gmScore is a player's score in this match.
type gmScore struct {
	Name   string  `json:"name"`
	Kills  int     `json:"kills"`
	Deaths int     `json:"deaths"`
	Secs   float64 `json:"secs"`     // king of the hill: time in the arena's zones
	Flags  int     `json:"captures"` // capture the flag: 1 for the winner
	first  time.Time
}

// ctfPole is a flag pole ReCON spawned for this match.
type ctfPole struct {
	x, z   float64   // its flag point
	at     time.Time // spawned then
	id     int       // in the placed objects (0: not seen yet)
	pid    string    // persistent ID and class, to remove it
	typ    string
	warned bool // logged as not showing up
}

var gm struct {
	sync.Mutex
	group    int       // the arena in play (0: none)
	phase    string    // "match" or "break"
	ends     time.Time // when the match or the break ends
	endNow   bool      // an admin ended the match (or the break) early
	players  map[string]*gmPlayer
	score    map[string]*gmScore
	winner   string          // the last match's result
	spUsed   map[DMSpawn]int // how often each of the arena's spawn points was used this match (gmSpawnAt)
	mode     string          // the game in play (deathmatch, koth or ctf)
	tick     time.Time       // the last sync of this match (king of the hill counts from it)
	poles    []*ctfPole      // capture the flag: this match's flag poles
	stale    map[int]bool    // flag poles left from before, being removed: not this match's
	capture  string          // capture the flag: the match's result once a flag is up
	capTitle string          // and its header
	// Capture the flag: who was last seen holding each flag item (by the
	// item's id, which it keeps on the pole), and when each player's
	// inventory was last asked for and read.
	flagOwner map[int]string
	invAsked  map[string]time.Time
	invSeen   map[string]time.Time
}

// gmSet is the zones and groups of the game s.Mode picks (deathmatch's when
// it isn't one).
func gmSet(s PvESettings) ([]PvPZone, []PvPGroup) {
	switch s.Mode {
	case pveKOTH:
		return s.KOTHZones, s.KOTHGroups
	case pveCTF:
		return s.CTFZones, s.CTFGroups
	}
	return s.DMZones, s.DMGroups
}

// gmArenas is every group of the game's that can be played: it has a zone
// and a spawn point (and in capture the flag a flag point), in list order.
func gmArenas(s PvESettings) []PvPGroup {
	var out []PvPGroup
	zones, groups := gmSet(s)
	for _, g := range groups {
		if len(g.Spawns) > 0 && (s.Mode != pveCTF || len(g.Flags) > 0) && slices.ContainsFunc(zones, func(z PvPZone) bool { return z.Group == g.ID }) {
			out = append(out, g)
		}
	}
	return out
}

// gmNext is the arena after cur among those switched on (gmOn): the next
// in the list, or (random) any other one; cur again only when it is the
// only one on. There must be one on.
func gmNext(s PvESettings, arenas []PvPGroup, cur int) PvPGroup {
	if s.DMRandom {
		var others []PvPGroup
		for _, g := range gmOn(arenas) {
			if g.ID != cur {
				others = append(others, g)
			}
		}
		if len(others) > 0 {
			return others[rand.IntN(len(others))]
		}
	}
	i := slices.IndexFunc(arenas, func(g PvPGroup) bool { return g.ID == cur })
	for k := 1; k <= len(arenas); k++ {
		if g := arenas[(i+k+len(arenas))%len(arenas)]; !g.Off {
			return g
		}
	}
	return arenas[0]
}

// gmOn is the arenas switched on (in the rotation).
func gmOn(arenas []PvPGroup) []PvPGroup {
	var out []PvPGroup
	for _, g := range arenas {
		if !g.Off {
			out = append(out, g)
		}
	}
	return out
}

func gmZonesOf(s PvESettings, group int) []PvPZone {
	var out []PvPZone
	zones, _ := gmSet(s)
	for _, z := range zones {
		if z.Group == group {
			out = append(out, z)
		}
	}
	return out
}

func gmGroupOf(s PvESettings, id int) (PvPGroup, bool) {
	_, groups := gmSet(s)
	i := slices.IndexFunc(groups, func(g PvPGroup) bool { return g.ID == id })
	if i < 0 {
		return PvPGroup{}, false
	}
	return groups[i], true
}

// gmRandomSlot is a random slot that gives something ("": none).
func gmRandomSlot() string {
	s := loadoutSlots()
	if len(s) == 0 {
		return ""
	}
	return s[rand.IntN(len(s))]
}

// gmGive is the command that replaces a player's gear with slot's loadout
// (nil: no such slot).
func gmGive(slot string) *Command {
	items := loadoutItems(slot)
	if len(items) == 0 {
		return nil
	}
	items = fromLoadItems(toLoadItems(items)) // a copy: the cache stays as read
	fillMagazines(items)                      // full, even if the file says otherwise
	return &Command{Action: "restore", Items: noNulls(items), Condition: "pristine", Clear: true}
}

// gmSpawnAt picks one of the arena's spawn points at random, weighted
// toward the least used this match: a point used k more times than the
// least used has weight 1/(1+k)³. Any point can come up on any spawn, and
// over a match the counts stay close (gm locked).
func gmSpawnAt(g PvPGroup) DMSpawn {
	if gm.spUsed == nil {
		gm.spUsed = map[DMSpawn]int{}
	}
	least := math.MaxInt
	for _, p := range g.Spawns {
		least = min(least, gm.spUsed[p])
	}
	w := make([]float64, len(g.Spawns))
	total := 0.0
	for i, p := range g.Spawns {
		k := float64(gm.spUsed[p] - least)
		w[i] = 1 / ((1 + k) * (1 + k) * (1 + k))
		total += w[i]
	}
	pick := g.Spawns[len(g.Spawns)-1]
	for i, r := 0, rand.Float64()*total; i < len(w); i++ {
		if r < w[i] {
			pick = g.Spawns[i]
			break
		}
		r -= w[i]
	}
	gm.spUsed[pick]++
	return pick
}

// gmEdge is where a player who left through zone z at x, z2 goes back: on
// its edge, on the line from its center through where they left.
func gmEdge(z PvPZone, x, z2 float64) (float64, float64) {
	dx, dz := x-z.X, z2-z.Z
	d := math.Hypot(dx, dz)
	if d < 1 {
		dx, dz, d = 1, 0, 1
	}
	r := max(z.Radius-2, 1)
	return z.X + dx/d*r, z.Z + dz/d*r
}

// gmTeleport is the teleport to x, z, facing the center of the arena zone
// nearest there (Text "face", Value its compass heading in degrees; an
// older mod ignores both, keeping the player's heading).
func gmTeleport(zones []PvPZone, x, z float64) Command {
	c := Command{Action: "teleport", X: x, Z: z}
	if len(zones) == 0 {
		return c
	}
	zn := gmNearest(zones, x, z)
	c.Text, c.Value = "face", math.Mod(math.Atan2(zn.X-x, zn.Z-z)*180/math.Pi+360, 360) // on the center: north
	return c
}

// gmNearest is the zone x, z is nearest to (by its buffered edge).
func gmNearest(zones []PvPZone, x, z float64) PvPZone {
	best, bestD := zones[0], math.Inf(1)
	for _, zn := range zones {
		d := math.Hypot(x-zn.X, z-zn.Z) - zn.Radius*(1+float64(zn.Buffer)/100)
		if d < bestD {
			best, bestD = zn, d
		}
	}
	return best
}

// gmReset ends the game (not an arena mode, or no arena to play) (gm
// locked). Flag poles still standing are the caller's to remove first
// (ctfRemovePoles).
func gmReset() {
	gm.group, gm.phase, gm.ends, gm.endNow = 0, "", time.Time{}, false
	clear(gm.players)
	clear(gm.score)
	gm.spUsed = nil
	gm.tick, gm.poles, gm.capture, gm.capTitle = time.Time{}, nil, "", ""
	gm.flagOwner, gm.invAsked, gm.invSeen = nil, nil, nil
}

// runGM acts on a sync's events and players (state isn't locked). The lock
// order is gm, then placedState (the flag poles are placed objects).
func runGM(players map[string]Player, events []Event, now time.Time) {
	s := PvE()
	type send struct {
		guid string
		c    Command
	}
	var out []send
	var world []Command // flag poles to spawn or remove
	game := gmTitles[s.Mode]
	tell := func(g, key string, secs float64, vars ...string) {
		title, text := gmNotice(s.Mode, key, vars...)
		out = append(out, send{g, Command{Action: "message", Title: title, Text: text, Seconds: secs}})
	}
	gm.Lock()
	if gm.players == nil {
		gm.players, gm.score = map[string]*gmPlayer{}, map[string]*gmScore{}
	}
	arenas := gmArenas(s)
	// none: nothing to play. With every arena switched off, a match on
	// finishes; then the game waits for one to be switched back on.
	none := func() bool {
		return len(arenas) == 0 || len(gmOn(arenas)) == 0 && (gm.group == 0 || gm.phase != "match")
	}
	live := gm.group != 0 || len(gm.players) > 0 || len(gm.poles) > 0
	if live && (gm.mode != s.Mode || !gameMode(s.Mode) || none()) {
		// Off, nothing to play, or another game picked: this one ends (a
		// new one starts below, everyone joining afresh).
		world = append(world, ctfRemovePoles(now)...)
		gmReset()
	}
	gm.mode = s.Mode
	if !gameMode(s.Mode) || none() {
		gmArenaNow.Store(int64(gm.group))
		gm.Unlock()
		keepPlacedWatched(nil)
		gmQueueWorld(world, now)
		return
	}
	g, ok := gmGroupOf(s, gm.group)
	if gm.group != 0 && (!ok || !slices.ContainsFunc(arenas, func(a PvPGroup) bool { return a.ID == gm.group })) {
		gm.group = 0 // its zones or spawn points were removed
	}
	give := func(guid string, p *gmPlayer) {
		if c := gmGive(p.slot); c != nil {
			out = append(out, send{guid, *c})
		}
	}
	// wait gives a player their loadout and puts them in after the join
	// delay.
	wait := func(guid string, p *gmPlayer) {
		give(guid, p)
		p.inAt, p.leftAt = now.Add(time.Duration(s.DMJoinSecs)*time.Second), time.Time{}
		tell(guid, "gmJoin", float64(s.DMJoinSecs))
	}
	// putIn sends a player to a spawn point in the arena now.
	putIn := func(guid string, p *gmPlayer) {
		sp := gmSpawnAt(g)
		// Anywhere within gmSpawnSpread of it (evenly over the circle), so
		// players put in together don't land on one spot.
		r, a := gmSpawnSpread*math.Sqrt(rand.Float64()), 2*math.Pi*rand.Float64()
		x, z := max(sp.X+r*math.Cos(a), 1), max(sp.Z+r*math.Sin(a), 1)
		out = append(out, send{guid, gmTeleport(gmZonesOf(s, g.ID), x, z)})
		p.inAt, p.leftAt, p.landAt, p.onHill = time.Time{}, time.Time{}, now.Add(gmLandWait), false
	}
	startMatch := func(next PvPGroup) {
		g, gm.group, gm.phase, gm.ends, gm.endNow = next, next.ID, "match", now.Add(time.Duration(s.DMMatchMins)*time.Minute), false
		clear(gm.score)
		gm.spUsed = nil // fresh counts for the new arena
		gm.tick, gm.capture, gm.capTitle = time.Time{}, "", ""
		gm.flagOwner, gm.invAsked, gm.invSeen = map[int]string{}, map[string]time.Time{}, map[string]time.Time{}
		if s.Mode == pveCTF {
			world = append(world, ctfRemovePoles(now)...)
			world = append(world, ctfStalePoles(next, now)...)
			for _, f := range next.Flags {
				world = append(world, Command{Action: "spawnAt", Text: ctfPoleClass, Value: 1, X: f.X, Z: f.Z})
				gm.poles = append(gm.poles, &ctfPole{x: f.X, z: f.Z, at: now})
			}
		}
		log.Printf("%s: match on in %s", strings.ToLower(game), next.Name)
		for guid, pl := range players {
			p := gm.players[guid]
			if p == nil {
				continue
			}
			tell(guid, "gmMatch", 6, "{arena}", next.Name)
			if !bool(pl.Alive) {
				continue // put in when they respawn
			}
			p.slot = gmRandomSlot()
			wait(guid, p)
		}
	}
	// Capture the flag: a flag on a pole ends the match.
	if s.Mode == pveCTF && gm.phase == "match" && gm.capture == "" {
		if who, pole, up := ctfCheck(players, now); up {
			if who != "" {
				name := players[who].Name
				gm.capTitle, gm.capture = gmNotice(s.Mode, "ctfWinner", "{name}", name, "{flag}", pole)
				sc := gm.score[who]
				if sc == nil {
					sc = &gmScore{}
					gm.score[who] = sc
				}
				sc.Name, sc.Flags, sc.first = name, sc.Flags+1, now
			} else {
				gm.capTitle, gm.capture = gmNotice(s.Mode, "ctfNobody", "{flag}", pole)
			}
			gm.endNow = true
		}
	}
	// The match and the break.
	switch {
	case gm.group == 0:
		gm.players = map[string]*gmPlayer{} // everyone joins afresh
		startMatch(gmNext(s, arenas, 0))
	case gm.phase == "match" && (gm.endNow || !now.Before(gm.ends)):
		winTitle, winner := gm.capTitle, gm.capture
		if winner == "" {
			winTitle, winner = gmResult(s.Mode)
		}
		gm.winner = winner
		log.Printf("%s: %s: %s", strings.ToLower(game), g.Name, gm.winner)
		for guid := range players {
			out = append(out, send{guid, Command{Action: "message", Title: winTitle, Text: winner, Seconds: 10}})
		}
		world = append(world, ctfRemovePoles(now)...) // the poles go with the match
		gm.phase, gm.ends, gm.endNow = "break", now.Add(time.Duration(s.DMBreakSecs)*time.Second), false
	case gm.phase == "break" && (gm.endNow || !now.Before(gm.ends)):
		startMatch(gmNext(s, arenas, gm.group))
	}
	// Kills, in this match (they win deathmatch; the other games count them).
	if gm.phase == "match" {
		for _, e := range events {
			if e.Type != "kill" || !pvp(e) {
				continue
			}
			k, v := guidOf(e.Killer), guidOf(e.Victim)
			if k == "" || v == "" {
				continue
			}
			ks, vs := gm.score[k], gm.score[v]
			if ks == nil {
				ks = &gmScore{}
				gm.score[k] = ks
			}
			if vs == nil {
				vs = &gmScore{}
				gm.score[v] = vs
			}
			ks.Name, vs.Name = e.KillerName, e.VictimName
			ks.Kills++
			vs.Deaths++
			if s.Mode == pveDM {
				ks.first = now
				tell(k, "dmKills", 4, "{kills}", strconv.Itoa(ks.Kills))
			}
		}
	}
	// King of the hill: the time since the last sync counts for whoever is
	// on the hill now.
	dt := 0.0
	if !gm.tick.IsZero() && now.After(gm.tick) {
		dt = min(now.Sub(gm.tick), gmMaxTick).Seconds()
	}
	gm.tick = now
	zones := gmZonesOf(s, gm.group)
	// Players: joins, respawns, the teleport in, and leaving the arena.
	for guid := range gm.players {
		if _, on := players[guid]; !on {
			delete(gm.players, guid) // logged off: back is a fresh join
		}
	}
	for guid, pl := range players {
		alive := bool(pl.Alive)
		p := gm.players[guid]
		if p == nil {
			p = &gmPlayer{slot: gmRandomSlot(), dead: !alive}
			gm.players[guid] = p
			if alive {
				wait(guid, p)
			}
			continue
		}
		if !alive {
			p.dead, p.inAt, p.leftAt, p.onHill = true, time.Time{}, time.Time{}, false
			continue
		}
		if p.dead {
			p.dead = false
			if loadoutItems(p.slot) == nil {
				p.slot = gmRandomSlot() // its slot was emptied
			}
			wait(guid, p)
			continue
		}
		if !p.inAt.IsZero() {
			if !now.Before(p.inAt) {
				putIn(guid, p)
			}
			continue
		}
		if gm.phase != "match" || now.Before(p.landAt) || (pl.X <= 0 && pl.Z <= 0) {
			continue
		}
		in := zoneAt(zones, pl.X, pl.Z, true) != nil
		if s.Mode == pveKOTH {
			// The hill is free to leave: only the time on it counts.
			if in && !p.onHill {
				tell(guid, "kothEnter", 4)
			}
			p.onHill = in
			if in && dt > 0 {
				sc := gm.score[guid]
				if sc == nil {
					sc = &gmScore{}
					gm.score[guid] = sc
				}
				before := int(sc.Secs) / 60
				sc.Name, sc.first = pl.Name, now
				sc.Secs += dt
				if m := int(sc.Secs) / 60; m > before {
					tell(guid, "kothHeld", 4, "{time}", gmClock(sc.Secs))
				}
			}
			continue
		}
		if in {
			if !p.leftAt.IsZero() {
				p.leftAt = time.Time{}
				tell(guid, "arenaBack", 4)
			}
			continue
		}
		if p.leftAt.IsZero() {
			zn := gmNearest(zones, pl.X, pl.Z)
			p.leftAt, p.exitX, p.exitZ, p.exitZn = now, pl.X, pl.Z, zn.ID
		}
		if now.Sub(p.leftAt) >= gmLeaveCountdown {
			i := slices.IndexFunc(zones, func(z PvPZone) bool { return z.ID == p.exitZn })
			if i < 0 {
				i = 0
			}
			x, z := gmEdge(zones[i], p.exitX, p.exitZ)
			out = append(out, send{guid, gmTeleport(zones, x, z)})
			p.leftAt, p.landAt = time.Time{}, now.Add(gmLandWait)
			tell(guid, "arenaReturned", 4)
			continue
		}
		if now.Sub(p.warned) >= pveNoticeEvery {
			p.warned = now
			left := int(math.Ceil((gmLeaveCountdown - now.Sub(p.leftAt)).Seconds()))
			tell(guid, "arenaLeaving", 6, "{secs}", strconv.Itoa(left))
		}
	}
	if s.Mode == pveCTF && gm.phase == "match" {
		ctfTrackFlags(players, now)
	}
	var watch []int
	for _, p := range gm.poles {
		if p.id != 0 {
			watch = append(watch, p.id)
		}
	}
	gmArenaNow.Store(int64(gm.group))
	gm.Unlock()
	keepPlacedWatched(watch)
	gmQueueWorld(world, now)
	for _, x := range out {
		pveQueue(x.guid, x.c, now)
	}
}

// gmQueueWorld sends the flag poles' spawns and removals to the mod.
func gmQueueWorld(cs []Command, now time.Time) {
	for _, c := range cs {
		if _, err := QueueWorld(c, now); err != nil {
			log.Printf("capture the flag: %s %s: %v", c.Action, c.Text, err)
		}
	}
}

// ctfCheck finds this match's flag poles among the placed objects (the
// mod lists them every 30 s) and reads what is on each, which the mod sends
// every sync once ReCON watches it. up is whether a flag is on one: who
// is the player nearest that pole (within ctfReach; "" none), pole its name
// (gm locked).
func ctfCheck(players map[string]Player, now time.Time) (who, pole string, up bool) {
	placed, _ := PlacedObjects(now)
	for i, p := range gm.poles {
		if p.id == 0 {
			for _, o := range placed {
				if strings.EqualFold(o.Type, ctfPoleClass) && !gm.stale[o.ID] && !ctfTaken(o.ID) && math.Hypot(o.X-p.x, o.Z-p.z) <= ctfPoleMatch {
					p.id, p.pid, p.typ = o.ID, o.PID, o.Type
					break
				}
			}
			if p.id == 0 {
				if !p.warned && now.Sub(p.at) > ctfFindWait {
					p.warned = true
					log.Printf("capture the flag: no %s showed up at %.0f, %.0f among the placed objects", ctfPoleClass, p.x, p.z)
				}
				continue
			}
		}
		_, d, have, _ := PlacedOf(p.id, now)
		if !have || d.At.Before(p.at) {
			continue
		}
		flags := ctfFlags(d.Items)
		if len(flags) == 0 {
			continue
		}
		// Whoever was last seen holding that flag; else the nearest player.
		for _, f := range flags {
			if g, ok := gm.flagOwner[f.ID]; ok && f.ID != 0 && gm.players[g] != nil {
				if _, on := players[g]; on {
					return g, "flag " + strconv.Itoa(i+1), true
				}
			}
		}
		best, bestD := "", ctfReach
		for g, pl := range players {
			if !bool(pl.Alive) || gm.players[g] == nil || (pl.X <= 0 && pl.Z <= 0) {
				continue
			}
			if d := math.Hypot(pl.X-p.x, pl.Z-p.z); d <= bestD {
				best, bestD = g, d
			}
		}
		return best, "flag " + strconv.Itoa(i+1), true
	}
	return "", "", false
}

// ctfTaken says whether one of this match's poles is already that object.
func ctfTaken(id int) bool {
	return slices.ContainsFunc(gm.poles, func(p *ctfPole) bool { return p.id == id })
}

// ctfFlags is the flags on a pole: Flag_ items, or anything in the pole's
// flag slot, among what is on it.
func ctfFlags(items []Item) []Item {
	var out []Item
	for _, it := range items {
		if strings.HasPrefix(strings.ToLower(it.Type), "flag_") || strings.EqualFold(it.Slot, "Material_FPole_Flag") {
			out = append(out, it)
		}
		out = append(out, ctfFlags(it.Attachments)...)
	}
	return out
}

// ctfTrackFlags notes who holds which flag item, from the players'
// inventories: read every ctfInvEvery, and every sync for a player near a
// pole, so a flag handed over or swapped just before it goes up counts for
// whoever held it last (gm locked; it takes state's lock).
func ctfTrackFlags(players map[string]Player, now time.Time) {
	for guid, p := range gm.players {
		pl, on := players[guid]
		if !on || !bool(pl.Alive) || !p.inAt.IsZero() {
			continue
		}
		if inv, ok := InventoryOf(guid, now); ok && inv.At.After(gm.invSeen[guid]) {
			gm.invSeen[guid] = inv.At
			for _, id := range ctfFlagIDs(inv.Items) {
				gm.flagOwner[id] = guid
			}
		}
		near := slices.ContainsFunc(gm.poles, func(c *ctfPole) bool { return math.Hypot(pl.X-c.x, pl.Z-c.z) <= ctfNear })
		if near || now.Sub(gm.invAsked[guid]) >= ctfInvEvery {
			gm.invAsked[guid] = now
			watchBriefly(guid, now)
		}
	}
}

// ctfFlagIDs is the ids of the Flag_ items among items, on and in them too.
func ctfFlagIDs(items []Item) []int {
	var out []int
	for _, it := range items {
		if it.ID != 0 && strings.HasPrefix(strings.ToLower(it.Type), "flag_") {
			out = append(out, it.ID)
		}
		out = append(out, ctfFlagIDs(it.Attachments)...)
		out = append(out, ctfFlagIDs(it.Cargo)...)
	}
	return out
}

// ctfRemovePoles is the removal of this match's flag poles; the ones the
// placed objects haven't shown yet are looked for there once more (gm
// locked).
func ctfRemovePoles(now time.Time) []Command {
	if len(gm.poles) == 0 {
		return nil
	}
	placed, _ := PlacedObjects(now)
	var out []Command
	for _, p := range gm.poles {
		if p.pid == "" {
			for _, o := range placed {
				if strings.EqualFold(o.Type, ctfPoleClass) && math.Hypot(o.X-p.x, o.Z-p.z) <= ctfPoleMatch {
					p.pid, p.typ = o.PID, o.Type
					break
				}
			}
		}
		if p.pid == "" {
			log.Printf("capture the flag: the %s at %.0f, %.0f wasn't found to remove", ctfPoleClass, p.x, p.z)
			continue
		}
		out = append(out, Command{Action: "removeEntity", Text: p.pid, Stat: p.typ})
	}
	gm.poles = nil
	return out
}

// ctfStalePoles is the removal of flag poles already standing at the
// arena's flag points (left from an earlier match, or from before ReCON
// restarted): they aren't the new match's, so their flags don't count (gm
// locked).
func ctfStalePoles(g PvPGroup, now time.Time) []Command {
	placed, _ := PlacedObjects(now)
	gm.stale = map[int]bool{}
	var out []Command
	for _, o := range placed {
		if !strings.EqualFold(o.Type, ctfPoleClass) || o.PID == "" {
			continue
		}
		for _, f := range g.Flags {
			if math.Hypot(o.X-f.X, o.Z-f.Z) <= ctfPoleMatch {
				gm.stale[o.ID] = true
				out = append(out, Command{Action: "removeEntity", Text: o.PID, Stat: o.Type})
				break
			}
		}
	}
	return out
}

// kothCmp ranks two king of the hill scores: the longer time on the hill
// (whole seconds, as shown), then the more kills this match. 0: they tie,
// and share the win.
func kothCmp(a, b gmScore) int {
	if c := cmp.Compare(int(a.Secs), int(b.Secs)); c != 0 {
		return c
	}
	return cmp.Compare(a.Kills, b.Kills)
}

// gmClock is seconds as m:ss.
func gmClock(secs float64) string {
	n := int(secs)
	return strconv.Itoa(n/60) + ":" + strconv.Itoa(n%60/10) + strconv.Itoa(n%10)
}

// gmResult is the match's winner when the time is up (gm locked).
// Deathmatch: the most kills, a tie to whoever got there first. King of the
// hill: the longest on the hill, then the most kills; still even, they share
// the win. Capture the flag: nobody put a flag up.
func gmResult(mode string) (title, text string) {
	switch mode {
	case pveCTF:
		return gmNotice(mode, "ctfNone")
	case pveKOTH:
		var best []*gmScore
		for _, sc := range gm.score {
			if sc.Secs < 1 {
				continue
			}
			c := 1
			if len(best) > 0 {
				c = kothCmp(*sc, *best[0])
			}
			switch {
			case c > 0:
				best = []*gmScore{sc}
			case c == 0:
				best = append(best, sc)
			}
		}
		if len(best) == 0 {
			return gmNotice(mode, "kothNone")
		}
		names := make([]string, len(best))
		for i, sc := range best {
			names[i] = sc.Name
		}
		sort.Strings(names)
		if n := len(names); n > 1 {
			return gmNotice(mode, "kothWinners", "{names}", strings.Join(names[:n-1], ", ")+" and "+names[n-1], "{time}", gmClock(best[0].Secs))
		}
		return gmNotice(mode, "kothWinner", "{name}", names[0], "{time}", gmClock(best[0].Secs))
	}
	var best *gmScore
	for _, sc := range gm.score {
		if sc.Kills > 0 && (best == nil || sc.Kills > best.Kills || (sc.Kills == best.Kills && sc.first.Before(best.first))) {
			best = sc
		}
	}
	if best == nil {
		return gmNotice(mode, "dmNone")
	}
	k := " kills"
	if best.Kills == 1 {
		k = " kill"
	}
	return gmNotice(mode, "dmWinner", "{name}", best.Name, "{kills}", strconv.Itoa(best.Kills)+k)
}

// gmNotice is an arena game's notice key, its {game} filled in.
func gmNotice(mode, key string, vars ...string) (title, text string) {
	return noticeFor(key, append([]string{gameVar, gmTitles[mode]}, vars...)...)
}

// DMOn says whether one of the arena games (deathmatch, king of the hill
// or capture the flag) is on: !loadout works then, and the vehicle commands
// don't.
func DMOn() bool { return gameMode(PvE().Mode) }

// DMLoadoutSlots is the loadouts that give something, in order, as chat
// shows them ("1 Sniper").
func DMLoadoutSlots() []string { return loadoutLabels() }

// ErrNoDMSlot is !loadout with a slot that isn't filled.
var ErrNoDMSlot = errors.New("no such loadout")

// DMEquip gives guid slot's loadout now, and keeps it for their respawns;
// it returns how many items.
func DMEquip(guid, slot string, now time.Time) (int, error) {
	guid = strings.ToLower(guid)
	gm.Lock()
	c := gmGive(slot)
	if c == nil {
		gm.Unlock()
		return 0, ErrNoDMSlot
	}
	if p := gm.players[guid]; p != nil {
		p.slot = slot
	}
	n := countItems(c.Items)
	gm.Unlock()
	if _, err := Queue(guid, *c, now); err != nil {
		return 0, err
	}
	return n, nil
}

// DMStatus is the match as the Live Map shows it.
type DMStatus struct {
	Mode     string    `json:"mode"`  // deathmatch, koth or ctf ("": none on)
	Group    int       `json:"group"` // the arena in play (0: none)
	Name     string    `json:"name"`
	Phase    string    `json:"phase"` // match, break or ""
	Left     int       `json:"left"`  // seconds until the match or break ends
	Scores   []gmScore `json:"scores"`
	Winner   string    `json:"winner"` // the last match's result
	Loadouts []string  `json:"loadouts"`
	Error    string    `json:"error,omitempty"` // loadouts.json's trouble
}

// handleGM serves GET /api/mod/gm.
func handleGM(w http.ResponseWriter, r *http.Request) {
	s := PvE()
	gm.Lock()
	st := DMStatus{Group: gm.group, Phase: gm.phase, Winner: gm.winner, Scores: []gmScore{}}
	if gameMode(s.Mode) {
		st.Mode = s.Mode
	}
	if g, ok := gmGroupOf(s, gm.group); ok {
		st.Name = g.Name
	}
	if gm.group != 0 {
		st.Left = max(0, int(math.Ceil(time.Until(gm.ends).Seconds())))
	}
	for _, sc := range gm.score {
		st.Scores = append(st.Scores, *sc)
	}
	gm.Unlock()
	st.Loadouts = loadoutLabels()
	_, st.Error = loadoutList()
	sort.SliceStable(st.Scores, func(i, j int) bool {
		a, b := st.Scores[i], st.Scores[j]
		switch {
		case st.Mode == pveKOTH && kothCmp(a, b) != 0:
			return kothCmp(a, b) > 0
		case st.Mode == pveCTF && a.Flags != b.Flags:
			return a.Flags > b.Flags
		}
		if st.Scores[i].Kills != st.Scores[j].Kills {
			return st.Scores[i].Kills > st.Scores[j].Kills
		}
		return st.Scores[i].Deaths < st.Scores[j].Deaths
	})
	writeJSON(w, http.StatusOK, st)
}

// handleGMNext serves POST /api/mod/gm/next: the match (or the break) ends
// at the next sync.
func handleGMNext(w http.ResponseWriter, r *http.Request) {
	gm.Lock()
	on := gm.group != 0
	if on {
		gm.endNow = true
	}
	gm.Unlock()
	if !on {
		fail(w, http.StatusConflict, "no match is on")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
