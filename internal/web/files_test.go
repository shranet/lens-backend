package web_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/files"
)

// serveFiles — haqiqiy files servisi vaqtinçalik papkada.
func serveFiles(t *testing.T) string {
	t.Helper()
	s, err := files.Open(t.TempDir(), 1<<20, 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "f.sock")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = files.Serve(ctx, sock, files.Handler(s, slog.New(slog.DiscardHandler)))
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		_ = s.Close()
	})
	for range 100 {
		if c := files.NewClient(sock); c.Health(context.Background()) == nil {
			return sock
		}
	}
	t.Fatal("files servisi işga tuşmadi")
	return ""
}

func (c *client) upload(folder, path string, offset, total int, chunk []byte, marker bool) (int, string) {
	c.e.t.Helper()
	url := fmt.Sprintf("%s/api/projects/%s/files/upload?path=%s&offset=%d&total=%d", c.e.srv.URL, folder, path, offset, total)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(chunk))
	req.Header.Set("Content-Type", "application/octet-stream")
	if marker {
		req.Header.Set("X-Slens-Upload", "1")
	}
	resp, err := c.c.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func (c *client) raw(path string) (*http.Response, string) {
	c.e.t.Helper()
	resp, err := c.c.Get(c.e.srv.URL + path)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// Fayllar: köriş — aʼzolar, yozuv — faqat admin; proyekt papkasidan çiqib bölmaydi; MCP; audit.
func TestFiles(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{2}}, nil)
	ali := e.login("ali")

	// CSRF: maxsus header siz bölak qabul qilinmaydi.
	if code, _ := admin.upload("ruvex-shop", "tz.txt", 0, 5, []byte("salom"), false); code != 403 {
		t.Fatalf("header siz: %d", code)
	}
	if code, _ := ali.upload("ruvex-shop", "tz.txt", 0, 5, []byte("salom"), true); code != 403 {
		t.Fatalf("aʼzo yuklay oldi: %d", code)
	}
	data := []byte("Buyurtma qoidalari: öğ")
	if code, body := admin.upload("ruvex-shop", "tz.txt", 0, len(data), data[:10], true); code != 200 || !strings.Contains(body, `"received":10`) {
		t.Fatalf("1-bölak: %d %s", code, body)
	}
	if code, body := admin.upload("ruvex-shop", "tz.txt", 10, len(data), data[10:], true); code != 200 || !strings.Contains(body, `"done":true`) {
		t.Fatalf("2-bölak: %d %s", code, body)
	}
	admin.json("POST", "/api/projects/ruvex-blog/files/mkdir", map[string]string{"path": "sir"}, nil)
	if code, _ := admin.upload("ruvex-blog", "sir/x.txt", 0, 3, []byte("sir"), true); code != 200 {
		t.Fatalf("blog: %d", code)
	}

	var list struct {
		Entries []files.Entry `json:"entries"`
		Usage   files.Usage   `json:"usage"`
		CanEdit bool          `json:"can_edit"`
	}
	ali.json("GET", "/api/projects/ruvex-shop/files", nil, &list)
	if len(list.Entries) != 1 || list.Entries[0].Name != "tz.txt" || list.CanEdit || list.Usage.MaxFile != 1<<20 {
		t.Fatalf("list: %+v", list)
	}
	// Aʼzo bölmagan proyekt va yöl orqali boşqa proyekt — yöq.
	for _, p := range []string{
		"/api/projects/ruvex-blog/files",
		"/api/projects/ruvex-blog/files/raw?path=sir/x.txt",
		"/api/projects/ruvex-shop/files/raw?path=../ruvex-blog/sir/x.txt",
		"/api/projects/ruvex-shop/files/raw?path=%2e%2e/ruvex-blog/sir/x.txt",
		"/api/projects/..%2fruvex-blog/files/raw?path=sir/x.txt",
	} {
		if resp, body := ali.raw(p); resp.StatusCode == 200 || strings.Contains(body, "sir") && !strings.Contains(body, "error") {
			t.Fatalf("%s: %d %s", p, resp.StatusCode, body)
		}
	}
	resp, body := ali.raw("/api/projects/ruvex-shop/files/raw?path=tz.txt")
	if resp.StatusCode != 200 || body != string(data) || resp.Header.Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("yuklab oliş: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	resp, _ = ali.raw("/api/projects/ruvex-shop/files/raw?path=tz.txt&view=1")
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("köriş: %v", resp.Header)
	}

	// Yozuv amallari — faqat admin.
	for _, op := range []string{"mkdir", "delete"} {
		if code, _ := ali.do("POST", "/api/projects/ruvex-shop/files/"+op, map[string]string{"path": "tz.txt"}); code != 403 {
			t.Fatalf("aʼzo %s: %d", op, code)
		}
	}
	admin.json("POST", "/api/projects/ruvex-shop/files/mkdir", map[string]string{"path": "docs"}, nil)
	admin.json("POST", "/api/projects/ruvex-shop/files/rename", map[string]string{"from": "tz.txt", "to": "docs/tz.txt"}, nil)
	if code, body := admin.do("POST", "/api/projects/ruvex-shop/files/rename", map[string]string{"from": "docs/tz.txt", "to": "../ruvex-blog/tz.txt"}); code != 400 {
		t.Fatalf("../ ga köçiriş: %d %s", code, body)
	}
	if code, _ := admin.upload("ruvex-shop", "eski.doc", 0, 3, []byte("abc"), true); code != 415 {
		t.Fatalf("doc: %d", code)
	}

	// MCP: öqiş — aʼzo; yozuv — admin.
	_, aliTok := e.mcpToken("ali")
	_, admTok := e.mcpToken("admin")
	if body := e.mcpTool(aliTok, "files_list", map[string]any{"project": "ruvex-shop", "path": "docs"}); !strings.Contains(body, "tz.txt") {
		t.Fatalf("files_list: %s", body)
	}
	if body := e.mcpTool(aliTok, "files_list", map[string]any{"project": "ruvex-blog"}); !strings.Contains(body, `"isError":true`) {
		t.Fatalf("files_list aʼzo emas: %s", body)
	}
	body = e.mcpTool(aliTok, "file_read", map[string]any{"project": "ruvex-shop", "path": "docs/tz.txt", "limit": 10})
	if !strings.Contains(body, "Buyurtma") || !strings.Contains(body, "offset=10") || !strings.Contains(body, "işonçsiz") {
		t.Fatalf("file_read: %s", body)
	}
	if body := e.mcpTool(aliTok, "file_read", map[string]any{"project": "ruvex-shop", "path": "../ruvex-blog/sir/x.txt"}); !strings.Contains(body, `"isError":true`) {
		t.Fatalf("file_read ../: %s", body)
	}
	if body := e.mcpTool(aliTok, "file_save", map[string]any{"project": "ruvex-shop", "path": "r.md", "content": "x"}); !strings.Contains(body, "faqat admin") {
		t.Fatalf("aʼzo file_save: %s", body)
	}
	if body := e.mcpTool(aliTok, "file_upload_link", map[string]any{"project": "ruvex-shop"}); !strings.Contains(body, "faqat admin") {
		t.Fatalf("aʼzo file_upload_link: %s", body)
	}
	body = e.mcpTool(admTok, "file_save", map[string]any{"project": "ruvex-shop", "path": "reports/r.csv",
		"content": base64.StdEncoding.EncodeToString([]byte("a,b\n1,2\n")), "encoding": "base64"})
	if !strings.Contains(body, `"path":"reports/r.csv"`) || !strings.Contains(body, "tab=files") {
		t.Fatalf("file_save: %s", body)
	}
	if _, body := ali.raw("/api/projects/ruvex-shop/files/raw?path=reports/r.csv"); body != "a,b\n1,2\n" {
		t.Fatalf("saqlangan: %q", body)
	}
	if body := e.mcpTool(admTok, "file_upload_link", map[string]any{"project": "ruvex-shop", "path": "docs"}); !strings.Contains(body, "/p/ruvex-shop?path=docs\\u0026tab=files") &&
		!strings.Contains(body, "/p/ruvex-shop?path=docs&tab=files") {
		t.Fatalf("file_upload_link: %s", body)
	}

	// Audit: yuklaş, öqiş, yuklab oliş, özgartiriş.
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(DISTINCT action) FROM audit_log WHERE action IN
		('file_upload','file_read','file_download','file_mkdir','file_rename','file_save')`).Scan(&n); err != nil || n != 6 {
		t.Fatalf("audit: %d %v", n, err)
	}
}

// Ulaşiş: faqat admin yaratadi va öçiradi; havola login siz faqat şu faylni beradi (attachment, octet-stream);
// öçirilgan, nomaʼlum va faylsiz havola — 404; audit va hisoblagiç.
func TestFileShares(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop"}}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{2}}, nil)
	ali := e.login("ali")
	data := []byte("<html><script>alert(1)</script></html>")
	admin.json("POST", "/api/projects/ruvex-shop/files/mkdir", map[string]string{"path": "docs"}, nil)
	if code, body := admin.upload("ruvex-shop", "docs/sahifa.txt", 0, len(data), data, true); code != 200 {
		t.Fatalf("yuklaş: %d %s", code, body)
	}

	if code, _ := ali.do("POST", "/api/projects/ruvex-shop/files/share", map[string]any{"path": "docs/sahifa.txt", "hours": 24}); code != 403 {
		t.Fatalf("aʼzo ulaşdi: %d", code)
	}
	for _, bad := range []map[string]any{{"path": "docs/sahifa.txt", "hours": 5}, {"path": "docs/yoq.txt", "hours": 24}, {"path": "../x", "hours": 24}} {
		if code, body := admin.do("POST", "/api/projects/ruvex-shop/files/share", bad); code == 200 {
			t.Fatalf("%v: %d %s", bad, code, body)
		}
	}
	var sh struct {
		ID  int64  `json:"id"`
		URL string `json:"url"`
	}
	admin.json("POST", "/api/projects/ruvex-shop/files/share", map[string]any{"path": "docs/sahifa.txt", "hours": 24}, &sh)
	token := sh.URL[strings.LastIndex(sh.URL, "/s/")+3:]
	if !strings.HasPrefix(token, "s_") || len(token) < 40 {
		t.Fatalf("havola: %s", sh.URL)
	}

	anon := e.client()
	resp, body := anon.raw("/api/share/" + token)
	if resp.StatusCode != 200 || !strings.Contains(body, `"name":"sahifa.txt"`) || !strings.Contains(body, fmt.Sprintf(`"size":%d`, len(data))) {
		t.Fatalf("info: %d %s", resp.StatusCode, body)
	}
	resp, body = anon.raw("/api/share/" + token + "/download")
	if resp.StatusCode != 200 || body != string(data) || resp.Header.Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") || !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	if resp, _ := anon.raw("/api/share/s_notogri/download"); resp.StatusCode != 404 {
		t.Fatalf("nomaʼlum token: %d", resp.StatusCode)
	}

	var list []struct {
		ID        int64  `json:"id"`
		Path      string `json:"path"`
		Downloads int    `json:"downloads"`
	}
	admin.json("GET", "/api/projects/ruvex-shop/files/shares", nil, &list)
	if len(list) != 1 || list[0].Path != "docs/sahifa.txt" || list[0].Downloads != 1 {
		t.Fatalf("röyxat: %+v", list)
	}
	if code, _ := ali.do("GET", "/api/projects/ruvex-shop/files/shares", nil); code != 403 {
		t.Fatalf("aʼzo röyxati: %d", code)
	}

	// Fayl köçsa havola işlamaydi; öçirilgan havola ham.
	admin.json("POST", "/api/projects/ruvex-shop/files/rename", map[string]string{"from": "docs/sahifa.txt", "to": "docs/b.txt"}, nil)
	if resp, _ := anon.raw("/api/share/" + token); resp.StatusCode != 404 {
		t.Fatalf("faylsiz havola: %d", resp.StatusCode)
	}
	admin.json("POST", "/api/projects/ruvex-shop/files/rename", map[string]string{"from": "docs/b.txt", "to": "docs/sahifa.txt"}, nil)
	admin.json("DELETE", fmt.Sprintf("/api/projects/ruvex-shop/files/shares/%d", sh.ID), nil, nil)
	if resp, _ := anon.raw("/api/share/" + token + "/download"); resp.StatusCode != 404 {
		t.Fatalf("öçirilgan havola: %d", resp.StatusCode)
	}

	// MCP: faqat admin.
	_, aliTok := e.mcpToken("ali")
	_, admTok := e.mcpToken("admin")
	if body := e.mcpTool(aliTok, "file_share", map[string]any{"project": "ruvex-shop", "path": "docs/sahifa.txt"}); !strings.Contains(body, "faqat admin") {
		t.Fatalf("aʼzo file_share: %s", body)
	}
	if body := e.mcpTool(admTok, "file_share", map[string]any{"project": "ruvex-shop", "path": "docs/sahifa.txt", "hours": 1}); !strings.Contains(body, "/s/s_") {
		t.Fatalf("file_share: %s", body)
	}

	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(DISTINCT action) FROM audit_log WHERE action IN
		('file_share', 'file_share_download', 'file_share_revoke')`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("audit: %d %v", n, err)
	}
}
