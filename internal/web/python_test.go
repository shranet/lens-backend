package web_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

type pyJobView struct {
	ID        int64  `json:"id"`
	Folder    string `json:"folder"`
	UserLogin string `json:"user_login"`
	Mode      string `json:"mode"`
	Status    string `json:"status"`
	StoppedBy string `json:"stopped_by"`
	Code      string `json:"code"`
}

// waitJob — kuzatuvçi natijani yozgunça (panel orqali).
func waitJob(t *testing.T, admin *client, id int64, status string) pyJobView {
	t.Helper()
	var j pyJobView
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		admin.json("GET", fmt.Sprintf("/api/admin/python/jobs/%d", id), nil, &j)
		if j.Status == status {
			return j
		}
	}
	t.Fatalf("iş %d: %s kutilgan, %+v", id, status, j)
	return j
}

// Rejimlar: uzun — faqat admin va proyektga berilgan ruxsat bilan; ruxsat öçirilsa iş töxtaydi; panel: işlar, kod, log,
// töxtatiş; MCP python_kill — faqat egasi; audit.
func TestPythonModes(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	ali := e.login("ali")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{2}}, nil)
	sid := e.server(admin, "shop", "203.0.113.7", 22)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/server", map[string]any{"server_id": sid}, nil)
	admin.json("POST", "/api/projects/ruvex-shop/db/apply", map[string]string{"sha": "abc"}, nil)
	_, aliTok := e.mcpToken("ali")
	_, valiTok := e.mcpToken("vali")
	_, admTok := e.mcpToken("admin")
	code := "print(1)"
	long := map[string]any{"project": "ruvex-shop", "code": code, "mode": "uzun"}

	if body := e.mcpTool(aliTok, "python_run", long); !strings.Contains(body, "faqat admin") {
		t.Fatalf("aʼzo uzun: %s", body)
	}
	if body := e.mcpTool(admTok, "python_run", long); !strings.Contains(body, "ruxsat yöq") {
		t.Fatalf("ruxsatsiz: %s", body)
	}
	if body := e.mcpTool(admTok, "python_run", map[string]any{"project": "ruvex-shop", "code": code, "mode": "abadiy"}); !strings.Contains(body, "Rejim nomaʼlum") {
		t.Fatalf("nomaʼlum rejim: %s", body)
	}

	// Ruxsat: faqat admin, faqat ruxsatli rejim va ruxsat etilgan muddat.
	if code, _ := ali.do("POST", "/api/admin/python/grants", map[string]any{"folder": "ruvex-shop", "mode": "uzun", "hours": 24}); code != 403 {
		t.Fatalf("aʼzo ruxsat berdi: %d", code)
	}
	for _, bad := range []map[string]any{{"folder": "ruvex-shop", "mode": "uzun", "hours": 5}, {"folder": "ruvex-shop", "mode": "standart", "hours": 24}} {
		if code, body := admin.do("POST", "/api/admin/python/grants", bad); code != 400 {
			t.Fatalf("%v: %d %s", bad, code, body)
		}
	}
	admin.json("POST", "/api/admin/python/grants", map[string]any{"folder": "ruvex-shop", "mode": "uzun", "hours": 1}, nil)
	admin.json("POST", "/api/admin/python/grants", map[string]any{"folder": "ruvex-shop", "mode": "uzun", "hours": 24}, nil)
	var grants []struct {
		ID   int64  `json:"id"`
		Mode string `json:"mode"`
	}
	admin.json("GET", "/api/admin/python/grants", nil, &grants)
	if len(grants) != 1 || grants[0].Mode != "uzun" {
		t.Fatalf("yangi ruxsat eskisini öçirmadi: %+v", grants)
	}
	if body := e.mcpTool(admTok, "projects", map[string]any{}); !strings.Contains(body, `\"mode\":\"uzun\",\"until\"`) {
		t.Fatalf("admin rejimlari: %s", body)
	}
	if body := e.mcpTool(aliTok, "projects", map[string]any{}); strings.Contains(body, `uzun`) || !strings.Contains(body, `\"mode\":\"standart\"`) {
		t.Fatalf("aʼzo rejimlari: %s", body)
	}

	// Uzun iş yurib turadi: proyektda ikkinçisi rad; panelda körinadi; ruxsat öçirilsa töxtaydi.
	e.agent.mu.Lock()
	e.agent.pyHold = true
	e.agent.mu.Unlock()
	id := e.pythonStartAsync(admTok, long)
	e.agent.mu.Lock()
	last := e.agent.python[len(e.agent.python)-1]
	e.agent.mu.Unlock()
	if last.Mode != "uzun" {
		t.Fatalf("agentga rejim: %+v", last)
	}
	if body := e.mcpTool(admTok, "python_run", long); !strings.Contains(body, "uzun Python işi hali yuryapti") {
		t.Fatalf("ikkinçi uzun: %s", body)
	}
	var jobs []pyJobView
	admin.json("GET", "/api/admin/python/jobs", nil, &jobs)
	if len(jobs) != 1 || jobs[0].ID != id || jobs[0].Status != "running" || jobs[0].UserLogin != "admin" || jobs[0].Folder != "ruvex-shop" {
		t.Fatalf("panel röyxati: %+v", jobs)
	}
	var j pyJobView
	admin.json("GET", fmt.Sprintf("/api/admin/python/jobs/%d", id), nil, &j)
	if j.Code != code || j.Mode != "uzun" {
		t.Fatalf("panel işi: %+v", j)
	}
	var lg struct {
		Data string `json:"data"`
		Next int64  `json:"next"`
	}
	admin.json("GET", fmt.Sprintf("/api/admin/python/jobs/%d/log?stream=stderr&offset=0", id), nil, &lg)
	if lg.Data != "qator stderr\n" || lg.Next != 13 {
		t.Fatalf("log: %+v", lg)
	}
	if code, _ := admin.do("GET", fmt.Sprintf("/api/admin/python/jobs/%d/log?stream=env&offset=0", id), nil); code != 400 {
		t.Fatalf("log stream: %d", code)
	}
	if code, _ := ali.do("GET", fmt.Sprintf("/api/admin/python/jobs/%d", id), nil); code != 403 {
		t.Fatalf("aʼzo panel işi: %d", code)
	}
	admin.json("DELETE", fmt.Sprintf("/api/admin/python/grants/%d", grants[0].ID), nil, nil)
	if j := waitJob(t, admin, id, "killed"); j.StoppedBy != "ruxsat tugadi" {
		t.Fatalf("ruxsat öçirilganda: %+v", j)
	}
	if body := e.mcpTool(admTok, "python_run", long); !strings.Contains(body, "ruxsat yöq") {
		t.Fatalf("öçirilgan ruxsat: %s", body)
	}

	// Standart iş: boşqa user töxtata olmaydi, egasi (AI) va admin (panel) töxtatadi.
	id = e.pythonStartAsync(aliTok, map[string]any{"project": "ruvex-shop", "code": code})
	if body := e.mcpTool(valiTok, "python_kill", map[string]any{"id": id}); !strings.Contains(body, "topilmadi") {
		t.Fatalf("boşqa user töxtatdi: %s", body)
	}
	if body := e.mcpTool(aliTok, "python_kill", map[string]any{"id": id}); !strings.Contains(body, `\"ok\":true`) {
		t.Fatalf("python_kill: %s", body)
	}
	if j := waitJob(t, admin, id, "killed"); j.StoppedBy != "ai" {
		t.Fatalf("AI töxtatdi: %+v", j)
	}
	if body := e.mcpTool(aliTok, "python_run_result", map[string]any{"id": id}); !strings.Contains(body, `\"status\":\"killed\"`) {
		t.Fatalf("töxtatilgan natija: %s", body)
	}
	id = e.pythonStartAsync(aliTok, map[string]any{"project": "ruvex-shop", "code": code})
	admin.json("POST", fmt.Sprintf("/api/admin/python/jobs/%d/kill", id), map[string]any{}, nil)
	if j := waitJob(t, admin, id, "killed"); j.StoppedBy != "admin" {
		t.Fatalf("admin töxtatdi: %+v", j)
	}
	if code, _ := admin.do("POST", fmt.Sprintf("/api/admin/python/jobs/%d/kill", id), map[string]any{}); code != 409 {
		t.Fatalf("tugagan işni töxtatiş: %d", code)
	}

	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(DISTINCT action) FROM audit_log WHERE action IN
		('python', 'python_grant', 'python_revoke', 'python_kill', 'python_log')`).Scan(&n); err != nil || n != 5 {
		t.Fatalf("audit: %d %v", n, err)
	}
}
