package economy

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ErrNotInWorkspace means the file hasn't been imported.
var ErrNotInWorkspace = errors.New("that file isn't in the workspace; import it first")

// Store is the workspace: the imported mission files and their edits, kept
// in memory only. It's temporary, so a restart empties it.
type Store struct {
	mu    sync.Mutex
	files map[string]*entry
}

type entry struct {
	source, working         string
	sourceHash, workingHash string
	updated                 time.Time
}

// NewStore makes an empty workspace. Given ReCON's database, it drops the
// tables older versions kept the workspace in.
func NewStore(db *sql.DB) (*Store, error) {
	if db != nil {
		if _, err := db.Exec("DROP TABLE IF EXISTS economy_revisions; DROP TABLE IF EXISTS economy_files;"); err != nil {
			return nil, fmt.Errorf("economy: dropping old tables: %w", err)
		}
	}
	return &Store{files: map[string]*entry{}}, nil
}

func contentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (s *Store) ListFiles() ([]File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files := make([]File, 0, len(s.files))
	for p, e := range s.files {
		files = append(files, File{
			Path: p, SourceHash: e.sourceHash, WorkingHash: e.workingHash, UpdatedAt: e.updated,
			HasChanges: e.workingHash != "" && e.workingHash != e.sourceHash,
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func (s *Store) GetFile(path string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.files[path]
	if !ok {
		return "", "", ErrNotInWorkspace
	}
	return e.source, e.working, nil
}

// Imported is one mission file read from an import.
type Imported struct{ Path, Content string }

// Replace stores imported files as they are, edits to them dropped, so they
// don't show as edited. With all, the workspace becomes exactly these files
// (a whole mission). Every file is checked first, so a failed import leaves
// the workspace as it was.
func (s *Store) Replace(files []Imported, all bool) error {
	for _, f := range files {
		if f.Path == "" {
			return errors.New("mission file path is required")
		}
		if _, err := ParseXML(f.Content); err != nil {
			return fmt.Errorf("invalid XML in %s: %w", f.Path, err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if all {
		s.files = map[string]*entry{}
	}
	now := time.Now()
	for _, f := range files {
		hash := contentHash(f.Content)
		s.files[f.Path] = &entry{f.Content, f.Content, hash, hash, now}
	}
	return nil
}

// Clear unloads every file from the workspace.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files = map[string]*entry{}
	return nil
}

func (s *Store) SaveWorkingCopy(path, content, expectedSourceHash string) error {
	if path == "" {
		return errors.New("mission file path is required")
	}
	if expectedSourceHash == "" {
		return errors.New("sourceHash is required; reload the file and try again")
	}
	if _, err := ParseXML(content); err != nil {
		return fmt.Errorf("refusing to save invalid XML: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.files[path]
	if !ok {
		return ErrNotInWorkspace
	}
	if e.sourceHash != expectedSourceHash {
		return errors.New("mission file changed since this edit was loaded; reload or compare before saving")
	}
	e.working, e.workingHash, e.updated = content, contentHash(content), time.Now()
	return nil
}

// Revert drops a file's draft: its working copy goes back to the source.
func (s *Store) Revert(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.files[path]
	if !ok {
		return ErrNotInWorkspace
	}
	e.working, e.workingHash, e.updated = e.source, e.sourceHash, time.Now()
	return nil
}

// MarkExported records content downloaded for the mission as the file's new
// baseline. The working copy is left alone, so edits made since still show
// as changes.
func (s *Store) MarkExported(path, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.files[path]
	if !ok {
		return ErrNotInWorkspace
	}
	e.source, e.sourceHash, e.updated = content, contentHash(content), time.Now()
	return nil
}

func (s *Store) ChangedFiles() ([]struct{ Path, Content string }, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []struct{ Path, Content string }
	for p, e := range s.files {
		if e.workingHash != e.sourceHash {
			out = append(out, struct{ Path, Content string }{p, e.working})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
