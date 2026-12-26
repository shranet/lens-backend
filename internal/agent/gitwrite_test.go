package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/agentapi"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "core.quotePath=false"}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestGitSaveAndPush(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = shranet\n\temail = s@example.uz\n")
	repo, bare := filepath.Join(root, "ruvex-shop", "shop-backend"), filepath.Join(root, "github.git")
	mark := filepath.Join(root, "ishga-tushdi")
	for _, f := range []string{"main.go", "qoladi.go", "keraksiz.txt", "eski nom.txt", "sahnada.txt", ".env"} {
		write(t, filepath.Join(repo, f), strings.Repeat(f+"\n", 10))
	}
	git(t, root, "init", "-q", "--bare", bare)
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A", "-f")
	git(t, repo, "commit", "-qm", "boş")
	git(t, repo, "remote", "add", "origin", "git@github.com:shranet/shop.git")
	// Repodagi hook va sozlamalar işga tuşmasligi kerak.
	for _, h := range []string{"pre-commit", "commit-msg", "post-commit", "pre-push", "reference-transaction"} {
		p := filepath.Join(repo, ".git", "hooks", h)
		write(t, p, "#!/bin/sh\ntouch "+mark+"\n")
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git(t, repo, "config", "core.sshCommand", "touch "+mark)
	git(t, repo, "config", "commit.gpgSign", "true")
	git(t, repo, "config", "gpg.program", "touch "+mark)

	write(t, filepath.Join(repo, "main.go"), "yangi\n")
	write(t, filepath.Join(repo, "qoladi.go"), "yangi\n")
	write(t, filepath.Join(repo, "sahnada.txt"), "yangi\n")
	write(t, filepath.Join(repo, ".env"), "SIR=2\n")
	write(t, filepath.Join(repo, "yangi papka", "*.go"), "package x\n")
	_ = os.Remove(filepath.Join(repo, "keraksiz.txt"))
	exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "add", "sahnada.txt").Run()
	exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "mv", "eski nom.txt", "yangi öğ.txt").Run()

	a, ctx := gitAgent(t, root), context.Background()
	a.cfg.DevSSHDir = "/ssh"
	run := a.gitRun
	a.gitRun = func(ctx context.Context, job gitJob) ([]byte, error) {
		if job.args[0] == "push" {
			if job.write || !job.network || job.args[2] != "git@github.com:shranet/shop.git" {
				t.Errorf("push işi: %+v", job)
			}
			job.args[2] = bare
			job.env = append(job.env, "GIT_ALLOW_PROTOCOL=file")
		} else if job.network || len(job.mounts) > 0 {
			t.Errorf("tarmoq yoki kalit: %+v", job)
		}
		return run(ctx, job)
	}
	state := func() agentapi.GitRepo {
		t.Helper()
		res, err := a.handleGitChanges(ctx, agentapi.GitChangesRequest{Folder: "ruvex-shop"})
		if err != nil || len(res.Repos) != 1 {
			t.Fatalf("%+v %v", res, err)
		}
		return res.Repos[0]
	}
	save := func(head, msg string, paths ...string) (agentapi.GitSaved, error) {
		return a.handleGitSave(ctx, agentapi.GitSaveRequest{Folder: "ruvex-shop", Repo: "shop-backend", Head: head, Message: msg, Paths: paths})
	}
	before := state()
	if before.Unpushed != 1 || !before.CanPush {
		t.Fatalf("boşida: %+v", before)
	}
	var fail *agentapi.Failure
	for name, c := range map[string]struct {
		head, msg, path, code string
	}{
		"sir":        {before.Head, "m", ".env", agentapi.CodeRejected},
		"yöq fayl":   {before.Head, "m", "../ruvex-blog/a", agentapi.CodeChanged},
		"eski head":  {strings.Repeat("a", 40), "m", "main.go", agentapi.CodeChanged},
		"böş xabar":  {before.Head, " \n", "main.go", agentapi.CodeRejected},
		"head böş":   {"", "m", "main.go", agentapi.CodeChanged},
		"--amend yö": {before.Head, "m", "--amend", agentapi.CodeChanged},
	} {
		if _, err := save(c.head, c.msg, c.path); !asFailure(err, &fail) || fail.Code != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}

	saved, err := save(before.Head, "--amend emas\n\n# izoh ham qoladi", "main.go", "keraksiz.txt", "yangi öğ.txt", "yangi papka/*.go")
	if err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, repo, "log", "-1", "--format=%H|%an|%B"); got != saved.Head+"|shranet|--amend emas\n\n# izoh ham qoladi" {
		t.Errorf("commit: %q", got)
	}
	if got := gitOut(t, repo, "show", "--name-status", "--format=", "--no-renames", "HEAD"); got !=
		"D\teski nom.txt\nD\tkeraksiz.txt\nM\tmain.go\nA\tyangi papka/*.go\nA\tyangi öğ.txt" {
		t.Errorf("commit fayllari:\n%s", got)
	}
	after := state()
	left := fileByPath(after.Files)
	if len(left) != 3 || left["qoladi.go"].Status != "M" || left["sahnada.txt"].Status != "M" || left[".env"].Status != "M" || after.Unpushed != 2 {
		t.Errorf("qolgani: %+v", after)
	}

	push := func(head string) error {
		_, err := a.handleGitPush(ctx, agentapi.GitPushRequest{Folder: "ruvex-shop", Repo: "shop-backend", Head: head})
		return err
	}
	if err := push(before.Head); !asFailure(err, &fail) || fail.Code != agentapi.CodeChanged {
		t.Errorf("eski head push: %v", err)
	}
	if err := push(saved.Head); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, bare, "rev-parse", "main"); got != saved.Head {
		t.Errorf("remote: %s", got)
	}
	if r := state(); r.Unpushed != 0 {
		t.Errorf("push dan keyin: %d", r.Unpushed)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("repodagi hook yoki sozlama işga tuşdi")
	}

	// Remote da begona commit — rad etiladi, ustidan yozilmaydi.
	other := filepath.Join(root, "boshqa")
	git(t, root, "clone", "-q", "-b", "main", bare, other)
	git(t, other, "commit", "-q", "--allow-empty", "-m", "begona")
	git(t, other, "push", "-q", "origin", "main")
	saved, err = save(saved.Head, "yana", "qoladi.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := push(saved.Head); !asFailure(err, &fail) || fail.Code != agentapi.CodeRejected || !strings.Contains(fail.Message, "pull") {
		t.Errorf("begona commit ustidan push: %v", err)
	}
	// Tugallanmagan merge.
	write(t, filepath.Join(repo, ".git", "MERGE_HEAD"), saved.Head+"\n")
	if _, err := save(saved.Head, "m", "sahnada.txt"); !asFailure(err, &fail) || !strings.Contains(fail.Message, "merge") {
		t.Errorf("merge: %v", err)
	}
}

func TestGitRemote(t *testing.T) {
	for url, want := range map[string]bool{
		"git@github.com:shranet/lens-web.git":       true,
		"ssh://git@github.com/shranet/lens-web.git": true,
		"https://github.com/shranet/lens-web.git":   false,
		"git@evil.uz:shranet/lens-web.git":          false,
		"ext::sh -c id":                             false,
		"-oProxyCommand=id":                         false,
		"git@github.com:a/b\nx":                     false,
	} {
		if gitRemote.MatchString(url) != want {
			t.Errorf("%q", url)
		}
	}
}
