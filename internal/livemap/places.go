package livemap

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

// locations.json: a map's place names as the admin wants them on the Live
// Map, in <data>/maps/<world>/locations.json. ReCON writes it the first time
// the mod sends the map's names (when the file isn't there) and never
// touches it again. Once it exists it is the list shown: edit a name or type,
// delete a line to hide a place, add a line to name one. Delete the file to
// have ReCON make it again from the game.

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
			logBadFile(p, fmt.Errorf("%v; showing the game's place names", locationsCache.err))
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

// The mod sends the map's place names in the DayZ server's language, so a
// server running in Russian sends Черногорск for Chernogorsk. latinName
// writes such a name in Latin letters, the way the English map spells them
// (Chernogorsk, Elektrozavodsk, Stary Sobor); a name with no Cyrillic in it
// is left as it is.

// placeEnglish is the English for names that are ordinary Russian words
// rather than names, matched in lower case after the whole name is trimmed.
var placeEnglish = map[string]string{
	"военная база":                         "Military Base",
	"аэродром":                             "Airfield",
	"авиационная база выбор":               "Vybor Air Base",
	"карьер красная заря":                  "Krasnaya Zarya Quarry",
	"свято-романовский горнолыжный курорт": "Svyato-Romanovsky Ski Resort",
	"сквсч биатлон арена":                  "SKVSCh Biathlon Arena",
}

// cyrLatin is each lower-case Russian letter in Latin letters.
var cyrLatin = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "yo",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
	'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g",
}

// latinLookalike is the Latin letter a Cyrillic one is sometimes typed as
// (Kарьер starts with a Latin K), for matching placeEnglish.
var latinLookalike = map[rune]rune{
	'a': 'а', 'c': 'с', 'e': 'е', 'k': 'к', 'o': 'о', 'p': 'р', 'x': 'х', 'y': 'у',
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

// latinName is name in Latin letters (see above).
func latinName(name string) string {
	if !hasCyrillic(name) {
		return name
	}
	key := []rune(strings.ToLower(strings.TrimSpace(name)))
	for i, r := range key {
		if c, ok := latinLookalike[r]; ok {
			key[i] = c
		}
	}
	if en, ok := placeEnglish[string(key)]; ok {
		return en
	}
	rs := []rune(name)
	var b strings.Builder
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		lower := unicode.ToLower(r)
		lat, ok := cyrLatin[lower]
		if !ok {
			b.WriteRune(r)
			continue
		}
		var next rune
		if i+1 < len(rs) {
			next = unicode.ToLower(rs[i+1])
		}
		switch {
		// ый and ий end a word as y and iy: Stary, Tikhiy.
		case (lower == 'ы' || lower == 'и') && next == 'й':
			if lower == 'ы' {
				lat = "y"
			} else {
				lat = "iy"
			}
			i++
		// е after ь or ъ is ye: Заболотье, Zabolotye.
		case lower == 'е' && i > 0 && (unicode.ToLower(rs[i-1]) == 'ь' || unicode.ToLower(rs[i-1]) == 'ъ'):
			lat = "ye"
		}
		if lat == "" {
			continue
		}
		// A capital letter, or the first letter of a word, starts with a
		// capital: Черная Поляна, Chernaya Polyana; Зеленая гора, Zelenaya Gora.
		startsWord := i == 0 || !unicode.IsLetter(rs[i-1]) && rs[i-1] != '\''
		if unicode.IsUpper(r) || startsWord {
			lat = strings.ToUpper(lat[:1]) + lat[1:]
		}
		b.WriteString(lat)
	}
	return b.String()
}

// latinPlaces is places with their names in Latin letters.
func latinPlaces(ps []Place) []Place {
	out := make([]Place, len(ps))
	for i, p := range ps {
		p.Name = latinName(p.Name)
		out[i] = p
	}
	return out
}
