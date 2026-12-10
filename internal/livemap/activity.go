package livemap

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Player activity: where each player went (points) and what happened to
// them (events), kept for activityDays, for the Live Map's Activity tab and
// trail, and for spotting cheats. Recorded on every sync, whether or not
// anyone has the page open.
//
// A point is kept when a player moved activityStep meters or more, or
// activityEvery passed (activityIdle while they stand still). Events:
// join, leave, hurt (they were hit), hit (they hit a player), kill, death,
// raid (they broke into a base), admin (an admin's action on them), and
// the cheat flags teleport and speed. A flagged event has Flag set; Mods
// and Admins (staffRoles) are never flagged.

const activitySchema = `
CREATE TABLE IF NOT EXISTS activity_points (
	guid TEXT NOT NULL,
	at INTEGER NOT NULL,
	x REAL NOT NULL,
	z REAL NOT NULL,
	heading REAL NOT NULL,
	vehicle INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_activity_points ON activity_points(guid, at);
CREATE TABLE IF NOT EXISTS activity_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	guid TEXT NOT NULL,
	at INTEGER NOT NULL,
	kind TEXT NOT NULL,
	x REAL NOT NULL,
	z REAL NOT NULL,
	other_guid TEXT NOT NULL DEFAULT '',
	other_name TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL,
	flag INTEGER NOT NULL DEFAULT 0,
	detail TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_activity_events ON activity_events(guid, at);
CREATE INDEX IF NOT EXISTS idx_activity_events_at ON activity_events(at);`

const (
	activityStep  = 10.0 // meters
	activityEvery = 5 * time.Second
	activityIdle  = 30 * time.Second
	// A jump this far (meters) in one sync, on foot, is a possible teleport.
	teleportJump = 100.0
	// On foot faster than this (m/s) for speedSyncs syncs in a row is a
	// possible speed hack (a sprint is about 7 m/s).
	speedLimit = 15.0
	speedSyncs = 3
	// A kill or a hit from farther than this (meters) is flagged.
	longShot = 1000.0
)

// activityDays is how long points and events are kept (RECON_ACTIVITY_DAYS).
var activityDays = envInt("RECON_ACTIVITY_DAYS", 3)

// envInt is the environment variable name as a number over 0, or def.
func envInt(name string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && n > 0 {
		return n
	}
	return def
}

type actPoint struct {
	at      time.Time
	x, z, h float64
	alive   bool
	vehicle bool
}

var act struct {
	sync.Mutex
	saved  map[string]actPoint  // the last point kept, by GUID
	prev   map[string]actPoint  // where they were on the last sync
	fast   map[string]int       // syncs in a row over speedLimit
	online map[string]string    // who was online on the last sync (GUID -> name)
	tpAt   map[string]time.Time // when an admin last teleported them
	// dead: who died and hasn't been seen alive since; the first time they
	// are (still online, not having left) is their respawn.
	dead     map[string]bool
	prunedAt time.Time
}

func openActivity(d *sql.DB) error {
	_, err := d.Exec(activitySchema)
	return err
}

// ActEvent is one activity event as the pages get it.
type ActEvent struct {
	ID        int64          `json:"id"`
	At        time.Time      `json:"at"`
	Kind      string         `json:"kind"`
	X         float64        `json:"x"`
	Z         float64        `json:"z"`
	OtherGUID string         `json:"otherGuid,omitempty"`
	OtherName string         `json:"otherName,omitempty"`
	Text      string         `json:"text"`
	Flag      bool           `json:"flag,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
}

type actRow struct {
	guid string
	e    ActEvent
}

// recordActivity keeps the points and events one sync brings. players are
// the online ones by GUID, fresh says the mod has just connected (no
// joins or leaves are made up from that), done are the player commands
// that finished this sync.
func recordActivity(players map[string]Player, events []Event, done []CommandStatus, fresh bool, now time.Time) {
	if db == nil {
		return
	}
	staff := staffRoles(now)
	var points [][6]any
	var rows []actRow
	add := func(guid string, e ActEvent) {
		e.At = now
		if staff[guid] > 0 {
			e.Flag = false
		}
		rows = append(rows, actRow{guid, e})
	}

	act.Lock()
	if act.saved == nil || fresh {
		act.saved, act.prev, act.fast, act.dead = map[string]actPoint{}, map[string]actPoint{}, map[string]int{}, map[string]bool{}
		if act.tpAt == nil {
			act.tpAt = map[string]time.Time{}
		}
	}
	for _, c := range done {
		if c.Status == "done" && (c.Action == "teleport" || c.Action == "teleportTo") {
			act.tpAt[c.GUID] = now
		}
		// Only what an admin did is logged: PvE mode's popups and punishments
		// (By "PvE") are automatic, so they stay out of the log.
		if c.Status == "done" && c.GUID != "" && c.By == "" {
			if p, ok := players[c.GUID]; ok {
				add(c.GUID, ActEvent{Kind: "admin", X: p.X, Z: p.Z, Text: "Admin: " + adminActText(c.Command)})
			}
		}
	}
	// Joins and leaves.
	if act.online != nil && !fresh {
		for g, p := range players {
			if _, was := act.online[g]; !was {
				add(g, ActEvent{Kind: "join", X: p.X, Z: p.Z, Text: "Joined"})
			}
		}
		for g := range act.online {
			if _, is := players[g]; !is {
				last := act.prev[g]
				add(g, ActEvent{Kind: "leave", X: last.x, Z: last.z, Text: "Left"})
				delete(act.saved, g)
				delete(act.prev, g)
				delete(act.fast, g)
				delete(act.dead, g) // left while dead: their next start isn't a respawn
			}
		}
	}
	act.online = map[string]string{}
	died := map[string]bool{}
	if act.dead == nil {
		act.dead = map[string]bool{}
	}
	for _, e := range events {
		if e.Type == "kill" {
			died[guidOf(e.Victim)] = true
			act.dead[guidOf(e.Victim)] = true
		}
	}
	for g, p := range players {
		act.online[g] = p.Name
		inVeh := p.Vehicle != "" || p.VehicleID != 0
		cur := actPoint{at: now, x: p.X, z: p.Z, h: p.Heading, alive: bool(p.Alive), vehicle: inVeh}
		// The mod doesn't say when someone respawns: after a death, the first
		// time they're seen alive (without having left) is it.
		if act.dead[g] && cur.alive && !died[g] {
			add(g, ActEvent{Kind: "respawn", X: cur.x, Z: cur.z, Text: "Respawned"})
			delete(act.dead, g)
		}
		if prev, ok := act.prev[g]; ok && prev.alive && cur.alive && !died[g] && !inVeh && !prev.vehicle {
			dist := math.Hypot(cur.x-prev.x, cur.z-prev.z)
			dt := now.Sub(prev.at).Seconds()
			adminTP := now.Sub(act.tpAt[g]) < 15*time.Second
			switch {
			case dt <= 0 || dt > 10 || adminTP:
				act.fast[g] = 0
			case dist >= teleportJump:
				add(g, ActEvent{Kind: "teleport", X: cur.x, Z: cur.z, Text: "Possible Teleport - " + meters(dist), Flag: true,
					Detail: map[string]any{"fromX": prev.x, "fromZ": prev.z, "distance": dist}})
				act.fast[g] = 0
			case dist/dt > speedLimit:
				act.fast[g]++
				if act.fast[g] == speedSyncs {
					add(g, ActEvent{Kind: "speed", X: cur.x, Z: cur.z, Text: fmt.Sprintf("Possible Speed Hack - %.0f m/s", dist/dt), Flag: true,
						Detail: map[string]any{"speed": dist / dt}})
				}
			default:
				act.fast[g] = 0
			}
		}
		act.prev[g] = cur
		if !cur.alive {
			continue
		}
		last, ok := act.saved[g]
		moved := !ok || math.Hypot(cur.x-last.x, cur.z-last.z) >= activityStep
		wait := activityEvery
		if ok && !moved && math.Abs(cur.h-last.h) < 5 {
			wait = activityIdle
		}
		if moved || now.Sub(last.at) >= wait {
			act.saved[g] = cur
			veh := 0
			if inVeh {
				veh = 1
			}
			points = append(points, [6]any{g, now.UnixMilli(), cur.x, cur.z, cur.h, veh})
		}
	}
	prune := now.Sub(act.prunedAt) > time.Hour
	if prune {
		act.prunedAt = now
	}
	act.Unlock()

	for _, e := range events {
		rs := eventRows(e, now, staff)
		// A kill keeps where the killer stood (this sync), for the line
		// from them to it on the map.
		if k := guidOf(e.Killer); e.Type == "kill" && k != "" && k != guidOf(e.Victim) {
			if p, ok := players[k]; ok {
				for _, r := range rs {
					if r.e.Detail != nil {
						r.e.Detail["fromX"], r.e.Detail["fromZ"] = math.Round(p.X*10)/10, math.Round(p.Z*10)/10
					}
				}
			}
		}
		rows = append(rows, rs...)
	}
	// Every event sits on the trail: a point where each one happened.
	for _, r := range rows {
		if r.e.Kind != "leave" {
			points = append(points, [6]any{r.guid, now.UnixMilli(), r.e.X, r.e.Z, 0.0, 0})
		}
	}
	saveActivity(points, rows)
	if prune {
		pruneActivity(now)
	}
}

// eventRows turns a mod event into an event on each player's side.
func eventRows(e Event, now time.Time, staff map[string]int) []actRow {
	victim, killer := guidOf(e.Victim), guidOf(e.Killer)
	weapon := weaponName(e.Weapon)
	var out []actRow
	row := func(guid, kind, other, otherName, text string, flag bool, detail map[string]any) {
		if guid == "" {
			return
		}
		out = append(out, actRow{guid, ActEvent{At: now, Kind: kind, X: e.X, Z: e.Z, OtherGUID: other, OtherName: otherName,
			Text: text, Flag: flag && staff[guid] == 0 && staff[other] == 0, Detail: detail}})
	}
	switch e.Type {
	case "hit":
		// No health damage (would show "0 dmg"), or from infected: left out,
		// only a death by infected is logged.
		if e.Damage < 0.5 || strings.HasPrefix(strings.ToLower(e.Weapon), "zmb") {
			break
		}
		d := map[string]any{"zone": e.Zone, "ammo": e.Ammo, "damage": round1(e.Damage), "blood": math.Round(e.BloodLoss),
			"shock": round1(e.Shock), "health": round1(e.Health), "weapon": weapon, "distance": math.Round(e.Distance)}
		far := e.Distance > longShot
		bits := []string{}
		if weapon != "" {
			bits = append(bits, weapon)
		}
		if e.Zone != "" && e.Health <= 0 { // the body part only on the fatal hit
			bits = append(bits, e.Zone)
		}
		bits = append(bits, fmt.Sprintf("%.0f dmg", e.Damage))
		if killer != "" {
			bits = append(bits, meters(e.Distance))
		}
		tail := " - " + strings.Join(bits, " - ")
		if killer != "" {
			row(victim, "hurt", killer, e.KillerName, "Hit By "+e.KillerName+tail, far, d)
			row(killer, "hit", victim, e.VictimName, "Hit "+e.VictimName+tail, far, d)
		} else {
			row(victim, "hurt", "", "", "Hurt"+tail, false, d)
		}
	case "kill":
		d := map[string]any{"weapon": weapon, "cause": e.Cause, "distance": math.Round(e.Distance)}
		far := e.Distance > longShot
		switch {
		case killer != "" && killer != victim:
			tail := ""
			if weapon != "" {
				tail += " - " + weapon
			}
			tail += " - " + meters(e.Distance)
			if far {
				tail += " (Possible Hack)"
			}
			row(victim, "death", killer, e.KillerName, "Killed By "+e.KillerName+tail, far, d)
			row(killer, "kill", victim, e.VictimName, "Killed "+e.VictimName+tail, far, d)
		default:
			why := causeText[e.Cause]
			if why == "" {
				why = "Died"
			} else {
				why = "Died: " + why
			}
			row(victim, "death", "", "", why, false, d)
		}
	case "raid":
		name := e.ObjectName
		if name == "" {
			name = e.Object
		}
		text := "Raided: " + name + " (" + e.How + ")"
		row(killer, "raid", "", "", text, false, map[string]any{"object": e.Object, "part": e.Part, "how": e.How, "weapon": weapon, "told": len(e.Told)})
	}
	return out
}

var causeText = map[string]string{"suicide": "Suicide", "admin": "Admin", "vehicle": "Vehicle", "infected": "Infected", "animal": "Animal",
	"explosion": "Explosion", "trap": "Trap", "fall": "Fall", "fire": "Fire", "drowned": "Drowned", "bleeding": "Bled Out",
	"dehydration": "Thirst", "starvation": "Starved", "cold": "Cold", "illness": "Illness"}

// adminActText is an admin action as the log shows it after "Admin: ": the
// item's name on a spawn or equip ("Spawn M4-A1 ×5").
func adminActText(c Command) string {
	switch c.Action {
	case "spawn", "equip":
		if c.Text != "" {
			t := "Spawn "
			if c.Action == "equip" {
				t = "Equip "
			}
			t += weaponName(c.Text)
			if c.Action == "spawn" && c.Value > 1 {
				t += fmt.Sprintf(" ×%.0f", c.Value)
			}
			return t
		}
	}
	if t := adminNotice(c); t != "" {
		return t
	}
	return c.Action
}

func meters(d float64) string {
	if d >= 1000 {
		return fmt.Sprintf("%.1f km", d/1000)
	}
	return fmt.Sprintf("%.0f m", d)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// weaponName is a class's display name from the catalog, else the class.
func weaponName(class string) string {
	if class == "" {
		return ""
	}
	state.Lock()
	it, ok := state.catalogTypes[class]
	state.Unlock()
	if ok {
		return itemName(it)
	}
	return class
}

func saveActivity(points [][6]any, rows []actRow) {
	if len(points) == 0 && len(rows) == 0 {
		return
	}
	tx, err := db.Begin()
	if err != nil {
		log.Printf("recon-mod: saving activity: %v", err)
		return
	}
	defer tx.Rollback()
	for _, p := range points {
		if _, err := tx.Exec(`INSERT INTO activity_points (guid, at, x, z, heading, vehicle) VALUES (?, ?, ?, ?, ?, ?)`, p[:]...); err != nil {
			log.Printf("recon-mod: saving activity: %v", err)
			return
		}
	}
	for _, r := range rows {
		detail := []byte("{}")
		if r.e.Detail != nil {
			detail, _ = json.Marshal(r.e.Detail)
		}
		if _, err := tx.Exec(`INSERT INTO activity_events (guid, at, kind, x, z, other_guid, other_name, text, flag, detail) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.guid, r.e.At.UnixMilli(), r.e.Kind, r.e.X, r.e.Z, r.e.OtherGUID, r.e.OtherName, r.e.Text, r.e.Flag, string(detail)); err != nil {
			log.Printf("recon-mod: saving activity: %v", err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("recon-mod: saving activity: %v", err)
	}
}

func pruneActivity(now time.Time) {
	before := now.Add(-time.Duration(activityDays) * 24 * time.Hour).UnixMilli()
	for _, t := range []string{"activity_points", "activity_events"} {
		if _, err := db.Exec(`DELETE FROM `+t+` WHERE at < ?`, before); err != nil {
			log.Printf("recon-mod: trimming %s: %v", t, err)
		}
	}
}

// ActStats sums up a player's activity in a window, for spotting cheats.
type ActStats struct {
	Kills       int     `json:"kills"`
	Deaths      int     `json:"deaths"`
	HitsDealt   int     `json:"hitsDealt"`
	Headshots   int     `json:"headshots"`
	HitsTaken   int     `json:"hitsTaken"`
	DamageDealt float64 `json:"damageDealt"`
	LongestKill float64 `json:"longestKill"`
	LongestHit  float64 `json:"longestHit"`
	Covered     float64 `json:"covered"` // meters
	Flags       int     `json:"flags"`
	Raids       int     `json:"raids"`
}

// Activity is a player's points ([unix ms, x, z, heading, in a vehicle]),
// events (oldest first) and stats since since.
type Activity struct {
	Points [][5]float64 `json:"points"`
	Events []ActEvent   `json:"events"`
	Stats  ActStats     `json:"stats"`
	Days   int          `json:"days"`
}

func activityOf(guid string, since time.Time) (Activity, error) {
	a := Activity{Points: [][5]float64{}, Events: []ActEvent{}, Days: activityDays}
	guid = strings.ToLower(guid)
	rows, err := db.Query(`SELECT at, x, z, heading, vehicle FROM activity_points WHERE guid = ? AND at >= ? ORDER BY at`, guid, since.UnixMilli())
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var at int64
		var x, z, h float64
		var v int
		if err := rows.Scan(&at, &x, &z, &h, &v); err != nil {
			rows.Close()
			return a, err
		}
		if n := len(a.Points); n > 0 {
			l := a.Points[n-1]
			if d := math.Hypot(x-l[1], z-l[2]); d < teleportJump {
				a.Stats.Covered += d
			}
		}
		a.Points = append(a.Points, [5]float64{float64(at), x, z, h, float64(v)})
	}
	rows.Close()
	rows, err = db.Query(`SELECT id, at, kind, x, z, other_guid, other_name, text, flag, detail FROM activity_events WHERE guid = ? AND at >= ? ORDER BY at, id`, guid, since.UnixMilli())
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var e ActEvent
		var at int64
		var detail string
		if err := rows.Scan(&e.ID, &at, &e.Kind, &e.X, &e.Z, &e.OtherGUID, &e.OtherName, &e.Text, &e.Flag, &detail); err != nil {
			return a, err
		}
		e.At = time.UnixMilli(at)
		json.Unmarshal([]byte(detail), &e.Detail)
		dist, _ := e.Detail["distance"].(float64)
		switch e.Kind {
		case "kill":
			a.Stats.Kills++
			a.Stats.LongestKill = math.Max(a.Stats.LongestKill, dist)
		case "death":
			a.Stats.Deaths++
		case "hit":
			a.Stats.HitsDealt++
			if z, _ := e.Detail["zone"].(string); strings.EqualFold(z, "Head") {
				a.Stats.Headshots++
			}
			dmg, _ := e.Detail["damage"].(float64)
			a.Stats.DamageDealt += dmg
			a.Stats.LongestHit = math.Max(a.Stats.LongestHit, dist)
		case "hurt":
			a.Stats.HitsTaken++
		case "raid":
			a.Stats.Raids++
		}
		if e.Flag {
			a.Stats.Flags++
		}
		a.Events = append(a.Events, e)
	}
	a.Stats.Covered = math.Round(a.Stats.Covered)
	a.Stats.DamageDealt = round1(a.Stats.DamageDealt)
	return a, rows.Err()
}

// handleModActivity serves GET /api/mod/players/{guid}/activity?hours=:
// their trail, events and stats (hours up to the days kept; 24 by default).
func handleModActivity(w http.ResponseWriter, r *http.Request) {
	if db == nil {
		fail(w, http.StatusServiceUnavailable, "no database")
		return
	}
	hours, err := strconv.Atoi(r.URL.Query().Get("hours"))
	if err != nil || hours <= 0 {
		hours = 24
	}
	if hours > activityDays*24 {
		hours = activityDays * 24
	}
	a, err := activityOf(r.PathValue("guid"), time.Now().Add(-time.Duration(hours)*time.Hour))
	if err != nil {
		log.Printf("recon-mod: reading activity: %v", err)
		fail(w, http.StatusInternalServerError, "couldn't read the activity")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "activity": a})
}
