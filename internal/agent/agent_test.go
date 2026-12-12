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
	"github.com/shranet/lens-backend/internal/analyst"
)

func TestSinceGrepSources(t *testing.T) {
	for in, want := range map[string]int{"": 3600, "1m": 60, "30m": 1800, "24h": 86400} {
		if got, ok := SinceSeconds(in); !ok || got != want {
			t.Errorf("%q → %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"0m", "25h", "1d", "abc"} {
		if _, ok := SinceSeconds(in); ok {
			t.Errorf("%q ötdi", in)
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
		t.Error("nomaʼlum manba ötdi")
	}
}

func TestParseSections(t *testing.T) {
	out := "# shop: app,redis\n=== app: ok\nqator 1\nqator 2\n\n=== redis: source_missing\nXATO: redis yöq\n=== boşqa: ok\nx\n"
	got := parseSections(out, []string{"app", "redis", "nginx-error"})
	if len(got) != 3 || got[0].Content != "qator 1\nqator 2" || got[1].Status != "source_missing" || got[2].Status != "error" {
		t.Fatalf("%+v", got)
	}
}

func TestTCPActive(t *testing.T) {
	hdr := "  sl  local_address rem_address   st\n"
	loop := hdr + "   0: 0100007F:1F90 0100007F:9C40 01 0\n"
	ext := hdr + "   1: 020011AC:1F90 010011AC:D2C4 01 0\n"
	listen := hdr + "   2: 00000000:1F90 00000000:0000 0A 0\n"
	ssh := hdr + "   3: 020011AC:0016 010011AC:D2C4 01 0\n" // SSH yöq — 22 port faollik emas
	if tcpActive(loop) || tcpActive(listen) || tcpActive(ssh) || !tcpActive(ext) {
		t.Fatal("tcpActive")
	}
}

// scriptsDir — agentdagi namuna nusxasi (owner köçirgan papka kabi).
func scriptsDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	entries, _ := remoteFS.ReadDir("remote")
	for _, e := range entries {
		raw, _ := remoteFS.ReadFile("remote/" + e.Name())
		write(t, filepath.Join(dir, e.Name()), string(raw))
	}
	return dir
}

func TestRemoteScript(t *testing.T) {
	dir := scriptsDir(t)
	s, err := remoteScript(dir, "logs_read", libsLogs, map[string]string{"QIDIRUV": "a'b"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s, "QIDIRUV_B64='YSdi'\nasosiy() {\n") || !strings.HasSuffix(s, "}\nasosiy \"$@\"\n") {
		t.Fatalf("skript boşi/oxiri: %.80q … %q", s, s[len(s)-30:])
	}
	for _, fn := range []string{"log_tozala()", "pg_readonly_grants()", "redis_holati()", "root_kerak()"} {
		if !strings.Contains(s, fn) {
			t.Errorf("%s yöq", fn)
		}
	}
	for _, c := range []string{"logs_read", "readonly_session", "readonly_set", "readonly_grants", "server_check"} {
		libs := libsPG
		if c == "logs_read" {
			libs = libsLogs
		}
		s, err := remoteScript(dir, c, libs, nil)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-n")
		cmd.Stdin = strings.NewReader(s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: bash -n: %v %s", c, err, out)
		}
	}
	// Papkadan öqiladi (namunadan emas): owner özgartirgani işlaydi, yöq fayl — scripts_missing.
	write(t, filepath.Join(dir, "cmd_readonly_set.sh"), "echo owner nusxasi\n")
	if s, _ := remoteScript(dir, "readonly_set", libsPG, nil); !strings.Contains(s, "echo owner nusxasi") {
		t.Fatal("papkadagi fayl öqilmadi")
	}
	_ = os.Remove(filepath.Join(dir, "pg_host.sh"))
	var f *agentapi.Failure
	if _, err := remoteScript(dir, "readonly_set", libsPG, nil); !asFailure(err, &f) || f.Code != agentapi.CodeScriptsMissing || !strings.Contains(f.Message, "pg_host.sh") {
		t.Fatalf("yöq skript: %v", err)
	}
	if _, err := remoteFS.ReadFile("remote/cmd_readonly_get.sh"); err == nil {
		t.Fatal("cmd_readonly_get.sh hali bor")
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
	write(t, filepath.Join(docs, "deploy/db-read.conf"), "server 203.0.113.7\ndb shop_main\nhide * public.users.password_hash\n")
	write(t, filepath.Join(docs, "deploy/log-read.conf"), "project shop\n")
	write(t, filepath.Join(docs, "devbox.json"), `{"base": "debian:13.2", "go": "1.26.10", "ide": true}`)
	write(t, filepath.Join(docs, "shop.code-workspace"), `{"folders": [{"path": "."}]}`)
	git(t, docs, "add", ".")
	git(t, docs, "commit", "-qm", "init")
	git(t, back, "add", ".")
	git(t, back, "commit", "-qm", "init")
	// Commit qilinmagan özgariş hisobga olinmaydi.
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
	if !i.DBConf.Present || i.DBConf.Error != "" || !strings.Contains(i.DBConf.Text, "password_hash") || len(i.DBConf.SHA) != 64 {
		t.Fatalf("db conf: %+v", i.DBConf)
	}
	if i.LogProject != "shop" || !i.Devbox.Present || i.Devbox.Error != "" || p.workspaceFile != "shop-docs/shop.code-workspace" {
		t.Fatalf("log/devbox: %+v %q", i, p.workspaceFile)
	}

	// Papkaning özi repo (workspace), içida servis repolari va *docs (eskiz-smsv2): conf docs repo ildizida.
	ws := filepath.Join(root, "eskiz-sms")
	write(t, filepath.Join(ws, "go.work"), "go 1.26\n")
	git(t, ws, "init", "-q")
	git(t, ws, "add", ".")
	git(t, ws, "commit", "-qm", "init")
	sdocs, sw := filepath.Join(ws, "smsdocs"), filepath.Join(ws, "smsworker")
	write(t, filepath.Join(sdocs, "db-read.conf"), "db sms\n")
	write(t, filepath.Join(sdocs, "devbox.json"), `{"base": "debian:13.2"}`)
	write(t, filepath.Join(sw, "main.go"), "package main\n")
	for _, d := range []string{sdocs, sw} {
		git(t, d, "init", "-q")
		git(t, d, "add", ".")
		git(t, d, "commit", "-qm", "init")
	}
	p, err = a.loadProject(context.Background(), "eskiz-sms")
	if err != nil {
		t.Fatal(err)
	}
	i = p.info
	if i.DocsRepo != "smsdocs" || !slices.Equal(i.Repos, []string{".", "smsdocs", "smsworker"}) {
		t.Fatalf("içki repolar: %+v", i)
	}
	if i.DBConf.Path != "smsdocs/db-read.conf" || i.DBConf.Error != "" || !slices.Equal(i.DBs, []string{"sms"}) || i.LogConf.Present {
		t.Fatalf("ildizdagi conf: %+v", i)
	}
	if i.Devbox.Path != "smsdocs/devbox.json" || i.Devbox.Error != "" {
		t.Fatalf("devbox: %+v", i.Devbox)
	}
	if got := docsCandidates([]string{".", "a-docs", "smsdocs", "x"}); !slices.Equal(got, []string{"a-docs", "smsdocs", "."}) {
		t.Fatalf("docsCandidates = %v", got)
	}

	if _, err := a.loadProject(context.Background(), "../etc"); err == nil {
		t.Fatal("yaroqsiz papka ötdi")
	}
	var f *agentapi.Failure
	if _, err := a.loadProject(context.Background(), "yoq-papka"); err == nil || !asFailure(err, &f) || f.Code != agentapi.CodeNotConfigured {
		t.Fatalf("yöq papka: %v", err)
	}
}

func asFailure(err error, f **agentapi.Failure) bool {
	x, ok := err.(*agentapi.Failure)
	*f = x
	return ok
}

// .slensignore (git HEAD) va standart röyxat: nusxaga sirlar kirmaydi; token yöq — tahlilçi işlamaydi.
func TestAskFiles(t *testing.T) {
	root := t.TempDir()
	docs := filepath.Join(root, "ruvex-shop", "shop-docs")
	back := filepath.Join(root, "ruvex-shop", "shop-backend")
	write(t, filepath.Join(docs, analyst.IgnoreFile), "shop-backend/storage/\n")
	write(t, filepath.Join(back, "app.go"), "package main\n")
	write(t, filepath.Join(back, ".env"), "DB_PASSWORD=x\n")
	write(t, filepath.Join(back, "storage/user.json"), "{}")
	write(t, filepath.Join(back, "api_token.txt"), "?")
	for _, d := range []string{docs, back} {
		git(t, d, "init", "-q")
		git(t, d, "add", ".")
		git(t, d, "commit", "-qm", "init")
	}
	a := New(Config{ProjectsDir: root, StateDir: t.TempDir()}, slog.New(slog.DiscardHandler))
	ctx := context.Background()
	res, err := a.handleAskFiles(ctx, agentapi.AskFilesRequest{Folder: "ruvex-shop"})
	if err != nil {
		t.Fatal(err)
	}
	// shop-docs/.slensignore, shop-backend/app.go, shop-backend/api_token.txt; .git, .env, storage — yöq.
	if res.Source != "git" || res.Path != "shop-docs/"+analyst.IgnoreFile || res.Files != 3 ||
		!slices.Equal(res.Suspicious, []string{"shop-backend/api_token.txt"}) {
		t.Fatalf("git: %+v", res)
	}
	bad := "!shop-backend/.env\n"
	if res, _ := a.handleAskFiles(ctx, agentapi.AskFilesRequest{Folder: "ruvex-shop", Ignore: &bad}); res.Error == "" {
		t.Fatalf("! qabul qilindi: %+v", res)
	}
	more := "shop-backend/storage/\napi_token.txt\n"
	if res, _ := a.handleAskFiles(ctx, agentapi.AskFilesRequest{Folder: "ruvex-shop", Ignore: &more}); res.Source != "text" || res.Files != 2 || len(res.Suspicious) != 0 {
		t.Fatalf("matn: %+v", res)
	}
	t.Setenv(analyst.TokenEnv, "")
	var f *agentapi.Failure
	if _, err := a.handleAsk(ctx, agentapi.AskRequest{Folder: "ruvex-shop", Question: "?"}); !asFailure(err, &f) || f.Code != agentapi.CodeNotConfigured {
		t.Fatalf("token yöq: %v", err)
	}
}
