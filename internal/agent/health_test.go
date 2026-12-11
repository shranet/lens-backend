package agent

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/agentapi"
)

func TestHealth(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	write(t, filepath.Join(root, "ruvex-shop", "x"), "x")
	a := New(Config{ProjectsDir: root, StateDir: t.TempDir(), ScriptsDir: filepath.Join(t.TempDir(), "yoq")}, slog.New(slog.DiscardHandler))
	t.Setenv("PATH", "") // docker yóq — tekşiruv xato bilan, lekin panikasiz
	got := map[string]bool{}
	for _, c := range a.health(context.Background()).Checks {
		got[c.Name] = c.OK
	}
	if !got["projects"] || got["ssh"] || got["docker"] || !got["state"] || got["scripts"] {
		t.Fatalf("health: %v", got)
	}
	// known_hosts kerak emas (host kalitlari slens bazasida), faqat óqiladigan şaxsiy kalit.
	write(t, filepath.Join(home, ".ssh", "id_ed25519"), "x")
	if k, err := sshKey(); err != nil || k != "id_ed25519" {
		t.Fatalf("sshKey: %q %v", k, err)
	}
	_ = os.Remove(filepath.Join(home, ".ssh", "id_ed25519"))
	if _, err := sshKey(); err == nil {
		t.Fatal("kalitsiz o'tdi")
	}
}

func TestInternalMessage(t *testing.T) {
	a := New(Config{}, slog.New(slog.DiscardHandler))
	f := a.internal("loglar", errors.New("ssh: connect to host 203.0.113.7 port 22\nbash: xato qator"))
	if f.Code != agentapi.CodeInternal || !strings.HasPrefix(f.Message, "loglar: bash: xato qator (xato ") || strings.Contains(f.Message, "203.0") {
		t.Fatalf("%q", f.Message)
	}
	if got := short("ulanmadi 10.0.0.1:5432"); got != "ulanmadi x.x.x.x:5432" {
		t.Fatalf("%q", got)
	}
}

func TestSSHConfigCopy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", t.TempDir())
	if got := sshConfig(); got != "/dev/null" {
		t.Fatalf("config yóq: %q", got)
	}
	write(t, filepath.Join(home, ".ssh", "config"), "Host x\n  IdentityFile ~/.ssh/k\n")
	if err := os.Chmod(filepath.Join(home, ".ssh", "config"), 0o664); err != nil {
		t.Fatal(err)
	}
	p := sshConfig()
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("nusxa: %q %v %v", p, st, err)
	}
	if f := sshFail("debug\nssh: connect to host 203.0.113.9 port 22: Connection refused"); !strings.Contains(f.Message, "x.x.x.x port 22: Connection refused") {
		t.Fatalf("%q", f.Message)
	}
}
