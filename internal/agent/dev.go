package agent

// Dev konteynerlar: har (user, proyekt) — alohida konteyner; /workspace — proyekt papkasining özi (bind), /root —
// volume. Hammasi (image, IDE töplami image i, volume, konteyner) DevDockerHost da — claude userning rootless docker i:
// papka bindfs siz (inotify işlaydi, VS Code git holatini özi yangilaydi), yangi fayllar egasi claude; git — claude
// ning ~/.ssh va ~/.gitconfig i (faqat öqiş).
// Image va IDE töplami — devspec, devbox.json dan. Konteyner "docker run -d --rm": töxtasa öçadi, holat volume da
// qoladi. Portlar faqat DevHostIP da (Tailscale); IDE parolsiz.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/devspec"
)

const (
	// devFilesMount — proyekt fayllari dev konteynerda (faqat öqiş).
	devFilesMount = "/files"
	devPrefix     = "slens-dev-"
	devLabel      = "uz.shranet.slens.dev"
	devImageRepo  = "slens-dev/devbox"
	devIDERepo    = "slens-dev/ide"
	idePortMin    = 26000
	portSpan      = 1000
	devCheckEvery = 5 * time.Minute
	logRing       = 64 << 10
	logTailBytes  = 6 << 10
)

var (
	userPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
)

// devState — /state/dev/<nom>.json.
type devState struct {
	User          string `json:"user"`
	Folder        string `json:"folder"`
	SSHPort       int    `json:"ssh_port"`
	IDEPort       int    `json:"ide_port,omitempty"`
	Image         string `json:"image"`
	IDEVersion    string `json:"ide_version,omitempty"`
	WorkspaceFile string `json:"workspace_file,omitempty"`
	// Cloned — eski (klon) rejim holati; endi işlatilmaydi.
	Cloned       bool      `json:"cloned"`
	StartedAt    time.Time `json:"started_at"`
	LastActiveAt time.Time `json:"last_active_at"`
	Error        string    `json:"error,omitempty"`
}

// devOp — davom etayotgan iş (build, klon, işga tuşiriş).
type devOp struct {
	mu      sync.Mutex
	running bool
	buf     []byte
}

func (o *devOp) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.buf = append(o.buf, p...)
	if len(o.buf) > logRing {
		o.buf = slices.Clone(o.buf[len(o.buf)-logRing:])
	}
	return len(p), nil
}

func (o *devOp) logf(format string, args ...any) { fmt.Fprintf(o, format+"\n", args...) }

func (o *devOp) tail() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	s, _ := capTail(string(o.buf), logTailBytes)
	return s
}

// devs — xotiradagi holat: oplar va qulf (bitta nom — bitta iş).
type devs struct {
	mu    sync.Mutex
	ops   map[string]*devOp
	build sync.Mutex // bir vaqtda bitta image/töplam qurilişi (HDD)
}

func devName(user, folder string) string { return devPrefix + user + "." + folder }

func (a *Agent) devCheck(req agentapi.DevRequest) error {
	if !userPattern.MatchString(req.User) || !ValidFolder(req.Folder) {
		return failure(agentapi.CodeRejected, "user yoki proyekt nomi yaroqsiz")
	}
	return nil
}

func (a *Agent) statePath(name string) string {
	return filepath.Join(a.cfg.StateDir, "dev", name+".json")
}

func (a *Agent) readState(name string) (devState, bool) {
	raw, err := os.ReadFile(a.statePath(name))
	if err != nil {
		return devState{}, false
	}
	var st devState
	if json.Unmarshal(raw, &st) != nil {
		return devState{}, false
	}
	return st, true
}

func (a *Agent) writeState(name string, st devState) error {
	raw, _ := json.MarshalIndent(st, "", "  ")
	p := a.statePath(name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// docker — docker CLI (shranet ning rootless docker i, DOCKER_HOST): tahlilçi va python_run.
func (a *Agent) docker(ctx context.Context, out io.Writer, args ...string) error {
	return runDocker(ctx, "", out, args...)
}

func (a *Agent) dockerOut(ctx context.Context, args ...string) (string, error) {
	return runDockerOut(ctx, "", args...)
}

// devDocker, devDockerOut — dev konteynerlar docker i (DevDockerHost).
func (a *Agent) devDocker(ctx context.Context, out io.Writer, args ...string) error {
	return runDocker(ctx, a.cfg.DevDockerHost, out, args...)
}

func (a *Agent) devDockerOut(ctx context.Context, args ...string) (string, error) {
	return runDockerOut(ctx, a.cfg.DevDockerHost, args...)
}

// dockerCmd — host böş bölsa jarayonning DOCKER_HOST i.
func dockerCmd(ctx context.Context, host string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if host != "" {
		cmd.Env = append(os.Environ(), "DOCKER_HOST="+host)
	}
	setGroup(cmd)
	return cmd
}

func runDocker(ctx context.Context, host string, out io.Writer, args ...string) error {
	cmd := dockerCmd(ctx, host, args...)
	if out != nil {
		cmd.Stdout, cmd.Stderr = out, out
	}
	return cmd.Run()
}

func runDockerOut(ctx context.Context, host string, args ...string) (string, error) {
	out, err := dockerCmd(ctx, host, args...).Output()
	return strings.TrimSpace(string(out)), err
}

func (a *Agent) containerRunning(ctx context.Context, name string) bool {
	s, err := a.devDockerOut(ctx, "inspect", "-f", "{{.State.Status}}", name)
	return err == nil && s == "running"
}

func (a *Agent) op(name string) *devOp {
	a.dev.mu.Lock()
	defer a.dev.mu.Unlock()
	if a.dev.ops == nil {
		a.dev.ops = map[string]*devOp{}
	}
	o := a.dev.ops[name]
	if o == nil {
		o = &devOp{}
		a.dev.ops[name] = o
	}
	return o
}

// claim — nom böyiça iş boşlanadi (boşqasi ketayotgan bölsa — band).
func (a *Agent) claim(name string) (*devOp, error) {
	o := a.op(name)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.running {
		return nil, failure(agentapi.CodeBusy, "Bu konteynerda boşqa amal ketyapti — biroz kuting.")
	}
	o.running, o.buf = true, nil
	return o, nil
}

func (o *devOp) done() {
	o.mu.Lock()
	o.running = false
	o.mu.Unlock()
}

func (o *devOp) isRunning() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.running
}

func (a *Agent) devStatus(ctx context.Context, req agentapi.DevRequest) agentapi.DevStatus {
	name := devName(req.User, req.Folder)
	s := agentapi.DevStatus{User: req.User, Folder: req.Folder, State: agentapi.DevNone}
	st, ok := a.readState(name)
	o := a.op(name)
	if ok {
		s.State = agentapi.DevStopped
		s.Image = st.Image
		s.Error = st.Error
		if !st.StartedAt.IsZero() {
			s.StartedAt = &st.StartedAt
		}
		if !st.LastActiveAt.IsZero() {
			s.LastActiveAt = &st.LastActiveAt
		}
		if st.IDEPort != 0 {
			s.IDEURL = fmt.Sprintf("http://%s:%d/", a.cfg.DevPublicHost, st.IDEPort)
			if st.WorkspaceFile != "" {
				s.IDEWorkspaceURL = s.IDEURL + "?workspace=" + devspec.WorkspaceDir + "/" + st.WorkspaceFile
			}
		}
		if s.Error != "" {
			s.State = agentapi.DevError
		}
	}
	switch {
	case o.isRunning():
		s.State = agentapi.DevBuilding
		s.LogTail = o.tail()
	case ok && a.containerRunning(ctx, name):
		s.State, s.Error = agentapi.DevRunning, ""
		s.StopAt = a.stopAt(st)
	default:
		s.LogTail = o.tail()
	}
	return s
}

func (a *Agent) devList(ctx context.Context) agentapi.DevList {
	entries, _ := os.ReadDir(filepath.Join(a.cfg.StateDir, "dev"))
	var out agentapi.DevList
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		st, ok := a.readState(name)
		if !ok {
			continue
		}
		out.Items = append(out.Items, a.devStatus(ctx, agentapi.DevRequest{User: st.User, Folder: st.Folder}))
	}
	sort.Slice(out.Items, func(i, j int) bool {
		if out.Items[i].Folder != out.Items[j].Folder {
			return out.Items[i].Folder < out.Items[j].Folder
		}
		return out.Items[i].User < out.Items[j].User
	})
	return out
}

// running — hozir işlayotgan dev konteynerlar soni.
func (a *Agent) runningCount(ctx context.Context) int {
	out, err := a.devDockerOut(ctx, "ps", "-q", "--filter", "label="+devLabel)
	if err != nil || out == "" {
		return 0
	}
	return len(strings.Fields(out))
}

func memAvailableMB() int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 1 << 30
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "MemAvailable:"); ok {
			kb, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB"))
			return kb / 1024
		}
	}
	return 1 << 30
}

// devStart — tekşiruvlar sinxron, qolgani (build, klon, run) fonda; holat — devStatus.
func (a *Agent) devStart(ctx context.Context, req agentapi.DevRequest) (agentapi.DevStatus, error) {
	name := devName(req.User, req.Folder)
	p, err := a.loadProject(ctx, req.Folder)
	if err != nil {
		return agentapi.DevStatus{}, err
	}
	if !p.info.Devbox.Present {
		return agentapi.DevStatus{}, failure(agentapi.CodeNoDevbox, "devbox.json yöq — proyekt sessiyasiga «devbox.json yoz» deng.")
	}
	if p.info.Devbox.Error != "" {
		return agentapi.DevStatus{}, failure(agentapi.CodeConfigInvalid, "devbox.json xato: "+p.info.Devbox.Error)
	}
	if a.containerRunning(ctx, name) {
		return a.devStatus(ctx, req), nil
	}
	if n := a.runningCount(ctx); n >= a.cfg.DevMaxRunning {
		return agentapi.DevStatus{}, failure(agentapi.CodeBusy, fmt.Sprintf("Bir vaqtda köpi bilan %d ta dev konteyner — keyinroq urinib köring.", a.cfg.DevMaxRunning))
	}
	if mem := devspec.DevMemory(p.devbox); memAvailableMB() < mem {
		return agentapi.DevStatus{}, failure(agentapi.CodeBusy, fmt.Sprintf("Kompyuterda böş xotira yetarli emas (%d MB kerak).", mem))
	}
	o, err := a.claim(name)
	if err != nil {
		return agentapi.DevStatus{}, err
	}
	go func() {
		defer o.done()
		ctx, cancel := context.WithTimeout(a.baseCtx, 90*time.Minute)
		defer cancel()
		st, _ := a.readState(name)
		st.User, st.Folder = req.User, req.Folder
		st.Error = ""
		if err := a.devUp(ctx, o, p, name, &st); err != nil {
			o.logf("XATO: %v", err)
			st.Error = err.Error()
			a.log.Warn("dev start", "name", name, "err", err)
		}
		if err := a.writeState(name, st); err != nil {
			a.log.Error("dev state", "name", name, "err", err)
		}
	}()
	s := a.devStatus(ctx, req)
	s.State = agentapi.DevBuilding
	return s, nil
}

// devUp — image, IDE töplami, kalitlar, klon, konteyner.
func (a *Agent) devUp(ctx context.Context, o *devOp, p *project, name string, st *devState) error {
	c := p.devbox
	// Konteynerga faqat brauzer IDE orqali kiriladi (SSH yöq) — devbox.json dagi ide: false e'tiborsiz.
	c.IDE = true
	reqs, err := readRequirements(p.dir, c.Pip)
	if err != nil {
		return err
	}
	image := devImageRepo + ":" + devspec.Hash(c, reqs...)
	if err := a.ensureImage(ctx, o, c, reqs, image); err != nil {
		return err
	}
	ideVer := devspec.IDEBundleVersion(c)
	if ideVer != "" {
		if err := a.ensureBundle(ctx, o, c, ideVer); err != nil {
			return err
		}
	}
	st.Image, st.IDEVersion, st.WorkspaceFile = image, ideVer, p.workspaceFile
	mem := strconv.Itoa(devspec.DevMemory(c)) + "m"
	for attempt := 0; attempt < 6; attempt++ {
		if st.IDEPort == 0 || attempt > 0 {
			a.pickPort(name, st)
		}
		if err := a.writeState(name, *st); err != nil {
			return err
		}
		args := []string{"run", "-d", "--rm", "--name", name,
			"--hostname", strings.TrimSuffix(cutLen(p.info.Folder+"-"+st.User, 59), "-") + "-dev",
			"--init", "--memory", mem, "--memory-swap", mem, "--cpus", "2", "--pids-limit", "4096",
			"--security-opt", "no-new-privileges:true",
			"--label", devLabel + "=" + name, "--label", devLabel + ".user=" + st.User, "--label", devLabel + ".folder=" + st.Folder,
			// /workspace — proyekt papkasining özi (dev docker körgan yöl): commit qilinmagan özgarişlar, içki repolar va
			// git holati papkadagi bilan bir xil; konteyner yozgan fayllar egasi — claude.
			"--mount", "type=bind,src=" + filepath.Join(a.cfg.DevProjectsDir, p.info.Folder) + ",dst=" + devspec.WorkspaceDir,
			"--mount", "type=volume,src=" + name + "_home,dst=" + devspec.HomeDir,
			"-p", fmt.Sprintf("%s:%d:%d", a.cfg.DevHostIP, st.IDEPort, devspec.IDEContainerPort),
			"--mount", "type=image,source=" + devIDERepo + ":" + ideVer + ",target=" + devspec.IDEMountDir + ",readonly",
		}
		if a.cfg.DevSSHDir != "" {
			args = append(args, "--mount", "type=bind,src="+a.cfg.DevSSHDir+",dst="+devspec.HomeDir+"/.ssh,readonly")
		}
		if a.cfg.DevGitConfig != "" {
			args = append(args, "--mount", "type=bind,src="+a.cfg.DevGitConfig+",dst="+devspec.HomeDir+"/.gitconfig,readonly")
		}
		if src, ok := a.devFiles(p.info.Folder); ok {
			args = append(args, "--mount", "type=bind,src="+src+",dst="+devFilesMount+",readonly")
		}
		args = append(args, image)
		o.logf("== konteyner: %s (IDE %d)", name, st.IDEPort)
		var out strings.Builder
		err := a.devDocker(ctx, io.MultiWriter(o, &out), args...)
		if err == nil {
			now := time.Now().UTC()
			st.StartedAt, st.LastActiveAt = now, now
			o.logf("tayyor")
			return nil
		}
		if !strings.Contains(out.String(), "already allocated") && !strings.Contains(out.String(), "address already in use") {
			return fmt.Errorf("konteyner işga tuşmadi: %w", err)
		}
		o.logf("port band — boşqasi tanlanadi")
	}
	return errors.New("böş port topilmadi")
}

func cutLen(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// pickPort — boşqa dev konteynerlar holatida bölmagan tasodifiy IDE porti.
func (a *Agent) pickPort(name string, st *devState) {
	used := map[int]bool{}
	entries, _ := os.ReadDir(filepath.Join(a.cfg.StateDir, "dev"))
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || n == name {
			continue
		}
		if other, ok := a.readState(n); ok && other.IDEPort != 0 {
			used[other.IDEPort-idePortMin] = true
		}
	}
	for {
		if i := rand.IntN(portSpan); !used[i] {
			st.IDEPort = idePortMin + i
			return
		}
	}
}

// readRequirements — devbox.json pip dagi fayllar proyekt papkasidan (os.Root: papkadan taşqariga — symlink bilan
// ham — çiqib bölmaydi), devspec.CheckRequirements bilan.
func readRequirements(dir string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	reqs := make([]string, len(paths))
	for i, p := range paths {
		f, err := root.Open(p)
		if err != nil {
			return nil, fmt.Errorf("devbox.json pip: %s öqilmadi: %w", p, err)
		}
		raw, err := io.ReadAll(io.LimitReader(f, devspec.MaxRequirementsBytes+1))
		_ = f.Close()
		if err != nil {
			return nil, fmt.Errorf("devbox.json pip: %s: %w", p, err)
		}
		if err := devspec.CheckRequirements(p, string(raw)); err != nil {
			return nil, fmt.Errorf("devbox.json pip: %w", err)
		}
		reqs[i] = string(raw)
	}
	return reqs, nil
}

// ensureImage — dev image (yöq bölsa — devspec build konteksti bilan).
func (a *Agent) ensureImage(ctx context.Context, o *devOp, c devspec.Config, reqs []string, image string) error {
	if _, err := a.devDockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	a.dev.build.Lock()
	defer a.dev.build.Unlock()
	if _, err := a.devDockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	dir, err := writeContext(filepath.Join(a.cfg.StateDir, "build"), "image-", devspec.BuildFiles(c, reqs...))
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	o.logf("== dev image quriladi: %s (bir neça daqiqa)", image)
	if err := a.devDocker(ctx, o, "build", "--progress=plain", "-t", image, "--label", devLabel+".image=1", dir); err != nil {
		return fmt.Errorf("dev image qurilmadi: %w", err)
	}
	return nil
}

// devFiles — proyekt fayllari papkasi (dev docker körgan yöl), agar sozlangan va proyektda fayl papkasi bölsa: faqat
// öşa proyektniki, boşqa proyektlar papkasi konteynerga kirmaydi.
func (a *Agent) devFiles(folder string) (string, bool) {
	if a.cfg.FilesDir == "" || a.cfg.DevFilesDir == "" || !folderPattern.MatchString(folder) {
		return "", false
	}
	info, err := os.Lstat(filepath.Join(a.cfg.FilesDir, folder))
	if err != nil || !info.IsDir() {
		return "", false
	}
	return filepath.Join(a.cfg.DevFilesDir, folder), true
}

// ensureBundle — IDE töplami dev docker da image (FROM scratch: faqat fayllar): konteynerga type=image mount bilan
// IDEMountDir ga faqat öqiş uçun ulanadi.
func (a *Agent) ensureBundle(ctx context.Context, o *devOp, c devspec.Config, ver string) error {
	image := devIDERepo + ":" + ver
	if _, err := a.devDockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	a.dev.build.Lock()
	defer a.dev.build.Unlock()
	if _, err := a.devDockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	dir, err := writeContext(filepath.Join(a.cfg.StateDir, "build"), "ide-", devspec.IDEBundleFiles(c))
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	o.logf("== IDE töplami quriladi: %s (bir neça daqiqa)", ver)
	if err := a.devDocker(ctx, o, "build", "--progress=plain", "-t", image, "--label", devLabel+".ide=1", dir); err != nil {
		return fmt.Errorf("IDE töplami qurilmadi: %w", err)
	}
	return nil
}

func writeContext(parent, prefix string, files map[string]string) (string, error) {
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return "", err
	}
	for n, body := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(body), 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func (a *Agent) devStop(ctx context.Context, req agentapi.DevRequest) (agentapi.DevStatus, error) {
	name := devName(req.User, req.Folder)
	o, err := a.claim(name)
	if err != nil {
		return agentapi.DevStatus{}, err
	}
	err = a.removeContainer(ctx, o, name)
	o.reset()
	o.done()
	if err != nil {
		return agentapi.DevStatus{}, failure(agentapi.CodeInternal, "töxtatib bölmadi")
	}
	return a.devStatus(ctx, req), nil
}

// removeContainer — töxtatadi va öçirilişini kutadi (--rm fonda öçiradi; volume larni şundan keyin öçirsa böladi).
func (a *Agent) removeContainer(ctx context.Context, o *devOp, name string) error {
	if a.containerRunning(ctx, name) {
		if err := a.devDocker(ctx, o, "stop", "-t", "10", name); err != nil {
			return err
		}
	}
	for i := 0; i < 50; i++ {
		if _, err := a.devDockerOut(ctx, "inspect", "-f", "{{.Id}}", name); err != nil {
			return nil
		}
		_ = a.devDocker(ctx, nil, "rm", "-f", name)
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("konteyner öçmadi")
}

// devReset — konteyner, uning volume lari (iş nusxasi ham) va holati öçadi.
func (a *Agent) devReset(ctx context.Context, req agentapi.DevRequest) (agentapi.DevStatus, error) {
	name := devName(req.User, req.Folder)
	o, err := a.claim(name)
	if err != nil {
		return agentapi.DevStatus{}, err
	}
	err = a.removeContainer(ctx, o, name)
	if err == nil {
		for _, v := range []string{"_home"} {
			if out, verr := a.devDockerOut(ctx, "volume", "rm", "-f", name+v); verr != nil {
				err = fmt.Errorf("volume %s%s: %v %s", name, v, verr, out)
			}
		}
	}
	if err == nil {
		_ = os.Remove(a.statePath(name))
	}
	o.reset()
	o.done()
	if err != nil {
		a.log.Warn("dev reset", "name", name, "err", err)
		return agentapi.DevStatus{}, failure(agentapi.CodeInternal, "öçirib bölmadi — keyinroq qayta urinib köring")
	}
	return a.devStatus(ctx, req), nil
}

// devWatch — har devCheckEvery: IDE ulanişi bölsa last_active yangilanadi; DevIdle dan köp ulanişsiz yoki
// DevMaxUptime dan köp işlagan konteyner töxtatiladi (volume lar qoladi).
func (a *Agent) devWatch(ctx context.Context) {
	t := time.NewTicker(devCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		out, err := a.devDockerOut(ctx, "ps", "--filter", "label="+devLabel, "--format", "{{.Names}}")
		if err != nil {
			continue
		}
		for _, name := range strings.Fields(out) {
			st, ok := a.readState(name)
			if !ok {
				continue
			}
			now := time.Now().UTC()
			if a.devActive(ctx, name) {
				st.LastActiveAt = now
				_ = a.writeState(name, st)
			}
			idle := now.Sub(st.LastActiveAt) > a.cfg.DevIdle
			old := a.cfg.DevMaxUptime > 0 && now.Sub(st.StartedAt) > a.cfg.DevMaxUptime
			if (idle || old) && !a.op(name).isRunning() {
				a.log.Info("dev konteyner töxtatildi", "name", name, "idle", idle, "uptime", old)
				_ = a.devDocker(ctx, nil, "stop", "-t", "10", name)
			}
		}
	}
}

// stopAt — devWatch töxtatadigan vaqt: oxirgi ulanişdan DevIdle yoki işga tuşgandan DevMaxUptime (qaysi biri oldin).
func (a *Agent) stopAt(st devState) *time.Time {
	t := st.LastActiveAt.Add(a.cfg.DevIdle)
	if a.cfg.DevMaxUptime > 0 {
		if m := st.StartedAt.Add(a.cfg.DevMaxUptime); m.Before(t) {
			t = m
		}
	}
	return &t
}

// devActive — konteynerning 8080 (IDE) portida taşqaridan ESTABLISHED ulaniş bormi.
func (a *Agent) devActive(ctx context.Context, name string) bool {
	out, err := a.devDockerOut(ctx, "exec", name, "cat", "/proc/net/tcp", "/proc/net/tcp6")
	if err != nil {
		return false
	}
	return tcpActive(out)
}

// tcpActive — /proc/net/tcp qatorlarida: local port 8080 (1F90, brauzer IDE), holat 01, remote loopback emas.
func tcpActive(s string) bool {
	for line := range strings.SplitSeq(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "01" {
			continue
		}
		_, lport, ok := strings.Cut(f[1], ":")
		raddr, _, _ := strings.Cut(f[2], ":")
		if !ok || lport != "1F90" {
			continue
		}
		switch raddr {
		case "0100007F", "00000000000000000000000001000000", "0000000000000000FFFF00000100007F":
			continue
		}
		return true
	}
	return false
}

func (o *devOp) reset() {
	o.mu.Lock()
	o.buf = nil
	o.mu.Unlock()
}
