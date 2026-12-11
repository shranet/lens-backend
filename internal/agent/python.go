package agent

// python_run: AI kodi bir martalik konteynerda — tarmoqsiz (--network none), fayl tizimi faqat óqiş, imtiyozsiz.
// Bazaga yagona yól — şu iş uçun oçilgan unix socket (proksi): har so'rov db_query qoidalaridan ótadi (qóllangan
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
	// pyExitOOM — konteyner xotira çegarasida óldirildi (SIGKILL).
	pyExitOOM = 137
)

func (a *Agent) handlePython(ctx context.Context, req agentapi.PythonRequest) (agentapi.PythonResult, error) {
	start := time.Now()
	if !ValidFolder(req.Folder) {
		return agentapi.PythonResult{}, failure(agentapi.CodeRejected, "proyekt papkasi nomi yaroqsiz")
	}
	if strings.TrimSpace(req.Code) == "" || len(req.Code) > pyrun.MaxCode || !utf8.ValidString(req.Code) || strings.ContainsRune(req.Code, 0) {
		return agentapi.PythonResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("kod bóş yoki %d KB dan katta", pyrun.MaxCode>>10))
	}
	if strings.TrimSpace(req.Conf) == "" {
		return agentapi.PythonResult{}, failure(agentapi.CodeNotConfigured,
			"Bu proyekt uçun prod bazani óqiş yoqilmagan (db-read.conf admin tomonidan qóllanmagan).")
	}
	conf, err := readconf.ParseDB(req.Conf)
	if err != nil {
		return agentapi.PythonResult{}, failure(agentapi.CodeConfigInvalid, "qóllangan db-read.conf xato: "+err.Error())
	}
	srv, err := checkServer(req.Server)
	if err != nil {
		return agentapi.PythonResult{}, err
	}
	select {
	case a.pySem <- struct{}{}:
		defer func() { <-a.pySem }()
	default:
		return agentapi.PythonResult{}, failure(agentapi.CodeBusy, "Python işlari band — biroz kuting.")
	}
	if err := a.ensurePythonImage(ctx); err != nil {
		return agentapi.PythonResult{}, a.internal("python image", err)
	}
	ctx, cancel := context.WithTimeout(ctx, pyrun.Timeout)
	defer cancel()

	b := make([]byte, 6)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	dir := filepath.Join(a.cfg.StateDir, "py", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return agentapi.PythonResult{}, a.internal("python papkasi", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	_ = os.Chmod(dir, 0o755)
	sock := filepath.Join(dir, pyrun.SocketName)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return agentapi.PythonResult{}, a.internal("python proksi", err)
	}
	// Konteyner user i (1000) socket ga yoza olsin; papka boşqa joyga ulanmaydi.
	_ = os.Chmod(sock, 0o666)
	px := &pyProxy{ctx: ctx, dbs: conf.DBs}
	px.exec = func(ctx context.Context, db string, q sqlguard.Query) (pyResult, error) {
		return a.pyExec(ctx, srv, conf.DBs, db, q)
	}
	hs := &http.Server{Handler: px.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	defer func() { _ = hs.Close() }()

	name := "slens-py-" + id
	args := []string{"run", "--rm", "-i", "--name", name, "--label", pyLabel + "=" + req.Folder,
		"--network", "none", "--read-only", "--tmpfs", "/tmp:rw,size=128m,uid=1000,gid=1000",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--memory", pyrun.Memory, "--memory-swap", pyrun.Memory, "--cpus", pyrun.CPUs, "--pids-limit", pyrun.Pids,
		"--mount", "type=volume,src=" + a.cfg.StateVolume + ",dst=" + pyrun.SocketDir + ",volume-subpath=py/" + id + ",readonly",
		pyrun.Image()}
	args = append(args, pyrun.Args()...)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = strings.NewReader(req.Code)
	var stdout, stderr bytes.Buffer
	out := &limitWriter{buf: &stdout, left: pyrun.MaxStdout + 1}
	cmd.Stdout = out
	cmd.Stderr = &tailWriter{max: pyrun.MaxStderr, buf: &stderr}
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
	case ctx.Err() != nil:
		res.Status, res.ExitCode = agentapi.PythonTimeout, -1
		res.Stderr += fmt.Sprintf("\n[slens] %s ichida tugamadi — kod tóxtatildi", pyrun.Timeout)
	case errors.As(runErr, &exit) && exit.ExitCode() == pyExitOOM:
		res.Status, res.ExitCode = agentapi.PythonOOM, pyExitOOM
		res.Stderr += fmt.Sprintf("\n[slens] xotira (%s) yetmadi — kamroq qator oling yoki SQL da guruhlang", pyrun.Memory)
	case errors.As(runErr, &exit):
		res.Status, res.ExitCode = agentapi.PythonError, exit.ExitCode()
	case runErr != nil:
		return agentapi.PythonResult{}, a.internal("python konteyner", runErr)
	}
	a.log.Info("python", "folder", req.Folder, "status", res.Status, "queries", res.Queries, "rows", res.Rows, "ms", res.DurationMS)
	return res, nil
}

// pyProxy — bitta iş uçun so'rovlar: soni va hajmi çeklangan, ketma-ket.
type pyProxy struct {
	ctx context.Context
	dbs []string
	// exec — bitta tekşirilgan so'rov (prod da pyExec: tunnel, READ ONLY, deploy_readonly).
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
			pyJSON(w, http.StatusBadRequest, map[string]string{"error": "so'rov yaroqsiz"})
			return
		}
		// Bitta socket — ketma-ket: parallel so'rovlar bilan prod ni yuklab bólmasin.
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

// pyResult — slens.py kutgan natija: rows dagi NULL — null, qiymat — PostgreSQL matn kórinişi; types — tur nomi.
type pyResult struct {
	Columns   []string `json:"columns"`
	Types     []string `json:"types"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
}

// query — p.mu ostida.
func (p *pyProxy) query(db, sql string) (pyResult, error) {
	if p.queries >= pyrun.MaxQueries {
		return pyResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("bitta işda kópi bilan %d ta so'rov", pyrun.MaxQueries))
	}
	if p.bytes >= pyrun.MaxTotalBytes {
		return pyResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("bitta işda jami %d MB natija çegarasi tugadi", pyrun.MaxTotalBytes>>20))
	}
	if !readconf.PGName.MatchString(db) || !slices.Contains(p.dbs, db) {
		return pyResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("baza %q ruxsat etilmagan (ruxsat: %s)", db, strings.Join(p.dbs, ", ")))
	}
	sql = strings.TrimSpace(sql)
	if sql == "" || len(sql) > dbMaxSQL || !utf8.ValidString(sql) || strings.ContainsRune(sql, 0) {
		return pyResult{}, failure(agentapi.CodeRejected, "SQL bóş yoki juda uzun")
	}
	q, err := sqlguard.Prepare(sql, pyrun.MaxRows+1)
	if err != nil {
		return pyResult{}, failure(agentapi.CodeRejected, "rad etildi: "+err.Error())
	}
	p.queries++
	ctx, cancel := context.WithTimeout(p.ctx, dbJobTimeout)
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

// pyExec — so'rov prod bazada: db_query bilan bir xil yól (readTx), natija Python uçun (NULL — nil, tur nomlari).
func (a *Agent) pyExec(ctx context.Context, srv target, dbs []string, db string, q sqlguard.Query) (pyResult, error) {
	var res pyResult
	err := a.readTx(ctx, srv, dbs, db, func(tx pgx.Tx) error {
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

// collectPy — qatorlar (MaxRows, MaxQueryBytes gaça; ortig'i — truncated).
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
	return "so'rov bajarilmadi"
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

// ensurePythonImage — image yóq bólsa yiǵiladi (birinçi iş biroz uzoq).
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
