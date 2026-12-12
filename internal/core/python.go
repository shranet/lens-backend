package core

// python_run: AI kodi agentdagi tarmoqsiz konteynerda (pyrun); bazaga — faqat proksi orqali, db_query qoidalari bilan.
// Iş 2 daqiqagaça çozilişi mumkin, MCP sörovi esa PVDS da 60 s da uziladi: iş xotirada yuradi, PythonWait qisqa kutadi,
// natijani python_run_result oladi. Natija xotirada pyJobTTL turadi (backend qayta işga tuşsa yöqoladi).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/pyrun"
)

// Limitlar (owner qarori 2026-12-11: 10 daqiqada 20 ta iş, bir vaqtda bitta).
const (
	pyRatePer       = 10 * time.Minute
	pyRateN         = 20
	pyJobTTL        = 15 * time.Minute
	pyAgentOverhead = 30 * time.Second
)

// ErrPythonNotFound — iş yöq, muddati ötgan yoki boşqa user niki (farqi aytilmaydi).
var ErrPythonNotFound = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Python işi topilmadi (natija 15 daqiqa saqlanadi)."}

// PythonJob — iş holati (egasiga).
type PythonJob struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Status  string `json:"status"`
	agentapi.PythonResult
	Error string `json:"error,omitempty"`
}

// pyJob — xotiradagi iş; res/err done yopilgandan keyin öqiladi.
type pyJob struct {
	id      string
	userID  int64
	project string
	created time.Time
	done    chan struct{}
	res     agentapi.PythonResult
	err     error
}

type pyJobs struct {
	mu sync.Mutex
	m  map[string]*pyJob
}

// PythonStart — aʼzolik, server, qöllangan db-read.conf, limitlar; iş fonda boşlanadi.
func (c *Core) PythonStart(ctx context.Context, u User, folder, code string) (string, error) {
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(code) == "" || len(code) > pyrun.MaxCode {
		return "", &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "Kod böş yoki 20 KB dan katta."}
	}
	srv, err := c.Server(ctx, p)
	if err != nil {
		return "", err
	}
	conf, err := c.appliedDBConf(ctx, p.ID)
	if err != nil {
		return "", err
	}
	if !c.pyRate.allow("u:" + u.Login) {
		return "", errLimit("10 daqiqada köpi bilan 20 ta Python işi — biroz kuting.")
	}
	release, err := c.busy.take(map[string]int{"py:u:" + u.Login: 1})
	if err != nil {
		return "", errLimit("Oldingi Python işingiz hali tugamadi — python_run_result bilan kuting.")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	j := &pyJob{id: hex.EncodeToString(b), userID: u.ID, project: folder, created: time.Now(), done: make(chan struct{})}
	c.py.put(j)
	if err := c.Audit(ctx, u, folder, "python", true, map[string]any{"id": j.id, "server": srv.Name, "code": code}); err != nil {
		c.Log.Error("audit", "err", err)
	}
	go func() {
		defer release()
		defer close(j.done)
		actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pyrun.Timeout+pyAgentOverhead)
		defer cancel()
		j.res, j.err = c.Agent.Python(actx, agentapi.PythonRequest{Server: srv, Folder: folder, Conf: conf, Code: code})
	}()
	return j.id, nil
}

// PythonWait — iş tugaguncha yoki wait ötguncha; faqat egasiga.
func (c *Core) PythonWait(ctx context.Context, u User, id string, wait time.Duration) (PythonJob, error) {
	j := c.py.get(id)
	if j == nil || j.userID != u.ID {
		return PythonJob{}, ErrPythonNotFound
	}
	out := PythonJob{ID: j.id, Project: j.project, Status: "running"}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-j.done:
	case <-t.C:
		return out, nil
	case <-ctx.Done():
		return out, nil
	}
	if j.err != nil {
		out.Status, out.Error = agentapi.PythonError, askErrorText(j.err)
		return out, nil
	}
	out.PythonResult = j.res
	out.Status = j.res.Status
	return out, nil
}

func (s *pyJobs) put(j *pyJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, old := range s.m {
		if time.Since(old.created) > pyJobTTL {
			delete(s.m, id)
		}
	}
	s.m[j.id] = j
}

func (s *pyJobs) get(id string) *pyJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.m[id]
	if j != nil && time.Since(j.created) > pyJobTTL {
		return nil
	}
	return j
}
