package agent

// Proyekt papkasidan óqiş: repolar, docs repo, db-read.conf, log-read.conf, devbox.json. Fayllar docs
// reponing commit qilingan holatidan (git show HEAD:<yól>) — işçi nusxadagi saqlanmagan ózgarişlar hisobga olinmaydi.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/devspec"
	"github.com/shranet/lens-backend/internal/readconf"
)

const (
	gitTimeout     = 10 * time.Second
	devboxFile     = "devbox.json"
	deployJSONPath = "deploy/deploy.json"
)

var (
	// folderPattern — ruvex-deploy loyiha_nomi_togrimi bilan bir xil.
	folderPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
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
	if n, _ := strconv.Atoi(strings.TrimSpace(string(out))); n > readconf.MaxSize {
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

// readConf — commit qilingan fayl Conf kórinişida (yóq — Present false).
func readConf(ctx context.Context, repo, rel, file string) agentapi.Conf {
	text, err := gitShow(ctx, repo, file)
	switch {
	case errors.Is(err, errNotInGit):
		return agentapi.Conf{}
	case err != nil:
		return agentapi.Conf{Present: true, Path: path.Join(rel, file), Error: err.Error()}
	}
	return agentapi.Conf{Present: true, Path: path.Join(rel, file), Text: text, SHA: readconf.SHA(text)}
}

// project — info va qoidalar (agent ichida).
type project struct {
	info    agentapi.ProjectInfo
	dir     string
	docsDir string
	db      readconf.DB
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
		p.info.DBConf = readConf(ctx, p.docsDir, p.info.DocsRepo, readconf.DBPath)
		if p.info.DBConf.Present && p.info.DBConf.Error == "" {
			if p.db, err = readconf.ParseDB(p.info.DBConf.Text); err != nil {
				p.info.DBConf.Error = err.Error()
			} else {
				p.info.DBs = p.db.DBs
			}
		}
		p.info.LogConf = readConf(ctx, p.docsDir, p.info.DocsRepo, readconf.LogPath)
		if p.info.LogConf.Present && p.info.LogConf.Error == "" {
			if p.info.LogProject, err = readconf.ParseLog(p.info.LogConf.Text); err != nil {
				p.info.LogConf.Error = err.Error()
			}
		}
		// deploy.json project.name — log-read.conf tekşiruvi uçun (serverdagi /opt/<nom>); yóq yoki xato — bóş.
		if text, err := gitShow(ctx, p.docsDir, deployJSONPath); err == nil {
			var d struct {
				Project struct {
					Name string `json:"name"`
				} `json:"project"`
			}
			if json.Unmarshal([]byte(text), &d) == nil {
				p.info.DeployName = d.Project.Name
			}
		}
	}
	a.loadDevbox(ctx, p)
	return p, nil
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
