// lens-agent — serverlar (SSH), docker va proyektlar papkasi bilan işlaydigan qism (internal/agent).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/shranet/lens-backend/internal/agent"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := agent.Config{
		Socket:        env("AGENT_SOCKET", "/run/slens/agent.sock"),
		ProjectsDir:   env("PROJECTS_DIR", "/srv/data/claude/projects"),
		ScriptsDir:    env("AGENT_SCRIPTS_DIR", "/scripts"),
		StateDir:      env("AGENT_STATE_DIR", "/state"),
		StateVolume:   env("AGENT_STATE_VOLUME", "slens-state"),
		DevHostIP:     env("DEV_HOST_IP", "100.64.192.72"),
		DevPublicHost: env("DEV_PUBLIC_HOST", "ubuntupc"),
		DevDockerHost: os.Getenv("DEV_DOCKER_HOST"),
		DevSSHDir:     os.Getenv("DEV_SSH_DIR"),
		DevGitConfig:  os.Getenv("DEV_GITCONFIG"),
		FilesDir:      os.Getenv("FILES_DIR"),
		DevFilesDir:   os.Getenv("DEV_FILES_DIR"),
	}
	cfg.DevProjectsDir = env("DEV_PROJECTS_DIR", cfg.ProjectsDir)
	var err error
	if cfg.DevMaxRunning, err = strconv.Atoi(env("DEV_MAX_RUNNING", "6")); err != nil || cfg.DevMaxRunning < 1 {
		log.Error("DEV_MAX_RUNNING yaroqsiz")
		os.Exit(2)
	}
	if cfg.DevIdle, err = time.ParseDuration(env("DEV_IDLE", "2h")); err != nil {
		log.Error("DEV_IDLE yaroqsiz", "err", err)
		os.Exit(2)
	}
	if cfg.DevMaxUptime, err = time.ParseDuration(env("DEV_MAX_UPTIME", "24h")); err != nil {
		log.Error("DEV_MAX_UPTIME yaroqsiz", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := agent.New(cfg, log).Run(ctx); err != nil {
		log.Error("agent", "err", err)
		os.Exit(1)
	}
}
