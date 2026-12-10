package agent

// Prod loglar: bitta SSH ulanişda serverda cmd_logs_read (ruvex-deploy logs_read). Maskalaş serverning ózida
// (log_tozala), grep dan oldin. Qaysi server va /opt/<loyiha> — proyektning targeti va log-read.conf idan.

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shranet/lens-backend/internal/agentapi"
)

const (
	logTimeout     = 60 * time.Second
	logMaxGrep     = 200
	logMaxSection  = 256 << 10
	logDefaultLine = 200
)

var (
	sincePattern   = regexp.MustCompile(`^([0-9]{1,4})([mh])$`)
	appPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)
	grepPattern    = regexp.MustCompile(`^[\p{L}\p{M}\p{N}._:/@=+,%ʻʼ‘’][\p{L}\p{M}\p{N} ._:/@=+,%ʻʼ‘’-]{0,` + strconv.Itoa(logMaxGrep-1) + `}$`)
	sectionPattern = regexp.MustCompile(`^=== ([a-z-]+): ([a-z_]+)$`)
)

// SinceSeconds — "30m", "6h" → soniya (60..86400).
func SinceSeconds(s string) (int, bool) {
	if s == "" {
		return 3600, true
	}
	m := sincePattern.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	n *= 60
	if m[2] == "h" {
		n *= 60
	}
	return n, n >= 60 && n <= 86400
}

// GrepAllowed — oddiy matn: harf, raqam, bo'sh joy va ._:/@=+,%-; boşida "-" yóq.
func GrepAllowed(s string) bool {
	return s == "" || (utf8.ValidString(s) && grepPattern.MatchString(s))
}

// normSources — tartib LogSources dagidek, takrorsiz; "all" — hammasi.
func normSources(in []string) ([]string, bool) {
	if len(in) == 0 {
		return nil, false
	}
	want := map[string]bool{}
	for _, s := range in {
		if s == "all" {
			return slices.Clone(agentapi.LogSources), true
		}
		if !slices.Contains(agentapi.LogSources, s) {
			return nil, false
		}
		want[s] = true
	}
	var out []string
	for _, s := range agentapi.LogSources {
		if want[s] {
			out = append(out, s)
		}
	}
	return out, true
}

func (a *Agent) handleLogs(ctx context.Context, req agentapi.LogsRequest) (agentapi.LogsResult, error) {
	start := time.Now()
	sources, ok := normSources(req.Sources)
	if !ok {
		return agentapi.LogsResult{}, failure(agentapi.CodeRejected, "manbalar: "+strings.Join(agentapi.LogSources, ", ")+" yoki all")
	}
	secs, ok := SinceSeconds(req.Since)
	if !ok {
		return agentapi.LogsResult{}, failure(agentapi.CodeRejected, "since: 1m..24h (masalan 30m, 6h)")
	}
	lines := req.Lines
	if lines == 0 {
		lines = logDefaultLine
	}
	if lines < 1 || lines > 1000 {
		return agentapi.LogsResult{}, failure(agentapi.CodeRejected, "lines: 1..1000")
	}
	if !GrepAllowed(req.Grep) {
		return agentapi.LogsResult{}, failure(agentapi.CodeRejected, "grep: 200 belgigaça harf, raqam, bo'sh joy va ._:/@=+,%-")
	}
	if req.App != "" && (!appPattern.MatchString(req.App) || !slices.Contains(sources, "app")) {
		return agentapi.LogsResult{}, failure(agentapi.CodeRejected, "app: servis nomi, faqat app manbasi bilan")
	}
	p, err := a.loadProject(ctx, req.Folder)
	if err != nil {
		return agentapi.LogsResult{}, err
	}
	if !p.info.LogConf.Present {
		return agentapi.LogsResult{}, failure(agentapi.CodeNotConfigured,
			"Bu proyekt uçun loglar yoqilmagan (docs repoda deploy/log-read.conf commit qilinmagan).")
	}
	if p.info.LogConf.Error != "" {
		return agentapi.LogsResult{}, failure(agentapi.CodeConfigInvalid, "log-read.conf xato: "+p.info.LogConf.Error)
	}
	t, err := p.target(req.Target)
	if err != nil {
		return agentapi.LogsResult{}, err
	}
	server, err := a.resolveServer(ctx, t.Server)
	if err != nil {
		return agentapi.LogsResult{}, err
	}
	pii := "0"
	if req.FullPII {
		pii = "1"
	}
	ctx, cancel := context.WithTimeout(ctx, logTimeout)
	defer cancel()
	run, err := a.runRemote(ctx, server, "logs_read", libsLogs, map[string]string{"QIDIRUV": req.Grep},
		p.info.LogProject, strings.Join(sources, ","), strconv.Itoa(secs), strconv.Itoa(lines), pii, req.App)
	if err != nil {
		a.log.Warn("logs_read", "folder", req.Folder, "err", err)
		return agentapi.LogsResult{}, failure(agentapi.CodeInternal, msgInternal)
	}
	if ctx.Err() != nil {
		return agentapi.LogsResult{}, failure(agentapi.CodeInternal, "loglar vaqtida kelmadi — kamroq manba yoki qisqaroq since bilan qayta urinib kóring")
	}
	switch run.code {
	case 0:
	case 255:
		a.log.Warn("logs_read: ssh", "server", server, "stderr", tail(run.stderr, 500))
		return agentapi.LogsResult{}, failure(agentapi.CodeServerUnreachable, msgUnreachable)
	case 3:
		return agentapi.LogsResult{}, failure(agentapi.CodeServerNoRoot, "Serverga kiriş huquqi yetarli emas — owner ga ayting.")
	case 6:
		return agentapi.LogsResult{}, failure(agentapi.CodeNotDeployed, "Proyekt "+p.info.LogProject+" bu serverga deploy qilinmagan.")
	case 4:
		return agentapi.LogsResult{}, failure(agentapi.CodeSourceMissing, sources[0]+" serverda yóq yoki ishlamayapti.")
	case 7:
		return agentapi.LogsResult{}, failure(agentapi.CodeAppNotFound, firstLine(lastXato(run.stdout)))
	default:
		a.log.Warn("logs_read", "server", server, "code", run.code, "stdout", tail(run.stdout, 300), "stderr", tail(run.stderr, 300))
		return agentapi.LogsResult{}, failure(agentapi.CodeInternal, msgInternal)
	}
	return agentapi.LogsResult{Sections: parseSections(run.stdout, sources), Millis: time.Since(start).Milliseconds()}, nil
}

// parseSections — "=== MANBA: HOLAT" sarlavhalari bo'yicha; har bólim kópi bilan logMaxSection (oxiri).
func parseSections(out string, sources []string) []agentapi.LogSection {
	got := map[string]*agentapi.LogSection{}
	var cur *agentapi.LogSection
	var body strings.Builder
	flush := func() {
		if cur != nil {
			cur.Content, cur.Truncated = capTail(strings.Trim(body.String(), "\n"), logMaxSection)
		}
		body.Reset()
	}
	for line := range strings.Lines(out) {
		if m := sectionPattern.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
			flush()
			cur = nil
			if slices.Contains(sources, m[1]) && got[m[1]] == nil {
				cur = &agentapi.LogSection{Source: m[1], Status: m[2]}
				got[m[1]] = cur
			}
			continue
		}
		if cur != nil {
			body.WriteString(line)
		}
	}
	flush()
	sections := make([]agentapi.LogSection, 0, len(sources))
	for _, s := range sources {
		if sec := got[s]; sec != nil {
			sections = append(sections, *sec)
		} else {
			sections = append(sections, agentapi.LogSection{Source: s, Status: "error", Content: "Serverdan bu manba javobi kelmadi."})
		}
	}
	return sections
}

// capTail — matnning oxirgi n bayti (qator boşidan).
func capTail(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return strings.ToValidUTF8(s, "?"), true
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// lastXato — chiqişdagi oxirgi "XATO: ..." qatori.
func lastXato(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "XATO: ") {
			return strings.TrimPrefix(lines[i], "XATO: ")
		}
	}
	return "app topilmadi"
}
