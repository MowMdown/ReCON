package livemap

import (
	"reflect"
	"testing"
	"time"
)

// A death's save (the mod's file) is noted on its kill: id and item count.
func deathWithSave(t *testing.T, save string) (time.Time, Kill) {
	t.Helper()
	setup(t)
	openTestDB(t)
	now := time.Now()
	r := syncReq(PlayerState{SteamID: steamA, Name: "A", Alive: true})
	r.Events = []Event{{Type: "kill", Victim: steamA, VictimName: "A", Cause: "player", SaveID: save, SaveItems: 4}}
	Sync(r, now)
	ks, err := killsOf(guid(steamA), 10)
	if err != nil || len(ks) != 1 {
		t.Fatalf("kills %+v %v", ks, err)
	}
	return now, ks[0]
}

func TestDeathKeepsSaveID(t *testing.T) {
	_, k := deathWithSave(t, steamA+"_1764500000")
	if k.SaveID != steamA+"_1764500000" || k.SaveItems != 4 || k.Restored != 0 {
		t.Errorf("kill %+v", k)
	}
}

// Restore goes to the victim, names the save and the items, and the count
// the mod sends back is noted on the kill.
func TestRestoreDeath(t *testing.T) {
	now, k := deathWithSave(t, steamA+"_1764500000")
	if _, err := RestoreDeath(k.ID, nil, now); err == nil {
		t.Error("restored nothing")
	}
	c, err := RestoreDeath(k.ID, []int{1, 2}, now)
	if err != nil || c.Action != "restoreDeath" || c.SteamID != steamA || c.Text != steamA+"_1764500000" || !reflect.DeepEqual(c.IDs, []int{1, 2}) {
		t.Fatalf("command %+v %v", c, err)
	}
	r := syncReq(PlayerState{SteamID: steamA, Name: "A", Alive: true})
	Sync(r, now) // sends it
	r.Results = []Result{{ID: c.ID, OK: true, Count: 3}}
	Sync(r, now)
	if ks, _ := killsOf(guid(steamA), 1); ks[0].Restored != 3 {
		t.Errorf("restored %d", ks[0].Restored)
	}
}

func TestRestoreDeathWithoutSave(t *testing.T) {
	now, k := deathWithSave(t, "")
	if _, err := RestoreDeath(k.ID, []int{1}, now); err == nil {
		t.Error("restored from a death with nothing saved")
	}
	if _, err := RestoreDeath(k.ID+99, []int{1}, now); err == nil {
		t.Error("restored from no death")
	}
}

// Lookups read a player's files on the game server, online or not (their
// saved SteamID), and keep what the mod sends; they aren't admin actions.
func TestLookups(t *testing.T) {
	setup(t)
	openTestDB(t)
	if _, err := db.Exec(`CREATE TABLE players (guid TEXT PRIMARY KEY, steam_id TEXT);
		INSERT INTO players (guid, steam_id) VALUES ('offline-guid', '76561190000000009')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := QueueLookup("offline-guid", "itemHistory", "", now); err == nil {
		t.Fatal("asked with no mod connected")
	}
	req := syncReq(PlayerState{SteamID: steamA})
	Sync(req, now)
	if _, err := QueueLookup("offline-guid", "heal", "", now); err == nil {
		t.Fatal("a lookup that isn't one")
	}
	if _, err := QueueLookup("nobody", "itemHistory", "", now); err == nil {
		t.Fatal("asked for a player with no SteamID")
	}
	hist, err := QueueLookup("offline-guid", "itemHistory", "", now)
	if err != nil || hist.SteamID != "76561190000000009" {
		t.Fatalf("offline: %+v %v", hist, err)
	}
	save, _ := QueueLookup(guid(steamA), "deathSave", steamA+"_1", now)
	inv, _ := QueueLookup(guid(steamA), "lastInventory", "", now)
	if save.SteamID != steamA || save.Text != steamA+"_1" {
		t.Fatalf("online: %+v", save)
	}
	Sync(req, now) // sends them
	req.Results = []Result{
		{ID: hist.ID, OK: true, History: []HistorySlot{{Slot: "Body", Items: []HistoryItem{{Type: "TShirt_Red", At: 1}}}}},
		{ID: save.ID, OK: true, Save: &DeathSave{ID: steamA + "_1", Items: []Item{{ID: 1, Type: "Apple"}}, Restored: []int{1}}},
		{ID: inv.ID, OK: true, Inventory: []Item{{ID: 2, Type: "Apple"}}, At: 5},
	}
	Sync(req, now)
	if c, r, ok := Lookup(hist.ID); !ok || c.Status != "done" || r.History[0].Items[0].Type != "TShirt_Red" {
		t.Errorf("history %+v %+v %v", c, r, ok)
	}
	if _, r, _ := Lookup(save.ID); r.Save == nil || r.Save.Items[0].Type != "Apple" || r.Save.Restored[0] != 1 {
		t.Errorf("save %+v", r.Save)
	}
	if _, r, _ := Lookup(inv.ID); r.At != 5 || len(r.Inventory) != 1 {
		t.Errorf("inventory %+v", r)
	}
}
