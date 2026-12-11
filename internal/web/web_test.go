package web_test

// Haqiqiy PostgreSQL (scripts/test.sh, TEST_DATABASE_URL) va soxta agent (unix socket) bilan panel API va MCP.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/ssh"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/db"
	"github.com/shranet/lens-backend/internal/web"
)

// fakeAgent — oxirgi sórovlarni eslab qoladi.
type fakeAgent struct {
	mu   sync.Mutex
	db   []agentapi.DBRequest
	logs []agentapi.LogsRequest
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
			Targets: []agentapi.Target{{Name: "prod", Kind: "prod", Server: "203.0.113.7:22"}},
			DBConf:  agentapi.Conf{Present: true, SHA: "abc", Text: "db shop_main\n"}, DBs: []string{"shop_main"},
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
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		js(w, agentapi.Health{Checks: []agentapi.Check{{Name: "ssh", OK: false, Detail: "kalit yóq"}}})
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
	agent *fakeAgent
}

func setup(t *testing.T) *env {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL yóq (scripts/test.sh)")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, "TRUNCATE users, projects, audit_log RESTART IDENTITY CASCADE"); err != nil {
		t.Fatal(err)
	}
	fa := &fakeAgent{}
	log := slog.New(slog.DiscardHandler)
	c := core.New(pool, agentapi.NewClient(fa.serve(t)), log)
	srv := httptest.NewServer(web.New(c, log, web.NewMCP(c)))
	t.Cleanup(srv.Close)
	e := &env{t: t, srv: srv, q: c.Q, agent: fa}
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
		t.Fatalf("notóǵri parol = %d", code)
	}
	admin := e.login("admin")
	ali := e.login("ali")
	vali := e.login("vali")

	// CSRF: boşqa Origin va JSON bólmagan POST — rad.
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/me/tokens", strings.NewReader(`{"name":"x"}`))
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
	if code, _ := admin.do("POST", "/api/admin/projects", map[string]any{"folders": []string{"boshqa"}}); code != 400 {
		t.Fatalf("yóq papka qóşildi: %d", code)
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
		t.Fatalf("aʼzo bólmagan sórov: %d", code)
	}

	var res agentapi.DBResult
	ali.json("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "SELECT 1"}, &res)
	if len(res.Rows) != 1 || len(e.agent.db) != 1 || e.agent.db[0].Folder != "ruvex-shop" || e.agent.db[0].Kind != "query" {
		t.Fatalf("query: %+v %+v", res, e.agent.db)
	}
	code, body := ali.do("POST", "/api/projects/ruvex-shop/db/query", map[string]string{"db": "shop_main", "sql": "bad"})
	if code != 422 || !strings.Contains(body, "rad etildi") {
		t.Fatalf("agent xatosi: %d %s", code, body)
	}
	if code, _ := ali.do("POST", "/api/projects/ruvex-shop/logs", map[string]any{"sources": []string{"app"}, "full_pii": true}); code != 403 {
		t.Fatalf("full_pii user uçun: %d", code)
	}
	// log-read.conf qóllanmaguncha loglar yopiq; qóllaş — faqat admin, kórilgan sha bilan.
	if code, body := admin.do("POST", "/api/projects/ruvex-shop/logs", map[string]any{"sources": []string{"app"}}); code != 409 || !strings.Contains(body, "not_applied") {
		t.Fatalf("qóllanmagan loglar: %d %s", code, body)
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
	if l := e.agent.logs[len(e.agent.logs)-1]; l.Project != "shop" {
		t.Fatalf("agentga project: %+v", l)
	}
	if code, _ := ali.do("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"target": "prod"}); code != 403 {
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
		t.Fatalf("audit da db_query yóq: %v", audit)
	}

	// Bloklangan user sessiyasi ishlamaydi.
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
	ali.json("POST", "/api/me/tokens", map[string]string{"name": "noutbuk"}, &tok)
	if !strings.HasPrefix(tok.Token, web.TokenPrefix) {
		t.Fatalf("token = %q", tok.Token)
	}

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
		t.Fatalf("notóǵri token: %d", code)
	}
	code, body := call(tok.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	for _, name := range []string{"projects", "db_list", "db_schema", "db_query", "prod_logs"} {
		if code != 200 || !strings.Contains(body, `"`+name+`"`) {
			t.Fatalf("tools/list: %d %s", code, body)
		}
	}
	code, body = call(tok.Token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"db_query","arguments":{"project":"ruvex-shop","db":"shop_main","sql":"SELECT 1"}}}`)
	if code != 200 || !strings.Contains(body, `"isError":true`) || len(e.agent.db) != 0 {
		t.Fatalf("aʼzo bólmagan proyekt MCP da: %d %s", code, body)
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
	}
	e.login("admin").json("GET", "/api/admin/status", nil, &st)
	if !st.AgentOK || len(st.Checks) != 1 || st.Checks[0].Detail != "kalit yóq" {
		t.Fatalf("status: %+v", st)
	}
	if code, _ := e.login("ali").do("GET", "/api/admin/status", nil); code != 403 {
		t.Fatalf("user status: %d", code)
	}

	// Agent socketi yóq: holat sahifasi sababni aytadi, boşqa sórovlar 503 agent_down.
	log := slog.New(slog.DiscardHandler)
	pool, _ := pgxpool.New(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	t.Cleanup(pool.Close)
	c := core.New(pool, agentapi.NewClient(filepath.Join(t.TempDir(), "yoq.sock")), log)
	e.srv = httptest.NewServer(web.New(c, log, nil))
	t.Cleanup(e.srv.Close)
	adm := e.login("admin")
	adm.json("GET", "/api/admin/status", nil, &st)
	if st.AgentOK || !strings.Contains(st.Error, "socketi yóq") {
		t.Fatalf("down status: %+v", st)
	}
	if code, body := adm.do("GET", "/api/admin/dev", nil); code != 503 || !strings.Contains(body, "agent_down") {
		t.Fatalf("dev: %d %s", code, body)
	}
}
