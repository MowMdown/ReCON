package livemap

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fitCatalog is a few items with their fit rules, as the mod sends them.
var fitCatalog = []CatalogItem{
	{Type: "M4A1", Name: "M4-A1", Kind: "weapon", Slots: []string{"Shoulder", "Melee"}, Att: []string{"weaponOptics"},
		Size: []int{8, 3}, Mags: []string{"Mag_STANAG_30Rnd"}, Chamber: []string{"Ammo_556x45"}, Cap: 1},
	{Type: "Mag_STANAG_30Rnd", Name: "30rd Standardized Mag", Kind: "magazine", Size: []int{1, 2}, Cap: 30,
		Ammo: []string{"Ammo_556x45", "Ammo_556x45Tracer"}},
	{Type: "PlateCarrierHolster", Name: "Plate Carrier Holster", Kind: "clothing", Slots: []string{"VestHolster", "Belt_Right"}, Att: []string{"Pistol"}},
	{Type: "PlateCarrierPouches", Name: "Plate Carrier Pouches", Kind: "clothing", Slots: []string{"VestPouch"}, Cargo: []int{5, 3}},
}

var fitSlots = []SlotName{{Name: "VestHolster", Label: "Holster"}, {Name: "weaponOptics", Label: "Optics"}}

func fitSetup(t *testing.T) {
	t.Helper()
	setup(t)
}

// fitConnect connects player A and sends the whole fit catalog.
func fitConnect(t *testing.T, now time.Time) {
	t.Helper()
	r := syncReq(PlayerState{SteamID: steamA, Name: "A", Alive: true})
	r.CatalogTotal, r.CatalogAt, r.Catalog, r.Slots = len(fitCatalog), 0, fitCatalog, fitSlots
	if _, err := Sync(r, now); err != nil {
		t.Fatal(err)
	}
	if _, complete := Catalog(now); !complete {
		t.Fatal("catalog not complete")
	}
}

func TestQueueEquipChecksSlot(t *testing.T) {
	fitSetup(t)
	now := time.Now()
	fitConnect(t, now)
	if _, err := Queue(guid(steamA), Command{Action: "equip", Text: "PlateCarrierHolster", Stat: "vestholster", Target: "838914390"}, now); err != nil {
		t.Fatalf("holster in vestholster: %v", err)
	}
	if _, err := Queue(guid(steamA), Command{Action: "equip", Text: "PlateCarrierPouches", Target: "0"}, now); err != nil {
		t.Fatalf("pouches inside: %v", err)
	}
	_, err := Queue(guid(steamA), Command{Action: "equip", Text: "PlateCarrierHolster", Stat: "Back"}, now)
	if err == nil || err.Error() != "PlateCarrierHolster doesn't go in Back" {
		t.Fatalf("holster on the back: %v", err)
	}
	if _, err := Queue(guid(steamA), Command{Action: "equip", Text: "NoSuchThing", Stat: "Back"}, now); err == nil {
		t.Fatal("unknown item accepted")
	}
	if _, err := Queue(guid(steamA), Command{Action: "equip", Text: "PlateCarrierPouches", Target: "12x"}, now); err == nil {
		t.Fatal("bad parent id accepted")
	}
	// Anything carryable goes in a player's hands; an item has no hands.
	if _, err := Queue(guid(steamA), Command{Action: "equip", Text: "PlateCarrierHolster", Stat: "Hands", Target: "0"}, now); err != nil {
		t.Fatalf("holster in hands: %v", err)
	}
	if _, err := Queue(guid(steamA), Command{Action: "equip", Text: "PlateCarrierHolster", Stat: "Hands", Target: "838914390"}, now); err == nil {
		t.Fatal("an item's hands accepted")
	}
}

func TestLoadItemsWithoutPos(t *testing.T) {
	got := fromLoadItems([]loadItem{{Type: "Vest", Cargo: []loadItem{{Type: "Apple"}, {Type: "Mag", Pos: []int{2, 3, 1}, Ammo: "Ammo_556x45Tracer"}}}})
	c := got[0].Cargo
	if c[0].Row != -1 || c[0].Col != -1 {
		t.Fatalf("no pos: row %d col %d", c[0].Row, c[0].Col)
	}
	if c[1].Row != 2 || c[1].Col != 3 || !c[1].Flip || c[1].Ammo != "Ammo_556x45Tracer" {
		t.Fatalf("pos: %+v", c[1])
	}
	if got[0].Row != -1 {
		t.Fatalf("top level row %d", got[0].Row)
	}
	back := toLoadItems([]Item{{Type: "Vest", Slot: "Vest", Row: -1, Col: -1, Cargo: []Item{
		{Type: "Apple", Row: 1, Col: 4}, {Type: "Mag", Row: 0, Col: 0, Flip: true}, {Type: "Pear", Row: -1, Col: -1}}}})
	if back[0].Pos != nil {
		t.Fatalf("attached item got pos %v", back[0].Pos)
	}
	bc := back[0].Cargo
	if len(bc[0].Pos) != 3 || bc[0].Pos[0] != 1 || bc[0].Pos[1] != 4 || bc[0].Pos[2] != 0 {
		t.Fatalf("pos %v", bc[0].Pos)
	}
	if bc[1].Pos[2] != 1 || bc[2].Pos != nil {
		t.Fatalf("flip/none: %v %v", bc[1].Pos, bc[2].Pos)
	}
}

func TestModItemsKeepsRulesInMemory(t *testing.T) {
	fitSetup(t)
	now := time.Now()
	fitConnect(t, now)
	// Connected: live.
	rec := httptest.NewRecorder()
	handleModItems(rec, httptest.NewRequest("GET", "/api/mod/items", nil))
	var d struct {
		Items    []CatalogItem `json:"items"`
		Slots    []SlotName    `json:"slots"`
		Complete bool          `json:"complete"`
		Live     bool          `json:"live"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if !d.Complete || !d.Live || len(d.Items) != 4 || len(d.Slots) != 2 {
		t.Fatalf("live: %+v", d)
	}
	// The mod goes away: the list it last sent, from memory.
	state.Lock()
	state.lastSync = now.Add(-time.Minute)
	state.Unlock()
	rec = httptest.NewRecorder()
	handleModItems(rec, httptest.NewRequest("GET", "/api/mod/items", nil))
	d = struct {
		Items    []CatalogItem `json:"items"`
		Slots    []SlotName    `json:"slots"`
		Complete bool          `json:"complete"`
		Live     bool          `json:"live"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if !d.Complete || d.Live || len(d.Items) != 4 || !strings.HasPrefix(d.Items[0].Type, "M4A1") && d.Items[0].Type != "Mag_STANAG_30Rnd" {
		t.Fatalf("kept: %+v", d)
	}
}

func TestEquipNotice(t *testing.T) {
	if got := adminNotice(Command{Action: "equip"}); got != "Item Equipped" {
		t.Fatalf("notice %q", got)
	}
}

func TestGiveLoadoutQueuesRestore(t *testing.T) {
	fitSetup(t)
	loadoutSetup(t)
	now := time.Now()
	fitConnect(t, now)
	if _, err := saveLoadout(DMLoadout{Slot: "3", Name: "Sniper", Items: []Item{{Type: "M4A1", Slot: "Shoulder", Row: -1, Col: -1}}}, ""); err != nil {
		t.Fatal(err)
	}
	give := func(slot string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/mod/players/"+guid(steamA)+"/loadout/"+slot, nil)
		r.SetPathValue("guid", guid(steamA))
		r.SetPathValue("slot", slot)
		rec := httptest.NewRecorder()
		handleGiveLoadout(rec, r)
		return rec
	}
	if rec := give("9"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "no loadout 9") {
		t.Fatalf("unknown slot: %d %s", rec.Code, rec.Body)
	}
	if rec := give("3"); rec.Code != 200 {
		t.Fatalf("give: %d %s", rec.Code, rec.Body)
	}
	state.Lock()
	c := state.commands[len(state.commands)-1]
	state.Unlock()
	if c.Action != "restore" || !c.Clear || len(c.Items) != 1 || c.Items[0].Type != "M4A1" {
		t.Fatalf("command %+v", c)
	}
}

func TestModItemsEmptyAfterRestart(t *testing.T) {
	fitSetup(t)
	fitConnect(t, time.Now())
	reset() // ReCON restarted: nothing until the mod sends the list again
	items, _, complete, live := CatalogForPage(time.Now())
	if complete || live || len(items) != 0 {
		t.Fatalf("after restart: complete %v live %v, %d items", complete, live, len(items))
	}
}

func TestReconnectKeepsCatalog(t *testing.T) {
	fitSetup(t)
	now := time.Now()
	fitConnect(t, now)
	// The server restarts with the same items: nothing is fetched again.
	later := now.Add(time.Minute)
	r := syncReq(PlayerState{SteamID: steamA, Name: "A", Alive: true})
	r.CatalogTotal = len(fitCatalog)
	reply, err := Sync(r, later)
	if err != nil {
		t.Fatal(err)
	}
	if _, complete := Catalog(later); !complete || reply.CatalogNext != 0 {
		t.Fatalf("same count: complete %v, next %d", complete, reply.CatalogNext)
	}
	// A mod added: the count differs, the list is fetched again.
	r.CatalogTotal = len(fitCatalog) + 1
	reply, err = Sync(r, later.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, complete := Catalog(later); complete || reply.CatalogNext != 1 {
		t.Fatalf("new count: complete %v, next %d", complete, reply.CatalogNext)
	}
}
