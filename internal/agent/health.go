package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
)

// health — agent işlaşi uçun kerakli narsalar: proyektlar papkasi, SSH kalit, docker, holat papkasi.
func (a *Agent) health(ctx context.Context) agentapi.Health {
	var h agentapi.Health
	add := func(name string, err error, ok string) {
		c := agentapi.Check{Name: name, OK: err == nil, Detail: ok}
		if err != nil {
			c.Detail = err.Error()
		}
		h.Checks = append(h.Checks, c)
	}

	fs, err := a.folders()
	if err != nil {
		err = fmt.Errorf("%s óqilmadi (%v): agent konteynerida mount va shranet ruxsatini tekşiring", a.cfg.ProjectsDir, err)
	}
	add("projects", err, fmt.Sprintf("%s: %d ta papka", a.cfg.ProjectsDir, len(fs)))

	key, err := sshKey()
	add("ssh", err, "kalit: "+key)

	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(dctx, "docker", "version", "--format", "{{.Server.Version}}").CombinedOutput()
	if err != nil {
		err = fmt.Errorf("docker socketiga ulanib bólmadi: %s", strings.TrimSpace(lastLine(string(out), err)))
	}
	add("docker", err, "docker "+strings.TrimSpace(string(out)))

	err = writable(a.cfg.StateDir)
	add("state", err, a.cfg.StateDir+" yoziladi")
	return h
}

// sshKey — ~/.ssh dagi birinçi óqiladigan şaxsiy kalit va known_hosts.
func sshKey() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".ssh")
	if _, err := os.ReadDir(dir); err != nil {
		return "", fmt.Errorf("%s óqilmadi (%v): compose da ${HOME}/.ssh mount qilinganini tekşiring", dir, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "known_hosts")); err != nil {
		return "", fmt.Errorf("%s/known_hosts yóq: serverlarga shranet dan bir marta ssh qiling", dir)
	}
	for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		f, err := os.Open(filepath.Join(dir, n))
		if err == nil {
			_ = f.Close()
			return n, nil
		}
	}
	return "", fmt.Errorf("%s da óqiladigan kalit yóq (id_ed25519, id_ecdsa, id_rsa)", dir)
}

func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".health-*")
	if err != nil {
		return fmt.Errorf("%s ga yozib bólmadi: %v", dir, err)
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

func lastLine(out string, err error) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return err.Error()
	}
	lines := strings.Split(out, "\n")
	return lines[len(lines)-1]
}
