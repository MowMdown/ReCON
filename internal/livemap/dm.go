package livemap

// dm.go is deathmatch mode: timed matches, one arena at a time. Each of
// deathmatch's zone groups is an arena (its zones one play area) with its
// own spawn points; they take turns in list order or at random. A player who
// joins gets a random loadout from loadouts.json and, after the join
// delay, is put at a spawn point; a respawn gets their loadout again. One
// who leaves the arena has 10 seconds to walk back before they are put back
// on its edge. When the time is up the most kills wins, and after a break
// everyone moves to the next arena with a new random loadout.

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
	dmTitle            = "Deathmatch"
)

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
	Name   string `json:"name"`
	Kills  int    `json:"kills"`
	Deaths int    `json:"deaths"`
	first  time.Time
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
}

// dmArenas is every group that can be played: it has a zone and a spawn
// point, in list order.
func dmArenas(s PvESettings) []PvPGroup {
	var out []PvPGroup
	for _, g := range s.DMGroups {
		if len(g.Spawns) > 0 && slices.ContainsFunc(s.DMZones, func(z PvPZone) bool { return z.Group == g.ID }) {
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

// dmReset ends deathmatch (not the mode, or no arena to play) (dm locked).
func dmReset() {
	dm.group, dm.phase, dm.ends, dm.endNow = 0, "", time.Time{}, false
	clear(dm.players)
	clear(dm.score)
	dm.spUsed = nil
}

// runDM acts on a sync's events and players (state isn't locked).
func runDM(players map[string]Player, events []Event, now time.Time) {
	s := PvE()
	type send struct {
		guid string
		c    Command
	}
	var out []send
	tell := func(g, text string, secs float64) {
		out = append(out, send{g, Command{Action: "message", Title: dmTitle, Text: text, Seconds: secs}})
	}
	dm.Lock()
	if dm.players == nil {
		dm.players, dm.score = map[string]*dmPlayer{}, map[string]*dmScore{}
	}
	arenas := dmArenas(s)
	if s.Mode != pveDM || len(arenas) == 0 {
		if dm.group != 0 || len(dm.players) > 0 {
			dmReset()
		}
		dm.Unlock()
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
		log.Printf("deathmatch: match on in %s", next.Name)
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
	// The match and the break.
	switch {
	case dm.group == 0:
		dm.players = map[string]*dmPlayer{} // everyone joins afresh
		startMatch(dmNext(s, arenas, 0))
	case dm.phase == "match" && (dm.endNow || !now.Before(dm.ends)):
		dm.winner = dmResult()
		log.Printf("deathmatch: %s: %s", g.Name, dm.winner)
		for guid := range players {
			tell(guid, dm.winner, 10)
		}
		dm.phase, dm.ends, dm.endNow = "break", now.Add(time.Duration(s.DMBreakSecs)*time.Second), false
	case dm.phase == "break" && (dm.endNow || !now.Before(dm.ends)):
		startMatch(dmNext(s, arenas, dm.group))
	}
	// Kills, in this match.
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
			ks.first = now
			vs.Deaths++
			tell(k, "Kills: "+strconv.Itoa(ks.Kills), 4)
		}
	}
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
		if zoneAt(zones, pl.X, pl.Z, true) != nil {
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
	dm.Unlock()
	for _, x := range out {
		pveQueue(x.guid, x.c, now)
	}
}

// dmResult is the match's winner: the most kills, a tie to whoever got
// there first (dm locked).
func dmResult() string {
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

// DMOn says whether deathmatch mode is on.
func DMOn() bool { return PvE().Mode == pveDM }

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
