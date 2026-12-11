package agent

// Skriptlar papkasi (owner nazoratida) va agentdagi namuna (remoteFS) solişturuvi: «Tizim holati» sahifasi va health.

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
)

const maxDiff = 64 << 10

// scripts — har fayl holati: namunada bor, papkada yóq — missing; farq — differs (diff bilan); papkada ortiqça —
// extra. Tartib — nom bo'yicha.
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
				res.Files = append(res.Files, agentapi.ScriptFile{Name: e.Name(), Status: agentapi.ScriptExtra})
			}
		}
	}
	for _, e := range embedded {
		name := filepath.Base(e)
		want, _ := remoteFS.ReadFile(e)
		f := agentapi.ScriptFile{Name: name, Status: agentapi.ScriptOK}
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

// unifiedDiff — `diff -u namuna papka` (busybox yoki GNU diff), kópi bilan maxDiff bayt.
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
		parts = append(parts, "yóq: "+strings.Join(missing, ", "))
	}
	if len(differs) > 0 {
		parts = append(parts, "farq qiladi: "+strings.Join(differs, ", "))
	}
	if len(parts) == 0 {
		c.Detail = a.cfg.ScriptsDir + ": hamma skriptlar namuna bilan bir xil"
		return c
	}
	c.OK = false
	c.Detail = a.cfg.ScriptsDir + ": " + strings.Join(parts, "; ") + " — «Tizim holati» dagi buyruq bilan kóçiring"
	return c
}
