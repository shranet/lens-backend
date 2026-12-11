package agent

// Server: host kalitlarini óqiş (ssh-keyscan, admin «Tekşiriş» uçun) va qisqa holat tekşiruvi (cmd_server_check).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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
	// ~/.ssh/config da şu host uçun ProxyJump/ProxyCommand bólsa — ssh-keyscan ularni bilmaydi (ichki IP ga tóǵridan
	// tóǵri ulanib bólmaydi): kalitlar ssh ning ózi orqali (jump bilan) olinadi.
	if via := sshProxy(ctx, ip.To4().String(), req.Port); via != "" {
		return a.scanViaSSH(ctx, ip.To4().String(), req.Port, via)
	}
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

// scanAlgs — ssh orqali olinadigan host kaliti turlari (har biri alohida ulaniş: HostKeyAlgorithms bitta).
var scanAlgs = []string{"ssh-ed25519", "ecdsa-sha2-nistp256", "rsa-sha2-512"}

// sshProxy — ssh -G: şu host uçun ProxyJump yoki ProxyCommand ("" — yóq).
func sshProxy(ctx context.Context, host string, port int) string {
	out, err := exec.CommandContext(ctx, "ssh", "-G", "-F", sshConfig(), "-p", strconv.Itoa(port), host).Output()
	if err != nil {
		return ""
	}
	return parseProxy(string(out))
}

func parseProxy(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || v == "none" || v == "" {
			continue
		}
		switch k {
		case "proxyjump":
			return "ProxyJump " + v
		case "proxycommand":
			return "ProxyCommand " + v
		}
	}
	return ""
}

// scanViaSSH — har kalit turi uçun ssh (autentifikatsiyasiz): kalit kex da accept-new bilan vaqtinçalik known_hosts ga
// yoziladi, keyin ulaniş "Permission denied" bilan tugaydi. Jump host kaliti — ~/.ssh/known_hosts dan (shranet niki).
func (a *Agent) scanViaSSH(ctx context.Context, host string, port int, via string) (agentapi.ScanResult, error) {
	dir, err := os.MkdirTemp("", "slens-scan-")
	if err != nil {
		return agentapi.ScanResult{}, a.internal("vaqtinçalik papka", err)
	}
	defer os.RemoveAll(dir)
	var keys []agentapi.HostKey
	var lastErr string
	for _, alg := range scanAlgs {
		kh := filepath.Join(dir, alg)
		c := exec.CommandContext(ctx, "ssh", "-T", "-F", sshConfig(),
			"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new", "-o", "UserKnownHostsFile="+kh,
			"-o", "GlobalKnownHostsFile=/dev/null", "-o", "HashKnownHosts=no", "-o", "UpdateHostKeys=no", "-o", "CheckHostIP=no",
			"-o", "HostKeyAlgorithms="+alg, "-o", "PubkeyAuthentication=no", "-o", "PasswordAuthentication=no",
			"-o", "KbdInteractiveAuthentication=no", "-o", "GSSAPIAuthentication=no", "-o", "HostbasedAuthentication=no",
			"-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "ConnectTimeout=10",
			"-p", strconv.Itoa(port), "root@"+host, "true")
		var stderr bytes.Buffer
		c.Stderr = &limitWriter{buf: &stderr, left: 16 << 10}
		setGroup(c)
		_ = c.Run()
		raw, err := os.ReadFile(kh)
		if err != nil {
			lastErr = stderr.String()
			continue
		}
		for _, k := range parseKeyscan(string(raw)) {
			if !slices.ContainsFunc(keys, func(x agentapi.HostKey) bool { return x.Key == k.Key }) {
				keys = append(keys, k)
			}
		}
	}
	if len(keys) == 0 {
		a.log.Warn("scan via ssh", "host", host, "port", port, "via", via, "stderr", tail(lastErr, 500))
		return agentapi.ScanResult{}, failure(agentapi.CodeServerUnreachable,
			"Serverdan host kaliti olinmadi ("+via+" orqali): "+short(lastErr))
	}
	return agentapi.ScanResult{Keys: keys, Via: via}, nil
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
		return agentapi.CheckResult{Output: out + sshFail(run.stderr).Message + "\n"}, nil
	default:
		return agentapi.CheckResult{Output: out + fmt.Sprintf("XATO: kod %d\n", run.code)}, nil
	}
}
