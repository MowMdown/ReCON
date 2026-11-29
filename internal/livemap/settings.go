package livemap

import (
	"log"
	"net/http"
	"sync/atomic"
)

// The Live Map's server-wide settings, kept in live_map_state.

// raidAlerts: the mod tells a base's players when it is raided (ReCON_Raid).
var raidAlerts atomic.Bool

// RaidAlerts says whether raid alerts are on.
func RaidAlerts() bool { return raidAlerts.Load() }

// loadSettings reads the settings back (the table exists: openMapState).
func loadSettings() {
	if db == nil {
		return
	}
	var v string
	if err := db.QueryRow(`SELECT value FROM live_map_state WHERE key = 'raidAlerts'`).Scan(&v); err == nil {
		raidAlerts.Store(v == "1")
	}
}

// setRaidAlerts turns raid alerts on or off and keeps it.
func setRaidAlerts(on bool) error {
	raidAlerts.Store(on)
	if db == nil {
		return nil
	}
	v := "0"
	if on {
		v = "1"
	}
	_, err := db.Exec(`INSERT INTO live_map_state (key, value) VALUES ('raidAlerts', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, v)
	return err
}

// adminNotice is the short popup a player gets when an admin does c to
// them ("" for none: a message is its own popup, a kill needs none).
func adminNotice(c Command) string {
	onOff := func(what string) string {
		if c.Value != 0 {
			return what + " Enabled"
		}
		return what + " Disabled"
	}
	switch c.Action {
	case "heal":
		return "Healed"
	case "dry":
		return "Dried Player"
	case "god":
		return onOff("God Mode")
	case "aiIgnore":
		return onOff("AI Ignore")
	case "freeze":
		if c.Value != 0 {
			return "Player Frozen"
		}
		return "Player Unfrozen"
	case "cure":
		return map[string]string{"bleeding": "Cured: Bleeding", "legs": "Cured: Broken Legs", "unconscious": "Woken Up",
			"restrained": "Restraints Removed", "illness": "Cured: Illness"}[c.Text]
	case "curse":
		return map[string]string{"bleed": "Bleeding", "legs": "Broken Legs", "knockout": "Knocked Out"}[c.Text]
	case "teleport", "teleportTo", "back":
		return "Teleported"
	case "set":
		return "Stats Changed"
	case "spawn":
		return "Item Spawned"
	case "restore":
		return "Items Restored"
	case "condition":
		return "Item Condition Changed"
	}
	return ""
}

type modSettings struct {
	RaidAlerts bool `json:"raidAlerts"`
}

// handleModSettings serves GET /api/mod/settings.
func handleModSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, modSettings{RaidAlerts: RaidAlerts()})
}

// handleModSettingsSet serves POST /api/mod/settings {"raidAlerts"}.
func handleModSettingsSet(w http.ResponseWriter, r *http.Request) {
	var s modSettings
	if err := decodeBody(w, r, &s, 1<<10); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if err := setRaidAlerts(s.RaidAlerts); err != nil {
		log.Printf("live map: keeping the raid alert setting: %v", err)
		fail(w, http.StatusInternalServerError, "couldn't save the setting")
		return
	}
	writeJSON(w, http.StatusOK, modSettings{RaidAlerts: RaidAlerts()})
}
