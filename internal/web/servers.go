package web

// Serverlar (admin): qóşiş, ózgartiriş, óçiriş, host kalitini óqiş va tasdiqlaş, holat tekşiruvi, proyektga biriktiriş.
// Agent faqat tasdiqlangan host kaliti bor serverga ulanadi.

import (
	"errors"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/db"
)

var (
	errServerNotFound = &core.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Server topilmadi."}
	errScriptNotFound = &core.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Bunday skript yóq."}
	serverNamePattern = loginPattern
)

// fingerprints — saqlangan host kalitlarining SHA256 barmoq izlari (yaroqsiz qator — taşlanadi).
func fingerprints(hostKey string) []string {
	out := []string{}
	keys, err := agentapi.ParseHostKeys(hostKey)
	if err != nil {
		return out
	}
	for _, k := range keys {
		out = append(out, k.Fingerprint)
	}
	return out
}

func serverJSON(id int64, name, host string, port int32, note, hostKey string, folders []string, created pgtype.Timestamptz) map[string]any {
	fps := fingerprints(hostKey)
	if folders == nil {
		folders = []string{}
	}
	return map[string]any{"id": id, "name": name, "host": host, "port": port, "note": note, "verified": len(fps) > 0,
		"fingerprints": fps, "projects": folders, "created_at": ts(created)}
}

func (s *Server) writeServer(w http.ResponseWriter, r *http.Request, id int64) error {
	x, err := s.core.Q.GetServer(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errServerNotFound
	}
	if err != nil {
		return err
	}
	return writeJSON(w, serverJSON(x.ID, x.Name, x.Host, x.Port, x.Note, x.HostKey, x.Folders, x.CreatedAt))
}

func (s *Server) adminServers(w http.ResponseWriter, r *http.Request, u core.User) error {
	rows, err := s.core.Q.ListServers(r.Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, serverJSON(x.ID, x.Name, x.Host, x.Port, x.Note, x.HostKey, x.Folders, x.CreatedAt))
	}
	return writeJSON(w, out)
}

type serverIn struct {
	Name string `json:"name"`
	Host string `json:"host"`
	Port int    `json:"port"`
	Note string `json:"note"`
}

// readServer — nom (kichik lotin, raqam, -; 40 belgi), IPv4, port (0 — 22), izoh (500 belgi, bir qator).
func readServer(r *http.Request) (serverIn, error) {
	var in serverIn
	if err := readJSON(r, &in); err != nil {
		return in, err
	}
	in.Name, in.Host, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Host), strings.TrimSpace(in.Note)
	if in.Port == 0 {
		in.Port = 22
	}
	ip := net.ParseIP(in.Host)
	switch {
	case !serverNamePattern.MatchString(in.Name) || len(in.Name) > 40:
		return in, bad("Nom: kichik lotin harf, raqam va -, 40 belgigaça.")
	case ip == nil || ip.To4() == nil || strings.Contains(in.Host, ":"):
		return in, bad("Manzil — IPv4 (masalan 203.0.113.7).")
	case in.Port < 1 || in.Port > 65535:
		return in, bad("SSH port 1..65535.")
	case utf8.RuneCountInString(in.Note) > 500 || strings.ContainsFunc(in.Note, func(r rune) bool { return r < 0x20 }):
		return in, bad("Izoh — bir qator, 500 belgigaça.")
	}
	in.Host = ip.To4().String()
	return in, nil
}

func serverConflict(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return bad("Bu nom yoki manzil (IP va port) boşqa serverda band.")
	}
	return err
}

func (s *Server) adminCreateServer(w http.ResponseWriter, r *http.Request, u core.User) error {
	in, err := readServer(r)
	if err != nil {
		return err
	}
	id, err := s.core.Q.CreateServer(r.Context(), db.CreateServerParams{Name: in.Name, Host: in.Host, Port: int32(in.Port), Note: in.Note})
	if err != nil {
		return serverConflict(err)
	}
	_ = s.core.Audit(r.Context(), u, "", "server_create", true, map[string]any{"id": id, "name": in.Name, "host": in.Host, "port": in.Port})
	return s.writeServer(w, r, id)
}

// adminUpdateServer — tóliq yangilaş. IP yoki port ózgarsa: host kaliti óçadi (qayta tasdiqlaş) va şu serverdagi
// proyektlarning qóllangan db-read/log-read lari óçadi (yangi serverda qayta «Qóllaş»).
func (s *Server) adminUpdateServer(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	in, err := readServer(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	tx, err := s.core.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.core.Q.WithTx(tx)
	moved, err := q.UpdateServer(ctx, db.UpdateServerParams{ID: id, Name: in.Name, Host: in.Host, Port: int32(in.Port), Note: in.Note})
	if errors.Is(err, pgx.ErrNoRows) {
		return errServerNotFound
	}
	if err != nil {
		return serverConflict(err)
	}
	if moved {
		sid := pgtype.Int8{Int64: id, Valid: true}
		if err := q.DeleteServerDBApplied(ctx, sid); err != nil {
			return err
		}
		if err := q.DeleteServerLogApplied(ctx, sid); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_ = s.core.Audit(ctx, u, "", "server_update", true, map[string]any{"id": id, "name": in.Name, "host": in.Host, "port": in.Port, "moved": moved})
	return s.writeServer(w, r, id)
}

func (s *Server) adminDeleteServer(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inUse := &core.Error{Status: http.StatusConflict, Code: "in_use", Message: "Serverga proyektlar biriktirilgan — avval ularni boşqa serverga ótkazing yoki ajrating."}
	x, err := s.core.Q.GetServer(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errServerNotFound
	}
	if err != nil {
		return err
	}
	if len(x.Folders) > 0 {
		return inUse
	}
	n, err := s.core.Q.DeleteServer(r.Context(), id)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return inUse
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return errServerNotFound
	}
	_ = s.core.Audit(r.Context(), u, "", "server_delete", true, map[string]any{"id": id, "name": x.Name})
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) scanServer(r *http.Request, id int64) (agentapi.ScanResult, error) {
	x, err := s.core.Q.GetServerByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentapi.ScanResult{}, errServerNotFound
	}
	if err != nil {
		return agentapi.ScanResult{}, err
	}
	return s.core.Agent.Scan(r.Context(), agentapi.ScanRequest{Host: x.Host, Port: int(x.Port)})
}

// adminScanServer — serverning hozirgi host kalitlari (admin barmoq izini serverdagi `ssh-keygen -lf` bilan solişturadi).
func (s *Server) adminScanServer(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	res, err := s.scanServer(r, id)
	if err != nil {
		return err
	}
	keys := make([]map[string]string, 0, len(res.Keys))
	for _, k := range res.Keys {
		keys = append(keys, map[string]string{"type": k.Type, "fingerprint": k.Fingerprint})
	}
	return writeJSON(w, map[string]any{"keys": keys, "via": res.Via})
}

// adminTrustServer — admin tanlagan barmoq izlari: server qayta óqiladi, faqat mos kelgan kalitlar saqlanadi (orada
// kalit ózgargan bólsa — 409 changed).
func (s *Server) adminTrustServer(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Fingerprints []string `json:"fingerprints"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if len(in.Fingerprints) == 0 {
		return bad("Kamida bitta barmoq izini tanlang.")
	}
	res, err := s.scanServer(r, id)
	if err != nil {
		return err
	}
	var lines, trusted []string
	for _, k := range res.Keys {
		if slices.Contains(in.Fingerprints, k.Fingerprint) {
			lines = append(lines, k.Type+" "+k.Key)
			trusted = append(trusted, k.Fingerprint)
		}
	}
	if len(lines) == 0 {
		_ = s.core.Audit(r.Context(), u, "", "server_trust", false, map[string]any{"id": id, "fingerprints": in.Fingerprints})
		return &core.Error{Status: http.StatusConflict, Code: "changed", Message: "Serverning host kaliti orada ózgardi — qayta «Tekşiriş» qiling va barmoq izini solişturing."}
	}
	if err := s.core.Q.SetServerHostKey(r.Context(), db.SetServerHostKeyParams{ID: id, HostKey: strings.Join(lines, "\n")}); err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, "", "server_trust", true, map[string]any{"id": id, "fingerprints": trusted})
	return s.writeServer(w, r, id)
}

// adminCheckServer — serverda qisqa holat (faqat óqiş).
func (s *Server) adminCheckServer(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := s.core.Q.GetServerByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errServerNotFound
	}
	if err != nil {
		return err
	}
	ctx := r.Context()
	res, err := s.core.Agent.Check(ctx, agentapi.ServerRequest{Server: agentapi.Server{Name: x.Name, Host: x.Host, Port: int(x.Port), HostKey: x.HostKey}})
	_ = s.core.Audit(ctx, u, "", "server_check", err == nil && res.OK, map[string]any{"id": id, "name": x.Name})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"ok": res.OK, "output": res.Output})
}

// adminSetProjectServer — proyektga server (null — ajratiş). Ózgarsa qóllangan db-read/log-read óçadi.
func (s *Server) adminSetProjectServer(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder := r.PathValue("folder")
	var in struct {
		ServerID *int64 `json:"server_id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	p, err := s.core.Project(ctx, u, folder)
	if err != nil {
		return err
	}
	sid := pgtype.Int8{}
	if in.ServerID != nil {
		if _, err := s.core.Q.GetServerByID(ctx, *in.ServerID); errors.Is(err, pgx.ErrNoRows) {
			return bad("Server topilmadi.")
		} else if err != nil {
			return err
		}
		sid = pgtype.Int8{Int64: *in.ServerID, Valid: true}
	}
	if sid != p.ServerID {
		tx, err := s.core.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		q := s.core.Q.WithTx(tx)
		if err := q.UpdateProjectServer(ctx, db.UpdateProjectServerParams{ID: p.ID, ServerID: sid}); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23503" {
				return bad("Server topilmadi.")
			}
			return err
		}
		if err := q.DeleteProjectDBApplied(ctx, p.ID); err != nil {
			return err
		}
		if err := q.DeleteProjectLogApplied(ctx, p.ID); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	_ = s.core.Audit(ctx, u, folder, "project_server", true, map[string]any{"server_id": in.ServerID})
	return writeJSON(w, map[string]bool{"ok": true})
}

// projectServers — papka → {id, name} (ro'yxatlar uçun).
func (s *Server) projectServers(r *http.Request) (map[string]map[string]any, error) {
	rows, err := s.core.Q.ListProjectServers(r.Context())
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]any, len(rows))
	for _, x := range rows {
		out[x.Folder] = map[string]any{"id": x.ID, "name": x.Name}
	}
	return out, nil
}

const (
	scriptsInstallCmd = "install -d -m 755 ~/.config/slens/scripts && install -m 644 ~/projects/shranet-lens/lens-backend/internal/agent/remote/*.sh ~/.config/slens/scripts/"
	scriptsReviewCmd  = "diff -ru ~/.config/slens/scripts ~/projects/shranet-lens/lens-backend/internal/agent/remote"
)

// scriptsBlock — «Tizim holati»: skriptlar papkasi va owner buyruqlari (agent işlamasa — nil).
func scriptsBlock(sc agentapi.Scripts) map[string]any {
	files := sc.Files
	if files == nil {
		files = []agentapi.ScriptFile{}
	}
	return map[string]any{"dir": sc.Dir, "files": files, "install_cmd": scriptsInstallCmd, "review_cmd": scriptsReviewCmd}
}

// adminScripts — skriptlarni kórib çiqiş ró'yxati (diff siz; fayl sahifasi — adminScript).
func (s *Server) adminScripts(w http.ResponseWriter, r *http.Request, u core.User) error {
	sc, err := s.core.Agent.Scripts(r.Context())
	if err != nil {
		return err
	}
	files := make([]map[string]string, 0, len(sc.Files))
	for _, f := range sc.Files {
		files = append(files, map[string]string{"name": f.Name, "role": f.Role, "status": f.Status})
	}
	return writeJSON(w, map[string]any{"dir": sc.Dir, "files": files, "install_cmd": scriptsInstallCmd, "review_cmd": scriptsReviewCmd})
}

var scriptNameRE = regexp.MustCompile(`^[a-z0-9_]+\.sh$`)

// adminScript — bitta fayl: órnatilgan, namuna va farq (agent obyekti óz holicha).
func (s *Server) adminScript(w http.ResponseWriter, r *http.Request, u core.User) error {
	name := r.PathValue("name")
	if !scriptNameRE.MatchString(name) {
		return errScriptNotFound
	}
	d, err := s.core.Agent.Script(r.Context(), name)
	var af *agentapi.Failure
	if errors.As(err, &af) && af.Code == agentapi.CodeNotFound {
		return errScriptNotFound
	}
	if err != nil {
		return err
	}
	return writeJSON(w, d)
}
