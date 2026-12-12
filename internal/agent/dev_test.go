package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestReadRequirements — pip fayllari faqat proyekt papkasidan (symlink bilan taşqariga çiqib bölmaydi), tekşiruv bilan.
func TestReadRequirements(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "app"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "app", "requirements.txt"), []byte("Django==5.1.6\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "bad.txt"), []byte("-r ../x.txt\n"), 0o644)
	_ = os.WriteFile(filepath.Join(out, "secret.txt"), []byte("x==1\n"), 0o644)
	_ = os.Symlink(filepath.Join(out, "secret.txt"), filepath.Join(dir, "link.txt"))
	reqs, err := readRequirements(dir, []string{"app/requirements.txt"})
	if err != nil || len(reqs) != 1 || reqs[0] != "Django==5.1.6\n" {
		t.Fatalf("%v %v", reqs, err)
	}
	if reqs, err := readRequirements(dir, nil); err != nil || reqs != nil {
		t.Fatalf("böş: %v %v", reqs, err)
	}
	for p, frag := range map[string]string{"yoq.txt": "öqilmadi", "bad.txt": "bad.txt:1", "link.txt": "öqilmadi"} {
		if _, err := readRequirements(dir, []string{p}); err == nil || !strings.Contains(err.Error(), frag) {
			t.Errorf("%s: %v", p, err)
		}
	}
}
