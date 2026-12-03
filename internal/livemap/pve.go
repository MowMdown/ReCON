package livemap

// pve.go is PvE mode: a player who hurts or kills another player is warned,
// cut and punished, and the one they killed can be put back where they died
// (their gear is left to an admin). That is strict mode; mixed mode is the
// same outside the PvP zones drawn on the Live Map: PvP is allowed when attacker and victim are
// both in a zone (made larger by its buffer). It runs on the mod's events, with the mod's
// own player actions; nothing here is in the mod.

import (
	"encoding/json"
	"errors"
	"log"
	"math/rand/v2"
	"net/http"
	"slices"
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
	pveDM     = "deathmatch" // timed matches in arenas (dm.go): the most kills wins
	pveKOTH   = "koth"       // king of the hill (dm.go): the longest in the arena's zones wins
	pveCTF    = "ctf"        // capture the flag (dm.go): the first to put a flag on a pole wins

	pvpStrict  = "strict"  // mixed: both players in a PvP zone
	pvpRelaxed = "relaxed" // mixed: the victim in a PvP zone
)

// gameMode says whether m is one of the arena modes dm.go runs: deathmatch,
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
	// Deathmatch (dm.go): its own zones and groups (each group an arena,
	// played in list order or at random), and its times (0: the default).
	DMZones     []PvPZone  `json:"dmZones"`
	DMGroups    []PvPGroup `json:"dmGroups"`
	DMRandom    bool       `json:"dmRandom"`
	DMMatchMins int        `json:"dmMatchMins"` // a match's length (minutes)
	DMBreakSecs int        `json:"dmBreakSecs"` // the break between matches
	DMJoinSecs  int        `json:"dmJoinSecs"`  // from the loadout to the teleport in
	CTFFlag     string     `json:"ctfFlag"`     // capture the flag: the flag item each player gets ("": ctfDefaultFlag)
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
	if s.DMMatchMins == 0 {
		s.DMMatchMins = dmDefaultMatchMins
	}
	if s.DMBreakSecs == 0 {
		s.DMBreakSecs = dmDefaultBreakSecs
	}
	if s.DMJoinSecs == 0 {
		s.DMJoinSecs = dmDefaultJoinSecs
	}
	if s.CTFFlag == "" {
		s.CTFFlag = ctfDefaultFlag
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
	if err := checkZones(s.DMZones, s.DMGroups, true); err != nil {
		return err
	}
	if s.DMMatchMins < 0 || s.DMMatchMins > dmMaxMatchMins {
		return errors.New("a match is 1 to 180 minutes")
	}
	if s.DMBreakSecs < 0 || s.DMBreakSecs > dmMaxBreakSecs {
		return errors.New("the break is 1 to 600 seconds")
	}
	if s.DMJoinSecs < 0 || s.DMJoinSecs > dmMaxJoinSecs {
		return errors.New("the join delay is 1 to 60 seconds")
	}
	s.CTFFlag = strings.TrimSpace(s.CTFFlag)
	if len(s.CTFFlag) > 64 || strings.ContainsAny(s.CTFFlag, " \t\"<>") {
		return errors.New("the flag item is a class name, such as " + ctfDefaultFlag)
	}
	return nil
}

// checkZones cleans one set of zones and their groups (dm: deathmatch's,
// which keep their spawn points; Hybrid groups have none).
func checkZones(zones []PvPZone, groupList []PvPGroup, dm bool) error {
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
		if !dm {
			g.Spawns, g.Flags = nil, nil
		}
		if len(g.Spawns) > dmMaxSpawns {
			return errors.New(g.Name + ": 50 spawn points at most")
		}
		for _, p := range g.Spawns {
			if p.X <= 0 || p.Z <= 0 {
				return errors.New(g.Name + ": a spawn point isn't on the map")
			}
		}
		if len(g.Flags) > dmMaxSpawns {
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
	type notice struct{ guid, text string }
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
			out = append(out, notice{g, "Leaving PvP Zone"})
			continue
		}
		pve.inZone[g] = area
		out = append(out, notice{g, "Entering PvP Zone"})
	}
	pve.Unlock()
	for _, n := range out {
		pveTell(n.guid, pveWarnTitle, n.text, 6, now)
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
		pveTell(attacker, pveWarnTitle, "No Killing Allowed", 5, now)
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

// pvePunishText is the "Punished" popup's text for each punishment (kick
// and ban show their reason instead).
var pvePunishText = map[string]string{"kill": "Instant Death", "legs": "Broken Legs", "knockout": "Unconscious", "freeze": "Frozen",
	"ruin": "Gear Ruined", "drain": "Stats Drained"}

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
	if text := pvePunishText[p]; text != "" {
		pveTell(killer, pvePunishTitle, text, 8, now)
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
		pveQueue(killer, Command{Action: "set", Stat: "blood", Value: 2501}, now)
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
		pveTell(g, pveTeleportTitle, "Returning you in 5...", 5, now)
	}
	for i, c := range send {
		pveQueue(to[i], Command{Action: "teleport", X: c.x, Y: c.y, Z: c.z}, now)
	}
}
