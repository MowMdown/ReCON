package livemap

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/MowMdown/ReCON/internal/datadir"
)

// This part lets the Live Map show its map without the mod: the map the
// mod last reported is kept in the database (so it survives a restart), and
// the data folder's map pictures can be listed.

const mapStateSchema = `
CREATE TABLE IF NOT EXISTS live_map_state (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
)`

// openMapState creates the table if needed and reads the last map back.
func openMapState(d *sql.DB) error {
	if _, err := d.Exec(mapStateSchema); err != nil {
		return err
	}
	var w string
	if err := d.QueryRow(`SELECT value FROM live_map_state WHERE key = 'world'`).Scan(&w); err != nil && err != sql.ErrNoRows {
		return err
	}
	state.Lock()
	state.lastWorld = w
	state.Unlock()
	mapWorld.Store(w)
	return nil
}

// mapWorld is state.lastWorld, readable without state locked: gas zones
// and loadouts, whose files are in the map's folder, run under that lock.
var mapWorld atomic.Value // string

// worldNow is the map the mod last reported (lowercase), "" before any.
func worldNow() string {
	w, _ := mapWorld.Load().(string)
	return w
}

// errNoMap is why a map's file can't be saved before the mod has said which
// map it is.
var errNoMap = errors.New("the map isn't known yet: connect recon-mod first")

// worldFile is file in the current map's folder, "" while no map is known.
func worldFile(file string) string {
	d, ok := tileDir(dataDir, worldNow())
	if !ok {
		return ""
	}
	return filepath.Join(d, file)
}

// saveLastWorld keeps the map the mod reported (lowercase).
func saveLastWorld(w string) {
	if db == nil {
		return
	}
	if _, err := db.Exec(`INSERT INTO live_map_state (key, value) VALUES ('world', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, w); err != nil {
		log.Printf("recon-mod: keeping the map's name: %v", err)
	}
}

// mapsIn is the maps with a picture in the data folder: a map's folder
// (<world>/) with tiles (tiles.json) or a whole picture (map.jpg|jpeg|png|
// webp), lowercase, sorted.
func mapsIn(dataDir string) []string {
	out := []string{}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	for _, e := range entries {
		d, ok := tileDir(dataDir, e.Name())
		if !e.IsDir() || !ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "tiles.json")); err != nil && mapPicture(d) == "" {
			continue
		}
		if n := strings.ToLower(e.Name()); !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// pictureExts are the whole map picture's file types, in the order looked for.
var pictureExts = []string{".jpg", ".jpeg", ".png", ".webp"}

// mapPicture is a map folder's whole picture (map.jpg|jpeg|png|webp), ""
// when it has none.
func mapPicture(dir string) string {
	for _, ext := range pictureExts {
		p := filepath.Join(dir, "map"+ext)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// moveOldMaps moves what older versions kept in the data folder's maps
// folder into each map's own folder (maps/<world>/* into <world>/,
// maps/<world>.jpg to <world>/map.jpg) and removes the emptied maps folder;
// then gaszones.json and loadouts.json from the top of the data folder into
// the last map's folder, once a map is known.
func moveOldMaps(dataDir, world string) {
	old := filepath.Join(dataDir, "maps")
	entries, _ := os.ReadDir(old)
	for _, e := range entries {
		from := filepath.Join(old, e.Name())
		if e.IsDir() {
			to, ok := tileDir(dataDir, e.Name())
			if !ok {
				continue
			}
			if _, err := os.Stat(to); err != nil {
				datadir.Move(from, to) // the whole folder
				continue
			}
			files, _ := os.ReadDir(from) // into the one already there
			for _, f := range files {
				datadir.Move(filepath.Join(from, f.Name()), filepath.Join(to, f.Name()))
			}
			os.Remove(from) // only once it is empty
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if to, ok := tileDir(dataDir, strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))); ok && slices.Contains(pictureExts, ext) {
			datadir.Move(from, filepath.Join(to, "map"+ext))
		}
	}
	os.Remove(old) // only once it is empty
	if d, ok := tileDir(dataDir, world); ok {
		for _, f := range []string{gasFile, loadoutFile} {
			datadir.Move(filepath.Join(dataDir, f), filepath.Join(d, f))
		}
	}
}

// mapList serves GET /api/mod/maps: the maps with a picture in the data folder.
func mapList(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "maps": mapsIn(dataDir)})
	}
}

// A map's picture can be sliced into tiles (satmap does it,
// github.com/MowMdown/satmap): <world>/<level>/<column>_<row>.jpg and
// <world>/tiles.json in the data folder. Level 0 is the whole map in one tile, each level
// after it twice the detail; the page draws only the tiles in view from
// the least detailed level that is sharp enough. ReCON only lists and
// serves them.

// tileInfo is <world>/tiles.json, as satmap writes it.
type tileInfo struct {
	Px     int    `json:"px"`     // the picture's width and height
	Tile   int    `json:"tile"`   // a tile's width and height (those on the east and south edges can be narrower)
	Levels int    `json:"levels"` // levels 0 to Levels-1
	Ext    string `json:"ext"`    // the tiles' file extension
}

var tileFile = regexp.MustCompile(`^\d{1,4}_\d{1,4}\.(jpg|jpeg|png|webp)$`)

var tileLevel = regexp.MustCompile(`^\d{1,2}$`)

// ownFolders are the data folder's folders that are not a map's.
var ownFolders = map[string]bool{"databases": true, "steamtables": true, "icons": true, "@recon": true}

// tileDir is a map's folder in the data folder, <world> (lowercase); false
// when world can't be one (empty, a path, or one of ownFolders).
func tileDir(dataDir, world string) (string, bool) {
	world = strings.ToLower(world)
	if dataDir == "" || world == "" || strings.ContainsAny(world, `/\.`) || ownFolders[world] {
		return "", false
	}
	return filepath.Join(dataDir, world), true
}

// mapTileList answers GET /api/mod/map/{world}/tiles: <world>/tiles.json
// ("px", "tile", "levels", "ext") and a "version" for the tiles' URLs, 404
// when there are no tiles.
func mapTileList(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dir, ok := tileDir(dataDir, r.PathValue("world"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(dir, "tiles.json")
		b, err := os.ReadFile(p)
		st, err2 := os.Stat(p)
		var info tileInfo
		if err != nil || err2 != nil {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				logBadFile(p, err)
			}
			http.NotFound(w, r)
			return
		}
		if err := json.Unmarshal(b, &info); err != nil {
			logBadFile(p, err)
			http.NotFound(w, r)
			return
		}
		if info.Px <= 0 || info.Tile <= 0 || info.Levels < 1 || info.Levels > 20 || !tileFile.MatchString("0_0."+info.Ext) {
			logBadFile(p, errors.New("px, tile, levels or ext is missing or out of range"))
			http.NotFound(w, r)
			return
		}
		fileOK(p)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		json.NewEncoder(w).Encode(map[string]any{"px": info.Px, "tile": info.Tile, "levels": info.Levels, "ext": info.Ext,
			"version": strconv.FormatInt(st.ModTime().Unix(), 36)})
	}
}

// mapTile serves one tile, GET /api/mod/map/{world}/tile/{level}/{file}.
func mapTile(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dir, ok := tileDir(dataDir, r.PathValue("world"))
		level, file := r.PathValue("level"), r.PathValue("file")
		if !ok || !tileLevel.MatchString(level) || !tileFile.MatchString(strings.ToLower(file)) {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(dir, level, file)
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable") // the page adds ?v=<version>
		http.ServeFile(w, r, p)
	}
}

// A map's picture can be calibrated: a point is where a player was (x, z,
// as the mod reported) and where on the picture they really were (u from
// its west edge, v from its north edge, each 0 to 1). The page works out
// from them where the picture lies: one point shifts it, two far apart set
// its size too. ReCON keeps them in <world>/calibration.json, next to
// the map's tiles (satmap leaves it there when it slices the map again).

const calFile = "calibration.json"

// CalPoint is one calibration point.
type CalPoint struct {
	X float64 `json:"x"`
	Z float64 `json:"z"`
	U float64 `json:"u"`
	V float64 `json:"v"`
}

const maxCalPoints = 2

// calibration answers GET /api/mod/map/{world}/calibration: {"points": [...]},
// none when the map isn't calibrated.
func calibration(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dir, ok := tileDir(dataDir, r.PathValue("world"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "points": loadCalibration(dir)})
	}
}

// setCalibration answers POST /api/mod/map/{world}/calibration
// {"points": [...]}: the map's points from now on (none: not calibrated).
func setCalibration(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dir, ok := tileDir(dataDir, r.PathValue("world"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Points []CalPoint `json:"points"`
		}
		if err := decodeBody(w, r, &body, 4096); err != nil {
			fail(w, http.StatusBadRequest, "bad JSON: "+err.Error())
			return
		}
		if err := checkCalibration(body.Points); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := saveCalibration(dir, body.Points); err != nil {
			fail(w, http.StatusInternalServerError, "saving the calibration: "+err.Error()+" (is the map's folder writable?)")
			return
		}
		if body.Points == nil {
			body.Points = []CalPoint{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "points": body.Points})
	}
}

func checkCalibration(pts []CalPoint) error {
	if len(pts) > maxCalPoints {
		return errors.New("at most 2 points")
	}
	for _, p := range pts {
		for _, f := range []float64{p.X, p.Z, p.U, p.V} {
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return errors.New("a point isn't a number")
			}
		}
		if math.Abs(p.X) > 1e6 || math.Abs(p.Z) > 1e6 || p.U < -1 || p.U > 2 || p.V < -1 || p.V > 2 {
			return errors.New("a point is off the map")
		}
	}
	return nil
}

// loadCalibration is the points in dir's calibration file, none if there
// isn't one (or it can't be read).
func loadCalibration(dir string) []CalPoint {
	var pts []CalPoint
	p := filepath.Join(dir, calFile)
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return []CalPoint{}
	}
	if err == nil {
		err = json.Unmarshal(b, &pts)
	}
	if err == nil && pts != nil {
		err = checkCalibration(pts)
	}
	if err != nil || pts == nil {
		if err != nil {
			logBadFile(p, err)
		}
		return []CalPoint{}
	}
	fileOK(p)
	return pts
}

// saveCalibration writes the points to dir's calibration file (making the
// folder if need be), or removes it when there are none.
func saveCalibration(dir string, pts []CalPoint) error {
	p := filepath.Join(dir, calFile)
	if len(pts) == 0 {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	js, _ := json.MarshalIndent(pts, "", "\t")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(js, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// mapImage serves a map's whole picture, <world>/map.jpg (404 when there is
// none: the page then draws the grid alone).
func mapImage(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, ok := tileDir(dataDir, r.PathValue("world"))
		p := ""
		if ok {
			p = mapPicture(d)
		}
		if p == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=300")
		http.ServeFile(w, r, p)
	}
}

// Item icons: pbotool icons writes the game's inventory icons to the data
// folder's icons/ as <name>.png, with icons.json ({"classes": {"<item class,
// lowercase>": "<name>"}}). They come from the game's files, so ReCON doesn't
// ship them: without the folder, items stay labeled blocks.

var iconFile = regexp.MustCompile(`^[a-z0-9_]{1,64}\.png$`)

// iconList answers GET /api/mod/icons: {"classes", "version"} (version: for
// the icons' URLs), 404 when there are no icons.
func iconList(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if dataDir == "" {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(dataDir, "icons", "icons.json")
		b, err := os.ReadFile(p)
		st, err2 := os.Stat(p)
		if err != nil || err2 != nil {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				logBadFile(p, err)
			}
			http.NotFound(w, r)
			return
		}
		var list struct {
			Classes map[string]string `json:"classes"`
		}
		if err := json.Unmarshal(b, &list); err != nil {
			logBadFile(p, err)
			http.NotFound(w, r)
			return
		}
		classes := make(map[string]string, len(list.Classes))
		for c, name := range list.Classes {
			if iconFile.MatchString(name + ".png") {
				classes[strings.ToLower(c)] = name
			}
		}
		fileOK(p)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		json.NewEncoder(w).Encode(map[string]any{"classes": classes, "version": strconv.FormatInt(st.ModTime().Unix(), 36)})
	}
}

// iconImage serves one icon, GET /api/mod/icon/{file} (<name>.png).
func iconImage(dataDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		file := r.PathValue("file")
		if dataDir == "" || !iconFile.MatchString(file) {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(dataDir, "icons", file)
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable") // the page adds ?v=<version>
		http.ServeFile(w, r, p)
	}
}
