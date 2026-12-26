// Package web — panel API (/api) va MCP (/mcp) HTTP serveri.
package web

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/db"
)

const (
	cookieName = "slens_session"
	sessionTTL = 14 * 24 * time.Hour
	maxBody    = 256 << 10
)

// Server — panel API.
type Server struct {
	core      *core.Core
	log       *slog.Logger
	loginIP   *core.Limiter
	loginName *core.Limiter
	oauthReg  *core.Limiter
	shareIP   *core.Limiter
}

func New(c *core.Core, log *slog.Logger, mcp http.Handler) http.Handler {
	s := &Server{core: c, log: log, loginIP: core.NewLimiter(30, 10*time.Minute), loginName: core.NewLimiter(10, 10*time.Minute),
		oauthReg: core.NewLimiter(20, time.Hour), shareIP: core.NewLimiter(60, 10*time.Minute)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.user(s.logout))
	mux.HandleFunc("GET /api/me", s.user(s.me))
	mux.HandleFunc("PUT /api/me/password", s.user(s.changePassword))
	mux.HandleFunc("GET /api/me/ssh-keys", s.user(s.listKeys))
	mux.HandleFunc("POST /api/me/ssh-keys", s.user(s.addKey))
	mux.HandleFunc("DELETE /api/me/ssh-keys/{id}", s.user(s.deleteKey))
	mux.HandleFunc("GET /api/me/tokens", s.user(s.listTokens))
	mux.HandleFunc("DELETE /api/me/tokens/{id}", s.user(s.revokeToken))

	mux.HandleFunc("GET /api/projects", s.user(s.projects))
	mux.HandleFunc("GET /api/projects/{folder}", s.user(s.project))
	mux.HandleFunc("GET /api/projects/{folder}/db", s.user(s.dbList))
	mux.HandleFunc("GET /api/projects/{folder}/db/schema", s.user(s.dbSchema))
	mux.HandleFunc("POST /api/projects/{folder}/db/query", s.user(s.dbQuery))
	mux.HandleFunc("POST /api/projects/{folder}/db/apply", s.admin(s.dbApply))
	mux.HandleFunc("POST /api/projects/{folder}/logs", s.user(s.logs))
	mux.HandleFunc("POST /api/projects/{folder}/logs/apply", s.admin(s.logsApply))
	mux.HandleFunc("GET /api/projects/{folder}/dev", s.user(s.devStatus))
	mux.HandleFunc("POST /api/projects/{folder}/dev/{action}", s.user(s.devAction))

	mux.HandleFunc("GET /api/admin/users", s.admin(s.adminUsers))
	mux.HandleFunc("POST /api/admin/users", s.admin(s.adminCreateUser))
	mux.HandleFunc("PATCH /api/admin/users/{id}", s.admin(s.adminUpdateUser))
	mux.HandleFunc("PUT /api/admin/users/{id}/projects", s.admin(s.adminSetUserProjects))
	mux.HandleFunc("GET /api/admin/projects/scan", s.admin(s.adminScan))
	mux.HandleFunc("GET /api/admin/projects", s.admin(s.adminScan))
	mux.HandleFunc("PUT /api/admin/projects/{folder}/server", s.admin(s.adminSetProjectServer))
	mux.HandleFunc("GET /api/admin/servers", s.admin(s.adminServers))
	mux.HandleFunc("POST /api/admin/servers", s.admin(s.adminCreateServer))
	mux.HandleFunc("PATCH /api/admin/servers/{id}", s.admin(s.adminUpdateServer))
	mux.HandleFunc("DELETE /api/admin/servers/{id}", s.admin(s.adminDeleteServer))
	mux.HandleFunc("POST /api/admin/servers/{id}/scan", s.admin(s.adminScanServer))
	mux.HandleFunc("POST /api/admin/servers/{id}/trust", s.admin(s.adminTrustServer))
	mux.HandleFunc("POST /api/admin/servers/{id}/check", s.admin(s.adminCheckServer))
	mux.HandleFunc("POST /api/admin/projects", s.admin(s.adminAddProjects))
	mux.HandleFunc("DELETE /api/admin/projects/{folder}", s.admin(s.adminDeleteProject))
	mux.HandleFunc("GET /api/admin/projects/{folder}/members", s.admin(s.adminMembers))
	mux.HandleFunc("PUT /api/admin/projects/{folder}/members", s.admin(s.adminSetMembers))
	mux.HandleFunc("GET /api/admin/dev", s.admin(s.adminDev))
	mux.HandleFunc("GET /api/admin/status", s.admin(s.adminStatus))
	mux.HandleFunc("GET /api/admin/scripts", s.admin(s.adminScripts))
	mux.HandleFunc("GET /api/admin/scripts/{name}", s.admin(s.adminScript))
	mux.HandleFunc("GET /api/admin/audit", s.admin(s.adminAudit))
	s.routesFiles(mux)
	s.routesGit(mux)
	s.routesPython(mux)
	s.routesOAuth(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok") })
	if mcp != nil {
		mux.Handle("/mcp", mcp)
		mux.Handle("/mcp/", mcp)
	}
	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, u core.User) error

// user — sessiya cookie si; özgartiradigan sörovlarda JSON va Origin tekşiruvi (CSRF).
func (s *Server) user(h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && !sameOrigin(r) {
			writeErr(w, http.StatusForbidden, "csrf", "Sörov boşqa saytdan keldi.")
			return
		}
		c, err := r.Cookie(cookieName)
		if err != nil || c.Value == "" {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "Kiriş kerak.")
			return
		}
		row, err := s.core.Q.GetSessionUser(r.Context(), core.HashToken(c.Value))
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				s.log.Error("session", "err", err)
			}
			writeErr(w, http.StatusUnauthorized, "unauthorized", "Kiriş kerak.")
			return
		}
		u := core.User{ID: row.ID, Login: row.Login, Name: row.Name, IsAdmin: row.IsAdmin, Via: "web"}
		if err := h(w, r, u); err != nil {
			s.fail(w, err)
		}
	}
}

func (s *Server) admin(h handlerFunc) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, u core.User) error {
		if !u.IsAdmin {
			return core.ErrForbidden
		}
		return h(w, r, u)
	})
}

// sameOrigin — Origin bölsa Host bilan bir xil; Content-Type JSON (DELETE da tana yöq; fayl bölagi — octet-stream).
func sameOrigin(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		host := strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://")
		if host != r.Host {
			return false
		}
	}
	if r.Method == http.MethodDelete {
		return true
	}
	ct := r.Header.Get("Content-Type")
	// Fayl bölagi: maxsus header ni boşqa sayt CORS siz yubora olmaydi.
	if ct == "application/octet-stream" && r.Header.Get("X-Slens-Upload") == "1" {
		return true
	}
	return strings.HasPrefix(ct, "application/json")
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	var ce *core.Error
	var af *agentapi.Failure
	switch {
	case errors.As(err, &ce):
		writeErr(w, ce.Status, ce.Code, ce.Message)
	case errors.As(err, &af) && af.Code == agentapi.CodeAgentDown:
		s.log.Warn("agent", "err", af.Message)
		writeErr(w, http.StatusServiceUnavailable, af.Code, af.Message)
	case errors.As(err, &af):
		writeErr(w, http.StatusUnprocessableEntity, af.Code, af.Message)
	case errors.Is(err, pgx.ErrNoRows):
		writeErr(w, http.StatusNotFound, "not_found", "Topilmadi.")
	default:
		s.log.Error("api", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Içki xato.")
	}
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

func bad(msg string) error {
	return &core.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: msg}
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return bad("Sörov yaroqsiz: " + err.Error())
	}
	return nil
}

// clientIP — web (caddy) qöygan X-Real-IP (backend porti taşqariga oçilmagan, faqat web orqali keladi).
func clientIP(r *http.Request) string {
	if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
		return ip.String()
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// login — parol; IP va login böyiça çeklov.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "csrf", "Sörov boşqa saytdan keldi.")
		return
	}
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	in.Login = strings.ToLower(strings.TrimSpace(in.Login))
	if !s.loginIP.Allow(clientIP(r)) || !s.loginName.Allow(in.Login) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "Juda köp urinişlar — 10 daqiqadan keyin.")
		return
	}
	row, err := s.core.Q.GetUserByLogin(r.Context(), in.Login)
	if err != nil {
		core.CheckDummy(in.Password)
		writeErr(w, http.StatusUnauthorized, "bad_credentials", "Login yoki parol notöğri.")
		return
	}
	if !core.CheckPassword(row.PasswordHash, in.Password) || row.BlockedAt.Valid {
		writeErr(w, http.StatusUnauthorized, "bad_credentials", "Login yoki parol notöğri.")
		return
	}
	token, hash, err := core.NewToken("")
	if err != nil {
		s.fail(w, err)
		return
	}
	exp := time.Now().Add(sessionTTL)
	if err := s.core.Q.CreateSession(r.Context(), db.CreateSessionParams{TokenHash: hash, UserID: row.ID, ExpiresAt: tsz(exp)}); err != nil {
		s.fail(w, err)
		return
	}
	_ = s.core.Q.DeleteExpiredSessions(r.Context())
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", Expires: exp, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.Header.Get("X-Forwarded-Proto") == "https"})
	u := core.User{ID: row.ID, Login: row.Login, Via: "web"}
	_ = s.core.Audit(r.Context(), u, "", "login", true, map[string]any{"ip": clientIP(r)})
	_ = writeJSON(w, meJSON(row.ID, row.Login, row.Name, row.IsAdmin))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, u core.User) error {
	if c, err := r.Cookie(cookieName); err == nil {
		_ = s.core.Q.DeleteSession(r.Context(), core.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return writeJSON(w, map[string]bool{"ok": true})
}

func meJSON(id int64, login, name string, admin bool) map[string]any {
	return map[string]any{"id": id, "login": login, "name": name, "is_admin": admin}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, u core.User) error {
	return writeJSON(w, meJSON(u.ID, u.Login, u.Name, u.IsAdmin))
}
