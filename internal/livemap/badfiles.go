package livemap

import (
	"log"
	"sync"
)

// A file ReCON can't read is logged and left out, never fatal. Each file's
// error is logged once until it changes (some files are read every request).
var badFiles sync.Map // path -> last error logged

func logBadFile(path string, err error) {
	msg := err.Error()
	if prev, ok := badFiles.Load(path); ok && prev == msg {
		return
	}
	badFiles.Store(path, msg)
	log.Printf("ignoring %s: %v", path, err)
}

// fileOK forgets a file's logged error once it reads again.
func fileOK(path string) { badFiles.Delete(path) }
