package fsutil

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWritePrivateWritesAndRestrictsMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.json")
	if err := WritePrivate(path, []byte(`{"secret":true}`)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"secret":true}` {
		t.Fatalf("content = %q", data)
	}
	if runtime.GOOS == "windows" {
		// Windows has no Unix mode bits; WritePrivate is a best-effort guard
		// there and inherits the temp file's ACL.
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("mode = %o, want 600", mode)
	}
}
