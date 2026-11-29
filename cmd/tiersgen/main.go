// Command tiersgen makes the built-in loot tier grids
// (internal/livemap/tiers/<world>.json.gz) from missions' areaflags.map:
//
//	go run ./cmd/tiersgen <world>=<mission folder> ...
//	go run ./cmd/tiersgen chernarusplus=../mpmissions/dayzOffline.chernarusplus
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MowMdown/ReCON/internal/livemap"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: tiersgen <world>=<mission folder> ...")
		os.Exit(2)
	}
	for _, arg := range os.Args[1:] {
		world, dir, ok := strings.Cut(arg, "=")
		world = strings.ToLower(strings.TrimSpace(world))
		if !ok || world == "" || strings.ContainsAny(world, `/\.`) {
			fmt.Fprintf(os.Stderr, "%s: want <world>=<mission folder>\n", arg)
			os.Exit(2)
		}
		f, err := os.Open(filepath.Join(dir, "areaflags.map"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		limits, _ := os.ReadFile(filepath.Join(dir, "cfglimitsdefinition.xml"))
		names := livemap.ValueNames(string(limits))
		out, err := livemap.TierDefaultFile(f, names)
		f.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", world, err)
			os.Exit(1)
		}
		dst := filepath.Join("internal", "livemap", "tiers", world+".json.gz")
		if err := os.WriteFile(dst, out, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d KB, values %v\n", dst, (len(out)+1023)/1024, names)
	}
}
