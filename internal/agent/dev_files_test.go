package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// Dev konteynerga faqat öz proyektining fayllari papkasi, u bor bölsa va sozlangan bölsa.
func TestDevFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "ruvex-shop"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ruvex-file"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	a := &Agent{cfg: Config{FilesDir: dir, DevFilesDir: "/srv/data/claude/slens-files"}}
	if src, ok := a.devFiles("ruvex-shop"); !ok || src != "/srv/data/claude/slens-files/ruvex-shop" {
		t.Fatalf("bor: %q %v", src, ok)
	}
	for _, f := range []string{"ruvex-blog", "ruvex-file", "../ruvex-shop", ".", ""} {
		if src, ok := a.devFiles(f); ok {
			t.Errorf("%q: %q", f, src)
		}
	}
	a.cfg.DevFilesDir = ""
	if _, ok := a.devFiles("ruvex-shop"); ok {
		t.Error("DEV_FILES_DIR siz ulandi")
	}
}
