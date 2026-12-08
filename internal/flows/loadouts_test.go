package flows

import (
	"strings"
	"testing"
	"time"

	"github.com/MowMdown/ReCON/internal/battleye"
	"github.com/MowMdown/ReCON/internal/livemap"
	"github.com/MowMdown/ReCON/internal/test"
)

func TestEquipConfirm(t *testing.T) {
	vt, typ := newVehicleTest(t)
	oldCount, oldEquip, oldFor := loadoutCount, equipLoadout, equipConfirmFor
	t.Cleanup(func() { loadoutCount, equipLoadout, equipConfirmFor = oldCount, oldEquip, oldFor })
	have, equipped := false, 0
	loadoutCount = func(string) (int, error) {
		if !have {
			return 0, livemap.ErrNoLoadout
		}
		return 34, nil
	}
	equipLoadout = func(string) (int, error) { equipped++; return 34, nil }
	p := battleye.Player{ID: 3, GUID: test.GUID1, Name: "Staff"}
	answer := func(text string) bool {
		vt.said = nil
		return answerEquip(p, text)
	}

	typ(RolePlayer, "!equip")
	eq(t, "player", vt.said)
	typ(roleMod, "!equip")
	eq(t, "no loadout", vt.said, "No loadout saved, use !save first")

	have = true
	typ(roleMod, "!equip")
	eq(t, "asks", vt.said, "Replace your gear with your saved loadout (34 items)? Type confirm within 30 s")
	if !answer("  Confirm ") || equipped != 1 {
		t.Fatalf("confirm didn't equip (equipped %d)", equipped)
	}
	eq(t, "equipped", vt.said, "Loadout equipped: 34 items")
	if answer("confirm") || equipped != 1 {
		t.Fatal("a second confirm equipped again")
	}

	typ(roleMod, "!equip")
	if !answer("no thanks") || equipped != 1 {
		t.Fatal("another message didn't cancel")
	}
	eq(t, "cancelled", vt.said, "Loadout not equipped")

	equipConfirmFor = 50 * time.Millisecond
	typ(roleMod, "!equip")
	vt.said = nil
	time.Sleep(300 * time.Millisecond)
	eq(t, "timed out", vt.said, "Loadout not equipped")
	if answer("confirm") || equipped != 1 {
		t.Fatal("confirm after the time equipped")
	}
}

func TestLoadoutOnlyInDeathmatch(t *testing.T) {
	vt, typ := newVehicleTest(t)
	oldOn, oldSlots, oldEquip := dmOn, dmSlots, dmEquipNow
	t.Cleanup(func() { dmOn, dmSlots, dmEquipNow = oldOn, oldSlots, oldEquip })
	on, got := false, ""
	dmOn = func() bool { return on }
	dmSlots = func() []string { return []string{"1", "2 Rifle"} }
	dmEquipNow = func(_, slot string) (int, error) {
		if slot != "1" {
			return 0, livemap.ErrNoDMSlot
		}
		got = slot
		return 4, nil
	}
	help := func() string {
		typ(RolePlayer, "!help")
		if len(vt.said) != 1 {
			t.Fatalf("!help said %v", vt.said)
		}
		return vt.said[0]
	}

	typ(RolePlayer, "!loadout list")
	eq(t, "off: list", vt.said)
	typ(RolePlayer, "!loadout 1")
	eq(t, "off: equip", vt.said)
	typ(RolePlayer, "!help !loadout")
	eq(t, "off: help !loadout", vt.said)
	if h := help(); strings.Contains(h, "!loadout") || got != "" {
		t.Fatalf("off: %q, equipped %q", h, got)
	}

	on = true
	typ(RolePlayer, "!loadout list")
	eq(t, "on: list", vt.said, "Loadouts: 1 | 2: Rifle. Type !loadout <number>")
	typ(RolePlayer, "!loadout #1")
	eq(t, "on: equip", vt.said, "Loadout 1 equipped")
	typ(RolePlayer, "!loadout 9")
	eq(t, "on: none", vt.said, "No loadout 9. Type !loadout list")
	if h := help(); !strings.Contains(h, "!loadout") || got != "1" {
		t.Fatalf("on: %q, equipped %q", h, got)
	}
}
