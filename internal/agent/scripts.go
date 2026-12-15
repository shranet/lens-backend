package agent

// Skriptlar papkasi (owner nazoratida) va agentdagi namuna (remoteFS) soliştiruvi: «Tizim holati» sahifasi va health.

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
)

const (
	maxDiff   = 64 << 10
	maxScript = 1 << 20
)

// scriptNameRE — körib çiqiş sahifasi faqat şu nomlarni öqiydi (yöl ajratgiç, nuqta bilan boşlaniş yöq).
var scriptNameRE = regexp.MustCompile(`^[a-z0-9_]+\.sh$`)

// scriptRoles — har fayl nima uçun kerak (owner körib çiqişda: qaysi tugma qaysi skriptni işlatadi).
var scriptRoles = map[string]string{
	"cmd_server_check.sh":     "Serverlar → «Ulaniş»: OS, root, PostgreSQL, docker, Redis, deploy_readonly holati (faqat öqiydi)",
	"cmd_readonly_set.sh":     "db-read «Qöllaş» 1-qadam: deploy_readonly rolini parolsiz yaratadi/tiklaydi",
	"cmd_readonly_grants.sh":  "db-read «Qöllaş» 2-qadam: pg_hba bloki va ustun darajasidagi GRANT",
	"cmd_readonly_session.sh": "Har DB sörovi oldidan: 10 daqiqalik parol (VALID UNTIL)",
	"cmd_logs_read.sh":        "Loglar / prod_logs: manbalarni öqiydi, sirlarni maskalaydi",
	"cmd_graylog_read.sh":     "prod_logs graylog: /etc/slens/graylog/<loyiha>.token (bitta yoki har manzilga token) bilan Graylog qidiruvi (GET universal, group_by — POST views/search/sync)",
	"base.sh":                 "Umumiy yordamçilar (hamma buyruqlar)",
	"pg.sh":                   "PostgreSQL: deploy_readonly roli, pg_hba, GRANT",
	"pg_host.sh":              "Host dagi PostgreSQL ga ulaniş (psql)",
	"logs.sh":                 "Log mantiqi va maskalaş",
	"logs_vds.sh":             "Log fayllari qayerda (nginx, PG, Redis)",
	"redis.sh":                "Redis yordamçilari",
	"redis_host.sh":           "Host dagi Redis ga ulaniş",
}

// scripts — har fayl holati: namunada bor, papkada yöq — missing; farq — differs (diff bilan); papkada ortiqça —
// extra. Tartib — nom böyiça.
func (a *Agent) scripts(ctx context.Context) agentapi.Scripts {
	res := agentapi.Scripts{Dir: a.cfg.ScriptsDir, Files: []agentapi.ScriptFile{}}
	embedded, _ := fs.Glob(remoteFS, "remote/*")
	names := map[string]bool{}
	for _, e := range embedded {
		names[filepath.Base(e)] = true
	}
	if entries, err := os.ReadDir(a.cfg.ScriptsDir); err == nil {
		for _, e := range entries {
			if !names[e.Name()] && !e.IsDir() {
				res.Files = append(res.Files, agentapi.ScriptFile{Name: e.Name(), Role: scriptRoles[e.Name()], Status: agentapi.ScriptExtra})
			}
		}
	}
	for _, e := range embedded {
		name := filepath.Base(e)
		want, _ := remoteFS.ReadFile(e)
		f := agentapi.ScriptFile{Name: name, Role: scriptRoles[name], Status: agentapi.ScriptOK}
		got, err := os.ReadFile(filepath.Join(a.cfg.ScriptsDir, name))
		switch {
		case err != nil:
			f.Status = agentapi.ScriptMissing
		case !bytes.Equal(got, want):
			f.Status = agentapi.ScriptDiffers
			f.Diff = unifiedDiff(ctx, name, want, filepath.Join(a.cfg.ScriptsDir, name))
		}
		res.Files = append(res.Files, f)
	}
	slices.SortFunc(res.Files, func(x, y agentapi.ScriptFile) int { return strings.Compare(x.Name, y.Name) })
	return res
}

// script — bitta fayl: papkadagi va namunadagi matn, holat va diff. Nom — scriptNameRE va ikki tomondan birida bor
// bölişi kerak, aks holda not_found.
func (a *Agent) script(ctx context.Context, name string) (agentapi.ScriptDetail, error) {
	notFound := failure(agentapi.CodeNotFound, "Bunday skript yöq.")
	if !scriptNameRE.MatchString(name) {
		return agentapi.ScriptDetail{}, notFound
	}
	d := agentapi.ScriptDetail{Name: name, Role: scriptRoles[name]}
	if raw, err := remoteFS.ReadFile("remote/" + name); err == nil {
		s := strings.ToValidUTF8(string(raw), "?")
		d.Reference = &s
	}
	path := filepath.Join(a.cfg.ScriptsDir, name)
	var installed []byte
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
		raw, err := readLimited(path, maxScript)
		if err != nil {
			return d, err
		}
		installed = raw
		s := strings.ToValidUTF8(string(raw), "?")
		if len(raw) >= maxScript {
			s += "\n… (qisqartirildi)\n"
		}
		d.Installed = &s
	}
	switch {
	case d.Reference == nil && d.Installed == nil:
		return agentapi.ScriptDetail{}, notFound
	case d.Reference == nil:
		d.Status = agentapi.ScriptExtra
	case d.Installed == nil:
		d.Status = agentapi.ScriptMissing
	case bytes.Equal(installed, []byte(*d.Reference)) && len(installed) < maxScript:
		d.Status = agentapi.ScriptOK
	default:
		d.Status = agentapi.ScriptDiffers
		ref, _ := remoteFS.ReadFile("remote/" + name)
		d.Diff = unifiedDiff(ctx, name, ref, path)
	}
	return d, nil
}

// readLimited — fayl boşi, köpi bilan limit bayt.
func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b bytes.Buffer
	_, err = b.ReadFrom(io.LimitReader(f, limit))
	return b.Bytes(), err
}

// unifiedDiff — `diff -u namuna papka` (busybox yoki GNU diff), köpi bilan maxDiff bayt.
func unifiedDiff(ctx context.Context, name string, want []byte, have string) string {
	dir, err := os.MkdirTemp("", "slens-diff-")
	if err != nil {
		return "diff: " + err.Error()
	}
	defer os.RemoveAll(dir)
	ref := filepath.Join(dir, name)
	if err := os.WriteFile(ref, want, 0o600); err != nil {
		return "diff: " + err.Error()
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "diff", "-u", "-L", "namuna/"+name, "-L", "papka/"+name, ref, have)
	var out bytes.Buffer
	cmd.Stdout = &limitWriter{buf: &out, left: maxDiff}
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return "diff işga tuşmadi: " + err.Error()
		}
	}
	s := out.String()
	if out.Len() >= maxDiff {
		s += "\n… (qisqartirildi)\n"
	}
	return strings.ToValidUTF8(s, "?")
}

// scriptsCheck — health uçun: hamma namuna fayllari papkada bor va bir xil.
func (a *Agent) scriptsCheck(ctx context.Context) agentapi.Check {
	c := agentapi.Check{Name: "scripts", OK: true}
	var differs, missing []string
	for _, f := range a.scripts(ctx).Files {
		switch f.Status {
		case agentapi.ScriptDiffers:
			differs = append(differs, f.Name)
		case agentapi.ScriptMissing:
			missing = append(missing, f.Name)
		}
	}
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "yöq: "+strings.Join(missing, ", "))
	}
	if len(differs) > 0 {
		parts = append(parts, "farq qiladi: "+strings.Join(differs, ", "))
	}
	if len(parts) == 0 {
		c.Detail = a.cfg.ScriptsDir + ": hamma skriptlar namuna bilan bir xil"
		return c
	}
	c.OK = false
	c.Detail = a.cfg.ScriptsDir + ": " + strings.Join(parts, "; ") + " — «Tizim holati» dagi buyruq bilan köçiring"
	return c
}
