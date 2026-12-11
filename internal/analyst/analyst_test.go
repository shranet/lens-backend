package analyst

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIgnored(t *testing.T) {
	m, err := ParseIgnore("# izoh\nshop-backend/storage/\n*.log\nshop-backend/config/prod.php\n**/fixtures/*.csv\n")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		rel   string
		dir   bool
		want  bool
		label string
	}{
		{".env", false, true, "standart .env"},
		{"api/.env.production", false, true, ".env.*"},
		{"api/.env.example", false, false, "namuna kiradi"},
		{"a/b/.git", true, true, "git"},
		{"web/node_modules", true, true, "node_modules"},
		{"keys/server.pem", false, true, "pem"},
		{"deploy/id_ed25519", false, true, "ssh kalit"},
		{"dumps/prod.sql.gz", false, true, "dump"},
		{".claude", true, true, "claude sozlamalari"},
		{"x/.mcp.json", false, true, "mcp token"},
		{"shop-backend/storage", true, true, "proyekt: papka"},
		{"shop-backend/storage", false, false, "papka qoidasi faylga emas"},
		{"other/storage", true, false, "ildizdan boşqa joyda emas"},
		{"logs/app.log", false, true, "*.log"},
		{"shop-backend/config/prod.php", false, true, "aniq yól"},
		{"shop-backend/config/dev.php", false, false, "boşqa fayl"},
		{"a/b/fixtures/users.csv", false, true, "**"},
		{"fixtures/users.csv", false, true, "** — 0 qism"},
		{"shop-backend/app/Services/TokenService.php", false, false, "kod"},
	}
	for _, c := range cases {
		if got := m.Ignored(c.rel, c.dir); got != c.want {
			t.Errorf("%s: %s (dir=%v) = %v", c.label, c.rel, c.dir, got)
		}
	}
	for text, frag := range map[string]string{"!.env": "«!»", "a/../b": "yaroqsiz", "[a": "naqş", "a\\b": "yaroqsiz"} {
		if _, err := ParseIgnore(text); err == nil || !strings.Contains(err.Error(), frag) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := ParseIgnore(strings.Repeat("a\n", MaxIgnoreSize)); err == nil {
		t.Error("katta fayl ótdi")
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

func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func TestSync(t *testing.T) {
	src, dst, outside := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "app/main.go"), "package main\n")
	write(t, filepath.Join(src, "app/.env"), "DB_PASSWORD=x\n")
	write(t, filepath.Join(src, "app/.env.example"), "DB_PASSWORD=\n")
	write(t, filepath.Join(src, "app/storage/user.json"), "{}")
	write(t, filepath.Join(src, ".git/config"), "[core]\n")
	write(t, filepath.Join(src, "big.bin"), strings.Repeat("x", MaxFileSize+1))
	write(t, filepath.Join(src, "app/secret_notes.txt"), "?")
	write(t, filepath.Join(outside, "id_ed25519"), "KALIT")
	if err := os.Symlink(filepath.Join(outside, "id_ed25519"), filepath.Join(src, "app/link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "linkdir")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dst, "old.txt"), "eski")
	m, err := ParseIgnore("app/storage/\n")
	if err != nil {
		t.Fatal(err)
	}
	st, err := Sync(src, dst, m)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"app/.env.example", "app/main.go", "app/secret_notes.txt"}
	if got := files(t, dst); !slices.Equal(got, want) {
		t.Fatalf("nusxa = %v", got)
	}
	if st.Files != 3 || !slices.Equal(st.TooBig, []string{"big.bin"}) || !slices.Contains(st.Suspicious, "app/secret_notes.txt") {
		t.Fatalf("stats = %+v", st)
	}
	// Ózgargan fayl yangilanadi, óçirilgani nusxadan ham ketadi.
	write(t, filepath.Join(src, "app/main.go"), "package main // yangi\n")
	if err := os.Remove(filepath.Join(src, "app/secret_notes.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(src, dst, m); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dst); !slices.Equal(got, []string{"app/.env.example", "app/main.go"}) {
		t.Fatalf("ikkinçi nusxa = %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "app/main.go")); !strings.Contains(string(b), "yangi") {
		t.Fatalf("yangilanmadi: %q", b)
	}
	if sc, err := Scan(src, m); err != nil || sc.Files != 2 {
		t.Fatalf("scan = %+v %v", sc, err)
	}
}

func TestParseAndClean(t *testing.T) {
	out := `{"type":"result","subtype":"success","is_error":false,"num_turns":7,"duration_ms":41000,"total_cost_usd":0.21,
"result":"Xulosa: bonus 5%.\n` + "```go\\nfunc bonus() int { return 5 }\\n```" + `\nTekşiriş:\n` + "```sql\\nSELECT count(*) FROM orders\\n```" + `\nToken: sk-ant-oat01-ABCDEFGHIJKLMNOP va maxfiy-token-qiymati"}`
	r, err := Parse([]byte(out), "maxfiy-token-qiymati")
	if err != nil {
		t.Fatal(err)
	}
	if r.Turns != 7 || r.CostUSD != 0.21 || r.DurationMS != 41000 {
		t.Fatalf("%+v", r)
	}
	for _, bad := range []string{"func bonus", "sk-ant-oat01", "maxfiy-token-qiymati"} {
		if strings.Contains(r.Answer, bad) {
			t.Errorf("javobda %q qoldi:\n%s", bad, r.Answer)
		}
	}
	for _, good := range []string{"[kod olib taşlandi]", "SELECT count(*) FROM orders", "Xulosa: bonus 5%."} {
		if !strings.Contains(r.Answer, good) {
			t.Errorf("javobda %q yóq:\n%s", good, r.Answer)
		}
	}
	if _, err := Parse([]byte(`{"subtype":"error_max_turns","is_error":true,"num_turns":30}`)); err == nil ||
		!strings.Contains(err.Error(), "turn çegarasi") {
		t.Fatalf("max turns: %v", err)
	}
	if _, err := Parse([]byte(`{"subtype":"success","is_error":true,"api_error_status":401,"result":"Failed to authenticate"}`)); err == nil ||
		!strings.Contains(err.Error(), "token yaroqsiz") {
		t.Fatalf("401: %v", err)
	}
	if _, err := Parse([]byte("emas json")); err == nil {
		t.Fatal("json emas ótdi")
	}
	if long := Clean(strings.Repeat("a", MaxAnswer+10)); !strings.HasSuffix(long, "[qirqildi]") {
		t.Fatal("uzun javob qirqilmadi")
	}
	if !strings.HasPrefix(Image(), "slens-analyst:") || !strings.Contains(BuildFiles()["Dockerfile"], "claude-code@"+ClaudeVersion) {
		t.Fatal("image")
	}
	args := strings.Join(Args(), " ")
	for _, want := range []string{"--restricted", "--strict-mcp-config", "--tools Read,Grep,Glob", "--model sonnet", "--max-turns 30"} {
		if !strings.Contains(args, want) {
			t.Errorf("args da %q yóq", want)
		}
	}
}
