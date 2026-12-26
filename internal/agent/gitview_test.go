package agent

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/agentapi"
)

// gitAgent — skript konteynersiz (testdagi git bilan), qolgani haqiqiy.
func gitAgent(t *testing.T, root string) *Agent {
	t.Helper()
	a := New(Config{ProjectsDir: root}, slog.New(slog.DiscardHandler))
	a.gitRun = func(ctx context.Context, job gitJob) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "sh", append([]string{"-c", job.script, "git", filepath.Join(root, job.folder)}, job.args...)...)
		cmd.Stdin = strings.NewReader(job.stdin)
		cmd.Env = append(os.Environ(), job.env...)
		return cmd.Output()
	}
	return a
}

func fileByPath(files []agentapi.GitFile) map[string]agentapi.GitFile {
	m := map[string]agentapi.GitFile{}
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func TestGitView(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ruvex-shop")
	repo := filepath.Join(dir, "shop-backend")
	write(t, filepath.Join(repo, "main.go"), "a\nb\nc\n")
	write(t, filepath.Join(repo, "eski nom.txt"), strings.Repeat("bir xil qator\n", 20))
	write(t, filepath.Join(repo, "keraksiz.txt"), "x\n")
	write(t, filepath.Join(repo, "logo.png"), "\x89PNG\x00\x01")
	write(t, filepath.Join(repo, ".env"), "SIR=1\n")
	write(t, filepath.Join(repo, "secrets", "a.txt"), "SIR=1\n")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A", "-f")
	git(t, repo, "commit", "-qm", "boşlanişi")
	write(t, filepath.Join(repo, "main.go"), "a\nB\nc\nd\n")
	git(t, repo, "mv", "eski nom.txt", "yangi öğ.txt")
	_ = os.Remove(filepath.Join(repo, "keraksiz.txt"))
	write(t, filepath.Join(repo, "logo.png"), "\x89PNG\x00\x02")
	write(t, filepath.Join(repo, ".env"), "SIR=2\n")
	write(t, filepath.Join(repo, "secrets", "a.txt"), "SIR=2\n")
	write(t, filepath.Join(repo, "yangi", "x.go"), "package x\n")
	if err := os.Symlink("/etc/passwd", filepath.Join(repo, "havola")); err != nil {
		t.Fatal(err)
	}
	// Hali commit yöq repo.
	write(t, filepath.Join(dir, "shop-yangi", "a.txt"), "a\n")
	git(t, filepath.Join(dir, "shop-yangi"), "init", "-q", "-b", "main")

	a, ctx := gitAgent(t, root), context.Background()
	res, err := a.handleGitChanges(ctx, agentapi.GitChangesRequest{Folder: "ruvex-shop"})
	if err != nil || len(res.Repos) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	r := res.Repos[0]
	if r.Name != "shop-backend" || r.Branch != "main" || len(r.Head) != 40 || len(r.Commits) != 1 || r.Commits[0].Subject != "boşlanişi" {
		t.Fatalf("repo: %+v", r)
	}
	files := fileByPath(r.Files)
	for p, want := range map[string]agentapi.GitFile{
		"main.go":       {Status: "M", Add: 2, Del: 1},
		"yangi öğ.txt":  {Status: "R", OldPath: "eski nom.txt"},
		"keraksiz.txt":  {Status: "D", Del: 1},
		"logo.png":      {Status: "M", Binary: true},
		".env":          {Status: "M", Add: 1, Del: 1, Hidden: true},
		"secrets/a.txt": {Status: "M", Add: 1, Del: 1, Hidden: true},
		"yangi/x.go":    {Status: "A"},
		"havola":        {Status: "A"},
	} {
		want.Path = p
		if files[p] != want {
			t.Errorf("%s: %+v, kutilgan %+v", p, files[p], want)
		}
	}
	if len(files) != 8 {
		t.Errorf("fayllar: %+v", r.Files)
	}
	if e := res.Repos[1]; e.Error != "" || e.Head != "" || len(e.Files) != 1 || e.Files[0].Status != "A" {
		t.Errorf("böş repo: %+v", e)
	}

	get := func(commit, p, old string) (agentapi.GitFileContent, error) {
		return a.handleGitFile(ctx, agentapi.GitFileRequest{Folder: "ruvex-shop", Repo: "shop-backend", Commit: commit, Path: p, OldPath: old})
	}
	if f, err := get("", "main.go", ""); err != nil || f.Old != "a\nb\nc\n" || f.New != "a\nB\nc\nd\n" {
		t.Errorf("main.go: %+v %v", f, err)
	}
	if f, err := get("", "yangi öğ.txt", "eski nom.txt"); err != nil || f.Old == "" || f.Old != f.New {
		t.Errorf("nomi özgargan: %+v %v", f, err)
	}
	if f, err := get("", "keraksiz.txt", ""); err != nil || f.Old != "x\n" || f.New != "" {
		t.Errorf("öçirilgan: %+v %v", f, err)
	}
	if f, err := get("", "logo.png", ""); err != nil || !f.Binary || f.New != "" {
		t.Errorf("ikkilik: %+v %v", f, err)
	}
	if f, err := get("", "havola", ""); err != nil || f.New != "/etc/passwd" {
		t.Errorf("symlink matni: %+v %v", f, err)
	}
	for _, p := range []string{".env", "secrets/a.txt"} {
		if f, err := get("", p, ""); err != nil || !f.Hidden || f.Old+f.New != "" {
			t.Errorf("sir %s: %+v %v", p, f, err)
		}
	}
	if f, err := get(r.Head, "main.go", ""); err != nil || f.Status != "A" || f.New != "a\nb\nc\n" {
		t.Errorf("birinçi commit: %+v %v", f, err)
	}
	var fail *agentapi.Failure
	for _, p := range []string{"../../etc/passwd", "/etc/passwd", ".git/config", "a/../main.go", ""} {
		if _, err := get("", p, ""); !asFailure(err, &fail) || fail.Code != agentapi.CodeRejected {
			t.Errorf("%q: %v", p, err)
		}
	}
	if _, err := get("--help", "main.go", ""); !asFailure(err, &fail) || fail.Code != agentapi.CodeRejected {
		t.Errorf("commit: %v", err)
	}
	// Eski yöl boşqa faylga almaştirilmaydi (nom özgarişi sifatida sir oqilmasin).
	if _, err := get("", "main.go", "keraksiz.txt"); !asFailure(err, &fail) || fail.Code != agentapi.CodeNotFound {
		t.Errorf("begona eski yöl: %v", err)
	}
	c, err := a.handleGitCommit(ctx, agentapi.GitCommitRequest{Folder: "ruvex-shop", Repo: "shop-backend", Commit: r.Head})
	if err != nil || len(c.Files) != 6 || !fileByPath(c.Files)[".env"].Hidden {
		t.Errorf("commit: %+v %v", c, err)
	}
	if _, err := a.handleGitCommit(ctx, agentapi.GitCommitRequest{Folder: "ruvex-shop", Repo: "../ruvex-blog", Commit: r.Head}); err == nil {
		t.Error("begona repo qabul qilindi")
	}
	if _, err := a.handleGitCommit(ctx, agentapi.GitCommitRequest{Folder: "ruvex-shop", Repo: "shop-backend", Commit: strings.Repeat("a", 40)}); !asFailure(err, &fail) || fail.Code != agentapi.CodeNotFound {
		t.Errorf("yöq commit: %v", err)
	}
}

// Repo sozlamasi dastur işga tuşirmaydi; papka symlink i orqali taşqariga çiqilmaydi.
func TestGitViewHostileRepo(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "ruvex-shop", "shop-backend")
	mark := filepath.Join(root, "ishga-tushdi")
	write(t, filepath.Join(root, "ruvex-blog", "sir.txt"), "begona sir\n")
	write(t, filepath.Join(repo, "a.txt"), "a\n")
	write(t, filepath.Join(repo, "p", "sir.txt"), "ozimniki\n")
	git(t, repo, "init", "-q")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "1")
	write(t, filepath.Join(repo, "a.txt"), "b\n")
	write(t, filepath.Join(repo, ".gitattributes"), "* diff=x\n")
	for _, k := range []string{"core.fsmonitor", "diff.external", "diff.x.textconv", "diff.x.command", "core.pager"} {
		git(t, repo, "config", k, "touch "+mark)
	}
	_ = os.RemoveAll(filepath.Join(repo, "p"))
	if err := os.Symlink(filepath.Join(root, "ruvex-blog"), filepath.Join(repo, "p")); err != nil {
		t.Fatal(err)
	}
	a, ctx := gitAgent(t, root), context.Background()
	res, err := a.handleGitChanges(ctx, agentapi.GitChangesRequest{Folder: "ruvex-shop"})
	if err != nil || len(res.Repos) != 1 || len(res.Repos[0].Files) == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	f, err := a.handleGitFile(ctx, agentapi.GitFileRequest{Folder: "ruvex-shop", Repo: "shop-backend", Path: "a.txt"})
	if err != nil || f.Old != "a\n" || f.New != "b\n" {
		t.Fatalf("a.txt: %+v %v", f, err)
	}
	f, _ = a.handleGitFile(ctx, agentapi.GitFileRequest{Folder: "ruvex-shop", Repo: "shop-backend", Path: "p/sir.txt"})
	if strings.Contains(f.New, "begona") {
		t.Fatal("symlink papka orqali boşqa proyekt öqildi")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("repo sozlamasidagi buyruq işga tuşdi")
	}
}

func TestParseGitSections(t *testing.T) {
	s, err := parseGitSections([]byte("a 0 3 0\nx\nyb 1 0 0\n"))
	if err != nil || len(s) != 2 || string(s.get("a").body) != "x\ny" || s.get("b").rc != 1 || s.get("yoq").rc == 0 {
		t.Fatalf("%+v %v", s, err)
	}
	for _, bad := range []string{"a 0 9 0\nx", "a\n", "a 0 -1 0\n"} {
		if _, err := parseGitSections([]byte(bad)); err == nil {
			t.Errorf("%q qabul qilindi", bad)
		}
	}
}
