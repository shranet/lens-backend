package agent

// «Qóllaş»: target serverida deploy_readonly rol va ruxsatlar (ruvex-deploy pg_ro.sh --project mantiği). Rol server
// başiga bitta, şuning uçun şu serverga yozilgan hamma qóşilgan proyektlarning qoidalari birlaştiriladi; ulardan
// birortasida bypass_rls bólsa — rol BYPASSRLS.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
)

const applyTimeout = 5 * time.Minute

func (a *Agent) handleApply(ctx context.Context, req agentapi.ApplyRequest) (agentapi.ApplyResult, error) {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	p, err := a.loadProject(ctx, req.Folder)
	if err != nil {
		return agentapi.ApplyResult{}, err
	}
	if !p.info.DBConf.Present || p.info.DBConf.Error != "" {
		return agentapi.ApplyResult{}, failure(agentapi.CodeConfigInvalid, "db-read.conf yóq yoki xato: "+p.info.DBConf.Error)
	}
	t, err := p.target(req.Target)
	if err != nil {
		return agentapi.ApplyResult{}, err
	}
	server, err := a.resolveServer(ctx, t.Server)
	if err != nil {
		return agentapi.ApplyResult{}, err
	}
	rules := slices.Clone(p.db.rules)
	bypass := p.db.bypass
	var log strings.Builder
	for _, other := range req.Others {
		if other == req.Folder || !ValidFolder(other) {
			continue
		}
		op, err := a.loadProject(ctx, other)
		if err != nil || !op.info.DBConf.Present {
			continue
		}
		if op.info.DBConf.Error != "" {
			fmt.Fprintf(&log, "DIQQAT: %s db-read.conf xato — hisobga olinmadi: %s\n", other, op.info.DBConf.Error)
			continue
		}
		for _, ot := range op.info.Targets {
			if ot.Error != "" || ot.Server == "" {
				continue
			}
			srv, err := a.resolveServer(ctx, ot.Server)
			if err != nil || srv != server {
				continue
			}
			rules = append(rules, op.db.rules...)
			bypass = bypass || op.db.bypass
			fmt.Fprintf(&log, "Şu server uçun %s (%s) qoidalari ham qóşildi\n", other, ot.Name)
			break
		}
	}
	slices.Sort(rules)
	rules = slices.Compact(rules)
	bp := "0"
	if bypass {
		bp = "1"
		log.WriteString("deploy_readonly BYPASSRLS (bypass_rls)\n")
	}
	res := agentapi.ApplyResult{SHA: p.info.DBConf.SHA}
	steps := []struct {
		cmd  string
		data map[string]string
		args []string
	}{
		{"readonly_set", nil, []string{"0", bp}},
		{"readonly_grants", map[string]string{"QOIDALAR": strings.Join(rules, "\n")}, nil},
	}
	for _, s := range steps {
		fmt.Fprintf(&log, "== %s\n", s.cmd)
		run, err := a.runRemote(ctx, server, s.cmd, libsPG, s.data, s.args...)
		if err != nil {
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
				log.WriteString("SSH ulanib bólmadi (server óçiq, kalit yoki known_hosts)\n")
			}
			fmt.Fprintf(&log, "XATO: %s — kod %d\n", s.cmd, run.code)
			res.Output = log.String()
			return res, nil
		}
	}
	a.creds.drop(server)
	res.OK = true
	res.Output = log.String()
	return res, nil
}
