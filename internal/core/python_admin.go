package core

// Panel «Python işlari» (faqat admin): rejimlar, ruxsatlar (proyekt + rejim + muddat), işlar röyxati, kod va töliq log.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/db"
	"github.com/shranet/lens-backend/internal/pyrun"
)

// PythonGrantHours — ruxsat muddatlari (soat): 1 soat, 1 kun, 1 hafta, 30 kun.
var PythonGrantHours = []int{1, 24, 7 * 24, 30 * 24}

// pyJobsLimit — paneldagi röyxat (jadval 1 haftalik).
const pyJobsLimit = 200

// PythonGrants — amaldagi ruxsatlar.
func (c *Core) PythonGrants(ctx context.Context) ([]db.ListPythonGrantsRow, error) {
	return c.Q.ListPythonGrants(ctx)
}

// PythonGrant — proyektga rejim ruxsati (şu rejimdagi oldingi ruxsat öçadi).
func (c *Core) PythonGrant(ctx context.Context, u User, folder, modeName string, hours int) (db.CreatePythonGrantRow, error) {
	mode, ok := pyrun.FindMode(modeName)
	if !ok || !mode.NeedsGrant {
		return db.CreatePythonGrantRow{}, &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "Rejim nomaʼlum yoki ruxsat kerak emas."}
	}
	if !slices.Contains(PythonGrantHours, hours) {
		return db.CreatePythonGrantRow{}, &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "Muddat yaroqsiz."}
	}
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return db.CreatePythonGrantRow{}, err
	}
	by := pgtype.Int8{Int64: u.ID, Valid: true}
	var g db.CreatePythonGrantRow
	err = pgx.BeginFunc(ctx, c.Pool, func(tx pgx.Tx) error {
		q := c.Q.WithTx(tx)
		if err := q.RevokePythonGrantsFor(ctx, db.RevokePythonGrantsForParams{ProjectID: p.ID, Mode: mode.Name, RevokedBy: by}); err != nil {
			return err
		}
		g, err = q.CreatePythonGrant(ctx, db.CreatePythonGrantParams{ProjectID: p.ID, Mode: mode.Name, GrantedBy: by, Hours: int32(hours)})
		if err != nil {
			return err
		}
		return q.InsertAudit(ctx, auditParams(u, folder, "python_grant", map[string]any{"mode": mode.Name, "hours": hours}))
	})
	return g, err
}

// PythonRevoke — ruxsatni öçiriş; şu ruxsat bilan yurayotgan işlarni kuzatuvçi darhol töxtatadi.
func (c *Core) PythonRevoke(ctx context.Context, u User, id int64) error {
	return pgx.BeginFunc(ctx, c.Pool, func(tx pgx.Tx) error {
		q := c.Q.WithTx(tx)
		r, err := q.RevokePythonGrant(ctx, db.RevokePythonGrantParams{ID: id, RevokedBy: pgtype.Int8{Int64: u.ID, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Ruxsat topilmadi yoki allaqaçon öçirilgan."}
		}
		if err != nil {
			return err
		}
		return q.InsertAudit(ctx, auditParams(u, r.Folder, "python_revoke", map[string]any{"mode": r.Mode, "grant": id}))
	})
}

// PythonJobs — oxirgi işlar.
func (c *Core) PythonJobs(ctx context.Context) ([]db.ListPythonJobsRow, error) {
	return c.Q.ListPythonJobs(ctx, pyJobsLimit)
}

// PythonJobDetail — bitta iş (kod bilan).
func (c *Core) PythonJobDetail(ctx context.Context, id int64) (db.GetPythonJobRow, error) {
	r, err := c.Q.GetPythonJob(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrPythonNotFound
	}
	return r, err
}

// PythonLog — töliq stdout/stderr bölagi agentdan; birinçi bölak auditga yoziladi (prod maʼlumot körildi).
func (c *Core) PythonLog(ctx context.Context, u User, id int64, stream string, offset int64) (agentapi.PythonLog, error) {
	r, err := c.PythonJobDetail(ctx, id)
	if err != nil {
		return agentapi.PythonLog{}, err
	}
	if !r.AgentID.Valid {
		return agentapi.PythonLog{Running: r.Status == PythonRunning}, nil
	}
	if offset == 0 {
		if err := c.Audit(ctx, u, r.Folder, "python_log", true, map[string]any{"id": id, "stream": stream}); err != nil {
			c.Log.Error("audit", "err", err)
			return agentapi.PythonLog{}, &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Audit yozilmadi — log körsatilmadi."}
		}
	}
	actx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return c.Agent.PythonLog(actx, agentapi.PythonLogRequest{ID: r.AgentID.String, Stream: stream, Offset: offset})
}

// PythonModes — userga hozir oçiq rejimlar va ruxsat muddati (MCP projects): standart — doim, qolgani — admin va
// amaldagi ruxsat bölsa.
func (c *Core) PythonModes(ctx context.Context, u User, p db.Project) ([]PythonModeGrant, error) {
	out := []PythonModeGrant{{Mode: pyrun.Standard}}
	if !u.IsAdmin {
		return out, nil
	}
	for _, m := range pyrun.Modes {
		if !m.NeedsGrant {
			continue
		}
		g, err := c.Q.ActivePythonGrant(ctx, db.ActivePythonGrantParams{ProjectID: p.ID, Mode: m.Name})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		until := g.ExpiresAt.Time
		out = append(out, PythonModeGrant{Mode: m.Name, Until: &until})
	}
	return out, nil
}

// PythonModeGrant — oçiq rejim (Until — ruxsat tugaydigan vaqt; standartda yöq).
type PythonModeGrant struct {
	Mode  string     `json:"mode"`
	Until *time.Time `json:"until,omitempty"`
}
