// Package datadir moves files from where older versions kept them in the
// data folder to where they go now.
package datadir

import (
	"log"
	"os"
	"path/filepath"
)

// Move renames old to new (making new's folder) when old exists and new
// doesn't, and logs it. Across mounts a rename fails: then it logs that the
// file has to be moved by hand. True when it moved.
func Move(old, new string) bool {
	if _, err := os.Lstat(old); err != nil {
		return false
	}
	if _, err := os.Lstat(new); err == nil {
		log.Printf("data folder: %s is still there: %s already exists", old, new)
		return false
	}
	if err := os.MkdirAll(filepath.Dir(new), 0o755); err != nil {
		log.Printf("data folder: moving %s: %v", old, err)
		return false
	}
	if err := os.Rename(old, new); err != nil {
		log.Printf("data folder: moving %s to %s: %v (move it by hand)", old, new, err)
		return false
	}
	log.Printf("data folder: moved %s to %s", old, new)
	return true
}
