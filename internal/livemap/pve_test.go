package livemap

import (
	"slices"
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
