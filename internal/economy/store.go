package economy

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// ErrNotInWorkspace means the file hasn't been imported.
var ErrNotInWorkspace = errors.New("that file isn't in the workspace; import it first")

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("economy: database is required")
	}
	schema := "CREATE TABLE IF NOT EXISTS economy_files (" +
		"path TEXT PRIMARY KEY, source_content TEXT NOT NULL DEFAULT '', working_content TEXT NOT NULL DEFAULT '', " +
		"source_hash TEXT NOT NULL DEFAULT '', working_hash TEXT NOT NULL DEFAULT '', updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP);" +
		"CREATE TABLE IF NOT EXISTS economy_revisions (" +
		"id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT NOT NULL, content TEXT NOT NULL, content_hash TEXT NOT NULL, " +
		"reason TEXT NOT NULL DEFAULT 'edit', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP);" +
		"CREATE INDEX IF NOT EXISTS idx_economy_revisions_path ON economy_revisions(path, id DESC);"
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("economy: initialize schema: %w", err)
	}
	return &Store{db: db}, nil
}

func contentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (s *Store) ListFiles() ([]File, error) {
	rows, err := s.db.Query("SELECT path, source_hash, working_hash, updated_at FROM economy_files ORDER BY path")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []File
	for rows.Next() {
		var f File
		var updated string
		if err := rows.Scan(&f.Path, &f.SourceHash, &f.WorkingHash, &updated); err != nil {
			return nil, err
		}
		f.HasChanges = f.WorkingHash != "" && f.WorkingHash != f.SourceHash
		if t, err := time.Parse("2006-01-02 15:04:05", updated); err == nil {
			f.UpdatedAt = t
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func (s *Store) GetFile(path string) (string, string, error) {
	var source, working string
	err := s.db.QueryRow("SELECT source_content, working_content FROM economy_files WHERE path = ?", path).Scan(&source, &working)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotInWorkspace
	}
	return source, working, err
}

// Imported is one mission file read from an import.
type Imported struct{ Path, Content string }

// Replace stores imported files as they are, edits to them dropped, so they
// don't show as edited. With all, the workspace becomes exactly these files
// (a whole mission): the old files and their history go. It's one
// transaction, so a failed import leaves the workspace as it was.
func (s *Store) Replace(files []Imported, all bool) error {
	for _, f := range files {
		if f.Path == "" {
			return errors.New("mission file path is required")
		}
		if _, err := ParseXML(f.Content); err != nil {
			return fmt.Errorf("invalid XML in %s: %w", f.Path, err)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if all {
		if err := clearTx(tx); err != nil {
			return err
		}
	}
	for _, f := range files {
		hash := contentHash(f.Content)
		if _, err := tx.Exec("INSERT INTO economy_files(path, source_content, working_content, source_hash, working_hash) VALUES(?, ?, ?, ?, ?) "+
			"ON CONFLICT(path) DO UPDATE SET source_content=excluded.source_content, working_content=excluded.working_content, "+
			"source_hash=excluded.source_hash, working_hash=excluded.working_hash, updated_at=CURRENT_TIMESTAMP",
			f.Path, f.Content, f.Content, hash, hash); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Clear unloads every file from the workspace, with its history.
func (s *Store) Clear() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := clearTx(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func clearTx(tx *sql.Tx) error {
	if _, err := tx.Exec("DELETE FROM economy_files"); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM economy_revisions")
	return err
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
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var sourceHash string
	if err := tx.QueryRow("SELECT source_hash FROM economy_files WHERE path = ?", path).Scan(&sourceHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotInWorkspace
		}
		return err
	}
	if sourceHash != expectedSourceHash {
		return errors.New("mission file changed since this edit was loaded; reload or compare before saving")
	}
	hash := contentHash(content)
	if _, err := tx.Exec("UPDATE economy_files SET working_content=?, working_hash=?, updated_at=CURRENT_TIMESTAMP WHERE path=?", content, hash, path); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO economy_revisions(path, content, content_hash, reason) VALUES(?, ?, ?, 'edit')", path, content, hash); err != nil {
		return err
	}
	return tx.Commit()
}

// Revert drops a file's draft: its working copy goes back to the source.
func (s *Store) Revert(path string) error {
	res, err := s.db.Exec("UPDATE economy_files SET working_content=source_content, working_hash=source_hash, updated_at=CURRENT_TIMESTAMP WHERE path=?", path)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotInWorkspace
	}
	return nil
}

// MarkExported records content downloaded for the mission as the file's new
// baseline. The working copy is left alone, so edits made since still show
// as changes.
func (s *Store) MarkExported(path, content string) error {
	hash := contentHash(content)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("UPDATE economy_files SET source_content=?, source_hash=?, updated_at=CURRENT_TIMESTAMP WHERE path=?", content, hash, path)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotInWorkspace
	}
	if _, err := tx.Exec("INSERT INTO economy_revisions(path, content, content_hash, reason) VALUES(?, ?, ?, 'export')", path, content, hash); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ChangedFiles() ([]struct{ Path, Content string }, error) {
	rows, err := s.db.Query("SELECT path, working_content FROM economy_files WHERE working_hash != source_hash ORDER BY path")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []struct{ Path, Content string }
	for rows.Next() {
		var item struct{ Path, Content string }
		if err := rows.Scan(&item.Path, &item.Content); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
