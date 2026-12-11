package agent

// Dev konteynerlar: har (user, proyekt) — alohida konteyner va volume lar (ish nusxasi, /root, sshd host kaliti).
// Image va IDE tóplami — ruvex-lens devspec (devbox.sh bilan bir xil), devbox.json dan. Konteyner "docker run -d --rm":
// tóxtasa óçadi, hamma holat volume larda qoladi. Portlar faqat DevHostIP da (Tailscale); IDE parolsiz.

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
	devPrefix     = "slens-dev-"
	devLabel      = "uz.shranet.slens.dev"
	devImageRepo  = "slens-dev/devbox"
	sshPortMin    = 25000
	idePortMin    = 26000
	portSpan      = 1000
	devCheckEvery = 5 * time.Minute
	logRing       = 64 << 10
	logTailBytes  = 6 << 10
)

var (
	userPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
	keyPattern  = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com) [A-Za-z0-9+/]+={0,3}( [^[:cntrl:]]*)?$`)
	urlPattern  = regexp.MustCompile(`^[A-Za-z0-9@:/._~+-]{1,300}$`)
)

// devState — /state/dev/<nom>.json.
type devState struct {
	User          string    `json:"user"`
	Folder        string    `json:"folder"`
	SSHPort       int       `json:"ssh_port"`
	IDEPort       int       `json:"ide_port,omitempty"`
	Image         string    `json:"image"`
	IDEVersion    string    `json:"ide_version,omitempty"`
	WorkspaceFile string    `json:"workspace_file,omitempty"`
	Cloned        bool      `json:"cloned"`
	StartedAt     time.Time `json:"started_at"`
	LastActiveAt  time.Time `json:"last_active_at"`
	Error         string    `json:"error,omitempty"`
}

// devOp — davom etayotgan ish (build, klon, ishga tuşiriş).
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

// devs — xotiradagi holat: oplar va qulf (bitta nom — bitta ish).
type devs struct {
	mu    sync.Mutex
	ops   map[string]*devOp
	build sync.Mutex // bir vaqtda bitta image/tóplam qurilişi (HDD)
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

// docker — docker CLI (shranet ning rootless docker i, DOCKER_HOST).
func (a *Agent) docker(ctx context.Context, out io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if out != nil {
		cmd.Stdout, cmd.Stderr = out, out
	}
	setGroup(cmd)
	return cmd.Run()
}

func (a *Agent) dockerOut(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	setGroup(cmd)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func (a *Agent) containerRunning(ctx context.Context, name string) bool {
	s, err := a.dockerOut(ctx, "inspect", "-f", "{{.State.Status}}", name)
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

// claim — nom bo'yicha ish boşlanadi (boşqasi ketayotgan bólsa — band).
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
		s.SSHHost = a.cfg.DevPublicHost
		s.SSHPort = st.SSHPort
		if !st.StartedAt.IsZero() {
			s.StartedAt = &st.StartedAt
		}
		if !st.LastActiveAt.IsZero() {
			s.LastActiveAt = &st.LastActiveAt
		}
		host := req.Folder + "-" + req.User + "-dev"
		s.SSHConfig = fmt.Sprintf("Host %s\n  HostName %s\n  Port %d\n  User root\n  ForwardAgent no\n  IdentitiesOnly yes\n",
			host, a.cfg.DevPublicHost, st.SSHPort)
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

// running — hozir ishlayotgan dev konteynerlar soni.
func (a *Agent) runningCount(ctx context.Context) int {
	out, err := a.dockerOut(ctx, "ps", "-q", "--filter", "label="+devLabel)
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
	var keys []string
	for _, k := range req.SSHKeys {
		k = strings.TrimSpace(k)
		if !keyPattern.MatchString(k) {
			return agentapi.DevStatus{}, failure(agentapi.CodeRejected, "SSH kalit yaroqsiz")
		}
		keys = append(keys, k)
	}
	p, err := a.loadProject(ctx, req.Folder)
	if err != nil {
		return agentapi.DevStatus{}, err
	}
	if !p.info.Devbox.Present {
		return agentapi.DevStatus{}, failure(agentapi.CodeNoDevbox, "devbox.json yóq — proyekt sessiyasiga «devbox.json yoz» deng.")
	}
	if p.info.Devbox.Error != "" {
		return agentapi.DevStatus{}, failure(agentapi.CodeConfigInvalid, "devbox.json xato: "+p.info.Devbox.Error)
	}
	if a.containerRunning(ctx, name) {
		return a.devStatus(ctx, req), nil
	}
	if n := a.runningCount(ctx); n >= a.cfg.DevMaxRunning {
		return agentapi.DevStatus{}, failure(agentapi.CodeBusy, fmt.Sprintf("Bir vaqtda kópi bilan %d ta dev konteyner — keyinroq urinib kóring.", a.cfg.DevMaxRunning))
	}
	if mem := devspec.DevMemory(p.devbox); memAvailableMB() < mem {
		return agentapi.DevStatus{}, failure(agentapi.CodeBusy, fmt.Sprintf("Kompyuterda bo'ş xotira yetarli emas (%d MB kerak).", mem))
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
		if err := a.devUp(ctx, o, p, name, keys, &st); err != nil {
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

// devUp — image, IDE tóplami, kalitlar, klon, konteyner.
func (a *Agent) devUp(ctx context.Context, o *devOp, p *project, name string, keys []string, st *devState) error {
	c := p.devbox
	image := devImageRepo + ":" + devspec.Hash(c)
	if err := a.ensureImage(ctx, o, c, image); err != nil {
		return err
	}
	ideVer := devspec.IDEBundleVersion(c)
	if ideVer != "" {
		if err := a.ensureBundle(ctx, o, c, ideVer); err != nil {
			return err
		}
	}
	keysDir := filepath.Join(a.cfg.StateDir, "keys", name)
	if err := os.MkdirAll(keysDir, 0o755); err != nil {
		return err
	}
	_ = os.Chmod(keysDir, 0o755)
	body := strings.Join(keys, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.WriteFile(filepath.Join(keysDir, "authorized_keys"), []byte(body), 0o644); err != nil {
		return err
	}
	if len(keys) == 0 {
		o.logf("DIQQAT: profilda SSH kalit yóq — SSH işlamaydi (faqat IDE)")
	}
	st.Image, st.IDEVersion, st.WorkspaceFile = image, ideVer, p.workspaceFile
	if !st.Cloned {
		if err := a.cloneWorkspace(ctx, o, p, name, image); err != nil {
			return err
		}
		st.Cloned = true
	}
	mem := strconv.Itoa(devspec.DevMemory(c)) + "m"
	for attempt := 0; attempt < 6; attempt++ {
		if st.SSHPort == 0 || attempt > 0 {
			a.pickPorts(name, st, ideVer != "")
		}
		if ideVer == "" {
			st.IDEPort = 0
		}
		if err := a.writeState(name, *st); err != nil {
			return err
		}
		args := []string{"run", "-d", "--rm", "--name", name,
			"--hostname", strings.TrimSuffix(cutLen(p.info.Folder+"-"+st.User, 59), "-") + "-dev",
			"--init", "--memory", mem, "--memory-swap", mem, "--cpus", "2", "--pids-limit", "4096",
			"--security-opt", "no-new-privileges:true",
			"--label", devLabel + "=" + name, "--label", devLabel + ".user=" + st.User, "--label", devLabel + ".folder=" + st.Folder,
			"-p", fmt.Sprintf("%s:%d:22", a.cfg.DevHostIP, st.SSHPort),
			"--mount", "type=volume,src=" + name + "_ws,dst=" + devspec.WorkspaceDir,
			"--mount", "type=volume,src=" + name + "_home,dst=" + devspec.HomeDir,
			"--mount", "type=volume,src=" + name + "_hostkeys,dst=" + devspec.HostKeysDir,
			"--mount", "type=volume,src=" + a.cfg.StateVolume + ",dst=" + devspec.AuthorizedKeysDir + ",volume-subpath=keys/" + name + ",readonly",
		}
		if ideVer != "" {
			args = append(args, "-p", fmt.Sprintf("%s:%d:%d", a.cfg.DevHostIP, st.IDEPort, devspec.IDEContainerPort),
				"--mount", "type=volume,src="+a.cfg.StateVolume+",dst="+devspec.IDEMountDir+",volume-subpath=ide/"+ideVer+",readonly")
		}
		args = append(args, image)
		o.logf("== konteyner: %s (SSH %d, IDE %d)", name, st.SSHPort, st.IDEPort)
		var out strings.Builder
		err := a.docker(ctx, io.MultiWriter(o, &out), args...)
		if err == nil {
			now := time.Now().UTC()
			st.StartedAt, st.LastActiveAt = now, now
			o.logf("tayyor")
			return nil
		}
		if !strings.Contains(out.String(), "already allocated") && !strings.Contains(out.String(), "address already in use") {
			return fmt.Errorf("konteyner ishga tuşmadi: %w", err)
		}
		o.logf("port band — boşqasi tanlanadi")
	}
	return errors.New("bo'ş port topilmadi")
}

func cutLen(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// pickPorts — boşqa dev konteynerlar holatida bólmagan tasodifiy portlar.
func (a *Agent) pickPorts(name string, st *devState, ide bool) {
	used := map[int]bool{}
	entries, _ := os.ReadDir(filepath.Join(a.cfg.StateDir, "dev"))
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || n == name {
			continue
		}
		if other, ok := a.readState(n); ok {
			used[other.SSHPort-sshPortMin] = true
			if other.IDEPort != 0 {
				used[other.IDEPort-idePortMin] = true
			}
		}
	}
	for {
		i := rand.IntN(portSpan)
		if !used[i] {
			st.SSHPort = sshPortMin + i
			if ide {
				st.IDEPort = idePortMin + i
			}
			return
		}
	}
}

// ensureImage — dev image (yóq bólsa — devspec build konteksti bilan).
func (a *Agent) ensureImage(ctx context.Context, o *devOp, c devspec.Config, image string) error {
	if _, err := a.dockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	a.dev.build.Lock()
	defer a.dev.build.Unlock()
	if _, err := a.dockerOut(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	dir, err := writeContext(filepath.Join(a.cfg.StateDir, "build"), "image-", devspec.BuildFiles(c))
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	o.logf("== dev image quriladi: %s (bir necha daqiqa)", image)
	if err := a.docker(ctx, o, "build", "--progress=plain", "-t", image, "--label", devLabel+".image=1", dir); err != nil {
		return fmt.Errorf("dev image qurilmadi: %w", err)
	}
	return nil
}

// ensureBundle — IDE tóplami /state/ide/<versiya> da (dev konteynerga volume-subpath bilan faqat óqiş uçun ulanadi).
func (a *Agent) ensureBundle(ctx context.Context, o *devOp, c devspec.Config, ver string) error {
	dst := filepath.Join(a.cfg.StateDir, "ide", ver)
	if _, err := os.Stat(filepath.Join(dst, "start")); err == nil {
		return nil
	}
	a.dev.build.Lock()
	defer a.dev.build.Unlock()
	if _, err := os.Stat(filepath.Join(dst, "start")); err == nil {
		return nil
	}
	dir, err := writeContext(filepath.Join(a.cfg.StateDir, "build"), "ide-", devspec.IDEBundleFiles(c))
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tmp := dst + ".tmp"
	_ = os.RemoveAll(tmp)
	o.logf("== IDE tóplami quriladi: %s (bir necha daqiqa)", ver)
	if err := a.docker(ctx, o, "build", "--progress=plain", "--output", "type=local,dest="+tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("IDE tóplami qurilmadi: %w", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "start")); err != nil {
		_ = os.RemoveAll(tmp)
		return errors.New("IDE tóplami: start yóq")
	}
	return os.Rename(tmp, dst)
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

// cloneWorkspace — proyekt papkasidagi har repo ish nusxasi volume iga (manba faqat óqiş, tarmoqsiz). origin —
// reponing óz remote i; papkaning ózi ózgarmaydi.
func (a *Agent) cloneWorkspace(ctx context.Context, o *devOp, p *project, name, image string) error {
	var script strings.Builder
	script.WriteString("set -eu\nexport GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'\n")
	for _, r := range p.info.Repos {
		src, dst := "/src/"+r, devspec.WorkspaceDir+"/"+r
		if r == "." {
			src, dst = "/src", devspec.WorkspaceDir
		}
		url := a.originURL(ctx, filepath.Join(p.dir, r))
		fmt.Fprintf(&script, "if [ ! -e '%s/.git' ]; then echo '== klon: %s'; git clone -q '%s' '%s'", dst, r, src, dst)
		if url != "" {
			fmt.Fprintf(&script, " && git -C '%s' remote set-url origin '%s'", dst, url)
		}
		script.WriteString("; fi\n")
	}
	o.logf("== ish nusxasi: %d ta repo", len(p.info.Repos))
	err := a.docker(ctx, o, "run", "--rm", "--network", "none", "--entrypoint", "sh",
		"--label", devLabel+".clone=1",
		"--mount", "type=volume,src="+name+"_ws,dst="+devspec.WorkspaceDir,
		"--mount", "type=bind,src="+p.dir+",dst=/src,readonly",
		image, "-c", script.String())
	if err != nil {
		return fmt.Errorf("repolar klon qilinmadi: %w", err)
	}
	return nil
}

func (a *Agent) originURL(ctx context.Context, repo string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "-c", "safe.directory=*", "config", "--get", "remote.origin.url").Output()
	url := strings.TrimSpace(string(out))
	if err != nil || !urlPattern.MatchString(url) {
		return ""
	}
	return url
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
		return agentapi.DevStatus{}, failure(agentapi.CodeInternal, "tóxtatib bólmadi")
	}
	return a.devStatus(ctx, req), nil
}

// removeContainer — tóxtatadi va óçirilişini kutadi (--rm fonda óçiradi; volume larni şundan keyin óçirsa bóladi).
func (a *Agent) removeContainer(ctx context.Context, o *devOp, name string) error {
	if a.containerRunning(ctx, name) {
		if err := a.docker(ctx, o, "stop", "-t", "10", name); err != nil {
			return err
		}
	}
	for i := 0; i < 50; i++ {
		if _, err := a.dockerOut(ctx, "inspect", "-f", "{{.Id}}", name); err != nil {
			return nil
		}
		_ = a.docker(ctx, nil, "rm", "-f", name)
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("konteyner óçmadi")
}

// devReset — konteyner, uning volume lari (ish nusxasi ham) va holati óçadi.
func (a *Agent) devReset(ctx context.Context, req agentapi.DevRequest) (agentapi.DevStatus, error) {
	name := devName(req.User, req.Folder)
	o, err := a.claim(name)
	if err != nil {
		return agentapi.DevStatus{}, err
	}
	err = a.removeContainer(ctx, o, name)
	if err == nil {
		for _, v := range []string{"_ws", "_home", "_hostkeys"} {
			if out, verr := a.dockerOut(ctx, "volume", "rm", "-f", name+v); verr != nil {
				err = fmt.Errorf("volume %s%s: %v %s", name, v, verr, out)
			}
		}
	}
	if err == nil {
		_ = os.RemoveAll(filepath.Join(a.cfg.StateDir, "keys", name))
		_ = os.Remove(a.statePath(name))
	}
	o.reset()
	o.done()
	if err != nil {
		a.log.Warn("dev reset", "name", name, "err", err)
		return agentapi.DevStatus{}, failure(agentapi.CodeInternal, "óçirib bólmadi — keyinroq qayta urinib kóring")
	}
	return a.devStatus(ctx, req), nil
}

// devWatch — har devCheckEvery: SSH/IDE ulanişi bólsa last_active yangilanadi; DevIdle dan kóp ulanişsiz yoki
// DevMaxUptime dan kóp ishlagan konteyner tóxtatiladi (volume lar qoladi).
func (a *Agent) devWatch(ctx context.Context) {
	t := time.NewTicker(devCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		out, err := a.dockerOut(ctx, "ps", "--filter", "label="+devLabel, "--format", "{{.Names}}")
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
				a.log.Info("dev konteyner tóxtatildi", "name", name, "idle", idle, "uptime", old)
				_ = a.docker(ctx, nil, "stop", "-t", "10", name)
			}
		}
	}
}

// stopAt — devWatch tóxtatadigan vaqt: oxirgi ulanişdan DevIdle yoki işga tuşgandan DevMaxUptime (qaysi biri oldin).
func (a *Agent) stopAt(st devState) *time.Time {
	t := st.LastActiveAt.Add(a.cfg.DevIdle)
	if a.cfg.DevMaxUptime > 0 {
		if m := st.StartedAt.Add(a.cfg.DevMaxUptime); m.Before(t) {
			t = m
		}
	}
	return &t
}

// devActive — konteynerning 22 yoki 8080 portida tashqaridan ESTABLISHED ulaniş bormi.
func (a *Agent) devActive(ctx context.Context, name string) bool {
	out, err := a.dockerOut(ctx, "exec", name, "cat", "/proc/net/tcp", "/proc/net/tcp6")
	if err != nil {
		return false
	}
	return tcpActive(out)
}

// tcpActive — /proc/net/tcp qatorlarida: local port 22 (0016) yoki 8080 (1F90), holat 01, remote loopback emas.
func tcpActive(s string) bool {
	for line := range strings.SplitSeq(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "01" {
			continue
		}
		_, lport, ok := strings.Cut(f[1], ":")
		raddr, _, _ := strings.Cut(f[2], ":")
		if !ok || (lport != "0016" && lport != "1F90") {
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
