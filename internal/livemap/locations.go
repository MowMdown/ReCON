package livemap

// locations.json: a map's place names as the admin wants them on the Live
// Map, in <data>/maps/<world>/locations.json. ReCON writes it the first time
// the mod sends the map's names (when the file isn't there) and never
// touches it again. Once it exists it is the list shown: edit a name or type,
// delete a line to hide a place, add a line to name one. Delete the file to
// have ReCON make it again from the game.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type locationsFile struct {
	Help   []string `json:"help"`
	Places []Place  `json:"places"`
}

var locationsHelp = []string{
	"ReCON made this from the map's place names. It is the list the Live Map shows:",
	"change a name or type, delete a line to hide a place, add a line to name one.",
	"x is meters east, z meters north. Delete this file to have ReCON make it again.",
	"Types: Capital, City, Village, Local, Marine, Hill, Camp, Ruin, RailroadStation.",
}

func locationsPath(world string) string {
	return filepath.Join(dataDir, "maps", strings.ToLower(world), "locations.json")
}

func validWorld(world string) bool {
	return world != "" && !strings.ContainsAny(world, `/\.`)
}

// capitalize upper-cases the first letter of each word, split at spaces
// only ("refugee camp": Refugee Camp; "Bagh-e Mir" stays).
func capitalize(s string) string {
	words := strings.Split(s, " ")
	for i, w := range words {
		if r, n := utf8.DecodeRuneInString(w); n > 0 && unicode.IsLower(r) {
			words[i] = string(unicode.ToUpper(r)) + w[n:]
		}
	}
	return strings.Join(words, " ")
}

func tidyPlaces(ps []Place) []Place {
	out := make([]Place, len(ps))
	for i, p := range ps {
		p.Name = capitalize(strings.TrimSpace(p.Name))
		out[i] = p
	}
	return out
}

// marshalLocations writes one place a line, so the file is easy to edit.
func marshalLocations(ps []Place) ([]byte, error) {
	var b bytes.Buffer
	help, err := json.MarshalIndent(locationsHelp, "  ", "  ")
	if err != nil {
		return nil, err
	}
	b.WriteString("{\n  \"help\": ")
	b.Write(help)
	b.WriteString(",\n  \"places\": [\n")
	for i, p := range ps {
		line, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		b.WriteString("    ")
		b.Write(line)
		if i < len(ps)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("  ]\n}\n")
	return b.Bytes(), nil
}

// maybeWriteLocations writes the map's locations.json from the names the
// mod sent, if the map has none. An existing file is never touched.
func maybeWriteLocations(world string, ps []Place) {
	world = strings.ToLower(world)
	if dataDir == "" || !validWorld(world) || len(ps) == 0 {
		return
	}
	p := locationsPath(world)
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		return
	}
	data, err := marshalLocations(tidyPlaces(ps))
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p), 0o755)
	}
	if err == nil {
		tmp := p + ".tmp"
		if err = os.WriteFile(tmp, data, 0o644); err == nil {
			err = os.Rename(tmp, p)
		}
	}
	if err != nil {
		log.Printf("recon-mod: writing locations.json for %s: %v", world, err)
		return
	}
	log.Printf("recon-mod: locations.json for %s written: %d places", world, len(ps))
}

// locationsCache holds the last locations.json read, read again when it
// changes.
var locationsCache struct {
	sync.Mutex
	path   string
	mod    time.Time
	size   int64
	places []Place
	err    error
}

// loadLocations is the map's locations.json; ok false when there is none
// or it can't be read (then the game's names are shown, and why is logged).
func loadLocations(world string) (ps []Place, ok bool) {
	if dataDir == "" || !validWorld(world) {
		return nil, false
	}
	p := locationsPath(world)
	st, err := os.Stat(p)
	if err != nil || st.Size() > 8<<20 {
		return nil, false
	}
	locationsCache.Lock()
	defer locationsCache.Unlock()
	if locationsCache.path != p || !locationsCache.mod.Equal(st.ModTime()) || locationsCache.size != st.Size() {
		locationsCache.path, locationsCache.mod, locationsCache.size = p, st.ModTime(), st.Size()
		locationsCache.places, locationsCache.err = readLocations(p)
		if locationsCache.err != nil {
			log.Printf("recon-mod: %s: %v; showing the game's place names", p, locationsCache.err)
		}
	}
	if locationsCache.err != nil {
		return nil, false
	}
	return locationsCache.places, true
}

func readLocations(p string) ([]Place, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var f locationsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("not valid JSON: %w", err)
	}
	out := make([]Place, 0, len(f.Places))
	for _, pl := range f.Places {
		if strings.TrimSpace(pl.Name) == "" {
			continue
		}
		out = append(out, pl)
	}
	return tidyPlaces(out), nil
}
