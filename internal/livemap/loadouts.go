package livemap

// loadouts.go is deathmatch's loadouts: loadouts.json in the map's folder
// (<data>/<world>),
// numbered slots each with a name and the items given (in the mod's item
// shape). An admin can edit the file by hand (ReCON reads it again when it
// changes) or use the Live Map's Loadouts tab: copy an online player's
// inventory into a slot, then rename, renumber or delete it.

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	loadoutFile      = "loadouts.json"
	loadoutMaxSlot   = 99
	loadoutMaxName   = 40
	loadoutMaxItems  = 400 // all levels
	loadoutMaxDepth  = 8   // item in item in item...
	loadoutBodyLimit = 1 << 20
)

// DMLoadout is one slot of loadouts.json.
type DMLoadout struct {
	Slot  string `json:"slot"`
	Name  string `json:"name"`
	Items []Item `json:"items"`
	Count int    `json:"count"` // items, all levels
}

// loadItem is an item as loadouts.json keeps it: only what giving it uses.
type loadItem struct {
	Type        string     `json:"type"`
	Slot        string     `json:"slot,omitempty"`
	Quantity    float64    `json:"quantity,omitempty"`
	QuantityMax float64    `json:"quantityMax,omitempty"`
	Liquid      int        `json:"liquid,omitempty"`
	Pos         []int      `json:"pos,omitempty"`  // in cargo: row, column, turned (0 or 1); none: anywhere free
	Ammo        string     `json:"ammo,omitempty"` // a magazine's (or internal magazine's) rounds
	Attachments []loadItem `json:"attachments,omitempty"`
	Cargo       []loadItem `json:"cargo,omitempty"`
}

type loadFileSlot struct {
	Name  string     `json:"name"`
	Items []loadItem `json:"items"`
}

func toLoadItems(items []Item) []loadItem {
	out := make([]loadItem, 0, len(items))
	for _, it := range items {
		li := loadItem{Type: it.Type, Slot: it.Slot, Quantity: it.Quantity, QuantityMax: it.QuantityMax, Liquid: it.Liquid, Ammo: it.Ammo,
			Attachments: toLoadItems(it.Attachments), Cargo: toLoadItems(it.Cargo)}
		if it.Slot == "" && it.Row >= 0 && it.Col >= 0 {
			flip := 0
			if it.Flip {
				flip = 1
			}
			li.Pos = []int{it.Row, it.Col, flip}
		}
		out = append(out, li)
	}
	return out
}

func fromLoadItems(items []loadItem) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		x := Item{Type: it.Type, Slot: it.Slot, Quantity: it.Quantity, QuantityMax: it.QuantityMax, Liquid: it.Liquid, Ammo: it.Ammo,
			Row: -1, Col: -1, Attachments: fromLoadItems(it.Attachments), Cargo: fromLoadItems(it.Cargo)}
		if len(it.Pos) == 3 && it.Pos[0] >= 0 && it.Pos[1] >= 0 {
			x.Row, x.Col, x.Flip = it.Pos[0], it.Pos[1], it.Pos[2] == 1
		}
		out = append(out, x)
	}
	return out
}

// ld is loadouts.json as last read. Never take gm's lock while holding it.
var ld struct {
	sync.Mutex
	m     map[string]DMLoadout
	mod   time.Time
	err   string
	tried bool
	path  string // the file they were read from (each map has its own)
}

func loadoutPath() string { return worldFile(loadoutFile) }

// loadoutsNow is loadouts.json (slot: loadout), read again when the file
// changes, and what is wrong with it ("": nothing) (ld locked).
func loadoutsNow() (map[string]DMLoadout, string) {
	if p := loadoutPath(); p != ld.path {
		ld.path, ld.tried = p, false // another map: read its own
	}
	fi, err := os.Stat(ld.path)
	if err != nil {
		if !ld.tried || ld.err == "" {
			log.Printf("deathmatch: no %s in the map's folder; players keep their own gear", loadoutFile)
		}
		ld.m, ld.err, ld.mod, ld.tried = nil, "no "+loadoutFile+" in the map's folder yet", time.Time{}, true
		return nil, ld.err
	}
	if ld.tried && fi.ModTime().Equal(ld.mod) {
		return ld.m, ld.err
	}
	ld.tried, ld.mod = true, fi.ModTime()
	b, err := os.ReadFile(ld.path)
	var raw map[string]loadFileSlot
	if err == nil {
		err = json.Unmarshal(b, &raw)
	}
	if err != nil {
		log.Printf("deathmatch: reading %s: %v", loadoutFile, err)
		ld.m, ld.err = nil, loadoutFile+" is unreadable: "+err.Error()
		return nil, ld.err
	}
	m := map[string]DMLoadout{}
	for k, v := range raw {
		items := fromLoadItems(v.Items)
		m[k] = DMLoadout{Slot: k, Name: strings.TrimSpace(v.Name), Items: items, Count: countItems(items)}
	}
	ld.m, ld.err = m, ""
	log.Printf("deathmatch: %d loadouts in %s", len(m), loadoutFile)
	return m, ""
}

// loadoutList is every slot, numbers in order (empty ones too, for the Live
// Map), and what is wrong with the file.
func loadoutList() ([]DMLoadout, string) {
	ld.Lock()
	m, e := loadoutsNow()
	ld.Unlock()
	out := make([]DMLoadout, 0, len(m))
	for _, l := range m {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return slotLess(out[i].Slot, out[j].Slot) })
	return out, e
}

func slotLess(a, b string) bool {
	x, ea := strconv.Atoi(a)
	y, eb := strconv.Atoi(b)
	if ea == nil && eb == nil {
		return x < y
	}
	return a < b
}

// loadoutSlots is the slots that give something, in order.
func loadoutSlots() []string {
	l, _ := loadoutList()
	var out []string
	for _, x := range l {
		if len(x.Items) > 0 {
			out = append(out, x.Slot)
		}
	}
	return out
}

// loadoutLabels is the slots that give something, as chat shows them ("1
// Sniper", or "1" with no name).
func loadoutLabels() []string {
	l, _ := loadoutList()
	out := []string{}
	for _, x := range l {
		if len(x.Items) == 0 {
			continue
		}
		if x.Name != "" {
			out = append(out, x.Slot+" "+x.Name)
		} else {
			out = append(out, x.Slot)
		}
	}
	return out
}

// loadoutItems is slot's items (nil: no such slot, or it's empty).
func loadoutItems(slot string) []Item {
	ld.Lock()
	m, _ := loadoutsNow()
	ld.Unlock()
	return m[slot].Items
}

// writeLoadouts saves m as loadouts.json (a new file, then moved over the
// old, so a reader never sees half of it) and reads it again (ld locked).
func writeLoadouts(m map[string]DMLoadout) error {
	out := map[string]loadFileSlot{}
	for k, l := range m {
		out[k] = loadFileSlot{Name: l.Name, Items: toLoadItems(l.Items)}
	}
	b, err := json.MarshalIndent(out, "", "\t")
	if err != nil {
		return err
	}
	p := loadoutPath()
	if p == "" {
		return errNoMap
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	ld.tried = false // read it back, even within the same second
	return nil
}

// fillMagazines sets every magazine whose capacity is known (quantityMax:
// a copied one) to full, in place: loadouts give full magazines.
func fillMagazines(items []Item) {
	kinds := map[string]string{}
	if cat, ok := Catalog(time.Now()); ok {
		for _, c := range cat {
			kinds[c.Type] = c.Kind
		}
	}
	work := []*[]Item{&items}
	for len(work) > 0 {
		list := *work[len(work)-1]
		work = work[:len(work)-1]
		for i := range list {
			it := &list[i]
			mag := kinds[it.Type] == "magazine" || it.Slot == "magazine" || strings.HasPrefix(strings.ToLower(it.Type), "mag_")
			if mag && it.QuantityMax > 0 {
				it.Quantity = it.QuantityMax
			}
			work = append(work, &it.Attachments, &it.Cargo)
		}
	}
}

var loadoutTypeRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,80}$`)

// checkLoadout cleans a loadout from the Live Map and says what is wrong.
func checkLoadout(l *DMLoadout) error {
	n, err := strconv.Atoi(l.Slot)
	if err != nil || n < 1 || n > loadoutMaxSlot {
		return errors.New("the loadout number is 1 to 99")
	}
	l.Slot = strconv.Itoa(n)
	l.Name = strings.TrimSpace(l.Name)
	if len(l.Name) > loadoutMaxName {
		return errors.New("the name is 40 characters at most")
	}
	if l.Items == nil {
		l.Items = []Item{}
	}
	type at struct {
		items []Item
		depth int
	}
	count, work := 0, []at{{l.Items, 1}}
	for len(work) > 0 {
		w := work[len(work)-1]
		work = work[:len(work)-1]
		if w.depth > loadoutMaxDepth {
			return errors.New("items are nested too deep")
		}
		for i := range w.items {
			it := &w.items[i]
			count++
			if !loadoutTypeRe.MatchString(it.Type) {
				return errors.New("an item has no class name, or a bad one")
			}
			if it.Quantity < 0 || it.QuantityMax < 0 {
				return errors.New(it.Type + ": a quantity can't be negative")
			}
			work = append(work, at{it.Attachments, w.depth + 1}, at{it.Cargo, w.depth + 1})
		}
	}
	if count > loadoutMaxItems {
		return errors.New("400 items at most")
	}
	fillMagazines(l.Items)
	l.Count = count
	return nil
}

// saveLoadout puts l in its slot (from: the slot it had, if it moved).
func saveLoadout(l DMLoadout, from string) (DMLoadout, error) {
	if err := checkLoadout(&l); err != nil {
		return DMLoadout{}, err
	}
	ld.Lock()
	defer ld.Unlock()
	cur, e := loadoutsNow()
	if e != "" && cur == nil && ld.mod != (time.Time{}) {
		return DMLoadout{}, errors.New(e + " (fix or remove it first)")
	}
	m := map[string]DMLoadout{}
	for k, v := range cur {
		m[k] = v
	}
	if from != "" && from != l.Slot {
		if _, taken := m[l.Slot]; taken {
			return DMLoadout{}, errors.New("loadout " + l.Slot + " already exists")
		}
		delete(m, from)
	}
	m[l.Slot] = l
	return l, writeLoadouts(m)
}

// handleLoadouts serves GET /api/mod/loadouts.
func handleLoadouts(w http.ResponseWriter, r *http.Request) {
	l, e := loadoutList()
	writeJSON(w, http.StatusOK, map[string]any{"loadouts": l, "error": e})
}

// handleLoadoutSave serves PUT /api/mod/loadouts/{slot}: {name, items,
// from} (from: its old number, to move it).
func handleLoadoutSave(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name  string `json:"name"`
		Items []Item `json:"items"`
		From  string `json:"from"`
	}
	if err := decodeBody(w, r, &b, loadoutBodyLimit); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	l, err := saveLoadout(DMLoadout{Slot: r.PathValue("slot"), Name: b.Name, Items: b.Items}, b.From)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// handleLoadoutDelete serves DELETE /api/mod/loadouts/{slot}.
func handleLoadoutDelete(w http.ResponseWriter, r *http.Request) {
	slot := r.PathValue("slot")
	ld.Lock()
	defer ld.Unlock()
	cur, _ := loadoutsNow()
	if _, ok := cur[slot]; !ok {
		fail(w, http.StatusNotFound, "no loadout "+slot)
		return
	}
	m := map[string]DMLoadout{}
	for k, v := range cur {
		if k != slot {
			m[k] = v
		}
	}
	if err := writeLoadouts(m); err != nil {
		log.Printf("deathmatch: writing %s: %v", loadoutFile, err)
		fail(w, http.StatusInternalServerError, "couldn't save "+loadoutFile)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleLoadoutCopy serves POST /api/mod/loadouts/{slot}/copy: {guid,
// name}: the online player's inventory now, as that slot.
func handleLoadoutCopy(w http.ResponseWriter, r *http.Request) {
	var b struct {
		GUID string `json:"guid"`
		Name string `json:"name"`
	}
	if err := decodeBody(w, r, &b, 1<<12); err != nil || b.GUID == "" {
		fail(w, http.StatusBadRequest, "pick a player")
		return
	}
	inv, err := freshInventory(b.GUID)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	if len(inv.Items) == 0 {
		fail(w, http.StatusBadRequest, "they carry nothing")
		return
	}
	l, err := saveLoadout(DMLoadout{Slot: r.PathValue("slot"), Name: b.Name, Items: fromLoadItems(toLoadItems(inv.Items))}, "")
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// handleGiveLoadout serves POST /api/mod/players/{guid}/loadout/{slot}:
// replace what the player has with that loadout (as deathmatch gives it).
func handleGiveLoadout(w http.ResponseWriter, r *http.Request) {
	slot := r.PathValue("slot")
	c := gmGive(slot)
	if c == nil {
		fail(w, http.StatusNotFound, "no loadout "+slot)
		return
	}
	c.Notice = "Loadout Given"
	cs, err := Queue(r.PathValue("guid"), *c, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "command": cs})
}
