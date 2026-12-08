package livemap

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// The mod's JSON reader fills its classes from ReCON's reply, so every
// command field must be in it, even when empty.
func TestModSyncOverHTTP(t *testing.T) {
	setup(t)
	openTestDB(t)
	mux, quiet := startTest(t, "secret")
	post := func(path, body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	sync := `{"v":1,"mod":"1.1.2","key":"%s","world":"chernarusplus","year":2026,"month":11,"day":20,"hour":14,"minute":5,
		"players":[{"steamId":"76561198000000001","name":"bob","x":7500.5,"y":10,"z":7600,"alive":true,"health":100,"unconscious":false}],
		"events":[],"results":[]}`
	if code, out := post("/api/mod/sync", strings.Replace(sync, "%s", "wrong", 1)); code != http.StatusForbidden || out["ok"] != false || out["error"] == "" {
		t.Fatalf("wrong key: %d %v", code, out)
	}
	if code, out := post("/api/mod/sync", strings.Replace(sync, "%s", "secret", 1)); code != 200 || out["ok"] != true {
		t.Fatalf("sync: %d %v", code, out)
	}
	guid := battlEyeGUID(76561198000000001)
	if code, out := post("/api/mod/players/"+guid+"/message", `{"text":"hi"}`); code != 200 {
		t.Fatalf("queue: %d %v", code, out)
	}
	if code, out := post("/api/mod/players/"+guid+"/fly", `{}`); code != http.StatusBadRequest {
		t.Fatalf("unknown action: %d %v", code, out)
	}
	_, out := post("/api/mod/sync", strings.Replace(sync, "%s", "secret", 1))
	cmds, _ := out["commands"].([]any)
	if len(cmds) != 1 {
		t.Fatalf("reply %v", out)
	}
	for _, k := range []string{"id", "action", "steamId", "target", "x", "y", "z", "stat", "value", "text", "title", "seconds"} {
		if _, ok := cmds[0].(map[string]any)[k]; !ok {
			t.Errorf("command has no %q: %v", k, cmds[0])
		}
	}
	for _, k := range []string{"ok", "error", "interval", "commands", "watch"} {
		if _, ok := out[k]; !ok {
			t.Errorf("reply has no %q", k)
		}
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mod/players/"+guid, nil))
	var one map[string]any
	json.Unmarshal(rec.Body.Bytes(), &one)
	if one["live"] != true || one["kills"] != float64(0) {
		t.Errorf("player: %v", one)
	}
	// Opening them asks the mod for their inventory; what it sends comes back.
	if _, out := post("/api/mod/sync", strings.Replace(sync, "%s", "secret", 1)); fmt.Sprint(out["watch"]) != "[76561198000000001]" {
		t.Fatalf("watch: %v", out["watch"])
	}
	withInv := strings.Replace(sync, `"unconscious":false`, `"unconscious":false,"inv":1,"inventory":[{"id":3,"type":"AKM","name":"AKM","slot":"Shoulder","row":-1,"col":-1,
		"attachments":[{"id":4,"type":"Mag_AKM_30Rnd","slot":"magazine","row":-1,"col":-1,"quantity":17,"quantityMax":30,"unit":"rounds","attachments":[],"cargo":[]}],"cargo":[]}]`, 1)
	if code, out := post("/api/mod/sync", strings.Replace(withInv, "%s", "secret", 1)); code != 200 {
		t.Fatalf("sync with inventory: %d %v", code, out)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mod/players/"+guid, nil))
	var withItems struct {
		Inventory Inventory `json:"inventory"`
	}
	json.Unmarshal(rec.Body.Bytes(), &withItems)
	if it := withItems.Inventory.Items; len(it) != 1 || it[0].Slot != "Shoulder" || it[0].Attachments[0].Quantity != 17 {
		t.Errorf("inventory: %s", rec.Body.String())
	}
	if !quiet(httptest.NewRequest(http.MethodPost, "/api/mod/sync", nil)) {
		t.Error("the mod's syncs would fill the log")
	}
}

// startTest starts the panel with a stand-in for ReCON and returns its
// routes and request-log filter.
func startTest(t *testing.T, password string) (*http.ServeMux, func(*http.Request) bool) {
	t.Helper()
	mux := http.NewServeMux()
	var quiet func(*http.Request) bool
	var nav []string
	err := Start(Host{
		DB:           db,
		RCONPassword: func() string { return password },
		AddRoute:     func(p string, h http.HandlerFunc) { mux.HandleFunc(p, h) },
		AddNavLink:   func(key, label, href string) { nav = append(nav, href) },
		AddQuiet:     func(f func(*http.Request) bool) { quiet = f },
		Page: func(files fs.FS, name string) http.HandlerFunc {
			if _, err := fs.Stat(files, name); err != nil {
				t.Errorf("page %s: %v", name, err)
			}
			return func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("page")) }
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(nav) != 1 || nav[0] != "/live" {
		t.Errorf("nav %v", nav)
	}
	t.Cleanup(func() { keySource = func() string { return "" } })
	return mux, quiet
}

// DayZ may write true/false as 1/0: both read. A sync ReCON can't read is
// answered with the reason.
func TestSyncFlagsAndBadJSON(t *testing.T) {
	setup(t)
	openTestDB(t)
	mux, _ := startTest(t, "secret")
	post := func(body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mod/sync", strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	code, out := post(`{"v":1,"mod":"1.1.2","key":"secret","world":"enoch","weather":{"timeFrozen":1},
		"players":[{"steamId":"76561198000000001","name":"a","alive":1,"unconscious":0,"restrained":false,
			"inventory":[{"id":5,"type":"Apple","slot":"","row":0,"col":1,"flip":1,"attachments":[],"cargo":[]}]}],
		"results":[{"id":1,"ok":1,"error":""}]}`)
	if code != 200 || out["ok"] != true {
		t.Fatalf("1/0 flags: %d %v", code, out)
	}
	if p, ok := PlayerOf(battlEyeGUID(76561198000000001), time.Now()); !ok || !bool(p.Alive) || bool(p.Unconscious) {
		t.Errorf("player %+v", p)
	}
	code, out = post(`{"v":1,"mod":"1.1.2","key":"secret","players":[{"alive":"maybe"}]}`)
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "couldn't read") {
		t.Errorf("bad JSON: %d %v", code, out)
	}
}

// The page links the two bundles, and each bundle's order.txt lists exactly the
// files in its folder.
func TestLivePageBundles(t *testing.T) {
	page, err := os.ReadFile("templates/live.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"/live/static/live.css", "/live/static/live.js"} {
		if !strings.Contains(string(page), ref) {
			t.Errorf("live.html doesn't link %s", ref)
		}
	}
	for dir, ext := range map[string]string{"static/css": ".css", "static/js": ".js"} {
		list, err := staticFiles.ReadFile(dir + "/order.txt")
		if err != nil {
			t.Fatal(err)
		}
		listed := map[string]bool{}
		for _, name := range strings.Fields(string(list)) {
			if listed[name] {
				t.Errorf("%s/order.txt lists %s twice", dir, name)
			}
			listed[name] = true
		}
		sub, _ := fs.Sub(staticFiles, dir)
		fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ext) {
				if !listed[p] {
					t.Errorf("%s/%s is not in order.txt, so the page never loads it", dir, p)
				}
				delete(listed, p)
			}
			return nil
		})
		for name := range listed {
			t.Errorf("%s/order.txt lists %s, which doesn't exist", dir, name)
		}
	}
}

// A bundle is one response with an ETag, and answers 304 to a repeat request.
func TestBundleServesETag(t *testing.T) {
	h, err := bundle("static/js", "text/javascript; charset=utf-8")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("GET", "/live/static/live.js", nil))
	etag := rec.Header().Get("ETag")
	if rec.Code != 200 || etag == "" || rec.Body.Len() < 1000 {
		t.Fatalf("first: %d, etag %q, %d bytes", rec.Code, etag, rec.Body.Len())
	}
	req := httptest.NewRequest("GET", "/live/static/live.js", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	h(rec, req)
	if rec.Code != 304 {
		t.Errorf("repeat with the ETag: %d, want 304", rec.Code)
	}
}

// Start reads the saved settings: PvP zones and raid alerts survive a
// restart (a fresh process, where db isn't set yet).
func TestStartLoadsSavedSettings(t *testing.T) {
	setup(t)
	openTestDB(t)
	if err := openMapState(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO live_map_state (key, value) VALUES ('pve', '{"mode":"mixed","zones":[{"id":1,"name":"Tisy","x":1000,"z":1000,"radius":100,"buffer":10}]}'), ('raidAlerts', '1')`); err != nil {
		t.Fatal(err)
	}
	d := db
	db = nil
	raidAlerts.Store(false)
	pve.Lock()
	pve.s = PvESettings{}
	pve.Unlock()
	t.Cleanup(func() { db = d })
	mux := http.NewServeMux()
	if err := Start(Host{DB: d, RCONPassword: func() string { return "" }, AddRoute: func(p string, h http.HandlerFunc) { mux.HandleFunc(p, h) },
		AddNavLink: func(key, label, href string) {}, AddQuiet: func(func(*http.Request) bool) {},
		Page: func(fs.FS, string) http.HandlerFunc { return func(http.ResponseWriter, *http.Request) {} }}); err != nil {
		t.Fatal(err)
	}
	if s := PvE(); s.Mode != pveMixed || len(s.Zones) != 1 || s.Zones[0].Name != "Tisy" || s.Zones[0].Buffer != 10 {
		t.Errorf("PvE after a restart: %+v", s)
	}
	if !RaidAlerts() {
		t.Error("raid alerts were lost on restart")
	}
}
