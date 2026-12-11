package agent

// «Qóllaş»: serverda deploy_readonly rol va ruxsatlar (ruvex-deploy pg_ro.sh --project mantiǵi). Rol server başiga
// bitta, şuning uçun şu serverdagi boşqa proyektlarning qóllangan qoidalari ham birlaştiriladi; ulardan birortasida
// bypass_rls bólsa — rol BYPASSRLS. Proyektning óz db-read.conf i — git HEAD dan, admin kórgan sha bilan bir xil
// bólişi şart.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/readconf"
)

const applyTimeout = 5 * time.Minute

func (a *Agent) handleApply(ctx context.Context, req agentapi.ApplyRequest) (agentapi.ApplyResult, error) {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	srv, err := checkServer(req.Server)
	if err != nil {
		return agentapi.ApplyResult{}, err
	}
	p, err := a.loadProject(ctx, req.Folder)
	if err != nil {
		return agentapi.ApplyResult{}, err
	}
	if !p.info.DBConf.Present || p.info.DBConf.Error != "" {
		return agentapi.ApplyResult{}, failure(agentapi.CodeConfigInvalid, "db-read.conf yóq yoki xato: "+p.info.DBConf.Error)
	}
	if req.SHA != p.info.DBConf.SHA {
		return agentapi.ApplyResult{}, failure(agentapi.CodeChanged, "db-read.conf orada ózgardi — sahifani yangilab, qayta kóring.")
	}
	rules := slices.Clone(p.db.Rules)
	bypass := p.db.Bypass
	var log strings.Builder
	for _, other := range req.Others {
		if other.Folder == req.Folder || !ValidFolder(other.Folder) {
			continue
		}
		oc, err := readconf.ParseDB(other.Text)
		if err != nil {
			fmt.Fprintf(&log, "DIQQAT: %s ning qóllangan db-read.conf i xato — hisobga olinmadi: %s\n", other.Folder, err)
			continue
		}
		rules = append(rules, oc.Rules...)
		bypass = bypass || oc.Bypass
		fmt.Fprintf(&log, "Şu serverdagi %s qoidalari ham qóşildi\n", other.Folder)
	}
	slices.Sort(rules)
	rules = slices.Compact(rules)
	bp := "0"
	if bypass {
		bp = "1"
		log.WriteString("deploy_readonly BYPASSRLS (bypass_rls)\n")
	}
	res := agentapi.ApplyResult{SHA: p.info.DBConf.SHA, Text: p.info.DBConf.Text}
	// Skriptlar rol parolini almaştiradi (sinov uçun vaqtinçalik) — keşdagi sessiya paroli endi işlamaydi.
	defer a.creds.drop(srv.addr())
	steps := []struct {
		cmd  string
		data map[string]string
		args []string
	}{
		{"readonly_set", nil, []string{bp}},
		{"readonly_grants", map[string]string{"QOIDALAR": strings.Join(rules, "\n")}, nil},
	}
	for _, s := range steps {
		fmt.Fprintf(&log, "== %s\n", s.cmd)
		run, err := a.runRemote(ctx, srv, s.cmd, libsPG, s.data, s.args...)
		if err != nil {
			if f, ok := err.(*agentapi.Failure); ok {
				return agentapi.ApplyResult{}, f
			}
			fmt.Fprintf(&log, "XATO: %v\n", err)
			res.Output = log.String()
			return res, nil
		}
		log.WriteString(run.stdout)
		if run.stderr != "" {
			log.WriteString(tail(run.stderr, 4000))
		}
		if run.code != 0 {
			if run.code == 255 {
				log.WriteString(sshFail(run.stderr).Message + "\n")
			}
			fmt.Fprintf(&log, "XATO: %s — kod %d\n", s.cmd, run.code)
			res.Output = log.String()
			return res, nil
		}
	}
	res.OK = true
	res.Output = log.String()
	return res, nil
}
