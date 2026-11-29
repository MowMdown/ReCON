package livemap

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// db is ReCON's database; recon-mod keeps its own table in it (mod_kills).
var db *sql.DB

// killsSchema is recon-mod's table: the deaths the mod reported. killer_guid
// is empty for the environment, an infected or an animal, and the victim's
// own GUID for a suicide.
const killsSchema = `
CREATE TABLE IF NOT EXISTS mod_kills (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at DATETIME NOT NULL,
	victim_guid TEXT NOT NULL,
	victim_name TEXT NOT NULL,
	killer_guid TEXT NOT NULL,
	killer_name TEXT NOT NULL,
	weapon TEXT NOT NULL,
	distance REAL NOT NULL,
	x REAL NOT NULL,
	z REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mod_kills_victim ON mod_kills(victim_guid);
CREATE INDEX IF NOT EXISTS idx_mod_kills_killer ON mod_kills(killer_guid);`

// killsColumns are columns added since the table was made, added to it if
// it hasn't them yet.
var killsColumns = []struct{ name, def string }{
	{"cause", "TEXT NOT NULL DEFAULT ''"},
	{"agents", "INTEGER NOT NULL DEFAULT 0"},
}

// openKills creates the table if needed (or adds the columns it lacks) and
// uses d from then on.
func openKills(d *sql.DB) error {
	if _, err := d.Exec(killsSchema); err != nil {
		return err
	}
	have := map[string]bool{}
	rows, err := d.Query(`SELECT name FROM pragma_table_info('mod_kills')`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		have[n] = true
	}
	rows.Close()
	for _, c := range killsColumns {
		if !have[c.name] {
			if _, err := d.Exec(`ALTER TABLE mod_kills ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
				return err
			}
		}
	}
	db = d
	return nil
}

// Kill is one death recon-mod reported.
type Kill struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	VictimGUID string    `json:"victimGuid"`
	VictimName string    `json:"victimName"`
	KillerGUID string    `json:"killerGuid"` // "" for the environment, an infected or an animal
	KillerName string    `json:"killerName"`
	Weapon     string    `json:"weapon"` // class name: a weapon, a vehicle, an infected...
	// Cause is what killed them, as the mod tells it: player, suicide,
	// admin, vehicle, infected, animal, explosion, trap, fall, fire,
	// drowned, bleeding, dehydration, starvation, cold, illness; "" when it
	// couldn't tell.
	Cause     string   `json:"cause"`
	Agents    int      `json:"-"`
	Illnesses []string `json:"illnesses"` // what Agents names
	Distance  float64  `json:"distance"`
	X         float64  `json:"x"`
	Z         float64  `json:"z"`
}

// addKill stores a death.
func addKill(k Kill) (int64, error) {
	res, err := db.Exec(`INSERT INTO mod_kills (at, victim_guid, victim_name, killer_guid, killer_name, weapon, cause, agents, distance, x, z)
		VALUES (?, lower(?), ?, lower(?), ?, ?, ?, ?, ?, ?, ?)`,
		k.At, k.VictimGUID, k.VictimName, k.KillerGUID, k.KillerName, k.Weapon, k.Cause, k.Agents, k.Distance, k.X, k.Z)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// killCounts is a player's kills of other players (suicides aside) and deaths.
func killCounts(guid string) (kills, deaths int, err error) {
	err = db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM mod_kills WHERE killer_guid = lower(?1) AND victim_guid != killer_guid AND victim_guid != ''),
		(SELECT COUNT(*) FROM mod_kills WHERE victim_guid = lower(?1))`, guid).Scan(&kills, &deaths)
	return
}

const killColumns = `id, at, victim_guid, victim_name, killer_guid, killer_name, weapon, cause, agents, distance, x, z`

// queryKills runs a query for killColumns, newest first, stopping at the
// first kill before since.
func queryKills(since time.Time, query string, args ...any) ([]Kill, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Kill{}
	for rows.Next() {
		var k Kill
		if err := rows.Scan(&k.ID, &k.At, &k.VictimGUID, &k.VictimName, &k.KillerGUID, &k.KillerName, &k.Weapon, &k.Cause, &k.Agents, &k.Distance, &k.X, &k.Z); err != nil {
			return nil, err
		}
		if k.At.Before(since) {
			break
		}
		k.Illnesses = Illnesses(k.Agents)
		out = append(out, k)
	}
	return out, rows.Err()
}

// deathsSince is every death since then, newest first (at most limit).
func deathsSince(since time.Time, limit int) ([]Kill, error) {
	return queryKills(since, `SELECT `+killColumns+` FROM mod_kills ORDER BY id DESC LIMIT ?`, limit)
}

// killsOf is the latest limit deaths a player was in, as killer or victim,
// newest first.
func killsOf(guid string, limit int) ([]Kill, error) {
	return queryKills(time.Time{}, `SELECT `+killColumns+` FROM mod_kills
		WHERE victim_guid = lower(?1) OR killer_guid = lower(?1) ORDER BY id DESC LIMIT ?2`, guid, limit)
}

// This part keeps each player's last known inventory in the database, so
// it outlives their logout and a restart (the Developer page and the
// player dialog show it). The mod sends a player's inventory while ReCON
// watches them (their dialog is open, or every 5 minutes: pollInventories)
// and with a kill, so "last known" is the newest of those.

const lastInvSchema = `
CREATE TABLE IF NOT EXISTS last_inventory (
	guid  TEXT PRIMARY KEY,
	at    INTEGER NOT NULL,
	why   TEXT NOT NULL,
	items BLOB NOT NULL,
	count INTEGER NOT NULL
)`

func openLastInv(d *sql.DB) error {
	_, err := d.Exec(lastInvSchema)
	return err
}

// lastInvSent is what was last written for each player (a hash of the
// items, and when), so an unchanged inventory isn't rewritten every sync.
var lastInvSent = struct {
	sync.Mutex
	m map[string]lastInvMark
}{m: map[string]lastInvMark{}}

type lastInvMark struct {
	sum [32]byte
	at  time.Time
}

// lastInvRefresh is how often an unchanged inventory's time is rewritten.
const lastInvRefresh = 5 * time.Minute

// saveLastInventory writes a player's inventory as their last known one;
// why is "watched" or "death".
func saveLastInventory(guid, why string, items []Item, at time.Time) error {
	if db == nil {
		return nil
	}
	guid = strings.ToLower(guid)
	raw, err := json.Marshal(items)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(append([]byte(why+"\n"), raw...))
	lastInvSent.Lock()
	prev, ok := lastInvSent.m[guid]
	if ok && prev.sum == sum && at.Sub(prev.at) < lastInvRefresh {
		lastInvSent.Unlock()
		return nil
	}
	lastInvSent.m[guid] = lastInvMark{sum, at}
	lastInvSent.Unlock()

	blob, err := gzipBytes(raw)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO last_inventory (guid, at, why, items, count) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (guid) DO UPDATE SET at = excluded.at, why = excluded.why, items = excluded.items, count = excluded.count`,
		guid, at.Unix(), why, blob, countItems(items))
	if err != nil {
		lastInvSent.Lock()
		delete(lastInvSent.m, guid) // try again next time
		lastInvSent.Unlock()
	}
	return err
}

// LastInv is a player's last known inventory: when, why ("watched": read
// while they were online; "death": what they died with), how many items
// (all levels) and the items.
type LastInv struct {
	At    time.Time `json:"at"`
	Why   string    `json:"why"`
	Count int       `json:"count"`
	Items []Item    `json:"items"`
}

// LastInventory is a player's last known inventory (ok false: none kept).
func LastInventory(guid string) (inv LastInv, ok bool, err error) {
	if db == nil {
		return inv, false, nil
	}
	var at int64
	var blob []byte
	err = db.QueryRow(`SELECT at, why, count, items FROM last_inventory WHERE guid = lower(?)`, guid).
		Scan(&at, &inv.Why, &inv.Count, &blob)
	if err == sql.ErrNoRows {
		return inv, false, nil
	}
	if err != nil {
		return inv, false, err
	}
	if inv.Items, err = unpackItems(blob); err != nil {
		return inv, false, err
	}
	inv.At = time.Unix(at, 0)
	return inv, true, nil
}

// invPollEvery is how old a player's last known inventory may get before
// the mod is asked for it again; pollPerSync how many are asked for in one
// sync (spread out, so a full server isn't read at once).
const (
	invPollEvery = 5 * time.Minute
	pollPerSync  = 2
	pollRetry    = 30 * time.Second
)

var invPolled = struct {
	sync.Mutex
	m map[string]time.Time // last asked, by GUID
}{m: map[string]time.Time{}}

// pollInventories picks the online players (guid -> SteamID) whose last
// known inventory is the oldest and over invPollEvery old, at most
// pollPerSync, not asked in the last pollRetry.
func pollInventories(online map[string]string, now time.Time) []string {
	if db == nil {
		return nil
	}
	type cand struct {
		guid, steam string
		at          time.Time
	}
	var cs []cand
	lastInvSent.Lock()
	invPolled.Lock()
	for g, steam := range online {
		at := lastInvSent.m[g].at // zero: not this run
		if now.Sub(at) < invPollEvery || now.Sub(invPolled.m[g]) < pollRetry {
			continue
		}
		cs = append(cs, cand{g, steam, at})
	}
	sort.Slice(cs, func(i, j int) bool {
		return cs[i].at.Before(cs[j].at) || (cs[i].at.Equal(cs[j].at) && cs[i].guid < cs[j].guid)
	})
	var out []string
	for _, c := range cs {
		if len(out) == pollPerSync {
			break
		}
		invPolled.m[c.guid] = now
		out = append(out, c.steam)
	}
	for g := range invPolled.m {
		if _, ok := online[g]; !ok {
			delete(invPolled.m, g)
		}
	}
	invPolled.Unlock()
	lastInvSent.Unlock()
	return out
}

// This part keeps each mod's and admin's loadout (!save), apart from the
// inventories saved at death: one per player, given back by !equip (their
// gear replaced, every item pristine).

const loadoutSchema = `
CREATE TABLE IF NOT EXISTS loadouts (
	guid  TEXT PRIMARY KEY,
	at    INTEGER NOT NULL,
	items BLOB NOT NULL,
	count INTEGER NOT NULL
)`

func openLoadouts(d *sql.DB) error {
	_, err := d.Exec(loadoutSchema)
	return err
}

// ErrNoLoadout is !equip without a !save first.
var ErrNoLoadout = errors.New("no loadout saved")

// loadoutWait is how long !save waits for the mod to send the inventory.
var loadoutWait = 5 * time.Second

// SaveLoadout reads the player's inventory now (asking the mod for it) and
// keeps it as their loadout; it returns how many items (all levels).
func SaveLoadout(guid string) (int, error) {
	if db == nil {
		return 0, errors.New("no database")
	}
	guid = strings.ToLower(guid)
	start := time.Now()
	Watch(guid, start)
	var inv Inventory
	for {
		now := time.Now()
		if i, ok := InventoryOf(guid, now); ok && !i.At.Before(start) {
			inv = i
			break
		}
		if now.Sub(start) > loadoutWait {
			return 0, errors.New("recon-mod didn't send your inventory")
		}
		time.Sleep(200 * time.Millisecond)
	}
	blob, err := gzipJSON(inv.Items)
	if err != nil {
		return 0, err
	}
	n := countItems(inv.Items)
	_, err = db.Exec(`INSERT INTO loadouts (guid, at, items, count) VALUES (?, ?, ?, ?)
		ON CONFLICT (guid) DO UPDATE SET at = excluded.at, items = excluded.items, count = excluded.count`,
		guid, inv.At.Unix(), blob, n)
	return n, err
}

// Loadout is a player's saved loadout (ErrNoLoadout: none).
func Loadout(guid string) ([]Item, int, error) {
	if db == nil {
		return nil, 0, ErrNoLoadout
	}
	var blob []byte
	var n int
	err := db.QueryRow(`SELECT items, count FROM loadouts WHERE guid = lower(?)`, guid).Scan(&blob, &n)
	if err == sql.ErrNoRows {
		return nil, 0, ErrNoLoadout
	}
	if err != nil {
		return nil, 0, err
	}
	items, err := unpackItems(blob)
	return items, n, err
}

// EquipLoadout replaces the player's gear with their loadout, every item
// pristine; it returns how many items.
func EquipLoadout(guid string, now time.Time) (int, error) {
	items, n, err := Loadout(guid)
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, errors.New("your saved loadout is empty")
	}
	if _, err := Queue(guid, Command{Action: "restore", Items: noNulls(items), Condition: "pristine", Clear: true}, now); err != nil {
		return 0, err
	}
	return n, nil
}

// This part keeps a copy of each player's inventory at their death (the
// mod sends it with the kill), for an admin to give chosen items back after
// a hacker or a griefer killed them. Copies are kept INVENTORY_KEEP_DAYS
// days (7 by default).

const invSavesSchema = `
CREATE TABLE IF NOT EXISTS inventory_saves (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	guid     TEXT NOT NULL,
	at       INTEGER NOT NULL,
	reason   TEXT NOT NULL,
	kill_id  INTEGER NOT NULL DEFAULT 0,
	items    BLOB NOT NULL,
	count    INTEGER NOT NULL,
	restored TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS inventory_saves_guid ON inventory_saves (guid, at)`

// keepSaves is how long a copy is kept.
var keepSaves = time.Duration(envInt("INVENTORY_KEEP_DAYS", 7)) * 24 * time.Hour

func envInt(name string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && n > 0 {
		return n
	}
	return def
}

func openInvSaves(d *sql.DB) error {
	_, err := d.Exec(invSavesSchema)
	return err
}

// SaveInfo is one saved copy, as the list shows it.
type SaveInfo struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	Reason   string    `json:"reason"` // death
	KillID   int64     `json:"killId"`
	Items    int       `json:"items"`    // how many, all levels
	Restored int       `json:"restored"` // how many of them were given back
}

// Save is a copy with its items, and the item ids already given back.
type Save struct {
	SaveInfo
	GUID        string `json:"guid"`
	Items       []Item `json:"items"`
	RestoredIDs []int  `json:"restoredIds"`
}

// gzipJSON is v as gzipped JSON, the way the item tables store items.
func gzipJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return gzipBytes(raw)
}

func gzipBytes(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(raw)
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// unpackItems reads items stored by gzipJSON.
func unpackItems(blob []byte) ([]Item, error) {
	zr, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	var items []Item
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func countItems(items []Item) int {
	n := 0
	for _, it := range items {
		n += 1 + countItems(it.Attachments) + countItems(it.Cargo)
	}
	return n
}

// saveDeath keeps the inventory a player died with.
func saveDeath(guid string, killID int64, items []Item, at time.Time) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	blob, err := gzipJSON(items)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO inventory_saves (guid, at, reason, kill_id, items, count) VALUES (lower(?), ?, 'death', ?, ?, ?)`,
		guid, at.Unix(), killID, blob, countItems(items))
	return err
}

// InventorySaves is a player's saved copies, newest first.
func InventorySaves(guid string) []SaveInfo {
	out := []SaveInfo{}
	if db == nil {
		return out
	}
	rows, err := db.Query(`SELECT id, at, reason, kill_id, count, restored FROM inventory_saves WHERE guid = lower(?) ORDER BY at DESC, id DESC`, guid)
	if err != nil {
		log.Printf("recon-mod: reading saved inventories: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var s SaveInfo
		var at int64
		var restored string
		if err := rows.Scan(&s.ID, &at, &s.Reason, &s.KillID, &s.Items, &restored); err != nil {
			continue
		}
		s.At = time.Unix(at, 0)
		var ids []int
		json.Unmarshal([]byte(restored), &ids)
		s.Restored = len(ids)
		out = append(out, s)
	}
	return out
}

// ErrNoSave: no such saved copy (or it was cleaned up).
var ErrNoSave = errors.New("that saved inventory isn't kept any more")

// InventorySave is one copy with its items.
func InventorySave(id int64) (Save, error) {
	var s Save
	if db == nil {
		return s, ErrNoSave
	}
	var at int64
	var blob []byte
	var restored string
	err := db.QueryRow(`SELECT id, guid, at, reason, kill_id, count, items, restored FROM inventory_saves WHERE id = ?`, id).
		Scan(&s.ID, &s.GUID, &at, &s.Reason, &s.KillID, &s.SaveInfo.Items, &blob, &restored)
	if err == sql.ErrNoRows {
		return s, ErrNoSave
	}
	if err != nil {
		return s, err
	}
	s.At = time.Unix(at, 0)
	if s.Items, err = unpackItems(blob); err != nil {
		return s, err
	}
	json.Unmarshal([]byte(restored), &s.RestoredIDs)
	if s.RestoredIDs == nil {
		s.RestoredIDs = []int{}
	}
	s.Restored = len(s.RestoredIDs)
	return s, nil
}

// cleanupSaves removes copies older than keepSaves.
func cleanupSaves(now time.Time) {
	if db == nil {
		return
	}
	if _, err := db.Exec(`DELETE FROM inventory_saves WHERE at < ?`, now.Add(-keepSaves).Unix()); err != nil {
		log.Printf("recon-mod: removing old saved inventories: %v", err)
	}
}

// handleModSaves serves GET /api/mod/players/{guid}/saves.
func handleModSaves(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "saves": InventorySaves(r.PathValue("guid"))})
}

// handleModSave serves GET /api/mod/saves/{id}.
func handleModSave(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s, err := InventorySave(id)
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "save": s})
}

// pruneSelected is what to give back from a saved inventory: each selected
// item with its selected attachments and contents. A selected item whose
// container or parent wasn't selected comes back on its own (loose).
func pruneSelected(items []Item, sel map[int]bool) []Item {
	kept, loose := pruneItems(items, sel)
	return append(kept, loose...)
}

func pruneItems(items []Item, sel map[int]bool) (kept, loose []Item) {
	for _, it := range items {
		ka, la := pruneItems(it.Attachments, sel)
		kc, lc := pruneItems(it.Cargo, sel)
		if sel[it.ID] {
			c := it
			c.Attachments, c.Cargo = ka, kc
			kept = append(kept, c)
			loose = append(append(loose, la...), lc...)
		} else {
			loose = append(append(append(append(loose, ka...), kc...), la...), lc...)
		}
	}
	return kept, loose
}

// RestoreSaved gives the player back the selected items (by id) from a
// saved inventory, and notes them as given back. They must be online.
func RestoreSaved(id int64, itemIDs []int, now time.Time) (CommandStatus, error) {
	if len(itemIDs) == 0 {
		return CommandStatus{}, errors.New("pick the items to give back")
	}
	s, err := InventorySave(id)
	if err != nil {
		return CommandStatus{}, err
	}
	sel := map[int]bool{}
	for _, i := range itemIDs {
		sel[i] = true
	}
	tree := pruneSelected(s.Items, sel)
	if len(tree) == 0 {
		return CommandStatus{}, errors.New("none of those items are in that saved inventory")
	}
	// Worn: a death restore makes up for a bug or a cheater, so gear ruined
	// in the fight comes back usable.
	c, err := Queue(s.GUID, Command{Action: "restore", Items: noNulls(tree), Condition: "worn"}, now)
	if err != nil {
		return c, err
	}
	done := map[int]bool{}
	all := []int{}
	for _, i := range append(s.RestoredIDs, ids(tree)...) {
		if !done[i] {
			done[i] = true
			all = append(all, i)
		}
	}
	sort.Ints(all)
	rec, _ := json.Marshal(all)
	if _, err := db.Exec(`UPDATE inventory_saves SET restored = ? WHERE id = ?`, string(rec), id); err != nil {
		log.Printf("recon-mod: noting a restore: %v", err)
	}
	log.Printf("recon-mod: restoring %d items to %s from their inventory saved %s", countItems(tree), s.GUID, s.At.Format(time.DateTime))
	return c, nil
}

// noNulls makes every attachments and cargo list [] rather than null (the
// mod reads them into arrays).
func noNulls(items []Item) []Item {
	out := make([]Item, len(items))
	for i, it := range items {
		it.Attachments, it.Cargo = noNulls(it.Attachments), noNulls(it.Cargo)
		out[i] = it
	}
	return out
}

func ids(items []Item) []int {
	var out []int
	for _, it := range items {
		out = append(out, it.ID)
		out = append(out, ids(it.Attachments)...)
		out = append(out, ids(it.Cargo)...)
	}
	return out
}

// handleModRestore serves POST /api/mod/saves/{id}/restore {"items": [ids]}.
func handleModRestore(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Items []int `json:"items"`
	}
	if err := decodeBody(w, r, &req, 1<<20); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	c, err := RestoreSaved(id, req.Items, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "command": c})
}
