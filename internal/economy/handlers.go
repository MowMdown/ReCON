package economy

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"path"
	"strconv"
	"strings"
)

//go:embed templates
var templateFiles embed.FS

type Host struct {
	DB                   *sql.DB
	AddRoute             func(string, http.HandlerFunc)
	AddNavLink           func(key, label, href string)
	AddQuiet             func(func(*http.Request) bool)
	Page                 func(fs.FS, string) http.HandlerFunc
	QueueMissionWrites   func([]MissionWrite) ([]int, error)
	MissionWriteStatuses func([]int) []MissionWriteResult
	// OnMissionWritten registers the function told about each write the mod
	// answered, so published files stop counting as changed.
	OnMissionWritten func(func(MissionWrite, MissionWriteResult))
}

func Start(h Host) error {
	if h.DB == nil || h.AddRoute == nil || h.Page == nil {
		return errors.New("economy: ReCON did not provide its database, route registration and page renderer")
	}
	store, err := NewStore(h.DB)
	if err != nil {
		return err
	}
	pageFS, err := fs.Sub(templateFiles, "templates")
	if err != nil {
		return err
	}
	h.AddRoute("GET /economy", h.Page(pageFS, "economy.html"))
	h.AddRoute("GET /api/economy/status", statusHandler(store))
	h.AddRoute("GET /api/economy/file", fileHandler(store))
	h.AddRoute("POST /api/economy/save", saveHandler(store))
	h.AddRoute("POST /api/economy/validate", validateHandler())
	h.AddRoute("POST /api/economy/revert", revertHandler(store))
	h.AddRoute("POST /api/economy/import", importHandler(store))
	h.AddRoute("GET /api/economy/export", exportHandler(store))
	if h.QueueMissionWrites != nil && h.MissionWriteStatuses != nil {
		h.AddRoute("POST /api/economy/publish", publishHandler(store, h.QueueMissionWrites))
		h.AddRoute("GET /api/economy/publish/status", publishStatusHandler(h.MissionWriteStatuses))
	}
	if h.OnMissionWritten != nil {
		h.OnMissionWritten(func(w MissionWrite, r MissionWriteResult) {
			if !r.OK {
				return
			}
			if err := store.MarkPublished(w.Name, w.Text); err != nil {
				log.Printf("economy: marking %s published: %v", w.Name, err)
			}
		})
	}
	if h.AddNavLink != nil {
		h.AddNavLink("economy", "Economy", "/economy")
	}
	if h.AddQuiet != nil {
		h.AddQuiet(func(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/api/economy/") })
	}
	return nil
}

func statusHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		files, err := s.ListFiles()
		if err != nil {
			economyError(w, http.StatusInternalServerError, err)
			return
		}
		changed := 0
		for _, f := range files {
			if f.HasChanges {
				changed++
			}
		}
		writeEconomyJSON(w, http.StatusOK, map[string]any{
			"ok": true, "workspace": WorkspaceStatus{Files: len(files), Changed: changed, Ready: len(files) > 0, RestartRequired: changed > 0}, "files": files,
		})
	}
}

func fileHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := cleanMissionPath(r.URL.Query().Get("path"))
		if name == "" {
			economyError(w, http.StatusBadRequest, errors.New("valid mission-relative path required"))
			return
		}
		source, working, err := s.GetFile(name)
		if errors.Is(err, ErrNotInWorkspace) {
			economyError(w, http.StatusNotFound, err)
			return
		}
		if err != nil {
			economyError(w, http.StatusInternalServerError, err)
			return
		}
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true, "path": name, "source": source, "xml": working, "sourceHash": contentHash(source), "workingHash": contentHash(working)})
	}
}

func saveHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path       string `json:"path"`
			XML        string `json:"xml"`
			SourceHash string `json:"sourceHash"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxXMLBytes+8192)).Decode(&req); err != nil {
			economyError(w, http.StatusBadRequest, errors.New("invalid request body"))
			return
		}
		name := cleanMissionPath(req.Path)
		if name == "" {
			economyError(w, http.StatusBadRequest, errors.New("valid mission-relative path required"))
			return
		}
		if err := s.SaveWorkingCopy(name, req.XML, req.SourceHash); err != nil {
			status := http.StatusConflict
			if errors.Is(err, ErrNotInWorkspace) {
				status = http.StatusNotFound
			}
			economyError(w, status, err)
			return
		}
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Working copy saved in ReCON. Publish to the mission separately."})
	}
}

func revertHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
			economyError(w, http.StatusBadRequest, errors.New("invalid request body"))
			return
		}
		name := cleanMissionPath(req.Path)
		if name == "" {
			economyError(w, http.StatusBadRequest, errors.New("valid mission-relative path required"))
			return
		}
		if err := s.Revert(name); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, ErrNotInWorkspace) {
				status = http.StatusNotFound
			}
			economyError(w, status, err)
			return
		}
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

func validateHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
			XML  string `json:"xml"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxXMLBytes+8192)).Decode(&req); err != nil {
			economyError(w, http.StatusBadRequest, errors.New("invalid request body"))
			return
		}
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true, "result": ValidateFile(req.Path, req.XML)})
	}
}

func importHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			economyError(w, http.StatusBadRequest, errors.New("invalid or oversized import"))
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		files := r.MultipartForm.File["files"]
		if len(files) == 0 {
			economyError(w, http.StatusBadRequest, errors.New("select XML files or one ZIP archive"))
			return
		}
		imported := 0
		var skipped []string
		extra := ceFiles(s, files)
		for _, header := range files {
			f, err := header.Open()
			if err != nil {
				economyError(w, http.StatusBadRequest, err)
				return
			}
			data, readErr := io.ReadAll(io.LimitReader(f, (64<<20)+1))
			_ = f.Close()
			if readErr != nil {
				economyError(w, http.StatusBadRequest, readErr)
				return
			}
			if len(data) > 64<<20 {
				economyError(w, http.StatusRequestEntityTooLarge, errors.New("import file exceeds 64 MiB"))
				return
			}
			if strings.EqualFold(path.Ext(header.Filename), ".zip") {
				n, sk, err := importZip(s, data)
				if err != nil {
					economyError(w, http.StatusBadRequest, err)
					return
				}
				imported += n
				skipped = append(skipped, sk...)
				continue
			}
			name := looseMissionPath(header.Filename, extra)
			if name == "" || !strings.EqualFold(path.Ext(name), ".xml") {
				economyError(w, http.StatusBadRequest, fmt.Errorf("unsupported filename %q", header.Filename))
				return
			}
			if len(data) > maxXMLBytes {
				skipped = append(skipped, name+" (over 2 MiB)")
				continue
			}
			if err := s.ImportSource(name, string(data)); err != nil {
				economyError(w, http.StatusBadRequest, err)
				return
			}
			imported++
		}
		if imported == 0 && len(skipped) > 0 {
			economyError(w, http.StatusBadRequest, fmt.Errorf("nothing imported; skipped %s", strings.Join(skipped, ", ")))
			return
		}
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": imported, "skipped": skipped})
	}
}

// dbFiles are the CE files DayZ keeps in the mission's db folder. A browser
// sends a picked file's name without its folder, so these go back under db/.
var dbFiles = map[string]bool{"types.xml": true, "events.xml": true, "globals.xml": true, "economy.xml": true, "messages.xml": true}

// looseMissionPath is the mission path for a file uploaded on its own:
// known db files go under db/, and files cfgeconomycore.xml adds (Namalsk's
// db/types_dzn.xml) under the folder it names.
func looseMissionPath(filename string, extra map[string]string) string {
	name := cleanMissionPath(filename)
	if name == "" || strings.Contains(name, "/") {
		return name
	}
	if dir, ok := extra[strings.ToLower(name)]; ok {
		return dir + "/" + name
	}
	if dbFiles[strings.ToLower(name)] {
		return "db/" + name
	}
	return name
}

// ceFiles maps each file cfgeconomycore.xml adds (<ce folder><file name>),
// by lower-case name, to its folder. It reads the cfgeconomycore.xml in this
// upload, else the workspace's.
func ceFiles(s *Store, files []*multipart.FileHeader) map[string]string {
	text := ""
	for _, h := range files {
		if strings.EqualFold(path.Base(strings.ReplaceAll(h.Filename, "\\", "/")), "cfgeconomycore.xml") {
			if f, err := h.Open(); err == nil {
				b, _ := io.ReadAll(io.LimitReader(f, maxXMLBytes))
				_ = f.Close()
				text = string(b)
			}
		}
	}
	if text == "" {
		text, _, _ = s.GetFile("cfgeconomycore.xml")
	}
	var core struct {
		CE []struct {
			Folder string `xml:"folder,attr"`
			File   []struct {
				Name string `xml:"name,attr"`
			} `xml:"file"`
		} `xml:"ce"`
	}
	d := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	d.Strict = false
	_ = d.Decode(&core)
	out := map[string]string{}
	for _, ce := range core.CE {
		dir := cleanMissionPath(ce.Folder)
		if dir == "" {
			continue
		}
		for _, f := range ce.File {
			if n := strings.ToLower(strings.TrimSpace(f.Name)); n != "" && !strings.ContainsAny(n, "/\\") {
				out[n] = dir
			}
		}
	}
	return out
}

// missionRoot is the folder inside a ZIP that holds the mission
// ("empty.deerisle/" when the mission folder itself was zipped): the one
// holding cfgeconomycore.xml, else the parent of db/. "" when the ZIP is the
// mission folder's contents.
func missionRoot(entries []*zip.File) string {
	for _, e := range entries {
		n := strings.ReplaceAll(e.Name, "\\", "/")
		if strings.EqualFold(path.Base(n), "cfgeconomycore.xml") {
			if d := path.Dir(n); d != "." {
				return d + "/"
			}
			return ""
		}
	}
	for _, e := range entries {
		n := strings.ToLower(strings.ReplaceAll(e.Name, "\\", "/"))
		if i := strings.Index(n, "db/"); i > 0 && n[i-1] == '/' {
			return e.Name[:i]
		}
	}
	return ""
}

// importZip imports the XML files in a ZIP of a mission folder. Files over
// the size limit (Deer Isle's mapgroupcluster*.xml are 3-5 MiB) are skipped
// and named, not fatal, so a whole mission ZIP still imports.
func importZip(s *Store, data []byte) (int, []string, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, nil, fmt.Errorf("invalid ZIP: %w", err)
	}
	root := missionRoot(reader.File)
	imported := 0
	var skipped []string
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || !strings.EqualFold(path.Ext(entry.Name), ".xml") {
			continue
		}
		raw := strings.ReplaceAll(entry.Name, "\\", "/")
		if root != "" {
			if !strings.HasPrefix(raw, root) {
				continue // outside the mission folder
			}
			raw = strings.TrimPrefix(raw, root)
		}
		name := cleanMissionPath(raw)
		if name == "" {
			return imported, skipped, fmt.Errorf("unsafe ZIP path %q", entry.Name)
		}
		if entry.UncompressedSize64 > maxXMLBytes {
			skipped = append(skipped, name+" (over 2 MiB)")
			continue
		}
		rc, err := entry.Open()
		if err != nil {
			return imported, skipped, err
		}
		content, readErr := io.ReadAll(io.LimitReader(rc, maxXMLBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return imported, skipped, readErr
		}
		if len(content) > maxXMLBytes {
			skipped = append(skipped, name+" (over 2 MiB)")
			continue
		}
		if err := s.ImportSource(name, string(content)); err != nil {
			return imported, skipped, err
		}
		imported++
	}
	if imported == 0 && len(skipped) == 0 {
		return 0, nil, errors.New("ZIP contains no XML files")
	}
	return imported, skipped, nil
}

func exportHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		files, err := s.ChangedFiles()
		if err != nil {
			economyError(w, http.StatusInternalServerError, err)
			return
		}
		if len(files) == 0 {
			economyError(w, http.StatusNotFound, errors.New("there are no changed files to export"))
			return
		}
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, item := range files {
			entry, err := zw.Create(item.Path)
			if err != nil {
				economyError(w, http.StatusInternalServerError, err)
				return
			}
			if _, err := entry.Write([]byte(item.Content)); err != nil {
				economyError(w, http.StatusInternalServerError, err)
				return
			}
		}
		if err := zw.Close(); err != nil {
			economyError(w, http.StatusInternalServerError, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="recon-economy-export.zip"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(buf.Bytes())
	}
}

func cleanMissionPath(value string) string {
	value = strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
	value = path.Clean(value)
	if value == "." || value == ".." || strings.HasPrefix(value, "../") || strings.HasPrefix(value, "/") || strings.Contains(value, ":") {
		return ""
	}
	return value
}
func writeEconomyJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func economyError(w http.ResponseWriter, status int, err error) {
	writeEconomyJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
}

type MissionWrite struct {
	Name string
	Text string
}
type MissionWriteResult struct {
	ID    int    `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func publishHandler(s *Store, queue func([]MissionWrite) ([]int, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		files, err := s.ChangedFiles()
		if err != nil {
			economyError(w, http.StatusInternalServerError, err)
			return
		}
		if len(files) == 0 {
			economyError(w, http.StatusConflict, errors.New("there are no changes to publish"))
			return
		}
		writes := make([]MissionWrite, 0, len(files))
		for _, f := range files {
			writes = append(writes, MissionWrite{Name: f.Path, Text: f.Content})
		}
		ids, err := queue(writes)
		if err != nil {
			economyError(w, http.StatusBadRequest, err)
			return
		}
		queued := make([]map[string]any, len(ids))
		for i, id := range ids {
			queued[i] = map[string]any{"id": id, "path": writes[i].Name}
		}
		writeEconomyJSON(w, http.StatusAccepted, map[string]any{"ok": true, "message": "Publish queued; waiting for ReCON-Mod to confirm each file write.", "ids": ids, "files": queued})
	}
}

func publishStatusHandler(statuses func([]int) []MissionWriteResult) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var ids []int
		for _, raw := range strings.Split(r.URL.Query().Get("ids"), ",") {
			if raw == "" {
				continue
			}
			id, err := strconv.Atoi(raw)
			if err != nil || id <= 0 {
				economyError(w, http.StatusBadRequest, errors.New("invalid publish request ID"))
				return
			}
			ids = append(ids, id)
		}
		if len(ids) == 0 || len(ids) > 100 {
			economyError(w, http.StatusBadRequest, errors.New("provide 1 to 100 publish request IDs"))
			return
		}
		results := statuses(ids)
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results, "complete": len(results) == len(ids)})
	}
}
