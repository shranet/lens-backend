package agent

// Tahlilçi (project_ask): proyekt papkasining filtrlangan nusxasi (/state/ask/<papka>, sirlar va .slensignore siz)
// bir martalik konteynerga faqat öqiş uçun ulanadi, claude -p (--restricted: Read, Grep, Glob) savolga javob beradi.
// Konteynerda SSH kaliti, docker socket va proyekt papkasining özi yöq; javobdan kod va token olib taşlanadi.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/analyst"
)

const (
	askTimeout = 6 * time.Minute
	askLabel   = "uz.shranet.slens.ask"
	// askMaxOutput — claude JSON chiqişi çegarasi.
	askMaxOutput = 4 << 20
	// Konteyner resurslari.
	askMemory = "2g"
	askCPUs   = "2"
	askPids   = "256"
)

// askLocks — papka başiga: nusxa yangilanayotganda (Lock) uni öqiyotgan tahlilçi (RLock) yöq.
type askLocks struct {
	mu sync.Mutex
	m  map[string]*sync.RWMutex
}

func (l *askLocks) get(folder string) *sync.RWMutex {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*sync.RWMutex{}
	}
	if l.m[folder] == nil {
		l.m[folder] = &sync.RWMutex{}
	}
	return l.m[folder]
}

// askMatcher — proyektning .slensignore (git HEAD) bilan qoidalar; ignore berilsa — öşa matn (tekşiruv uçun).
func askMatcher(p *project, ignore *string) (*analyst.Matcher, string, error) {
	switch {
	case ignore != nil:
		m, err := analyst.ParseIgnore(*ignore)
		return m, "text", err
	case p.info.AskIgnore.Error != "":
		return nil, "git", errors.New(p.info.AskIgnore.Error)
	case p.info.AskIgnore.Present:
		m, err := analyst.ParseIgnore(p.info.AskIgnore.Text)
		return m, "git", err
	default:
		return analyst.Default(), "none", nil
	}
}

func (a *Agent) handleAskFiles(ctx context.Context, req agentapi.AskFilesRequest) (agentapi.AskFilesResult, error) {
	p, err := a.loadProject(ctx, req.Folder)
	if err != nil {
		return agentapi.AskFilesResult{}, err
	}
	res := agentapi.AskFilesResult{Path: p.info.AskIgnore.Path, Suspicious: []string{}, TooBig: []string{}}
	if res.Path == "" && p.info.DocsRepo != "" {
		res.Path = filepath.ToSlash(filepath.Join(p.info.DocsRepo, analyst.IgnoreFile))
	}
	m, source, err := askMatcher(p, req.Ignore)
	res.Source = source
	if err != nil {
		res.Error = err.Error()
		return res, nil
	}
	st, err := analyst.Scan(p.dir, m)
	if err != nil {
		res.Error = err.Error()
	}
	res.Files, res.Bytes, res.Ignored, res.Skipped, res.Suspicious, res.TooBig = st.Files, st.Bytes, st.Ignored, st.Skipped, st.Suspicious, st.TooBig
	return res, nil
}

func (a *Agent) handleAsk(ctx context.Context, req agentapi.AskRequest) (agentapi.AskResult, error) {
	token := os.Getenv(analyst.TokenEnv)
	if token == "" {
		return agentapi.AskResult{}, failure(agentapi.CodeNotConfigured,
			"Tahlilçi sozlanmagan: owner .env ga "+analyst.TokenEnv+" (claude setup-token) yozişi kerak.")
	}
	q := strings.TrimSpace(req.Question)
	if q == "" || utf8.RuneCountInString(q) > analyst.MaxQuestion {
		return agentapi.AskResult{}, failure(agentapi.CodeRejected, "savol 1..2000 belgi")
	}
	p, err := a.loadProject(ctx, req.Folder)
	if err != nil {
		return agentapi.AskResult{}, err
	}
	m, _, err := askMatcher(p, nil)
	if err != nil {
		return agentapi.AskResult{}, failure(agentapi.CodeConfigInvalid, analyst.IgnoreFile+" xato: "+err.Error())
	}
	select {
	case a.askSem <- struct{}{}:
		defer func() { <-a.askSem }()
	case <-ctx.Done():
		return agentapi.AskResult{}, failure(agentapi.CodeBusy, "tahlilçilar band — keyinroq")
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()

	lock := a.askLocks.get(req.Folder)
	lock.Lock()
	st, err := analyst.Sync(p.dir, filepath.Join(a.cfg.StateDir, "ask", req.Folder), m)
	lock.Unlock()
	if err != nil {
		return agentapi.AskResult{}, a.internal("tahlil nusxasi", err)
	}
	if err := a.ensureToolImage(ctx, "", analyst.Image(), "analyst-", askLabel, analyst.BuildFiles()); err != nil {
		return agentapi.AskResult{}, a.internal("tahlilçi image", err)
	}
	lock.RLock()
	defer lock.RUnlock()
	out, err := a.runAnalyst(ctx, req.Folder, q)
	if ctx.Err() != nil {
		return agentapi.AskResult{}, failure(agentapi.CodeInternal, "tahlilçi 6 daqiqada ulgurmadi — savolni toraytiring")
	}
	if err != nil && len(out) == 0 {
		return agentapi.AskResult{}, a.internal("tahlilçi", err)
	}
	r, perr := analyst.Parse(out, token)
	if perr != nil {
		a.log.Warn("ask", "folder", req.Folder, "err", perr, "run_err", err)
		return agentapi.AskResult{}, failure(agentapi.CodeInternal, perr.Error())
	}
	return agentapi.AskResult{Answer: r.Answer, CostUSD: r.CostUSD, Turns: r.Turns, DurationMS: r.DurationMS, Files: st.Files}, nil
}

// runAnalyst — bir martalik konteyner: nusxa faqat öqiş, fayl tizimi faqat öqiş (HOME va /tmp — tmpfs), imtiyozsiz,
// token faqat nomi bilan (-e NAME: qiymat agent muhitidan, buyruq qatorida körinmaydi); savol stdin dan.
func (a *Agent) runAnalyst(ctx context.Context, folder, question string) ([]byte, error) {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "slens-ask-" + hex.EncodeToString(b)
	args := []string{"run", "--rm", "-i", "--name", name, "--label", askLabel + "=" + folder,
		"--read-only", "--tmpfs", "/home/node:rw,size=256m,uid=1000,gid=1000", "--tmpfs", "/tmp:rw,size=256m",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--memory", askMemory, "--memory-swap", askMemory, "--cpus", askCPUs, "--pids-limit", askPids,
		"--mount", "type=volume,src=" + a.cfg.StateVolume + ",dst=" + analyst.WorkDir + ",volume-subpath=ask/" + folder + ",readonly",
		"-e", analyst.TokenEnv, analyst.Image()}
	args = append(args, analyst.Args()...)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = strings.NewReader(question)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitWriter{buf: &stdout, left: askMaxOutput}
	cmd.Stderr = &limitWriter{buf: &stderr, left: 16 << 10}
	setGroup(cmd)
	err := cmd.Run()
	if ctx.Err() != nil {
		// docker CLI öldirilsa ham konteyner qolmasin.
		rctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = exec.CommandContext(rctx, "docker", "rm", "-f", name).Run()
	}
	if err != nil {
		a.log.Warn("analyst", "folder", folder, "err", err, "stderr", tail(stderr.String(), 500))
	}
	return stdout.Bytes(), err
}

// ensureToolImage — image yöq bölsa files dan yiğiladi (birinçi sörov biroz uzoq). host — docker ("" — agentniki).
func (a *Agent) ensureToolImage(ctx context.Context, host, image, prefix, label string, files map[string]string) error {
	if _, err := runDockerOut(ctx, host, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	a.dev.build.Lock()
	defer a.dev.build.Unlock()
	if _, err := runDockerOut(ctx, host, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	dir, err := writeContext(filepath.Join(a.cfg.StateDir, "build"), prefix, files)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	var out bytes.Buffer
	if err := runDocker(ctx, host, &limitWriter{buf: &out, left: 64 << 10}, "build", "-q", "-t", image, "--label", label+".image=1", dir); err != nil {
		return errors.New(tail(out.String(), 500))
	}
	return nil
}
