package livemap

import (
	"strings"
	"testing"
	"time"
)

func TestActivityTrailEventsAndFlags(t *testing.T) {
	setup(t)
	openTestDB(t)
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "Wren", Alive: true, X: 1000, Z: 1000}
	b := PlayerState{SteamID: steamB, Name: "Mossy", Alive: true, X: 1100, Z: 1000}
	Sync(syncReq(a), now) // the mod connects: no joins made up
	Sync(syncReq(a, b), now.Add(time.Second))
	// Wren walks 12 m (a point), then jumps 500 m (a possible teleport).
	a.X = 1012
	Sync(syncReq(a, b), now.Add(2*time.Second))
	a.X = 1512
	req := syncReq(a, b)
	req.Events = []Event{
		{Type: "hit", Victim: steamB, VictimName: "Mossy", Killer: steamA, KillerName: "Wren", Weapon: "M4A1", Zone: "Head", Damage: 40, Distance: 90, X: 1100, Z: 1000},
		{Type: "hit", Victim: steamA, VictimName: "Wren", Weapon: "ZmbM_HermitSkinny_Beige", Zone: "Torso", Damage: 0.2, Shock: 15, X: 1100, Z: 1000}, // no Health damage: skipped
		{Type: "kill", Victim: steamB, VictimName: "Mossy", Killer: steamA, KillerName: "Wren", Weapon: "M4A1", Cause: "player", Distance: 1200, X: 1100, Z: 1000},
	}
	Sync(req, now.Add(3*time.Second))
	Sync(syncReq(a), now.Add(4*time.Second)) // Mossy left

	act, err := activityOf(guid(steamA), now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, e := range act.Events {
		kinds = append(kinds, e.Kind)
	}
	if got := strings.Join(kinds, ","); got != "teleport,hit,kill" {
		t.Fatalf("Wren's events %s: %+v", got, act.Events)
	}
	if !act.Events[0].Flag || !act.Events[2].Flag || act.Events[1].Flag {
		t.Errorf("flags: %+v", act.Events)
	}
	if act.Stats.Kills != 1 || act.Stats.Headshots != 1 || act.Stats.LongestKill != 1200 || act.Stats.Flags != 2 {
		t.Errorf("stats %+v", act.Stats)
	}
	if len(act.Points) < 3 {
		t.Errorf("points %v", act.Points)
	}
	m, _ := activityOf(guid(steamB), now.Add(-time.Minute))
	kinds = kinds[:0]
	for _, e := range m.Events {
		kinds = append(kinds, e.Kind)
	}
	if got := strings.Join(kinds, ","); got != "join,hurt,death,leave" {
		t.Fatalf("Mossy's events %s", got)
	}
	if !strings.HasPrefix(m.Events[2].Text, "Killed By Wren - M4A1 - 1.2 km (Possible Hack)") {
		t.Errorf("death text %q", m.Events[2].Text)
	}
	// Both sides of the kill keep where Wren stood, for the line to it.
	for _, e := range []ActEvent{act.Events[2], m.Events[2]} {
		if e.Detail["fromX"] != 1512.0 || e.Detail["fromZ"] != 1000.0 {
			t.Errorf("%s: killer's spot %v,%v", e.Kind, e.Detail["fromX"], e.Detail["fromZ"])
		}
	}
}

// A death, then the first time they're seen alive (still online) is a
// respawn; dying and leaving before that isn't one.
func TestActivityRespawn(t *testing.T) {
	setup(t)
	openTestDB(t)
	now := time.Now()
	a := PlayerState{SteamID: steamA, Name: "Wren", Alive: true, X: 1000, Z: 1000}
	b := PlayerState{SteamID: steamB, Name: "Mossy", Alive: true, X: 3000, Z: 3000}
	Sync(syncReq(a, b), now)
	req := syncReq(a, b)
	req.Events = []Event{
		{Type: "kill", Victim: steamA, VictimName: "Wren", Cause: "fall", X: 1000, Z: 1000},
		{Type: "kill", Victim: steamB, VictimName: "Mossy", Cause: "fall", X: 3000, Z: 3000},
	}
	Sync(req, now.Add(time.Second))
	a.Alive, b.Alive = false, false
	Sync(syncReq(a, b), now.Add(2*time.Second)) // the death screen
	Sync(syncReq(a), now.Add(3*time.Second))    // Mossy leaves dead
	a.Alive, a.X, a.Z = true, 7000, 2000
	Sync(syncReq(a), now.Add(4*time.Second)) // Wren respawns
	Sync(syncReq(a), now.Add(5*time.Second))
	b.Alive, b.X = true, 5000
	Sync(syncReq(a, b), now.Add(6*time.Second)) // Mossy comes back: a join

	kinds := func(s string) string {
		act, err := activityOf(guid(s), now.Add(-time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		k := []string{}
		for _, e := range act.Events {
			k = append(k, e.Kind)
			if e.Kind == "respawn" && (e.X != 7000 || e.Z != 2000) {
				t.Errorf("respawn at %v, %v", e.X, e.Z)
			}
		}
		return strings.Join(k, ",")
	}
	if got := kinds(steamA); got != "death,respawn" {
		t.Errorf("Wren: %s", got)
	}
	if got := kinds(steamB); got != "death,leave,join" {
		t.Errorf("Mossy: %s", got)
	}
}

// An admin's spawn names the item and how many; other actions keep their notice.
func TestAdminActText(t *testing.T) {
	state.Lock()
	old := state.catalogTypes
	state.catalogTypes = map[string]CatalogItem{"M4A1": {Type: "M4A1", Name: "M4-A1", Kind: "weapon"}}
	state.Unlock()
	t.Cleanup(func() { state.Lock(); state.catalogTypes = old; state.Unlock() })
	for _, c := range []struct {
		cmd  Command
		want string
	}{
		{Command{Action: "spawn", Text: "M4A1", Value: 1}, "Spawn M4-A1"},
		{Command{Action: "spawn", Text: "M4A1", Value: 5}, "Spawn M4-A1 ×5"},
		{Command{Action: "equip", Text: "M4A1"}, "Equip M4-A1"},
		{Command{Action: "spawn", Text: "Unknown_Thing", Value: 1}, "Spawn Unknown_Thing"},
		{Command{Action: "heal"}, "Healed"},
		{Command{Action: "oddThing"}, "oddThing"},
	} {
		if got := adminActText(c.cmd); got != c.want {
			t.Errorf("%+v: %q, want %q", c.cmd, got, c.want)
		}
	}
}

// Damage from infected isn't logged; a death by them is.
func TestInfectedHitsLeftOut(t *testing.T) {
	now := time.Now()
	hit := Event{Type: "hit", Victim: "76561198000000001", VictimName: "Ann", Weapon: "ZmbM_HermitSkinny_Beige", Damage: 12}
	if rows := eventRows(hit, now, nil); len(rows) != 0 {
		t.Errorf("an infected's hit logged: %+v", rows)
	}
	kill := Event{Type: "kill", Victim: "76561198000000001", VictimName: "Ann", Weapon: "ZmbM_HermitSkinny_Beige", Cause: "infected"}
	rows := eventRows(kill, now, nil)
	if len(rows) != 1 || rows[0].e.Text != "Died: Infected" {
		t.Errorf("death by infected: %+v", rows)
	}
	fall := Event{Type: "hit", Victim: "76561198000000001", VictimName: "Ann", Damage: 20}
	if rows := eventRows(fall, now, nil); len(rows) != 1 || !strings.HasPrefix(rows[0].e.Text, "Hurt") {
		t.Errorf("other damage still logged: %+v", rows)
	}
}
