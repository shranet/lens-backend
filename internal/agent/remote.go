package agent

// Serverda bajariladigan skriptlar: remote/*.sh (ruvex-deploy lib/remote dan, VDS qismi) va buyruq tanalari
// (remote/cmd_*.sh). Matn "asosiy() { ... }; asosiy ARG..." kórinişida stdin orqali "ssh root@server bash -s" ga
// beriladi: funksiya tóliq óqilmaguncha hech narsa bajarilmaydi, serverda fayl yaratilmaydi. Maxfiy yoki katta
// maʼlumot argument emas, skript boşidagi NOM_B64 ózgaruvchisida (serverdagi ps da kórinmaydi).

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"errors"
	"net"
	"os/exec"
	"regexp"
	"strings"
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

func remoteScript(cmd string, libs []string, data map[string]string) (string, error) {
	var b strings.Builder
	for k, v := range data {
		b.WriteString(k + "_B64='" + base64.StdEncoding.EncodeToString([]byte(v)) + "'\n")
	}
	b.WriteString("asosiy() {\n")
	for _, name := range append([]string{"base"}, libs...) {
		raw, err := remoteFS.ReadFile("remote/" + name + ".sh")
		if err != nil {
			return "", err
		}
		b.Write(raw)
		b.WriteString("\n")
	}
	raw, err := remoteFS.ReadFile("remote/cmd_" + cmd + ".sh")
	if err != nil {
		return "", err
	}
	b.Write(raw)
	b.WriteString("\n}\nasosiy \"$@\"\n")
	return b.String(), nil
}

// sshBase — hamma ulanişlar uçun: kalit faqat shranet niki (~/.ssh), host kaliti known_hosts da bólişi şart.
func sshBase(port string) []string {
	return []string{"-T",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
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

// runRemote — server "IP:port" da cmd ni bajaradi.
func (a *Agent) runRemote(ctx context.Context, server, cmd string, libs []string, data map[string]string, args ...string) (remoteRun, error) {
	ip, port, err := net.SplitHostPort(server)
	if err != nil {
		return remoteRun{}, err
	}
	for _, arg := range args {
		if !safeArg.MatchString(arg) {
			return remoteRun{}, errors.New("argument yaroqsiz")
		}
	}
	script, err := remoteScript(cmd, libs, data)
	if err != nil {
		return remoteRun{}, err
	}
	remote := "bash -s --"
	for _, arg := range args {
		remote += " '" + arg + "'"
	}
	argv := append(sshBase(port), "-o", "ClearAllForwardings=yes", "root@"+ip, remote)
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
