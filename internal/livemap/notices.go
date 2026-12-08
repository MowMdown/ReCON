package livemap

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"
)

// The popups game modes show players. Each has a header and a body, set on
// the Live Map's Notices tab (kept in live_map_state as "notices"); an empty
// one is its default. {words} in braces are filled in when it's sent.

// noticeDef is one kind of notice: its defaults, and the {words} it fills in.
type noticeDef struct {
	Key   string `json:"key"`
	Group string `json:"group"`
	Label string `json:"label"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Vars  string `json:"vars,omitempty"` // the {words} it fills in, e.g. "{name} {kills}"
}

const gameVar = "{game}" // the arena games' headers: Deathmatch, King of the Hill, Capture the Flag

var noticeDefs = []noticeDef{
	{"zoneEnter", "PvE", "Entering a PvP zone", pveWarnTitle, "Entering PvP Zone", ""},
	{"zoneLeave", "PvE", "Leaving a PvP zone", pveWarnTitle, "Leaving PvP Zone", ""},
	{"hitWarn", "PvE", "Hit warning", pveWarnTitle, "No Killing Allowed", ""},
	{"punish_kill", "PvE", "Punished: death", pvePunishTitle, "Instant Death", ""},
	{"punish_legs", "PvE", "Punished: broken legs", pvePunishTitle, "Broken Legs", ""},
	{"punish_knockout", "PvE", "Punished: knocked out", pvePunishTitle, "Unconscious", ""},
	{"punish_freeze", "PvE", "Punished: frozen", pvePunishTitle, "Frozen", ""},
	{"punish_ruin", "PvE", "Punished: gear ruined", pvePunishTitle, "Gear Ruined", ""},
	{"punish_drain", "PvE", "Punished: stats drained", pvePunishTitle, "Stats Drained", ""},
	{"teleportBack", "PvE", "Victim sent back", pveTeleportTitle, "Returning you in 5...", ""},

	{"gmJoin", "Arena games", "Joining", gameVar, "Teleporting you to game area", "{game}"},
	{"gmMatch", "Arena games", "Match starts", gameVar, "Match on: {arena}", "{game} {arena}"},
	{"arenaLeaving", "Arena games", "Leaving the arena", gameVar, "Leaving the arena: back in {secs} s or you're returned", "{game} {secs}"},
	{"arenaBack", "Arena games", "Back in the arena", gameVar, "Back in the arena", "{game}"},
	{"arenaReturned", "Arena games", "Returned to the arena", gameVar, "Returned to the arena", "{game}"},

	{"dmKills", "Deathmatch", "Kill count", gameVar, "Kills: {kills}", "{game} {kills}"},
	{"dmWinner", "Deathmatch", "Winner", gameVar, "Winner: {name} with {kills}", "{game} {name} {kills}"},
	{"dmNone", "Deathmatch", "No kills", gameVar, "Match over: no kills", "{game}"},

	{"kothEnter", "King of the Hill", "On the hill", gameVar, "Entering KotH Zone", "{game}"},
	{"kothHeld", "King of the Hill", "Time held (each minute)", gameVar, "On the hill: {time}", "{game} {time}"},
	{"kothWinner", "King of the Hill", "Winner", gameVar, "Winner: {name} with {time} on the hill", "{game} {name} {time}"},
	{"kothWinners", "King of the Hill", "Tie", gameVar, "Winners: {names} with {time} on the hill", "{game} {names} {time}"},
	{"kothNone", "King of the Hill", "Nobody held it", gameVar, "Match over: nobody held the hill", "{game}"},

	{"ctfWinner", "Capture the Flag", "Winner", gameVar, "Winner: {name} raised the flag at {flag}", "{game} {name} {flag}"},
	{"ctfNobody", "Capture the Flag", "Flag up, nobody near", gameVar, "Match over: a flag went up at {flag}, but nobody was near it", "{game} {flag}"},
	{"ctfNone", "Capture the Flag", "No flag went up", gameVar, "Match over: no flag went up", "{game}"},
}

var noticeByKey = func() map[string]noticeDef {
	m := make(map[string]noticeDef, len(noticeDefs))
	for _, d := range noticeDefs {
		m[d.Key] = d
	}
	return m
}()

const (
	noticeTitleMax = 64
	noticeTextMax  = 256
)

// NoticeText is a notice as set: "" keeps that part's default.
type NoticeText struct {
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
}

var notices struct {
	sync.Mutex
	set map[string]NoticeText
}

// loadNotices reads the saved notices (none: every one is its default).
func loadNotices() {
	m := map[string]NoticeText{}
	if db != nil {
		var v string
		if err := db.QueryRow(`SELECT value FROM live_map_state WHERE key = 'notices'`).Scan(&v); err == nil {
			if err := json.Unmarshal([]byte(v), &m); err != nil || checkNotices(m) != nil {
				log.Printf("live map: the saved notices are unreadable; using the defaults")
				m = map[string]NoticeText{}
			}
		}
	}
	notices.Lock()
	notices.set = m
	notices.Unlock()
}

// checkNotices trims each and drops the empty ones; an unknown kind or one
// too long is an error.
func checkNotices(m map[string]NoticeText) error {
	for k, n := range m {
		if _, ok := noticeByKey[k]; !ok {
			return fmt.Errorf("no notice %q", k)
		}
		n.Title, n.Text = strings.TrimSpace(n.Title), strings.TrimSpace(n.Text)
		if utf8.RuneCountInString(n.Title) > noticeTitleMax {
			return fmt.Errorf("a header is %d characters at most", noticeTitleMax)
		}
		if utf8.RuneCountInString(n.Text) > noticeTextMax {
			return fmt.Errorf("a message is %d characters at most", noticeTextMax)
		}
		if n == (NoticeText{}) {
			delete(m, k)
			continue
		}
		m[k] = n
	}
	return nil
}

// noticeFor is notice key's header and body, with vars ("{name}", "Bob", ...)
// filled in.
func noticeFor(key string, vars ...string) (title, text string) {
	d := noticeByKey[key]
	title, text = d.Title, d.Text
	notices.Lock()
	n := notices.set[key]
	notices.Unlock()
	if n.Title != "" {
		title = n.Title
	}
	if n.Text != "" {
		text = n.Text
	}
	if len(vars) > 0 {
		r := strings.NewReplacer(vars...)
		title, text = r.Replace(title), r.Replace(text)
	}
	return title, text
}

// handleNotices serves GET /api/mod/notices: every kind ({defs}) and what's set.
func handleNotices(w http.ResponseWriter, r *http.Request) {
	notices.Lock()
	set := make(map[string]NoticeText, len(notices.set))
	for k, v := range notices.set {
		set[k] = v
	}
	notices.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"defs": noticeDefs, "set": set})
}

// handleNoticesSet serves POST /api/mod/notices: {kind: {title, text}}, each
// replaced ("" for both: back to its default).
func handleNoticesSet(w http.ResponseWriter, r *http.Request) {
	var in map[string]NoticeText
	if err := decodeBody(w, r, &in, 1<<16); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	notices.Lock()
	m := make(map[string]NoticeText, len(notices.set)+len(in))
	for k, v := range notices.set {
		m[k] = v
	}
	notices.Unlock()
	for k, v := range in {
		m[k] = v
	}
	if err := checkNotices(m); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if db != nil {
		b, err := json.Marshal(m)
		if err == nil {
			_, err = db.Exec(`INSERT INTO live_map_state (key, value) VALUES ('notices', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(b))
		}
		if err != nil {
			log.Printf("live map: keeping the notices: %v", err)
			fail(w, http.StatusInternalServerError, "couldn't save the notices")
			return
		}
	}
	notices.Lock()
	notices.set = m
	notices.Unlock()
	handleNotices(w, r)
}
