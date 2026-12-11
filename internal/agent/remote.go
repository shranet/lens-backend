package agent

// Serverda bajariladigan skriptlar: remote/*.sh (ruvex-deploy lib/remote dan, VDS qismi) va buyruq tanalari
// (remote/cmd_*.sh). Matn "asosiy() { ... }; asosiy ARG..." kórinişida stdin orqali "ssh root@server bash -s" ga
// beriladi: funksiya tóliq óqilmaguncha hech narsa bajarilmaydi, serverda fayl yaratilmaydi. Maxfiy yoki katta
// maʼlumot argument emas, skript boşidagi NOM_B64 ózgaruvchisida (serverdagi ps da kórinmaydi).
//
// Bajariladigan matn — faqat owner nazoratidagi papkadan (AGENT_SCRIPTS_DIR, compose da ~/.config/slens/scripts, ro),
// har chaqiruvda óqiladi (owner yangilasa — qayta işga tuşirişsiz). Agentga kompilyatsiya qilingan nusxa (remoteFS) —
// faqat solişturiş uçun namuna: AI kodni ózgartirsa ham owner papkaga kóçirmaguncha serverda eski matn işlaydi.

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/shranet/lens-backend/internal/agentapi"
)

//go:embed remote/*.sh
var remoteFS embed.FS

// Kutubxonalar tóplami (ruvex-deploy MASOFAVIY_KUTUBXONALAR, VDS).
var (
	libsPG   = []string{"pg", "pg_host"}
	libsLogs = []string{"pg", "redis", "pg_host", "redis_host", "logs", "logs_vds"}
)

// safeArg — serverga argument sifatida boradigan qiymatlar (oldindan tekşirilgan; qóşimça himoya).
var safeArg = regexp.MustCompile(`^[A-Za-z0-9_.,:-]{0,100}$`)

var serverNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

const msgScriptsMissing = "Agent skriptlari papkasida %s yóq. Owner: admin panel → «Tizim holati» dagi buyruq bilan skriptlarni kóçirsin."

// remoteScript — skriptlar papkasidan (dir) yiǵilgan matn.
func remoteScript(dir, cmd string, libs []string, data map[string]string) (string, error) {
	var b strings.Builder
	for k, v := range data {
		b.WriteString(k + "_B64='" + base64.StdEncoding.EncodeToString([]byte(v)) + "'\n")
	}
	b.WriteString("asosiy() {\n")
	names := append([]string{"base"}, libs...)
	names = append(names, "cmd_"+cmd)
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name+".sh"))
		if errors.Is(err, os.ErrNotExist) {
			return "", failure(agentapi.CodeScriptsMissing, fmt.Sprintf(msgScriptsMissing, name+".sh"))
		}
		if err != nil {
			return "", fmt.Errorf("skript %s.sh: %w", name, err)
		}
		b.Write(raw)
		b.WriteString("\n")
	}
	b.WriteString("}\nasosiy \"$@\"\n")
	return b.String(), nil
}

// target — tekşirilgan server: manzil va known_hosts matni.
type target struct {
	ip, port   string
	knownHosts string
}

// addr — "IPv4:port" (tunnel va parol keşi kaliti).
func (t target) addr() string { return net.JoinHostPort(t.ip, t.port) }

// checkServer — backend dan kelgan server: IPv4, port, tasdiqlangan host kalitlari (bóş — server_unverified).
func checkServer(s agentapi.Server) (target, error) {
	ip := net.ParseIP(s.Host)
	if !serverNamePattern.MatchString(s.Name) || ip == nil || ip.To4() == nil || s.Port < 1 || s.Port > 65535 {
		return target{}, failure(agentapi.CodeRejected, "server yaroqsiz")
	}
	if strings.TrimSpace(s.HostKey) == "" {
		return target{}, failure(agentapi.CodeServerUnverified, "Server host kaliti tasdiqlanmagan — admin «Serverlar» sahifasida «Tekşiriş».")
	}
	keys, err := agentapi.ParseHostKeys(s.HostKey)
	if err != nil {
		return target{}, failure(agentapi.CodeRejected, "server host kaliti yaroqsiz: "+err.Error())
	}
	t := target{ip: ip.To4().String(), port: strconv.Itoa(s.Port)}
	t.knownHosts = knownHosts(t.ip, s.Port, keys)
	return t, nil
}

// knownHosts — ssh UserKnownHostsFile qatorlari: 22-port — "IP tur kalit", boşqasi — "[IP]:port tur kalit".
func knownHosts(ip string, port int, keys []agentapi.HostKey) string {
	host := ip
	if port != 22 {
		host = "[" + ip + "]:" + strconv.Itoa(port)
	}
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(host + " " + k.Type + " " + k.Key + "\n")
	}
	return b.String()
}

// writeKnownHosts — dir ichida (0700, agentniki) known_hosts fayli.
func writeKnownHosts(dir string, t target) (string, error) {
	p := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(p, []byte(t.knownHosts), 0o600); err != nil {
		return "", fmt.Errorf("known_hosts: %w", err)
	}
	return p, nil
}

// sshBase — hamma ulanişlar uçun: kalit faqat shranet niki (~/.ssh), host kaliti — faqat slens bazasida tasdiqlangan
// (knownHosts fayli; ~/.ssh/known_hosts va tizimniki işlatilmaydi).
func sshBase(port, knownHostsFile string) []string {
	return []string{"-T", "-F", sshConfig(),
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", "UserKnownHostsFile=" + knownHostsFile, "-o", "GlobalKnownHostsFile=/dev/null",
		"-o", "UpdateHostKeys=no", "-o", "CheckHostIP=no",
		"-o", "ForwardAgent=no", "-o", "ForwardX11=no", "-o", "PermitLocalCommand=no",
		"-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "ConnectTimeout=12", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=2",
		"-p", port}
}

// remoteRun — natija: stdout, stderr, chiqiş kodi (ssh ulana olmasa — 255).
type remoteRun struct {
	stdout, stderr string
	code           int
}

// runRemote — serverda cmd ni bajaradi.
func (a *Agent) runRemote(ctx context.Context, t target, cmd string, libs []string, data map[string]string, args ...string) (remoteRun, error) {
	for _, arg := range args {
		if !safeArg.MatchString(arg) {
			return remoteRun{}, errors.New("argument yaroqsiz")
		}
	}
	script, err := remoteScript(a.cfg.ScriptsDir, cmd, libs, data)
	if err != nil {
		return remoteRun{}, err
	}
	dir, err := os.MkdirTemp("", "slens-ssh-")
	if err != nil {
		return remoteRun{}, err
	}
	defer os.RemoveAll(dir)
	kh, err := writeKnownHosts(dir, t)
	if err != nil {
		return remoteRun{}, err
	}
	remote := "bash -s --"
	for _, arg := range args {
		remote += " '" + arg + "'"
	}
	argv := append(sshBase(t.port, kh), "-o", "ClearAllForwardings=yes", "root@"+t.ip, remote)
	c := exec.CommandContext(ctx, "ssh", argv...)
	c.Stdin = strings.NewReader(script)
	var stdout, stderr bytes.Buffer
	c.Stdout = &limitWriter{buf: &stdout, left: 8 << 20}
	c.Stderr = &limitWriter{buf: &stderr, left: 256 << 10}
	setGroup(c)
	err = c.Run()
	run := remoteRun{stdout: stdout.String(), stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		run.code = exit.ExitCode()
		if run.code < 0 {
			run.code = 255
		}
	default:
		return run, err
	}
	return run, nil
}

// remoteErr — runRemote ning Go xatosi: skript yóqligi (Failure) óz holicha, qolgani — ichki xato.
func (a *Agent) remoteErr(op string, err error) error {
	var f *agentapi.Failure
	if errors.As(err, &f) {
		return f
	}
	return a.internal(op+" (ssh işga tuşmadi)", err)
}

// limitWriter — chiqiş chegarasi (ortiqçasi taşlanadi).
type limitWriter struct {
	buf  *bytes.Buffer
	left int
}

func (w *limitWriter) Write(p []byte) (int, error) {
	n := len(p)
	if w.left > 0 {
		k := min(n, w.left)
		w.buf.Write(p[:k])
		w.left -= k
	}
	return n, nil
}

// lastOut — skript xatosining oxirgi qatori (stderr, bóş bólsa stdout).
func lastOut(r remoteRun) string {
	if strings.TrimSpace(r.stderr) != "" {
		return r.stderr
	}
	return r.stdout
}

// sshConfig — ~/.ssh/config ning 0600 nusxasi (rootless docker da mount qilingan fayl egasi/ruxsati ssh ga
// yoqmaydi: "Bad owner or permissions"). Fayl yóq bólsa /dev/null. Har çaqiruvda yangilanadi (owner ózgartirsa).
func sshConfig() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/dev/null"
	}
	raw, err := os.ReadFile(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return "/dev/null"
	}
	sshConfigMu.Lock()
	defer sshConfigMu.Unlock()
	dst := filepath.Join(os.TempDir(), "slens-ssh-config")
	if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, raw) {
		return dst
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "/dev/null"
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "/dev/null"
	}
	return dst
}

var sshConfigMu sync.Mutex

// sshFail — ssh ulana olmadi (kod 255): sabab stderr oxirgi qatoridan (IP siz).
func sshFail(stderr string) *agentapi.Failure {
	return failure(agentapi.CodeServerUnreachable, "Serverga SSH ulanib bólmadi: "+short(stderr))
}
