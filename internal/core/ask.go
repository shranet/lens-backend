package core

// Tahlilçi navbati (MCP project_ask): savol bazaga yoziladi, AskWorkers ta worker agentga navbat bilan beradi. MCP
// sórovi uzoq kutolmaydi (PVDS nginx 60 s) — AskWait qisqa kutadi, natijani project_ask_result oladi.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/analyst"
	"github.com/shranet/lens-backend/internal/db"
)

// Navbat sozlamalari (owner qarori 2026-12-11: user başiga sutkada 30 savol; parallel — PC va obuna limiti).
const (
	AskDaily        = 30
	AskWorkers      = 2
	askDailyWindow  = 24 * time.Hour
	askAgentTimeout = 7 * time.Minute
	askIdlePoll     = 5 * time.Second
	askWaitPoll     = time.Second
)

// Savol holatlari (ask_jobs.status).
const (
	AskQueued  = "queued"
	AskRunning = "running"
	AskDone    = "done"
	AskError   = "error"
)

// ErrAskNotFound — savol yóq yoki boşqa user niki (farqi aytilmaydi).
var ErrAskNotFound = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Savol topilmadi."}

// AskJob — savol holati (egasiga).
type AskJob struct {
	ID         int64   `json:"id"`
	Project    string  `json:"project"`
	Status     string  `json:"status"`
	Ahead      int64   `json:"ahead,omitempty"`
	Answer     string  `json:"answer,omitempty"`
	Error      string  `json:"error,omitempty"`
	CostUSD    float64 `json:"cost_usd,omitempty"`
	Turns      int32   `json:"turns,omitempty"`
	DurationMS int64   `json:"duration_ms,omitempty"`
}

// Finished — javob yoki xato bor.
func (j AskJob) Finished() bool { return j.Status == AskDone || j.Status == AskError }

// AskCreate — aʼzolik, savol uzunligi, faol savol va kunlik limit tekşiriladi; savol navbatga.
func (c *Core) AskCreate(ctx context.Context, u User, folder, question string) (int64, error) {
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return 0, err
	}
	question = strings.TrimSpace(question)
	if n := utf8.RuneCountInString(question); n == 0 || n > analyst.MaxQuestion {
		return 0, &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: fmt.Sprintf("Savol 1..%d belgi.", analyst.MaxQuestion)}
	}
	switch id, err := c.Q.GetUserActiveAsk(ctx, u.ID); {
	case err == nil:
		return 0, errLimit(fmt.Sprintf("Oldingi savolingiz (id %d) hali tugamadi — project_ask_result bilan kuting.", id))
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, err
	}
	n, err := c.Q.CountUserAsksSince(ctx, db.CountUserAsksSinceParams{UserID: u.ID,
		Since: pgtype.Timestamptz{Time: time.Now().Add(-askDailyWindow), Valid: true}})
	if err != nil {
		return 0, err
	}
	if n >= AskDaily {
		return 0, errLimit(fmt.Sprintf("Sutkada kópi bilan %d ta savol — keyinroq.", AskDaily))
	}
	id, err := c.Q.CreateAskJob(ctx, db.CreateAskJobParams{UserID: u.ID, ProjectID: p.ID, Question: question})
	if err != nil {
		return 0, err
	}
	if err := c.Audit(ctx, u, folder, "ask", true, map[string]any{"id": id, "question": question}); err != nil {
		c.Log.Error("audit", "err", err)
	}
	c.wakeAsk()
	return id, nil
}

// AskGet — savol holati (faqat egasiga).
func (c *Core) AskGet(ctx context.Context, u User, id int64) (AskJob, error) {
	r, err := c.Q.GetAskJob(ctx, db.GetAskJobParams{ID: id, UserID: u.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return AskJob{}, ErrAskNotFound
	}
	if err != nil {
		return AskJob{}, err
	}
	j := AskJob{ID: r.ID, Project: r.Folder, Status: r.Status, Answer: r.Answer.String, Error: r.Error.String,
		CostUSD: r.CostUsd.Float64, Turns: r.Turns.Int32, DurationMS: r.DurationMs.Int64}
	if r.Status == AskQueued {
		j.Ahead = r.Ahead
	}
	return j, nil
}

// AskWait — savol tugaguncha yoki wait ótguncha kutadi (MCP sórovi PVDS çegarasidan oşmasin).
func (c *Core) AskWait(ctx context.Context, u User, id int64, wait time.Duration) (AskJob, error) {
	deadline := time.Now().Add(wait)
	for {
		j, err := c.AskGet(ctx, u, id)
		if err != nil || j.Finished() || time.Now().After(deadline) {
			return j, err
		}
		select {
		case <-ctx.Done():
			return j, nil
		case <-time.After(askWaitPoll):
		}
	}
}

func (c *Core) wakeAsk() {
	select {
	case c.askWake <- struct{}{}:
	default:
	}
}

// RunAskWorkers — ctx tugaguncha işlaydi; qaytişdan oldin hamma worker tugaydi. Boşida — oldingi işga tuşişdan
// "running" qolganlar xato deb yopiladi.
func (c *Core) RunAskWorkers(ctx context.Context) {
	if err := c.Q.FailRunningAsks(ctx); err != nil {
		c.Log.Error("ask: eski savollar", "err", err)
	}
	var wg sync.WaitGroup
	for range AskWorkers {
		wg.Go(func() { c.askWorker(ctx) })
	}
	wg.Wait()
}

func (c *Core) askWorker(ctx context.Context) {
	for ctx.Err() == nil {
		job, err := c.Q.ClaimAskJob(ctx)
		if errors.Is(err, pgx.ErrNoRows) || err != nil {
			if err != nil && !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
				c.Log.Error("ask: navbat", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-c.askWake:
			case <-time.After(askIdlePoll):
			}
			continue
		}
		c.runAsk(ctx, job)
	}
}

func (c *Core) runAsk(ctx context.Context, job db.ClaimAskJobRow) {
	actx, cancel := context.WithTimeout(ctx, askAgentTimeout)
	defer cancel()
	res, err := c.Agent.Ask(actx, agentapi.AskRequest{Folder: job.Folder, Question: job.Question})
	p := db.FinishAskJobParams{ID: job.ID, Status: AskDone}
	if err != nil {
		p.Status = AskError
		p.Error = pgtype.Text{String: askErrorText(err), Valid: true}
		c.Log.Warn("ask", "id", job.ID, "folder", job.Folder, "err", err)
	} else {
		p.Answer = pgtype.Text{String: res.Answer, Valid: true}
		p.CostUsd = pgtype.Float8{Float64: res.CostUSD, Valid: true}
		p.Turns = pgtype.Int4{Int32: int32(res.Turns), Valid: true}
		p.DurationMs = pgtype.Int8{Int64: res.DurationMS, Valid: true}
	}
	// Server tóxtayotgan bólsa ham natija yozilsin.
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer wcancel()
	if err := c.Q.FinishAskJob(wctx, p); err != nil {
		c.Log.Error("ask: natija", "id", job.ID, "err", err)
	}
}

// askErrorText — agent xatosi user uçun (ichki tafsilotsiz).
func askErrorText(err error) string {
	var af *agentapi.Failure
	if errors.As(err, &af) {
		return af.Message
	}
	return "tahlilçi bilan bog'lanib bólmadi — keyinroq qayta urinib kóring"
}
