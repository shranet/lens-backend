package agent

// Git özgarişlarini köriş (panel «Diff»): dev konteyner va IDE siz. git agent içida işlamaydi — repolar AI niki,
// ularning sozlamasi dastur işga tuşirişi (filtr, textconv) yoki boşqa proyekt papkasini körsatişi (gitdir, alternates,
// symlink) mumkin. Şuning uçun har sörov — bir martalik konteyner: tarmoqsiz, imtiyozsiz, faqat şu proyekt papkasi
// (öqiş uçun). Sirlar (analyst qoidalari va .slensignore) röyxatda körinadi, mazmuni berilmaydi.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/analyst"
)

const (
	gitLabel     = "uz.shranet.slens.git"
	gitImageRepo = "slens/git"
	gitViewWait  = 60 * time.Second
	gitMemory    = "512m"
	gitCPUs      = "2"
	gitPids      = "64"
	// gitMaxOutput — skriptning hamma bölimlari (har bölimning öz çegarasi skriptda).
	gitMaxOutput = 32 << 20
	// gitMaxFiles — bitta repo yoki commitda körsatiladigan fayllar.
	gitMaxFiles = 2000
	gitMaxPath  = 4096
	// gitBinaryProbe — git kabi: boşidagi NUL — ikkilik fayl.
	gitBinaryProbe = 8000

	gitDockerfile = `FROM alpine:3.24.4
RUN --mount=type=cache,id=apk-cache,target=/var/cache/apk,sharing=locked apk add git openssh-client-default
`
)

//go:embed gitview.sh
var gitViewScript string

var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func gitImage() string {
	h := sha256.Sum256([]byte(gitDockerfile))
	return gitImageRepo + ":" + hex.EncodeToString(h[:])[:12]
}

func (a *Agent) handleGitChanges(ctx context.Context, req agentapi.GitChangesRequest) (agentapi.GitChanges, error) {
	p, m, err := a.gitProject(ctx, req.Folder)
	if err != nil {
		return agentapi.GitChanges{}, err
	}
	res := agentapi.GitChanges{Repos: []agentapi.GitRepo{}}
	if len(p.info.Repos) == 0 {
		return res, nil
	}
	secs, err := a.gitView(ctx, req.Folder, append([]string{"changes"}, p.info.Repos...)...)
	if err != nil {
		return res, err
	}
	for _, group := range splitRepos(secs) {
		r, err := parseRepo(group, m)
		if err != nil {
			return res, a.internal("git çiqişi", err)
		}
		res.Repos = append(res.Repos, r)
	}
	return res, nil
}

func (a *Agent) handleGitCommit(ctx context.Context, req agentapi.GitCommitRequest) (agentapi.GitCommitFiles, error) {
	p, m, err := a.gitProject(ctx, req.Folder)
	if err != nil {
		return agentapi.GitCommitFiles{}, err
	}
	if !slices.Contains(p.info.Repos, req.Repo) || !commitPattern.MatchString(req.Commit) {
		return agentapi.GitCommitFiles{}, failure(agentapi.CodeRejected, "repo yoki commit yaroqsiz")
	}
	secs, err := a.gitView(ctx, req.Folder, "commit", req.Repo, req.Commit)
	if err != nil {
		return agentapi.GitCommitFiles{}, err
	}
	if secs.get("check").rc != 0 {
		return agentapi.GitCommitFiles{}, failure(agentapi.CodeNotFound, "Commit topilmadi.")
	}
	files, cut, err := parseFiles(secs, req.Repo, m)
	if err != nil {
		return agentapi.GitCommitFiles{}, a.internal("git çiqişi", err)
	}
	return agentapi.GitCommitFiles{Files: files, Truncated: cut}, nil
}

// handleGitFile — faqat özgarganlar röyxatida bor fayl (yöl va eski yöl juftligi git natijasidan tekşiriladi).
func (a *Agent) handleGitFile(ctx context.Context, req agentapi.GitFileRequest) (agentapi.GitFileContent, error) {
	p, m, err := a.gitProject(ctx, req.Folder)
	if err != nil {
		return agentapi.GitFileContent{}, err
	}
	old := req.OldPath
	if old == "" {
		old = req.Path
	}
	if !slices.Contains(p.info.Repos, req.Repo) || req.Commit != "" && !commitPattern.MatchString(req.Commit) ||
		!validGitPath(req.Path) || !validGitPath(old) {
		return agentapi.GitFileContent{}, failure(agentapi.CodeRejected, "repo, commit yoki fayl yöli yaroqsiz")
	}
	if gitHidden(m, req.Repo, req.Path) || gitHidden(m, req.Repo, old) {
		return agentapi.GitFileContent{GitFile: agentapi.GitFile{Path: req.Path, OldPath: req.OldPath, Hidden: true}}, nil
	}
	secs, err := a.gitView(ctx, req.Folder, "file", req.Repo, req.Commit, req.Path, old)
	if err != nil {
		return agentapi.GitFileContent{}, err
	}
	files, _, err := parseFiles(secs, req.Repo, m)
	if err != nil {
		return agentapi.GitFileContent{}, a.internal("git çiqişi", err)
	}
	i := slices.IndexFunc(files, func(f agentapi.GitFile) bool { return f.Path == req.Path && f.OldPath == req.OldPath })
	if i < 0 {
		return agentapi.GitFileContent{}, failure(agentapi.CodeNotFound, "Fayl özgarganlar orasida yöq — röyxatni yangilang.")
	}
	res := agentapi.GitFileContent{GitFile: files[i]}
	left, right := secs.get("old"), secs.get("new")
	needOld, needNew := res.Status != agentapi.GitAdded, res.Status != agentapi.GitDeleted
	if needOld && left.rc != 0 || needNew && right.rc != 0 {
		return agentapi.GitFileContent{}, failure(agentapi.CodeNotFound, "Fayl öqilmadi — röyxatni yangilang.")
	}
	res.TooLarge = needOld && left.cut || needNew && right.cut
	res.Binary = res.Binary || needOld && isBinary(left.body) || needNew && isBinary(right.body)
	if res.TooLarge || res.Binary {
		return res, nil
	}
	if needOld {
		res.Old = strings.ToValidUTF8(string(left.body), "�")
	}
	if needNew {
		res.New = strings.ToValidUTF8(string(right.body), "�")
	}
	return res, nil
}

// gitProject — proyekt va sirlar qoidalari (.slensignore yaroqsiz — körsatilmaydi).
func (a *Agent) gitProject(ctx context.Context, folder string) (*project, *analyst.Matcher, error) {
	p, err := a.loadProject(ctx, folder)
	if err != nil {
		return nil, nil, err
	}
	m, _, err := askMatcher(p, nil)
	if err != nil {
		return nil, nil, failure(agentapi.CodeConfigInvalid, analyst.IgnoreFile+" xato: "+err.Error())
	}
	return p, m, nil
}

func (a *Agent) gitView(ctx context.Context, folder string, args ...string) (gitSections, error) {
	select {
	case a.gitSem <- struct{}{}:
		defer func() { <-a.gitSem }()
	case <-ctx.Done():
		return nil, failure(agentapi.CodeBusy, "git band — keyinroq")
	}
	out, err := a.gitRun(ctx, gitJob{folder: folder, script: gitViewScript, wait: gitViewWait, args: args})
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, failure(agentapi.CodeInternal, "git bir daqiqada ulgurmadi")
	}
	if err != nil {
		return nil, a.internal("git", err)
	}
	secs, err := parseGitSections(out)
	if err != nil {
		return nil, a.internal("git çiqişi", err)
	}
	return secs, nil
}

// gitJob — bitta sandbox işi. host — docker ("" — agentniki); write, network va mounts — faqat commit/push da.
type gitJob struct {
	host    string
	folder  string
	script  string
	args    []string
	stdin   string
	env     []string
	mounts  []string
	write   bool
	network bool
	wait    time.Duration
}

// runGit — sandbox. Papka dev docker dagi haqiqiy yöl bilan ulanadi (git worktree lar töliq yöl yozadi). Xatoda ham
// stdout qaytadi.
func (a *Agent) runGit(ctx context.Context, job gitJob) ([]byte, error) {
	if err := a.ensureToolImage(ctx, job.host, gitImage(), "git-", gitLabel, map[string]string{"Dockerfile": gitDockerfile}); err != nil {
		return nil, fmt.Errorf("image: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, job.wait)
	defer cancel()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "slens-git-" + hex.EncodeToString(b)
	dst := filepath.Join(a.cfg.DevProjectsDir, job.folder)
	args := []string{"run", "--rm", "-i", "--name", name, "--label", gitLabel + "=" + job.folder,
		"--read-only", "--tmpfs", "/tmp:rw,size=64m", "-e", "HOME=/tmp",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--log-driver", "none",
		"--memory", gitMemory, "--memory-swap", gitMemory, "--cpus", gitCPUs, "--pids-limit", gitPids,
		"--mount", a.gitMount(job, dst)}
	if !job.network {
		args = append(args, "--network", "none")
	}
	for _, m := range job.mounts {
		args = append(args, "--mount", m)
	}
	for _, e := range job.env {
		args = append(args, "-e", e)
	}
	args = append(args, gitImage(), "sh", "-c", job.script, "git", dst)
	cmd := dockerCmd(ctx, job.host, append(args, job.args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin = strings.NewReader(job.stdin)
	cmd.Stdout = &limitWriter{buf: &stdout, left: gitMaxOutput}
	cmd.Stderr = &limitWriter{buf: &stderr, left: 16 << 10}
	err := cmd.Run()
	if ctx.Err() != nil {
		rctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = dockerCmd(rctx, job.host, "rm", "-f", name).Run()
		return nil, ctx.Err()
	}
	if err != nil {
		return stdout.Bytes(), fmt.Errorf("%w: %s", err, tail(stderr.String(), 500))
	}
	return stdout.Bytes(), nil
}

// gitSection — skript çiqişining bir bölimi; cut — çegaradan oşgani tashlangan.
type gitSection struct {
	name string
	rc   int
	cut  bool
	body []byte
}

type gitSections []gitSection

func (s gitSections) get(name string) gitSection {
	for _, x := range s {
		if x.name == name {
			return x
		}
	}
	return gitSection{name: name, rc: 1}
}

func (s gitSections) text(name string) string { return strings.TrimSpace(string(s.get(name).body)) }

func parseGitSections(out []byte) (gitSections, error) {
	r := bufio.NewReader(bytes.NewReader(out))
	var secs gitSections
	for {
		line, err := r.ReadString('\n')
		if errors.Is(err, io.EOF) && line == "" {
			return secs, nil
		}
		if err != nil {
			return nil, err
		}
		var s gitSection
		var size, cut int
		if _, err := fmt.Sscanf(line, "%s %d %d %d", &s.name, &s.rc, &size, &cut); err != nil || size < 0 || size > len(out) {
			return nil, fmt.Errorf("bölim sarlavhasi yaroqsiz: %q", tail(line, 100))
		}
		s.cut = cut == 1
		s.body = make([]byte, size)
		if _, err := io.ReadFull(r, s.body); err != nil {
			return nil, fmt.Errorf("%s bölimi töliq emas: %w", s.name, err)
		}
		secs = append(secs, s)
	}
}

// splitRepos — "repo" bölimi yangi repo boşlaydi.
func splitRepos(secs gitSections) []gitSections {
	var out []gitSections
	for _, s := range secs {
		if s.name == "repo" {
			out = append(out, nil)
		}
		if len(out) > 0 {
			out[len(out)-1] = append(out[len(out)-1], s)
		}
	}
	return out
}

func parseRepo(secs gitSections, m *analyst.Matcher) (agentapi.GitRepo, error) {
	r := agentapi.GitRepo{Name: string(secs.get("repo").body), Files: []agentapi.GitFile{}, Commits: []agentapi.GitCommit{}}
	if secs.get("check").rc != 0 || secs.get("diff").rc != 0 {
		r.Error = "git repo öqilmadi"
		return r, nil
	}
	r.Head, r.Branch = secs.text("head"), secs.text("branch")
	r.Unpushed, _ = strconv.Atoi(secs.text("unpushed"))
	r.CanPush = r.Branch != "" && gitRemote.MatchString(secs.text("remote"))
	var err error
	if r.Files, r.Truncated, err = parseFiles(secs, r.Name, m); err != nil {
		return r, err
	}
	for _, rec := range records(secs.get("log")) {
		f := strings.SplitN(rec, "\x1f", 4)
		if len(f) != 4 {
			continue
		}
		at, _ := strconv.ParseInt(f[2], 10, 64)
		r.Commits = append(r.Commits, agentapi.GitCommit{SHA: f[0], Author: strings.ToValidUTF8(f[1], "�"), Time: at,
			Subject: strings.ToValidUTF8(f[3], "�")})
	}
	return r, nil
}

// records — NUL bilan ajratilgan yozuvlar (qirqilgan bölimning oxirgi, çala yozuvi tashlanadi).
func records(s gitSection) []string {
	body := string(s.body)
	if s.cut {
		body = body[:strings.LastIndexByte(body, 0)+1]
	}
	body = strings.TrimSuffix(body, "\x00")
	if body == "" {
		return nil
	}
	return strings.Split(body, "\x00")
}

// parseFiles — "diff" (--raw --numstat -z) va "untracked" bölimlari: yöl böyiça tartiblangan röyxat.
func parseFiles(secs gitSections, repo string, m *analyst.Matcher) ([]agentapi.GitFile, bool, error) {
	diff, untracked := secs.get("diff"), secs.get("untracked")
	if diff.rc != 0 {
		return nil, false, errors.New("git diff bajarilmadi")
	}
	files := map[string]*agentapi.GitFile{}
	recs := records(diff)
	for i := 0; i < len(recs); {
		size := 0
		if strings.HasPrefix(recs[i], ":") {
			size = addRaw(files, recs[i:])
		} else {
			size = addNumstat(files, recs[i:])
		}
		if size == 0 {
			if diff.cut {
				break
			}
			return nil, false, fmt.Errorf("git diff yozuvi yaroqsiz: %q", tail(recs[i], 100))
		}
		i += size
	}
	for _, p := range records(untracked) {
		if strings.HasSuffix(p, "/") {
			continue // içidagi alohida repo
		}
		if f := files[p]; f != nil {
			// indeksdan olingan, lekin papkada qolgan fayl.
			f.Status = agentapi.GitModified
			continue
		}
		files[p] = &agentapi.GitFile{Path: p, Status: agentapi.GitAdded}
	}
	out := make([]agentapi.GitFile, 0, len(files))
	for _, f := range files {
		f.Hidden = gitHidden(m, repo, f.Path) || f.OldPath != "" && gitHidden(m, repo, f.OldPath)
		out = append(out, *f)
	}
	slices.SortFunc(out, func(a, b agentapi.GitFile) int { return strings.Compare(a.Path, b.Path) })
	cut := diff.cut || untracked.cut
	if len(out) > gitMaxFiles {
		out, cut = out[:gitMaxFiles], true
	}
	return out, cut, nil
}

// addRaw — ":<rejim> <rejim> <sha> <sha> <holat>" va 1–2 yöl; oqilgan yozuvlar soni (0 — yaroqsiz).
func addRaw(files map[string]*agentapi.GitFile, recs []string) int {
	head := strings.Fields(recs[0])
	if len(head) != 5 || len(recs) < 2 {
		return 0
	}
	f := &agentapi.GitFile{Path: recs[1]}
	switch head[4][0] {
	case 'R', 'C':
		if len(recs) < 3 {
			return 0
		}
		f.OldPath, f.Path, f.Status = recs[1], recs[2], agentapi.GitRenamed
		files[f.Path] = f
		return 3
	case 'A':
		f.Status = agentapi.GitAdded
	case 'D':
		f.Status = agentapi.GitDeleted
	default: // M, T, U (konflikt)
		f.Status = agentapi.GitModified
	}
	files[f.Path] = f
	return 2
}

// addNumstat — "<qöşilgan>\t<öçirilgan>\t<yöl>" yoki nom özgargan bölsa yöl böş va keyingi ikki yozuv — eski, yangi.
func addNumstat(files map[string]*agentapi.GitFile, recs []string) int {
	parts := strings.SplitN(recs[0], "\t", 3)
	if len(parts) != 3 {
		return 0
	}
	p, size := parts[2], 1
	if p == "" {
		if len(recs) < 3 {
			return 0
		}
		p, size = recs[2], 3
	}
	if f := files[p]; f != nil {
		f.Binary = parts[0] == "-"
		f.Add, _ = strconv.Atoi(parts[0])
		f.Del, _ = strconv.Atoi(parts[1])
	}
	return size
}

// gitHidden — fayl yoki uning istalgan papkasi sirlar röyxatidami (yöl proyekt papkasiga nisbatan).
func gitHidden(m *analyst.Matcher, repo, file string) bool {
	rel := path.Join(repo, file)
	for i, c := range rel {
		if c == '/' && m.Ignored(rel[:i], true) {
			return true
		}
	}
	return m.Ignored(rel, false)
}

func validGitPath(p string) bool {
	if p == "" || len(p) > gitMaxPath || strings.ContainsRune(p, 0) {
		return false
	}
	for s := range strings.SplitSeq(p, "/") {
		if s == "" || s == "." || s == ".." || strings.EqualFold(s, ".git") {
			return false
		}
	}
	return true
}

func isBinary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), gitBinaryProbe)], 0) >= 0 }
