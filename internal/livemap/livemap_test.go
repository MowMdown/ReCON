package livemap

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBadFilesLoggedOnceAndIgnored(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, calFile), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if pts := loadCalibration(dir); len(pts) != 0 {
			t.Fatalf("a broken calibration.json gave %v", pts)
		}
	}
	if n := strings.Count(buf.String(), "ignoring "+filepath.Join(dir, calFile)); n != 1 {
		t.Fatalf("logged %d times, want once:\n%s", n, buf.String())
	}
	// A missing file isn't an error worth a line.
	buf.Reset()
	if pts := loadCalibration(t.TempDir()); len(pts) != 0 || buf.Len() != 0 {
		t.Fatalf("missing file: %v, log %q", pts, buf.String())
	}
	// Once it reads again, a new error is logged again.
	logBadFile("x", errors.New("a"))
	fileOK("x")
	logBadFile("x", errors.New("a"))
	if n := strings.Count(buf.String(), "ignoring x: a"); n != 2 {
		t.Fatalf("after fileOK: logged %d times, want 2", n)
	}
}
