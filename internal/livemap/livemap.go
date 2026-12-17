package livemap

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

//go:embed templates
var templateFiles embed.FS

// staticFiles are the Live Map page's stylesheets and scripts. Each folder's
// order.txt lists its files in the order they are joined (a script may only
// use what an earlier one defines at load time).
//
//go:embed static
var staticFiles embed.FS

// bundle joins the files static/<dir>/order.txt lists into one response, so the
// page makes two requests, not fifty. The browser keeps it and asks again with
// its ETag (a hash of the content), so a new ReCON build is picked up at once.
func bundle(dir, contentType string) (http.HandlerFunc, error) {
	list, err := staticFiles.ReadFile(dir + "/order.txt")
	if err != nil {
		return nil, err
	}
	var all bytes.Buffer
	for _, name := range strings.Fields(string(list)) {
		b, err := staticFiles.ReadFile(dir + "/" + name)
		if err != nil {
			return nil, fmt.Errorf("live map: %w", err)
		}
		all.Write(b)
		all.WriteByte('\n')
	}
	body := all.Bytes()
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache") // keep it, but check the ETag first
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}, nil
}

// Host is what ReCON gives the Live Map: its database, the RCON password
// the mod must send, and the hooks to add pages, routes and nav links.
// cmd/recon/livemap.go fills it in.
type Host struct {
	DB           *sql.DB
	RCONPassword func() string
	// SaveSteamID stores a SteamID64 for a GUID ReCON has no SteamID for.
	SaveSteamID func(guid, steamID string) error
	AddRoute    func(pattern string, h http.HandlerFunc)
	AddNavLink  func(key, label, href string)
	AddQuiet    func(func(*http.Request) bool)
	// Page serves the template name in files, parsed with ReCON's base.html.
	Page func(files fs.FS, name string) http.HandlerFunc
	// SetGameDate gives Server Info the in-game date ("2026/11/20/14/05").
	SetGameDate func(func() (string, bool))
	// DataDir is ReCON's data folder; a map's tiles or picture in its
	// folder (chernarusplus/) are drawn under the Live Map's grid.
	DataDir string
	// Kick and Ban are PvE mode's kick and ban (a ban reaches an offline
	// player too; minutes 0 is permanent).
	Kick func(guid, reason string) error
	Ban  func(guid, name string, minutes int, reason string) error
}

// Start adds the Live Map page and recon-mod's API to ReCON. Call it once,
// before ReCON's web server starts.
func Start(h Host) error {
	if h.DB == nil || h.RCONPassword == nil || h.AddRoute == nil || h.Page == nil {
		return errors.New("recon-mod: ReCON didn't give the Live Map its database, RCON password, routes or pages")
	}
	// The database first: the settings below are read from it (this used to
	// be set later, by openKills, so they were never read and the first save
	// in Settings wrote the defaults over them, PvP zones included).
	db = h.DB
	// Inventories saved at death and last known ones are the mod's files
	// now (recon-mod 1.0.7): ReCON's old tables go.
	if _, err := h.DB.Exec(`DROP TABLE IF EXISTS inventory_saves; DROP TABLE IF EXISTS last_inventory`); err != nil {
		return fmt.Errorf("recon-mod: dropping its old inventory tables: %w", err)
	}
	if err := openLoadouts(h.DB); err != nil {
		return fmt.Errorf("recon-mod: creating its loadouts table: %w", err)
	}
	if err := openMapState(h.DB); err != nil {
		return fmt.Errorf("recon-mod: creating its live_map_state table: %w", err)
	}
	loadSettings()
	loadPvE()
	loadNotices()
	if err := openActivity(h.DB); err != nil {
		return fmt.Errorf("recon-mod: creating its activity tables: %w", err)
	}
	if err := openChatCars(h.DB); err != nil {
		return fmt.Errorf("recon-mod: creating its chat_vehicles table: %w", err)
	}
	if err := openKills(h.DB); err != nil {
		return fmt.Errorf("recon-mod: creating its mod_kills table: %w", err)
	}
	keySource, saveSteamID = h.RCONPassword, h.SaveSteamID
	pve.kick, pve.ban = h.Kick, h.Ban
	dataDir = h.DataDir
	moveOldMaps(dataDir, worldNow())

	page, err := fs.Sub(templateFiles, "templates")
	if err != nil {
		return err
	}
	h.AddRoute("GET /live", h.Page(page, "live.html"))
	css, err := bundle("static/css", "text/css; charset=utf-8")
	if err != nil {
		return err
	}
	js, err := bundle("static/js", "text/javascript; charset=utf-8")
	if err != nil {
		return err
	}
	h.AddRoute("GET /live/static/live.css", css) // the page's CSS and JS, each joined into one file
	h.AddRoute("GET /live/static/live.js", js)
	h.AddRoute("GET /api/mod/maps", mapList(h.DataDir))                            // the maps with a picture in the data folder
	h.AddRoute("GET /api/mod/map/{world}", mapImage(h.DataDir))                    // <world>/map.jpg|png|webp from the data folder
	h.AddRoute("GET /api/mod/map/{world}/tiles", mapTileList(h.DataDir))           // <world>/tiles.json: the tiles' levels and size
	h.AddRoute("GET /api/mod/map/{world}/tile/{level}/{file}", mapTile(h.DataDir)) // one of them: <world>/<level>/<column>_<row>.jpg
	h.AddRoute("GET /api/mod/map/{world}/calibration", calibration(h.DataDir))     // <world>/calibration.json: {"points"}
	h.AddRoute("POST /api/mod/map/{world}/calibration", setCalibration(h.DataDir)) // {"points"}: set them (none: not calibrated)
	h.AddRoute("GET /api/mod/icons", iconList(h.DataDir))                          // icons/icons.json: each item class's icon, 404 when there are none
	h.AddRoute("GET /api/mod/icon/{file}", iconImage(h.DataDir))                   // one icon: icons/<name>.png
	h.AddRoute("POST /api/mod/sync", handleModSync)                                // the mod's player data in, commands out
	h.AddRoute("GET /api/mod/gas", handleGasZones)                                 // the gas zones placed from the Live Map
	h.AddRoute("POST /api/mod/gas", handleGasAdd)                                  // {x, z, radius}: place one (kept, placed again after a restart)
	h.AddRoute("DELETE /api/mod/gas/{tag}", handleGasRemove)                       // remove one
	h.AddRoute("PATCH /api/mod/gas/{tag}", handleGasEdit)                          // {name?, radius?, offset?}: rename, resize, raise or lower one
	h.AddRoute("POST /api/mod/gas/settings", handleGasSettings)                    // {stockOff}: remove DayZ's static gas zones
	h.AddRoute("POST /api/mod/gas/groups", handleGasGroupAdd)                      // {name, arena}: a gas group
	h.AddRoute("PATCH /api/mod/gas/groups/{id}", handleGasGroupEdit)               // {name?, arena?}: rename it or tie it to an arena
	h.AddRoute("DELETE /api/mod/gas/groups/{id}", handleGasGroupRemove)            // remove it (its zones stay, in no group)
	h.AddRoute("GET /api/mod/vehicles", handleModVehicles)                         // every vehicle on the server
	h.AddRoute("GET /api/mod/eventspots", handleModEventSpots)                     // every place an event can spawn, and which are up
	h.AddRoute("POST /api/mod/players/{guid}/lookup/{what}", handleModLookupAsk)   // ask the mod for a file of theirs: itemhistory | deathsave ({"save"}) | lastinventory
	h.AddRoute("GET /api/mod/lookup/{id}", handleModLookup)                        // its status and what the mod read
	h.AddRoute("POST /api/mod/kills/{id}/restore", handleModRestoreDeath)          // {"items": [ids]}: give those back from what they died with
	h.AddRoute("GET /api/mod/placed", handleModPlaced)                             // the objects players placed
	h.AddRoute("GET /api/mod/placed/details", handleModPlacedDetails)              // several, with what is in them (?ids=1,2&ask=1)
	h.AddRoute("GET /api/mod/placed/{id}", handleModPlacedOne)                     // one, with what is in it (?ask=1)
	h.AddRoute("GET /api/mod/predators", handleModPredators)                       // bears, wolves and guard dogs
	h.AddRoute("GET /api/mod/tiers", handleModTiers)
	h.AddRoute("GET /api/mod/places", handleModPlaces)                           // the map's place names
	h.AddRoute("GET /api/mod/deaths", handleModDeaths)                           // every death in the last ?hours=
	h.AddRoute("GET /api/mod/vehicles/{id}", handleModVehicle)                   // one, with its damage zones, parts and cargo
	h.AddRoute("GET /api/mod/items", handleModItems)                             // every item the server can spawn
	h.AddRoute("GET /api/mod/players", handleModPlayers)                         // every online player's live state, the weather
	h.AddRoute("GET /api/mod/players/{guid}", handleModPlayer)                   // one player's live state, kills, commands
	h.AddRoute("POST /api/mod/players/{guid}/{action}", handleModAction)         // Actions
	h.AddRoute("POST /api/mod/world/{action}", handleModWorld)                   // WorldActions
	h.AddRoute("GET /api/mod/players/{guid}/activity", handleModActivity)        // their trail, events and stats (?hours=)
	h.AddRoute("GET /api/mod/cleanup/{id}", handleModCleanup)                    // a cleanup's status and what its search found
	h.AddRoute("GET /api/mod/settings", handleModSettings)                       // server-wide settings: {"raidAlerts"}
	h.AddRoute("POST /api/mod/settings", handleModSettingsSet)                   // set them
	h.AddRoute("GET /api/mod/pve", handlePvE)                                    // PvE mode's settings
	h.AddRoute("POST /api/mod/pve", handlePvESet)                                // replace them
	h.AddRoute("GET /api/mod/notices", handleNotices)                            // the players' popups: each kind, and what's set
	h.AddRoute("POST /api/mod/notices", handleNoticesSet)                        // change some
	h.AddRoute("GET /api/mod/gm", handleGM)                                      // the deathmatch in play
	h.AddRoute("POST /api/mod/gm/next", handleGMNext)                            // end the match (or the break) now
	h.AddRoute("GET /api/mod/loadouts", handleLoadouts)                          // deathmatch's loadouts (loadouts.json)
	h.AddRoute("PUT /api/mod/loadouts/{slot}", handleLoadoutSave)                // save one ({name, items, from})
	h.AddRoute("DELETE /api/mod/loadouts/{slot}", handleLoadoutDelete)           // remove one
	h.AddRoute("POST /api/mod/loadouts/{slot}/copy", handleLoadoutCopy)          // an online player's inventory as that slot ({guid, name})
	h.AddRoute("POST /api/mod/players/{guid}/loadout/{slot}", handleGiveLoadout) // replace what they have with a loadout
	if h.AddNavLink != nil {
		h.AddNavLink("live", "Live Map", "/live")
	}
	if h.AddQuiet != nil {
		h.AddQuiet(func(r *http.Request) bool {
			p := r.URL.Path
			return (r.Method == http.MethodPost && p == "/api/mod/sync") || // every second
				(r.Method == http.MethodGet && (p == "/live" || strings.HasPrefix(p, "/live/static/") || strings.HasPrefix(p, "/api/mod/")))
		})
	}
	if h.SetGameDate != nil {
		h.SetGameDate(func() (string, bool) {
			st, _ := Current(time.Now())
			if !st.Connected || st.Date[0] <= 0 {
				return "", false
			}
			return fmt.Sprintf("%d/%d/%d/%02d/%02d", st.Date[0], st.Date[1], st.Date[2], st.Date[3], st.Date[4]), true
		})
	}
	return nil
}

// A file ReCON can't read is logged and left out, never fatal. Each file's
// error is logged once until it changes (some files are read every request).
var badFiles sync.Map // path -> last error logged

func logBadFile(path string, err error) {
	msg := err.Error()
	if prev, ok := badFiles.Load(path); ok && prev == msg {
		return
	}
	badFiles.Store(path, msg)
	log.Printf("ignoring %s: %v", path, err)
}

// fileOK forgets a file's logged error once it reads again.
func fileOK(path string) { badFiles.Delete(path) }
