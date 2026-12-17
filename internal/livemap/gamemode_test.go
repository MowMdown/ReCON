package livemap

import (
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// pveSetup turns PvE mode on with s, and off again after the test.
func pveSetup(t *testing.T, s PvESettings) {
	t.Helper()
	setup(t)
	reset := func() {
		pve.Lock()
		pve.s, pve.warned, pve.cut, pve.comp, pve.ruin, pve.inZone, pve.noticeAt, pve.hitBy, pve.kick, pve.ban = PvESettings{}, nil, nil, nil, nil, nil, nil, nil, nil, nil
		pve.Unlock()
	}
	reset()
	t.Cleanup(reset)
	if s.Mode == "" {
		s.Mode = pveStrict
	}
	if err := checkPvE(&s); err != nil {
		t.Fatal(err)
	}
	if err := setPvE(s); err != nil {
		t.Fatal(err)
	}
}

// pveDid is what PvE mode queued for steamID since the last call, as
// "action text" (stat for set), oldest first.
func pveDid(steamID string, seen map[int]bool) []string {
	var out []string
	cs := Commands(guid(steamID))
	for i := len(cs) - 1; i >= 0; i-- {
		c := cs[i]
		if c.By != "PvE" || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		arg := c.Text
		if c.Action == "set" {
			arg = c.Stat
		}
		out = append(out, c.Action+" "+arg)
	}
	return out
}

func hit(by, on string, health float64) Event {
	return Event{Type: "hit", Killer: by, Victim: on, Health: health, Damage: 10}
}

func TestPvEHitsWarnAndCut(t *testing.T) {
	pveSetup(t, PvESettings{HitWarnings: true, Bleed: true})
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true}
	b := PlayerState{SteamID: steamB, Name: "B", Alive: true}
	seen := map[int]bool{}
	step := func(at time.Duration, events ...Event) []string {
		req := syncReq(a, b)
		req.Events = events
		if _, err := Sync(req, now.Add(at)); err != nil {
			t.Fatal(err)
		}
		return pveDid(steamA, seen)
	}
	msg := "message No Killing Allowed"
	if got := step(0, hit(steamA, steamB, 80)); !slices.Equal(got, []string{msg, "curse bleed"}) {
		t.Fatalf("first hit: %v", got)
	}
	if got := step(500*time.Millisecond, hit(steamA, steamB, 70)); len(got) != 0 {
		t.Fatalf("a hit within the second: %v", got)
	}
	if got := step(time.Second, hit(steamA, steamB, 60)); !slices.Equal(got, []string{"curse bleed"}) {
		t.Fatalf("a second later: %v", got)
	}
	if got := step(5*time.Second, hit(steamA, steamB, 50)); !slices.Equal(got, []string{msg, "curse bleed"}) {
		t.Fatalf("the next round: %v", got)
	}
	// Not PvP: an infected, themselves, an admin.
	if got := step(20*time.Second, hit("", steamA, 50), hit(steamA, steamA, 50), Event{Type: "hit", Killer: steamA, Victim: steamB, Cause: "admin"}); len(got) != 0 {
		t.Fatalf("not PvP: %v", got)
	}
	// A killing hit cuts but doesn't warn.
	if got := step(30*time.Second, hit(steamA, steamB, 0)); !slices.Equal(got, []string{"curse bleed"}) {
		t.Fatalf("a killing hit: %v", got)
	}
}

func TestPvEPunishes(t *testing.T) {
	pveSetup(t, PvESettings{Punish: []string{"drain"}, Always: "punish"})
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true}
	b := PlayerState{SteamID: steamB, Name: "B", Alive: false}
	seen := map[int]bool{}
	req := syncReq(a, b)
	req.Events = []Event{{Type: "kill", Killer: steamA, Victim: steamB, Cause: "player"}}
	Sync(req, now)
	want := []string{"message Stats Drained", "set blood", "set water", "set energy"}
	if got := pveDid(steamA, seen); !slices.Equal(got, want) {
		t.Fatalf("drain: %v", got)
	}
	// Each death punishes again; a dead killer is skipped.
	a.Alive = false
	req = syncReq(a, b)
	req.Events = []Event{{Type: "kill", Killer: steamA, Victim: steamB, Cause: "player"}}
	Sync(req, now.Add(time.Second))
	if got := pveDid(steamA, seen); len(got) != 0 {
		t.Fatalf("a dead killer: %v", got)
	}
	// A ban reaches them anyway, with the default reason.
	banned := make(chan string, 1)
	pve.Lock()
	pve.s.Punish, pve.s.Always, pve.s.BanMinutes = nil, "ban", 60
	pve.ban = func(g, name string, minutes int, reason string) error {
		banned <- g + " " + name + " " + reason
		if minutes != 60 {
			t.Errorf("banned for %d minutes", minutes)
		}
		return nil
	}
	pve.Unlock()
	req = syncReq(a, b)
	req.Events = []Event{{Type: "kill", Killer: steamA, KillerName: "A", Victim: steamB, Cause: "player"}}
	Sync(req, now.Add(2*time.Second))
	select {
	case got := <-banned:
		if got != guid(steamA)+" A "+pveDefaultReason {
			t.Errorf("ban %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no ban")
	}
	// On Kill punish picks one of the checked punishments (here drain).
	kicked := make(chan string, 1)
	pve.Lock()
	pve.s.Punish, pve.s.Always = []string{"drain"}, "punish"
	pve.kick = func(g, reason string) error { kicked <- g; return nil }
	pve.Unlock()
	a.Alive = true
	req = syncReq(a, b)
	req.Events = []Event{{Type: "kill", Killer: steamA, Victim: steamB, Cause: "player"}}
	Sync(req, now.Add(3*time.Second))
	if got := pveDid(steamA, seen); !slices.Equal(got, []string{"message Stats Drained", "set blood", "set water", "set energy"}) {
		t.Errorf("drain: %v", got)
	}
	// On Kill kick is its own choice: no punishment, just the kick.
	pve.Lock()
	pve.s.Always = "kick"
	pve.Unlock()
	a.Alive = true
	req = syncReq(a, b)
	req.Events = []Event{{Type: "kill", Killer: steamA, Victim: steamB, Cause: "player"}}
	Sync(req, now.Add(4*time.Second))
	if got := pveDid(steamA, seen); len(got) != 0 {
		t.Errorf("kick alone did %v", got)
	}
	select {
	case <-kicked:
	case <-time.After(2 * time.Second):
		t.Fatal("no kick")
	}
}

func TestPvERuin(t *testing.T) {
	pveSetup(t, PvESettings{Punish: []string{"ruin"}, Always: "punish"})
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true}
	seen := map[int]bool{}
	req := syncReq(a)
	req.Events = []Event{{Type: "kill", Killer: steamA, Victim: steamB, Cause: "player"}}
	reply, _ := Sync(req, now)
	pveDid(steamA, seen) // the message
	reply, _ = Sync(syncReq(a), now.Add(time.Second))
	if !slices.Contains(reply.Watch, steamA) {
		t.Fatalf("their inventory wasn't asked for: %v", reply.Watch)
	}
	a.Inv, a.Inventory = true, []Item{{ID: 7, Type: "PlateCarrierVest", Cargo: []Item{{ID: 8}}, Attachments: []Item{{ID: 9}}}, {ID: 3, Slot: "Hands"}}
	Sync(syncReq(a), now.Add(2*time.Second))
	got := pveDid(steamA, seen)
	slices.Sort(got)
	if !slices.Equal(got, []string{"condition 3", "condition 7", "condition 8", "condition 9"}) {
		t.Fatalf("ruined %v", got)
	}
}

func TestPvERespawnTeleport(t *testing.T) {
	pveSetup(t, PvESettings{Teleport: true})
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true}
	b := PlayerState{SteamID: steamB, Name: "B", Alive: false}
	seen := map[int]bool{}
	req := syncReq(a, b)
	req.Events = []Event{{Type: "kill", Killer: steamA, Victim: steamB, Cause: "player", X: 100, Y: 5, Z: 200, SaveID: "s1"}}
	Sync(req, now)
	Sync(syncReq(a, b), now.Add(time.Second))
	if got := pveDid(steamB, seen); len(got) != 0 {
		t.Fatalf("while dead: %v", got)
	}
	b.Alive = true // respawned
	Sync(syncReq(a, b), now.Add(3*time.Second))
	if got := pveDid(steamB, seen); !slices.Equal(got, []string{"message Returning you in 5..."}) {
		t.Fatalf("on respawn: %v", got)
	}
	Sync(syncReq(a, b), now.Add(5*time.Second))
	if got := pveDid(steamB, seen); len(got) != 0 {
		t.Fatalf("before the countdown ends: %v", got)
	}
	Sync(syncReq(a, b), now.Add(8*time.Second))
	if got := pveDid(steamB, seen); !slices.Equal(got, []string{"teleport "}) {
		t.Fatalf("after the countdown: %v", got)
	}
	for _, c := range Commands(guid(steamB)) {
		if c.Action == "teleport" && (c.X != 100 || c.Y != 5 || c.Z != 200) {
			t.Errorf("teleported to %v %v %v", c.X, c.Y, c.Z)
		}
		if c.Action == "deathSave" || c.Action == "restoreDeath" {
			t.Errorf("their gear was touched: %s", c.Action)
		}
	}
}

func TestPvESettingsChecked(t *testing.T) {
	for _, s := range []PvESettings{{Punish: []string{"explode"}}, {BanMinutes: -1}, {BanMinutes: pveMaxBanMinutes + 1}} {
		if checkPvE(&s) == nil {
			t.Errorf("%+v passed", s)
		}
	}
	// Freeze, kick and ban checked in the old list become Always: the strongest.
	s := PvESettings{Punish: []string{"kick", "kill", "kill", "ban", "freeze"}, Reason: "  no  "}
	if err := checkPvE(&s); err != nil || !slices.Equal(s.Punish, []string{"kill"}) || s.Always != "ban" || s.Reason != "no" {
		t.Errorf("%+v, %v", s, err)
	}
	// On Kill punish is accepted.
	s = PvESettings{Punish: []string{"drain"}, Always: "punish"}
	if err := checkPvE(&s); err != nil || !slices.Equal(s.Punish, []string{"drain"}) || s.Always != "punish" {
		t.Errorf("punish: %+v, %v", s, err)
	}
	// With On Kill punish, old freeze, kick and ban entries are dropped and
	// On Kill stays.
	s = PvESettings{Punish: []string{"freeze", "drain", "ban", "kick"}, Always: "punish"}
	if err := checkPvE(&s); err != nil || !slices.Equal(s.Punish, []string{"drain"}) || s.Always != "punish" {
		t.Errorf("punish with old entries: %+v, %v", s, err)
	}
}

func TestPvEMixedZones(t *testing.T) {
	zone := PvPZone{Name: "Tisy", X: 1000, Z: 1000, Radius: 100, Buffer: 50}
	pveSetup(t, PvESettings{Mode: pveMixed, Zones: []PvPZone{zone}, Bleed: true})
	now := time.Now()
	seen := map[int]bool{}
	cut := func(at time.Duration, ax, vx float64) []string {
		a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: ax, Z: 1000}
		b := PlayerState{SteamID: steamB, Name: "B", Alive: true, X: vx, Z: 1000}
		req := syncReq(a, b)
		e := hit(steamA, steamB, 50)
		e.X, e.Z = vx, 1000
		req.Events = []Event{e}
		Sync(req, now.Add(at))
		return pveDid(steamA, seen)
	}
	if got := cut(0, 1000, 1050); len(got) != 0 {
		t.Errorf("both in the zone: %v", got)
	}
	if got := cut(2*time.Second, 1140, 1000); len(got) != 0 {
		t.Errorf("the attacker in the buffer (140 m of 150): %v", got)
	}
	if got := cut(4*time.Second, 1200, 1000); !slices.Equal(got, []string{"curse bleed"}) {
		t.Errorf("the attacker outside: %v", got)
	}
	if got := cut(6*time.Second, 1000, 1200); !slices.Equal(got, []string{"curse bleed"}) {
		t.Errorf("the victim outside: %v", got)
	}
	// PvE mode ignores the zones.
	pve.Lock()
	pve.s.Mode = pveStrict
	pve.Unlock()
	if got := cut(8*time.Second, 1000, 1050); !slices.Equal(got, []string{"curse bleed"}) {
		t.Errorf("PvE mode in a zone: %v", got)
	}
}

func TestPvEZoneNotices(t *testing.T) {
	pveSetup(t, PvESettings{Mode: pveMixed, Zones: []PvPZone{{Name: "Tisy", X: 1000, Z: 1000, Radius: 100, Buffer: 100}}, ZoneNotices: true})
	now := time.Now()
	seen := map[int]bool{}
	at := func(sec int, x float64) []string {
		Sync(syncReq(PlayerState{SteamID: steamA, Name: "A", Alive: true, X: x, Z: 1000}), now.Add(time.Duration(sec)*time.Second))
		return pveDid(steamA, seen)
	}
	in, out := []string{"message Entering PvP Zone"}, []string{"message Leaving PvP Zone"}
	if got := at(0, 1500); len(got) != 0 {
		t.Fatalf("outside: %v", got)
	}
	if got := at(1, 1150); len(got) != 0 {
		t.Fatalf("in the buffer only: %v", got)
	}
	if got := at(2, 1050); !slices.Equal(got, in) {
		t.Fatalf("entering the zone: %v", got)
	}
	// Back and forth over the zone's edge, inside the buffer: nothing.
	for i, x := range []float64{1150, 1050, 1190, 1099} {
		if got := at(3+i, x); len(got) != 0 {
			t.Fatalf("walking the edge (%v): %v", x, got)
		}
	}
	if got := at(8, 1250); !slices.Equal(got, out) {
		t.Fatalf("leaving the buffer: %v", got)
	}
	if got := at(9, 1150); len(got) != 0 {
		t.Fatalf("back in the buffer only: %v", got)
	}
}

func TestPvEZoneNoticesWaitWithoutBuffer(t *testing.T) {
	pveSetup(t, PvESettings{Mode: pveMixed, Zones: []PvPZone{{Name: "Tisy", X: 1000, Z: 1000, Radius: 100}}, ZoneNotices: true})
	now := time.Now()
	seen := map[int]bool{}
	at := func(sec int, x float64) []string {
		Sync(syncReq(PlayerState{SteamID: steamA, Name: "A", Alive: true, X: x, Z: 1000}), now.Add(time.Duration(sec)*time.Second))
		return pveDid(steamA, seen)
	}
	if got := at(0, 1050); !slices.Equal(got, []string{"message Entering PvP Zone"}) {
		t.Fatalf("entering: %v", got)
	}
	if got := at(1, 1150); len(got) != 0 {
		t.Fatalf("out within the wait: %v", got)
	}
	if got := at(2, 1050); len(got) != 0 {
		t.Fatalf("in again within the wait: %v", got)
	}
	if got := at(5, 1150); len(got) != 0 {
		t.Fatalf("out again within the wait: %v", got)
	}
	if got := at(10, 1150); !slices.Equal(got, []string{"message Leaving PvP Zone"}) {
		t.Fatalf("still out once the wait is over: %v", got)
	}
}

func TestPvEZoneNoticesTouchingZonesAreOne(t *testing.T) {
	// A and B touch (100 + 100 = 200 m apart); C stands apart.
	zones := []PvPZone{{ID: 1, Name: "A", X: 1000, Z: 1000, Radius: 100}, {ID: 2, Name: "B", X: 1200, Z: 1000, Radius: 100}, {ID: 3, Name: "C", X: 1600, Z: 1000, Radius: 100}}
	if g := zoneGroups(zones); g[1] != 1 || g[2] != 1 || g[3] != 3 {
		t.Fatalf("groups %v", g)
	}
	for i := range zones {
		zones[i].Buffer = 10
	}
	pveSetup(t, PvESettings{Mode: pveMixed, Zones: zones, ZoneNotices: true})
	now := time.Now()
	seen := map[int]bool{}
	at := func(sec int, x float64) []string {
		Sync(syncReq(PlayerState{SteamID: steamA, Name: "A", Alive: true, X: x, Z: 1000}), now.Add(time.Duration(sec)*time.Second))
		return pveDid(steamA, seen)
	}
	in, out := []string{"message Entering PvP Zone"}, []string{"message Leaving PvP Zone"}
	if got := at(0, 1000); !slices.Equal(got, in) {
		t.Fatalf("into A: %v", got)
	}
	if got := at(1, 1250); len(got) != 0 {
		t.Fatalf("from A into B, which touches it: %v", got)
	}
	if got := at(2, 1350); !slices.Equal(got, out) {
		t.Fatalf("out of B's buffer: %v", got)
	}
	if got := at(3, 1550); !slices.Equal(got, in) {
		t.Fatalf("into C, apart: %v", got)
	}
}

func TestPvEZonesChecked(t *testing.T) {
	for _, s := range []PvESettings{{Mode: "pvp"}, {Always: "kill"}, {Zones: []PvPZone{{X: 5, Z: 5, Radius: 50, Buffer: 101}}}, {Zones: []PvPZone{{X: 0, Z: 5, Radius: 50}}}, {Zones: []PvPZone{{X: 5, Z: 5, Radius: 5}}}} {
		if checkPvE(&s) == nil {
			t.Errorf("%+v passed", s)
		}
	}
	s := PvESettings{Zones: []PvPZone{{ID: 4, X: 5, Z: 5, Radius: 50}, {Name: " Tisy ", X: 5, Z: 5, Radius: 50}}}
	if err := checkPvE(&s); err != nil || s.Mode != pveOff || s.Zones[1].ID != 5 || s.Zones[0].Name != "Zone 4" || s.Zones[1].Name != "Tisy" {
		t.Errorf("%+v, %v", s, err)
	}
	// New groups get IDs and names; a zone in a removed group has none.
	s = PvESettings{Groups: []PvPGroup{{ID: 2, Name: "North"}, {Name: " "}}, Zones: []PvPZone{{X: 5, Z: 5, Radius: 50, Group: 2}, {X: 5, Z: 5, Radius: 50, Group: 9}}}
	if err := checkPvE(&s); err != nil || s.Groups[1].ID != 3 || s.Groups[1].Name != "Group 3" || s.Zones[0].Group != 2 || s.Zones[1].Group != 0 {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestPvELoadsTheOldOnSwitch(t *testing.T) {
	setup(t)
	openTestDB(t)
	if err := openMapState(db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pve.Lock(); pve.s = PvESettings{}; pve.Unlock() })
	if _, err := db.Exec(`INSERT INTO live_map_state (key, value) VALUES ('pve', '{"on":true,"punish":["warn","kill"]}')`); err != nil {
		t.Fatal(err)
	}
	loadPvE()
	if s := PvE(); s.Mode != pveStrict || !slices.Equal(s.Punish, []string{"kill"}) {
		t.Errorf("loaded %+v", s)
	}
}

func TestPvEMixedWithoutZonesIsStrict(t *testing.T) {
	pveSetup(t, PvESettings{Mode: pveMixed, Bleed: true, ZoneNotices: true})
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: 1000, Z: 1000}
	b := PlayerState{SteamID: steamB, Name: "B", Alive: true, X: 1000, Z: 1000}
	req := syncReq(a, b)
	e := hit(steamA, steamB, 50)
	e.X, e.Z = 1000, 1000
	req.Events = []Event{e}
	Sync(req, time.Now())
	if got := pveDid(steamA, map[int]bool{}); !slices.Equal(got, []string{"curse bleed"}) {
		t.Errorf("no zones drawn: %v, want the strict rules", got)
	}
}

func TestPvPRule(t *testing.T) {
	zones := []PvPZone{{X: 0, Z: 0, Radius: 100}}
	in := Player{PlayerState: PlayerState{X: 10, Z: 10}}
	out := Player{PlayerState: PlayerState{X: 500, Z: 500}}
	inside := Event{X: 10, Z: 10}
	outside := Event{X: 500, Z: 500}
	// Strict (and the default): both players must be in a zone.
	for _, rule := range []string{"", pvpStrict} {
		s := PvESettings{Zones: zones, PvPRule: rule}
		if !pvpAllowed(s, in, inside) || pvpAllowed(s, out, inside) || pvpAllowed(s, in, outside) {
			t.Errorf("rule %q: want PvP only when both are in a zone", rule)
		}
	}
	// Relaxed: only the victim has to be in a zone.
	s := PvESettings{Zones: zones, PvPRule: pvpRelaxed}
	if !pvpAllowed(s, out, inside) || !pvpAllowed(s, in, inside) || pvpAllowed(s, in, outside) {
		t.Error("relaxed: want PvP when the victim is in a zone")
	}
}

func TestPvPRelaxedFightBack(t *testing.T) {
	pveSetup(t, PvESettings{Mode: pveMixed, PvPRule: pvpRelaxed, HitWarnings: true, Bleed: true,
		Zones: []PvPZone{{ID: 1, X: 1000, Z: 1000, Radius: 100}}})
	now := time.Now()
	in := PlayerState{SteamID: steamA, Name: "In", Alive: true, X: 1000, Z: 1000}
	out := PlayerState{SteamID: steamB, Name: "Out", Alive: true, X: 1500, Z: 1500}
	third := PlayerState{SteamID: steamC, Name: "Third", Alive: true, X: 1600, Z: 1600}
	seen := map[int]bool{}
	step := func(at time.Duration, e Event) []string {
		t.Helper()
		req := syncReq(in, out, third)
		req.Events = []Event{e}
		if _, err := Sync(req, now.Add(at)); err != nil {
			t.Fatal(err)
		}
		return pveDid(steamA, seen)
	}
	hitAt := func(by, on string, x, z float64) Event {
		e := hit(by, on, 80)
		e.X, e.Z = x, z
		return e
	}
	// Before anyone hits them, In hitting Out (outside the zone) is PvE.
	if got := step(0, hitAt(steamA, steamB, 1500, 1500)); len(got) == 0 {
		t.Fatal("a first hit on a player outside wasn't warned")
	}
	// Out hits In (inside: allowed), then In fights back at Out: unpunished.
	step(10*time.Second, hitAt(steamB, steamA, 1000, 1000))
	if got := step(11*time.Second, hitAt(steamA, steamB, 1500, 1500)); len(got) != 0 {
		t.Fatalf("fighting back: %v", got)
	}
	// Only at that player: hitting a third player outside is still PvE.
	if got := step(20*time.Second, hitAt(steamA, steamC, 1600, 1600)); len(got) == 0 {
		t.Fatal("hitting someone who didn't attack wasn't warned")
	}
	// Only from inside a zone.
	in.X, in.Z = 1400, 1400
	if got := step(30*time.Second, hitAt(steamA, steamB, 1500, 1500)); len(got) == 0 {
		t.Fatal("fighting back from outside the zone wasn't warned")
	}
	// And only for a while after their hit.
	in.X, in.Z = 1000, 1000
	if got := step(10*time.Second+pveFightBackFor+time.Second, hitAt(steamA, steamB, 1500, 1500)); len(got) == 0 {
		t.Fatal("fighting back long after wasn't warned")
	}
}

// gmSetup turns deathmatch on with two arenas (Desert, then Town) and
// loadout 1 in loadouts.json.
func gmSetup(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "chernarusplus", loadoutFile), `{"1":{"name":"Rifle","items":[{"type":"AKM","slot":"Hands"}]},"2":{"name":"Empty","items":[]}}`)
	old, oldWorld := dataDir, worldNow()
	dataDir = dir
	mapWorld.Store("chernarusplus")
	resetDM := func() {
		gm.Lock()
		gmReset()
		gm.players, gm.score, gm.winner = nil, nil, ""
		gm.Unlock()
		ld.Lock()
		ld.m, ld.mod, ld.err, ld.tried, ld.path = nil, time.Time{}, "", false, ""
		ld.Unlock()
	}
	resetDM()
	t.Cleanup(func() { resetDM(); dataDir = old; mapWorld.Store(oldWorld) })
	pveSetup(t, PvESettings{Mode: pveDM,
		DMGroups: []PvPGroup{{ID: 1, Name: "Desert", Spawns: []DMSpawn{{1000, 1000}}}, {ID: 2, Name: "Town", Spawns: []DMSpawn{{3000, 3000}}}},
		DMZones:  []PvPZone{{ID: 1, X: 1000, Z: 1000, Radius: 100, Group: 1}, {ID: 2, X: 3000, Z: 3000, Radius: 100, Group: 2}}})
}

func TestDeathmatchMatch(t *testing.T) {
	gmSetup(t)
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: 5000, Z: 5000}
	b := PlayerState{SteamID: steamB, Name: "B", Alive: true, X: 1010, Z: 1000}
	seen := map[int]bool{}
	var last []Command
	step := func(at time.Duration, events ...Event) []string {
		t.Helper()
		req := syncReq(a, b)
		req.Events = events
		if _, err := Sync(req, now.Add(at)); err != nil {
			t.Fatal(err)
		}
		last = nil
		cs := Commands(guid(steamA))
		for i := len(cs) - 1; i >= 0; i-- {
			if cs[i].By == "PvE" && !seen[cs[i].ID] {
				last = append(last, cs[i].Command)
			}
		}
		return pveDid(steamA, seen)
	}
	// Joining: the loadout and a message, then the teleport in after the join delay.
	if got := step(0); !slices.Equal(got, []string{"restore ", "message Teleporting you to game area"}) {
		t.Fatalf("join: %v", got)
	}
	if got := step(4 * time.Second); len(got) != 0 {
		t.Fatalf("before the join delay: %v", got)
	}
	if got := step(5 * time.Second); !slices.Equal(got, []string{"teleport face"}) || math.Hypot(last[0].X-1000, last[0].Z-1000) > gmSpawnSpread {
		t.Fatalf("teleport in: %v %+v", got, last)
	}
	// Still outside (the teleport hasn't landed): after the landing wait,
	// a warning, and 10 s later back on the edge of the zone they left by.
	if got := step(8 * time.Second); len(got) != 0 {
		t.Fatalf("while landing: %v", got)
	}
	if got := step(11 * time.Second); !slices.Equal(got, []string{"message Leaving the arena: back in 10 s or you're returned"}) {
		t.Fatalf("leaving: %v", got)
	}
	if got := step(21 * time.Second); len(got) != 2 || got[0] != "teleport face" {
		t.Fatalf("returned: %v", got)
	}
	if x, z := last[0].X, last[0].Z; math.Abs(math.Hypot(x-1000, z-1000)-98) > 0.01 || x <= 1000 || z <= 1000 {
		t.Fatalf("returned to %v, %v: want the zone's edge toward 5000, 5000", x, z)
	}
	if h := last[0].Value; math.Abs(h-225) > 1 {
		t.Fatalf("returned facing %v: want 225 (the zone's center, southwest)", h)
	}
	// Inside: nothing. A kill scores.
	a.X, a.Z = 1050, 1000
	kill := Event{Type: "kill", Killer: steamA, KillerName: "A", Victim: steamB, VictimName: "B"}
	if got := step(30*time.Second, kill); !slices.Equal(got, []string{"message Kills: 1"}) {
		t.Fatalf("kill: %v", got)
	}
	// The match ends: the winner, then after the break the next arena.
	gm.Lock()
	gm.endNow = true
	gm.Unlock()
	if got := step(31 * time.Second); !slices.Equal(got, []string{"message Winner: A with 1 kill"}) {
		t.Fatalf("match end: %v", got)
	}
	// The next match: the loadout and the join delay, then the teleport in.
	next := 31*time.Second + gmDefaultBreakSecs*time.Second
	if got := step(next); !slices.Equal(got, []string{"message Match on: Town", "restore ", "message Teleporting you to game area"}) {
		t.Fatalf("next match: %v", got)
	}
	if got := step(next + gmDefaultJoinSecs*time.Second); !slices.Equal(got, []string{"teleport face"}) || math.Hypot(last[0].X-3000, last[0].Z-3000) > gmSpawnSpread {
		t.Fatalf("next match teleport: %v %+v", got, last)
	}
}

func TestDeathmatchRespawnKeepsLoadout(t *testing.T) {
	gmSetup(t)
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: 1000, Z: 1000}
	seen := map[int]bool{}
	step := func(at time.Duration) []string {
		if _, err := Sync(syncReq(a), now.Add(at)); err != nil {
			t.Fatal(err)
		}
		return pveDid(steamA, seen)
	}
	step(0)
	step(5 * time.Second)
	if _, err := DMEquip(guid(steamA), "2", now); err != ErrNoDMSlot {
		t.Fatalf("an empty slot: %v", err)
	}
	if n, err := DMEquip(guid(steamA), "1", now); err != nil || n != 1 {
		t.Fatalf("!loadout 1: %d %v", n, err)
	}
	a.Alive = false
	step(20 * time.Second)
	a.Alive = true
	if got := step(30 * time.Second); !slices.Equal(got, []string{"restore ", "message Teleporting you to game area"}) {
		t.Fatalf("respawn: %v", got)
	}
	if got := step(35 * time.Second); !slices.Equal(got, []string{"teleport face"}) {
		t.Fatalf("respawn teleport: %v", got)
	}
	if got := DMLoadoutSlots(); !slices.Equal(got, []string{"1 Rifle"}) {
		t.Fatalf("slots: %v", got)
	}
}

func TestDeathmatchOffDoesNothing(t *testing.T) {
	gmSetup(t)
	s := PvE()
	s.Mode = pveOff
	if err := setPvE(s); err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	if _, err := Sync(syncReq(PlayerState{SteamID: steamA, Alive: true, X: 5000, Z: 5000}), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := pveDid(steamA, seen); len(got) != 0 {
		t.Fatalf("off: %v", got)
	}
}

func TestDeathmatchSpawnWeighted(t *testing.T) {
	gm.Lock()
	defer gm.Unlock()
	t.Cleanup(func() { gm.spUsed = nil })
	g := PvPGroup{Spawns: []DMSpawn{{100, 100}, {200, 100}, {300, 100}, {400, 100}}}
	for i := 1; i <= 400; i++ {
		gmSpawnAt(g)
		lo, hi := math.MaxInt, 0
		for _, p := range g.Spawns {
			lo, hi = min(lo, gm.spUsed[p]), max(hi, gm.spUsed[p])
		}
		if hi-lo > 5 {
			t.Fatalf("after %d spawns the counts drifted: %v", i, gm.spUsed)
		}
	}
	// Still random: a point used more is still picked sometimes.
	gm.spUsed = map[DMSpawn]int{{100, 100}: 1}
	got := 0
	for range 2000 {
		gm.spUsed[DMSpawn{100, 100}] = 1
		for _, p := range g.Spawns[1:] {
			gm.spUsed[p] = 0
		}
		if gmSpawnAt(g) == (DMSpawn{100, 100}) {
			got++
		}
	}
	if got == 0 || got > 400 {
		t.Fatalf("a once-used point came up %d of 2000 times (want about 118)", got)
	}
}

// gmMode switches to another game, with a copy of the arenas gmSetup made
// as that game's own; ctf gives each arena a flag point.
func gmMode(t *testing.T, mode string) {
	t.Helper()
	s := PvE()
	s.Mode = mode
	zones, groups := append([]PvPZone{}, s.DMZones...), copyGroups(s.DMGroups)
	switch mode {
	case pveKOTH:
		s.KOTHZones, s.KOTHGroups = zones, groups
	case pveCTF:
		groups[0].Flags = []DMSpawn{{1050, 1000}}
		groups[1].Flags = []DMSpawn{{3050, 3000}}
		s.CTFZones, s.CTFGroups = zones, groups
	}
	if err := setPvE(s); err != nil {
		t.Fatal(err)
	}
}

func TestKingOfTheHill(t *testing.T) {
	gmSetup(t)
	gmMode(t, pveKOTH)
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: 1000, Z: 1000}
	b := PlayerState{SteamID: steamB, Name: "B", Alive: true, X: 1000, Z: 1000}
	seenA, seenB := map[int]bool{}, map[int]bool{}
	var gotA, gotB []string
	step := func(at time.Duration) {
		t.Helper()
		if _, err := Sync(syncReq(a, b), now.Add(at)); err != nil {
			t.Fatal(err)
		}
		gotA = append(gotA, pveDid(steamA, seenA)...)
		gotB = append(gotB, pveDid(steamB, seenB)...)
	}
	step(0)               // join: the loadout
	step(5 * time.Second) // the teleport in
	// A stays on the hill; B walks far off, which only stops their clock:
	// nobody is returned to the arena in king of the hill.
	b.X, b.Z = 5000, 5000
	for s := 10; s <= 80; s++ {
		step(time.Duration(s) * time.Second)
	}
	if !slices.Contains(gotA, "message On the hill: 1:00") {
		t.Errorf("A's minute on the hill wasn't told: %v", gotA)
	}
	for _, m := range gotB {
		if strings.Contains(m, "arena") || strings.HasPrefix(m, "teleport") && len(gotB) > 3 {
			t.Errorf("B was sent back to the hill: %v", gotB)
			break
		}
	}
	gm.Lock()
	secsA, scB := gm.score[guid(steamA)].Secs, gm.score[guid(steamB)]
	gm.endNow = true
	gm.Unlock()
	if secsA < 65 || secsA > 75 || scB != nil && scB.Secs > 0 {
		t.Fatalf("hill time: A %v, B %+v", secsA, scB)
	}
	gotA = nil
	step(81 * time.Second)
	if len(gotA) != 1 || !strings.HasPrefix(gotA[0], "message Winner: A with 1:") || !strings.HasSuffix(gotA[0], " on the hill") {
		t.Fatalf("result: %v", gotA)
	}
}

func TestCaptureTheFlag(t *testing.T) {
	gmSetup(t)
	gmMode(t, pveCTF)
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: 1000, Z: 1000}
	seen := map[int]bool{}
	step := func(at time.Duration) []string {
		t.Helper()
		if _, err := Sync(syncReq(a), now.Add(at)); err != nil {
			t.Fatal(err)
		}
		return pveDid(steamA, seen)
	}
	step(0)
	step(5 * time.Second)
	gm.Lock()
	poles := len(gm.poles)
	gm.Unlock()
	if poles != 1 {
		t.Fatalf("the arena has 1 flag point: %d poles", poles)
	}
	// The mod lists the pole, with a pole left from before at the other
	// arena's point; ReCON watches this match's pole every sync.
	placedState.Lock()
	placedState.list = []Placed{{ID: 77, PID: "1:2:3:4", Type: "StaticFlagPole", X: 1051, Z: 1000},
		{ID: 78, PID: "5:6:7:8", Type: "StaticFlagPole", X: 3050, Z: 3000}}
	placedState.Unlock()
	step(10 * time.Second)
	placedState.Lock()
	keep := slices.Clone(placedState.keep)
	placedState.Unlock()
	if !slices.Equal(keep, []int{77}) {
		t.Fatalf("watched every sync: %v", keep)
	}
	if reply, _ := Sync(syncReq(a), now.Add(11*time.Second)); !slices.Contains(reply.WatchPlaced, 77) {
		t.Fatalf("the reply doesn't ask for the pole: %v", reply.WatchPlaced)
	}
	// A flag goes up with A at the pole: A wins, and the match ends now.
	placedState.Lock()
	placedState.detail = map[int]PlacedDetail{77: {ID: 77, At: now.Add(12 * time.Second),
		Items: []Item{{Type: "Flag_Chernarus", Slot: "Material_FPole_Flag"}}}}
	placedState.Unlock()
	a.X, a.Z = 1053, 1001
	if got := step(12 * time.Second); !slices.Contains(got, "message Winner: A raised the flag at flag 1") {
		t.Fatalf("capture: %v", got)
	}
	gm.Lock()
	phase, left := gm.phase, len(gm.poles)
	gm.Unlock()
	if phase != "break" || left != 0 {
		t.Fatalf("after the capture: phase %q, %d poles", phase, left)
	}
}

func TestGameModeArenasAndSettings(t *testing.T) {
	two := func(flag bool) ([]PvPZone, []PvPGroup) {
		gs := []PvPGroup{{ID: 1, Name: "A", Spawns: []DMSpawn{{10, 10}}}, {ID: 2, Name: "B", Spawns: []DMSpawn{{20, 20}}}}
		if flag {
			gs[1].Flags = []DMSpawn{{25, 25}}
		}
		return []PvPZone{{ID: 1, X: 10, Z: 10, Radius: 50, Group: 1}, {ID: 2, X: 20, Z: 20, Radius: 50, Group: 2}}, gs
	}
	s := PvESettings{Mode: pveCTF, Groups: []PvPGroup{{ID: 1, Name: "H", Flags: []DMSpawn{{5, 5}}}}}
	s.CTFZones, s.CTFGroups = two(true)
	s.KOTHZones, s.KOTHGroups = two(true)
	s.DMZones, s.DMGroups = []PvPZone{{ID: 1, X: 10, Z: 10, Radius: 50, Group: 1}}, []PvPGroup{{ID: 1, Name: "D", Spawns: []DMSpawn{{10, 10}}}}
	if err := checkPvE(&s); err != nil {
		t.Fatal(err)
	}
	if len(s.Groups[0].Flags) != 0 || len(s.KOTHGroups[1].Flags) != 0 {
		t.Errorf("flag points kept outside capture the flag: %+v %+v", s.Groups[0], s.KOTHGroups[1])
	}
	if got := gmArenas(s); len(got) != 1 || got[0].ID != 2 {
		t.Errorf("capture the flag plays only arenas with a flag point: %+v", got)
	}
	// Each game plays its own arenas: switching keeps the others'.
	s.Mode = pveKOTH
	if got := gmArenas(s); len(got) != 2 {
		t.Errorf("king of the hill plays both of its own: %+v", got)
	}
	s.Mode = pveDM
	if got := gmArenas(s); len(got) != 1 || got[0].Name != "D" {
		t.Errorf("deathmatch plays its own: %+v", got)
	}
	for _, bad := range []PvESettings{{Mode: "tag"}, {DMGroups: []PvPGroup{{ID: 1, Flags: []DMSpawn{{0, 5}}}}}} {
		if checkPvE(&bad) == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	if !gameMode(pveDM) || !gameMode(pveKOTH) || !gameMode(pveCTF) || gameMode(pveMixed) {
		t.Error("gameMode")
	}
}

func TestKingOfTheHillTies(t *testing.T) {
	gm.Lock()
	defer gm.Unlock()
	old := gm.score
	defer func() { gm.score = old }()
	for _, c := range []struct {
		scores []gmScore
		want   string
	}{
		{nil, "Match over: nobody held the hill"},
		{[]gmScore{{Name: "A", Secs: 0.6}}, "Match over: nobody held the hill"},
		{[]gmScore{{Name: "A", Secs: 90.2}, {Name: "B", Secs: 120.1}}, "Winner: B with 2:00 on the hill"},
		// Even time (whole seconds): the most kills wins.
		{[]gmScore{{Name: "A", Secs: 120.9, Kills: 1}, {Name: "B", Secs: 120.1, Kills: 3}}, "Winner: B with 2:00 on the hill"},
		// Even time and kills: they share the win.
		{[]gmScore{{Name: "C", Secs: 60.4, Kills: 2}, {Name: "A", Secs: 60.7, Kills: 2}, {Name: "B", Secs: 60, Kills: 2}, {Name: "D", Secs: 10, Kills: 9}},
			"Winners: A, B and C with 1:00 on the hill"},
		{[]gmScore{{Name: "B", Secs: 75}, {Name: "A", Secs: 75}}, "Winners: A and B with 1:15 on the hill"},
	} {
		gm.score = map[string]*gmScore{}
		for i := range c.scores {
			gm.score[strconv.Itoa(i)] = &c.scores[i]
		}
		if _, got := gmResult(pveKOTH); got != c.want {
			t.Errorf("%+v: %q, want %q", c.scores, got, c.want)
		}
	}
}

func TestCaptureTheFlagCreditsTheFlagsHolder(t *testing.T) {
	for _, swapped := range []bool{false, true} {
		gmSetup(t)
		gmMode(t, pveCTF)
		now := time.Now()
		// A carries flag 501 at first; B stands right at the pole.
		a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: 1000, Z: 1000, Inv: true, Inventory: []Item{{ID: 501, Type: "Flag_Chernarus", Slot: "Hands"}}}
		b := PlayerState{SteamID: steamB, Name: "B", Alive: true, X: 1000, Z: 1000, Inv: true}
		step := func(at time.Duration) {
			t.Helper()
			if _, err := Sync(syncReq(a, b), now.Add(at)); err != nil {
				t.Fatal(err)
			}
		}
		step(0)
		step(5 * time.Second) // put in: their inventories are read
		placedState.Lock()
		placedState.list = []Placed{{ID: 77, PID: "1:2:3:4", Type: "StaticFlagPole", X: 1050, Z: 1000}}
		placedState.Unlock()
		a.X, b.X = 1020, 1049
		if swapped {
			// A hands the flag to B near the pole (read at the next sync), and
			// A is now the nearer: B still gets it.
			a.Inventory, b.Inventory = nil, []Item{{ID: 501, Type: "Flag_Chernarus", Slot: "Hands"}}
			a.X, b.X = 1049, 1020
		}
		step(6 * time.Second)
		placedState.Lock()
		placedState.detail = map[int]PlacedDetail{77: {ID: 77, At: now.Add(7 * time.Second), Items: []Item{{ID: 501, Type: "Flag_Chernarus", Slot: "Material_FPole_Flag"}}}}
		placedState.Unlock()
		step(7 * time.Second)
		want := "Winner: A raised the flag at flag 1"
		if swapped {
			want = "Winner: B raised the flag at flag 1"
		}
		gm.Lock()
		got := gm.winner
		gm.Unlock()
		if got != want {
			t.Errorf("swapped %v: %q, want %q", swapped, got, want)
		}
	}
}

// An arena switched off stays in the list but isn't picked next, in order
// or at random; the arena in play is left to finish its match.
func TestGMNextSkipsOffArenas(t *testing.T) {
	arenas := []PvPGroup{{ID: 1, Name: "A"}, {ID: 2, Name: "B", Off: true}, {ID: 3, Name: "C"}, {ID: 4, Name: "D", Off: true}}
	s := PvESettings{Mode: pveDM}
	for cur, want := range map[int]int{0: 1, 1: 3, 3: 1, 2: 3, 4: 1} {
		if got := gmNext(s, arenas, cur); got.ID != want {
			t.Errorf("after %d: got %d, want %d", cur, got.ID, want)
		}
	}
	s.DMRandom = true
	for i := 0; i < 50; i++ {
		if got := gmNext(s, arenas, 1); got.ID != 3 {
			t.Fatalf("random after 1: got %d, want 3 (the only other one on)", got.ID)
		}
		if got := gmNext(s, arenas, 2); got.ID != 1 && got.ID != 3 {
			t.Fatalf("random after off 2: got %d", got.ID)
		}
	}
	if got := gmNext(s, []PvPGroup{{ID: 1}, {ID: 2, Off: true}}, 1); got.ID != 1 {
		t.Errorf("random with one on: got %d, want it again", got.ID)
	}
}

func TestGMOffArenaFinishesItsMatch(t *testing.T) {
	gmSetup(t)
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "A", Alive: true, X: 1010, Z: 1000}
	step := func(at time.Duration) {
		t.Helper()
		if _, err := Sync(syncReq(a), now.Add(at)); err != nil {
			t.Fatal(err)
		}
	}
	setOff := func(off ...bool) {
		pve.Lock()
		for i := range pve.s.DMGroups {
			pve.s.DMGroups[i].Off = off[i]
		}
		pve.Unlock()
	}
	group := func() (int, string) { gm.Lock(); defer gm.Unlock(); return gm.group, gm.phase }
	step(0)
	if g, ph := group(); g != 1 || ph != "match" {
		t.Fatalf("start: %d %s", g, ph)
	}
	// Desert switched off mid-match: the match goes on there.
	setOff(true, false)
	step(time.Second)
	if g, ph := group(); g != 1 || ph != "match" {
		t.Fatalf("switched off in play: %d %s", g, ph)
	}
	gm.Lock()
	gm.endNow = true
	gm.Unlock()
	step(2 * time.Second)
	step(2*time.Second + gmDefaultBreakSecs*time.Second)
	if g, ph := group(); g != 2 || ph != "match" {
		t.Fatalf("next: %d %s, want Town", g, ph)
	}
	// Every arena off: Town finishes, then nothing starts.
	setOff(true, true)
	step(3*time.Second + gmDefaultBreakSecs*time.Second)
	if g, _ := group(); g != 2 {
		t.Fatalf("all off mid-match: %d", g)
	}
	gm.Lock()
	gm.endNow = true
	gm.Unlock()
	end := 4*time.Second + gmDefaultBreakSecs*time.Second
	step(end)
	step(end + gmDefaultBreakSecs*time.Second)
	if g, _ := group(); g != 0 {
		t.Fatalf("all off after the break: arena %d, want none", g)
	}
	// One back on: it starts.
	setOff(false, true)
	step(end + gmDefaultBreakSecs*time.Second + time.Second)
	if g, ph := group(); g != 1 || ph != "match" {
		t.Fatalf("back on: %d %s", g, ph)
	}
}
