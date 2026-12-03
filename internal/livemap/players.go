package livemap

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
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
	// The inventory the victim died with, kept by the mod in a file of its
	// own (ReCON asks for it with deathSave): its id ("" none), how many
	// items, and how many of them were given back.
	{"save_id", "TEXT NOT NULL DEFAULT ''"},
	{"save_items", "INTEGER NOT NULL DEFAULT 0"},
	{"restored", "INTEGER NOT NULL DEFAULT 0"},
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
	SaveID    string   `json:"saveId,omitempty"`
	SaveItems int      `json:"saveItems,omitempty"`
	Restored  int      `json:"restored,omitempty"`
}

// addKill stores a death.
func addKill(k Kill) (int64, error) {
	res, err := db.Exec(`INSERT INTO mod_kills (at, victim_guid, victim_name, killer_guid, killer_name, weapon, cause, agents, distance, x, z, save_id, save_items)
		VALUES (?, lower(?), ?, lower(?), ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.At, k.VictimGUID, k.VictimName, k.KillerGUID, k.KillerName, k.Weapon, k.Cause, k.Agents, k.Distance, k.X, k.Z, k.SaveID, k.SaveItems)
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

const killColumns = `id, at, victim_guid, victim_name, killer_guid, killer_name, weapon, cause, agents, distance, x, z, save_id, save_items, restored`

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
		if err := rows.Scan(&k.ID, &k.At, &k.VictimGUID, &k.VictimName, &k.KillerGUID, &k.KillerName, &k.Weapon, &k.Cause, &k.Agents, &k.Distance, &k.X, &k.Z, &k.SaveID, &k.SaveItems, &k.Restored); err != nil {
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
	inv, err := freshInventory(guid)
	if err != nil {
		return 0, err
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

// freshInventory asks the mod for the player's inventory now and waits for
// it (loadoutWait at most).
func freshInventory(guid string) (Inventory, error) {
	guid = strings.ToLower(guid)
	start := time.Now()
	Watch(guid, start)
	for {
		now := time.Now()
		if i, ok := InventoryOf(guid, now); ok && !i.At.Before(start) {
			return i, nil
		}
		if now.Sub(start) > loadoutWait {
			return Inventory{}, errors.New("recon-mod didn't send the inventory")
		}
		time.Sleep(200 * time.Millisecond)
	}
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

// RestoreDeath gives the player who died in kill killID back the items ids
// from the inventory the mod saved then (the mod rebuilds them from its file
// and notes them as given back). They must be online.
func RestoreDeath(killID int64, ids []int, now time.Time) (CommandStatus, error) {
	if db == nil {
		return CommandStatus{}, errors.New("no database")
	}
	var victim, save string
	err := db.QueryRow(`SELECT victim_guid, save_id FROM mod_kills WHERE id = ?`, killID).Scan(&victim, &save)
	if err == sql.ErrNoRows || (err == nil && (save == "" || victim == "")) {
		return CommandStatus{}, errors.New("nothing was saved at that death")
	}
	if err != nil {
		return CommandStatus{}, err
	}
	c, err := Queue(victim, Command{Action: "restoreDeath", Text: save, IDs: ids, Notice: "Items Restored"}, now)
	if err == nil {
		log.Printf("recon-mod: restoring %d items to %s from their inventory saved at death (%s)", len(ids), victim, save)
	}
	return c, err
}

// setRestored notes how many of a death save's items were given back.
func setRestored(save string, n int) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(`UPDATE mod_kills SET restored = ? WHERE save_id = ?`, n, save)
	return err
}

// SaveIDs is the ids of the latest n inventories the mod saved at the
// player's deaths, newest first (for the Developer page to ask for).
func SaveIDs(guid string, n int) []string {
	out := []string{}
	if db == nil {
		return out
	}
	rows, err := db.Query(`SELECT save_id FROM mod_kills WHERE victim_guid = lower(?) AND save_id != '' ORDER BY id DESC LIMIT ?`, guid, n)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}
