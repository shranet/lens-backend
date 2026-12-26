package web_test

// Haqiqiy PostgreSQL (scripts/test.sh, TEST_DATABASE_URL) va soxta agent (unix socket) bilan panel API va MCP.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/ssh"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/db"
	"github.com/shranet/lens-backend/internal/files"
	"github.com/shranet/lens-backend/internal/web"
)

// fakeAgent — oxirgi sörovlarni eslab qoladi. hostKey — ssh-keyscan javobi ("tur base64").
type fakeAgent struct {
	mu     sync.Mutex
	db     []agentapi.DBRequest
	logs   []agentapi.LogsRequest
	apply  []agentapi.ApplyRequest
	check  []agentapi.ServerRequest
	ask    []agentapi.AskRequest
	python []agentapi.PythonRequest
	// pyJobs — agentdagi işlar (id → natija; nil — hali yuryapti); pyHold — yangi işlar pyRelease gaça yuradi.
	pyJobs  map[string]*agentapi.PythonResult
	pyHold  bool
	pyKills []string
	// askGate — bölsa, /v1/ask javobi undan signal kutadi (faol savol testi).
	askGate chan struct{}
	scripts []string
	hostKey agentapi.HostKey
}

func (f *fakeAgent) serve(t *testing.T) string {
	sock := filepath.Join(t.TempDir(), "a.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	js := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("GET /v1/folders", func(w http.ResponseWriter, r *http.Request) {
		js(w, agentapi.FoldersResult{Folders: []string{"ruvex-shop", "ruvex-blog"}})
	})
	mux.HandleFunc("POST /v1/project/info", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.InfoRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		js(w, agentapi.ProjectInfo{Folder: req.Folder, DocsRepo: "shop-docs", Repos: []string{"shop-docs"},
			DBConf: agentapi.Conf{Present: true, SHA: "abc", Text: "db shop_main\n"}, DBs: []string{"shop_main"},
			LogConf: agentapi.Conf{Present: true, SHA: "log1", Text: "project shop\n"}, LogProject: "shop"})
	})
	mux.HandleFunc("POST /v1/db", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.DBRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.db = append(f.db, req)
		f.mu.Unlock()
		if req.SQL == "bad" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			js(w, agentapi.Failure{Code: agentapi.CodeRejected, Message: "rad etildi: SELECT emas"})
			return
		}
		js(w, agentapi.DBResult{Columns: []string{"n"}, Rows: [][]string{{"1"}}})
	})
	mux.HandleFunc("POST /v1/logs", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.LogsRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.logs = append(f.logs, req)
		f.mu.Unlock()
		js(w, agentapi.LogsResult{Sections: []agentapi.LogSection{{Source: "app", Status: "ok", Content: "salom"}}})
	})
	mux.HandleFunc("POST /v1/ask", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.AskRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.ask = append(f.ask, req)
		gate := f.askGate
		f.mu.Unlock()
		if gate != nil {
			<-gate
		}
		js(w, agentapi.AskResult{Answer: "Bonus 5% — orders.bonus ustuni. " + req.Question, CostUSD: 0.12, Turns: 4, DurationMS: 900})
	})
	mux.HandleFunc("POST /v1/python/start", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.PythonRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.python = append(f.python, req)
		id := fmt.Sprintf("%012x", len(f.python))
		if f.pyJobs == nil {
			f.pyJobs = map[string]*agentapi.PythonResult{}
		}
		f.pyJobs[id] = nil
		if !f.pyHold {
			f.pyJobs[id] = &agentapi.PythonResult{Status: agentapi.PythonOK, Stdout: "jami: 42\n", Queries: 1, Rows: 42, DurationMS: 700}
		}
		js(w, agentapi.PythonStarted{ID: id})
	})
	mux.HandleFunc("POST /v1/python/status", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.PythonStatusRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		out := agentapi.PythonStatuses{Jobs: []agentapi.PythonStatus{}}
		for _, id := range req.IDs {
			res, ok := f.pyJobs[id]
			switch {
			case !ok:
				out.Jobs = append(out.Jobs, agentapi.PythonStatus{ID: id, Result: agentapi.PythonResult{Status: agentapi.PythonLost}})
			case res == nil:
				out.Jobs = append(out.Jobs, agentapi.PythonStatus{ID: id, Running: true})
			default:
				out.Jobs = append(out.Jobs, agentapi.PythonStatus{ID: id, Result: *res})
			}
		}
		js(w, out)
	})
	mux.HandleFunc("POST /v1/python/kill", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.PythonJobRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.pyKills = append(f.pyKills, req.ID)
		if res, ok := f.pyJobs[req.ID]; ok && res == nil {
			f.pyJobs[req.ID] = &agentapi.PythonResult{Status: agentapi.PythonKilled, ExitCode: -1, Stderr: "[slens] iş töxtatildi"}
		}
		js(w, struct{}{})
	})
	mux.HandleFunc("POST /v1/python/log", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.PythonLogRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		data := "qator " + req.Stream + "\n"
		js(w, agentapi.PythonLog{Data: data[min(int(req.Offset), len(data)):], Next: int64(len(data)), Size: int64(len(data))})
	})
	mux.HandleFunc("POST /v1/ask/files", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.AskFilesRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		js(w, agentapi.AskFilesResult{Path: "shop-docs/.slensignore", Source: "text", Files: 12, Suspicious: []string{"api/secret.txt"}, TooBig: []string{}})
	})
	mux.HandleFunc("POST /v1/db/apply", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.ApplyRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.apply = append(f.apply, req)
		f.mu.Unlock()
		if req.SHA != "abc" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			js(w, agentapi.Failure{Code: agentapi.CodeChanged, Message: "db-read.conf orada özgardi"})
			return
		}
		js(w, agentapi.ApplyResult{OK: true, Output: "NATIJA=ozgartirildi\n", SHA: "abc", Text: "db " + strings.ReplaceAll(req.Folder, "-", "_") + "\n"})
	})
	mux.HandleFunc("POST /v1/server/scan", func(w http.ResponseWriter, r *http.Request) {
		js(w, agentapi.ScanResult{Keys: []agentapi.HostKey{f.hostKey}})
	})
	mux.HandleFunc("POST /v1/server/check", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.ServerRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.check = append(f.check, req)
		f.mu.Unlock()
		if req.Server.HostKey == "" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			js(w, agentapi.Failure{Code: agentapi.CodeServerUnverified, Message: "Server host kaliti tasdiqlanmagan"})
			return
		}
		js(w, agentapi.CheckResult{OK: true, Output: "host: shop\n"})
	})
	mux.HandleFunc("POST /v1/git/changes", func(w http.ResponseWriter, r *http.Request) {
		js(w, agentapi.GitChanges{Repos: []agentapi.GitRepo{{Name: "shop-backend", Files: []agentapi.GitFile{{Path: "main.go", Status: agentapi.GitModified}}}}})
	})
	mux.HandleFunc("POST /v1/git/file", func(w http.ResponseWriter, r *http.Request) {
		var req agentapi.GitFileRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		js(w, agentapi.GitFileContent{GitFile: agentapi.GitFile{Path: req.Path}, New: req.Folder + "/" + req.Repo + "/" + req.Path})
	})
	mux.HandleFunc("POST /v1/git/save", func(w http.ResponseWriter, r *http.Request) {
		js(w, agentapi.GitSaved{Head: "yangi"})
	})
	mux.HandleFunc("POST /v1/git/push", func(w http.ResponseWriter, r *http.Request) { js(w, struct{}{}) })
	mux.HandleFunc("GET /v1/scripts", func(w http.ResponseWriter, r *http.Request) {
		js(w, agentapi.Scripts{Dir: "/scripts", Files: []agentapi.ScriptFile{{Name: "base.sh", Role: "Umumiy", Status: agentapi.ScriptOK},
			{Name: "pg.sh", Role: "PostgreSQL", Status: agentapi.ScriptDiffers, Diff: "--- namuna/pg.sh\n"}}})
	})
	mux.HandleFunc("GET /v1/scripts/{name}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.scripts = append(f.scripts, r.PathValue("name"))
		f.mu.Unlock()
		if r.PathValue("name") != "pg.sh" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			js(w, agentapi.Failure{Code: agentapi.CodeNotFound, Message: "Bunday skript yöq."})
			return
		}
		inst, ref := "echo a\n", "echo b\n"
		js(w, agentapi.ScriptDetail{Name: "pg.sh", Role: "PostgreSQL", Status: agentapi.ScriptDiffers, Installed: &inst, Reference: &ref,
			Diff: "-echo b\n+echo a\n"})
	})
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		js(w, agentapi.Health{Checks: []agentapi.Check{{Name: "ssh", OK: false, Detail: "kalit yöq"}}})
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return sock
}

type env struct {
	t     *testing.T
	srv   *httptest.Server
	q     *db.Queries
	pool  *pgxpool.Pool
	agent *fakeAgent
}

func setup(t *testing.T) *env {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL yöq (scripts/test.sh)")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, "TRUNCATE users, servers, projects, audit_log RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	fa := &fakeAgent{hostKey: genHostKey(t)}
	log := slog.New(slog.DiscardHandler)
	c := core.New(pool, agentapi.NewClient(fa.serve(t)), files.NewClient(serveFiles(t)), log)
	srv := httptest.NewServer(web.New(c, log, web.NewMCP(c)))
	t.Cleanup(srv.Close)
	wctx, stopWorkers := context.WithCancel(context.Background())
	workers := make(chan struct{})
	go func() {
		defer close(workers)
		var wg sync.WaitGroup
		wg.Go(func() { c.RunAskWorkers(wctx) })
		wg.Go(func() { c.RunPythonWatch(wctx) })
		wg.Wait()
	}()
	t.Cleanup(func() {
		stopWorkers()
		<-workers
	})
	e := &env{t: t, srv: srv, q: c.Q, pool: pool, agent: fa}
	e.user("admin", true)
	e.user("ali", false)
	e.user("vali", false)
	return e
}

const password = "parol-12345"

func (e *env) user(login string, admin bool) int64 {
	hash, err := core.HashPassword(password)
	if err != nil {
		e.t.Fatal(err)
	}
	u, err := e.q.CreateUser(context.Background(), db.CreateUserParams{Login: login, Name: login, PasswordHash: hash, IsAdmin: admin})
	if err != nil {
		e.t.Fatal(err)
	}
	return u.ID
}

type client struct {
	e *env
	c *http.Client
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, c: &http.Client{Jar: jar}}
}

func (e *env) login(login string) *client {
	c := e.client()
	if code, body := c.do("POST", "/api/auth/login", map[string]string{"login": login, "password": password}); code != 200 {
		e.t.Fatalf("login %s: %d %s", login, code, body)
	}
	return c
}

func (c *client) do(method, path string, body any) (int, string) {
	c.e.t.Helper()
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.c.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func (c *client) json(method, path string, body, out any) {
	c.e.t.Helper()
	code, raw := c.do(method, path, body)
	if code != 200 {
		c.e.t.Fatalf("%s %s: %d %s", method, path, code, raw)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(raw), out); err != nil {
			c.e.t.Fatalf("%s: %v", raw, err)
		}
	}
}

func TestAuthAndAccess(t *testing.T) {
	e := setup(t)
	anon := e.client()
	if code, _ := anon.do("GET", "/api/me", nil); code != 401 {
		t.Fatalf("anon /api/me = %d", code)
	}
	if code, _ := anon.do("POST", "/api/auth/login", map[string]string{"login": "ali", "password": "notogri-123"}); code != 401 {
		t.Fatalf("notöğri parol = %d", code)
	}
	admin := e.login("admin")
	ali := e.login("ali")
	vali := e.login("vali")

	// CSRF: boşqa Origin va JSON bölmagan POST — rad.
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/me/ssh-keys", strings.NewReader(`{"key":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	if resp, err := ali.c.Do(req); err != nil || resp.StatusCode != 403 {
		t.Fatalf("CSRF content-type: %v %v", resp.StatusCode, err)
	}

	if code, _ := ali.do("GET", "/api/admin/users", nil); code != 403 {
		t.Fatalf("user admin sahifasiga kirdi: %d", code)
	}
	var scan []map[string]any
	admin.json("GET", "/api/admin/projects/scan", nil, &scan)
	if len(scan) != 2 {
		t.Fatalf("scan = %v", scan)
	}
	if code, _ := admin.do("POST", "/api/admin/projects", map[string]any{"folders": []string{"boşqa"}}); code != 400 {
		t.Fatalf("yöq papka qöşildi: %d", code)
	}
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)

	var users []struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	admin.json("GET", "/api/admin/users", nil, &users)
	var aliID int64
	for _, u := range users {
		if u.Login == "ali" {
			aliID = u.ID
		}
	}
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{aliID}}, nil)

	var ps []map[string]any
	ali.json("GET", "/api/projects", nil, &ps)
	if len(ps) != 1 || ps[0]["folder"] != "ruvex-shop" {
		t.Fatalf("ali proyektlari = %v", ps)
	}
	vali.json("GET", "/api/projects", nil, &ps)
	if len(ps) != 0 {
		t.Fatalf("vali proyektlari = %v", ps)
	}
	if code, _ := vali.do("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "SELECT 1"}); code != 404 {
		t.Fatalf("aʼzo bölmagan sörov: %d", code)
	}

	// Server biriktirilmagan va db-read.conf qöllanmagan — agentga bormaydi.
	if code, body := ali.do("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "SELECT 1"}); code != 409 || !strings.Contains(body, "no_server") {
		t.Fatalf("serversiz: %d %s", code, body)
	}
	srv := e.server(admin, "shop", "203.0.113.7", 22)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/server", map[string]any{"server_id": srv}, nil)
	if code, body := ali.do("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "SELECT 1"}); code != 409 || !strings.Contains(body, "not_applied") {
		t.Fatalf("qöllanmagan: %d %s", code, body)
	}
	if len(e.agent.db) != 0 {
		t.Fatalf("agentga bordi: %+v", e.agent.db)
	}
	admin.json("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "abc"}, nil)

	var res agentapi.DBResult
	ali.json("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "SELECT 1"}, &res)
	if len(res.Rows) != 1 || len(e.agent.db) != 1 || e.agent.db[0].Folder != "ruvex-shop" || e.agent.db[0].Kind != "query" ||
		e.agent.db[0].Conf != "db ruvex_shop\n" || e.agent.db[0].Server.Name != "shop" || e.agent.db[0].Server.HostKey == "" {
		t.Fatalf("query: %+v %+v", res, e.agent.db)
	}
	if code, _ := ali.do("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "SELECT 1", "target": "prod"}); code != 400 {
		t.Fatalf("target maydoni qabul qilindi: %d", code)
	}
	code, body := ali.do("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "bad"})
	if code != 422 || !strings.Contains(body, "rad etildi") {
		t.Fatalf("agent xatosi: %d %s", code, body)
	}
	if code, _ := ali.do("POST", "/api/projects/ruvex-shop/logs", map[string]any{"sources": []string{"app"}, "full_pii": true}); code != 403 {
		t.Fatalf("full_pii user uçun: %d", code)
	}
	// log-read.conf qöllanmagunça loglar yopiq; qöllaş — faqat admin, körilgan sha bilan.
	if code, body := admin.do("POST", "/api/projects/ruvex-shop/logs", map[string]any{"sources": []string{"app"}}); code != 409 || !strings.Contains(body, "not_applied") {
		t.Fatalf("qöllanmagan loglar: %d %s", code, body)
	}
	if code, _ := ali.do("POST", "/api/projects/ruvex-shop/logs/apply", map[string]string{"sha": "log1"}); code != 403 {
		t.Fatalf("logs apply user uçun: %d", code)
	}
	if code, body := admin.do("POST", "/api/projects/ruvex-shop/logs/apply", map[string]string{"sha": "eski"}); code != 409 || !strings.Contains(body, "changed") {
		t.Fatalf("eski sha: %d %s", code, body)
	}
	admin.json("POST", "/api/projects/ruvex-shop/logs/apply", map[string]string{"sha": "log1"}, nil)
	var pinfo struct {
		LogConf struct {
			AppliedProject string `json:"applied_project"`
			AppliedSHA     string `json:"applied_sha"`
		} `json:"log_conf"`
	}
	admin.json("GET", "/api/projects/ruvex-shop", nil, &pinfo)
	if pinfo.LogConf.AppliedProject != "shop" || pinfo.LogConf.AppliedSHA != "log1" {
		t.Fatalf("log_conf: %+v", pinfo.LogConf)
	}
	admin.json("POST", "/api/projects/ruvex-shop/logs", map[string]any{"sources": []string{"app"}, "full_pii": true}, nil)
	if l := e.agent.logs[len(e.agent.logs)-1]; l.Project != "shop" || l.Server.Name != "shop" || l.Conf != "" {
		t.Fatalf("agentga project: %+v", l)
	}
	// graylog — qöllangan matn agentga boradi (git dagisi emas); eski qöllaşda matn yöq — qayta «Qöllaş».
	if _, err := e.pool.Exec(context.Background(), `UPDATE log_applied SET conf_text = ''`); err != nil {
		t.Fatal(err)
	}
	if code, body := admin.do("POST", "/api/projects/ruvex-shop/logs", map[string]any{"sources": []string{"graylog"}}); code != 409 || !strings.Contains(body, "qayta") {
		t.Fatalf("graylog eski qöllaş: %d %s", code, body)
	}
	admin.json("POST", "/api/projects/ruvex-shop/logs/apply", map[string]string{"sha": "log1"}, nil)
	admin.json("POST", "/api/projects/ruvex-shop/logs", map[string]any{"sources": []string{"graylog"}, "query": "api:x", "group_by": "api"}, nil)
	if l := e.agent.logs[len(e.agent.logs)-1]; l.Conf != "project shop\n" || l.Query != "api:x" || l.GroupBy != "api" {
		t.Fatalf("graylog sörovi: %+v", l)
	}
	if code, _ := ali.do("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "abc"}); code != 403 {
		t.Fatalf("apply user uçun: %d", code)
	}

	var audit []map[string]any
	admin.json("GET", "/api/admin/audit?limit=50", nil, &audit)
	found := false
	for _, a := range audit {
		if a["action"] == "db_query" && a["user_login"] == "ali" {
			found = strings.Contains(string(mustJSON(a["detail"])), "SELECT 1")
		}
	}
	if !found {
		t.Fatalf("audit da db_query yöq: %v", audit)
	}

	// Bloklangan user sessiyasi işlamaydi.
	admin.json("PATCH", "/api/admin/users/"+itoa(aliID), map[string]any{"blocked": true}, nil)
	if code, _ := ali.do("GET", "/api/me", nil); code != 401 {
		t.Fatalf("bloklangan user: %d", code)
	}
}

func genKey(t *testing.T) string {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

// genHostKey — soxta ssh-keyscan javobi uçun haqiqiy ssh-ed25519 kalit.
func genHostKey(t *testing.T) agentapi.HostKey {
	f := strings.Fields(genKey(t))
	k, err := agentapi.ParseHostKey(f[0], f[1])
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// server — admin server qöşadi va host kalitini tasdiqlaydi; id qaytadi.
func (e *env) server(admin *client, name, host string, port int) int64 {
	var srv struct {
		ID int64 `json:"id"`
	}
	admin.json("POST", "/api/admin/servers", map[string]any{"name": name, "host": host, "port": port, "note": ""}, &srv)
	admin.json("POST", "/api/admin/servers/"+itoa(srv.ID)+"/trust", map[string]any{"fingerprints": []string{e.agent.hostKey.Fingerprint}}, nil)
	return srv.ID
}

func mustJSON(v any) []byte { raw, _ := json.Marshal(v); return raw }

func itoa(n int64) string { raw, _ := json.Marshal(n); return string(raw) }

func TestSSHKeysAndTokens(t *testing.T) {
	e := setup(t)
	ali := e.login("ali")
	if code, _ := ali.do("POST", "/api/me/ssh-keys", map[string]string{"key": "-----BEGIN OPENSSH PRIVATE KEY-----"}); code != 400 {
		t.Fatalf("maxfiy kalit: %d", code)
	}
	if code, _ := ali.do("POST", "/api/me/ssh-keys", map[string]string{"key": `command="x" ` + genKey(t) + " a@b"}); code != 400 {
		t.Fatalf("variantli kalit: %d", code)
	}
	ali.json("POST", "/api/me/ssh-keys", map[string]string{"key": genKey(t) + " ali@pc"}, nil)
	var keys []map[string]any
	ali.json("GET", "/api/me/ssh-keys", nil, &keys)
	if len(keys) != 1 || keys[0]["comment"] != "ali@pc" || !strings.HasPrefix(keys[0]["fingerprint"].(string), "SHA256:") {
		t.Fatalf("keys = %v", keys)
	}

	var tok struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	tok.ID, tok.Token = e.mcpToken("ali")

	call := func(token, body string) (int, string) {
		req, _ := http.NewRequest("POST", e.srv.URL+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	if code, _ := call("slens_notogri", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != 401 {
		t.Fatalf("notöğri token: %d", code)
	}
	code, body := call(tok.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	for _, name := range []string{"projects", "db_list", "db_schema", "db_query", "prod_logs", "read_conf_guide", "read_conf_check", "devbox_guide", "devbox_check", "project_ask", "project_ask_result", "ask_ignore_guide", "ask_ignore_check", "python_run", "python_run_result", "python_kill"} {
		if code != 200 || !strings.Contains(body, `"`+name+`"`) {
			t.Fatalf("tools/list: %d %s", code, body)
		}
	}
	code, body = call(tok.Token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"db_query","arguments":{"project":"ruvex-shop","db":"shop_main","sql":"SELECT 1"}}}`)
	if code != 200 || !strings.Contains(body, `"isError":true`) || len(e.agent.db) != 0 {
		t.Fatalf("aʼzo bölmagan proyekt MCP da: %d %s", code, body)
	}

	// read_conf_guide / read_conf_check: aʼzo bölmasa — xato; aʼzo — git dagi va berilgan matn tekşiriladi.
	check := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_conf_check","arguments":{"project":"ruvex-shop"}}}`
	if code, body = call(tok.Token, check); code != 200 || !strings.Contains(body, `"isError":true`) {
		t.Fatalf("read_conf_check aʼzosiz: %d %s", code, body)
	}
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop"}}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{2}}, nil)
	code, body = call(tok.Token, check)
	for _, frag := range []string{`\"source\":\"git\"`, `\"path\":\"shop-docs/deploy/db-read.conf\"`, `\"applied\":\"not_applied\"`, `birorta hide`, `\"project\":\"shop\"`} {
		if code != 200 || !strings.Contains(body, frag) {
			t.Fatalf("read_conf_check git: %q yöq: %d %s", frag, code, body)
		}
	}
	code, body = call(tok.Token, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read_conf_check","arguments":{"project":"ruvex-shop","db_read":"db shop_main\nfoo"}}}`)
	if code != 200 || !strings.Contains(body, `\"source\":\"text\"`) || !strings.Contains(body, `\"git\":\"differs\"`) || !strings.Contains(body, `nomaʼlum kalit söz: foo`) {
		t.Fatalf("read_conf_check matn: %d %s", code, body)
	}
	code, body = call(tok.Token, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"devbox_check","arguments":{"project":"ruvex-shop","devbox":"{\"base\":\"debian:13.2\",\"apt\":[\"python\"],\"env\":{\"PATH\":\"x\"}}"}}}`)
	for _, frag := range []string{`\"ok\":false`, `\"field\":\"config.apt\"`, `\"suggest\":\"python3\"`, `\"field\":\"config.env\"`, `\"path\":\"shop-docs/devbox.json\"`} {
		if code != 200 || !strings.Contains(body, frag) {
			t.Fatalf("devbox_check: %q yöq: %d %s", frag, code, body)
		}
	}
	code, body = call(tok.Token, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"devbox_check","arguments":{"project":"ruvex-shop","devbox":"{\"base\":\"debian:13.2\",\"ide\":true}"}}}`)
	if code != 200 || !strings.Contains(body, `\"ok\":true`) || !strings.Contains(body, `slens-dev/devbox:`) {
		t.Fatalf("devbox_check ok: %d %s", code, body)
	}
	code, body = call(tok.Token, `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"devbox_guide","arguments":{}}}`)
	if code != 200 || !strings.Contains(body, "trixie") || strings.Contains(body, `"isError":true`) {
		t.Fatalf("devbox_guide: %d %s", code, body)
	}
	code, body = call(tok.Token, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"read_conf_guide","arguments":{}}}`)
	if code != 200 || !strings.Contains(body, "db-read.conf") || strings.Contains(body, `"isError":true`) {
		t.Fatalf("read_conf_guide: %d %s", code, body)
	}

	ali.json("DELETE", "/api/me/tokens/"+itoa(tok.ID), nil, nil)
	if code, _ := call(tok.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != 401 {
		t.Fatalf("bekor qilingan token: %d", code)
	}
}

func TestAdminStatus(t *testing.T) {
	e := setup(t)
	var st struct {
		AgentOK bool             `json:"agent_ok"`
		Error   string           `json:"agent_error"`
		Checks  []agentapi.Check `json:"checks"`
		Scripts *struct {
			Dir        string                `json:"dir"`
			Files      []agentapi.ScriptFile `json:"files"`
			InstallCmd string                `json:"install_cmd"`
			ReviewCmd  string                `json:"review_cmd"`
		} `json:"scripts"`
	}
	e.login("admin").json("GET", "/api/admin/status", nil, &st)
	if !st.AgentOK || len(st.Checks) != 1 || st.Checks[0].Detail != "kalit yöq" {
		t.Fatalf("status: %+v", st)
	}
	if sc := st.Scripts; sc == nil || sc.Dir != "/scripts" || len(sc.Files) != 2 || sc.Files[1].Status != "differs" ||
		!strings.HasPrefix(sc.InstallCmd, "install -d -m 755 ~/.config/slens/scripts && ") || !strings.HasPrefix(sc.ReviewCmd, "diff -ru ") {
		t.Fatalf("scripts: %+v", st.Scripts)
	}
	if code, _ := e.login("ali").do("GET", "/api/admin/status", nil); code != 403 {
		t.Fatalf("user status: %d", code)
	}

	// Agent socketi yöq: holat sahifasi sababni aytadi, boşqa sörovlar 503 agent_down.
	log := slog.New(slog.DiscardHandler)
	pool, _ := pgxpool.New(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	t.Cleanup(pool.Close)
	c := core.New(pool, agentapi.NewClient(filepath.Join(t.TempDir(), "yoq.sock")), files.NewClient(filepath.Join(t.TempDir(), "yoq.sock")), log)
	e.srv = httptest.NewServer(web.New(c, log, nil))
	t.Cleanup(e.srv.Close)
	adm := e.login("admin")
	st.Scripts = nil
	adm.json("GET", "/api/admin/status", nil, &st)
	if st.AgentOK || !strings.Contains(st.Error, "socketi yöq") || st.Scripts != nil {
		t.Fatalf("down status: %+v", st)
	}
	if code, body := adm.do("GET", "/api/admin/dev", nil); code != 503 || !strings.Contains(body, "agent_down") {
		t.Fatalf("dev: %d %s", code, body)
	}
}

func TestAdminScripts(t *testing.T) {
	e := setup(t)
	adm := e.login("admin")
	var list struct {
		Dir        string              `json:"dir"`
		Files      []map[string]string `json:"files"`
		InstallCmd string              `json:"install_cmd"`
		ReviewCmd  string              `json:"review_cmd"`
	}
	adm.json("GET", "/api/admin/scripts", nil, &list)
	if list.Dir != "/scripts" || len(list.Files) != 2 || list.Files[1]["name"] != "pg.sh" || list.Files[1]["role"] != "PostgreSQL" ||
		list.Files[1]["status"] != "differs" || list.Files[1]["diff"] != "" || !strings.HasPrefix(list.InstallCmd, "install -d") ||
		!strings.HasPrefix(list.ReviewCmd, "diff -ru ") {
		t.Fatalf("list: %+v", list)
	}
	var d agentapi.ScriptDetail
	adm.json("GET", "/api/admin/scripts/pg.sh", nil, &d)
	if d.Name != "pg.sh" || d.Status != "differs" || d.Installed == nil || *d.Installed != "echo a\n" || *d.Reference != "echo b\n" ||
		d.Diff == "" || d.Role != "PostgreSQL" {
		t.Fatalf("detail: %+v", d)
	}
	if code, body := adm.do("GET", "/api/admin/scripts/base.sh", nil); code != 404 || !strings.Contains(body, "not_found") {
		t.Fatalf("agent not_found: %d %s", code, body)
	}
	// Yaroqsiz nom agentga yetib bormaydi.
	n := len(e.agent.scripts)
	for _, name := range []string{"..%2Fx.sh", "PG.sh", "pg", "a.b.sh"} {
		if code, _ := adm.do("GET", "/api/admin/scripts/"+name, nil); code != 404 {
			t.Fatalf("%s: %d", name, code)
		}
	}
	if len(e.agent.scripts) != n {
		t.Fatalf("yaroqsiz nom agentga ketdi: %v", e.agent.scripts)
	}
	for _, p := range []string{"/api/admin/scripts", "/api/admin/scripts/pg.sh"} {
		if code, _ := e.login("ali").do("GET", p, nil); code != 403 {
			t.Fatalf("user %s: %d", p, code)
		}
	}
}

func TestServers(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)
	for _, bad := range []map[string]any{
		{"name": "Shop", "host": "203.0.113.7", "port": 22, "note": ""},
		{"name": "shop", "host": "shop.example.uz", "port": 22, "note": ""},
		{"name": "shop", "host": "::ffff:203.0.113.7", "port": 22, "note": ""},
		{"name": "shop", "host": "203.0.113.7", "port": 70000, "note": ""},
	} {
		if code, _ := admin.do("POST", "/api/admin/servers", bad); code != 400 {
			t.Fatalf("%v: %d", bad, code)
		}
	}
	type serverOut struct {
		ID           int64    `json:"id"`
		Name         string   `json:"name"`
		Host         string   `json:"host"`
		Port         int      `json:"port"`
		Note         string   `json:"note"`
		Verified     bool     `json:"verified"`
		Fingerprints []string `json:"fingerprints"`
		Projects     []string `json:"projects"`
		CreatedAt    string   `json:"created_at"`
	}
	var a serverOut
	admin.json("POST", "/api/admin/servers", map[string]any{"name": "shop", "host": "203.0.113.7", "port": 22, "note": "asosiy"}, &a)
	if a.ID == 0 || a.Verified || len(a.Fingerprints) != 0 || len(a.Projects) != 0 || a.Note != "asosiy" || a.CreatedAt == "" {
		t.Fatalf("yangi server: %+v", a)
	}
	if code, body := admin.do("POST", "/api/admin/servers", map[string]any{"name": "shop2", "host": "203.0.113.7", "port": 22, "note": ""}); code != 400 || !strings.Contains(body, "band") {
		t.Fatalf("takror manzil: %d %s", code, body)
	}
	b := e.server(admin, "blog", "203.0.113.8", 2022)
	sa := itoa(a.ID)

	// Tasdiqlanmagan server: tekşiruv agentda server_unverified.
	if code, body := admin.do("POST", "/api/admin/servers/"+sa+"/check", map[string]any{}); code != 422 || !strings.Contains(body, "server_unverified") {
		t.Fatalf("tasdiqlanmagan check: %d %s", code, body)
	}
	var scan struct {
		Keys []map[string]string `json:"keys"`
	}
	admin.json("POST", "/api/admin/servers/"+sa+"/scan", map[string]any{}, &scan)
	if len(scan.Keys) != 1 || scan.Keys[0]["type"] != "ssh-ed25519" || scan.Keys[0]["fingerprint"] != e.agent.hostKey.Fingerprint || scan.Keys[0]["key"] != "" {
		t.Fatalf("scan: %+v", scan)
	}
	if code, body := admin.do("POST", "/api/admin/servers/"+sa+"/trust", map[string]any{"fingerprints": []string{"SHA256:boşqa"}}); code != 409 || !strings.Contains(body, "changed") {
		t.Fatalf("boşqa barmoq izi: %d %s", code, body)
	}
	admin.json("POST", "/api/admin/servers/"+sa+"/trust", map[string]any{"fingerprints": []string{e.agent.hostKey.Fingerprint}}, &a)
	if !a.Verified || len(a.Fingerprints) != 1 || a.Fingerprints[0] != e.agent.hostKey.Fingerprint {
		t.Fatalf("trust: %+v", a)
	}
	var chk struct {
		OK     bool   `json:"ok"`
		Output string `json:"output"`
	}
	admin.json("POST", "/api/admin/servers/"+sa+"/check", map[string]any{}, &chk)
	if last := e.agent.check[len(e.agent.check)-1]; !chk.OK || last.Server.HostKey != "ssh-ed25519 "+e.agent.hostKey.Key || last.Server.Port != 22 {
		t.Fatalf("check: %+v %+v", chk, last)
	}

	// Ikki proyekt bitta serverda: «Qöllaş» boşqasining qöllangan matnini ham yuboradi.
	for _, f := range []string{"ruvex-shop", "ruvex-blog"} {
		admin.json("PUT", "/api/admin/projects/"+f+"/server", map[string]any{"server_id": a.ID}, nil)
	}
	if code, body := admin.do("PUT", "/api/admin/projects/ruvex-shop/server", map[string]any{"server_id": 999}); code != 400 {
		t.Fatalf("yöq server: %d %s", code, body)
	}
	var list []serverOut
	admin.json("GET", "/api/admin/servers", nil, &list)
	if len(list) != 2 || list[1].Name != "shop" || strings.Join(list[1].Projects, ",") != "ruvex-blog,ruvex-shop" || !list[0].Verified {
		t.Fatalf("list: %+v", list)
	}
	for _, path := range []string{"/api/admin/projects/scan", "/api/admin/projects"} {
		var items []map[string]any
		admin.json("GET", path, nil, &items)
		if len(items) != 2 || items[0]["server"] == nil || items[0]["server"].(map[string]any)["name"] != "shop" {
			t.Fatalf("%s: %v", path, items)
		}
	}
	if code, body := admin.do("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "eski"}); code != 409 || !strings.Contains(body, "changed") {
		t.Fatalf("eski sha: %d %s", code, body)
	}
	admin.json("POST", "/api/projects/ruvex-blog/db/apply", map[string]string{"sha": "abc"}, nil)
	var ap struct {
		OK     bool   `json:"ok"`
		Output string `json:"output"`
	}
	admin.json("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "abc"}, &ap)
	last := e.agent.apply[len(e.agent.apply)-1]
	if !ap.OK || last.Folder != "ruvex-shop" || last.SHA != "abc" || last.Server.Name != "shop" ||
		len(last.Others) != 1 || last.Others[0] != (agentapi.AppliedConf{Folder: "ruvex-blog", Text: "db ruvex_blog\n"}) {
		t.Fatalf("apply: %+v %+v", ap, last)
	}
	admin.json("POST", "/api/projects/ruvex-shop/logs/apply", map[string]string{"sha": "log1"}, nil)

	type projectOut struct {
		Server *struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			Host     string `json:"host"`
			Port     int    `json:"port"`
			Verified bool   `json:"verified"`
		} `json:"server"`
		DBConf struct {
			AppliedSHA  *string `json:"applied_sha"`
			AppliedAt   *string `json:"applied_at"`
			AppliedText *string `json:"applied_text"`
		} `json:"db_conf"`
		LogConf struct {
			AppliedSHA *string `json:"applied_sha"`
		} `json:"log_conf"`
		Targets any `json:"targets"`
	}
	var p projectOut
	admin.json("GET", "/api/projects/ruvex-shop", nil, &p)
	if p.Server == nil || p.Server.Name != "shop" || p.Server.Host != "203.0.113.7" || p.Server.Port != 22 || !p.Server.Verified ||
		p.DBConf.AppliedSHA == nil || *p.DBConf.AppliedSHA != "abc" || p.DBConf.AppliedAt == nil || p.DBConf.AppliedText == nil || *p.DBConf.AppliedText != "db ruvex_shop\n" ||
		p.LogConf.AppliedSHA == nil || p.Targets != nil {
		t.Fatalf("project: %+v", p)
	}

	if code, body := admin.do("DELETE", "/api/admin/servers/"+sa, nil); code != 409 || !strings.Contains(body, "in_use") {
		t.Fatalf("band server öçdi: %d %s", code, body)
	}
	// Faqat izoh özgarsa — kalit va qöllanganlar qoladi.
	admin.json("PATCH", "/api/admin/servers/"+sa, map[string]any{"name": "shop", "host": "203.0.113.7", "port": 22, "note": "yangi"}, &a)
	admin.json("GET", "/api/projects/ruvex-shop", nil, &p)
	if !a.Verified || a.Note != "yangi" || p.DBConf.AppliedSHA == nil {
		t.Fatalf("izoh: %+v %+v", a, p)
	}
	// Port özgarsa — kalit tasdiqlanmagan, şu serverdagi qöllanganlar öçadi.
	admin.json("PATCH", "/api/admin/servers/"+sa, map[string]any{"name": "shop", "host": "203.0.113.7", "port": 2222, "note": "yangi"}, &a)
	p = projectOut{}
	admin.json("GET", "/api/projects/ruvex-shop", nil, &p)
	if a.Verified || a.Port != 2222 || p.DBConf.AppliedSHA != nil || p.LogConf.AppliedSHA != nil || p.Server.Verified {
		t.Fatalf("port: %+v %+v", a, p)
	}
	if code, body := admin.do("PATCH", "/api/admin/servers/"+sa, map[string]any{"name": "blog", "host": "203.0.113.7", "port": 2222, "note": ""}); code != 400 {
		t.Fatalf("band nom: %d %s", code, body)
	}

	// Proyekt serveri özgarsa — qöllanganlar öçadi; null — ajratiladi.
	admin.json("POST", "/api/admin/servers/"+sa+"/trust", map[string]any{"fingerprints": []string{e.agent.hostKey.Fingerprint}}, nil)
	admin.json("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "abc"}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/server", map[string]any{"server_id": a.ID}, nil)
	p = projectOut{}
	admin.json("GET", "/api/projects/ruvex-shop", nil, &p)
	if p.DBConf.AppliedSHA == nil {
		t.Fatal("öşa server qayta biriktirilganda qöllangan öçdi")
	}
	admin.json("PUT", "/api/admin/projects/ruvex-shop/server", map[string]any{"server_id": b}, nil)
	p = projectOut{}
	admin.json("GET", "/api/projects/ruvex-shop", nil, &p)
	if p.Server.Name != "blog" || p.DBConf.AppliedSHA != nil {
		t.Fatalf("boşqa server: %+v", p)
	}
	for _, f := range []string{"ruvex-shop", "ruvex-blog"} {
		admin.json("PUT", "/api/admin/projects/"+f+"/server", map[string]any{"server_id": nil}, nil)
	}
	p = projectOut{}
	admin.json("GET", "/api/projects/ruvex-shop", nil, &p)
	if p.Server != nil {
		t.Fatalf("ajratilmadi: %+v", p)
	}
	if code, body := admin.do("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "abc"}); code != 409 || !strings.Contains(body, "no_server") {
		t.Fatalf("serversiz apply: %d %s", code, body)
	}
	admin.json("DELETE", "/api/admin/servers/"+sa, nil, nil)
	if code, _ := admin.do("DELETE", "/api/admin/servers/"+sa, nil); code != 404 {
		t.Fatalf("ikkinçi öçiriş: %d", code)
	}
	if code, _ := e.login("ali").do("GET", "/api/admin/servers", nil); code != 403 {
		t.Fatalf("user serverlar: %d", code)
	}
	var audit []map[string]any
	admin.json("GET", "/api/admin/audit?limit=100", nil, &audit)
	actions := map[string]bool{}
	for _, x := range audit {
		actions[x["action"].(string)] = true
	}
	for _, want := range []string{"server_create", "server_update", "server_delete", "server_trust", "server_check", "project_server", "db_apply"} {
		if !actions[want] {
			t.Errorf("audit da %s yöq", want)
		}
	}
}

// User böyiça proyekt ruxsati: yaratişda va keyin — panel va MCP faqat şu proyektlarni köradi.
func TestUserProjects(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)

	if code, body := admin.do("POST", "/api/admin/users", map[string]any{"login": "sardor", "name": "Sardor", "password": password,
		"projects": []string{"ruvex-shop", "yoq-proyekt"}}); code != 400 || !strings.Contains(body, "Proyekt topilmadi") {
		t.Fatalf("yöq proyekt: %d %s", code, body)
	}
	var created struct {
		ID int64 `json:"id"`
	}
	admin.json("POST", "/api/admin/users", map[string]any{"login": "sardor", "name": "Sardor", "password": password,
		"projects": []string{"ruvex-shop", "ruvex-shop"}}, &created)
	sardor := e.login("sardor")
	var ps []map[string]any
	sardor.json("GET", "/api/projects", nil, &ps)
	if len(ps) != 1 || ps[0]["folder"] != "ruvex-shop" {
		t.Fatalf("yaratişda: %v", ps)
	}

	var res struct {
		Projects []string `json:"projects"`
	}
	admin.json("PUT", "/api/admin/users/"+itoa(created.ID)+"/projects", map[string]any{"projects": []string{"ruvex-blog"}}, &res)
	if !slices.Equal(res.Projects, []string{"ruvex-blog"}) {
		t.Fatalf("set: %v", res)
	}
	sardor.json("GET", "/api/projects", nil, &ps)
	if len(ps) != 1 || ps[0]["folder"] != "ruvex-blog" {
		t.Fatalf("özgartirilgandan keyin: %v", ps)
	}
	if code, _ := sardor.do("GET", "/api/projects/ruvex-shop", nil); code != 404 {
		t.Fatalf("ruxsatsiz proyekt: %d", code)
	}
	var users []struct {
		Login    string   `json:"login"`
		Projects []string `json:"projects"`
	}
	admin.json("GET", "/api/admin/users", nil, &users)
	for _, u := range users {
		if u.Login == "sardor" && !slices.Equal(u.Projects, []string{"ruvex-blog"}) {
			t.Fatalf("röyxatda: %v", u)
		}
	}
	if code, _ := admin.do("PUT", "/api/admin/users/"+itoa(created.ID)+"/projects", map[string]any{"projects": []string{"yoq"}}); code != 400 {
		t.Fatalf("yöq proyekt (set): %d", code)
	}
	sardor.json("GET", "/api/projects", nil, &ps)
	if len(ps) != 1 {
		t.Fatalf("rad etilgan set eski ruxsatni öçirmasin: %v", ps)
	}
	if code, _ := sardor.do("PUT", "/api/admin/users/"+itoa(created.ID)+"/projects", map[string]any{"projects": []string{"ruvex-shop"}}); code != 403 {
		t.Fatalf("admin emas: %d", code)
	}
}

// mcpToken — Claude Code OAuth ruxsati (mijoz, 1 soatlik access token, tirik refresh token) bazaga töğridan-töğri:
// MCP asboblari testlari uçun (töliq OAuth oqimi — oauth_test.go).
func (e *env) mcpToken(login string) (int64, string) {
	e.t.Helper()
	ctx := context.Background()
	u, err := e.q.GetUserByLogin(ctx, login)
	if err != nil {
		e.t.Fatal(err)
	}
	tok, hash, err := core.NewToken(web.TokenPrefix)
	if err != nil {
		e.t.Fatal(err)
	}
	cid := "slensc_test_" + tok[len(web.TokenPrefix):len(web.TokenPrefix)+12]
	if err := e.q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{ID: cid, Name: "Claude Code", RedirectUris: []string{"http://127.0.0.1/callback"}}); err != nil {
		e.t.Fatal(err)
	}
	now := time.Now()
	id, err := e.q.CreateOAuthToken(ctx, db.CreateOAuthTokenParams{UserID: u.ID, Name: "Claude Code", Prefix: tok[:len(web.TokenPrefix)+4],
		TokenHash: hash, ClientID: pgtype.Text{String: cid, Valid: true}, Resource: pgtype.Text{String: e.srv.URL + "/mcp", Valid: true},
		ExpiresAt: pgtype.Timestamptz{Time: now.Add(time.Hour), Valid: true}})
	if err != nil {
		e.t.Fatal(err)
	}
	_, rh, _ := core.NewToken("r_")
	if err := e.q.CreateOAuthRefresh(ctx, db.CreateOAuthRefreshParams{TokenHash: rh, TokenID: id,
		ExpiresAt: pgtype.Timestamptz{Time: now.Add(30 * 24 * time.Hour), Valid: true}}); err != nil {
		e.t.Fatal(err)
	}
	return id, tok
}

// mcpTool — MCP tools/call; javob matni (structuredContent ham şu yerda).
func (e *env) mcpTool(token, name string, args map[string]any) string {
	e.t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	req, _ := http.NewRequest("POST", e.srv.URL+"/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		e.t.Fatalf("%s: %d %s", name, resp.StatusCode, raw)
	}
	return string(raw)
}

// pythonStartAsync — python_run (iş yurib turadi, MCP javobi 45 s kutadi): sörov 1 s da uziladi, id bazadan.
func (e *env) pythonStartAsync(token string, args map[string]any) int64 {
	e.t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "python_run", "arguments": args}})
	req, _ := http.NewRequest("POST", e.srv.URL+"/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	if resp, err := (&http.Client{Timeout: time.Second}).Do(req); err == nil {
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		e.t.Fatalf("python_run kutmadi: %s", raw)
	}
	var id int64
	for range 50 {
		if err := e.pool.QueryRow(context.Background(), `SELECT id FROM python_jobs WHERE agent_id IS NOT NULL ORDER BY id DESC LIMIT 1`).Scan(&id); err == nil {
			return id
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatal("python işi boşlanmadi")
	return 0
}

// project_ask: faqat aʼzo proyekt, javob faqat egasiga, bir vaqtda bitta savol; .slensignore tekşiruvi.
func TestProjectAsk(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{2}}, nil)
	_, ali := e.mcpToken("ali")
	_, vali := e.mcpToken("vali")

	if body := e.mcpTool(ali, "project_ask", map[string]any{"project": "ruvex-blog", "question": "bonus?"}); !strings.Contains(body, `"isError":true`) {
		t.Fatalf("aʼzo emas: %s", body)
	}
	if body := e.mcpTool(ali, "project_ask", map[string]any{"project": "ruvex-shop", "question": "  "}); !strings.Contains(body, "Savol 1..2000") {
		t.Fatalf("böş savol: %s", body)
	}
	e.agent.mu.Lock()
	if len(e.agent.ask) != 0 {
		t.Fatalf("ruxsatsiz savol agentga ketdi: %v", e.agent.ask)
	}
	e.agent.mu.Unlock()

	body := e.mcpTool(ali, "project_ask", map[string]any{"project": "ruvex-shop", "question": "Bonus qanday hisoblanadi?"})
	for _, want := range []string{`"status":"done"`, "orders.bonus", `"cost_usd":0.12`, "db_query"} {
		if !strings.Contains(body, want) {
			t.Fatalf("javobda %q yöq: %s", want, body)
		}
	}
	e.agent.mu.Lock()
	if len(e.agent.ask) != 1 || e.agent.ask[0].Folder != "ruvex-shop" {
		t.Fatalf("agent: %+v", e.agent.ask)
	}
	e.agent.mu.Unlock()

	// Faol savol: ikkinçisi rad, natijani boşqa user köra olmaydi.
	gate := make(chan struct{})
	e.agent.mu.Lock()
	e.agent.askGate = gate
	e.agent.mu.Unlock()
	id, err := e.q.CreateAskJob(context.Background(), db.CreateAskJobParams{UserID: 2, ProjectID: 1, Question: "ikkinçi"})
	if err != nil {
		t.Fatal(err)
	}
	if body := e.mcpTool(ali, "project_ask", map[string]any{"project": "ruvex-shop", "question": "uçinçi"}); !strings.Contains(body, "hali tugamadi") {
		t.Fatalf("faol savol: %s", body)
	}
	if body := e.mcpTool(vali, "project_ask_result", map[string]any{"id": id}); !strings.Contains(body, "Savol topilmadi") {
		t.Fatalf("boşqa user natijasi: %s", body)
	}
	close(gate)
	if body := e.mcpTool(ali, "project_ask_result", map[string]any{"id": id}); !strings.Contains(body, `"status":"done"`) || !strings.Contains(body, "ikkinçi") {
		t.Fatalf("natija: %s", body)
	}

	if body := e.mcpTool(ali, "ask_ignore_check", map[string]any{"project": "ruvex-blog"}); !strings.Contains(body, `"isError":true`) {
		t.Fatalf("ask_ignore_check aʼzo emas: %s", body)
	}
	if body := e.mcpTool(ali, "ask_ignore_check", map[string]any{"project": "ruvex-shop", "ignore": "storage/\n"}); !strings.Contains(body, "api/secret.txt") {
		t.Fatalf("ask_ignore_check: %s", body)
	}
	if body := e.mcpTool(ali, "ask_ignore_guide", map[string]any{}); !strings.Contains(body, ".slensignore") {
		t.Fatalf("ask_ignore_guide: %s", body)
	}
}

// python_run: aʼzolik, server va qöllangan db-read.conf şart; agentga qöllangan matn ketadi; natija faqat egasiga;
// bir vaqtda bitta iş.
func TestPythonRun(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{2}}, nil)
	_, ali := e.mcpToken("ali")
	_, vali := e.mcpToken("vali")
	code := "from slens import query_df\nprint('jami:', len(query_df('ruvex_shop', 'SELECT 1')))"
	run := func(token string) string {
		return e.mcpTool(token, "python_run", map[string]any{"project": "ruvex-shop", "code": code})
	}

	if body := e.mcpTool(ali, "python_run", map[string]any{"project": "ruvex-blog", "code": code}); !strings.Contains(body, "topilmadi") {
		t.Fatalf("aʼzo emas: %s", body)
	}
	if body := run(ali); !strings.Contains(body, "server biriktirilmagan") {
		t.Fatalf("server yöq: %s", body)
	}
	sid := e.server(admin, "shop", "203.0.113.7", 22)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/server", map[string]any{"server_id": sid}, nil)
	if body := run(ali); !strings.Contains(body, "Qöllaş") {
		t.Fatalf("qöllanmagan: %s", body)
	}
	admin.json("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "abc"}, nil)
	e.agent.mu.Lock()
	if len(e.agent.python) != 0 {
		t.Fatalf("ruxsatsiz iş agentga ketdi: %v", e.agent.python)
	}
	e.agent.mu.Unlock()

	if body := run(ali); !strings.Contains(body, `\"status\":\"ok\"`) || !strings.Contains(body, "jami: 42") {
		t.Fatalf("ok: %s", body)
	}
	e.agent.mu.Lock()
	got := e.agent.python[0]
	e.agent.mu.Unlock()
	if got.Folder != "ruvex-shop" || got.Conf != "db ruvex_shop\n" || got.Server.Name != "shop" || got.Code != code {
		t.Fatalf("agent sörovi: %+v", got)
	}

	// Birinçi iş agentda yurib turibdi — ikkinçisi rad; natija faqat egasiga.
	e.agent.mu.Lock()
	e.agent.pyHold = true
	e.agent.mu.Unlock()
	id := e.pythonStartAsync(ali, map[string]any{"project": "ruvex-shop", "code": code})
	if body := run(ali); !strings.Contains(body, "hali tugamadi") {
		t.Fatalf("bitta vaqtda ikkita: %s", body)
	}
	e.agent.finish(fmt.Sprintf("%012x", 2), agentapi.PythonResult{Status: agentapi.PythonOK, Stdout: "jami: 42\n"})
	if body := e.mcpTool(vali, "python_run_result", map[string]any{"id": id}); !strings.Contains(body, "topilmadi") {
		t.Fatalf("boşqa user natijasi: %s", body)
	}
	if body := e.mcpTool(ali, "python_run_result", map[string]any{"id": id}); !strings.Contains(body, "jami: 42") {
		t.Fatalf("natija: %s", body)
	}
}

func (f *fakeAgent) finish(id string, res agentapi.PythonResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pyJobs[id] = &res
}
