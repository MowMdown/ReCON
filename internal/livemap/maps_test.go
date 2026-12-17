package livemap

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The map the mod last reported is kept, so the page can show its picture
// while the mod isn't connected, even after ReCON restarts.
func TestLastWorldRemembered(t *testing.T) {
	setup(t)
	openTestDB(t)
	now := time.Now()
	r := syncReq()
	r.World = "DeerIsle"
	Sync(r, now)
	reset() // ReCON restarts: nothing in memory
	if err := openMapState(db); err != nil {
		t.Fatal(err)
	}
	st, _ := Current(now)
	if st.Connected || st.World != "deerisle" {
		t.Errorf("after a restart: connected %v, world %q; want the last map, deerisle", st.Connected, st.World)
	}
}

func TestMapsInDataFolder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "deerisle", "tiles.json"), `{}`)
	writeFile(t, filepath.Join(dir, "chernarusplus", "map.jpg"), "x")
	writeFile(t, filepath.Join(dir, "notes.txt"), "x")
	writeFile(t, filepath.Join(dir, "empty", "readme"), "x")
	writeFile(t, filepath.Join(dir, "icons", "map.png"), "x") // the data folder's own
	if got := mapsIn(dir); !reflect.DeepEqual(got, []string{"chernarusplus", "deerisle"}) {
		t.Errorf("got %v", got)
	}
	if got := mapsIn(filepath.Join(dir, "none")); len(got) != 0 {
		t.Errorf("no folder: %v", got)
	}
}

func TestMapTiles(t *testing.T) {
	dir := t.TempDir()
	tiles := filepath.Join(dir, "namalsk")
	os.MkdirAll(filepath.Join(tiles, "3"), 0o755)
	os.WriteFile(filepath.Join(tiles, "tiles.json"), []byte(`{"px":4000,"tile":500,"levels":4,"ext":"jpg"}`), 0o644)
	os.WriteFile(filepath.Join(tiles, "3", "7_2.jpg"), []byte("jpeg 7_2"), 0o644)
	os.WriteFile(filepath.Join(tiles, "3", "notes.txt"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "enoch"), 0o755)
	os.WriteFile(filepath.Join(dir, "enoch", "tiles.json"), []byte(`{"px":0}`), 0o644)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/mod/map/{world}/tiles", mapTileList(dir))
	mux.HandleFunc("GET /api/mod/map/{world}/tile/{level}/{file}", mapTile(dir))
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}

	w := get("/api/mod/map/Namalsk/tiles")
	for _, want := range []string{`"px":4000`, `"tile":500`, `"levels":4`, `"ext":"jpg"`, `"version":"`} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("tiles: %d %s, want %s", w.Code, w.Body, want)
		}
	}
	for _, world := range []string{"chernarusplus", "enoch"} {
		if get("/api/mod/map/"+world+"/tiles").Code != 404 {
			t.Errorf("%s (no tiles, or a bad tiles.json): not 404", world)
		}
	}
	if w := get("/api/mod/map/namalsk/tile/3/7_2.jpg?v=1"); w.Code != 200 || w.Body.String() != "jpeg 7_2" {
		t.Errorf("a tile: %d %q", w.Code, w.Body)
	}
	for _, bad := range []string{
		"/api/mod/map/namalsk/tile/3/2_2.jpg",   // not there
		"/api/mod/map/namalsk/tile/3/notes.txt", // not a tile
		"/api/mod/map/namalsk/tile/3/..%2F..%2Fp.db",
		"/api/mod/map/namalsk/tile/..%2F3/7_2.jpg",
		"/api/mod/map/namalsk/tile/x/7_2.jpg",
		"/api/mod/map/..%2Fx/tile/0/0_0.jpg",
	} {
		if c := get(bad).Code; c != 404 {
			t.Errorf("%s: %d, want 404", bad, c)
		}
	}
}

// Item icons are served from the data folder's icons/ when pbotool put them
// there; without them the list is 404 and the page keeps its labeled blocks.
func TestIcons(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/mod/icons", iconList(dir))
	mux.HandleFunc("GET /api/mod/icon/{file}", iconImage(dir))
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if c := get("/api/mod/icons").Code; c != 404 {
		t.Fatalf("no icons folder: %d, want 404", c)
	}
	icons := filepath.Join(dir, "icons")
	os.MkdirAll(icons, 0o755)
	os.WriteFile(filepath.Join(icons, "icons.json"), []byte(`{"classes":{"BandageDressing":"medicalbandage","Apple":"../food"}}`), 0o644)
	os.WriteFile(filepath.Join(icons, "medicalbandage.png"), []byte("png bandage"), 0o644)
	os.WriteFile(filepath.Join(icons, "notes.txt"), []byte("x"), 0o644)

	w := get("/api/mod/icons")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `"bandagedressing":"medicalbandage"`) || !strings.Contains(body, `"version":"`) {
		t.Fatalf("list: %d %s", w.Code, body)
	}
	if strings.Contains(body, "apple") {
		t.Errorf("list kept a bad icon name: %s", body)
	}
	if w := get("/api/mod/icon/medicalbandage.png?v=1"); w.Code != 200 || w.Body.String() != "png bandage" {
		t.Errorf("an icon: %d %q", w.Code, w.Body)
	}
	for _, bad := range []string{
		"/api/mod/icon/food.png",  // not there
		"/api/mod/icon/notes.txt", // not an icon
		"/api/mod/icon/..%2Fplayers.db",
		"/api/mod/icon/Medicalbandage.png",
	} {
		if c := get(bad).Code; c != 404 {
			t.Errorf("%s: %d, want 404", bad, c)
		}
	}
}

func TestCalibration(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/mod/map/{world}/calibration", calibration(dir))
	mux.HandleFunc("POST /api/mod/map/{world}/calibration", setCalibration(dir))
	file := filepath.Join(dir, "deerisle", "calibration.json")
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}

	if w := do("GET", "/api/mod/map/deerisle/calibration", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"points":[]`) {
		t.Fatalf("not calibrated: %d %s", w.Code, w.Body)
	}
	pts := `{"points":[{"x":6904,"z":1553,"u":0.4181,"v":0.9},{"x":12000,"z":9000,"u":0.73,"v":0.45}]}`
	if w := do("POST", "/api/mod/map/DeerIsle/calibration", pts); w.Code != 200 {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/api/mod/map/deerisle/calibration", ""); !strings.Contains(w.Body.String(), `{"x":12000,"z":9000,"u":0.73,"v":0.45}`) {
		t.Errorf("after set: %s", w.Body)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), `"x": 12000`) {
		t.Errorf("the file: %s %v", b, err)
	}
	if w := do("GET", "/api/mod/map/enoch/calibration", ""); !strings.Contains(w.Body.String(), `"points":[]`) {
		t.Errorf("another map: %s", w.Body)
	}
	for _, bad := range []string{
		`{"points":[{"x":1,"z":1,"u":0,"v":0},{"x":2,"z":2,"u":0,"v":0},{"x":3,"z":3,"u":0,"v":0}]}`,
		`{"points":[{"x":1,"z":1,"u":5,"v":0}]}`,
		`{"points":`,
	} {
		if w := do("POST", "/api/mod/map/deerisle/calibration", bad); w.Code != 400 {
			t.Errorf("%s: %d, want 400", bad, w.Code)
		}
	}
	if w := do("POST", "/api/mod/map/..%2Fx/calibration", `{"points":[]}`); w.Code != 404 {
		t.Errorf("a bad world: %d", w.Code)
	}
	if w := do("POST", "/api/mod/map/deerisle/calibration", `{"points":[]}`); w.Code != 200 {
		t.Fatalf("reset: %d", w.Code)
	}
	if w := do("GET", "/api/mod/map/deerisle/calibration", ""); !strings.Contains(w.Body.String(), `"points":[]`) {
		t.Errorf("after reset: %s", w.Body)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("reset left the file")
	}
	os.WriteFile(file, []byte("not json"), 0o644)
	if w := do("GET", "/api/mod/map/deerisle/calibration", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"points":[]`) {
		t.Errorf("a broken file: %d %s", w.Code, w.Body)
	}
}

func TestMoveOldMaps(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "maps", "deerisle", "tiles.json"), `{}`)
	writeFile(t, filepath.Join(dir, "maps", "Namalsk.png"), "png")
	writeFile(t, filepath.Join(dir, "maps", "enoch", "locations.json"), "old")
	writeFile(t, filepath.Join(dir, "maps", "enoch", "vehicles.json"), "v")
	writeFile(t, filepath.Join(dir, "enoch", "locations.json"), "new") // already moved: kept
	writeFile(t, filepath.Join(dir, gasFile), "gas")
	writeFile(t, filepath.Join(dir, loadoutFile), "loadouts")
	moveOldMaps(dir, "deerisle")
	for p, want := range map[string]string{
		"deerisle/tiles.json":       "{}",
		"namalsk/map.png":           "png",
		"enoch/locations.json":      "new",
		"enoch/vehicles.json":       "v",
		"maps/enoch/locations.json": "old",
		"deerisle/" + gasFile:       "gas",
		"deerisle/" + loadoutFile:   "loadouts",
	} {
		if b, err := os.ReadFile(filepath.Join(dir, p)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v, want %q", p, b, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "maps", "deerisle")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("maps/deerisle is still there: %v", err)
	}

	// No map known yet: gas zones and loadouts stay at the top.
	dir = t.TempDir()
	writeFile(t, filepath.Join(dir, gasFile), "gas")
	moveOldMaps(dir, "")
	if _, err := os.Stat(filepath.Join(dir, gasFile)); err != nil {
		t.Errorf("gaszones.json moved without a map: %v", err)
	}
}
