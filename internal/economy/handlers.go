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
	"strings"
)

//go:embed templates
var templateFiles embed.FS

type Host struct {
	DB         *sql.DB
	AddRoute   func(string, http.HandlerFunc)
	AddNavLink func(key, label, href string)
	AddQuiet   func(func(*http.Request) bool)
	Page       func(fs.FS, string) http.HandlerFunc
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
	h.AddRoute("POST /api/economy/clear", clearHandler(store))
	h.AddRoute("POST /api/economy/export", exportHandler(store))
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
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Draft saved in ReCON."})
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

// clearHandler answers POST /api/economy/clear: unload every file.
func clearHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := s.Clear(); err != nil {
			economyError(w, http.StatusInternalServerError, err)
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
		r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
		if err := r.ParseMultipartForm(32 << 20); err != nil { // bigger parts spill to disk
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
		var got []Imported
		var skipped []string
		extra := ceFiles(s, files)
		// A dropped folder: the page sends each file's path in it (paths, in
		// the same order), as browsers send only the file's name.
		paths := r.MultipartForm.Value["paths"]
		if len(paths) != len(files) {
			paths = nil
		}
		for i, header := range files {
			f, err := header.Open()
			if err != nil {
				economyError(w, http.StatusBadRequest, err)
				return
			}
			data, readErr := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
			_ = f.Close()
			if readErr != nil {
				economyError(w, http.StatusBadRequest, readErr)
				return
			}
			if len(data) > maxImportBytes {
				economyError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("import file exceeds %d MiB", maxImportBytes>>20))
				return
			}
			if strings.EqualFold(path.Ext(header.Filename), ".zip") {
				zf, sk, err := importZip(data)
				if err != nil {
					economyError(w, http.StatusBadRequest, err)
					return
				}
				got = append(got, zf...)
				skipped = append(skipped, sk...)
				continue
			}
			name := looseMissionPath(header.Filename, extra)
			if paths != nil {
				if p := cleanMissionPath(paths[i]); p != "" && strings.Contains(p, "/") {
					name = p
				}
			}
			if inStorage(name) {
				continue
			}
			if name == "" || !strings.EqualFold(path.Ext(name), ".xml") {
				economyError(w, http.StatusBadRequest, fmt.Errorf("unsupported filename %q", header.Filename))
				return
			}
			if len(data) > maxXMLBytes {
				skipped = append(skipped, name+fmt.Sprintf(" (over %d MiB)", maxXMLBytes>>20))
				continue
			}
			got = append(got, Imported{name, string(data)})
		}
		if len(got) == 0 && len(skipped) > 0 {
			economyError(w, http.StatusBadRequest, fmt.Errorf("nothing imported; skipped %s", strings.Join(skipped, ", ")))
			return
		}
		// A whole mission (it has cfgeconomycore.xml) replaces the old files,
		// so another mission's don't mix in; single files replace just those.
		mission := false
		for _, f := range got {
			if strings.EqualFold(f.Path, "cfgeconomycore.xml") {
				mission = true
			}
		}
		if err := s.Replace(got, mission); err != nil {
			economyError(w, http.StatusBadRequest, err)
			return
		}
		writeEconomyJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": len(got), "skipped": skipped})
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
func importZip(data []byte) ([]Imported, []string, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid ZIP: %w", err)
	}
	root := missionRoot(reader.File)
	var imported []Imported
	var skipped []string
	total := 0 // unpacked bytes kept, capped so a ZIP bomb can't fill memory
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
		if inStorage(name) {
			continue // the server's saved world, not economy files
		}
		if entry.UncompressedSize64 > maxXMLBytes {
			skipped = append(skipped, name+fmt.Sprintf(" (over %d MiB)", maxXMLBytes>>20))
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
			skipped = append(skipped, name+fmt.Sprintf(" (over %d MiB)", maxXMLBytes>>20))
			continue
		}
		if total += len(content); total > maxImportBytes {
			return nil, nil, fmt.Errorf("ZIP unpacks to over %d MiB of XML", maxImportBytes>>20)
		}
		imported = append(imported, Imported{name, string(content)})
	}
	if len(imported) == 0 && len(skipped) == 0 {
		return nil, nil, errors.New("ZIP contains no XML files")
	}
	return imported, skipped, nil
}

// exportHandler answers POST /api/economy/export: a ZIP of the changed
// files in mission-folder layout, to copy into the server's mission folder.
// What it sends becomes each file's baseline, so the files stop counting as
// changed (importing from the server again puts ReCON back in step).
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
		// Nothing broken goes out: every file must be valid XML.
		var broken []string
		for _, item := range files {
			if _, err := ParseXML(item.Content); err != nil {
				broken = append(broken, item.Path+": "+err.Error())
			}
		}
		if len(broken) > 0 {
			economyError(w, http.StatusConflict, fmt.Errorf("fix these first: %s", strings.Join(broken, "; ")))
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
		for _, item := range files {
			if err := s.MarkExported(item.Path, item.Content); err != nil {
				log.Printf("economy: marking %s downloaded: %v", item.Path, err)
			}
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="recon-economy-changes.zip"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(buf.Bytes())
	}
}

// inStorage reports whether a mission path is inside a storage_* folder
// (the server's saved world), which import ignores.
func inStorage(p string) bool {
	for _, seg := range strings.Split(strings.ToLower(p), "/") {
		if strings.HasPrefix(seg, "storage_") {
			return true
		}
	}
	return false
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
