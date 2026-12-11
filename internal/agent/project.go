package agent

// Proyekt papkasidan óqiş: repolar, docs repo, db-read.conf, log-read.conf, devbox.json. Fayllar docs
// reponing commit qilingan holatidan (git show HEAD:<yól>) — işçi nusxadagi saqlanmagan ózgarişlar hisobga olinmaydi.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/devspec"
)

const (
	maxConfFile = 64 << 10
	gitTimeout  = 10 * time.Second
	dbConfPath  = "deploy/db-read.conf"
	logConfPath = "deploy/log-read.conf"
	devboxFile  = "devbox.json"
)

var (
	// folderPattern — ruvex-deploy loyiha_nomi_togrimi bilan bir xil.
	folderPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	pgNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
)

// ValidFolder — proyekt papkasi nomi.
func ValidFolder(s string) bool { return folderPattern.MatchString(s) }

// folders — proyektlar papkasidagi papkalar (alifbo tartibida).
func (a *Agent) folders() ([]string, error) {
	entries, err := os.ReadDir(a.cfg.ProjectsDir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && ValidFolder(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func (a *Agent) folderPath(folder string) (string, error) {
	if !ValidFolder(folder) {
		return "", &agentapi.Failure{Code: agentapi.CodeRejected, Message: "proyekt papkasi nomi yaroqsiz"}
	}
	p := filepath.Join(a.cfg.ProjectsDir, folder)
	info, err := os.Lstat(p)
	if err != nil || !info.IsDir() {
		return "", &agentapi.Failure{Code: agentapi.CodeNotConfigured, Message: "proyekt papkasi topilmadi: " + folder}
	}
	return p, nil
}

func isRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// repos — papkadagi git repolar; papkaning ózi repo bólsa — ".".
func repos(dir string) []string {
	if isRepo(dir) {
		return []string{"."}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && repoPattern.MatchString(e.Name()) && isRepo(filepath.Join(dir, e.Name())) {
			out = append(out, e.Name())
		}
	}
	return out
}

// errNotInGit — fayl HEAD da yóq.
var errNotInGit = errors.New("fayl commit qilinmagan")

// gitShow — repo HEAD dagi fayl matni.
func gitShow(ctx context.Context, repo, file string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "-c", "safe.directory=*", "cat-file", "-s", "HEAD:"+file)
	out, err := cmd.Output()
	if err != nil {
		return "", errNotInGit
	}
	if n, _ := strconv.Atoi(strings.TrimSpace(string(out))); n > maxConfFile {
		return "", fmt.Errorf("%s: fayl juda katta", file)
	}
	cmd = exec.CommandContext(ctx, "git", "-C", repo, "-c", "safe.directory=*", "show", "HEAD:"+file)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err = cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git show %s: %s", file, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// readConf — commit qilingan fayl Conf kórinişida (yóq — Present false).
func readConf(ctx context.Context, repo, rel, file string) agentapi.Conf {
	text, err := gitShow(ctx, repo, file)
	switch {
	case errors.Is(err, errNotInGit):
		return agentapi.Conf{}
	case err != nil:
		return agentapi.Conf{Present: true, Path: path.Join(rel, file), Error: err.Error()}
	}
	return agentapi.Conf{Present: true, Path: path.Join(rel, file), Text: text, SHA: sha(text)}
}

// project — info va qoidalar (agent ichida).
type project struct {
	info    agentapi.ProjectInfo
	dir     string
	docsDir string
	db      dbConf
	devbox  devspec.Config
	// workspaceFile — devbox.json yonidagi *.code-workspace (papkaga nisbatan).
	workspaceFile string
}

func (a *Agent) loadProject(ctx context.Context, folder string) (*project, error) {
	dir, err := a.folderPath(folder)
	if err != nil {
		return nil, err
	}
	p := &project{dir: dir, info: agentapi.ProjectInfo{Folder: folder, Repos: repos(dir)}}
	var docs []string
	for _, r := range p.info.Repos {
		if r == "." || strings.HasSuffix(r, "-docs") {
			docs = append(docs, r)
		}
	}
	if len(docs) > 0 {
		p.info.DocsRepo = docs[0]
		p.docsDir = filepath.Join(dir, docs[0])
	}
	if p.docsDir != "" {
		p.info.DBConf = readConf(ctx, p.docsDir, p.info.DocsRepo, dbConfPath)
		if p.info.DBConf.Present && p.info.DBConf.Error == "" {
			if p.db, err = parseDBConf(p.info.DBConf.Text); err != nil {
				p.info.DBConf.Error = err.Error()
			} else {
				p.info.DBs = p.db.dbs
			}
		}
		p.info.LogConf = readConf(ctx, p.docsDir, p.info.DocsRepo, logConfPath)
		if p.info.LogConf.Present && p.info.LogConf.Error == "" {
			if p.info.LogProject, err = parseLogConf(p.info.LogConf.Text); err != nil {
				p.info.LogConf.Error = err.Error()
			}
		}
	}
	a.loadDevbox(ctx, p)
	return p, nil
}

// dbConf — db-read.conf (global CLAUDE.md formati; ruvex-deploy pg_ro.sh config_oqi bilan bir xil qoidalar). server
// qatori qabul qilinadi va e'tiborsiz qoladi: server — admin biriktirgani (slens bazasi).
type dbConf struct {
	dbs []string
	// rules — postgresql_readonly_grants qatorlari: "db X", "hide X S T U", "open X v|m|f S N" (hide * — har baza).
	rules  []string
	bypass bool
}

func nameOrStar(s string) bool { return s == "*" || pgNamePattern.MatchString(s) }

func parseDBConf(text string) (dbConf, error) {
	var c dbConf
	type pending struct {
		kind string
		db   string
		rest string
	}
	var ps []pending
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		line, _, _ = strings.Cut(line, "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "server":
		case "bypass_rls":
			if len(f) != 1 || c.bypass {
				return c, fmt.Errorf("%d-qator: bypass_rls — qiymatsiz, kópi bilan bitta qator", n)
			}
			c.bypass = true
		case "db":
			if len(f) != 2 || !pgNamePattern.MatchString(f[1]) {
				return c, fmt.Errorf("%d-qator: notóǵri db qatori", n)
			}
			if !slices.Contains(c.dbs, f[1]) {
				c.dbs = append(c.dbs, f[1])
			}
		case "hide":
			if len(f) != 3 {
				return c, fmt.Errorf("%d-qator: hide BAZA SXEMA.JADVAL.USTUN", n)
			}
			parts := strings.Split(f[2], ".")
			if len(parts) != 3 || !nameOrStar(f[1]) || !nameOrStar(parts[0]) || !nameOrStar(parts[1]) || !pgNamePattern.MatchString(parts[2]) {
				return c, fmt.Errorf("%d-qator: notóǵri hide: %s", n, strings.Join(f, " "))
			}
			ps = append(ps, pending{"hide", f[1], strings.Join(parts, " ")})
		case "view", "matview", "foreign":
			if len(f) != 3 {
				return c, fmt.Errorf("%d-qator: %s BAZA SXEMA.NOM", n, f[0])
			}
			parts := strings.Split(f[2], ".")
			if len(parts) != 2 || !pgNamePattern.MatchString(f[1]) || !pgNamePattern.MatchString(parts[0]) || !pgNamePattern.MatchString(parts[1]) {
				return c, fmt.Errorf("%d-qator: notóǵri %s: %s", n, f[0], strings.Join(f, " "))
			}
			kind := map[string]string{"view": "v", "matview": "m", "foreign": "f"}[f[0]]
			ps = append(ps, pending{"open", f[1], kind + " " + strings.Join(parts, " ")})
		default:
			return c, fmt.Errorf("%d-qator: nomaʼlum kalit sóz: %s", n, f[0])
		}
	}
	if len(c.dbs) == 0 {
		return c, errors.New("birorta db qatori yóq")
	}
	for _, db := range c.dbs {
		c.rules = append(c.rules, "db "+db)
	}
	for _, p := range ps {
		if p.kind == "hide" && p.db == "*" {
			for _, db := range c.dbs {
				c.rules = append(c.rules, "hide "+db+" "+p.rest)
			}
			continue
		}
		if !slices.Contains(c.dbs, p.db) {
			return c, fmt.Errorf("%s qatoridagi baza db ro'yxatida yóq: %s", p.kind, p.db)
		}
		c.rules = append(c.rules, p.kind+" "+p.db+" "+p.rest)
	}
	return c, nil
}

// parseLogConf — log-read.conf: project NOM (majburiy); server qatori qabul qilinadi va e'tiborsiz qoladi.
func parseLogConf(text string) (projectName string, err error) {
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		line, _, _ = strings.Cut(line, "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "project":
			if len(f) != 2 || projectName != "" || !folderPattern.MatchString(f[1]) {
				return "", fmt.Errorf("%d-qator: notóǵri project", n)
			}
			projectName = f[1]
		case "server":
		default:
			return "", fmt.Errorf("%d-qator: nomaʼlum kalit sóz: %s", n, f[0])
		}
	}
	if projectName == "" {
		return "", errors.New("project qatori yóq")
	}
	return projectName, nil
}

// loadDevbox — devbox.json: avval *-docs repolar (alifbo bo'yicha), keyin papka ózi repo bólsa uning ildizi.
func (a *Agent) loadDevbox(ctx context.Context, p *project) {
	for _, r := range p.info.Repos {
		if r != "." && !strings.HasSuffix(r, "-docs") {
			continue
		}
		repo := filepath.Join(p.dir, r)
		c := readConf(ctx, repo, r, devboxFile)
		if !c.Present {
			continue
		}
		if c.Error == "" {
			cfg, err := devspec.Decode([]byte(c.Text))
			if err == nil {
				err = devspec.Validate(cfg)
			}
			if err != nil {
				c.Error = err.Error()
			} else {
				p.devbox = cfg
			}
		}
		p.info.Devbox = c
		for _, name := range gitListRoot(ctx, repo) {
			if strings.HasSuffix(name, ".code-workspace") {
				p.workspaceFile = path.Join(r, name)
				break
			}
		}
		return
	}
}

// gitListRoot — repo ildizidagi fayllar.
func gitListRoot(ctx context.Context, repo string) []string {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "-c", "safe.directory=*", "ls-tree", "--name-only", "HEAD").Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}
