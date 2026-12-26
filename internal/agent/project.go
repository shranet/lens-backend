package agent

// Proyekt papkasidan öqiş: repolar, docs repo, db-read.conf, log-read.conf, devbox.json. Fayllar docs
// reponing commit qilingan holatidan (git show HEAD:<yöl>) — işçi nusxadagi saqlanmagan özgarişlar hisobga olinmaydi.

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
	"github.com/shranet/lens-backend/internal/analyst"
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

// repos — papkadagi git repolar: papkaning özi repo bölsa — "." (birinçi), keyin içidagi repolar (bir daraja; masalan
// eskiz-smsv2: workspace repo va uning içida klon qilingan servis repolari).
func repos(dir string) []string {
	var out []string
	if isRepo(dir) {
		out = append(out, ".")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() && repoPattern.MatchString(e.Name()) && isRepo(filepath.Join(dir, e.Name())) {
			out = append(out, e.Name())
		}
	}
	return out
}

// docsCandidates — docs repo qidiruv tartibi: *-docs, keyin *docs (smsdocs), keyin papkaning özi (".").
func docsCandidates(repos []string) []string {
	var dash, plain, root []string
	for _, r := range repos {
		switch {
		case r == ".":
			root = append(root, r)
		case strings.HasSuffix(r, "-docs"):
			dash = append(dash, r)
		case strings.HasSuffix(strings.ToLower(r), "docs"):
			plain = append(plain, r)
		}
	}
	return append(append(dash, plain...), root...)
}

// confPaths — docs repoda fayl qidiriladigan joylar: avval deploy/<nom>, keyin repo ildizi.
func confPaths(file string) []string { return []string{"deploy/" + path.Base(file), path.Base(file)} }

// readConfAny — birinçi topilgan joydagi fayl (hammasida yöq — Present false).
func readConfAny(ctx context.Context, repo, rel, file string) agentapi.Conf {
	for _, f := range confPaths(file) {
		if c := readConf(ctx, repo, rel, f); c.Present {
			return c
		}
	}
	return agentapi.Conf{}
}

// errNotInGit — fayl HEAD da yöq.
var errNotInGit = errors.New("fayl commit qilinmagan")

// gitCmd — proyekt repolari claude (AI) niki: ularning .git/config i agent içida dastur işga tuşira olmasin
// (fsmonitor, hook, yetişmagan obyektni masofadan oliş — ext:: transport). Faqat plumbing buyruqlari (cat-file, ls-tree) —
// filtr/textconv işlatmaydi.
func gitCmd(ctx context.Context, repo string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo, "-c", "safe.directory=*", "-c", "core.fsmonitor=false",
		"-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none")
	return cmd
}

// gitShow — repo HEAD dagi fayl matni (git cat-file blob: textconv va filtrlar yöq).
func gitShow(ctx context.Context, repo, file string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := gitCmd(ctx, repo, "cat-file", "-s", "HEAD:"+file)
	out, err := cmd.Output()
	if err != nil {
		return "", errNotInGit
	}
	if n, _ := strconv.Atoi(strings.TrimSpace(string(out))); n > readconf.MaxSize {
		return "", fmt.Errorf("%s: fayl juda katta", file)
	}
	cmd = gitCmd(ctx, repo, "cat-file", "blob", "HEAD:"+file)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err = cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git cat-file %s: %s", file, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// readConf — commit qilingan fayl Conf körinişida (yöq — Present false).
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

// project — info va qoidalar (agent içida).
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
	if docs := docsCandidates(p.info.Repos); len(docs) > 0 {
		p.info.DocsRepo = docs[0]
		p.docsDir = filepath.Join(dir, docs[0])
	}
	if p.docsDir != "" {
		p.info.DBConf = readConfAny(ctx, p.docsDir, p.info.DocsRepo, readconf.DBPath)
		if p.info.DBConf.Present && p.info.DBConf.Error == "" {
			if p.db, err = readconf.ParseDB(p.info.DBConf.Text); err != nil {
				p.info.DBConf.Error = err.Error()
			} else {
				p.info.DBs = p.db.DBs
			}
		}
		p.info.LogConf = readConfAny(ctx, p.docsDir, p.info.DocsRepo, readconf.LogPath)
		if p.info.LogConf.Present && p.info.LogConf.Error == "" {
			if lc, err := readconf.ParseLog(p.info.LogConf.Text); err != nil {
				p.info.LogConf.Error = err.Error()
			} else {
				p.info.LogProject = lc.Project
			}
		}
		// deploy.json project.name — log-read.conf tekşiruvi uçun (serverdagi /opt/<nom>); yöq yoki xato — böş.
		if c := readConfAny(ctx, p.docsDir, p.info.DocsRepo, deployJSONPath); c.Present && c.Error == "" {
			text := c.Text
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
	if p.docsDir != "" {
		p.info.AskIgnore = readConf(ctx, p.docsDir, p.info.DocsRepo, analyst.IgnoreFile)
	}
	a.loadDevbox(ctx, p)
	return p, nil
}

// loadDevbox — devbox.json: avval *-docs repolar (alifbo böyiça), keyin papka özi repo bölsa uning ildizi.
func (a *Agent) loadDevbox(ctx context.Context, p *project) {
	for _, r := range docsCandidates(p.info.Repos) {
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
	out, err := gitCmd(ctx, repo, "ls-tree", "--name-only", "HEAD").Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}
