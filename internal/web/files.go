package web

import (
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"time"

	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/files"
)

const (
	// Yuklaş bölagi va yuklab oliş sekin internetda ham uzilmasin (server ReadTimeout/WriteTimeout dan uzun).
	uploadDeadline   = 10 * time.Minute
	downloadDeadline = time.Hour
	// sandboxCSP — brauzerda körsatiladigan matn va rasm: skript, forma va tarmoq yöq.
	sandboxCSP = "sandbox; default-src 'none'; img-src 'self'; style-src 'unsafe-inline'"
)

func (s *Server) routesFiles(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects/{folder}/files", s.user(s.filesList))
	mux.HandleFunc("GET /api/projects/{folder}/files/raw", s.user(s.filesRaw))
	mux.HandleFunc("POST /api/projects/{folder}/files/upload", s.admin(s.filesUpload))
	mux.HandleFunc("POST /api/projects/{folder}/files/mkdir", s.admin(s.filesMkdir))
	mux.HandleFunc("POST /api/projects/{folder}/files/rename", s.admin(s.filesRename))
	mux.HandleFunc("POST /api/projects/{folder}/files/delete", s.admin(s.filesDelete))
	mux.HandleFunc("POST /api/projects/{folder}/files/share", s.admin(s.filesShare))
	mux.HandleFunc("GET /api/projects/{folder}/files/shares", s.admin(s.filesShares))
	mux.HandleFunc("DELETE /api/projects/{folder}/files/shares/{id}", s.admin(s.filesShareRevoke))
	// Ommaviy havola (login siz): faqat token böyiça bitta fayl.
	mux.HandleFunc("GET /api/share/{token}", s.shareInfo)
	mux.HandleFunc("GET /api/share/{token}/download", s.shareDownload)
}

func (s *Server) filesList(w http.ResponseWriter, r *http.Request, u core.User) error {
	res, err := s.core.FilesList(r.Context(), u, r.PathValue("folder"), r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"entries": res.Entries, "usage": res.Usage, "can_edit": u.IsAdmin})
}

// filesRaw — yuklab oliş (attachment); view=1 — rasm, PDF va matn brauzerda (rasm va matn CSP sandbox bilan).
func (s *Server) filesRaw(w http.ResponseWriter, r *http.Request, u core.User) error {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(downloadDeadline))
	p := r.URL.Query().Get("path")
	f, err := s.core.FilesRaw(r.Context(), u, r.PathValue("folder"), p)
	if err != nil {
		return err
	}
	defer f.Body.Close()
	ct, disp := "application/octet-stream", "attachment"
	if r.URL.Query().Get("view") == "1" {
		switch f.Kind {
		case files.KindImage, files.KindText:
			ct, disp = f.MIME, "inline"
			w.Header().Set("Content-Security-Policy", sandboxCSP)
		case files.KindPDF:
			// Brauzerning PDF körsatkiçi sandbox CSP da oçilmaydi; u sahifa cookie lariga tegmaydi.
			ct, disp = f.MIME, "inline"
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		}
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": path.Base(p)}))
	if f.Size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	}
	if f.MTime != "" {
		w.Header().Set("Last-Modified", f.MTime)
	}
	_, _ = io.Copy(w, f.Body)
	return nil
}

// filesUpload — bitta bölak (tana — fayl baytlari, application/octet-stream va X-Slens-Upload: 1).
func (s *Server) filesUpload(w http.ResponseWriter, r *http.Request, u core.User) error {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadDeadline))
	q := r.URL.Query()
	off, err1 := strconv.ParseInt(q.Get("offset"), 10, 64)
	total, err2 := strconv.ParseInt(q.Get("total"), 10, 64)
	if err1 != nil || err2 != nil {
		return bad("offset va total kerak.")
	}
	body := http.MaxBytesReader(w, r.Body, files.MaxChunk+1)
	res, err := s.core.FilesUpload(r.Context(), u, r.PathValue("folder"), q.Get("path"), off, total, body)
	if err != nil {
		return err
	}
	return writeJSON(w, res)
}

type filesPathIn struct {
	Path string `json:"path"`
}

func (s *Server) filesMkdir(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in filesPathIn
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.core.FilesMkdir(r.Context(), u, r.PathValue("folder"), in.Path); err != nil {
		return err
	}
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) filesRename(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.core.FilesRename(r.Context(), u, r.PathValue("folder"), in.From, in.To); err != nil {
		return err
	}
	return writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) filesDelete(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in filesPathIn
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.core.FilesDelete(r.Context(), u, r.PathValue("folder"), in.Path); err != nil {
		return err
	}
	return writeJSON(w, map[string]bool{"ok": true})
}

// shareURL — panelning ommaviy sahifasi (/s/<token>).
func shareURL(r *http.Request, token string) string { return baseURL(r) + "/s/" + token }

func (s *Server) filesShare(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		Path  string `json:"path"`
		Hours int    `json:"hours"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	sh, err := s.core.FileShareCreate(r.Context(), u, r.PathValue("folder"), in.Path, in.Hours)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"id": sh.ID, "url": shareURL(r, sh.Token), "expires_at": sh.ExpiresAt})
}

func (s *Server) filesShares(w http.ResponseWriter, r *http.Request, u core.User) error {
	list, err := s.core.FileShares(r.Context(), u, r.PathValue("folder"))
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(list))
	for _, sh := range list {
		out = append(out, map[string]any{"id": sh.ID, "path": sh.Path, "created_at": ts(sh.CreatedAt), "expires_at": ts(sh.ExpiresAt),
			"downloads": sh.Downloads, "last_download_at": ts(sh.LastDownloadAt), "created_by": sh.CreatedBy})
	}
	return writeJSON(w, out)
}

func (s *Server) filesShareRevoke(w http.ResponseWriter, r *http.Request, u core.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.core.FileShareRevoke(r.Context(), u, r.PathValue("folder"), id); err != nil {
		return err
	}
	return writeJSON(w, map[string]bool{"ok": true})
}

// shareOpen — ommaviy sörov: IP böyiça çeklov; xato — panel formatida.
func (s *Server) shareOpen(w http.ResponseWriter, r *http.Request, download bool) (core.SharedFile, bool) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !s.shareIP.Allow(clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "Juda köp sörov — biroz kuting.")
		return core.SharedFile{}, false
	}
	f, err := s.core.ShareOpen(r.Context(), r.PathValue("token"), clientIP(r), download)
	if err != nil {
		s.fail(w, err)
		return core.SharedFile{}, false
	}
	return f, true
}

func (s *Server) shareInfo(w http.ResponseWriter, r *http.Request) {
	f, ok := s.shareOpen(w, r, false)
	if !ok {
		return
	}
	_ = writeJSON(w, map[string]any{"name": path.Base(f.Path), "size": f.Size, "expires_at": f.ExpiresAt})
}

// shareDownload — doim attachment va octet-stream: long.uz da boşqa saytning HTML i yoki skripti oçilmasin.
func (s *Server) shareDownload(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(downloadDeadline))
	f, ok := s.shareOpen(w, r, true)
	if !ok {
		return
	}
	defer f.Body.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Security-Policy", sandboxCSP)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(f.Path)}))
	if f.Size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	}
	_, _ = io.Copy(w, f.Body)
}
