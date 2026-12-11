package agent

// Server: host kalitlarini óqiş (ssh-keyscan, admin «Tekşiriş» uçun) va qisqa holat tekşiruvi (cmd_server_check).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
)

const (
	scanTimeout  = 25 * time.Second
	checkTimeout = 60 * time.Second
)

// handleScan — ssh-keyscan: tasdiqlanmagan kalitlar, admin barmoq izini solişturib tanlaydi.
func (a *Agent) handleScan(ctx context.Context, req agentapi.ScanRequest) (agentapi.ScanResult, error) {
	ip := net.ParseIP(req.Host)
	if ip == nil || ip.To4() == nil || req.Port < 1 || req.Port > 65535 {
		return agentapi.ScanResult{}, failure(agentapi.CodeRejected, "server manzili yaroqsiz")
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, "ssh-keyscan", "-T", "10", "-p", strconv.Itoa(req.Port), ip.To4().String())
	var stdout, stderr bytes.Buffer
	c.Stdout = &limitWriter{buf: &stdout, left: 64 << 10}
	c.Stderr = &limitWriter{buf: &stderr, left: 16 << 10}
	setGroup(c)
	if err := c.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return agentapi.ScanResult{}, a.internal("ssh-keyscan işga tuşmadi", err)
		}
	}
	keys := parseKeyscan(stdout.String())
	if len(keys) == 0 {
		a.log.Warn("ssh-keyscan", "host", req.Host, "port", req.Port, "stderr", tail(stderr.String(), 500))
		return agentapi.ScanResult{}, failure(agentapi.CodeServerUnreachable, "Serverdan host kaliti olinmadi (server óçiq, port yoki tarmoq).")
	}
	return agentapi.ScanResult{Keys: keys}, nil
}

// parseKeyscan — "host tur base64" qatorlari (izoh va noma'lum turlar taşlanadi; takrorsiz).
func parseKeyscan(out string) []agentapi.HostKey {
	keys := []agentapi.HostKey{}
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || strings.HasPrefix(f[0], "#") {
			continue
		}
		k, err := agentapi.ParseHostKey(f[1], f[2])
		if err != nil || slices.ContainsFunc(keys, func(x agentapi.HostKey) bool { return x.Key == k.Key }) {
			continue
		}
		keys = append(keys, k)
	}
	return keys
}

// handleCheck — serverda cmd_server_check (faqat óqiş: OS, PostgreSQL, docker, redis, deploy_readonly).
func (a *Agent) handleCheck(ctx context.Context, req agentapi.ServerRequest) (agentapi.CheckResult, error) {
	srv, err := checkServer(req.Server)
	if err != nil {
		return agentapi.CheckResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	run, err := a.runRemote(ctx, srv, "server_check", libsPG, nil)
	if err != nil {
		return agentapi.CheckResult{}, a.remoteErr("server tekşiruvi", err)
	}
	out := run.stdout
	if run.stderr != "" {
		out += tail(run.stderr, 4000)
	}
	switch run.code {
	case 0:
		return agentapi.CheckResult{OK: true, Output: out}, nil
	case 255:
		a.log.Warn("server_check: ssh", "server", srv.addr(), "stderr", tail(run.stderr, 500))
		return agentapi.CheckResult{Output: out + "SSH ulanib bólmadi (server óçiq, kalit yoki host kaliti ózgargan)\n"}, nil
	default:
		return agentapi.CheckResult{Output: out + fmt.Sprintf("XATO: kod %d\n", run.code)}, nil
	}
}
