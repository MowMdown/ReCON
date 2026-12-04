package livemap

import (
	"math"
	"testing"
	"time"
)

// gasActions is the gas commands queued, as "action tag".
func gasActions() []string {
	state.Lock()
	defer state.Unlock()
	var out []string
	for _, c := range state.commands {
		if c.Action == "gasZone" || c.Action == "gasZoneRemove" {
			out = append(out, c.Action+" "+c.Text)
		}
	}
	return out
}

func TestGasZonesKeptAndPlacedAgain(t *testing.T) {
	reset()
	old := dataDir
	dataDir = t.TempDir()
	resetGas := func() {
		gas.Lock()
		gas.stockOff, gas.groups, gas.zones, gas.loaded, gas.sent = false, nil, nil, false, nil
		gas.Unlock()
	}
	resetGas()
	t.Cleanup(func() { reset(); resetGas(); dataDir = old })
	now := time.Now()

	if _, err := AddGasZone(1000, 1000, 150, 0, 0, now); err == nil {
		t.Fatal("placed with the mod not connected")
	}
	state.Lock()
	state.lastSync = now
	state.Unlock()
	if _, err := AddGasZone(1000, 1000, 5, 0, 0, now); err == nil {
		t.Fatal("placed with a 5 m radius")
	}
	g, err := AddGasZone(1000, 1200, 150, 0, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := gasActions(); len(got) != 1 || got[0] != "gasZone "+g.Tag {
		t.Fatalf("queued %v", got)
	}

	// Kept in the file: a fresh read finds it.
	resetGas()
	if zs := GasZones(now); len(zs) != 1 || zs[0].Tag != g.Tag || zs[0].Radius != 150 {
		t.Fatalf("after a reload: %+v", zs)
	}

	// Renamed: nothing sent. Resized: sent again.
	name, big := " Airfield ", 300.0
	if z, err := EditGasZone(g.Tag, &name, nil, nil, nil, nil, nil, now); err != nil || z.Name != "Airfield" || len(gasActions()) != 1 {
		t.Fatalf("rename: %+v %v %v", z, err, gasActions())
	}
	if _, err := EditGasZone(g.Tag, nil, &big, nil, nil, nil, nil, now); err != nil || len(gasActions()) != 2 {
		t.Fatalf("resize: %v %v", err, gasActions())
	}
	// Raised or lowered: sent again, with y the offset; out of range refused.
	for _, bad := range []float64{-31, 101, math.NaN()} {
		if _, err := EditGasZone(g.Tag, nil, nil, &bad, nil, nil, nil, now); err == nil || len(gasActions()) != 2 {
			t.Fatalf("offset %v: %v %v", bad, err, gasActions())
		}
	}
	low := -12.0
	if z, err := EditGasZone(g.Tag, nil, nil, &low, nil, nil, nil, now); err != nil || z.Offset != -12 || len(gasActions()) != 3 {
		t.Fatalf("lower: %+v %v %v", z, err, gasActions())
	}
	state.Lock()
	last := state.commands[len(state.commands)-1]
	state.Unlock()
	if last.Y != -12 || last.Value != 300 {
		t.Fatalf("sent %+v", last)
	}
	// Start the count again, as if those had all gone through long ago.
	state.Lock()
	state.commands = nil
	state.Unlock()
	gas.Lock()
	gas.sent = map[string]time.Time{}
	gas.Unlock()

	// The mod shows it: nothing sent. Missing (a restart): sent again, once per gasResend.
	state.Lock()
	gasReapply([]WorldEvent{{Kind: "gas", Tag: g.Tag}}, now)
	gasReapply([]WorldEvent{}, now)
	gasReapply([]WorldEvent{}, now.Add(time.Second))
	state.Unlock()
	if got := gasActions(); len(got) != 1 {
		t.Fatalf("after the restart queued %v", got)
	}
	state.Lock()
	state.lastSync = now.Add(gasResend)
	gasReapply([]WorldEvent{}, now.Add(gasResend))
	state.Unlock()
	if got := gasActions(); len(got) != 2 {
		t.Fatalf("after gasResend queued %v", got)
	}

	// Removed: told to the mod, gone from the file, not placed again.
	if err := RemoveGasZone(g.Tag, now.Add(gasResend)); err != nil {
		t.Fatal(err)
	}
	resetGas()
	if zs := GasZones(now); len(zs) != 0 {
		t.Fatalf("still kept: %+v", zs)
	}
	state.Lock()
	gasReapply([]WorldEvent{}, now.Add(time.Hour))
	state.Unlock()
	if got := gasActions(); len(got) != 3 || got[2] != "gasZoneRemove "+g.Tag {
		t.Fatalf("after remove queued %v", got)
	}
}

func TestGasZonesFollowTheArena(t *testing.T) {
	reset()
	old := dataDir
	dataDir = t.TempDir()
	resetGas := func() {
		gas.Lock()
		gas.stockOff, gas.groups, gas.zones, gas.loaded, gas.sent = false, nil, nil, false, nil
		gas.Unlock()
	}
	resetGas()
	t.Cleanup(func() { reset(); resetGas(); dataDir = old; gmArenaNow.Store(0) })
	now := time.Now()
	state.Lock()
	state.lastSync = now
	state.Unlock()

	gmArenaNow.Store(1)
	a, _ := AddGasZone(1000, 1000, 100, 1, 0, now) // arena 1: placed
	b, _ := AddGasZone(5000, 5000, 100, 2, 0, now) // arena 2: kept, not placed
	if got := gasActions(); len(got) != 1 || got[0] != "gasZone "+a.Tag {
		t.Fatalf("placed %v", got)
	}
	// The arena shifts to 2: a comes down, b goes up.
	gmArenaNow.Store(2)
	later := now.Add(gasResend)
	state.Lock()
	state.lastSync = later
	gasReapply([]WorldEvent{{Kind: "gas", Tag: a.Tag}}, later)
	state.Unlock()
	got := gasActions()
	if len(got) != 3 || got[1] != "gasZoneRemove "+a.Tag || got[2] != "gasZone "+b.Tag {
		t.Fatalf("after the shift %v", got)
	}
}

func TestGasGroupsTakeTheirArena(t *testing.T) {
	reset()
	old := dataDir
	dataDir = t.TempDir()
	resetGas := func() {
		gas.Lock()
		gas.stockOff, gas.groups, gas.zones, gas.loaded, gas.sent = false, nil, nil, false, nil
		gas.Unlock()
	}
	resetGas()
	t.Cleanup(func() { reset(); resetGas(); dataDir = old; gmArenaNow.Store(0) })
	now := time.Now()
	state.Lock()
	state.lastSync = now
	state.Unlock()
	gmArenaNow.Store(1)

	grp, err := AddGasGroup(" North ", 2)
	if err != nil || grp.ID != 1 || grp.Name != "North" {
		t.Fatalf("group %+v %v", grp, err)
	}
	// In the group: its own arena (1, played) doesn't count, the group's (2) does.
	z, _ := AddGasZone(1000, 1000, 100, 1, grp.ID, now)
	if got := gasActions(); len(got) != 0 {
		t.Fatalf("placed though its group's arena isn't played: %v", got)
	}
	one := 1
	if _, err := EditGasGroup(grp.ID, nil, &one); err != nil {
		t.Fatal(err)
	}
	later := now.Add(gasResend)
	state.Lock()
	state.lastSync = later
	gasReapply([]WorldEvent{}, later)
	state.Unlock()
	if got := gasActions(); len(got) != 1 || got[0] != "gasZone "+z.Tag {
		t.Fatalf("after the group's arena changed: %v", got)
	}
	// Kept in the file, and the group removed: the zone stays with the group's arena.
	resetGas()
	if gs := GasGroups(); len(gs) != 1 || gs[0].Arena != 1 {
		t.Fatalf("groups after a reload: %+v", gs)
	}
	if err := RemoveGasGroup(grp.ID); err != nil {
		t.Fatal(err)
	}
	if zs := GasZones(later); len(zs) != 1 || zs[0].Group != 0 || zs[0].Arena != 1 {
		t.Fatalf("zones after the group went: %+v", zs)
	}
}

func TestGasStockOffKept(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	resetGas := func() {
		gas.Lock()
		gas.stockOff, gas.groups, gas.zones, gas.loaded, gas.sent = false, nil, nil, false, nil
		gas.Unlock()
	}
	resetGas()
	t.Cleanup(func() { resetGas(); dataDir = old })
	if GasStockOff() {
		t.Fatal("on by default")
	}
	if err := SetGasStockOff(true); err != nil {
		t.Fatal(err)
	}
	resetGas()
	if !GasStockOff() {
		t.Fatal("not kept in the file")
	}
}

func TestGasShiftBackIsNotHeld(t *testing.T) {
	reset()
	old := dataDir
	dataDir = t.TempDir()
	resetGas := func() {
		gas.Lock()
		gas.stockOff, gas.groups, gas.zones, gas.loaded, gas.sent = false, nil, nil, false, nil
		gas.Unlock()
	}
	resetGas()
	t.Cleanup(func() { reset(); resetGas(); dataDir = old; gmArenaNow.Store(0) })
	now := time.Now()
	state.Lock()
	state.lastSync = now
	state.Unlock()
	gmArenaNow.Store(1)
	z, _ := AddGasZone(1000, 1000, 100, 1, 0, now) // placed
	gmArenaNow.Store(2)
	state.Lock()
	gasReapply([]WorldEvent{{Kind: "gas", Tag: z.Tag}}, now.Add(time.Second)) // removed
	gmArenaNow.Store(1)
	gasReapply([]WorldEvent{}, now.Add(2*time.Second)) // back: placed at once
	gasReapply([]WorldEvent{}, now.Add(3*time.Second)) // the same again: held
	state.Unlock()
	if got := gasActions(); len(got) != 3 || got[1] != "gasZoneRemove "+z.Tag || got[2] != "gasZone "+z.Tag {
		t.Fatalf("queued %v", got)
	}
}
