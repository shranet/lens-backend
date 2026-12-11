package web

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/ssh"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/db"
)

var loginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

func tsz(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func ts(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, bad("id yaroqsiz")
	}
	return id, nil
}

// --- profil ---

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	row, err := s.core.Q.GetUser(r.Context(), u.ID)
	if err != nil {
		return err
	}
	if !core.CheckPassword(row.PasswordHash, in.Old) {
		return bad("Joriy parol notóǵri.")
	}
	if err := core.ValidatePassword(in.New); err != nil {
		return bad(err.Error())
	}
	hash, err := core.HashPassword(in.New)
	if err != nil {
		return err
	}
	if err := s.core.Q.UpdateUserPassword(r.Context(), db.UpdateUserPasswordParams{ID: u.ID, PasswordHash: hash}); err != nil {
		return err
	}
	if c, err := r.Cookie(cookieName); err == nil {
		_ = s.core.Q.DeleteOtherSessions(r.Context(), db.DeleteOtherSessionsParams{UserID: u.ID, TokenHash: core.HashToken(c.Value)})
	}
	_ = s.core.Audit(r.Context(), u, "", "password_change", true, nil)
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request, u core.User) error {
	keys, err := s.core.Q.ListSSHKeys(r.Context(), u.ID)
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, map[string]any{"id": k.ID, "fingerprint": k.Fingerprint, "comment": k.Comment, "created_at": ts(k.CreatedAt)})
	}
	return writeJSON(w, out)
}

// addKey — bitta OpenSSH oçiq kalit (maxfiy kalit, variant va bir neça qator — rad).
func (s *Server) addKey(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	line := strings.TrimSpace(in.Key)
	if strings.Contains(line, "PRIVATE KEY") {
		return bad("Bu maxfiy kalit! Faqat .pub (oçiq kalit) ni qóying.")
	}
	if strings.ContainsAny(line, "\r\n") || len(line) > 16384 {
		return bad("Bitta qator — bitta oçiq kalit.")
	}
	pub, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || len(rest) > 0 {
		return bad("Oçiq kalit yaroqsiz (ssh-ed25519 AAAA… kórinişida, variantsiz).")
	}
	switch pub.Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoRSA, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
		ssh.KeyAlgoSKED25519, ssh.KeyAlgoSKECDSA256:
	default:
		return bad("Bu kalit turi qóllab-quvvatlanmaydi.")
	}
	comment = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, comment)
	if utf8.RuneCountInString(comment) > 100 {
		comment = string([]rune(comment)[:100])
	}
	norm := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		norm += " " + comment
	}
	id, err := s.core.Q.CreateSSHKey(r.Context(), db.CreateSSHKeyParams{UserID: u.ID, PublicKey: norm,
		Fingerprint: ssh.FingerprintSHA256(pub), Comment: comment})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return bad("Bu kalit allaqaçon qóşilgan.")
	}
	if err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, "", "ssh_key_add", true, map[string]any{"fingerprint": ssh.FingerprintSHA256(pub)})
	return writeJSON(w, map[string]any{"id": id})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	n, err := s.core.Q.DeleteSSHKey(r.Context(), db.DeleteSSHKeyParams{ID: id, UserID: u.ID})
	if err != nil {
		return err
	}
	if n == 0 {
		return &core.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Kalit topilmadi."}
	}
	_ = s.core.Audit(r.Context(), u, "", "ssh_key_delete", true, map[string]any{"id": id})
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request, u core.User) error {
	rows, err := s.core.Q.ListTokens(r.Context(), u.ID)
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, t := range rows {
		out = append(out, map[string]any{"id": t.ID, "name": t.Name, "prefix": t.Prefix,
			"created_at": ts(t.CreatedAt), "last_used_at": ts(t.LastUsedAt), "oauth": t.Oauth})
	}
	return writeJSON(w, out)
}

// TokenPrefix — MCP tokenlari boşi (qaysi tizimniki ekani kórinsin).
const TokenPrefix = "slens_"

func (s *Server) createToken(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 60 {
		return bad("Nom 1..60 belgi.")
	}
	token, hash, err := core.NewToken(TokenPrefix)
	if err != nil {
		return err
	}
	id, err := s.core.Q.CreateToken(r.Context(), db.CreateTokenParams{UserID: u.ID, Name: in.Name, Prefix: token[:len(TokenPrefix)+4], TokenHash: hash})
	if err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, "", "token_create", true, map[string]any{"id": id, "name": in.Name})
	return writeJSON(w, map[string]any{"id": id, "token": token})
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	n, err := s.core.Q.RevokeToken(r.Context(), db.RevokeTokenParams{ID: id, UserID: u.ID})
	if err != nil {
		return err
	}
	if n == 0 {
		return &core.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Token topilmadi."}
	}
	_ = s.core.Audit(r.Context(), u, "", "token_revoke", true, map[string]any{"id": id})
	return writeJSON(w, map[string]bool{"ok": true})
}

// --- proyektlar ---

func (s *Server) projects(w http.ResponseWriter, r *http.Request, u core.User) error {
	ps, err := s.core.Projects(r.Context(), u)
	if err != nil {
		return err
	}
	servers, err := s.projectServers(r)
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(ps))
	for _, p := range ps {
		var srv any
		if x, ok := servers[p.Folder]; ok {
			srv = x
		}
		out = append(out, map[string]any{"folder": p.Folder, "server": srv})
	}
	return writeJSON(w, out)
}

func (s *Server) project(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder := r.PathValue("folder")
	p, err := s.core.Project(r.Context(), u, folder)
	if err != nil {
		return err
	}
	info, err := s.core.Agent.Info(r.Context(), folder)
	if err != nil {
		return err
	}
	var server any
	if p.ServerID.Valid {
		x, err := s.core.Q.GetServerByID(r.Context(), p.ServerID.Int64)
		if err != nil {
			return err
		}
		server = map[string]any{"id": x.ID, "name": x.Name, "host": x.Host, "port": x.Port, "verified": len(fingerprints(x.HostKey)) > 0}
	}
	dbConf := map[string]any{"present": info.DBConf.Present, "sha": info.DBConf.SHA, "error": info.DBConf.Error,
		"text": info.DBConf.Text, "path": info.DBConf.Path, "applied_sha": nil, "applied_at": nil}
	switch da, err := s.core.Q.GetDBApplied(r.Context(), p.ID); {
	case err == nil:
		dbConf["applied_sha"], dbConf["applied_at"] = da.ConfSha, ts(da.AppliedAt)
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	logConf := map[string]any{"present": info.LogConf.Present, "project": info.LogProject, "error": info.LogConf.Error,
		"sha": info.LogConf.SHA, "text": info.LogConf.Text, "path": info.LogConf.Path,
		"applied_project": nil, "applied_sha": nil, "applied_at": nil}
	switch la, err := s.core.Q.GetLogApplied(r.Context(), p.ID); {
	case err == nil:
		logConf["applied_project"], logConf["applied_sha"], logConf["applied_at"] = la.LogProject, la.ConfSha, ts(la.AppliedAt)
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	repos := info.Repos
	if repos == nil {
		repos = []string{}
	}
	dbs := info.DBs
	if dbs == nil {
		dbs = []string{}
	}
	dbConf["dbs"] = dbs
	out := map[string]any{
		"folder":    folder,
		"docs_repo": info.DocsRepo,
		"repos":     repos,
		"server":    server,
		"db_conf":   dbConf,
		"log_conf":  logConf,
		"devbox":    map[string]any{"present": info.Devbox.Present, "error": info.Devbox.Error},
	}
	if u.IsAdmin {
		members, err := s.core.Q.ListMembers(r.Context(), p.ID)
		if err != nil {
			return err
		}
		ms := make([]map[string]any, 0, len(members))
		for _, m := range members {
			ms = append(ms, map[string]any{"id": m.ID, "login": m.Login, "name": m.Name})
		}
		out["members"] = ms
	}
	return writeJSON(w, out)
}

func (s *Server) dbList(w http.ResponseWriter, r *http.Request, u core.User) error {
	res, err := s.core.DB(r.Context(), u, r.PathValue("folder"), agentapi.DBRequest{Kind: agentapi.DBKindList})
	if err != nil {
		return err
	}
	dbs := res.Databases
	if dbs == nil {
		dbs = []string{}
	}
	return writeJSON(w, map[string]any{"databases": dbs})
}

func (s *Server) dbSchema(w http.ResponseWriter, r *http.Request, u core.User) error {
	q := r.URL.Query()
	res, err := s.core.DB(r.Context(), u, r.PathValue("folder"), agentapi.DBRequest{Kind: agentapi.DBKindSchema, DB: q.Get("db")})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"columns": res.Columns, "rows": res.Rows, "truncated": res.Truncated})
}

func (s *Server) dbQuery(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		DB  string `json:"db"`
		SQL string `json:"sql"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	res, err := s.core.DB(r.Context(), u, r.PathValue("folder"), agentapi.DBRequest{Kind: agentapi.DBKindQuery, DB: in.DB, SQL: in.SQL})
	if err != nil {
		return err
	}
	return writeJSON(w, res)
}

// dbApply — admin: proyekt serverida ruxsatlarni órnatiş (şu serverdagi boşqa proyektlarning qóllangan qoidalari
// bilan birga). sha — admin kórgan git dagi db-read.conf; agent HEAD bilan soliştiradi.
func (s *Server) dbApply(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder := r.PathValue("folder")
	var in struct {
		SHA string `json:"sha"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	p, err := s.core.Project(ctx, u, folder)
	if err != nil {
		return err
	}
	server, err := s.core.Server(ctx, p)
	if err != nil {
		return err
	}
	rows, err := s.core.Q.ListServerDBApplied(ctx, db.ListServerDBAppliedParams{ServerID: p.ServerID, ExceptID: p.ID})
	if err != nil {
		return err
	}
	others := make([]agentapi.AppliedConf, 0, len(rows))
	for _, o := range rows {
		others = append(others, agentapi.AppliedConf{Folder: o.Folder, Text: o.ConfText})
	}
	res, err := s.core.Agent.Apply(ctx, agentapi.ApplyRequest{Server: server, Folder: folder, SHA: in.SHA, Others: others})
	if err != nil {
		_ = s.core.Audit(ctx, u, folder, "db_apply", false, map[string]any{"server": server.Name, "sha": in.SHA, "error": err.Error()})
		var af *agentapi.Failure
		if errors.As(err, &af) && af.Code == agentapi.CodeChanged {
			return &core.Error{Status: http.StatusConflict, Code: af.Code, Message: af.Message}
		}
		return err
	}
	_ = s.core.Audit(ctx, u, folder, "db_apply", res.OK, map[string]any{"server": server.Name, "sha": res.SHA})
	if res.OK {
		if err := s.core.Q.SetDBApplied(ctx, db.SetDBAppliedParams{ProjectID: p.ID, ConfSha: res.SHA, ConfText: res.Text,
			AppliedBy: pgtype.Int8{Int64: u.ID, Valid: true}}); err != nil {
			return err
		}
	}
	return writeJSON(w, map[string]any{"ok": res.OK, "output": res.Output})
}

// logsApply — admin: git dagi log-read.conf ni tasdiqlaydi; loglar şundan keyin faqat şu project nomi bilan óqiladi.
func (s *Server) logsApply(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder := r.PathValue("folder")
	var in struct {
		SHA string `json:"sha"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	p, err := s.core.Project(r.Context(), u, folder)
	if err != nil {
		return err
	}
	info, err := s.core.Agent.Info(r.Context(), folder)
	if err != nil {
		return err
	}
	switch {
	case !info.LogConf.Present:
		return bad("log-read.conf docs repoda commit qilinmagan.")
	case info.LogConf.Error != "":
		return bad("log-read.conf xato: " + info.LogConf.Error)
	case in.SHA != info.LogConf.SHA:
		// Admin kórgan matn bilan qóllanadigan matn bir xil bólsin (orada AI commit qilgan bólsa — qayta kórsin).
		return &core.Error{Status: http.StatusConflict, Code: "changed", Message: "log-read.conf orada ózgardi — sahifani yangilab, qayta kóring."}
	}
	if err := s.core.Q.SetLogApplied(r.Context(), db.SetLogAppliedParams{ProjectID: p.ID, LogProject: info.LogProject,
		ConfSha: info.LogConf.SHA, AppliedBy: pgtype.Int8{Int64: u.ID, Valid: true}}); err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, folder, "logs_apply", true, map[string]any{"project": info.LogProject, "sha": info.LogConf.SHA})
	return writeJSON(w, map[string]any{"ok": true, "project": info.LogProject})
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Sources []string `json:"sources"`
		App     string   `json:"app"`
		Since   string   `json:"since"`
		Lines   int      `json:"lines"`
		Grep    string   `json:"grep"`
		FullPII bool     `json:"full_pii"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	res, err := s.core.Logs(r.Context(), u, r.PathValue("folder"), agentapi.LogsRequest{Sources: in.Sources, App: in.App,
		Since: in.Since, Lines: in.Lines, Grep: in.Grep, FullPII: in.FullPII})
	if err != nil {
		return err
	}
	return writeJSON(w, res)
}

// --- dev konteyner ---

func (s *Server) devStatus(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder := r.PathValue("folder")
	if _, err := s.core.Project(r.Context(), u, folder); err != nil {
		return err
	}
	st, err := s.core.Agent.DevStatus(r.Context(), agentapi.DevRequest{User: u.Login, Folder: folder})
	if err != nil {
		return err
	}
	return writeJSON(w, st)
}

func (s *Server) devAction(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder, action := r.PathValue("folder"), r.PathValue("action")
	if _, err := s.core.Project(r.Context(), u, folder); err != nil {
		return err
	}
	req := agentapi.DevRequest{User: u.Login, Folder: folder}
	var st agentapi.DevStatus
	var err error
	switch action {
	case "start":
		st, err = s.core.Agent.DevStart(r.Context(), req)
	case "stop":
		st, err = s.core.Agent.DevStop(r.Context(), req)
	case "reset":
		st, err = s.core.Agent.DevReset(r.Context(), req)
	default:
		return &core.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Nomaʼlum amal."}
	}
	_ = s.core.Audit(r.Context(), u, folder, "dev_"+action, err == nil, nil)
	if err != nil {
		return err
	}
	return writeJSON(w, st)
}

// --- admin ---

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request, u core.User) error {
	rows, err := s.core.Q.ListUsers(r.Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, map[string]any{"id": x.ID, "login": x.Login, "name": x.Name, "is_admin": x.IsAdmin,
			"blocked": x.BlockedAt.Valid, "created_at": ts(x.CreatedAt), "projects": x.Folders})
	}
	return writeJSON(w, out)
}

func validName(n string) bool {
	c := utf8.RuneCountInString(n)
	return c >= 1 && c <= 100 && !strings.ContainsFunc(n, func(r rune) bool { return r < 0x20 })
}

func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Login    string `json:"login"`
		Name     string `json:"name"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
		// Projects — ruxsat beriladigan proyektlar (admin qóşganlardan, folder).
		Projects []string `json:"projects"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Login, in.Name = strings.ToLower(strings.TrimSpace(in.Login)), strings.TrimSpace(in.Name)
	if !loginPattern.MatchString(in.Login) {
		return bad("Login: kiçik lotin harf, raqam va -, 31 belgigaça.")
	}
	if !validName(in.Name) {
		return bad("Ism 1..100 belgi.")
	}
	if err := core.ValidatePassword(in.Password); err != nil {
		return bad(err.Error())
	}
	hash, err := core.HashPassword(in.Password)
	if err != nil {
		return err
	}
	tx, err := s.core.Pool.Begin(r.Context())
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	q := s.core.Q.WithTx(tx)
	row, err := q.CreateUser(r.Context(), db.CreateUserParams{Login: in.Login, Name: in.Name, PasswordHash: hash, IsAdmin: in.IsAdmin})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return bad("Bu login band.")
	}
	if err != nil {
		return err
	}
	folders, err := setUserProjects(r.Context(), q, row.ID, in.Projects)
	if err != nil {
		return err
	}
	if err := tx.Commit(r.Context()); err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, "", "user_create", true, map[string]any{"login": in.Login, "is_admin": in.IsAdmin, "projects": folders})
	return writeJSON(w, map[string]any{"id": row.ID})
}

// setUserProjects — user ning proyekt ruxsatlari: eskilari óçadi, berilganlari (takrorsiz) qóşiladi; admin qóşmagan
// proyekt — rad (tranzaksiya içida çaqiriladi).
func setUserProjects(ctx context.Context, q *db.Queries, userID int64, folders []string) ([]string, error) {
	uniq := []string{}
	for _, f := range folders {
		if f = strings.TrimSpace(f); f != "" && !slices.Contains(uniq, f) {
			uniq = append(uniq, f)
		}
	}
	slices.Sort(uniq)
	if err := q.DeleteUserMemberships(ctx, userID); err != nil {
		return nil, err
	}
	if len(uniq) == 0 {
		return uniq, nil
	}
	n, err := q.AddUserMemberships(ctx, db.AddUserMembershipsParams{UserID: userID, Folders: uniq})
	if err != nil {
		return nil, err
	}
	if int(n) != len(uniq) {
		return nil, bad("Proyekt topilmadi — faqat admin qóşgan proyektlarni tanlang.")
	}
	return uniq, nil
}

// adminSetUserProjects — user qaysi proyektlarga kira oladi (panel va MCP — core.Project şu ro'yxat bo'yiça).
func (s *Server) adminSetUserProjects(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Projects []string `json:"projects"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	target, err := s.core.Q.GetUser(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return &core.Error{Status: http.StatusNotFound, Code: "not_found", Message: "User topilmadi."}
	}
	if err != nil {
		return err
	}
	tx, err := s.core.Pool.Begin(r.Context())
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	folders, err := setUserProjects(r.Context(), s.core.Q.WithTx(tx), id, in.Projects)
	if err != nil {
		return err
	}
	if err := tx.Commit(r.Context()); err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, "", "user_projects", true, map[string]any{"login": target.Login, "projects": folders})
	return writeJSON(w, map[string]any{"ok": true, "projects": folders})
}

func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Name     *string `json:"name"`
		IsAdmin  *bool   `json:"is_admin"`
		Blocked  *bool   `json:"blocked"`
		Password *string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	target, err := s.core.Q.GetUser(ctx, id)
	if err != nil {
		return err
	}
	if id == u.ID && ((in.IsAdmin != nil && !*in.IsAdmin) || (in.Blocked != nil && *in.Blocked)) {
		return bad("Ózingizni admin dan olib taşlay yoki bloklay olmaysiz.")
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if !validName(n) {
			return bad("Ism 1..100 belgi.")
		}
		if err := s.core.Q.UpdateUserName(ctx, db.UpdateUserNameParams{ID: id, Name: n}); err != nil {
			return err
		}
	}
	if in.IsAdmin != nil {
		if err := s.core.Q.UpdateUserAdmin(ctx, db.UpdateUserAdminParams{ID: id, IsAdmin: *in.IsAdmin}); err != nil {
			return err
		}
	}
	revoke := false
	if in.Blocked != nil {
		if err := s.core.Q.UpdateUserBlocked(ctx, db.UpdateUserBlockedParams{ID: id, Blocked: *in.Blocked}); err != nil {
			return err
		}
		revoke = *in.Blocked
	}
	if in.Password != nil {
		if err := core.ValidatePassword(*in.Password); err != nil {
			return bad(err.Error())
		}
		hash, err := core.HashPassword(*in.Password)
		if err != nil {
			return err
		}
		if err := s.core.Q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{ID: id, PasswordHash: hash}); err != nil {
			return err
		}
		if err := s.core.Q.DeleteUserSessions(ctx, id); err != nil {
			return err
		}
	}
	if revoke {
		if err := s.core.Q.DeleteUserSessions(ctx, id); err != nil {
			return err
		}
		if err := s.core.Q.RevokeUserTokens(ctx, id); err != nil {
			return err
		}
	}
	_ = s.core.Audit(ctx, u, "", "user_update", true, map[string]any{"login": target.Login, "name": in.Name != nil,
		"is_admin": in.IsAdmin, "blocked": in.Blocked, "password": in.Password != nil})
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) adminScan(w http.ResponseWriter, r *http.Request, u core.User) error {
	fs, err := s.core.Agent.Folders(r.Context())
	if err != nil {
		return err
	}
	ps, err := s.core.Q.ListProjects(r.Context())
	if err != nil {
		return err
	}
	servers, err := s.projectServers(r)
	if err != nil {
		return err
	}
	server := func(folder string) any {
		if x, ok := servers[folder]; ok {
			return x
		}
		return nil
	}
	added := map[string]bool{}
	for _, p := range ps {
		added[p.Folder] = true
	}
	out := make([]map[string]any, 0, len(fs.Folders))
	for _, f := range fs.Folders {
		out = append(out, map[string]any{"folder": f, "added": added[f], "server": server(f)})
	}
	// Papkasi óçirilgan, lekin bazada qolgan proyektlar ham kórinsin (óçirişi uçun).
	for _, p := range ps {
		if !slices.Contains(fs.Folders, p.Folder) {
			out = append(out, map[string]any{"folder": p.Folder, "added": true, "missing": true, "server": server(p.Folder)})
		}
	}
	return writeJSON(w, out)
}

func (s *Server) adminAddProjects(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Folders []string `json:"folders"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	fs, err := s.core.Agent.Folders(r.Context())
	if err != nil {
		return err
	}
	var added []string
	for _, f := range in.Folders {
		if !slices.Contains(fs.Folders, f) {
			return bad("Papka topilmadi: " + f)
		}
		if err := s.core.Q.CreateProject(r.Context(), f); err != nil {
			return err
		}
		added = append(added, f)
	}
	_ = s.core.Audit(r.Context(), u, "", "project_add", true, map[string]any{"folders": added})
	return writeJSON(w, map[string]any{"added": len(added)})
}

func (s *Server) adminDeleteProject(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder := r.PathValue("folder")
	n, err := s.core.Q.DeleteProject(r.Context(), folder)
	if err != nil {
		return err
	}
	if n == 0 {
		return core.ErrNotFound
	}
	_ = s.core.Audit(r.Context(), u, folder, "project_delete", true, nil)
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) adminMembers(w http.ResponseWriter, r *http.Request, u core.User) error {
	p, err := s.core.Project(r.Context(), u, r.PathValue("folder"))
	if err != nil {
		return err
	}
	ms, err := s.core.Q.ListMembers(r.Context(), p.ID)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	return writeJSON(w, map[string]any{"user_ids": ids})
}

func (s *Server) adminSetMembers(w http.ResponseWriter, r *http.Request, u core.User) error {
	folder := r.PathValue("folder")
	var in struct {
		UserIDs []int64 `json:"user_ids"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	p, err := s.core.Project(r.Context(), u, folder)
	if err != nil {
		return err
	}
	tx, err := s.core.Pool.Begin(r.Context())
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	q := s.core.Q.WithTx(tx)
	if err := q.DeleteMembers(r.Context(), p.ID); err != nil {
		return err
	}
	if len(in.UserIDs) > 0 {
		if err := q.AddMembers(r.Context(), db.AddMembersParams{ProjectID: p.ID, UserIds: in.UserIDs}); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23503" {
				return bad("User topilmadi.")
			}
			return err
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, folder, "members_set", true, map[string]any{"user_ids": in.UserIDs})
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) adminDev(w http.ResponseWriter, r *http.Request, u core.User) error {
	list, err := s.core.Agent.DevList(r.Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(list.Items))
	for _, d := range list.Items {
		out = append(out, map[string]any{"user_login": d.User, "folder": d.Folder, "state": d.State, "ide_url": d.IDEURL,
			"started_at": d.StartedAt, "last_active_at": d.LastActiveAt})
	}
	return writeJSON(w, out)
}

// adminStatus — tizim holati: backend→agent aloqasi, agentning óz tekşiruvlari va skriptlar papkasi. Agent işlamasa
// ham 200 (sahifa sababni kórsatadi; scripts — null).
func (s *Server) adminStatus(w http.ResponseWriter, r *http.Request, u core.User) error {
	out := map[string]any{"agent_ok": true, "agent_error": "", "checks": []agentapi.Check{}, "scripts": nil}
	h, err := s.core.Agent.Health(r.Context())
	if err != nil {
		var af *agentapi.Failure
		if !errors.As(err, &af) {
			return err
		}
		out["agent_ok"], out["agent_error"] = false, af.Message
	} else {
		out["checks"] = h.Checks
		if sc, err := s.core.Agent.Scripts(r.Context()); err == nil {
			out["scripts"] = scriptsBlock(sc)
		}
	}
	return writeJSON(w, out)
}

func (s *Server) adminAudit(w http.ResponseWriter, r *http.Request, u core.User) error {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	rows, err := s.core.Q.ListAudit(r.Context(), db.ListAuditParams{Before: before, Lim: int32(limit)})
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, a := range rows {
		out = append(out, map[string]any{"id": a.ID, "at": ts(a.At), "user_login": a.UserLogin, "folder": a.Folder,
			"action": a.Action, "ok": a.Ok, "detail": jsonRaw(a.Detail)})
	}
	return writeJSON(w, out)
}
