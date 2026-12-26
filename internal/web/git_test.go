package web_test

import (
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/agentapi"
)

// Diff: faqat proyekt aʼzolari; fayl köriş auditga yoziladi.
func TestGitDiff(t *testing.T) {
	e := setup(t)
	admin := e.login("admin")
	admin.json("POST", "/api/admin/projects", map[string]any{"folders": []string{"ruvex-shop", "ruvex-blog"}}, nil)
	admin.json("PUT", "/api/admin/projects/ruvex-shop/members", map[string]any{"user_ids": []int64{2}}, nil)
	ali, vali := e.login("ali"), e.login("vali")

	var ch agentapi.GitChanges
	ali.json("GET", "/api/projects/ruvex-shop/git", nil, &ch)
	if len(ch.Repos) != 1 || ch.Repos[0].Files[0].Path != "main.go" {
		t.Fatalf("%+v", ch)
	}
	var f agentapi.GitFileContent
	ali.json("GET", "/api/projects/ruvex-shop/git/file?repo=shop-backend&path=main.go", nil, &f)
	if f.New != "ruvex-shop/shop-backend/main.go" {
		t.Fatalf("%+v", f)
	}
	for _, p := range []string{"", "/commit?repo=shop-backend&commit=x", "/file?repo=shop-backend&path=main.go"} {
		if code, _ := vali.do("GET", "/api/projects/ruvex-shop/git"+p, nil); code != 404 {
			t.Errorf("begona user %q: %d", p, code)
		}
		if code, _ := ali.do("GET", "/api/projects/ruvex-blog/git"+p, nil); code != 404 {
			t.Errorf("begona proyekt %q: %d", p, code)
		}
		if code, _ := e.client().do("GET", "/api/projects/ruvex-shop/git"+p, nil); code != 401 {
			t.Errorf("kirmagan %q: %d", p, code)
		}
	}
	for p, body := range map[string]map[string]any{
		"/commit": {"repo": "shop-backend", "head": "x", "message": "m", "paths": []string{"main.go"}},
		"/push":   {"repo": "shop-backend", "head": "x"},
	} {
		if code, out := ali.do("POST", "/api/projects/ruvex-shop/git"+p, body); code != 200 {
			t.Errorf("aʼzo %q: %d %s", p, code, out)
		}
		if code, _ := vali.do("POST", "/api/projects/ruvex-shop/git"+p, body); code != 404 {
			t.Errorf("begona user %q: %d", p, code)
		}
		if code, _ := e.client().do("POST", "/api/projects/ruvex-shop/git"+p, body); code != 401 {
			t.Errorf("kirmagan %q: %d", p, code)
		}
	}
	if _, audit := admin.do("GET", "/api/admin/audit", nil); !strings.Contains(audit, "git_diff") ||
		!strings.Contains(audit, "git_commit") || !strings.Contains(audit, "git_push") {
		t.Errorf("audit: %s", audit)
	}
}
