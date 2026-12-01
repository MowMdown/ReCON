package livemap

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func postModSettings(body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handleModSettingsSet(w, httptest.NewRequest(http.MethodPost, "/api/mod/settings", strings.NewReader(body)))
	return w
}

func TestRaidCooldownSetting(t *testing.T) {
	old := raidCooldown.Load()
	t.Cleanup(func() { raidCooldown.Store(old) })
	raidCooldown.Store(0)
	if got := RaidCooldown(); got != 0 {
		t.Errorf("unset cooldown = %d, want 0 (the mod's own)", got)
	}
	for _, bad := range []string{`{"raidCooldown":-5}`, `{"raidCooldown":86401}`} {
		if w := postModSettings(bad); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", bad, w.Code)
		}
	}
	if w := postModSettings(`{"raidCooldown":90}`); w.Code != http.StatusOK || RaidCooldown() != 90 {
		t.Errorf("a valid cooldown: status %d, now %d", w.Code, RaidCooldown())
	}
	if w := postModSettings(`{"raidCooldown":0}`); w.Code != http.StatusOK || RaidCooldown() != 0 {
		t.Errorf("clearing the cooldown: status %d, now %d", w.Code, RaidCooldown())
	}
	postModSettings(`{"raidCooldown":90}`)
	// A request without raidCooldown leaves it alone, and one without raidAlerts leaves that.
	before := RaidAlerts()
	if w := postModSettings(`{"raidAlerts":true}`); w.Code != http.StatusOK || RaidCooldown() != 90 {
		t.Errorf("toggle: status %d, cooldown %d, want 90", w.Code, RaidCooldown())
	}
	postModSettings(`{"raidAlerts":` + map[bool]string{true: "false", false: "true"}[before] + `}`)
	if w := postModSettings(`{"raidCooldown":60}`); w.Code != http.StatusOK || RaidAlerts() == before {
		t.Errorf("cooldown only: status %d, raid alerts changed back to %v", w.Code, RaidAlerts())
	}
	setRaidAlerts(before)
}
