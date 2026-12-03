package livemap

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// dmSetup turns deathmatch on with two arenas (Desert, then Town) and
// loadout 1 in loadouts.json.
func dmSetup(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, loadoutFile), []byte(`{"1":{"name":"Rifle","items":[{"type":"AKM","slot":"Hands"}]},"2":{"name":"Empty","items":[]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	old := dataDir
	dataDir = dir
	resetDM := func() {
		dm.Lock()
		dmReset()
		dm.players, dm.score, dm.winner = nil, nil, ""
		dm.Unlock()
		ld.Lock()
		ld.m, ld.mod, ld.err, ld.tried = nil, time.Time{}, "", false
		ld.Unlock()
	}
	resetDM()
	t.Cleanup(func() { resetDM(); dataDir = old })
	pveSetup(t, PvESettings{Mode: pveDM,
		DMGroups: []PvPGroup{{ID: 1, Name: "Desert", Spawns: []DMSpawn{{1000, 1000}}}, {ID: 2, Name: "Town", Spawns: []DMSpawn{{3000, 3000}}}},
		DMZones:  []PvPZone{{ID: 1, X: 1000, Z: 1000, Radius: 100, Group: 1}, {ID: 2, X: 3000, Z: 3000, Radius: 100, Group: 2}}})
}

func TestDeathmatchMatch(t *testing.T) {
	dmSetup(t)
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
	// Joining: the loadout, then the teleport in after the join delay.
	if got := step(0); !slices.Equal(got, []string{"restore "}) {
		t.Fatalf("join: %v", got)
	}
	if got := step(4 * time.Second); len(got) != 0 {
		t.Fatalf("before the join delay: %v", got)
	}
	if got := step(5 * time.Second); !slices.Equal(got, []string{"teleport "}) || math.Hypot(last[0].X-1000, last[0].Z-1000) > dmSpawnSpread {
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
	if got := step(21 * time.Second); len(got) != 2 || got[0] != "teleport " {
		t.Fatalf("returned: %v", got)
	}
	if x, z := last[0].X, last[0].Z; math.Abs(math.Hypot(x-1000, z-1000)-98) > 0.01 || x <= 1000 || z <= 1000 {
		t.Fatalf("returned to %v, %v: want the zone's edge toward 5000, 5000", x, z)
	}
	// Inside: nothing. A kill scores.
	a.X, a.Z = 1050, 1000
	kill := Event{Type: "kill", Killer: steamA, KillerName: "A", Victim: steamB, VictimName: "B"}
	if got := step(30*time.Second, kill); !slices.Equal(got, []string{"message Kills: 1"}) {
		t.Fatalf("kill: %v", got)
	}
	// The match ends: the winner, then after the break the next arena.
	dm.Lock()
	dm.endNow = true
	dm.Unlock()
	if got := step(31 * time.Second); !slices.Equal(got, []string{"message Winner: A with 1 kill"}) {
		t.Fatalf("match end: %v", got)
	}
	if got := step(31*time.Second + dmDefaultBreakSecs*time.Second); !slices.Equal(got, []string{"message Match on: Town", "restore ", "teleport "}) || math.Hypot(last[2].X-3000, last[2].Z-3000) > dmSpawnSpread {
		t.Fatalf("next match: %v %+v", got, last)
	}
}

func TestDeathmatchRespawnKeepsLoadout(t *testing.T) {
	dmSetup(t)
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
	if got := step(30 * time.Second); !slices.Equal(got, []string{"restore "}) {
		t.Fatalf("respawn: %v", got)
	}
	if got := step(35 * time.Second); !slices.Equal(got, []string{"teleport "}) {
		t.Fatalf("respawn teleport: %v", got)
	}
	if got := DMLoadoutSlots(); !slices.Equal(got, []string{"1 Rifle"}) {
		t.Fatalf("slots: %v", got)
	}
}

func TestDeathmatchOffDoesNothing(t *testing.T) {
	dmSetup(t)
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
	dm.Lock()
	defer dm.Unlock()
	t.Cleanup(func() { dm.spUsed = nil })
	g := PvPGroup{Spawns: []DMSpawn{{100, 100}, {200, 100}, {300, 100}, {400, 100}}}
	for i := 1; i <= 400; i++ {
		dmSpawnAt(g)
		lo, hi := math.MaxInt, 0
		for _, p := range g.Spawns {
			lo, hi = min(lo, dm.spUsed[p]), max(hi, dm.spUsed[p])
		}
		if hi-lo > 5 {
			t.Fatalf("after %d spawns the counts drifted: %v", i, dm.spUsed)
		}
	}
	// Still random: a point used more is still picked sometimes.
	dm.spUsed = map[DMSpawn]int{{100, 100}: 1}
	got := 0
	for range 2000 {
		dm.spUsed[DMSpawn{100, 100}] = 1
		for _, p := range g.Spawns[1:] {
			dm.spUsed[p] = 0
		}
		if dmSpawnAt(g) == (DMSpawn{100, 100}) {
			got++
		}
	}
	if got == 0 || got > 400 {
		t.Fatalf("a once-used point came up %d of 2000 times (want about 118)", got)
	}
}

// dmMode switches the arenas dmSetup made to another game; ctf gives each
// arena a flag point.
func dmMode(t *testing.T, mode string) {
	t.Helper()
	s := PvE()
	s.Mode = mode
	if mode == pveCTF {
		s.DMGroups[0].Flags = []DMSpawn{{1050, 1000}}
		s.DMGroups[1].Flags = []DMSpawn{{3050, 3000}}
	}
	if err := setPvE(s); err != nil {
		t.Fatal(err)
	}
}

func TestKingOfTheHill(t *testing.T) {
	dmSetup(t)
	dmMode(t, pveKOTH)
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
		if strings.Contains(m, "arena") || strings.HasPrefix(m, "teleport") && len(gotB) > 2 {
			t.Errorf("B was sent back to the hill: %v", gotB)
			break
		}
	}
	dm.Lock()
	secsA, scB := dm.score[guid(steamA)].Secs, dm.score[guid(steamB)]
	dm.endNow = true
	dm.Unlock()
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
	dmSetup(t)
	dmMode(t, pveCTF)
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
	dm.Lock()
	poles := len(dm.poles)
	dm.Unlock()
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
	dm.Lock()
	phase, left := dm.phase, len(dm.poles)
	dm.Unlock()
	if phase != "break" || left != 0 {
		t.Fatalf("after the capture: phase %q, %d poles", phase, left)
	}
}

func TestGameModeArenasAndSettings(t *testing.T) {
	s := PvESettings{Mode: pveCTF,
		DMGroups: []PvPGroup{{ID: 1, Name: "A", Spawns: []DMSpawn{{10, 10}}}, {ID: 2, Name: "B", Spawns: []DMSpawn{{20, 20}}, Flags: []DMSpawn{{25, 25}}}},
		DMZones:  []PvPZone{{ID: 1, X: 10, Z: 10, Radius: 50, Group: 1}, {ID: 2, X: 20, Z: 20, Radius: 50, Group: 2}},
		Groups:   []PvPGroup{{ID: 1, Name: "H", Flags: []DMSpawn{{5, 5}}}}}
	if err := checkPvE(&s); err != nil {
		t.Fatal(err)
	}
	if len(s.Groups[0].Flags) != 0 {
		t.Errorf("a Hybrid group kept flag points: %+v", s.Groups[0])
	}
	if got := dmArenas(s); len(got) != 1 || got[0].ID != 2 {
		t.Errorf("capture the flag plays only arenas with a flag point: %+v", got)
	}
	s.Mode = pveKOTH
	if got := dmArenas(s); len(got) != 2 {
		t.Errorf("king of the hill plays both: %+v", got)
	}
	if c := pveCopy(s); c.CTFFlag != ctfDefaultFlag {
		t.Errorf("default flag: %q", c.CTFFlag)
	}
	for _, bad := range []PvESettings{{Mode: "tag"}, {CTFFlag: "Flag Chernarus"}, {DMGroups: []PvPGroup{{ID: 1, Flags: []DMSpawn{{0, 5}}}}}} {
		if checkPvE(&bad) == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	if !gameMode(pveDM) || !gameMode(pveKOTH) || !gameMode(pveCTF) || gameMode(pveMixed) {
		t.Error("gameMode")
	}
}
