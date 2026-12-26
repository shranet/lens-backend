package web

import (
	"net/http"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
)

func (s *Server) routesGit(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects/{folder}/git", s.user(s.gitChanges))
	mux.HandleFunc("GET /api/projects/{folder}/git/commit", s.user(s.gitCommit))
	mux.HandleFunc("GET /api/projects/{folder}/git/file", s.user(s.gitFile))
	mux.HandleFunc("POST /api/projects/{folder}/git/commit", s.user(s.gitSave))
	mux.HandleFunc("POST /api/projects/{folder}/git/push", s.user(s.gitPush))
}

func (s *Server) gitChanges(w http.ResponseWriter, r *http.Request, u core.User) error {
	res, err := s.core.GitChanges(r.Context(), u, r.PathValue("folder"))
	if err != nil {
		return err
	}
	return writeJSON(w, res)
}

func (s *Server) gitCommit(w http.ResponseWriter, r *http.Request, u core.User) error {
	q := r.URL.Query()
	res, err := s.core.GitCommit(r.Context(), u, r.PathValue("folder"), q.Get("repo"), q.Get("commit"))
	if err != nil {
		return err
	}
	return writeJSON(w, res)
}

func (s *Server) gitFile(w http.ResponseWriter, r *http.Request, u core.User) error {
	q := r.URL.Query()
	res, err := s.core.GitFile(r.Context(), u, agentapi.GitFileRequest{Folder: r.PathValue("folder"), Repo: q.Get("repo"),
		Commit: q.Get("commit"), Path: q.Get("path"), OldPath: q.Get("old_path")})
	if err != nil {
		return err
	}
	return writeJSON(w, res)
}

func (s *Server) gitSave(w http.ResponseWriter, r *http.Request, u core.User) error {
	var req struct {
		Repo    string   `json:"repo"`
		Head    string   `json:"head"`
		Message string   `json:"message"`
		Paths   []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	res, err := s.core.GitSave(r.Context(), u, agentapi.GitSaveRequest{Folder: r.PathValue("folder"), Repo: req.Repo, Head: req.Head,
		Message: req.Message, Paths: req.Paths})
	if err != nil {
		return err
	}
	return writeJSON(w, res)
}

func (s *Server) gitPush(w http.ResponseWriter, r *http.Request, u core.User) error {
	var req struct {
		Repo string `json:"repo"`
		Head string `json:"head"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.GitPush(r.Context(), u, agentapi.GitPushRequest{Folder: r.PathValue("folder"), Repo: req.Repo, Head: req.Head}); err != nil {
		return err
	}
	return writeJSON(w, struct{}{})
}
