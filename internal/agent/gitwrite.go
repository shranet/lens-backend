package agent

// Panel «Git diff» dan commit va push. Dev konteyner IDE si bilan bir xil huquq (claude userning kaliti va nomi, dev
// docker), lekin repo sozlamasidagi dasturlar kalitga yetmaydi: commit — tarmoqsiz va kalitsiz konteynerda, push —
// papka faqat öqiş uçun ulangan va repo sozlamasi öqilmaydigan konteynerda (gitwrite.sh). Sirli fayllar commit
// qilinmaydi. MCP orqali berilmaydi.

import (
	"context"
	_ "embed"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/devspec"
)

const (
	// gitWriteWait — backend javob çegarasidan (WriteTimeout 120 s) qisqa.
	gitWriteWait  = 90 * time.Second
	gitMaxMessage = 5000
	// gitwrite.sh çiqiş kodlari.
	gitExitChanged = 3
	gitExitMerging = 4
)

//go:embed gitwrite.sh
var gitWriteScript string

// gitRemote — push qilinadigan manzillar: faqat GitHub, SSH (host kalitlari — devspec.GithubKnownHosts).
var gitRemote = regexp.MustCompile(`^(git@github\.com:|ssh://git@github\.com/)[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func (a *Agent) handleGitSave(ctx context.Context, req agentapi.GitSaveRequest) (agentapi.GitSaved, error) {
	msg := strings.TrimSpace(req.Message)
	if msg == "" || len(msg) > gitMaxMessage || !utf8.ValidString(msg) || strings.ContainsRune(msg, 0) {
		return agentapi.GitSaved{}, failure(agentapi.CodeRejected, "Commit xabari böş yoki juda uzun.")
	}
	if len(req.Paths) == 0 {
		return agentapi.GitSaved{}, failure(agentapi.CodeRejected, "Fayl tanlanmagan.")
	}
	r, _, err := a.gitState(ctx, req.Folder, req.Repo, req.Head)
	if err != nil {
		return agentapi.GitSaved{}, err
	}
	var present, gone strings.Builder
	for _, p := range req.Paths {
		i := slices.IndexFunc(r.Files, func(f agentapi.GitFile) bool { return f.Path == p })
		if i < 0 {
			return agentapi.GitSaved{}, errGitChanged()
		}
		f := r.Files[i]
		if f.Hidden {
			return agentapi.GitSaved{}, failure(agentapi.CodeRejected, "Sirli fayl paneldan commit qilinmaydi: "+f.Path)
		}
		if f.Status == agentapi.GitDeleted {
			gone.WriteString(f.Path + "\x00")
			continue
		}
		present.WriteString(f.Path + "\x00")
		// Nusxa (C) da eski fayl joyida qoladi — uning yöli boşqa yozuv bölsa, öşa yozuv hal qiladi.
		if f.OldPath != "" {
			gone.WriteString(f.OldPath + "\x00")
		}
	}
	job := gitJob{host: a.cfg.DevDockerHost, folder: req.Folder, script: gitWriteScript, wait: gitWriteWait, write: true,
		stdin: present.String() + gone.String(),
		args:  []string{"commit", req.Repo, req.Head, msg, strconv.Itoa(present.Len())}}
	if a.cfg.DevGitConfig != "" {
		job.mounts = []string{"type=bind,src=" + a.cfg.DevGitConfig + ",dst=/tmp/.gitconfig,readonly"}
	}
	// Panel sahifasi yopilsa ham yarmida uzilmasin (index.lock qolib ketmasin).
	out, err := a.gitRun(context.WithoutCancel(ctx), job)
	switch gitExit(err) {
	case gitExitChanged:
		return agentapi.GitSaved{}, errGitChanged()
	case gitExitMerging:
		return agentapi.GitSaved{}, failure(agentapi.CodeRejected, "Tugallanmagan merge yoki rebase bor — uni VS Code da yakunlang.")
	}
	if err != nil {
		return agentapi.GitSaved{}, a.internal("git commit", err)
	}
	sha := strings.TrimSpace(string(out))
	if !commitPattern.MatchString(sha) {
		return agentapi.GitSaved{}, a.internal("git commit", errors.New("commit sha qaytmadi"))
	}
	return agentapi.GitSaved{Head: sha}, nil
}

func (a *Agent) handleGitPush(ctx context.Context, req agentapi.GitPushRequest) (struct{}, error) {
	var none struct{}
	if req.Head == "" {
		return none, failure(agentapi.CodeRejected, "Push qilinadigan commit yöq.")
	}
	r, secs, err := a.gitState(ctx, req.Folder, req.Repo, req.Head)
	if err != nil {
		return none, err
	}
	if r.Branch == "" || !r.CanPush || a.cfg.DevSSHDir == "" {
		return none, failure(agentapi.CodeRejected, "Paneldan push faqat branch da va GitHub (SSH) origin ga işlaydi.")
	}
	out, err := a.gitRun(context.WithoutCancel(ctx), gitJob{host: a.cfg.DevDockerHost, folder: req.Folder, script: gitWriteScript, wait: gitWriteWait,
		network: true,
		env:     []string{"GIT_ALLOW_PROTOCOL=ssh", "KNOWN_HOSTS=" + devspec.GithubKnownHosts},
		mounts:  []string{"type=bind,src=" + a.cfg.DevSSHDir + ",dst=/root/.ssh,readonly"},
		args:    []string{"push", secs.text("objects"), secs.text("remote"), req.Head, r.Branch}})
	if err != nil {
		if strings.Contains(string(out), "[rejected]") {
			return none, failure(agentapi.CodeRejected, "GitHub da bu yerda yöq commitlar bor — avval VS Code da pull qiling.")
		}
		return none, a.internal("git push", errors.Join(err, errors.New(tail(string(out), 500))))
	}
	// GitHub yangilandi; lokal belgi yozilmasa — faqat «push qilinmagan» soni keyingi fetch gaça eski turadi.
	if _, err := a.gitRun(context.WithoutCancel(ctx), gitJob{host: a.cfg.DevDockerHost, folder: req.Folder, script: gitWriteScript, wait: gitWriteWait,
		write: true, args: []string{"pushed", req.Repo, req.Head, r.Branch}}); err != nil {
		a.log.Warn("git push: origin belgisi", "folder", req.Folder, "repo", req.Repo, "err", err)
	}
	return none, nil
}

// gitState — reponing hozirgi holati; HEAD panel körgan head dan farq qilsa — xato.
func (a *Agent) gitState(ctx context.Context, folder, repo, head string) (agentapi.GitRepo, gitSections, error) {
	p, m, err := a.gitProject(ctx, folder)
	if err != nil {
		return agentapi.GitRepo{}, nil, err
	}
	if !slices.Contains(p.info.Repos, repo) {
		return agentapi.GitRepo{}, nil, failure(agentapi.CodeRejected, "repo yaroqsiz")
	}
	secs, err := a.gitView(ctx, folder, "changes", repo)
	if err != nil {
		return agentapi.GitRepo{}, nil, err
	}
	r, err := parseRepo(secs, m)
	if err != nil {
		return r, nil, a.internal("git çiqişi", err)
	}
	if r.Error != "" {
		return r, nil, failure(agentapi.CodeRejected, r.Error)
	}
	if r.Head != head {
		return r, nil, errGitChanged()
	}
	return r, secs, nil
}

func errGitChanged() error {
	return failure(agentapi.CodeChanged, "Repo şu orada özgardi — röyxatni yangilab, qayta köring.")
}

func gitExit(err error) int {
	var e *exec.ExitError
	if errors.As(err, &e) {
		return e.ExitCode()
	}
	return 0
}

// gitMount — proyekt papkasi: agentning öz docker i va dev docker uni har xil yöldan köradi.
func (a *Agent) gitMount(job gitJob, dst string) string {
	src := a.cfg.ProjectsDir
	if job.host != "" {
		src = a.cfg.DevProjectsDir
	}
	mount := "type=bind,src=" + filepath.Join(src, job.folder) + ",dst=" + dst
	if !job.write {
		mount += ",readonly"
	}
	return mount
}
