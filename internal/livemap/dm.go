package livemap

// dm.go is deathmatch mode: timed matches, one arena at a time. Each of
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

const (
	dmDefaultMatchMins = 15
	dmDefaultBreakSecs = 30
	dmDefaultJoinSecs  = 5
	dmMaxMatchMins     = 180
	dmMaxBreakSecs     = 600
	dmMaxJoinSecs      = 60
	dmMaxSpawns        = 50
	dmLeaveCountdown   = 10 * time.Second
	dmLandWait         = 5 * time.Second // after a teleport, before the arena check counts again
	dmSpawnSpread      = 5.0             // meters: a player lands this far from the spawn point at most
	dmMaxTick          = 5 * time.Second // king of the hill: a gap between syncs counts this much at most

	ctfPoleClass   = "StaticFlagPole" // what ReCON spawns at a flag point
	ctfDefaultFlag = "Flag_Chernarus" // the flag item each player gets (PvESettings.CTFFlag)
	ctfPoleMatch   = 3.0              // meters: a placed pole this close to a flag point is its pole
	ctfReach       = 15.0             // meters: the nearest player this close to a pole put its flag on
	ctfFindWait    = 90 * time.Second // the mod lists placed objects every 30 s: a pole not seen by then is logged
)

// dmTitles is each game's popup title.
var dmTitles = map[string]string{pveDM: "Deathmatch", pveKOTH: "King of the Hill", pveCTF: "Capture the Flag"}

// dmPlayer is an online player in deathmatch mode.
type dmPlayer struct {
	slot   string    // their loadout's slot in loadouts.json
	dead   bool      // seen dead since they were last put in
	inAt   time.Time // put at a spawn point then (zero: not waiting)
	landAt time.Time // teleported: the arena check waits until then
	leftAt time.Time // left the arena then (zero: inside)
	exitX  float64   // where they left it, and through which zone
	exitZ  float64
	exitZn int
	warned time.Time // their last leave warning
}

// dmScore is a player's score in this match.
type dmScore struct {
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

var dm struct {
	sync.Mutex
	group   int       // the arena in play (0: none)
	phase   string    // "match" or "break"
	ends    time.Time // when the match or the break ends
	endNow  bool      // an admin ended the match (or the break) early
	players map[string]*dmPlayer
	score   map[string]*dmScore
	winner  string          // the last match's result
	spUsed  map[DMSpawn]int // how often each of the arena's spawn points was used this match (dmSpawnAt)
	mode    string          // the game in play (deathmatch, koth or ctf)
	tick    time.Time       // the last sync of this match (king of the hill counts from it)
	poles   []*ctfPole      // capture the flag: this match's flag poles
	stale   map[int]bool    // flag poles left from before, being removed: not this match's
	capture string          // capture the flag: the match's result once a flag is up
}

// dmArenas is every group that can be played: it has a zone and a spawn
// point (and in capture the flag a flag point), in list order.
func dmArenas(s PvESettings) []PvPGroup {
	var out []PvPGroup
	for _, g := range s.DMGroups {
		if len(g.Spawns) > 0 && (s.Mode != pveCTF || len(g.Flags) > 0) && slices.ContainsFunc(s.DMZones, func(z PvPZone) bool { return z.Group == g.ID }) {
			out = append(out, g)
		}
	}
	return out
}

// dmNext is the arena after cur: the next in the list, or (random) any
// other one.
func dmNext(s PvESettings, arenas []PvPGroup, cur int) PvPGroup {
	i := slices.IndexFunc(arenas, func(g PvPGroup) bool { return g.ID == cur })
	if s.DMRandom && len(arenas) > 1 {
		j := rand.IntN(len(arenas) - 1)
		if i >= 0 && j >= i {
			j++
		}
		return arenas[j]
	}
	return arenas[(i+1)%len(arenas)]
}

func dmZonesOf(s PvESettings, group int) []PvPZone {
	var out []PvPZone
	for _, z := range s.DMZones {
		if z.Group == group {
			out = append(out, z)
		}
	}
	return out
}

func dmGroupOf(s PvESettings, id int) (PvPGroup, bool) {
	i := slices.IndexFunc(s.DMGroups, func(g PvPGroup) bool { return g.ID == id })
	if i < 0 {
		return PvPGroup{}, false
	}
	return s.DMGroups[i], true
}

// dmRandomSlot is a random slot that gives something ("": none).
func dmRandomSlot() string {
	s := loadoutSlots()
	if len(s) == 0 {
		return ""
	}
	return s[rand.IntN(len(s))]
}

// dmGive is the command that replaces a player's gear with slot's loadout
// (nil: no such slot).
func dmGive(slot string) *Command {
	items := loadoutItems(slot)
	if len(items) == 0 {
		return nil
	}
	items = fromLoadItems(toLoadItems(items)) // a copy: the cache stays as read
	fillMagazines(items)                      // full, even if the file says otherwise
	return &Command{Action: "restore", Items: noNulls(items), Condition: "pristine", Clear: true}
}

// dmSpawnAt picks one of the arena's spawn points at random, weighted
// toward the least used this match: a point used k more times than the
// least used has weight 1/(1+k)³. Any point can come up on any spawn, and
// over a match the counts stay close (dm locked).
func dmSpawnAt(g PvPGroup) DMSpawn {
	if dm.spUsed == nil {
		dm.spUsed = map[DMSpawn]int{}
	}
	least := math.MaxInt
	for _, p := range g.Spawns {
		least = min(least, dm.spUsed[p])
	}
	w := make([]float64, len(g.Spawns))
	total := 0.0
	for i, p := range g.Spawns {
		k := float64(dm.spUsed[p] - least)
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
	dm.spUsed[pick]++
	return pick
}

// dmEdge is where a player who left through zone z at x, z2 goes back: on
// its edge, on the line from its center through where they left.
func dmEdge(z PvPZone, x, z2 float64) (float64, float64) {
	dx, dz := x-z.X, z2-z.Z
	d := math.Hypot(dx, dz)
	if d < 1 {
		dx, dz, d = 1, 0, 1
	}
	r := max(z.Radius-2, 1)
	return z.X + dx/d*r, z.Z + dz/d*r
}

// dmNearest is the zone x, z is nearest to (by its buffered edge).
func dmNearest(zones []PvPZone, x, z float64) PvPZone {
	best, bestD := zones[0], math.Inf(1)
	for _, zn := range zones {
		d := math.Hypot(x-zn.X, z-zn.Z) - zn.Radius*(1+float64(zn.Buffer)/100)
		if d < bestD {
			best, bestD = zn, d
		}
	}
	return best
}

// dmReset ends the game (not an arena mode, or no arena to play) (dm
// locked). Flag poles still standing are the caller's to remove first
// (ctfRemovePoles).
func dmReset() {
	dm.group, dm.phase, dm.ends, dm.endNow = 0, "", time.Time{}, false
	clear(dm.players)
	clear(dm.score)
	dm.spUsed = nil
	dm.tick, dm.poles, dm.capture = time.Time{}, nil, ""
}

// runDM acts on a sync's events and players (state isn't locked). The lock
// order is dm, then placedState (the flag poles are placed objects).
func runDM(players map[string]Player, events []Event, now time.Time) {
	s := PvE()
	type send struct {
		guid string
		c    Command
	}
	var out []send
	var world []Command // flag poles to spawn or remove
	title := dmTitles[s.Mode]
	tell := func(g, text string, secs float64) {
		out = append(out, send{g, Command{Action: "message", Title: title, Text: text, Seconds: secs}})
	}
	dm.Lock()
	if dm.players == nil {
		dm.players, dm.score = map[string]*dmPlayer{}, map[string]*dmScore{}
	}
	arenas := dmArenas(s)
	live := dm.group != 0 || len(dm.players) > 0 || len(dm.poles) > 0
	if live && (dm.mode != s.Mode || !gameMode(s.Mode) || len(arenas) == 0) {
		// Off, nothing to play, or another game picked: this one ends (a
		// new one starts below, everyone joining afresh).
		world = append(world, ctfRemovePoles(now)...)
		dmReset()
	}
	dm.mode = s.Mode
	if !gameMode(s.Mode) || len(arenas) == 0 {
		dm.Unlock()
		keepPlacedWatched(nil)
		dmQueueWorld(world, now)
		return
	}
	g, ok := dmGroupOf(s, dm.group)
	if dm.group != 0 && (!ok || !slices.ContainsFunc(arenas, func(a PvPGroup) bool { return a.ID == dm.group })) {
		dm.group = 0 // its zones or spawn points were removed
	}
	give := func(guid string, p *dmPlayer) {
		if c := dmGive(p.slot); c != nil {
			out = append(out, send{guid, *c})
		}
		if s.Mode == pveCTF {
			// Their flag, to put on a pole (after the loadout, which
			// replaces everything they carry).
			out = append(out, send{guid, Command{Action: "spawn", Text: s.CTFFlag, Value: 1, Stat: "inventory"}})
		}
	}
	// putIn sends a player to a spawn point in the arena now.
	putIn := func(guid string, p *dmPlayer) {
		sp := dmSpawnAt(g)
		// Anywhere within dmSpawnSpread of it (evenly over the circle), so
		// players put in together don't land on one spot.
		r, a := dmSpawnSpread*math.Sqrt(rand.Float64()), 2*math.Pi*rand.Float64()
		x, z := max(sp.X+r*math.Cos(a), 1), max(sp.Z+r*math.Sin(a), 1)
		out = append(out, send{guid, Command{Action: "teleport", X: x, Z: z}})
		p.inAt, p.leftAt, p.landAt = time.Time{}, time.Time{}, now.Add(dmLandWait)
	}
	startMatch := func(next PvPGroup) {
		g, dm.group, dm.phase, dm.ends, dm.endNow = next, next.ID, "match", now.Add(time.Duration(s.DMMatchMins)*time.Minute), false
		clear(dm.score)
		dm.spUsed = nil // fresh counts for the new arena
		dm.tick, dm.capture = time.Time{}, ""
		if s.Mode == pveCTF {
			world = append(world, ctfRemovePoles(now)...)
			world = append(world, ctfStalePoles(next, now)...)
			for _, f := range next.Flags {
				world = append(world, Command{Action: "spawnAt", Text: ctfPoleClass, Value: 1, X: f.X, Z: f.Z})
				dm.poles = append(dm.poles, &ctfPole{x: f.X, z: f.Z, at: now})
			}
		}
		log.Printf("%s: match on in %s", strings.ToLower(title), next.Name)
		for guid, pl := range players {
			p := dm.players[guid]
			if p == nil {
				continue
			}
			tell(guid, "Match on: "+next.Name, 6)
			if !bool(pl.Alive) {
				continue // put in when they respawn
			}
			p.slot = dmRandomSlot()
			give(guid, p)
			putIn(guid, p)
		}
	}
	// Capture the flag: a flag on a pole ends the match.
	if s.Mode == pveCTF && dm.phase == "match" && dm.capture == "" {
		if who, pole, up := ctfCheck(players, now); up {
			if who != "" {
				name := players[who].Name
				dm.capture = "Winner: " + name + " raised the flag at " + pole
				sc := dm.score[who]
				if sc == nil {
					sc = &dmScore{}
					dm.score[who] = sc
				}
				sc.Name, sc.Flags, sc.first = name, sc.Flags+1, now
			} else {
				dm.capture = "Match over: a flag went up at " + pole + ", but nobody was near it"
			}
			dm.endNow = true
		}
	}
	// The match and the break.
	switch {
	case dm.group == 0:
		dm.players = map[string]*dmPlayer{} // everyone joins afresh
		startMatch(dmNext(s, arenas, 0))
	case dm.phase == "match" && (dm.endNow || !now.Before(dm.ends)):
		dm.winner = dm.capture
		if dm.winner == "" {
			dm.winner = dmResult(s.Mode)
		}
		log.Printf("%s: %s: %s", strings.ToLower(title), g.Name, dm.winner)
		for guid := range players {
			tell(guid, dm.winner, 10)
		}
		world = append(world, ctfRemovePoles(now)...) // the poles go with the match
		dm.phase, dm.ends, dm.endNow = "break", now.Add(time.Duration(s.DMBreakSecs)*time.Second), false
	case dm.phase == "break" && (dm.endNow || !now.Before(dm.ends)):
		startMatch(dmNext(s, arenas, dm.group))
	}
	// Kills, in this match (they win deathmatch; the other games count them).
	if dm.phase == "match" {
		for _, e := range events {
			if e.Type != "kill" || !pvp(e) {
				continue
			}
			k, v := guidOf(e.Killer), guidOf(e.Victim)
			if k == "" || v == "" {
				continue
			}
			ks, vs := dm.score[k], dm.score[v]
			if ks == nil {
				ks = &dmScore{}
				dm.score[k] = ks
			}
			if vs == nil {
				vs = &dmScore{}
				dm.score[v] = vs
			}
			ks.Name, vs.Name = e.KillerName, e.VictimName
			ks.Kills++
			vs.Deaths++
			if s.Mode == pveDM {
				ks.first = now
				tell(k, "Kills: "+strconv.Itoa(ks.Kills), 4)
			}
		}
	}
	// King of the hill: the time since the last sync counts for whoever is
	// on the hill now.
	dt := 0.0
	if !dm.tick.IsZero() && now.After(dm.tick) {
		dt = min(now.Sub(dm.tick), dmMaxTick).Seconds()
	}
	dm.tick = now
	zones := dmZonesOf(s, dm.group)
	// Players: joins, respawns, the teleport in, and leaving the arena.
	for guid := range dm.players {
		if _, on := players[guid]; !on {
			delete(dm.players, guid) // logged off: back is a fresh join
		}
	}
	for guid, pl := range players {
		alive := bool(pl.Alive)
		p := dm.players[guid]
		if p == nil {
			p = &dmPlayer{slot: dmRandomSlot(), dead: !alive}
			dm.players[guid] = p
			if alive {
				give(guid, p)
				p.inAt = now.Add(time.Duration(s.DMJoinSecs) * time.Second)
			}
			continue
		}
		if !alive {
			p.dead, p.inAt, p.leftAt = true, time.Time{}, time.Time{}
			continue
		}
		if p.dead {
			p.dead = false
			if loadoutItems(p.slot) == nil {
				p.slot = dmRandomSlot() // its slot was emptied
			}
			give(guid, p)
			p.inAt = now.Add(time.Duration(s.DMJoinSecs) * time.Second)
			continue
		}
		if !p.inAt.IsZero() {
			if !now.Before(p.inAt) {
				putIn(guid, p)
			}
			continue
		}
		if dm.phase != "match" || now.Before(p.landAt) || (pl.X <= 0 && pl.Z <= 0) {
			continue
		}
		in := zoneAt(zones, pl.X, pl.Z, true) != nil
		if s.Mode == pveKOTH {
			// The hill is free to leave: only the time on it counts.
			if in && dt > 0 {
				sc := dm.score[guid]
				if sc == nil {
					sc = &dmScore{}
					dm.score[guid] = sc
				}
				before := int(sc.Secs) / 60
				sc.Name, sc.first = pl.Name, now
				sc.Secs += dt
				if m := int(sc.Secs) / 60; m > before {
					tell(guid, "On the hill: "+dmClock(sc.Secs), 4)
				}
			}
			continue
		}
		if in {
			if !p.leftAt.IsZero() {
				p.leftAt = time.Time{}
				tell(guid, "Back in the arena", 4)
			}
			continue
		}
		if p.leftAt.IsZero() {
			zn := dmNearest(zones, pl.X, pl.Z)
			p.leftAt, p.exitX, p.exitZ, p.exitZn = now, pl.X, pl.Z, zn.ID
		}
		if now.Sub(p.leftAt) >= dmLeaveCountdown {
			i := slices.IndexFunc(zones, func(z PvPZone) bool { return z.ID == p.exitZn })
			if i < 0 {
				i = 0
			}
			x, z := dmEdge(zones[i], p.exitX, p.exitZ)
			out = append(out, send{guid, Command{Action: "teleport", X: x, Z: z}})
			p.leftAt, p.landAt = time.Time{}, now.Add(dmLandWait)
			tell(guid, "Returned to the arena", 4)
			continue
		}
		if now.Sub(p.warned) >= pveNoticeEvery {
			p.warned = now
			left := int(math.Ceil((dmLeaveCountdown - now.Sub(p.leftAt)).Seconds()))
			tell(guid, "Leaving the arena: back in "+strconv.Itoa(left)+" s or you're returned", 6)
		}
	}
	var watch []int
	for _, p := range dm.poles {
		if p.id != 0 {
			watch = append(watch, p.id)
		}
	}
	dm.Unlock()
	keepPlacedWatched(watch)
	dmQueueWorld(world, now)
	for _, x := range out {
		pveQueue(x.guid, x.c, now)
	}
}

// dmQueueWorld sends the flag poles' spawns and removals to the mod.
func dmQueueWorld(cs []Command, now time.Time) {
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
// (dm locked).
func ctfCheck(players map[string]Player, now time.Time) (who, pole string, up bool) {
	placed, _ := PlacedObjects(now)
	for i, p := range dm.poles {
		if p.id == 0 {
			for _, o := range placed {
				if strings.EqualFold(o.Type, ctfPoleClass) && !dm.stale[o.ID] && !ctfTaken(o.ID) && math.Hypot(o.X-p.x, o.Z-p.z) <= ctfPoleMatch {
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
		if !have || d.At.Before(p.at) || !ctfHasFlag(d.Items) {
			continue
		}
		best, bestD := "", ctfReach
		for g, pl := range players {
			if !bool(pl.Alive) || dm.players[g] == nil || (pl.X <= 0 && pl.Z <= 0) {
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
	return slices.ContainsFunc(dm.poles, func(p *ctfPole) bool { return p.id == id })
}

// ctfHasFlag says whether a flag is on a pole: a Flag_ item, or anything in
// the pole's flag slot, among what is on it.
func ctfHasFlag(items []Item) bool {
	for _, it := range items {
		if strings.HasPrefix(strings.ToLower(it.Type), "flag_") || strings.EqualFold(it.Slot, "Material_FPole_Flag") {
			return true
		}
		if ctfHasFlag(it.Attachments) {
			return true
		}
	}
	return false
}

// ctfRemovePoles is the removal of this match's flag poles; the ones the
// placed objects haven't shown yet are looked for there once more (dm
// locked).
func ctfRemovePoles(now time.Time) []Command {
	if len(dm.poles) == 0 {
		return nil
	}
	placed, _ := PlacedObjects(now)
	var out []Command
	for _, p := range dm.poles {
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
	dm.poles = nil
	return out
}

// ctfStalePoles is the removal of flag poles already standing at the
// arena's flag points (left from an earlier match, or from before ReCON
// restarted): they aren't the new match's, so their flags don't count (dm
// locked).
func ctfStalePoles(g PvPGroup, now time.Time) []Command {
	placed, _ := PlacedObjects(now)
	dm.stale = map[int]bool{}
	var out []Command
	for _, o := range placed {
		if !strings.EqualFold(o.Type, ctfPoleClass) || o.PID == "" {
			continue
		}
		for _, f := range g.Flags {
			if math.Hypot(o.X-f.X, o.Z-f.Z) <= ctfPoleMatch {
				dm.stale[o.ID] = true
				out = append(out, Command{Action: "removeEntity", Text: o.PID, Stat: o.Type})
				break
			}
		}
	}
	return out
}

// dmClock is seconds as m:ss.
func dmClock(secs float64) string {
	n := int(secs)
	return strconv.Itoa(n/60) + ":" + strconv.Itoa(n%60/10) + strconv.Itoa(n%10)
}

// dmResult is the match's winner when the time is up (dm locked).
// Deathmatch: the most kills, a tie to whoever got there first. King of the
// hill: the longest on the hill. Capture the flag: nobody put a flag up.
func dmResult(mode string) string {
	switch mode {
	case pveCTF:
		return "Match over: no flag went up"
	case pveKOTH:
		var best *dmScore
		for _, sc := range dm.score {
			if sc.Secs >= 1 && (best == nil || sc.Secs > best.Secs || (sc.Secs == best.Secs && sc.first.Before(best.first))) {
				best = sc
			}
		}
		if best == nil {
			return "Match over: nobody held the hill"
		}
		return "Winner: " + best.Name + " with " + dmClock(best.Secs) + " on the hill"
	}
	var best *dmScore
	for _, sc := range dm.score {
		if sc.Kills > 0 && (best == nil || sc.Kills > best.Kills || (sc.Kills == best.Kills && sc.first.Before(best.first))) {
			best = sc
		}
	}
	if best == nil {
		return "Match over: no kills"
	}
	k := " kills"
	if best.Kills == 1 {
		k = " kill"
	}
	return "Winner: " + best.Name + " with " + strconv.Itoa(best.Kills) + k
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
	dm.Lock()
	c := dmGive(slot)
	if c == nil {
		dm.Unlock()
		return 0, ErrNoDMSlot
	}
	if p := dm.players[guid]; p != nil {
		p.slot = slot
	}
	n := countItems(c.Items)
	dm.Unlock()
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
	Scores   []dmScore `json:"scores"`
	Winner   string    `json:"winner"` // the last match's result
	Loadouts []string  `json:"loadouts"`
	Error    string    `json:"error,omitempty"` // loadouts.json's trouble
}

// handleDM serves GET /api/mod/dm.
func handleDM(w http.ResponseWriter, r *http.Request) {
	s := PvE()
	dm.Lock()
	st := DMStatus{Group: dm.group, Phase: dm.phase, Winner: dm.winner, Scores: []dmScore{}}
	if gameMode(s.Mode) {
		st.Mode = s.Mode
	}
	if g, ok := dmGroupOf(s, dm.group); ok {
		st.Name = g.Name
	}
	if dm.group != 0 {
		st.Left = max(0, int(math.Ceil(time.Until(dm.ends).Seconds())))
	}
	for _, sc := range dm.score {
		st.Scores = append(st.Scores, *sc)
	}
	dm.Unlock()
	st.Loadouts = loadoutLabels()
	_, st.Error = loadoutList()
	sort.SliceStable(st.Scores, func(i, j int) bool {
		a, b := st.Scores[i], st.Scores[j]
		switch {
		case st.Mode == pveKOTH && a.Secs != b.Secs:
			return a.Secs > b.Secs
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

// handleDMNext serves POST /api/mod/dm/next: the match (or the break) ends
// at the next sync.
func handleDMNext(w http.ResponseWriter, r *http.Request) {
	dm.Lock()
	on := dm.group != 0
	if on {
		dm.endNow = true
	}
	dm.Unlock()
	if !on {
		fail(w, http.StatusConflict, "no match is on")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
