package agent

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/agentapi"
)

func TestParseDBConf(t *testing.T) {
	c, err := parseDBConf(`# izoh
db   shop_main          # asosiy
db   shop_stat
hide *  public.users.password_hash
hide shop_main public.*.token
view shop_main public.v_daily
bypass_rls
`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"db shop_main", "db shop_stat",
		"hide shop_main public users password_hash", "hide shop_stat public users password_hash",
		"hide shop_main public * token",
		"open shop_main v public v_daily",
	}
	if !slices.Equal(c.rules, want) {
		t.Fatalf("rules = %q", c.rules)
	}
	if !c.bypass || c.server != "" || !slices.Equal(c.dbs, []string{"shop_main", "shop_stat"}) {
		t.Fatalf("conf = %+v", c)
	}
	bad := map[string]string{
		"":                                     "birorta db",
		"db x\nfoo y":                          "nomaʼlum",
		"db x\nhide y public.t.c":              "ro'yxatida yóq",
		"db x\nhide x public.t":                "notóǵri hide",
		"db x\nserver local":                   "local",
		"db x\nserver 1.2.3.4\nserver 1.2.3.4": "aynan bitta",
		"db x;drop":                            "notóǵri db",
		"db x\nview x public.v.w":              "notóǵri view",
	}
	for text, frag := range bad {
		if _, err := parseDBConf(text); err == nil || !strings.Contains(err.Error(), frag) {
			t.Errorf("%q: err = %v, kutilgan %q", text, err, frag)
		}
	}
	c, err = parseDBConf("server shop.example.uz:2022\ndb a\n")
	if err != nil || c.server != "shop.example.uz:2022" {
		t.Fatalf("server = %q, %v", c.server, err)
	}
}

func TestParseLogConf(t *testing.T) {
	p, s, err := parseLogConf("# x\nproject  shop   # izoh\n")
	if err != nil || p != "shop" || s != "" {
		t.Fatalf("%q %q %v", p, s, err)
	}
	if _, _, err := parseLogConf("server 1.2.3.4\n"); err == nil {
		t.Fatal("project siz o'tdi")
	}
	if _, _, err := parseLogConf("project ../x\n"); err == nil {
		t.Fatal("yaroqsiz project o'tdi")
	}
}

func TestSinceGrepSources(t *testing.T) {
	for in, want := range map[string]int{"": 3600, "1m": 60, "30m": 1800, "24h": 86400} {
		if got, ok := SinceSeconds(in); !ok || got != want {
			t.Errorf("%q → %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"0m", "25h", "1d", "abc"} {
		if _, ok := SinceSeconds(in); ok {
			t.Errorf("%q o'tdi", in)
		}
	}
	for in, want := range map[string]bool{"": true, "request_id=abc": true, "Xato 500": true, "-v": false, "$(id)": false, "a;b": false} {
		if GrepAllowed(in) != want {
			t.Errorf("grep %q", in)
		}
	}
	if s, ok := normSources([]string{"redis", "app", "redis"}); !ok || !slices.Equal(s, []string{"app", "redis"}) {
		t.Errorf("sources = %v", s)
	}
	if _, ok := normSources([]string{"shell"}); ok {
		t.Error("nomaʼlum manba o'tdi")
	}
}

func TestParseSections(t *testing.T) {
	out := "# shop: app,redis\n=== app: ok\nqator 1\nqator 2\n\n=== redis: source_missing\nXATO: redis yo'q\n=== boshqa: ok\nx\n"
	got := parseSections(out, []string{"app", "redis", "nginx-error"})
	if len(got) != 3 || got[0].Content != "qator 1\nqator 2" || got[1].Status != "source_missing" || got[2].Status != "error" {
		t.Fatalf("%+v", got)
	}
}

func TestTCPActive(t *testing.T) {
	hdr := "  sl  local_address rem_address   st\n"
	loop := hdr + "   0: 0100007F:1F90 0100007F:9C40 01 0\n"
	ext := hdr + "   1: 020011AC:0016 010011AC:D2C4 01 0\n"
	listen := hdr + "   2: 00000000:0016 00000000:0000 0A 0\n"
	if tcpActive(loop) || tcpActive(listen) || !tcpActive(ext) {
		t.Fatal("tcpActive")
	}
}

func TestRemoteScript(t *testing.T) {
	s, err := remoteScript("logs_read", libsLogs, map[string]string{"QIDIRUV": "a'b"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s, "QIDIRUV_B64='YSdi'\nasosiy() {\n") || !strings.HasSuffix(s, "}\nasosiy \"$@\"\n") {
		t.Fatalf("skript boshi/oxiri: %.80q … %q", s, s[len(s)-30:])
	}
	for _, fn := range []string{"log_tozala()", "pg_readonly_grants()", "redis_holati()", "root_kerak()"} {
		if !strings.Contains(s, fn) {
			t.Errorf("%s yo'q", fn)
		}
	}
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(s)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v %s", err, out)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadProject(t *testing.T) {
	root := t.TempDir()
	docs := filepath.Join(root, "ruvex-shop", "shop-docs")
	back := filepath.Join(root, "ruvex-shop", "shop-backend")
	for _, d := range []string{docs, back} {
		write(t, filepath.Join(d, "README.md"), "x\n")
		git(t, d, "init", "-q")
	}
	write(t, filepath.Join(docs, "deploy/targets/prod.json"), `{"server": "shop", "kind": "prod", "ipv4": "203.0.113.7"}`)
	write(t, filepath.Join(docs, "deploy/targets/stend.json"), `{"kind": "stend", "ipv4": "203.0.113.8", "ssh_port": 2022}`)
	write(t, filepath.Join(docs, "deploy/db-read.conf"), "db shop_main\nhide * public.users.password_hash\n")
	write(t, filepath.Join(docs, "deploy/log-read.conf"), "project shop\n")
	write(t, filepath.Join(docs, "devbox.json"), `{"base": "debian:13.2", "go": "1.26.10", "ide": true}`)
	write(t, filepath.Join(docs, "shop.code-workspace"), `{"folders": [{"path": "."}]}`)
	git(t, docs, "add", ".")
	git(t, docs, "commit", "-qm", "init")
	git(t, back, "add", ".")
	git(t, back, "commit", "-qm", "init")
	// Commit qilinmagan ózgariş hisobga olinmaydi.
	write(t, filepath.Join(docs, "deploy/db-read.conf"), "db shop_main\n")
	write(t, filepath.Join(root, "file.txt"), "papka emas\n")

	a := New(Config{ProjectsDir: root}, slog.New(slog.DiscardHandler))
	fs, err := a.folders()
	if err != nil || !slices.Equal(fs, []string{"ruvex-shop"}) {
		t.Fatalf("folders = %v %v", fs, err)
	}
	p, err := a.loadProject(context.Background(), "ruvex-shop")
	if err != nil {
		t.Fatal(err)
	}
	i := p.info
	if i.DocsRepo != "shop-docs" || !slices.Equal(i.Repos, []string{"shop-backend", "shop-docs"}) {
		t.Fatalf("repos: %+v", i)
	}
	if len(i.Targets) != 2 || i.Targets[0].Server != "203.0.113.7:22" || i.Targets[1].Server != "203.0.113.8:2022" {
		t.Fatalf("targets: %+v", i.Targets)
	}
	if !i.DBConf.Present || i.DBConf.Error != "" || !strings.Contains(i.DBConf.Text, "password_hash") || len(i.DBConf.SHA) != 64 {
		t.Fatalf("db conf: %+v", i.DBConf)
	}
	if i.LogProject != "shop" || !i.Devbox.Present || i.Devbox.Error != "" || p.workspaceFile != "shop-docs/shop.code-workspace" {
		t.Fatalf("log/devbox: %+v %q", i, p.workspaceFile)
	}
	if tg, err := p.target(""); err != nil || tg.Name != "prod" {
		t.Fatalf("target: %+v %v", tg, err)
	}
	if _, err := p.target("yoq"); err == nil {
		t.Fatal("yo'q target topildi")
	}
	if _, err := a.loadProject(context.Background(), "../etc"); err == nil {
		t.Fatal("yaroqsiz papka o'tdi")
	}
	var f *agentapi.Failure
	if _, err := a.loadProject(context.Background(), "yoq-papka"); err == nil || !asFailure(err, &f) || f.Code != agentapi.CodeNotConfigured {
		t.Fatalf("yo'q papka: %v", err)
	}
}

func asFailure(err error, f **agentapi.Failure) bool {
	x, ok := err.(*agentapi.Failure)
	*f = x
	return ok
}
