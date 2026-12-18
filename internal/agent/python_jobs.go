package agent

// python_run işlari fonda: holat, töliq log, töxtatiş. Iş agent xotirasida yurganda — running; tugagaç natija
// <StateDir>/pylog/<id>/result.json da. Agent qayta işga tuşsa qolib ketgan konteynerlar töxtatiladi va işlar "lost"
// böladi (pyRecover). Loglar LogKeep dan keyin öçadi.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/pyrun"
)

const (
	pyResultFile = "result.json"
	// pyLogChunk — bitta log sörovida qaytadigan bayt.
	pyLogChunk = 256 << 10
	// pyCleanEvery — eski loglarni tozalaş.
	pyCleanEvery = time.Hour
	// pyMaxStatus — bitta holat sörovidagi id lar.
	pyMaxStatus = 200
)

var pyIDRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

// pyJob — yurayotgan iş.
type pyJob struct {
	cancel context.CancelFunc
	killed atomic.Bool
	done   chan struct{}
}

type pyJobs struct {
	mu sync.Mutex
	m  map[string]*pyJob
}

func (s *pyJobs) put(id string, j *pyJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]*pyJob{}
	}
	s.m[id] = j
}

func (s *pyJobs) get(id string) *pyJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[id]
}

func (s *pyJobs) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, id)
}

func (a *Agent) pyLogDir(id string) string { return filepath.Join(a.cfg.StateDir, "pylog", id) }

// pyStatus — yuryapti yoki natija (agent bilmagan yoki logi öçgan id — lost).
func (a *Agent) pyStatus(ids []string) (agentapi.PythonStatuses, error) {
	if len(ids) > pyMaxStatus {
		return agentapi.PythonStatuses{}, failure(agentapi.CodeRejected, "id lar juda köp")
	}
	out := agentapi.PythonStatuses{Jobs: []agentapi.PythonStatus{}}
	for _, id := range ids {
		if !pyIDRE.MatchString(id) {
			return agentapi.PythonStatuses{}, failure(agentapi.CodeRejected, "iş id si yaroqsiz")
		}
		st := agentapi.PythonStatus{ID: id}
		if a.pyJobs.get(id) != nil {
			st.Running = true
		} else {
			st.Result = a.pyResult(id)
		}
		out.Jobs = append(out.Jobs, st)
	}
	return out, nil
}

func (a *Agent) pyResult(id string) agentapi.PythonResult {
	raw, err := os.ReadFile(filepath.Join(a.pyLogDir(id), pyResultFile))
	var res agentapi.PythonResult
	if err != nil || json.Unmarshal(raw, &res) != nil {
		return agentapi.PythonResult{Status: agentapi.PythonLost, ExitCode: -1,
			Stderr: "[slens] iş natijasi yöq: agent qayta işga tuşgan (konteyner töxtatilgan) yoki log muddati ötgan"}
	}
	return res
}

// pyLog — töliq log bölagi (UTF-8 çegarasida kesiladi: keyingi bölak töliq belgidan boşlanadi).
func (a *Agent) pyLog(req agentapi.PythonLogRequest) (agentapi.PythonLog, error) {
	if !pyIDRE.MatchString(req.ID) || (req.Stream != agentapi.PythonStdout && req.Stream != agentapi.PythonStderr) || req.Offset < 0 {
		return agentapi.PythonLog{}, failure(agentapi.CodeRejected, "log sörovi yaroqsiz")
	}
	f, err := os.Open(filepath.Join(a.pyLogDir(req.ID), req.Stream))
	if errors.Is(err, fs.ErrNotExist) {
		return agentapi.PythonLog{}, failure(agentapi.CodeNotFound, "Log topilmadi (1 hafta saqlanadi).")
	}
	if err != nil {
		return agentapi.PythonLog{}, a.internal("python log", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return agentapi.PythonLog{}, a.internal("python log", err)
	}
	out := agentapi.PythonLog{Size: info.Size(), Next: min(req.Offset, info.Size()), Running: a.pyJobs.get(req.ID) != nil}
	limit := int64(pyrun.LogStdout)
	if req.Stream == agentapi.PythonStderr {
		limit = pyrun.LogStderr
	}
	out.Truncated = info.Size() >= limit
	if req.Offset >= info.Size() {
		return out, nil
	}
	buf := make([]byte, min(pyLogChunk, info.Size()-req.Offset))
	n, err := f.ReadAt(buf, req.Offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return agentapi.PythonLog{}, a.internal("python log", err)
	}
	buf = buf[:n]
	if req.Offset+int64(n) < info.Size() || out.Running {
		buf = buf[:validPrefix(buf)]
	}
	out.Data = strings.ToValidUTF8(string(buf), "�")
	out.Next = req.Offset + int64(len(buf))
	return out, nil
}

// validPrefix — oxiridagi tugallanmagan UTF-8 belgisiz uzunlik (köpi bilan 3 bayt orqaga).
func validPrefix(b []byte) int {
	for i := len(b) - 1; i >= 0 && i >= len(b)-3; i-- {
		c := b[i]
		if c < 0x80 {
			return len(b)
		}
		if c >= 0xC0 {
			need := 2
			switch {
			case c >= 0xF0:
				need = 4
			case c >= 0xE0:
				need = 3
			}
			if len(b)-i < need {
				return i
			}
			return len(b)
		}
	}
	return len(b)
}

// pyKill — yurayotgan işni töxtatadi (konteyner docker rm -f bilan pyRun da); tugagan yoki nomaʼlum — xato emas.
func (a *Agent) pyKill(req agentapi.PythonJobRequest) error {
	if !pyIDRE.MatchString(req.ID) {
		return failure(agentapi.CodeRejected, "iş id si yaroqsiz")
	}
	if j := a.pyJobs.get(req.ID); j != nil {
		j.killed.Store(true)
		j.cancel()
	}
	return nil
}

// pyWatch — har soatda eski loglar.
func (a *Agent) pyWatch(ctx context.Context) {
	t := time.NewTicker(pyCleanEvery)
	defer t.Stop()
	for {
		a.pyClean(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// pyRecover — socket oçilişidan oldin (yangi iş boşlanmagan): oldingi agent jarayonidan qolgan konteynerlar (proksisi yöq — işlay olmaydi) öçiriladi; natijasiz
// işlar "lost" bilan yopiladi.
func (a *Agent) pyRecover(ctx context.Context) {
	if out, err := a.dockerOut(ctx, "ps", "-aq", "--filter", "label="+pyLabel); err == nil {
		for _, c := range strings.Fields(out) {
			_ = a.docker(ctx, io.Discard, "rm", "-f", c)
		}
	}
	_ = os.RemoveAll(filepath.Join(a.cfg.StateDir, "py"))
	entries, _ := os.ReadDir(filepath.Join(a.cfg.StateDir, "pylog"))
	for _, e := range entries {
		if !pyIDRE.MatchString(e.Name()) || a.pyJobs.get(e.Name()) != nil {
			continue
		}
		p := filepath.Join(a.pyLogDir(e.Name()), pyResultFile)
		if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
			res := agentapi.PythonResult{Status: agentapi.PythonLost, ExitCode: -1, Stderr: "[slens] agent qayta işga tuşdi — iş töxtatildi"}
			if err := writeFileAtomic(p, res); err != nil {
				a.log.Error("python: lost", "id", e.Name(), "err", err)
			}
		}
	}
}

// pyClean — LogKeep dan eski tugagan işlar papkasi.
func (a *Agent) pyClean(now time.Time) {
	entries, _ := os.ReadDir(filepath.Join(a.cfg.StateDir, "pylog"))
	for _, e := range entries {
		if !pyIDRE.MatchString(e.Name()) || a.pyJobs.get(e.Name()) != nil {
			continue
		}
		info, err := e.Info()
		if err == nil && now.Sub(info.ModTime()) > pyrun.LogKeep {
			_ = os.RemoveAll(a.pyLogDir(e.Name()))
		}
	}
}

// fileCap — faylga boşidan left baytgaça (ortiği taşlanadi; yozuv xatosi jarayonni töxtatmaydi).
type fileCap struct {
	f    *os.File
	left int
}

func (w *fileCap) Write(p []byte) (int, error) {
	if w.left > 0 {
		k := min(len(p), w.left)
		if _, err := w.f.Write(p[:k]); err != nil {
			w.left = 0
		} else {
			w.left -= k
		}
	}
	return len(p), nil
}

// writeFileAtomic — JSON vaqtinçalik faylga, keyin rename.
func writeFileAtomic(p string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
