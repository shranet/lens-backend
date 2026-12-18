package agent

// python_run: AI kodi bir martalik konteynerda — tarmoqsiz (--network none), fayl tizimi faqat öqiş, imtiyozsiz.
// Bazaga yagona yöl — şu iş uçun oçilgan unix socket (proksi): har sörov db_query qoidalaridan ötadi (qöllangan
// db-read.conf bazalari, sqlguard, READ ONLY, statement_timeout, deploy_readonly ustun ruxsatlari). Parol, tunnel,
// SSH kalit va proyekt fayllari konteynerga berilmaydi.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/pyrun"
	"github.com/shranet/lens-backend/internal/readconf"
	"github.com/shranet/lens-backend/internal/sqlguard"
)

const (
	pyLabel = "uz.shranet.slens.python"
	// pyExitOOM — konteyner xotira çegarasida öldirildi (SIGKILL).
	pyExitOOM = 137
)

// pyStart — tekşiruvlar, proksi va konteyner fonda (a.baseCtx bilan: backend sörovi tugasa ham iş davom etadi);
// id darhol qaytadi. Çiqiş va natija <StateDir>/pylog/<id> da (pyStatus, pyLog), LogKeep dan keyin öçadi.
func (a *Agent) pyStart(ctx context.Context, req agentapi.PythonRequest) (agentapi.PythonStarted, error) {
	if !ValidFolder(req.Folder) {
		return agentapi.PythonStarted{}, failure(agentapi.CodeRejected, "proyekt papkasi nomi yaroqsiz")
	}
	mode, ok := pyrun.FindMode(req.Mode)
	if !ok {
		return agentapi.PythonStarted{}, failure(agentapi.CodeRejected, "rejim nomaʼlum")
	}
	if strings.TrimSpace(req.Code) == "" || len(req.Code) > pyrun.MaxCode || !utf8.ValidString(req.Code) || strings.ContainsRune(req.Code, 0) {
		return agentapi.PythonStarted{}, failure(agentapi.CodeRejected, fmt.Sprintf("kod böş yoki %d KB dan katta", pyrun.MaxCode>>10))
	}
	if strings.TrimSpace(req.Conf) == "" {
		return agentapi.PythonStarted{}, failure(agentapi.CodeNotConfigured,
			"Bu proyekt uçun prod bazani öqiş yoqilmagan (db-read.conf admin tomonidan qöllanmagan).")
	}
	conf, err := readconf.ParseDB(req.Conf)
	if err != nil {
		return agentapi.PythonStarted{}, failure(agentapi.CodeConfigInvalid, "qöllangan db-read.conf xato: "+err.Error())
	}
	srv, err := checkServer(req.Server)
	if err != nil {
		return agentapi.PythonStarted{}, err
	}
	// Uzun rejimlar öz örinlarida: soatlab yuradigan iş standart işlarni band qilmasin.
	sem := a.pySem
	if mode.NeedsGrant {
		sem = a.pyLongSem
	}
	select {
	case sem <- struct{}{}:
	default:
		return agentapi.PythonStarted{}, failure(agentapi.CodeBusy, "Python işlari band — biroz kuting.")
	}
	if err := a.ensurePythonImage(ctx); err != nil {
		<-sem
		return agentapi.PythonStarted{}, a.internal("python image", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	if err := os.MkdirAll(a.pyLogDir(id), 0o700); err != nil {
		<-sem
		return agentapi.PythonStarted{}, a.internal("python log papkasi", err)
	}
	jctx, cancel := context.WithTimeout(a.baseCtx, mode.Timeout)
	j := &pyJob{cancel: cancel, done: make(chan struct{})}
	a.pyJobs.put(id, j)
	go func() {
		defer func() { <-sem }()
		defer close(j.done)
		defer cancel()
		res := a.pyRun(jctx, id, req, mode, srv, conf.DBs, j)
		if err := writeFileAtomic(filepath.Join(a.pyLogDir(id), pyResultFile), res); err != nil {
			a.log.Error("python natija", "id", id, "err", err)
		}
		a.pyJobs.remove(id)
	}()
	return agentapi.PythonStarted{ID: id}, nil
}

// pyRun — bitta iş: proksi socket, konteyner, çiqiş fayllari; natija (heç qaçon xato emas — sabab natijada).
func (a *Agent) pyRun(ctx context.Context, id string, req agentapi.PythonRequest, mode pyrun.Mode, srv target, dbs []string, j *pyJob) agentapi.PythonResult {
	start := time.Now()
	fail := func(op string, err error) agentapi.PythonResult {
		f := a.internal(op, err)
		return agentapi.PythonResult{Status: agentapi.PythonError, ExitCode: -1, Stderr: "[slens] " + f.Message,
			DurationMS: time.Since(start).Milliseconds()}
	}
	dir := filepath.Join(a.cfg.StateDir, "py", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail("python papkasi", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	_ = os.Chmod(dir, 0o755)
	sock := filepath.Join(dir, pyrun.SocketName)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return fail("python proksi", err)
	}
	// Konteyner user i (1000) socket ga yoza olsin; papka boşqa joyga ulanmaydi.
	_ = os.Chmod(sock, 0o666)
	px := &pyProxy{ctx: ctx, dbs: dbs, mode: mode}
	px.exec = func(ctx context.Context, db string, q sqlguard.Query) (pyResult, error) {
		return a.pyExec(ctx, srv, dbs, db, q, mode.Statement)
	}
	hs := &http.Server{Handler: px.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	defer func() { _ = hs.Close() }()

	outFile, err := os.Create(filepath.Join(a.pyLogDir(id), agentapi.PythonStdout))
	if err != nil {
		return fail("python log", err)
	}
	defer func() { _ = outFile.Close() }()
	errFile, err := os.Create(filepath.Join(a.pyLogDir(id), agentapi.PythonStderr))
	if err != nil {
		return fail("python log", err)
	}
	defer func() { _ = errFile.Close() }()

	name := "slens-py-" + id
	args := []string{"run", "--rm", "-i", "--name", name, "--label", pyLabel + "=" + req.Folder,
		"--network", "none", "--read-only", "--tmpfs", "/tmp:rw,size=128m,uid=1000,gid=1000",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--memory", mode.Memory, "--memory-swap", mode.Memory, "--cpus", mode.CPUs, "--pids-limit", pyrun.Pids,
		"--mount", "type=volume,src=" + a.cfg.StateVolume + ",dst=" + pyrun.SocketDir + ",volume-subpath=py/" + id + ",readonly",
		pyrun.Image()}
	args = append(args, pyrun.Args()...)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = strings.NewReader(req.Code)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = io.MultiWriter(&limitWriter{buf: &stdout, left: pyrun.MaxStdout + 1}, &fileCap{f: outFile, left: pyrun.LogStdout})
	cmd.Stderr = io.MultiWriter(&tailWriter{max: pyrun.MaxStderr, buf: &stderr}, &fileCap{f: errFile, left: pyrun.LogStderr})
	setGroup(cmd)
	runErr := cmd.Run()
	if ctx.Err() != nil {
		rctx, rcancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer rcancel()
		_ = exec.CommandContext(rctx, "docker", "rm", "-f", name).Run()
	}
	res := agentapi.PythonResult{Status: agentapi.PythonOK, Stdout: stdout.String(), Stderr: stderr.String(),
		DurationMS: time.Since(start).Milliseconds()}
	res.Queries, res.Rows = px.stats()
	if len(res.Stdout) > pyrun.MaxStdout {
		res.Stdout, res.Truncated = strings.ToValidUTF8(res.Stdout[:pyrun.MaxStdout], ""), true
	}
	var exit *exec.ExitError
	switch {
	case j.killed.Load():
		res.Status, res.ExitCode = agentapi.PythonKilled, -1
		res.Stderr += "\n[slens] iş töxtatildi"
	case ctx.Err() != nil:
		res.Status, res.ExitCode = agentapi.PythonTimeout, -1
		res.Stderr += fmt.Sprintf("\n[slens] %s içida tugamadi — kod töxtatildi", pyrun.Human(mode.Timeout))
	case errors.As(runErr, &exit) && exit.ExitCode() == pyExitOOM:
		res.Status, res.ExitCode = agentapi.PythonOOM, pyExitOOM
		res.Stderr += fmt.Sprintf("\n[slens] xotira (%s) yetmadi — kamroq qator oling yoki SQL da guruhlang", mode.Memory)
	case errors.As(runErr, &exit):
		res.Status, res.ExitCode = agentapi.PythonError, exit.ExitCode()
	case runErr != nil:
		return fail("python konteyner", runErr)
	}
	a.log.Info("python", "id", id, "folder", req.Folder, "mode", mode.Name, "status", res.Status, "queries", res.Queries,
		"rows", res.Rows, "ms", res.DurationMS)
	return res
}

// pyProxy — bitta iş uçun sörovlar: soni va hajmi çeklangan, ketma-ket.
type pyProxy struct {
	ctx  context.Context
	dbs  []string
	mode pyrun.Mode
	// exec — bitta tekşirilgan sörov (prod da pyExec: tunnel, READ ONLY, deploy_readonly).
	exec func(ctx context.Context, db string, q sqlguard.Query) (pyResult, error)

	mu      sync.Mutex
	queries int
	rows    int
	bytes   int
}

func (p *pyProxy) stats() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.queries, p.rows
}

func (p *pyProxy) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /databases", func(w http.ResponseWriter, r *http.Request) {
		pyJSON(w, http.StatusOK, map[string]any{"databases": p.dbs})
	})
	mux.HandleFunc("POST /query", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			DB  string `json:"db"`
			SQL string `json:"sql"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, dbMaxSQL+1024)).Decode(&in); err != nil {
			pyJSON(w, http.StatusBadRequest, map[string]string{"error": "sörov yaroqsiz"})
			return
		}
		// Bitta socket — ketma-ket: parallel sörovlar bilan prod ni yuklab bölmasin.
		p.mu.Lock()
		defer p.mu.Unlock()
		res, err := p.query(in.DB, in.SQL)
		if err != nil {
			pyJSON(w, http.StatusBadRequest, map[string]string{"error": pyErrText(err)})
			return
		}
		pyJSON(w, http.StatusOK, res)
	})
	return mux
}

// pyResult — slens.py kutgan natija: rows dagi NULL — null, qiymat — PostgreSQL matn körinişi; types — tur nomi.
type pyResult struct {
	Columns   []string `json:"columns"`
	Types     []string `json:"types"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
}

// query — p.mu ostida.
func (p *pyProxy) query(db, sql string) (pyResult, error) {
	if p.queries >= p.mode.MaxQueries {
		return pyResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("bitta işda köpi bilan %d ta sörov (%s rejimi)", p.mode.MaxQueries, p.mode.Name))
	}
	if p.bytes >= p.mode.MaxTotalBytes {
		return pyResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("bitta işda jami %d MB natija çegarasi tugadi (%s rejimi)", p.mode.MaxTotalBytes>>20, p.mode.Name))
	}
	if !readconf.PGName.MatchString(db) || !slices.Contains(p.dbs, db) {
		return pyResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("baza %q ruxsat etilmagan (ruxsat: %s)", db, strings.Join(p.dbs, ", ")))
	}
	sql = strings.TrimSpace(sql)
	if sql == "" || len(sql) > dbMaxSQL || !utf8.ValidString(sql) || strings.ContainsRune(sql, 0) {
		return pyResult{}, failure(agentapi.CodeRejected, "SQL böş yoki juda uzun")
	}
	q, err := sqlguard.Prepare(sql, pyrun.MaxRows+1)
	if err != nil {
		return pyResult{}, failure(agentapi.CodeRejected, "rad etildi: "+err.Error())
	}
	p.queries++
	ctx, cancel := context.WithTimeout(p.ctx, p.mode.Statement+dbJobTimeout-statementTimeout)
	defer cancel()
	res, err := p.exec(ctx, db, q)
	if err != nil {
		return res, err
	}
	for _, row := range res.Rows {
		for _, v := range row {
			if c, ok := v.(string); ok {
				p.bytes += jsonSize(c)
			}
		}
	}
	p.rows += len(res.Rows)
	return res, nil
}

// pyExec — sörov prod bazada: db_query bilan bir xil yöl (readTx; statement_timeout — rejimniki), natija Python uçun (NULL — nil, tur nomlari).
func (a *Agent) pyExec(ctx context.Context, srv target, dbs []string, db string, q sqlguard.Query, stmt time.Duration) (pyResult, error) {
	var res pyResult
	err := a.readTx(ctx, srv, dbs, db, stmt, func(tx pgx.Tx) error {
		if err := checkAppObjects(ctx, tx, q.Names); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, q.SQL, pgx.QueryResultFormats{pgx.TextFormatCode})
		if err != nil {
			return pgError(err)
		}
		res, err = collectPy(rows, tx.Conn().TypeMap())
		return err
	})
	return res, err
}

// collectPy — qatorlar (MaxRows, MaxQueryBytes gaça; ortiği — truncated).
func collectPy(rows pgx.Rows, tm *pgtype.Map) (pyResult, error) {
	defer rows.Close()
	res := pyResult{Columns: []string{}, Types: []string{}, Rows: [][]any{}}
	fields := rows.FieldDescriptions()
	for _, f := range fields {
		res.Columns = append(res.Columns, f.Name)
		typ := "text"
		if t, ok := tm.TypeForOID(f.DataTypeOID); ok {
			typ = t.Name
		}
		res.Types = append(res.Types, typ)
	}
	size := 0
	for rows.Next() {
		if len(res.Rows) >= pyrun.MaxRows || size > pyrun.MaxQueryBytes {
			res.Truncated = true
			break
		}
		raw := rows.RawValues()
		row := make([]any, len(raw))
		for i, v := range raw {
			if v == nil {
				continue
			}
			c := cell(v, fields[i].Format, pyrun.MaxCell)
			row[i] = c
			size += jsonSize(c)
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return pyResult{}, pgError(err)
	}
	return res, nil
}

func pyErrText(err error) string {
	var f *agentapi.Failure
	if errors.As(err, &f) {
		return f.Message
	}
	var pf *pgFailure
	if errors.As(err, &pf) {
		return pf.Error()
	}
	return "sörov bajarilmadi"
}

func pyJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// tailWriter — oxirgi max bayt (traceback oxiri muhim).
type tailWriter struct {
	max int
	buf *bytes.Buffer
}

func (w *tailWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	if extra := w.buf.Len() - w.max; extra > 0 {
		rest := append([]byte(nil), w.buf.Bytes()[extra:]...)
		w.buf.Reset()
		w.buf.Write(rest)
	}
	return len(p), nil
}

// ensurePythonImage — image yöq bölsa yiğiladi (birinçi iş biroz uzoq).
func (a *Agent) ensurePythonImage(ctx context.Context) error {
	image := pyrun.Image()
	if _, err := a.dockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	a.dev.build.Lock()
	defer a.dev.build.Unlock()
	if _, err := a.dockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	dir, err := writeContext(filepath.Join(a.cfg.StateDir, "build"), "python-", pyrun.BuildFiles())
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	var out bytes.Buffer
	if err := a.docker(ctx, &limitWriter{buf: &out, left: 64 << 10}, "build", "-q", "-t", image, "--label", pyLabel+".image=1", dir); err != nil {
		return errors.New(tail(out.String(), 500))
	}
	return nil
}
