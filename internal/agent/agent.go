// Package agent — serverga (SSH root), docker socket va proyektlar papkasiga kira oladigan yagona jarayon. Backend
// bilan faqat unix socket orqali (agentapi); tarmoq porti yöq. Har sörovni özi tekşiradi: backend buzilsa ham
// serverda ixtiyoriy buyruq bajarib, ixtiyoriy faylni öqib yoki ixtiyoriy konteyner işga tuşirib bölmaydi.
package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
)

// Config — muhit özgaruvçilaridan (cmd/lens-agent).
type Config struct {
	Socket        string
	ProjectsDir   string
	ScriptsDir    string
	StateDir      string
	StateVolume   string
	DevHostIP     string
	DevPublicHost string
	// DevDockerHost — dev konteynerlar işlaydigan docker (claude userning rootless docker i, owner qarori 2026-12-12):
	// /workspace haqiqiy papka (bindfs siz — inotify işlaydi), fayllar egasi claude. "" — agentning öz docker i.
	DevDockerHost string
	// DevProjectsDir — proyektlar papkasi dev docker körgan yöl (bind manbasi): /srv/data/claude/projects.
	DevProjectsDir string
	// DevSSHDir, DevGitConfig — claude userning ~/.ssh va ~/.gitconfig i (dev docker körgan yöl): konteynerga faqat öqiş
	// uçun ulanadi — git pull/push claude kaliti va nomi bilan. "" — ulanmaydi.
	DevSSHDir    string
	DevGitConfig string
	// FilesDir — proyekt fayllari (files servisi papkasi) agent körgan yöl, faqat öqiş: dev konteynerga ulanadimi
	// (proyekt papkasi bormi) şu yerdan tekşiriladi. DevFilesDir — öşa papkaning dev docker körgan yöli (claude öqiy
	// oladigan közgu, README). Ikkalasi bölsa proyektning öz papkasi /files ga faqat öqiş uçun ulanadi; "" — ulanmaydi.
	FilesDir      string
	DevFilesDir   string
	DevMaxRunning int
	DevIdle       time.Duration
	DevMaxUptime  time.Duration
}

// Agent — holat: tunnellar, parollar keşi, dev oplari.
type Agent struct {
	cfg     Config
	log     *slog.Logger
	tunnels tunnelPool
	creds   credCache
	dev     devs
	baseCtx context.Context
	dbSem   chan struct{}
	logSem  chan struct{}
	// askSem — bir vaqtda işlaydigan tahlilçilar (backend navbati ham 2 ta — bu ikkinçi himoya).
	askSem   chan struct{}
	askLocks askLocks
	// pySem, pyLongSem — bir vaqtda işlaydigan python_run konteynerlari (standart va uzun rejimlar alohida).
	pySem     chan struct{}
	pyLongSem chan struct{}
	pyJobs    pyJobs
	// gitSem — bir vaqtda işlaydigan git körsatkiç konteynerlari.
	gitSem chan struct{}
	// gitRun — git skriptlari (runGit; testda konteynersiz).
	gitRun func(ctx context.Context, job gitJob) ([]byte, error)
}

func New(cfg Config, log *slog.Logger) *Agent {
	a := &Agent{cfg: cfg, log: log, dbSem: make(chan struct{}, 4), logSem: make(chan struct{}, 3), askSem: make(chan struct{}, 2),
		pySem: make(chan struct{}, 2), pyLongSem: make(chan struct{}, 2), gitSem: make(chan struct{}, 3)}
	a.gitRun = a.runGit
	return a
}

// setGroup — bola jarayon öz guruhida; ctx tugasa butun guruh öldiriladi (ssh, docker build qoldiqlari qolmasin).
func setGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 5 * time.Second
}

const maxRequest = 256 << 10

// Run — socket da tinglaydi, ctx tugagunça.
func (a *Agent) Run(ctx context.Context) error {
	a.baseCtx = ctx
	a.pyRecover(ctx)
	_ = os.Remove(a.cfg.Socket)
	ln, err := net.Listen("unix", a.cfg.Socket)
	if err != nil {
		return err
	}
	// Socket volume i faqat backend va agentda; backend boşqa uid bilan (distroless nonroot) — 0666.
	if err := os.Chmod(a.cfg.Socket, 0o666); err != nil {
		return err
	}
	srv := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 10 * time.Second}
	go a.devWatch(ctx)
	go a.pyWatch(ctx)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		a.tunnels.closeAll()
	}()
	a.log.Info("agent tayyor", "socket", a.cfg.Socket, "projects", a.cfg.ProjectsDir, "scripts", a.cfg.ScriptsDir)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (a *Agent) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/folders", func(w http.ResponseWriter, r *http.Request) {
		fs, err := a.folders()
		if err != nil {
			a.fail(w, err)
			return
		}
		writeJSON(w, agentapi.FoldersResult{Folders: fs})
	})
	mux.HandleFunc("POST /v1/project/info", handle(a, func(ctx context.Context, req agentapi.InfoRequest) (any, error) {
		p, err := a.loadProject(ctx, req.Folder)
		if err != nil {
			return nil, err
		}
		return p.info, nil
	}))
	mux.HandleFunc("POST /v1/db", handle(a, func(ctx context.Context, req agentapi.DBRequest) (any, error) {
		select {
		case a.dbSem <- struct{}{}:
			defer func() { <-a.dbSem }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return a.handleDB(ctx, req)
	}))
	mux.HandleFunc("POST /v1/db/apply", handle(a, func(ctx context.Context, req agentapi.ApplyRequest) (any, error) {
		return a.handleApply(ctx, req)
	}))
	mux.HandleFunc("POST /v1/logs", handle(a, func(ctx context.Context, req agentapi.LogsRequest) (any, error) {
		select {
		case a.logSem <- struct{}{}:
			defer func() { <-a.logSem }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return a.handleLogs(ctx, req)
	}))
	mux.HandleFunc("POST /v1/dev/status", handle(a, func(ctx context.Context, req agentapi.DevRequest) (any, error) {
		if err := a.devCheck(req); err != nil {
			return nil, err
		}
		return a.devStatus(ctx, req), nil
	}))
	mux.HandleFunc("POST /v1/dev/start", handle(a, func(ctx context.Context, req agentapi.DevRequest) (any, error) {
		if err := a.devCheck(req); err != nil {
			return nil, err
		}
		return a.devStart(ctx, req)
	}))
	mux.HandleFunc("POST /v1/dev/stop", handle(a, func(ctx context.Context, req agentapi.DevRequest) (any, error) {
		if err := a.devCheck(req); err != nil {
			return nil, err
		}
		return a.devStop(ctx, req)
	}))
	mux.HandleFunc("POST /v1/dev/reset", handle(a, func(ctx context.Context, req agentapi.DevRequest) (any, error) {
		if err := a.devCheck(req); err != nil {
			return nil, err
		}
		return a.devReset(ctx, req)
	}))
	mux.HandleFunc("POST /v1/server/scan", handle(a, func(ctx context.Context, req agentapi.ScanRequest) (any, error) {
		return a.handleScan(ctx, req)
	}))
	mux.HandleFunc("POST /v1/server/check", handle(a, func(ctx context.Context, req agentapi.ServerRequest) (any, error) {
		return a.handleCheck(ctx, req)
	}))
	mux.HandleFunc("POST /v1/ask", handle(a, func(ctx context.Context, req agentapi.AskRequest) (any, error) {
		return a.handleAsk(ctx, req)
	}))
	mux.HandleFunc("POST /v1/python/start", handle(a, func(ctx context.Context, req agentapi.PythonRequest) (any, error) {
		return a.pyStart(ctx, req)
	}))
	mux.HandleFunc("POST /v1/python/status", handle(a, func(ctx context.Context, req agentapi.PythonStatusRequest) (any, error) {
		return a.pyStatus(req.IDs)
	}))
	mux.HandleFunc("POST /v1/python/log", handle(a, func(ctx context.Context, req agentapi.PythonLogRequest) (any, error) {
		return a.pyLog(req)
	}))
	mux.HandleFunc("POST /v1/python/kill", handle(a, func(ctx context.Context, req agentapi.PythonJobRequest) (any, error) {
		return struct{}{}, a.pyKill(req)
	}))
	mux.HandleFunc("POST /v1/ask/files", handle(a, func(ctx context.Context, req agentapi.AskFilesRequest) (any, error) {
		return a.handleAskFiles(ctx, req)
	}))
	mux.HandleFunc("POST /v1/git/changes", handle(a, func(ctx context.Context, req agentapi.GitChangesRequest) (any, error) {
		return a.handleGitChanges(ctx, req)
	}))
	mux.HandleFunc("POST /v1/git/commit", handle(a, func(ctx context.Context, req agentapi.GitCommitRequest) (any, error) {
		return a.handleGitCommit(ctx, req)
	}))
	mux.HandleFunc("POST /v1/git/file", handle(a, func(ctx context.Context, req agentapi.GitFileRequest) (any, error) {
		return a.handleGitFile(ctx, req)
	}))
	mux.HandleFunc("POST /v1/git/save", handle(a, func(ctx context.Context, req agentapi.GitSaveRequest) (any, error) {
		return a.handleGitSave(ctx, req)
	}))
	mux.HandleFunc("POST /v1/git/push", handle(a, func(ctx context.Context, req agentapi.GitPushRequest) (any, error) {
		return a.handleGitPush(ctx, req)
	}))
	mux.HandleFunc("GET /v1/scripts", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.scripts(r.Context()))
	})
	mux.HandleFunc("GET /v1/scripts/{name}", func(w http.ResponseWriter, r *http.Request) {
		d, err := a.script(r.Context(), r.PathValue("name"))
		if err != nil {
			a.fail(w, err)
			return
		}
		writeJSON(w, d)
	})
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.health(r.Context()))
	})
	mux.HandleFunc("GET /v1/dev/list", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.devList(r.Context()))
	})
	return mux
}

// handle — JSON sörovni öqiydi (nomaʼlum maydon — xato), fn natijasini yozadi.
func handle[T any](a *Agent, fn func(ctx context.Context, req T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req T
		dec := json.NewDecoder(io.LimitReader(r.Body, maxRequest))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			a.fail(w, failure(agentapi.CodeRejected, "sörov yaroqsiz"))
			return
		}
		res, err := fn(r.Context(), req)
		if err != nil {
			a.fail(w, err)
			return
		}
		writeJSON(w, res)
	}
}

func (a *Agent) fail(w http.ResponseWriter, err error) {
	var f *agentapi.Failure
	var pg *pgFailure
	switch {
	case errors.As(err, &f):
	case errors.As(err, &pg):
		f = failure("pg_error", pg.Error())
	default:
		f = a.internal("agent", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(f)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

var ipv4RE = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)

// internal — kutilmagan xato: logga töliq (id bilan), javobga qisqa sabab (IP lar yaşirilgan, 200 belgi) va öşa id.
// Owner panelda körgan id bilan `docker compose logs agent | grep <id>` qila oladi.
func (a *Agent) internal(op string, err error) *agentapi.Failure {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	a.log.Error(op, "id", id, "err", err)
	return failure(agentapi.CodeInternal, fmt.Sprintf("%s: %s (xato %s, batafsil agent logida)", op, short(err.Error()), id))
}

// short — bitta qator, IP siz, 200 belgigaça.
func short(s string) string {
	s = ipv4RE.ReplaceAllString(strings.TrimSpace(s), "x.x.x.x")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	if s == "" {
		s = "sabab nomaʼlum"
	}
	return s
}
