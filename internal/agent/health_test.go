package agent

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestHealth(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	write(t, filepath.Join(root, "ruvex-shop", "x"), "x")
	a := New(Config{ProjectsDir: root, StateDir: t.TempDir()}, slog.New(slog.DiscardHandler))
	t.Setenv("PATH", "") // docker yóq — tekşiruv xato bilan, lekin panikasiz
	got := map[string]bool{}
	for _, c := range a.health(context.Background()).Checks {
		got[c.Name] = c.OK
	}
	if !got["projects"] || got["ssh"] || got["docker"] || !got["state"] {
		t.Fatalf("health: %v", got)
	}
	write(t, filepath.Join(home, ".ssh", "known_hosts"), "x")
	write(t, filepath.Join(home, ".ssh", "id_ed25519"), "x")
	if k, err := sshKey(); err != nil || k != "id_ed25519" {
		t.Fatalf("sshKey: %q %v", k, err)
	}
	_ = os.Remove(filepath.Join(home, ".ssh", "known_hosts"))
	if _, err := sshKey(); err == nil {
		t.Fatal("known_hosts siz o'tdi")
	}
}
