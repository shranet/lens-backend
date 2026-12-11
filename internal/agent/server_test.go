package agent

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/agentapi"
)

// testHostKey — haqiqiy ssh-ed25519 ochiq kalit tanasi (base64): uzunlik prefiksli tur, keyin kalit.
func testHostKey(t *testing.T) string {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	wire := func(b []byte) []byte { return append([]byte{0, 0, 0, byte(len(b))}, b...) }
	raw := append(wire([]byte("ssh-ed25519")), wire(pub)...)
	return base64.StdEncoding.EncodeToString(raw)
}

func TestCheckServerKnownHosts(t *testing.T) {
	key := testHostKey(t)
	srv := agentapi.Server{Name: "shop", Host: "203.0.113.7", Port: 22, HostKey: "ssh-ed25519 " + key + "\n"}
	tg, err := checkServer(srv)
	if err != nil {
		t.Fatal(err)
	}
	if tg.addr() != "203.0.113.7:22" || tg.knownHosts != "203.0.113.7 ssh-ed25519 "+key+"\n" {
		t.Fatalf("22: %+v", tg)
	}
	srv.Port = 2022
	if tg, _ = checkServer(srv); tg.knownHosts != "[203.0.113.7]:2022 ssh-ed25519 "+key+"\n" {
		t.Fatalf("2022: %q", tg.knownHosts)
	}
	var f *agentapi.Failure
	srv.HostKey = "  \n"
	if _, err := checkServer(srv); !asFailure(err, &f) || f.Code != agentapi.CodeServerUnverified || !strings.Contains(f.Message, "«Tekşiriş»") {
		t.Fatalf("bóş kalit: %v", err)
	}
	for _, bad := range []agentapi.Server{
		{Name: "shop", Host: "shop.example.uz", Port: 22, HostKey: "ssh-ed25519 " + key},
		{Name: "shop", Host: "203.0.113.7", Port: 0, HostKey: "ssh-ed25519 " + key},
		{Name: "../x", Host: "203.0.113.7", Port: 22, HostKey: "ssh-ed25519 " + key},
		{Name: "shop", Host: "203.0.113.7", Port: 22, HostKey: "ssh-rsa " + key},
		{Name: "shop", Host: "203.0.113.7", Port: 22, HostKey: "ssh-ed25519 " + key + " izoh"},
	} {
		if _, err := checkServer(bad); !asFailure(err, &f) || f.Code != agentapi.CodeRejected {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestParseKeyscan(t *testing.T) {
	key := testHostKey(t)
	out := "# 203.0.113.7:22 SSH-2.0-OpenSSH_9.6\n[203.0.113.7]:2022 ssh-ed25519 " + key + "\n203.0.113.7 ssh-ed25519 " + key +
		"\n203.0.113.7 ssh-dss AAAA\nbuzuq\n"
	keys := parseKeyscan(out)
	if len(keys) != 1 || keys[0].Type != "ssh-ed25519" || !strings.HasPrefix(keys[0].Fingerprint, "SHA256:") || keys[0].Key != key {
		t.Fatalf("%+v", keys)
	}
}

// fakeSSH — PATH dagi soxta ssh: argumentlar, known_hosts va skript matnini out papkaga yozadi, javob — stdout.
func fakeSSH(t *testing.T, stdout string) (out string) {
	t.Helper()
	bin, out := t.TempDir(), t.TempDir()
	write(t, filepath.Join(bin, "ssh"), `#!/bin/sh
for a in "$@"; do
  echo "$a" >> "`+out+`/args"
  case $a in UserKnownHostsFile=*) cat "${a#UserKnownHostsFile=}" >> "`+out+`/known_hosts" ;; esac
done
cat > "`+out+`/script"
printf '%s' '`+stdout+`'
`)
	if err := os.Chmod(filepath.Join(bin, "ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return out
}

func TestReadonlySession(t *testing.T) {
	out := fakeSSH(t, "PG_READONLY_USER=deploy_readonly\nPG_READONLY_PASSWORD=abc123\nPG_READONLY_UNTIL=2030-01-01T00:10:00Z\n")
	a := New(Config{ScriptsDir: scriptsDir(t)}, slog.New(slog.DiscardHandler))
	key := testHostKey(t)
	tg, err := checkServer(agentapi.Server{Name: "shop", Host: "203.0.113.7", Port: 2022, HostKey: "ssh-ed25519 " + key})
	if err != nil {
		t.Fatal(err)
	}
	cr, err := a.readonlyCreds(context.Background(), tg)
	if err != nil || cr.user != "deploy_readonly" || cr.password != "abc123" || cr.serverUntil.Year() != 2030 {
		t.Fatalf("creds: %+v %v", cr, err)
	}
	args, _ := os.ReadFile(filepath.Join(out, "args"))
	for _, want := range []string{"StrictHostKeyChecking=yes", "GlobalKnownHostsFile=/dev/null", "root@203.0.113.7", "2022"} {
		if !strings.Contains(string(args), want+"\n") {
			t.Errorf("ssh argumentlarida %q yóq:\n%s", want, args)
		}
	}
	kh, _ := os.ReadFile(filepath.Join(out, "known_hosts"))
	if string(kh) != "[203.0.113.7]:2022 ssh-ed25519 "+key+"\n" {
		t.Fatalf("known_hosts = %q", kh)
	}
	script, _ := os.ReadFile(filepath.Join(out, "script"))
	if !strings.Contains(string(script), "pg_ro_parol_qoy \"$parol\" \"$muddat\"") {
		t.Fatal("cmd_readonly_session yuborilmadi")
	}
	// Keşdan (ssh qayta chaqirilmaydi); «Qóllaş» dan keyin drop — yangisi olinadi.
	_ = os.Remove(filepath.Join(out, "script"))
	if _, err := a.readonlyCreds(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "script")); err == nil {
		t.Fatal("keş işlamadi")
	}
	a.creds.drop(tg.addr())
	if _, err := a.readonlyCreds(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "script")); err != nil {
		t.Fatal("drop dan keyin yangi sessiya olinmadi")
	}
	if _, err := parseSession("PG_READONLY_USER=x\n"); err == nil {
		t.Fatal("parolsiz chiqiş o'tdi")
	}
}

func TestScripts(t *testing.T) {
	dir := scriptsDir(t)
	a := New(Config{ScriptsDir: dir}, slog.New(slog.DiscardHandler))
	if c := a.scriptsCheck(context.Background()); !c.OK {
		t.Fatalf("bir xil papka: %+v", c)
	}
	write(t, filepath.Join(dir, "cmd_readonly_set.sh"), "echo ózgargan\n")
	_ = os.Remove(filepath.Join(dir, "logs.sh"))
	write(t, filepath.Join(dir, "boshqa.sh"), "x\n")
	st := map[string]agentapi.ScriptFile{}
	for _, f := range a.scripts(context.Background()).Files {
		st[f.Name] = f
	}
	if st["base.sh"].Status != agentapi.ScriptOK || st["logs.sh"].Status != agentapi.ScriptMissing || st["boshqa.sh"].Status != agentapi.ScriptExtra {
		t.Fatalf("holatlar: %+v", st)
	}
	d := st["cmd_readonly_set.sh"]
	if d.Status != agentapi.ScriptDiffers || !strings.Contains(d.Diff, "+echo ózgargan") || !strings.Contains(d.Diff, "--- namuna/cmd_readonly_set.sh") {
		t.Fatalf("diff: %+v", d)
	}
	c := a.scriptsCheck(context.Background())
	if c.OK || !strings.Contains(c.Detail, "logs.sh") || !strings.Contains(c.Detail, "cmd_readonly_set.sh") {
		t.Fatalf("check: %+v", c)
	}
}

func TestScriptDetail(t *testing.T) {
	dir := scriptsDir(t)
	a := New(Config{ScriptsDir: dir}, slog.New(slog.DiscardHandler))
	// Hamma namuna fayllarining vazifasi yozilgan (yangi fayl qóşilsa — scriptRoles ga ham).
	entries, _ := remoteFS.ReadDir("remote")
	for _, e := range entries {
		if scriptRoles[e.Name()] == "" {
			t.Errorf("%s: role yóq", e.Name())
		}
	}
	write(t, filepath.Join(dir, "cmd_readonly_set.sh"), "echo ózgargan\n")
	_ = os.Remove(filepath.Join(dir, "logs.sh"))
	write(t, filepath.Join(dir, "boshqa.sh"), "x\n")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	get := func(path string, out any) int {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
		return resp.StatusCode
	}
	var d agentapi.ScriptDetail
	if get("/v1/scripts/base.sh", &d); d.Status != agentapi.ScriptOK || d.Installed == nil || d.Reference == nil ||
		*d.Installed != *d.Reference || d.Diff != "" || d.Role == "" {
		t.Fatalf("ok: %+v", d)
	}
	d = agentapi.ScriptDetail{}
	if get("/v1/scripts/cmd_readonly_set.sh", &d); d.Status != agentapi.ScriptDiffers || *d.Installed != "echo ózgargan\n" ||
		!strings.Contains(d.Diff, "+echo ózgargan") || d.Reference == nil {
		t.Fatalf("differs: %+v", d)
	}
	d = agentapi.ScriptDetail{}
	if get("/v1/scripts/logs.sh", &d); d.Status != agentapi.ScriptMissing || d.Installed != nil || d.Reference == nil {
		t.Fatalf("missing: %+v", d)
	}
	d = agentapi.ScriptDetail{}
	if get("/v1/scripts/boshqa.sh", &d); d.Status != agentapi.ScriptExtra || d.Reference != nil || *d.Installed != "x\n" {
		t.Fatalf("extra: %+v", d)
	}
	var sc agentapi.Scripts
	get("/v1/scripts", &sc)
	for _, f := range sc.Files {
		if f.Name == "pg.sh" && f.Role == "" {
			t.Fatalf("list role: %+v", f)
		}
	}
	// Nomaʼlum nom, yól ajratgiç, nuqta — not_found; papka tashqarisidagi fayl óqilmaydi.
	write(t, filepath.Join(filepath.Dir(dir), "sir.sh"), "secret\n")
	for _, name := range []string{"yoq.sh", "..%2Fsir.sh", "%2E%2E%2Fsir.sh", "Base.sh", "base.sh.bak", ".sh"} {
		var f agentapi.Failure
		if code := get("/v1/scripts/"+name, &f); code != http.StatusUnprocessableEntity || f.Code != agentapi.CodeNotFound {
			t.Fatalf("%s: %d %+v", name, code, f)
		}
	}
}

func TestParseProxy(t *testing.T) {
	for out, want := range map[string]string{
		"user root\nproxyjump root@notify.eskiz.uz:2022\nport 22\n": "ProxyJump root@notify.eskiz.uz:2022",
		"proxycommand ssh -W %h:%p bastion\n":                       "ProxyCommand ssh -W %h:%p bastion",
		"proxyjump none\nproxycommand none\nproxyusefdpass no\n":    "",
		"user root\nport 22\n":                                      "",
	} {
		if got := parseProxy(out); got != want {
			t.Errorf("%q → %q, kutilgan %q", out, got, want)
		}
	}
}
