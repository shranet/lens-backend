// Package core — panel API va MCP uçun umumiy mantiq: kim qaysi proyektni köradi, çeklovlar, audit, agentga sörov.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/db"
	"github.com/shranet/lens-backend/internal/files"
)

// User — tekşirilgan user (sessiya yoki MCP token).
type User struct {
	ID      int64
	Login   string
	Name    string
	IsAdmin bool
	// Via — "web", "mcp" yoki "oauth" (audit).
	Via string
}

// Error — HTTP status bilan xato (Message — userga).
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

var (
	ErrNotFound  = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Proyekt topilmadi yoki sizga biriktirilmagan."}
	ErrForbidden = &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "Faqat admin uçun."}
	ErrNoServer  = &Error{Status: http.StatusConflict, Code: "no_server",
		Message: "Proyektga server biriktirilmagan — admin proyekt sahifasida serverni tanlasin."}
)

func errLimit(msg string) *Error {
	return &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: msg}
}

// Core — xizmatlar.
type Core struct {
	Pool  *pgxpool.Pool
	Q     *db.Queries
	Agent *agentapi.Client
	Files *files.Client
	Log   *slog.Logger

	dbRate, logRate, fileRate, gitRate *window
	busy                               *counter
	// askWake — yangi savol: böş worker darhol olsin (bufer 1, ortiqçasi taşlanadi).
	askWake chan struct{}
	pyRate  *window
}

func New(pool *pgxpool.Pool, agent *agentapi.Client, fs *files.Client, log *slog.Logger) *Core {
	return &Core{Pool: pool, Q: db.New(pool), Agent: agent, Files: fs, Log: log,
		dbRate: newWindow(60, 10*time.Minute), logRate: newWindow(30, 10*time.Minute), fileRate: newWindow(120, 10*time.Minute), gitRate: newWindow(300, 10*time.Minute),
		busy:    &counter{m: map[string]int{}},
		askWake: make(chan struct{}, 1), pyRate: newWindow(pyRateN, pyRatePer)}
}

// Project — user köra oladigan proyekt (admin — hammasi).
func (c *Core) Project(ctx context.Context, u User, folder string) (db.Project, error) {
	p, err := c.Q.GetProject(ctx, folder)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	if u.IsAdmin {
		return p, nil
	}
	ok, err := c.Q.IsMember(ctx, db.IsMemberParams{ProjectID: p.ID, UserID: u.ID})
	if err != nil {
		return p, err
	}
	if !ok {
		return p, ErrNotFound
	}
	return p, nil
}

// Projects — userning proyektlari (admin — hammasi).
func (c *Core) Projects(ctx context.Context, u User) ([]db.Project, error) {
	if u.IsAdmin {
		return c.Q.ListProjects(ctx)
	}
	return c.Q.ListUserProjects(ctx, u.ID)
}

// Audit — yozib bölmasa xato (DB sörov va loglar audit siz bajarilmaydi).
func (c *Core) Audit(ctx context.Context, u User, folder, action string, ok bool, detail map[string]any) error {
	p := auditParams(u, folder, action, detail)
	p.Ok = ok
	return c.Q.InsertAudit(ctx, p)
}

// auditParams — audit qatori (tranzaksiya içida ham: q.InsertAudit); Ok — true.
func auditParams(u User, folder, action string, detail map[string]any) db.InsertAuditParams {
	if detail == nil {
		detail = map[string]any{}
	}
	if u.Via != "" {
		detail["via"] = u.Via
	}
	raw, _ := json.Marshal(detail)
	return db.InsertAuditParams{UserID: pgtype.Int8{Int64: u.ID, Valid: u.ID != 0}, UserLogin: u.Login, Folder: folder, Action: action, Ok: true, Detail: raw}
}

// Server — proyekt serveri agent uçun (biriktirilmagan — ErrNoServer).
func (c *Core) Server(ctx context.Context, p db.Project) (agentapi.Server, error) {
	if !p.ServerID.Valid {
		return agentapi.Server{}, ErrNoServer
	}
	s, err := c.Q.GetServerByID(ctx, p.ServerID.Int64)
	if err != nil {
		return agentapi.Server{}, err
	}
	return agentapi.Server{Name: s.Name, Host: s.Host, Port: int(s.Port), HostKey: s.HostKey}, nil
}

// DB — prod bazaga sörov: aʼzolik, server, qöllangan db-read.conf, çeklovlar, audit, agent.
func (c *Core) DB(ctx context.Context, u User, folder string, req agentapi.DBRequest) (agentapi.DBResult, error) {
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return agentapi.DBResult{}, err
	}
	if req.Server, err = c.Server(ctx, p); err != nil {
		return agentapi.DBResult{}, err
	}
	if req.Conf, err = c.appliedDBConf(ctx, p.ID); err != nil {
		return agentapi.DBResult{}, err
	}
	if !c.dbRate.allow("u:" + u.Login) {
		return agentapi.DBResult{}, errLimit("10 daqiqada köpi bilan 60 ta sörov — biroz kuting.")
	}
	release, err := c.busy.take(map[string]int{"db:u:" + u.Login: 1, "db:p:" + folder: 2})
	if err != nil {
		return agentapi.DBResult{}, errLimit("Oldingi sörov hali tugamadi — kuting.")
	}
	defer release()
	req.Folder = folder
	detail := map[string]any{"kind": req.Kind, "server": req.Server.Name, "db": req.DB}
	if req.SQL != "" {
		detail["sql"] = req.SQL
	}
	if err := c.Audit(ctx, u, folder, "db_"+req.Kind, true, detail); err != nil {
		c.Log.Error("audit", "err", err)
		return agentapi.DBResult{}, &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Audit yozilmadi — sörov bajarilmadi."}
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return c.Agent.DB(actx, req)
}

// appliedDBConf — admin qöllagan db-read.conf matni (git dagisi emas).
func (c *Core) appliedDBConf(ctx context.Context, projectID int64) (string, error) {
	applied, err := c.Q.GetDBApplied(ctx, projectID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", &Error{Status: http.StatusConflict, Code: "not_applied",
			Message: "Bu proyektda prod bazani öqiş hali yoqilmagan: admin Ma'lumot bölimida db-read.conf ni «Qöllaş» qilişi kerak."}
	case err != nil:
		return "", err
	}
	return applied.ConfText, nil
}

// Logs — prod loglar; full_pii faqat admin.
func (c *Core) Logs(ctx context.Context, u User, folder string, req agentapi.LogsRequest) (agentapi.LogsResult, error) {
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return agentapi.LogsResult{}, err
	}
	if req.FullPII && !u.IsAdmin {
		return agentapi.LogsResult{}, &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "full_pii — faqat admin uçun."}
	}
	la, err := c.Q.GetLogApplied(ctx, p.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return agentapi.LogsResult{}, &Error{Status: http.StatusConflict, Code: "not_applied",
			Message: "Bu proyekt loglari hali yoqilmagan: admin Ma'lumot bölimida log-read.conf ni «Qöllaş» qilişi kerak."}
	case err != nil:
		return agentapi.LogsResult{}, err
	}
	req.Project = la.LogProject
	if slices.Contains(req.Sources, agentapi.LogSourceGraylog) {
		if la.ConfText == "" {
			return agentapi.LogsResult{}, &Error{Status: http.StatusConflict, Code: "not_applied",
				Message: "Graylog uçun log-read.conf ni admin Ma'lumot bölimida qayta «Qöllaş» qilişi kerak."}
		}
		req.Conf = la.ConfText
	}
	if req.Server, err = c.Server(ctx, p); err != nil {
		return agentapi.LogsResult{}, err
	}
	if !c.logRate.allow("u:" + u.Login) {
		return agentapi.LogsResult{}, errLimit("10 daqiqada köpi bilan 30 ta log sörovi — biroz kuting.")
	}
	release, err := c.busy.take(map[string]int{"log:p:" + folder: 2})
	if err != nil {
		return agentapi.LogsResult{}, errLimit("Bu proyekt loglari hozir öqilyapti — kuting.")
	}
	defer release()
	req.Folder = folder
	detail := map[string]any{"server": req.Server.Name, "sources": req.Sources, "app": req.App, "since": req.Since,
		"lines": req.Lines, "grep": req.Grep, "full_pii": req.FullPII}
	if req.Conf != "" {
		detail["query"], detail["from"], detail["to"], detail["fields"], detail["group_by"] = req.Query, req.From, req.To, req.Fields, req.GroupBy
	}
	if err := c.Audit(ctx, u, folder, "logs", true, detail); err != nil {
		c.Log.Error("audit", "err", err)
		return agentapi.LogsResult{}, &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Audit yozilmadi — sörov bajarilmadi."}
	}
	actx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	return c.Agent.Logs(actx, req)
}

// window — kalit böyiça sirpanuvçi oyna.
type window struct {
	mu  sync.Mutex
	n   int
	per time.Duration
	m   map[string][]time.Time
}

func newWindow(n int, per time.Duration) *window {
	return &window{n: n, per: per, m: map[string][]time.Time{}}
}

func (w *window) allow(key string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	ts := slices.DeleteFunc(w.m[key], func(t time.Time) bool { return now.Sub(t) > w.per })
	if len(ts) >= w.n {
		w.m[key] = ts
		return false
	}
	w.m[key] = append(ts, now)
	return true
}

// counter — bir vaqtdagi işlar soni (kalit başiga çegara).
type counter struct {
	mu sync.Mutex
	m  map[string]int
}

var errBusy = errors.New("band")

func (c *counter) take(limits map[string]int) (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, max := range limits {
		if c.m[k] >= max {
			return nil, errBusy
		}
	}
	for k := range limits {
		c.m[k]++
	}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		for k := range limits {
			if c.m[k]--; c.m[k] <= 0 {
				delete(c.m, k)
			}
		}
	}, nil
}

// Allow — login urinişlari kabi boşqa çeklovlar uçun.
type Limiter = window

func NewLimiter(n int, per time.Duration) *Limiter { return newWindow(n, per) }

func (w *window) Allow(key string) bool { return w.allow(key) }
