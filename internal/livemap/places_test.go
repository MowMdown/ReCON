package livemap

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestCapitalize(t *testing.T) {
	for in, want := range map[string]string{
		"refugee camp": "Refugee Camp", "Tara strait": "Tara Strait", "Bagh-e Mir": "Bagh-e Mir",
		"warehouses": "Warehouses", "Nasdar-Beton factory": "Nasdar-Beton Factory", "": "", "STAG base": "STAG Base",
	} {
		if got := capitalize(in); got != want {
			t.Errorf("capitalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLocationsFile(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	game := []Place{{Name: "factory", Type: "Local", X: 1, Z: 2}, {Name: "Vorkuta", Type: "City", X: 3, Z: 4}}

	maybeWriteLocations("Namalsk", game)
	data, err := os.ReadFile(locationsPath("namalsk"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `{"name":"Factory","type":"Local","x":1,"z":2},`) {
		t.Fatalf("one place a line, capitalized:\n%s", data)
	}

	// The admin's edit: rename, hide Vorkuta, add a place. ReCON never rewrites it.
	edited := `{"places": [{"name": "old factory", "type": "Ruin", "x": 1, "z": 2}, {"name": "Base", "type": "Local", "x": 9, "z": 9}]}`
	if err := os.WriteFile(locationsPath("namalsk"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	maybeWriteLocations("namalsk", game)
	if b, _ := os.ReadFile(locationsPath("namalsk")); string(b) != edited {
		t.Fatal("an existing locations.json was rewritten")
	}

	state.Lock()
	state.lastWorld, state.places, state.placesFor = "namalsk", nil, ""
	state.Unlock()
	t.Cleanup(func() { state.Lock(); state.lastWorld = ""; state.Unlock() })
	ps, world, sent := Places(time.Now())
	if !sent || world != "namalsk" || len(ps) != 2 || ps[0].Name != "Old Factory" || ps[0].Type != "Ruin" {
		t.Fatalf("Places with the file, mod away = %v %q %v", ps, world, sent)
	}

	// A broken file: the game's names (none here: the mod is away).
	if err := os.WriteFile(locationsPath("namalsk"), []byte(`{"places": [`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, sent := Places(time.Now()); sent {
		t.Fatal("a broken locations.json was used")
	}
}

func TestLatinName(t *testing.T) {
	for in, want := range map[string]string{
		"Chernogorsk":            "Chernogorsk", // already Latin
		"Черногорск":             "Chernogorsk",
		"Электрозаводск":         "Elektrozavodsk",
		"Новая Петровка":         "Novaya Petrovka",
		"Старый Собор":           "Stary Sobor",
		"Солнечный":              "Solnechny",
		"Тихий залив":            "Tikhiy Zaliv",
		"Черная Поляна":          "Chernaya Polyana",
		"Заболотье":              "Zabolotye",
		"Дрожжино":               "Drozhzhino",
		"Хелм":                   "Khelm",
		"Ольша":                  "Olsha",
		"военная база":           "Military Base",
		"аэродром":               "Airfield",
		"Авиационная база Выбор": "Vybor Air Base",
		"Kарьер Красная Заря":    "Krasnaya Zarya Quarry", // Latin K
		"Свято-Романовский Горнолыжный курорт": "Svyato-Romanovsky Ski Resort",
	} {
		if got := latinName(in); got != want {
			t.Errorf("latinName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLatinPlacesKeepsTheRest(t *testing.T) {
	in := []Place{{Name: "Березино", Type: "City", X: 12372, Z: 9760}}
	out := latinPlaces(in)
	if out[0] != (Place{Name: "Berezino", Type: "City", X: 12372, Z: 9760}) {
		t.Errorf("got %+v", out[0])
	}
	if in[0].Name != "Березино" {
		t.Errorf("the mod's list was changed: %+v", in[0])
	}
}
