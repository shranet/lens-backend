package files

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

// Handler — files servisining içki API si (unix socket, faqat backend ulanadi). Kim nimaga haqli ekanini backend
// tekşiradi (aʼzolik, admin, audit); bu yerda — faqat proyekt papkasi çegarasi, nomlar, tur va hajm.
func Handler(s *Store, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	h := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r); err != nil {
				writeError(w, log, err)
			}
		})
	}
	h("GET /list", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		es, err := s.List(q.Get("project"), q.Get("path"))
		if err != nil {
			return err
		}
		u, err := s.Usage(q.Get("project"))
		if err != nil {
			return err
		}
		return writeJSON(w, ListResult{Entries: es, Usage: u})
	})
	h("GET /raw", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		f, e, err := s.OpenFile(q.Get("project"), q.Get("path"))
		if err != nil {
			return err
		}
		defer f.Close()
		head := make([]byte, sniffLen)
		n, _ := io.ReadFull(f, head)
		kind, mime := Detect(e.Name, head[:n])
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		w.Header().Set("X-File-Kind", kind)
		w.Header().Set("X-File-Mime", mime)
		w.Header().Set("Content-Length", strconv.FormatInt(e.Size, 10))
		w.Header().Set("Last-Modified", e.MTime.Format(http.TimeFormat))
		_, _ = io.Copy(w, f)
		return nil
	})
	h("GET /text", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		off, _ := strconv.Atoi(q.Get("offset"))
		lim, _ := strconv.Atoi(q.Get("limit"))
		res, err := s.Text(r.Context(), q.Get("project"), q.Get("path"), off, lim)
		if err != nil {
			return err
		}
		return writeJSON(w, res)
	})
	h("GET /image", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		mime, data, err := s.Image(q.Get("project"), q.Get("path"))
		if err != nil {
			return err
		}
		return writeJSON(w, ImageResult{MIME: mime, Data: data})
	})
	h("POST /upload", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		off, err1 := strconv.ParseInt(q.Get("offset"), 10, 64)
		total, err2 := strconv.ParseInt(q.Get("total"), 10, 64)
		if err1 != nil || err2 != nil {
			return bad("offset va total kerak.")
		}
		res, err := s.Upload(q.Get("project"), q.Get("path"), off, total, r.Body)
		if err != nil {
			return err
		}
		return writeJSON(w, res)
	})
	h("POST /write", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		data, err := io.ReadAll(io.LimitReader(r.Body, MaxWrite+1))
		if err != nil {
			return err
		}
		p, err := s.Write(q.Get("project"), q.Get("path"), data)
		if err != nil {
			return err
		}
		return writeJSON(w, PathResult{Path: p})
	})
	h("POST /mkdir", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		if err := s.Mkdir(q.Get("project"), q.Get("path")); err != nil {
			return err
		}
		return writeJSON(w, PathResult{Path: q.Get("path")})
	})
	h("POST /rename", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		if err := s.Rename(q.Get("project"), q.Get("from"), q.Get("to")); err != nil {
			return err
		}
		return writeJSON(w, PathResult{Path: q.Get("to")})
	})
	h("POST /delete", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		if err := s.Delete(q.Get("project"), q.Get("path")); err != nil {
			return err
		}
		return writeJSON(w, PathResult{Path: q.Get("path")})
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	return mux
}

// ListResult — papka va proyekt hajmi.
type ListResult struct {
	Entries []Entry `json:"entries"`
	Usage   Usage   `json:"usage"`
}

// ImageResult — rasm (Data JSON da base64).
type ImageResult struct {
	MIME string `json:"mime"`
	Data []byte `json:"data"`
}

// PathResult — saqlangan yoki özgargan yöl.
type PathResult struct {
	Path string `json:"path"`
}

func writeJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, log *slog.Logger, err error) {
	var fe *Error
	if !errors.As(err, &fe) {
		log.Error("files", "err", err)
		fe = &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Fayllar servisida içki xato."}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(fe.Status)
	_ = json.NewEncoder(w).Encode(fe)
}

// Serve — unix socket da. Socket faqat backend bilan umumiy volume da (agent socketi bilan emas): backend boşqa uid
// da işlaydi, şuning uçun 0666 — çegara volume ning özi.
func Serve(ctx context.Context, socket string, h http.Handler) error {
	_ = os.Remove(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	if err := os.Chmod(socket, 0o666); err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
