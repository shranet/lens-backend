package core

// python_run: AI kodi agentdagi tarmoqsiz konteynerda (pyrun); bazaga — faqat proksi orqali, db_query qoidalari bilan.
// Iş bazada (python_jobs) va agentda fonda yuradi: MCP sörovi PVDS da 60 s da uziladi, şuning uçun PythonWait qisqa
// kutadi, natijani python_run_result oladi. RunPythonWatch natijani agentdan bazaga yozadi va ruxsati tugagan işlarni
// töxtatadi; backend qayta işga tuşsa ham işlar va natijalar yöqolmaydi.
// Rejimlar (pyrun.Modes): standart — doim; boşqalari faqat admin va proyektga berilgan amaldagi ruxsat bilan.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/db"
	"github.com/shranet/lens-backend/internal/pyrun"
)

// Limitlar (owner qarori 2026-12-11: 10 daqiqada 20 ta iş; bir vaqtda — user başiga bitta standart, proyekt başiga
// bitta uzun iş: python_jobs unikal indekslari).
const (
	pyRatePer = 10 * time.Minute
	pyRateN   = 20
	// pyStartTimeout — agent işni boşlaşi (birinçi marta image yiğiladi).
	pyStartTimeout = 5 * time.Minute
	// pyWaitPoll — PythonWait bazani şunça vaqtda tekşiradi.
	pyWaitPoll = time.Second
	// pyWatchEvery — kuzatuvçi: agentdan natija, ruxsati tugagan işlar.
	pyWatchEvery = 2 * time.Second
	// pyNoAgent — agent id siz iş (boşlaş jarayoni uzilgan) şundan keyin lost.
	pyNoAgent = pyStartTimeout + time.Minute
	// pyCleanEvery — 1 haftadan eski işlarni öçiriş.
	pyCleanEvery = time.Hour
)

// Kim töxtatdi (python_jobs.stopped_by; admin — login).
const (
	pyStoppedAI    = "ai"
	pyStoppedGrant = "ruxsat tugadi"
)

// ErrPythonNotFound — iş yöq, muddati ötgan yoki boşqa user niki (farqi aytilmaydi).
var ErrPythonNotFound = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Python işi topilmadi (1 hafta saqlanadi)."}

// PythonRunning — iş hali tugamagan (Status).
const PythonRunning = "running"

// PythonJob — iş holati (egasiga).
type PythonJob struct {
	ID      int64  `json:"id"`
	Project string `json:"project"`
	Mode    string `json:"mode"`
	Status  string `json:"status"`
	agentapi.PythonResult
	StoppedBy string `json:"stopped_by,omitempty"`
}

// PythonStart — aʼzolik, rejim va ruxsat, server, qöllangan db-read.conf, limitlar; iş agentda fonda boşlanadi.
func (c *Core) PythonStart(ctx context.Context, u User, folder, code, modeName string) (int64, error) {
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return 0, err
	}
	mode, ok := pyrun.FindMode(modeName)
	if !ok {
		return 0, &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "Rejim nomaʼlum: " + strings.Join(modeNames(), ", ") + "."}
	}
	grant := pgtype.Int8{}
	if mode.NeedsGrant {
		if !u.IsAdmin {
			return 0, &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "«" + mode.Name + "» rejimi faqat admin uçun."}
		}
		g, err := c.Q.ActivePythonGrant(ctx, db.ActivePythonGrantParams{ProjectID: p.ID, Mode: mode.Name})
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, &Error{Status: http.StatusForbidden, Code: "no_grant", Message: "«" + mode.Name + "» rejimiga bu proyektda ruxsat yöq: " +
				"admin panelda Admin → Python işlari → Ruxsatlar böliminda muddat bilan bersin (yoki standart rejimda işlating)."}
		}
		if err != nil {
			return 0, err
		}
		grant = pgtype.Int8{Int64: g.ID, Valid: true}
	}
	if strings.TrimSpace(code) == "" || len(code) > pyrun.MaxCode {
		return 0, &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "Kod böş yoki 20 KB dan katta."}
	}
	srv, err := c.Server(ctx, p)
	if err != nil {
		return 0, err
	}
	conf, err := c.appliedDBConf(ctx, p.ID)
	if err != nil {
		return 0, err
	}
	if !c.pyRate.allow("u:" + u.Login) {
		return 0, errLimit("10 daqiqada köpi bilan 20 ta Python işi — biroz kuting.")
	}
	id, err := c.Q.CreatePythonJob(ctx, db.CreatePythonJobParams{UserID: u.ID, ProjectID: p.ID, GrantID: grant, Mode: mode.Name, Code: code})
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &pg) && pg.Code == "23505" && mode.NeedsGrant:
		return 0, errLimit("Bu proyektda uzun Python işi hali yuryapti — tugaşini kuting yoki panelda töxtating.")
	case errors.As(err, &pg) && pg.Code == "23505":
		return 0, errLimit("Oldingi Python işingiz hali tugamadi — python_run_result bilan kuting.")
	case err != nil:
		return 0, err
	}
	if err := c.Audit(ctx, u, folder, "python", true, map[string]any{"id": id, "mode": mode.Name, "server": srv.Name, "code": code}); err != nil {
		c.Log.Error("audit", "err", err)
		c.pyFinish(ctx, id, agentapi.PythonResult{Status: agentapi.PythonError, ExitCode: -1, Stderr: "[slens] audit yozilmadi — iş boşlanmadi"})
		return 0, &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Audit yozilmadi — iş boşlanmadi."}
	}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pyStartTimeout)
	defer cancel()
	started, err := c.Agent.PythonStart(actx, agentapi.PythonRequest{Server: srv, Folder: folder, Conf: conf, Code: code, Mode: mode.Name})
	if err != nil {
		c.pyFinish(ctx, id, agentapi.PythonResult{Status: agentapi.PythonError, ExitCode: -1, Stderr: "[slens] " + askErrorText(err)})
		return 0, err
	}
	if err := c.Q.SetPythonJobAgent(context.WithoutCancel(ctx), db.SetPythonJobAgentParams{ID: id, AgentID: pgtype.Text{String: started.ID, Valid: true}}); err != nil {
		c.Log.Error("python: agent id", "id", id, "err", err)
	}
	return id, nil
}

// PythonGet — iş holati; faqat egasiga.
func (c *Core) PythonGet(ctx context.Context, u User, id int64) (PythonJob, error) {
	r, err := c.Q.GetPythonJob(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && r.UserID != u.ID {
		return PythonJob{}, ErrPythonNotFound
	}
	if err != nil {
		return PythonJob{}, err
	}
	j := PythonJob{ID: r.ID, Project: r.Folder, Mode: r.Mode, Status: r.Status, StoppedBy: r.StoppedBy}
	if r.Status != PythonRunning {
		j.PythonResult = agentapi.PythonResult{Status: r.Status, ExitCode: int(r.ExitCode.Int32), Stdout: r.Stdout, Stderr: r.Stderr,
			Truncated: r.Truncated, Queries: int(r.Queries), Rows: int(r.Rows), DurationMS: r.DurationMs.Int64}
	}
	return j, nil
}

// PythonWait — iş tugaguncha yoki wait ötguncha (MCP sörovi PVDS çegarasidan oşmasin).
func (c *Core) PythonWait(ctx context.Context, u User, id int64, wait time.Duration) (PythonJob, error) {
	deadline := time.Now().Add(wait)
	for {
		j, err := c.PythonGet(ctx, u, id)
		if err != nil || j.Status != PythonRunning || time.Now().After(deadline) {
			return j, err
		}
		select {
		case <-ctx.Done():
			return j, nil
		case <-time.After(pyWaitPoll):
		}
	}
}

// PythonKill — iş egasi (MCP) yoki admin (panel) töxtatadi; natijani kuzatuvçi yozadi.
func (c *Core) PythonKill(ctx context.Context, u User, id int64) error {
	r, err := c.Q.GetPythonJob(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && r.UserID != u.ID && !u.IsAdmin {
		return ErrPythonNotFound
	}
	if err != nil {
		return err
	}
	if r.Status != PythonRunning {
		return &Error{Status: http.StatusConflict, Code: "finished", Message: "Iş allaqaçon tugagan."}
	}
	by := pyStoppedAI
	if u.Via == "web" {
		by = u.Login
	}
	if err := c.Audit(ctx, u, r.Folder, "python_kill", true, map[string]any{"id": id, "owner": r.Login}); err != nil {
		c.Log.Error("audit", "err", err)
		return &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Audit yozilmadi — iş töxtatilmadi."}
	}
	return c.pyStop(ctx, id, r.AgentID, by)
}

func (c *Core) pyStop(ctx context.Context, id int64, agentID pgtype.Text, by string) error {
	if err := c.Q.StopPythonJob(ctx, db.StopPythonJobParams{ID: id, StoppedBy: by}); err != nil {
		return err
	}
	if !agentID.Valid {
		return nil
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return c.Agent.PythonKill(actx, agentID.String)
}

// pyFinish — natija bazaga (server töxtayotgan bölsa ham yozilsin).
func (c *Core) pyFinish(ctx context.Context, id int64, res agentapi.PythonResult) {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err := c.Q.FinishPythonJob(wctx, db.FinishPythonJobParams{ID: id, Status: res.Status, ExitCode: pgtype.Int4{Int32: int32(res.ExitCode), Valid: true},
		Stdout: truncUTF8(res.Stdout, pyrun.MaxStdout), Stderr: truncUTF8(res.Stderr, 2*pyrun.MaxStderr), Truncated: res.Truncated,
		Queries: int32(res.Queries), Rows: int32(res.Rows), DurationMs: pgtype.Int8{Int64: res.DurationMS, Valid: true}})
	if err != nil {
		c.Log.Error("python: natija", "id", id, "err", err)
	}
}

// RunPythonWatch — ctx tugagunça: har pyWatchEvery da yurayotgan işlar holati agentdan, ruxsati tugagani töxtatiladi;
// har soatda 1 haftadan eski işlar öçiriladi.
func (c *Core) RunPythonWatch(ctx context.Context) {
	t := time.NewTicker(pyWatchEvery)
	defer t.Stop()
	var cleaned time.Time
	for {
		c.pyWatchOnce(ctx)
		if time.Since(cleaned) > pyCleanEvery {
			cleaned = time.Now()
			if _, err := c.Q.DeletePythonJobsBefore(ctx, pgtype.Timestamptz{Time: time.Now().Add(-pyrun.LogKeep), Valid: true}); err != nil && ctx.Err() == nil {
				c.Log.Error("python: tozalaş", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (c *Core) pyWatchOnce(ctx context.Context) {
	rows, err := c.Q.ListRunningPythonJobs(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.Log.Error("python: kuzatuv", "err", err)
		}
		return
	}
	byAgent := map[string]int64{}
	var ids []string
	for _, r := range rows {
		if r.GrantOver && r.StoppedBy == "" {
			if err := c.pyStop(ctx, r.ID, r.AgentID, pyStoppedGrant); err != nil {
				c.Log.Warn("python: ruxsat tugadi", "id", r.ID, "err", err)
			}
		}
		if !r.AgentID.Valid {
			if time.Since(r.CreatedAt.Time) > pyNoAgent {
				c.pyFinish(ctx, r.ID, agentapi.PythonResult{Status: agentapi.PythonLost, ExitCode: -1, Stderr: "[slens] iş boşlanmadi (server qayta işga tuşgan)"})
			}
			continue
		}
		byAgent[r.AgentID.String] = r.ID
		ids = append(ids, r.AgentID.String)
	}
	if len(ids) == 0 {
		return
	}
	actx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	st, err := c.Agent.PythonStatus(actx, ids)
	if err != nil {
		if ctx.Err() == nil {
			c.Log.Warn("python: agent holati", "err", err)
		}
		return
	}
	for _, s := range st.Jobs {
		if id, ok := byAgent[s.ID]; ok && !s.Running {
			c.pyFinish(ctx, id, s.Result)
		}
	}
}

func modeNames() []string {
	out := make([]string, 0, len(pyrun.Modes))
	for _, m := range pyrun.Modes {
		out = append(out, m.Name)
	}
	return out
}

// truncUTF8 — köpi bilan n bayt, belgi örtasidan kesilmaydi.
func truncUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
