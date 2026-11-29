package livemap

import (
	"encoding/binary"
	"testing"
)

// areaflags builds an areaflags.map w×w cells with usage and value bits a
// cell; value(x, y) is cell (x, y)'s value, y 0 the south row.
func areaflags(w, usage, bits int, value func(x, y int) int) []byte {
	cells := w * w
	b := make([]byte, 24+cells*(usage+bits)/8)
	for i, v := range []uint32{uint32(w), uint32(w), 1000, 1000, uint32(usage), 0} {
		binary.LittleEndian.PutUint32(b[i*4:], v)
	}
	off := 24 + cells*usage/8
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			i, v := y*w+x, value(x, y)
			switch bits {
			case 4:
				b[off+i/2] |= byte(v&15) << (4 * (i & 1))
			case 8:
				b[off+i] = byte(v)
			case 16:
				binary.LittleEndian.PutUint16(b[off+2*i:], uint16(v))
			}
		}
	}
	return b
}

func TestDecodeAreaFlags(t *testing.T) {
	// South half Tier1, north-east quarter Tier4, north-west Tier2|Tier3.
	value := func(x, y int) int {
		switch {
		case y < 8:
			return 1
		case x >= 8:
			return 8
		}
		return 6
	}
	for _, c := range []struct{ usage, bits int }{{0, 4}, {32, 4}, {32, 8}, {16, 16}} {
		g, err := DecodeAreaFlags(areaflags(16, c.usage, c.bits, value), 4)
		if err != nil {
			t.Fatalf("%d+%d bits: %v", c.usage, c.bits, err)
		}
		want := []int{1, 8, 6, 2, 8, 2, 6, 2, 8, 2}
		if g.N != 4 || g.SizeX != 1000 || g.Tiers != 4 || len(g.Runs) != len(want) {
			t.Fatalf("%d+%d bits: grid %+v", c.usage, c.bits, g)
		}
		for i := range want {
			if g.Runs[i] != want[i] {
				t.Fatalf("%d+%d bits: runs %v, want %v", c.usage, c.bits, g.Runs, want)
			}
		}
	}
	if _, err := DecodeAreaFlags(areaflags(16, 32, 8, value)[:100], 4); err == nil {
		t.Error("a cut-short file decoded")
	}
}

func TestDefaultTiers(t *testing.T) {
	for _, w := range []string{"chernarusplus", "enoch", "sakhal", "nasdara", "deerisle", "namalsk"} {
		g := defaultTiers(w)
		if g == nil || g.N != TierCells || g.Tiers < 3 || g.Source != "default" {
			t.Errorf("%s: %+v", w, g)
		}
	}
	if defaultTiers("nowhere") != nil {
		t.Error("a grid for an unknown map")
	}
}

func TestValidRuns(t *testing.T) {
	if !validRuns([]int{1, 3, 0, 1}, 2) || validRuns([]int{1, 3}, 2) || validRuns([]int{1, 4, 2}, 2) || validRuns([]int{-1, 4}, 2) {
		t.Error("validRuns")
	}
}

func TestTierNames(t *testing.T) {
	if n := ValueNames("\ufeff" + `<lists><valueflags><value name="Tier1"/><value name=" Tier2 "/><value name="Unique"/></valueflags></lists>`); len(n) != 3 || n[1] != "Tier2" || n[2] != "Unique" {
		t.Errorf("ValueNames = %v", n)
	}
	// No mission file: Livonia's built-in names, where bit 4 is Unique.
	resetSpots()
	g := defaultTiers("enoch")
	if n := tierNames("enoch", g); len(n) != g.Tiers || n[len(n)-1] != "Unique" {
		t.Errorf("enoch names = %v", n)
	}
	if n := tierNames("custom", &TierGrid{Tiers: 2}); n[0] != "Tier1" || n[1] != "Tier2" {
		t.Errorf("fallback names = %v", n)
	}
}
