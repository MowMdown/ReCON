package livemap

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A notice is its default until set; a set header or body is used with its
// {words} filled in, and clearing it brings the default back.
func TestNotices(t *testing.T) {
	db = nil
	loadNotices()
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handleNoticesSet(w, httptest.NewRequest("POST", "/api/mod/notices", strings.NewReader(body)))
		return w
	}
	if title, text := gmNotice(pveDM, "gmMatch", "{arena}", "Airfield"); title != "Deathmatch" || text != "Match on: Airfield" {
		t.Fatalf("default: %q %q", title, text)
	}
	if w := post(`{"gmMatch":{"title":" {game}! ","text":"Next up: {arena}"}}`); w.Code != 200 {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	if title, text := gmNotice(pveKOTH, "gmMatch", "{arena}", "{game}"); title != "King of the Hill!" || text != "Next up: {game}" {
		t.Errorf("set: %q %q (a name isn't filled in again)", title, text)
	}
	if title, text := noticeFor("hitWarn"); title != "Warning" || text != "No Killing Allowed" {
		t.Errorf("another kept its default: %q %q", title, text)
	}
	post(`{"gmMatch":{"title":"","text":""}}`)
	if _, text := gmNotice(pveDM, "gmMatch", "{arena}", "A"); text != "Match on: A" {
		t.Errorf("cleared: %q", text)
	}
	for _, bad := range []string{`{"nope":{"text":"x"}}`, `{"hitWarn":{"text":"` + strings.Repeat("x", noticeTextMax+1) + `"}}`, `[`} {
		if w := post(bad); w.Code != http.StatusBadRequest {
			t.Errorf("%.30s: %d, want 400", bad, w.Code)
		}
	}
}
