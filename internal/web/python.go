package web

// Panel «Python işlari» (faqat admin): rejimlar, ruxsatlar, işlar, kod, töliq stdout/stderr, töxtatiş.

import (
	"net/http"
	"strconv"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/pyrun"
)

func (s *Server) routesPython(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/python/modes", s.admin(s.pythonModes))
	mux.HandleFunc("GET /api/admin/python/grants", s.admin(s.pythonGrants))
	mux.HandleFunc("POST /api/admin/python/grants", s.admin(s.pythonGrant))
	mux.HandleFunc("DELETE /api/admin/python/grants/{id}", s.admin(s.pythonRevoke))
	mux.HandleFunc("GET /api/admin/python/jobs", s.admin(s.pythonJobs))
	mux.HandleFunc("GET /api/admin/python/jobs/{id}", s.admin(s.pythonJob))
	mux.HandleFunc("GET /api/admin/python/jobs/{id}/log", s.admin(s.pythonLog))
	mux.HandleFunc("POST /api/admin/python/jobs/{id}/kill", s.admin(s.pythonKill))
}

func (s *Server) pythonModes(w http.ResponseWriter, r *http.Request, u core.User) error {
	modes := make([]map[string]any, 0, len(pyrun.Modes))
	for _, m := range pyrun.Modes {
		modes = append(modes, map[string]any{"name": m.Name, "timeout_s": int(m.Timeout.Seconds()), "memory": m.Memory,
			"cpus": m.CPUs, "max_queries": m.MaxQueries, "max_total_mb": m.MaxTotalBytes >> 20,
			"statement_s": int(m.Statement.Seconds()), "needs_grant": m.NeedsGrant})
	}
	return writeJSON(w, map[string]any{"modes": modes, "grant_hours": core.PythonGrantHours})
}

func (s *Server) pythonGrants(w http.ResponseWriter, r *http.Request, u core.User) error {
	gs, err := s.core.PythonGrants(r.Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(gs))
	for _, g := range gs {
		out = append(out, map[string]any{"id": g.ID, "folder": g.Folder, "mode": g.Mode, "created_at": ts(g.CreatedAt),
			"expires_at": ts(g.ExpiresAt), "granted_by": g.GrantedBy})
	}
	return writeJSON(w, out)
}

func (s *Server) pythonGrant(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Folder string `json:"folder"`
		Mode   string `json:"mode"`
		Hours  int    `json:"hours"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	g, err := s.core.PythonGrant(r.Context(), u, in.Folder, in.Mode, in.Hours)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"id": g.ID, "expires_at": ts(g.ExpiresAt)})
}

func (s *Server) pythonRevoke(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.core.PythonRevoke(r.Context(), u, id); err != nil {
		return err
	}
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) pythonJobs(w http.ResponseWriter, r *http.Request, u core.User) error {
	js, err := s.core.PythonJobs(r.Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(js))
	for _, j := range js {
		out = append(out, map[string]any{"id": j.ID, "folder": j.Folder, "user_login": j.Login, "mode": j.Mode, "status": j.Status,
			"exit_code": nullInt(j.ExitCode.Int32, j.ExitCode.Valid), "queries": j.Queries, "rows": j.Rows,
			"duration_ms": nullInt(j.DurationMs.Int64, j.DurationMs.Valid), "stopped_by": j.StoppedBy,
			"created_at": ts(j.CreatedAt), "finished_at": ts(j.FinishedAt)})
	}
	return writeJSON(w, out)
}

func (s *Server) pythonJob(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	j, err := s.core.PythonJobDetail(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"id": j.ID, "folder": j.Folder, "user_login": j.Login, "mode": j.Mode, "status": j.Status,
		"exit_code": nullInt(j.ExitCode.Int32, j.ExitCode.Valid), "queries": j.Queries, "rows": j.Rows,
		"duration_ms": nullInt(j.DurationMs.Int64, j.DurationMs.Valid), "stopped_by": j.StoppedBy,
		"created_at": ts(j.CreatedAt), "finished_at": ts(j.FinishedAt), "code": j.Code, "has_log": j.AgentID.Valid})
}

func (s *Server) pythonLog(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	stream := r.URL.Query().Get("stream")
	if stream != agentapi.PythonStdout && stream != agentapi.PythonStderr {
		return bad("stream: stdout yoki stderr")
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		return bad("offset yaroqsiz")
	}
	l, err := s.core.PythonLog(r.Context(), u, id, stream, offset)
	if err != nil {
		return err
	}
	return writeJSON(w, l)
}

func (s *Server) pythonKill(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.core.PythonKill(r.Context(), u, id); err != nil {
		return err
	}
	return writeJSON(w, map[string]bool{"ok": true})
}

// nullInt — NULL ustun JSON da null.
func nullInt[T int32 | int64](v T, ok bool) *T {
	if !ok {
		return nil
	}
	return &v
}
