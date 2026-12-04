package livemap

import (
	"log"
	"net/http"
	"strconv"
	"sync/atomic"
)

// The Live Map's server-wide settings, kept in live_map_state.

// raidAlerts: the mod tells a base's players when it is raided (ReCON_Raid).
var raidAlerts atomic.Bool

// RaidAlerts says whether raid alerts are on.
func RaidAlerts() bool { return raidAlerts.Load() }

// raidCooldown is the seconds a flag waits between raid alerts, as set on
// the Live Map; 0 leaves it to the mod's own setting (raidCooldown in
// ReCON.json).
var raidCooldown atomic.Int32

const maxRaidCooldown = 86400 // 1 day

// RaidCooldown is the seconds between one flag's raid alerts (0: the mod's).
func RaidCooldown() int { return int(raidCooldown.Load()) }

// loadSettings reads the settings back (the table exists: openMapState).
func loadSettings() {
	if db == nil {
		return
	}
	var v string
	if err := db.QueryRow(`SELECT value FROM live_map_state WHERE key = 'raidAlerts'`).Scan(&v); err == nil {
		raidAlerts.Store(v == "1")
	}
	if err := db.QueryRow(`SELECT value FROM live_map_state WHERE key = 'raidCooldown'`).Scan(&v); err == nil {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= maxRaidCooldown {
			raidCooldown.Store(int32(n))
		}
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

// setRaidCooldown sets the seconds between a flag's raid alerts (0: the mod's) and keeps it.
func setRaidCooldown(secs int) error {
	raidCooldown.Store(int32(secs))
	if db == nil {
		return nil
	}
	_, err := db.Exec(`INSERT INTO live_map_state (key, value) VALUES ('raidCooldown', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.Itoa(secs))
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
		return map[string]string{"bleed": "Bleeding", "legs": "Legs Broken", "knockout": "Knocked Out"}[c.Text]
	case "teleport", "teleportTo", "back":
		return "Teleported"
	case "set":
		return "Stats Changed"
	case "spawn":
		return "Item Spawned"
	case "equip":
		return "Item Equipped"
	case "restore":
		return "Items Restored"
	case "condition":
		return "Item Condition Changed"
	}
	return ""
}

type modSettings struct {
	RaidAlerts   bool `json:"raidAlerts"`
	RaidCooldown int  `json:"raidCooldown"` // seconds between a flag's alerts; 0: the mod's
}

// modSettingsSet is what POST sends: only the settings to change.
type modSettingsSet struct {
	RaidAlerts   *bool `json:"raidAlerts"`
	RaidCooldown *int  `json:"raidCooldown"`
}

func currentModSettings() modSettings {
	return modSettings{RaidAlerts: RaidAlerts(), RaidCooldown: RaidCooldown()}
}

// handleModSettings serves GET /api/mod/settings.
func handleModSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, currentModSettings())
}

// handleModSettingsSet serves POST /api/mod/settings {"raidAlerts", "raidCooldown"}:
// the settings it has are changed, the rest stay.
func handleModSettingsSet(w http.ResponseWriter, r *http.Request) {
	var s modSettingsSet
	if err := decodeBody(w, r, &s, 1<<10); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if s.RaidCooldown != nil && (*s.RaidCooldown < 0 || *s.RaidCooldown > maxRaidCooldown) {
		fail(w, http.StatusBadRequest, "the raid alert cooldown is 1 second to 1 day, or 0 for the mod's")
		return
	}
	if s.RaidAlerts != nil {
		if err := setRaidAlerts(*s.RaidAlerts); err != nil {
			log.Printf("live map: keeping the raid alert setting: %v", err)
			fail(w, http.StatusInternalServerError, "couldn't save the setting")
			return
		}
	}
	if s.RaidCooldown != nil {
		if err := setRaidCooldown(*s.RaidCooldown); err != nil {
			log.Printf("live map: keeping the raid alert cooldown: %v", err)
			fail(w, http.StatusInternalServerError, "couldn't save the setting")
			return
		}
	}
	writeJSON(w, http.StatusOK, currentModSettings())
}
