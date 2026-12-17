package livemap

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func loadoutSetup(t *testing.T) {
	t.Helper()
	old, oldWorld := dataDir, worldNow()
	dataDir = t.TempDir()
	mapWorld.Store("chernarusplus")
	reset := func() {
		ld.Lock()
		ld.m, ld.mod, ld.err, ld.tried, ld.path = nil, time.Time{}, "", false, ""
		ld.Unlock()
	}
	reset()
	t.Cleanup(func() { reset(); dataDir = old; mapWorld.Store(oldWorld) })
}

func TestLoadoutsSaveMoveDelete(t *testing.T) {
	loadoutSetup(t)
	if _, e := loadoutList(); !strings.Contains(e, "no loadouts.json") {
		t.Fatalf("no file: %q", e)
	}
	// A copied loadout: its half-empty magazine is saved full.
	gun := Item{ID: 7, Type: "M4A1", Slot: "Hands", Health: 50, Attachments: []Item{{Type: "Mag_STANAG_30Rnd", Slot: "magazine", Quantity: 20, QuantityMax: 30}}}
	l, err := saveLoadout(DMLoadout{Slot: "03", Name: " Rifle ", Items: []Item{gun}}, "")
	if err != nil || l.Slot != "3" || l.Name != "Rifle" || l.Count != 2 {
		t.Fatalf("save: %+v %v", l, err)
	}
	// The file keeps only what giving it uses.
	b, _ := os.ReadFile(loadoutPath())
	var raw map[string]map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "health") || strings.Contains(string(b), `"id"`) || !strings.Contains(string(b), `"quantity": 30`) {
		t.Fatalf("file:\n%s", b)
	}
	if got := loadoutLabels(); !slices.Equal(got, []string{"3 Rifle"}) {
		t.Fatalf("labels: %v", got)
	}
	// Moved to 1; a move onto a taken number is refused.
	if _, err := saveLoadout(DMLoadout{Slot: "1", Name: "Rifle", Items: []Item{gun}}, "3"); err != nil {
		t.Fatal(err)
	}
	if _, err := saveLoadout(DMLoadout{Slot: "2", Name: "Other", Items: []Item{{Type: "AKM"}}}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := saveLoadout(DMLoadout{Slot: "2", Name: "Rifle"}, "1"); err == nil {
		t.Fatal("moved onto a taken number")
	}
	if got := loadoutSlots(); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("slots: %v", got)
	}
	// Checks.
	for _, bad := range []DMLoadout{{Slot: "0"}, {Slot: "100"}, {Slot: "x"}, {Slot: "4", Name: strings.Repeat("n", 41)},
		{Slot: "4", Items: []Item{{Type: "bad type"}}}, {Slot: "4", Items: []Item{{Type: "AKM", Quantity: -1}}}} {
		if _, err := saveLoadout(bad, ""); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	// An unreadable file isn't written over.
	os.WriteFile(loadoutPath(), []byte("{nope"), 0o644)
	if _, err := saveLoadout(DMLoadout{Slot: "5", Items: []Item{{Type: "AKM"}}}, ""); err == nil {
		t.Fatal("wrote over an unreadable file")
	}
}

func TestLoadoutMagazinesFull(t *testing.T) {
	loadoutSetup(t)
	l, err := saveLoadout(DMLoadout{Slot: "9", Items: []Item{
		{Type: "M4A1", Attachments: []Item{{Type: "Mag_STANAG_30Rnd", Slot: "magazine", Quantity: 7, QuantityMax: 30}}},
		{Type: "Canteen", Quantity: 10, QuantityMax: 1000}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if q := l.Items[0].Attachments[0].Quantity; q != 30 || l.Items[1].Quantity != 10 {
		t.Fatalf("magazine %v, canteen %v: want a full magazine, the canteen as it was", q, l.Items[1].Quantity)
	}
	// Given full even when the file (edited by hand) says otherwise.
	os.WriteFile(loadoutPath(), []byte(`{"1":{"name":"x","items":[{"type":"Mag_AKM_30Rnd","quantity":3,"quantityMax":30}]}}`), 0o644)
	ld.Lock()
	ld.tried = false
	ld.Unlock()
	if c := gmGive("1"); c == nil || c.Items[0].Quantity != 30 {
		t.Fatalf("given: %+v", c)
	}
	if loadoutItems("1")[0].Quantity != 3 {
		t.Fatal("giving changed the loadout as read")
	}
}
